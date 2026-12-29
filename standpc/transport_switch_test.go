package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeTMDevice: Firmware 4.23+ mit TRANSPORTMODE und Sicherheitsnetz
// (NET CONFIRM, Ruecksprung). WLAN = Geraet verbindet sich zum TCP-Listener
// des Stand-PC; Adapter = TCP-Server, zu dem sich der Stand-PC verbindet
// (die Verbindung zum Adapter bleibt ueber Neustarts des Geraets bestehen).
type fakeTMDevice struct {
	t        *testing.T
	tcpAddr  string
	ln       net.Listener // Adapter
	mu       sync.Mutex
	active   string // laufender Modus
	stored   string // ab naechstem Boot
	prev     string // Ruecksprungpunkt
	pending  bool
	deadline time.Time // Watchdog nach dem Boot mit pending
	ssid     string
	wifiOK   bool // WLAN-Verbindung kommt zustande
	uartOK   bool // Adapter-UART verdrahtet
	boot     int  // Boot-Zaehler (beendet alte Goroutinen)
	bootAt   time.Time
	tcp      net.Conn
	adapter  net.Conn
	log      []string
	window   time.Duration
	// WLAN-Server-Modus (Firmware 4.30.0): Geraet wartet auf srvAddr
	tcpServer, storedSrv, prevSrv bool
	srvAddr                       string
	srvLn                         net.Listener
}

func newFakeTMDevice(t *testing.T, mode, tcpAddr string) *fakeTMDevice {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	sl, _ := net.Listen("tcp", "127.0.0.1:0")
	srvAddr := sl.Addr().String()
	sl.Close()
	d := &fakeTMDevice{t: t, tcpAddr: tcpAddr, ln: ln, active: mode, stored: mode, ssid: "verein",
		wifiOK: true, uartOK: true, window: 2 * time.Second, srvAddr: srvAddr}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			d.mu.Lock()
			if d.adapter != nil {
				d.adapter.Close()
			}
			d.adapter = c
			d.mu.Unlock()
			go d.serve(c, "adapter")
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		d.mu.Lock()
		d.boot++
		if d.tcp != nil {
			d.tcp.Close()
		}
		if d.adapter != nil {
			d.adapter.Close()
		}
		if d.srvLn != nil {
			d.srvLn.Close()
		}
		d.mu.Unlock()
	})
	d.startBoot()
	return d
}

func (d *fakeTMDevice) startBoot() {
	d.mu.Lock()
	d.boot++
	b := d.boot
	d.bootAt = time.Now()
	d.active = d.stored
	d.tcpServer = d.storedSrv
	if d.pending {
		d.deadline = time.Now().Add(d.window)
		go d.watchdog(b)
	}
	mode, srv := d.active, d.tcpServer
	d.mu.Unlock()
	if mode != "SERIAL" {
		if srv {
			go d.wlanServer(b)
		} else {
			go d.wlan(b)
		}
	}
	if mode != "WLAN" {
		go d.aliveLoop(b)
	}
}

func (d *fakeTMDevice) watchdog(b int) {
	time.Sleep(d.window)
	d.mu.Lock()
	if d.boot != b || !d.pending {
		d.mu.Unlock()
		return
	}
	d.stored, d.storedSrv, d.pending = d.prev, d.prevSrv, false
	d.log = append(d.log, "ROLLBACK "+d.prev)
	d.mu.Unlock()
	d.reboot()
}

func (d *fakeTMDevice) reboot() {
	d.mu.Lock()
	d.boot++
	// wie die echte Hardware: die WLAN-Verbindung wird beim Neustart nicht
	// sauber beendet - sie bleibt beim Stand-PC offen, antwortet aber nicht mehr
	d.tcp = nil
	if d.srvLn != nil {
		d.srvLn.Close()
		d.srvLn = nil
	}
	d.mu.Unlock()
	go func() {
		time.Sleep(time.Second) // Neustart dauert etwa so lange
		d.startBoot()
	}()
}

func (d *fakeTMDevice) alive(b int) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.boot == b
}

func (d *fakeTMDevice) wlan(b int) {
	for d.alive(b) {
		d.mu.Lock()
		ok := d.wifiOK && d.ssid != ""
		d.mu.Unlock()
		if ok {
			if c, err := net.Dial("tcp", d.tcpAddr); err == nil {
				d.mu.Lock()
				if d.boot != b {
					d.mu.Unlock()
					c.Close()
					return
				}
				d.tcp = c
				d.mu.Unlock()
				d.serveBoot(c, "tcp", b)
				continue
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// wlanServer: TCPMODE=SERVER - auf srvAddr warten, neue Verbindung ersetzt
// die alte, bei jeder Verbindung STATUS (wie die Firmware).
func (d *fakeTMDevice) wlanServer(b int) {
	var ln net.Listener
	for d.alive(b) {
		l, err := net.Listen("tcp", d.srvAddr)
		if err == nil {
			ln = l
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if ln == nil {
		return
	}
	d.mu.Lock()
	if d.boot != b {
		d.mu.Unlock()
		ln.Close()
		return
	}
	d.srvLn = ln
	d.mu.Unlock()
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		d.mu.Lock()
		if d.boot != b {
			d.mu.Unlock()
			c.Close()
			return
		}
		if d.tcp != nil {
			d.tcp.Close()
		}
		d.tcp = c
		d.mu.Unlock()
		sendSigned(c, `{"type":"status","version":"4.30.0","uptime_s":0}`)
		go d.serveBoot(c, "tcp", b)
	}
}

func (d *fakeTMDevice) aliveLoop(b int) {
	n := 0
	time.Sleep(100 * time.Millisecond)
	for d.alive(b) {
		n++
		d.mu.Lock()
		up := int(time.Since(d.bootAt).Seconds())
		d.mu.Unlock()
		d.toAdapter(fmt.Sprintf(`{"type":"alive","n":%d,"lane":2,"uptime_s":%d,"host_ok":1}`, n, up))
		time.Sleep(300 * time.Millisecond)
	}
}

func (d *fakeTMDevice) toAdapter(line string) {
	d.mu.Lock()
	c, ok := d.adapter, d.uartOK
	d.mu.Unlock()
	if c != nil && ok {
		sendSigned(c, line)
	}
}

var corrRe = regexp.MustCompile(` #(\d+)$`)

// serve: Befehle eines Wegs beantworten (Antwort ueber denselben Weg).
func (d *fakeTMDevice) serve(c net.Conn, path string) { d.serveBoot(c, path, -1) }

// serveBoot: b >= 0 = Verbindung gehoert zu diesem Boot (WLAN) - danach
// wird nichts mehr beantwortet.
func (d *fakeTMDevice) serveBoot(c net.Conn, path string, b int) {
	sc := bufio.NewScanner(c)
	for sc.Scan() {
		if b >= 0 && !d.alive(b) {
			continue // tote Verbindung von vor dem Neustart
		}
		payload, ok := verifyAndStripLine(sc.Bytes(), testPSK)
		if !ok {
			continue
		}
		line := string(payload)
		corr := ""
		if m := corrRe.FindStringSubmatch(line); m != nil {
			corr = `,"corr":` + m[1]
			line = strings.TrimSuffix(line, m[0])
		}
		d.mu.Lock()
		uart := d.uartOK
		mode := d.active
		d.mu.Unlock()
		if path == "adapter" && !uart {
			continue // Adapter ohne Verbindung zum ESP32
		}
		_ = mode
		reply := func(s string) { sendSigned(c, strings.TrimSuffix(s, "}")+corr+"}") }
		d.mu.Lock()
		d.log = append(d.log, path+": "+line)
		d.mu.Unlock()
		switch {
		case line == "SHOWNET":
			d.mu.Lock()
			dl := ""
			if d.pending && !d.deadline.IsZero() && d.boot > 0 {
				if left := int(time.Until(d.deadline).Seconds()); left >= 0 {
					dl = fmt.Sprintf(`,"net_confirm_deadline_s":%d`, left)
				}
			}
			s := fmt.Sprintf(`{"type":"confignet","ssid":%q,"tcp_connected":%v,"transport":%q,"transport_active":%q,"tcp_mode":%q,"listen_port":1000,"net_pending":%v%s}`,
				d.ssid, d.tcp != nil, strings.ToLower(d.stored), strings.ToLower(d.active),
				map[bool]string{true: "server", false: "client"}[d.tcpServer], d.pending, dl)
			trunc := d.active == "HYBRID" && d.pending && dl != ""
			d.mu.Unlock()
			if trunc {
				// Firmware 4.27: Puffer voll, mitten in net_confirm_deadline_s
				// abgeschnitten, corr wird trotzdem angehaengt
				s = s[:strings.Index(s, "net_confirm_deadline_s")+len("net_confirm_deadli")]
				sendSigned(c, s+corr+"}")
				break
			}
			reply(s)
		case strings.HasPrefix(line, "SET TRANSPORTMODE="):
			v := strings.TrimPrefix(line, "SET TRANSPORTMODE=")
			d.mu.Lock()
			if !d.pending {
				d.prev, d.pending, d.deadline = d.active, true, time.Time{}
				d.prevSrv = d.tcpServer
			}
			d.stored = v
			d.mu.Unlock()
			reply(fmt.Sprintf(`{"type":"ok","set":"transportmode","value":%q,"reboot_required":true}`, v))
		case strings.HasPrefix(line, "SET TCPMODE="):
			v := strings.TrimPrefix(line, "SET TCPMODE=")
			d.mu.Lock()
			if !d.pending {
				d.prev, d.pending, d.deadline = d.active, true, time.Time{}
				d.prevSrv = d.tcpServer
			}
			d.storedSrv = v == "SERVER"
			d.mu.Unlock()
			reply(fmt.Sprintf(`{"type":"ok","set":"tcpmode","value":%q,"reboot_required":true}`, strings.ToLower(v)))
		case strings.HasPrefix(line, "SET LISTENPORT="):
			d.mu.Lock()
			if !d.pending {
				d.prev, d.pending, d.deadline = d.active, true, time.Time{}
				d.prevSrv = d.tcpServer
			}
			d.mu.Unlock()
			reply(`{"type":"ok","set":"listenport","reboot_required":true}`)
		case line == "REBOOT":
			d.reboot()
		case line == "NET CONFIRM":
			d.mu.Lock()
			if d.pending && !d.deadline.IsZero() {
				d.pending, d.deadline = false, time.Time{}
				d.log = append(d.log, "CONFIRMED via "+path)
				d.mu.Unlock()
				reply(`{"type":"ok","cmd":"net_confirm"}`)
			} else {
				d.mu.Unlock()
				reply(`{"type":"error","msg":"no pending network change"}`)
			}
		case strings.HasPrefix(line, "ALIVE"):
		default:
			reply(`{"type":"ok"}`)
		}
	}
}

func (d *fakeTMDevice) dropTCP() {
	d.mu.Lock()
	if d.tcp != nil {
		d.tcp.Close()
	}
	d.mu.Unlock()
}

func (d *fakeTMDevice) mode() (active string, pending bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.active, d.pending
}

// switchHarness: "Stand-PC-Prozess", der bei switchRestartFn neu startet.
type switchHarness struct {
	t       *testing.T
	cfgPath string
	dir     string
	tcpAddr string
	mu      sync.Mutex
	ws      *WebServer
	cancel  context.CancelFunc
	starts  []string
	// onRestart: der echte Prozess endet und schliesst damit auch die
	// WLAN-Verbindung des Geraets - im Test von Hand
	onRestart func()
}

func (h *switchHarness) start(transport, addr string) { h.startDial(transport, addr, "") }

func (h *switchHarness) startDial(transport, addr, dial string) {
	cfg := &Config{LaneNo: 2, Transport: transport, AdapterAddr: addr, TCPDial: dial, TCPListen: h.tcpAddr, ShotLogDir: h.dir}
	link := NewDeviceLink(testPSK)
	cmds := NewCommandManager(link)
	state := NewDeviceState()
	state.SetPathsFunc(link.Paths)
	wireStaleTCP(state, link)
	ws := &WebServer{cfg: cfg, cmds: cmds, deviceState: state, adminSessions: map[string]time.Time{}}
	ws.link.cfgPath = h.cfgPath
	out := make(chan RawShot, 64)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for range out {
		}
	}()
	switch transport {
	case "tcp":
		go runTCPReader(ctx, cfg, out, link, cmds, state)
	case "adapter":
		go runAdapterReader(ctx, cfg, out, link, cmds, state)
	case "tcp+adapter":
		go runAdapterReader(ctx, cfg, out, link, cmds, state)
		go runTCPReader(ctx, cfg, out, link, cmds, state)
	}
	h.mu.Lock()
	h.ws, h.cancel = ws, cancel
	h.starts = append(h.starts, transport)
	h.mu.Unlock()
}

func (h *switchHarness) current() *WebServer {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.ws
}

func newSwitchHarness(t *testing.T, transport, adapterAddr string) (*switchHarness, *fakeTMDevice, string) {
	t.Setenv("INVOCATION_ID", "test")
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	os.WriteFile(cfgPath, []byte(`{"lane_no":2,"transport":"`+transport+`"}`), 0o644)
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	tcpAddr := l.Addr().String()
	l.Close()
	h := &switchHarness{t: t, cfgPath: cfgPath, dir: dir, tcpAddr: tcpAddr}

	old := []any{switchDeviceWait, switchModeWait, switchRollback, switchPoll, switchRebootPause, switchRestartFn}
	switchDeviceWait, switchModeWait, switchRollback = 8*time.Second, 6*time.Second, 6*time.Second
	switchPoll, switchRebootPause = 100*time.Millisecond, 300*time.Millisecond
	switchRestartFn = func(ws *WebServer, tr, addr, dial string) error {
		if err := rewriteConfigLink(h.cfgPath, tr, addr, dial); err != nil {
			return err
		}
		go func() {
			h.mu.Lock()
			h.cancel()
			f := h.onRestart
			h.mu.Unlock()
			if f != nil {
				f()
			}
			time.Sleep(300 * time.Millisecond) // Listener freigeben
			h.startDial(tr, addr, dial)
			h.current().loadSwitchJob()
		}()
		return nil
	}
	t.Cleanup(func() {
		switchDeviceWait, switchModeWait, switchRollback = old[0].(time.Duration), old[1].(time.Duration), old[2].(time.Duration)
		switchPoll, switchRebootPause = old[3].(time.Duration), old[4].(time.Duration)
		switchRestartFn = old[5].(func(*WebServer, string, string, string) error)
		h.mu.Lock()
		if h.cancel != nil {
			h.cancel()
		}
		h.mu.Unlock()
	})
	return h, nil, tcpAddr
}

func waitJob(t *testing.T, h *switchHarness, max time.Duration) *switchJob {
	t.Helper()
	end := time.Now().Add(max)
	for time.Now().Before(end) {
		if j := h.current().switchSnapshot(); j != nil && !j.running() {
			return j
		}
		time.Sleep(100 * time.Millisecond)
	}
	j := h.current().switchSnapshot()
	b, _ := json.MarshalIndent(j, "", " ")
	t.Fatalf("Umschaltung nicht fertig: %s", b)
	return nil
}

func waitConnected(t *testing.T, h *switchHarness) {
	t.Helper()
	for i := 0; i < 50; i++ {
		if h.current().freshConfignet() != nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("Geraet nicht verbunden")
}

func cfgTransport(t *testing.T, path string) string {
	var c struct {
		Transport string `json:"transport"`
	}
	data, _ := os.ReadFile(path)
	json.Unmarshal(data, &c)
	return c.Transport
}

func runSwitchCase(t *testing.T, fromLink, fromMode, target string) (*switchHarness, *fakeTMDevice, *switchJob) {
	h, _, tcpAddr := newSwitchHarness(t, fromLink, "")
	dev := newFakeTMDevice(t, fromMode, tcpAddr)
	h.onRestart = dev.dropTCP
	addr := dev.ln.Addr().String()
	if fromLink != "tcp" {
		rewriteConfigLink(h.cfgPath, fromLink, addr, "")
		h.start(fromLink, addr)
	} else {
		h.start(fromLink, "")
	}
	waitConnected(t, h)
	time.Sleep(2 * time.Second) // Geraet laeuft schon eine Weile (uptime > 0)
	if err := h.current().StartTransportSwitch(target, addr, "", "", "Test", "tok", time.Now().Add(time.Hour), 0); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return h, dev, waitJob(t, h, 30*time.Second)
}

func TestTransportSwitch_WLANtoSERIAL(t *testing.T) {
	h, dev, j := runSwitchCase(t, "tcp", "WLAN", "SERIAL")
	if !j.OK {
		t.Fatalf("Fehler: %s\n%v", j.Error, j.Log)
	}
	if m, p := dev.mode(); m != "SERIAL" || p {
		t.Fatalf("Geraet %s pending=%v", m, p)
	}
	if got := cfgTransport(t, h.cfgPath); got != "adapter" {
		t.Fatalf("Stand-PC-Konfiguration %q, erwartet adapter", got)
	}
	if strings.Join(h.starts, ",") != "tcp,tcp+adapter,adapter" {
		t.Fatalf("Neustarts des Stand-PC: %v", h.starts)
	}
	dev.mu.Lock()
	logs := strings.Join(dev.log, "\n")
	dev.mu.Unlock()
	if !strings.Contains(logs, "CONFIRMED via adapter") || strings.Count(logs, "CONFIRMED") != 2 {
		t.Fatalf("Bestaetigungen falsch:\n%s", logs)
	}
	// Anmeldung ueberlebt die Neustarts
	if _, ok := h.current().adminSessions["tok"]; !ok {
		t.Fatal("Admin-Anmeldung nach dem Neustart verloren")
	}
}

func TestTransportSwitch_SERIALtoWLAN(t *testing.T) {
	h, dev, j := runSwitchCase(t, "adapter", "SERIAL", "WLAN")
	if !j.OK {
		t.Fatalf("Fehler: %s\n%v", j.Error, j.Log)
	}
	if m, _ := dev.mode(); m != "WLAN" {
		t.Fatalf("Geraet %s", m)
	}
	if got := cfgTransport(t, h.cfgPath); got != "tcp" {
		t.Fatalf("Stand-PC %q", got)
	}
	dev.mu.Lock()
	logs := strings.Join(dev.log, "\n")
	dev.mu.Unlock()
	if !strings.Contains(logs, "CONFIRMED via tcp") {
		t.Fatalf("WLAN muss ueber TCP bestaetigt werden:\n%s", logs)
	}
}

func TestTransportSwitch_HYBRIDtoSERIAL(t *testing.T) {
	h, dev, j := runSwitchCase(t, "tcp+adapter", "HYBRID", "SERIAL")
	if !j.OK {
		t.Fatalf("Fehler: %s\n%v", j.Error, j.Log)
	}
	if m, _ := dev.mode(); m != "SERIAL" {
		t.Fatalf("Geraet %s", m)
	}
	if strings.Join(h.starts, ",") != "tcp+adapter,adapter" {
		t.Fatalf("Neustarts: %v", h.starts)
	}
}

// Adapter-UART nicht verdrahtet: kein alive -> keine Bestaetigung, das Geraet
// springt zurueck, Stand-PC wieder wie vorher (tcp).
func TestTransportSwitch_NoAdapterRollsBack(t *testing.T) {
	h, _, tcpAddr := newSwitchHarness(t, "tcp", "")
	dev := newFakeTMDevice(t, "WLAN", tcpAddr)
	h.onRestart = dev.dropTCP
	dev.mu.Lock()
	dev.uartOK = false
	dev.mu.Unlock()
	h.start("tcp", "")
	waitConnected(t, h)
	addr := dev.ln.Addr().String()
	if err := h.current().StartTransportSwitch("SERIAL", addr, "", "", "Test", "", time.Time{}, 0); err != nil {
		t.Fatal(err)
	}
	j := waitJob(t, h, 30*time.Second)
	if j.OK || !strings.Contains(j.Error, "Lebenszeichen") {
		t.Fatalf("erwartet Fehler ohne Lebenszeichen, %+v", j.Error)
	}
	if m, p := dev.mode(); m != "WLAN" || p {
		t.Fatalf("Geraet %s pending=%v, erwartet Ruecksprung auf WLAN", m, p)
	}
	time.Sleep(time.Second)
	if got := cfgTransport(t, h.cfgPath); got != "tcp" {
		t.Fatalf("Stand-PC %q, erwartet zurueck auf tcp", got)
	}
}

func TestTransportSwitch_Refusals(t *testing.T) {
	h, _, tcpAddr := newSwitchHarness(t, "tcp", "")
	dev := newFakeTMDevice(t, "WLAN", tcpAddr)
	h.start("tcp", "")
	waitConnected(t, h)
	ws := h.current()
	if err := ws.StartTransportSwitch("WLAN", "", "", "", "Test", "", time.Time{}, 0); err == nil {
		t.Fatal("WLAN -> WLAN muss abgelehnt werden")
	}
	if err := ws.StartTransportSwitch("SERIAL", "", "", "", "Test", "", time.Time{}, 0); err == nil {
		t.Fatal("ohne Adapter-Adresse muss abgelehnt werden")
	}
	if err := ws.StartTransportSwitch("FOO", "1.2.3.4:1000", "", "", "Test", "", time.Time{}, 0); err == nil {
		t.Fatal("unbekannter Modus")
	}
	dev.mu.Lock()
	dev.pending = true
	dev.mu.Unlock()
	if err := ws.StartTransportSwitch("SERIAL", "1.2.3.4:1000", "", "", "Test", "", time.Time{}, 0); err == nil || !strings.Contains(err.Error(), "net_pending") {
		t.Fatalf("offene Netzwerkaenderung: %v", err)
	}
}

func TestSalvageTruncatedConfignet(t *testing.T) {
	line := []byte(`{"type":"confignet","mac":"38:3E:51:CB:23:94","ssid":"x","pass":"****","host":"192.168.9.2","port":9202,"static_ip":1,"ip":"192.168.9.22","gateway":"192.168.9.1","subnet":"255.255.255.0","dns":"","wifi_ip":"192.168.9.22","tcp_connected":true,"transport":"hybrid","transport_active":"hybrid","link_baud":115200,"link_auth":1,"link_host_ok":1,"net_pending":true,"net_confirm_deadli,"corr":9}`)
	link := NewDeviceLink(nil)
	cmds := NewCommandManager(link)
	state := NewDeviceState()
	ch := make(chan []byte, 1)
	cmds.mu.Lock()
	cmds.pending[9] = ch
	cmds.mu.Unlock()
	dispatchLine(line, nil, cmds, state)
	cn := state.Snapshot().Confignet
	if cn == nil || cn.TransportActive != "hybrid" || !cn.NetPending {
		t.Fatalf("confignet nicht uebernommen: %+v", cn)
	}
	select {
	case <-ch:
	default:
		t.Fatal("Antwort nicht beim wartenden Befehl (corr 9) angekommen")
	}
}

func cfgDial(path string) string {
	var c struct {
		Dial string `json:"tcp_dial"`
	}
	data, _ := os.ReadFile(path)
	json.Unmarshal(data, &c)
	return c.Dial
}

func (d *fakeTMDevice) srvMode() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.tcpServer
}

// runTCPModeCase: wie runSwitchCase, mit Ziel-TCPMODE und Anwahl-Adresse.
func runTCPModeCase(t *testing.T, fromLink, fromMode string, fromSrv bool, target, tcpMode string, dial func(*fakeTMDevice) string) (*switchHarness, *fakeTMDevice, *switchJob) {
	h, _, tcpAddr := newSwitchHarness(t, fromLink, "")
	dev := newFakeTMDevice(t, fromMode, tcpAddr)
	h.onRestart = dev.dropTCP
	dev.mu.Lock()
	dev.window = 4 * time.Second
	dev.mu.Unlock()
	if fromSrv {
		dev.mu.Lock()
		dev.storedSrv = true
		dev.mu.Unlock()
		dev.reboot()
		time.Sleep(1200 * time.Millisecond)
	}
	addr := dev.ln.Addr().String()
	startDial := ""
	if fromSrv {
		startDial = dev.srvAddr
	}
	a := ""
	if fromLink != "tcp" {
		a = addr
	}
	rewriteConfigLink(h.cfgPath, fromLink, a, startDial)
	h.startDial(fromLink, a, startDial)
	waitConnected(t, h)
	time.Sleep(2 * time.Second)
	if err := h.current().StartTransportSwitch(target, addr, tcpMode, dial(dev), "Test", "", time.Time{}, 0); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return h, dev, waitJob(t, h, 40*time.Second)
}

func TestTransportSwitch_WLANClientToServer(t *testing.T) {
	h, dev, j := runTCPModeCase(t, "tcp", "WLAN", false, "WLAN", "SERVER", func(d *fakeTMDevice) string { return d.srvAddr })
	if !j.OK {
		dev.mu.Lock()
		t.Logf("Geraet:\n%s", strings.Join(dev.log, "\n"))
		dev.mu.Unlock()
		t.Fatalf("Fehler: %s\n%v", j.Error, j.Log)
	}
	if !dev.srvMode() {
		t.Fatal("Geraet nicht im Server-Modus")
	}
	if got := cfgDial(h.cfgPath); got != dev.srvAddr || cfgTransport(t, h.cfgPath) != "tcp" {
		t.Fatalf("Stand-PC tcp_dial %q transport %q", got, cfgTransport(t, h.cfgPath))
	}
	dev.mu.Lock()
	logs := strings.Join(dev.log, "\n")
	dev.mu.Unlock()
	if !strings.Contains(logs, "CONFIRMED via tcp") || strings.Contains(logs, "ROLLBACK") {
		t.Fatalf("Bestaetigung falsch:\n%s", logs)
	}
	// danach erreichbar (Stand-PC waehlt an)
	if h.current().freshConfignet() == nil {
		t.Fatal("Geraet nach der Umschaltung nicht erreichbar")
	}
}

func TestTransportSwitch_WLANServerToClient(t *testing.T) {
	h, dev, j := runTCPModeCase(t, "tcp", "WLAN", true, "WLAN", "CLIENT", func(*fakeTMDevice) string { return "" })
	if !j.OK {
		t.Fatalf("Fehler: %s\n%v", j.Error, j.Log)
	}
	if dev.srvMode() {
		t.Fatal("Geraet noch im Server-Modus")
	}
	if got := cfgDial(h.cfgPath); got != "" {
		t.Fatalf("tcp_dial %q sollte entfernt sein", got)
	}
}

func TestTransportSwitch_SERIALtoWLANServer(t *testing.T) {
	h, dev, j := runTCPModeCase(t, "adapter", "SERIAL", false, "WLAN", "SERVER", func(d *fakeTMDevice) string { return d.srvAddr })
	if !j.OK {
		t.Fatalf("Fehler: %s\n%v", j.Error, j.Log)
	}
	if m, _ := dev.mode(); m != "WLAN" || !dev.srvMode() {
		t.Fatalf("Geraet %s server=%v", m, dev.srvMode())
	}
	if cfgTransport(t, h.cfgPath) != "tcp" || cfgDial(h.cfgPath) != dev.srvAddr {
		t.Fatalf("Stand-PC %s/%s", cfgTransport(t, h.cfgPath), cfgDial(h.cfgPath))
	}
}

// falsche Adresse: Stand-PC erreicht das Geraet im Server-Modus nicht ->
// keine Bestaetigung, Ruecksprung auf CLIENT, Stand-PC wie vorher.
func TestTransportSwitch_ServerWrongAddrRollsBack(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	wrong := l.Addr().String()
	l.Close()
	h, dev, j := runTCPModeCase(t, "tcp", "WLAN", false, "WLAN", "SERVER", func(*fakeTMDevice) string { return wrong })
	if j.OK {
		t.Fatal("Umschaltung haette fehlschlagen muessen")
	}
	if dev.srvMode() {
		t.Fatal("Geraet nicht zurueckgesprungen")
	}
	time.Sleep(time.Second)
	if cfgDial(h.cfgPath) != "" {
		t.Fatalf("Stand-PC tcp_dial %q, erwartet wie vorher leer", cfgDial(h.cfgPath))
	}
}

func TestSwitchChecks(t *testing.T) {
	ws := &WebServer{cfg: &Config{TCPListen: ":9206"}}
	has := func(list []string, sub string) bool {
		for _, s := range list {
			if strings.Contains(s, sub) {
				return true
			}
		}
		return false
	}
	// keine SSID: Fehler (WLAN und HYBRID), SERIAL ohne Pruefung
	e, _ := ws.switchChecks("HYBRID", "", &ConfignetTelegram{})
	if !has(e, "SSID") {
		t.Fatalf("SSID leer: %v", e)
	}
	if e, w := ws.switchChecks("SERIAL", "", &ConfignetTelegram{}); len(e)+len(w) != 0 {
		t.Fatalf("SERIAL: %v %v", e, w)
	}
	// Stand 6 vom 29.12.: PORT 9201 statt 9206, kein Passwort
	cn := &ConfignetTelegram{SSID: "kdfb", Host: "127.0.0.1", Port: 9201, StaticIP: 1}
	e, w := ws.switchChecks("WLAN", "CLIENT", cn)
	if !has(e, "Port 9201") || !has(e, "9206") {
		t.Fatalf("Portfehler erwartet: %v", e)
	}
	if !has(w, "PASS") {
		t.Fatalf("Passwort-Warnung erwartet: %v", w)
	}
	// Server-Modus: Port egal, DHCP -> Warnung
	cn.Pass, cn.StaticIP = "****", 0
	e, w = ws.switchChecks("WLAN", "SERVER", cn)
	if len(e) != 0 || !has(w, "DHCP") {
		t.Fatalf("Server-Modus: %v %v", e, w)
	}
	// passend eingestellt: nichts
	cn.Port, cn.StaticIP = 9206, 1
	if e, w := ws.switchChecks("WLAN", "CLIENT", cn); len(e)+len(w) != 0 {
		t.Fatalf("ok erwartet: %v %v", e, w)
	}
	// fremder HOST: nur Warnung
	cn.Host = "203.0.113.7"
	if e, w := ws.switchChecks("WLAN", "CLIENT", cn); len(e) != 0 || !has(w, "HOST") {
		t.Fatalf("HOST-Warnung erwartet: %v %v", e, w)
	}
}
