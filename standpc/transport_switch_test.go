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
}

func newFakeTMDevice(t *testing.T, mode, tcpAddr string) *fakeTMDevice {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	d := &fakeTMDevice{t: t, tcpAddr: tcpAddr, ln: ln, active: mode, stored: mode, ssid: "verein",
		wifiOK: true, uartOK: true, window: 2 * time.Second}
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
	if d.pending {
		d.deadline = time.Now().Add(d.window)
		go d.watchdog(b)
	}
	mode := d.active
	d.mu.Unlock()
	if mode != "SERIAL" {
		go d.wlan(b)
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
	d.stored, d.pending = d.prev, false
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
			s := fmt.Sprintf(`{"type":"confignet","ssid":%q,"tcp_connected":%v,"transport":%q,"transport_active":%q,"net_pending":%v%s}`,
				d.ssid, d.tcp != nil, strings.ToLower(d.stored), strings.ToLower(d.active), d.pending, dl)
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
			}
			d.stored = v
			d.mu.Unlock()
			reply(fmt.Sprintf(`{"type":"ok","set":"transportmode","value":%q,"reboot_required":true}`, v))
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

func (h *switchHarness) start(transport, addr string) {
	cfg := &Config{LaneNo: 2, Transport: transport, AdapterAddr: addr, TCPListen: h.tcpAddr, ShotLogDir: h.dir}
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
	switchRestartFn = func(ws *WebServer, tr, addr string) error {
		if err := rewriteConfigLink(h.cfgPath, tr, addr); err != nil {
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
			h.start(tr, addr)
			h.current().loadSwitchJob()
		}()
		return nil
	}
	t.Cleanup(func() {
		switchDeviceWait, switchModeWait, switchRollback = old[0].(time.Duration), old[1].(time.Duration), old[2].(time.Duration)
		switchPoll, switchRebootPause = old[3].(time.Duration), old[4].(time.Duration)
		switchRestartFn = old[5].(func(*WebServer, string, string) error)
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
		rewriteConfigLink(h.cfgPath, fromLink, addr)
		h.start(fromLink, addr)
	} else {
		h.start(fromLink, "")
	}
	waitConnected(t, h)
	time.Sleep(2 * time.Second) // Geraet laeuft schon eine Weile (uptime > 0)
	if err := h.current().StartTransportSwitch(target, addr, "Test", "tok", time.Now().Add(time.Hour), 0); err != nil {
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
	if err := h.current().StartTransportSwitch("SERIAL", addr, "Test", "", time.Time{}, 0); err != nil {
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
	if err := ws.StartTransportSwitch("WLAN", "", "Test", "", time.Time{}, 0); err == nil {
		t.Fatal("WLAN -> WLAN muss abgelehnt werden")
	}
	if err := ws.StartTransportSwitch("SERIAL", "", "Test", "", time.Time{}, 0); err == nil {
		t.Fatal("ohne Adapter-Adresse muss abgelehnt werden")
	}
	if err := ws.StartTransportSwitch("FOO", "1.2.3.4:1000", "Test", "", time.Time{}, 0); err == nil {
		t.Fatal("unbekannter Modus")
	}
	dev.mu.Lock()
	dev.pending = true
	dev.mu.Unlock()
	if err := ws.StartTransportSwitch("SERIAL", "1.2.3.4:1000", "Test", "", time.Time{}, 0); err == nil || !strings.Contains(err.Error(), "net_pending") {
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
