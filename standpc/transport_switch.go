package main

// transport_switch.go: Uebertragungsweg zwischen Stand-PC und Messrahmen
// (Firmware TRANSPORTMODE=WLAN|HYBRID|SERIAL, ab 4.23.0) automatisch
// umstellen.
//
// Von Hand braucht ein Wechsel z.B. von WLAN auf SERIAL viele Schritte in
// der richtigen Reihenfolge (Stand-PC auf WLAN+Adapter, Geraet auf HYBRID,
// Neustart, NET CONFIRM, Geraet auf SERIAL, Neustart, NET CONFIRM ueber den
// Adapter, Stand-PC auf nur Adapter) - jeder Neustart des Stand-PC beendet
// dabei die Anmeldung. Hier laeuft das als Auftrag im Stand-PC selbst:
//
//  1. Stand-PC auf "tcp+adapter" (hoert auf WLAN UND Adapter) - damit ist
//     das Geraet in jedem TRANSPORTMODE erreichbar. Neustart des Stand-PC.
//  2. Geraet schrittweise ueber HYBRID zum Ziel: je Schritt SET
//     TRANSPORTMODE, REBOOT, warten bis der neue Weg nachweislich steht
//     (alive ueber den Adapter nach dem Neustart bzw. neue WLAN-Verbindung),
//     dann NET CONFIRM ueber genau diesen Weg. Kommt der Weg nicht zustande,
//     wird NICHT bestaetigt - das Geraet springt nach 3 Minuten von selbst
//     auf den vorherigen Modus zurueck (Sicherheitsnetz der Firmware).
//  3. Stand-PC auf den passenden Weg (tcp / tcp+adapter / adapter),
//     Neustart, Verbindung pruefen.
//
// WLAN-Verbindungsaufbau (Firmware ab 4.30.0, SET TCPMODE=CLIENT|SERVER):
// optional wird dabei auch die Richtung umgestellt. Waehrend der Umschaltung
// hoert der Stand-PC auf seinem Port UND waehlt den Messrahmen an (tcp_dial,
// tcp.go) - so ist das Geraet in beiden TCPMODEs erreichbar. SET TCPMODE
// (und ggf. LISTENPORT) geht mit dem ersten TRANSPORTMODE-Schritt unter
// dasselbe Sicherheitsnetz; aendert sich nur die Richtung, gibt es einen
// eigenen Schritt (SET TCPMODE, REBOOT, NET CONFIRM ueber WLAN). Am Ende
// behaelt der Stand-PC tcp_dial nur im SERVER-Modus.
//
// Der Auftrag steht in <shot_log_dir>/transport_switch_laneNN.json und wird
// nach jedem Neustart des Stand-PC fortgesetzt. Die Admin-Anmeldung, die den
// Auftrag gestartet hat, wird mitgesichert, damit die Seite den Fortschritt
// ohne neue Anmeldung weiter anzeigen kann.

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Zeitgrenzen (Variablen fuer die Tests).
var (
	switchDeviceWait  = 60 * time.Second  // Geraet nach Neustart des Stand-PC erreichbar
	switchModeWait    = 150 * time.Second // neuer Weg nach REBOOT (Firmware-Fenster 180 s)
	switchRollback    = 150 * time.Second // nach dem Fenster: Ruecksprung des Geraets abwarten
	switchPoll        = 2 * time.Second
	switchRebootPause = 4 * time.Second
)

// Schritte des Auftrags.
const (
	swStepLinkMixed = "link_mixed" // Stand-PC auf tcp+adapter umstellen
	swStepDevice    = "device"     // Geraet umschalten (ggf. mehrere Modi)
	swStepLinkFinal = "link_final" // Stand-PC auf den Zielweg umstellen
	swStepVerify    = "verify"     // nach dem letzten Neustart pruefen
)

// deviceModeLink: TRANSPORTMODE -> Anbindung des Stand-PC.
var deviceModeLink = map[string]string{"WLAN": "tcp", "HYBRID": "tcp+adapter", "SERIAL": "adapter"}

type switchLogLine struct {
	At  time.Time `json:"at"`
	Msg string    `json:"msg"`
	Err bool      `json:"err,omitempty"`
}

// switchJob: gespeicherter Auftrag (JSON-Datei, siehe Dateikopf).
type switchJob struct {
	Target      string          `json:"target"` // WLAN|HYBRID|SERIAL
	AdapterAddr string          `json:"adapter_addr,omitempty"`
	OrigLink    string          `json:"orig_link"`
	OrigAddr    string          `json:"orig_addr,omitempty"`
	FromMode    string          `json:"from_mode"`
	Step        string          `json:"step"`
	Changed     bool            `json:"changed"` // Geraet wurde schon umgestellt
	Started     time.Time       `json:"started"`
	Finished    *time.Time      `json:"finished,omitempty"`
	OK          bool            `json:"ok"`
	Error       string          `json:"error,omitempty"`
	Log         []switchLogLine `json:"log"`
	Who         string          `json:"who,omitempty"`
	RequestID   int64           `json:"request_id,omitempty"` // Auftrag vom Server
	// WLAN-Verbindungsaufbau (Firmware ab 4.30.0): Ziel CLIENT|SERVER,
	// "" = unveraendert; TCPDial = Adresse des Messrahmens bei SERVER
	TCPMode     string `json:"tcp_mode,omitempty"`
	TCPDial     string `json:"tcp_dial,omitempty"`
	FromTCPMode string `json:"from_tcp_mode,omitempty"`
	OrigDial    string `json:"orig_dial,omitempty"`
	TCPDone     bool   `json:"tcp_done,omitempty"` // SET TCPMODE schon bestaetigt
	// KeepAddr: bei WLAN die Adapter-Adresse in der Konfiguration behalten
	// (Admin-Oberflaeche); Auftraege des Servers setzen genau ihre Adresse
	KeepAddr bool `json:"keep_addr,omitempty"`
	// Anmeldung der Admin-Oberflaeche ueber den Neustart retten
	SessionToken string    `json:"session_token,omitempty"`
	SessionExp   time.Time `json:"session_exp,omitempty"`
}

func (j *switchJob) running() bool { return j != nil && j.Finished == nil }

// finalTCP: TCPMODE des Geraets nach der Umschaltung.
func (j *switchJob) finalTCP() string {
	if j.TCPMode != "" {
		return j.TCPMode
	}
	return j.FromTCPMode
}

// tcpChange: muss die Richtung am Geraet umgestellt werden?
func (j *switchJob) tcpChange() bool {
	return j.TCPMode != "" && j.TCPMode != j.FromTCPMode && !j.TCPDone
}

// finalDial: tcp_dial des Stand-PC nach der Umschaltung.
func (j *switchJob) finalDial() string {
	if j.Target != "SERIAL" && j.finalTCP() == "SERVER" {
		return j.TCPDial
	}
	return ""
}

// mixedDial: tcp_dial waehrend der Umschaltung (Geraet vorher und nachher
// erreichbar).
func (j *switchJob) mixedDial() string {
	if j.finalTCP() == "SERVER" && j.Target != "SERIAL" {
		return j.TCPDial
	}
	if j.FromTCPMode == "SERVER" {
		return j.OrigDial
	}
	return ""
}

type switchState struct {
	mu  sync.Mutex
	job *switchJob
	// run: Goroutine des Auftrags laeuft in diesem Prozess
	run bool
}

func (ws *WebServer) switchPath() string {
	dir := ws.cfg.ShotLogDir
	if dir == "" {
		dir = "."
	}
	return filepath.Join(dir, fmt.Sprintf("transport_switch_lane%02d.json", ws.cfg.LaneNo))
}

func (ws *WebServer) saveSwitchLocked() {
	j := ws.sw.job
	if j == nil {
		return
	}
	data, _ := json.MarshalIndent(j, "", " ")
	p := ws.switchPath()
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err == nil {
		err = os.Rename(tmp, p)
		if err != nil {
			log.Printf("Umschaltung: Auftrag nicht gespeichert: %v", err)
		}
	}
}

func (ws *WebServer) swLog(format string, a ...any) {
	ws.swLogErr(false, format, a...)
}

func (ws *WebServer) swLogErr(isErr bool, format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	log.Printf("Umschaltung: %s", msg)
	ws.sw.mu.Lock()
	if ws.sw.job != nil {
		ws.sw.job.Log = append(ws.sw.job.Log, switchLogLine{At: time.Now(), Msg: msg, Err: isErr})
		ws.saveSwitchLocked()
	}
	ws.sw.mu.Unlock()
}

func (ws *WebServer) swSetStep(step string, changed bool) {
	ws.sw.mu.Lock()
	ws.sw.job.Step = step
	if changed {
		ws.sw.job.Changed = true
	}
	ws.saveSwitchLocked()
	ws.sw.mu.Unlock()
}

// SwitchRunning: laeuft gerade eine Umschaltung? (sperrt andere
// Netzwerk-/Anbindungsaenderungen)
func (ws *WebServer) SwitchRunning() bool {
	ws.sw.mu.Lock()
	defer ws.sw.mu.Unlock()
	return ws.sw.job.running()
}

// switchSnapshot: Kopie des Auftrags fuer Anzeige/Server-Meldung.
func (ws *WebServer) switchSnapshot() *switchJob {
	ws.sw.mu.Lock()
	defer ws.sw.mu.Unlock()
	if ws.sw.job == nil {
		return nil
	}
	c := *ws.sw.job
	c.Log = append([]switchLogLine(nil), ws.sw.job.Log...)
	c.SessionToken = ""
	return &c
}

// loadSwitchJob: beim Start einen offenen Auftrag fortsetzen.
func (ws *WebServer) loadSwitchJob() {
	data, err := os.ReadFile(ws.switchPath())
	if err != nil {
		return
	}
	var j switchJob
	if json.Unmarshal(data, &j) != nil {
		return
	}
	ws.sw.mu.Lock()
	ws.sw.job = &j
	ws.sw.mu.Unlock()
	if !j.running() {
		return
	}
	if j.SessionToken != "" && time.Now().Before(j.SessionExp) {
		ws.mu.Lock()
		ws.adminSessions[j.SessionToken] = j.SessionExp
		ws.mu.Unlock()
	}
	ws.swLog("Stand-PC neu gestartet (Anbindung %s) – Umschaltung wird fortgesetzt", ws.cfg.Transport)
	ws.startSwitchRunner()
}

// deviceTransport: aktiver TRANSPORTMODE laut frischem SHOWNET ("" =
// unbekannt / Firmware vor 4.23.0).
func (ws *WebServer) freshConfignet() *ConfignetTelegram {
	if lines, err := ws.cmds.SendCommand("SHOWNET", 0); err == nil && hasType(lines, "confignet") {
		return ws.deviceState.Snapshot().Confignet
	}
	// bevorzugter Weg antwortet nicht (z.B. WLAN-Verbindung von vor einem
	// Neustart des Geraets) - die anderen einzeln versuchen
	for _, p := range ws.cmds.link.Paths() {
		if lines, err := ws.cmds.SendCommandVia(p, "SHOWNET", 0); err == nil && hasType(lines, "confignet") {
			return ws.deviceState.Snapshot().Confignet
		}
	}
	return nil
}

func hasType(lines []json.RawMessage, typ string) bool {
	for _, l := range lines {
		var h struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(l, &h) == nil && h.Type == typ {
			return true
		}
	}
	return false
}

// pcListenPort: Port, auf dem dieser Stand-PC auf das Geraet wartet
// (tcp_listen; Vorgabe :9000, wenn die Anbindung noch kein WLAN hat).
func (ws *WebServer) pcListenPort() int {
	l := ws.cfg.TCPListen
	if l == "" {
		l = ":9000"
	}
	_, p, err := net.SplitHostPort(l)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(p)
	return n
}

// hostIsLocal: zeigt HOST des Geraets auf diesen Rechner? (Hostnamen und
// nicht auflösbare Werte gelten als ok - dann keine Warnung)
func hostIsLocal(host string) bool {
	ip := net.ParseIP(strings.TrimSpace(host))
	if ip == nil {
		return true
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return true
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
			return true
		}
	}
	return false
}

// switchChecks: Voraussetzungen fuer den Zielmodus pruefen, bevor das Geraet
// umgestellt wird. errs verhindern den Start (die Umschaltung wuerde sicher
// scheitern und erst nach 3 Minuten zurueckspringen), warns zeigt die
// Admin-Oberflaeche vor dem Start zur Bestaetigung an.
// tcpMode: gewuenschter TCPMODE ("" = unveraendert).
func (ws *WebServer) switchChecks(target, tcpMode string, cn *ConfignetTelegram) (errs, warns []string) {
	if target == "SERIAL" || cn == nil {
		return nil, nil
	}
	if strings.TrimSpace(cn.SSID) == "" {
		errs = append(errs, "Am Gerät ist kein WLAN eingerichtet (SSID leer) – für "+target+" zuerst SSID und PASS setzen (Netzwerk-Tabelle unten)")
		return errs, nil
	}
	if strings.TrimSpace(cn.Pass) == "" {
		warns = append(warns, "Am Gerät ist kein WLAN-Passwort (PASS) eingetragen – geht nur mit einem offenen WLAN")
	}
	final := strings.ToUpper(tcpMode)
	if final == "" {
		final = strings.ToUpper(cn.TCPMode)
	}
	if final == "SERVER" {
		if cn.StaticIP == 0 {
			warns = append(warns, "Das Gerät bezieht seine IP per DHCP (STATIC=0) – im Server-Modus braucht es eine feste Adresse oder eine DHCP-Reservierung")
		}
		return errs, warns
	}
	// CLIENT: das Geraet verbindet sich mit HOST:PORT - muss dieser Stand-PC sein
	if want := ws.pcListenPort(); cn.Port != 0 && want != 0 && cn.Port != want {
		errs = append(errs, fmt.Sprintf("Das Gerät verbindet sich mit Port %d (PORT), dieser Stand-PC wartet aber auf Port %d – zuerst PORT=%d setzen (Netzwerk-Tabelle unten)", cn.Port, want, want))
	}
	if cn.Host != "" && !hostIsLocal(cn.Host) {
		warns = append(warns, fmt.Sprintf("HOST des Geräts ist %s – das ist keine Adresse dieses Stand-PC-Rechners", cn.Host))
	}
	return errs, warns
}

// StartTransportSwitch: Auftrag anlegen und starten. adapterAddr leer = die
// bisherige Adresse.
func (ws *WebServer) StartTransportSwitch(target, adapterAddr, tcpMode, tcpDial, who, token string, tokenExp time.Time, reqID int64) error {
	target = strings.ToUpper(strings.TrimSpace(target))
	tcpMode = strings.ToUpper(strings.TrimSpace(tcpMode))
	tcpDial = strings.TrimSpace(tcpDial)
	if tcpMode != "" && tcpMode != "CLIENT" && tcpMode != "SERVER" {
		return fmt.Errorf("WLAN-Verbindungsaufbau muss CLIENT oder SERVER sein, nicht %q", tcpMode)
	}
	if target == "SERIAL" {
		tcpMode = "" // ohne WLAN ohne Bedeutung
	}
	if _, ok := deviceModeLink[target]; !ok {
		return fmt.Errorf("Übertragungsweg muss WLAN, HYBRID oder SERIAL sein, nicht %q", target)
	}
	adapterAddr = strings.TrimSpace(adapterAddr)
	if adapterAddr == "" {
		adapterAddr = ws.cfg.AdapterAddr
	}
	editable, canRestart, reason := ws.linkEditable()
	if !editable {
		return errors.New(reason)
	}
	if !canRestart {
		return errors.New("Der Stand-PC läuft nicht als systemd-Dienst – automatische Umschaltung nicht möglich")
	}
	if ws.SwitchRunning() {
		return errors.New("Es läuft bereits eine Umschaltung")
	}
	if ws.sessions != nil {
		if st := ws.sessions.Status(); st.Shooter != "" {
			return fmt.Errorf("Der Stand ist belegt (%s) – erst freigeben", st.Shooter)
		}
	}
	cn := ws.freshConfignet()
	if cn == nil {
		return errors.New("Messrahmen nicht erreichbar – Umschaltung nur mit verbundenem Gerät")
	}
	if cn.TransportActive == "" {
		return errors.New("Die Firmware kennt noch kein TRANSPORTMODE (ab 4.23.0)")
	}
	from := strings.ToUpper(cn.TransportActive)
	if cn.NetPending {
		return errors.New("Am Gerät ist noch eine Netzwerkänderung offen (net_pending) – erst bestätigen oder den Rücksprung abwarten")
	}
	needAdapter := target != "WLAN" || from != "WLAN"
	if needAdapter {
		if err := validateLink("tcp+adapter", adapterAddr); err != nil {
			return err
		}
	}
	if errs, _ := ws.switchChecks(target, tcpMode, cn); len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	fromTCP := strings.ToUpper(cn.TCPMode)
	if fromTCP == "" {
		fromTCP = "CLIENT" // Firmware vor 4.30.0
		if tcpMode == "SERVER" {
			return errors.New("Die Firmware kennt den WLAN-Server-Modus noch nicht (TCPMODE ab 4.30.0)")
		}
	}
	final := tcpMode
	if final == "" {
		final = fromTCP
	}
	if target != "SERIAL" && final == "SERVER" {
		if tcpDial == "" {
			tcpDial = ws.cfg.TCPDial
		}
		if tcpDial == "" {
			return errors.New("Für den WLAN-Server-Modus die Adresse des Messrahmens angeben (IP:Port, z.B. 192.168.9.26:1000)")
		}
		if err := validateDialAddr(tcpDial); err != nil {
			return err
		}
		if fromTCP == "SERVER" && ws.cfg.TCPDial != "" && tcpDial != ws.cfg.TCPDial && from != "SERIAL" {
			return errors.New("Adresse im Server-Modus ändern: erst auf CLIENT umschalten, dann mit der neuen Adresse auf SERVER")
		}
	} else {
		tcpDial = ""
	}
	if fromTCP == "SERVER" && ws.cfg.TCPDial == "" && from != "SERIAL" {
		return errors.New("Gerät ist im WLAN-Server-Modus, der Stand-PC kennt seine Adresse nicht (Anbindung: Adresse des Messrahmens eintragen)")
	}
	tcpChange := tcpMode != "" && tcpMode != fromTCP
	if from == target && !tcpChange && ws.cfg.Transport == deviceModeLink[target] && (!needAdapter || ws.cfg.AdapterAddr == adapterAddr) &&
		ws.cfg.TCPDial == tcpDial {
		return errors.New("Gerät und Stand-PC sind bereits auf " + target)
	}
	j := &switchJob{
		Target: target, AdapterAddr: adapterAddr, OrigLink: ws.cfg.Transport, OrigAddr: ws.cfg.AdapterAddr,
		FromMode: from, Step: swStepLinkMixed, Started: time.Now(), Who: who, RequestID: reqID, KeepAddr: reqID == 0,
		SessionToken: token, SessionExp: tokenExp,
		TCPMode: tcpMode, TCPDial: tcpDial, FromTCPMode: fromTCP, OrigDial: ws.cfg.TCPDial,
	}
	if !tcpChange {
		j.TCPMode = ""
	}
	ws.sw.mu.Lock()
	ws.sw.job = j
	ws.saveSwitchLocked()
	ws.sw.mu.Unlock()
	if tcpChange {
		ws.swLog("Umschaltung %s → %s, WLAN-Verbindungsaufbau %s → %s gestartet (%s)", from, target, tcpLabel(fromTCP), tcpLabel(tcpMode), who)
	} else {
		ws.swLog("Umschaltung %s → %s gestartet (%s)", from, target, who)
	}
	ws.startSwitchRunner()
	return nil
}

func (ws *WebServer) startSwitchRunner() {
	ws.sw.mu.Lock()
	if ws.sw.run {
		ws.sw.mu.Unlock()
		return
	}
	ws.sw.run = true
	ws.sw.mu.Unlock()
	go func() {
		defer func() {
			ws.sw.mu.Lock()
			ws.sw.run = false
			ws.sw.mu.Unlock()
		}()
		ws.runSwitch()
	}()
}

// switchRestartFn: Stand-PC mit neuer Anbindung neu starten (die Tests
// ersetzen das durch einen Neustart im selben Prozess).
var switchRestartFn = func(ws *WebServer, transport, addr, dial string) error {
	return ws.relinkAndRestart(transport, addr, dial, "Umschaltung")
}

func (ws *WebServer) finishSwitch(errMsg string) {
	now := time.Now()
	ws.sw.mu.Lock()
	j := ws.sw.job
	j.Finished = &now
	j.OK = errMsg == ""
	j.Error = errMsg
	j.SessionToken = ""
	reqID := j.RequestID
	ws.saveSwitchLocked()
	ws.sw.mu.Unlock()
	if errMsg != "" {
		ws.swLogErr(true, "Abgebrochen: %s", errMsg)
		if reqID != 0 {
			ws.link.mu.Lock()
			ws.link.errID, ws.link.errMsg = reqID, errMsg
			ws.link.mu.Unlock()
		}
	} else {
		ws.swLog("Fertig – Gerät und Stand-PC arbeiten mit %s", j.Target)
	}
}

// runSwitch: Zustandsautomat (siehe Dateikopf). Kehrt zurueck, wenn der
// Auftrag fertig ist oder der Stand-PC fuer den naechsten Schritt neu startet.
func (ws *WebServer) runSwitch() {
	for {
		ws.sw.mu.Lock()
		j := ws.sw.job
		if !j.running() {
			ws.sw.mu.Unlock()
			return
		}
		step, target, addr, keep := j.Step, j.Target, j.AdapterAddr, j.KeepAddr
		ws.sw.mu.Unlock()

		switch step {
		case swStepLinkMixed:
			if j.FromMode == target && !j.tcpChange() {
				ws.swSetStep(swStepLinkFinal, false) // Geraet bleibt, nur der Stand-PC aendert sich
				continue
			}
			mixT, mixA, mixD := "tcp", ws.cfg.AdapterAddr, j.mixedDial()
			if ws.needsMixed() {
				mixT, mixA = "tcp+adapter", addr
			}
			if ws.cfg.Transport == mixT && ws.cfg.AdapterAddr == mixA && ws.cfg.TCPDial == mixD {
				ws.swSetStep(swStepDevice, false)
				continue
			}
			ws.swSetStep(swStepDevice, false)
			if mixT == "tcp+adapter" {
				ws.swLog("Stand-PC hört auf WLAN und Adapter %s%s (Neustart des Stand-PC)", addr, dialNote(mixD))
			} else {
				ws.swLog("Stand-PC hört auf WLAN%s (Neustart des Stand-PC)", dialNote(mixD))
			}
			if err := switchRestartFn(ws, mixT, mixA, mixD); err != nil {
				ws.finishSwitch("Stand-PC-Anbindung nicht geändert: " + err.Error())
			}
			return
		case swStepDevice:
			if err := ws.switchDevice(j); err != nil {
				ws.switchFailed(err)
				return
			}
			ws.swSetStep(swStepLinkFinal, false)
		case swStepLinkFinal:
			want := deviceModeLink[target]
			ws.swSetStep(swStepVerify, false)
			a := addr
			if want == "tcp" {
				a = ""
				if keep {
					a = ws.cfg.AdapterAddr // Adresse fuer spaeter behalten
				}
			}
			fd := j.finalDial()
			if ws.cfg.Transport == want && ws.cfg.AdapterAddr == a && ws.cfg.TCPDial == fd {
				continue
			}
			ws.swLog("Stand-PC auf %s umstellen%s (Neustart des Stand-PC)", linkLabel(want), dialNote(fd))
			if err := switchRestartFn(ws, want, a, fd); err != nil {
				ws.finishSwitch("Stand-PC-Anbindung nicht geändert: " + err.Error())
			}
			return
		case swStepVerify:
			cn := ws.waitDevice(switchDeviceWait)
			if cn == nil {
				ws.finishSwitch("Nach dem letzten Neustart des Stand-PC antwortet der Messrahmen nicht")
				return
			}
			if !strings.EqualFold(cn.TransportActive, target) {
				ws.finishSwitch(fmt.Sprintf("Gerät meldet TRANSPORTMODE %s statt %s", cn.TransportActive, target))
				return
			}
			if ft := j.finalTCP(); target != "SERIAL" && cn.TCPMode != "" && !strings.EqualFold(cn.TCPMode, ft) {
				ws.finishSwitch(fmt.Sprintf("Gerät meldet TCPMODE %s statt %s", cn.TCPMode, ft))
				return
			}
			ws.swLog("Messrahmen antwortet über %s", linkLabel(ws.cfg.Transport))
			ws.finishSwitch("")
			return
		default:
			ws.finishSwitch("unbekannter Schritt " + step)
			return
		}
	}
}

// needsMixed: braucht die Umschaltung den Mischbetrieb tcp+adapter?
func (ws *WebServer) needsMixed() bool {
	ws.sw.mu.Lock()
	j := ws.sw.job
	ws.sw.mu.Unlock()
	return !(j.Target == "WLAN" && j.FromMode == "WLAN")
}

func dialNote(dial string) string {
	if dial == "" {
		return ""
	}
	return ", wählt den Messrahmen " + dial + " an"
}

func tcpLabel(m string) string {
	if m == "SERVER" {
		return "Stand-PC verbindet sich (SERVER)"
	}
	return "Gerät verbindet sich (CLIENT)"
}

// switchFailed: Geraet laeuft im zuletzt bestaetigten Modus weiter - den
// Stand-PC passend dazu einstellen (tcp+adapter erreicht jeden Modus).
func (ws *WebServer) switchFailed(err error) {
	ws.sw.mu.Lock()
	changed, origLink, origAddr, origDial := ws.sw.job.Changed, ws.sw.job.OrigLink, ws.sw.job.OrigAddr, ws.sw.job.OrigDial
	ws.sw.mu.Unlock()
	ws.finishSwitch(err.Error())
	if changed || (ws.cfg.Transport == origLink && ws.cfg.AdapterAddr == origAddr && ws.cfg.TCPDial == origDial) {
		return
	}
	// Geraet unveraendert: Stand-PC wieder wie vorher
	ws.swLog("Stand-PC zurück auf %s (Neustart des Stand-PC)", linkLabel(origLink))
	if err := switchRestartFn(ws, origLink, origAddr, origDial); err != nil {
		ws.swLogErr(true, "Stand-PC nicht zurückgestellt: %v", err)
	}
}

func linkLabel(t string) string {
	switch t {
	case "tcp":
		return "WLAN"
	case "tcp+adapter":
		return "WLAN + Adapter"
	case "adapter":
		return "nur Adapter"
	}
	return t
}

// waitDevice: wartet, bis der Messrahmen auf SHOWNET antwortet.
func (ws *WebServer) waitDevice(max time.Duration) *ConfignetTelegram {
	end := time.Now().Add(max)
	for time.Now().Before(end) {
		if cn := ws.freshConfignet(); cn != nil && cn.TransportActive != "" {
			return cn
		}
		time.Sleep(switchPoll)
	}
	return nil
}

// switchDevice: Geraet ueber HYBRID zum Ziel bringen; die Richtung des
// WLAN-Verbindungsaufbaus (TCPMODE) geht mit dem ersten Schritt mit.
func (ws *WebServer) switchDevice(j *switchJob) error {
	target := j.Target
	cn := ws.waitDevice(switchDeviceWait)
	if cn == nil {
		return errors.New("Messrahmen antwortet nicht – Gerät unverändert")
	}
	if ws.usesAdapterNow() && !ws.deviceState.AdapterConnected() {
		return fmt.Errorf("Adapter %s nicht erreichbar – Gerät unverändert", ws.cfg.AdapterAddr)
	}
	for i := 0; i < 4; i++ {
		cur := strings.ToUpper(cn.TransportActive)
		ws.sw.mu.Lock()
		tcpCh, tcpMode, dial := j.tcpChange(), j.TCPMode, j.TCPDial
		ws.sw.mu.Unlock()
		if cur == target && !tcpCh {
			return nil
		}
		next := cur
		if cur != target {
			next = "HYBRID"
			if cur == "HYBRID" {
				next = target
			}
		}
		var extra []string
		if tcpCh {
			if tcpMode == "SERVER" {
				if _, port, err := net.SplitHostPort(dial); err == nil && (cn.ListenPort == nil || strconv.Itoa(*cn.ListenPort) != port) {
					extra = append(extra, "SET LISTENPORT="+port)
				}
			}
			extra = append(extra, "SET TCPMODE="+tcpMode)
		}
		if err := ws.switchDeviceStep(cur, next, target, extra); err != nil {
			return err
		}
		ws.sw.mu.Lock()
		if tcpCh {
			j.TCPDone = true
			ws.sw.job.TCPDone = true
		}
		ws.sw.mu.Unlock()
		ws.swSetStep(swStepDevice, true)
		if cn = ws.waitDevice(switchDeviceWait); cn == nil {
			return errors.New("Messrahmen antwortet nach der Bestätigung nicht mehr")
		}
	}
	return errors.New("Ziel nach drei Schritten nicht erreicht")
}

func (ws *WebServer) usesAdapterNow() bool { return ws.cfg.usesAdapter() }

// modeReady: steht der Weg, den der naechste Schritt braucht? Liefert den
// Weg fuer NET CONFIRM ("" = noch nicht bereit) und eine Beschreibung des
// Fehlenden.
func (ws *WebServer) modeReady(mode, target string, since time.Time) (path, missing string) {
	alive := ws.deviceState.AliveSince(since)
	tcp := ws.deviceState.TCPSince(since)
	needAlive := mode == "SERIAL" || (mode == "HYBRID" && target != "WLAN")
	needTCP := mode == "WLAN" || (mode == "HYBRID" && target != "SERIAL")
	var miss []string
	if needAlive && !alive {
		miss = append(miss, "kein Lebenszeichen über den Adapter (Adresse, LINKBAUD, Verkabelung prüfen)")
	}
	if needTCP && !tcp {
		miss = append(miss, "keine WLAN-Verbindung des Geräts (SSID/PASS/HOST/PORT prüfen)")
	}
	if len(miss) > 0 {
		return "", strings.Join(miss, "; ")
	}
	if needAlive {
		return PathAdapter, ""
	}
	return PathTCP, ""
}

// switchDeviceStep: ein Wechsel des TRANSPORTMODE (und/oder der Befehle in
// extra, z.B. SET TCPMODE) mit Neustart und Bestaetigung ueber den neuen Weg.
func (ws *WebServer) switchDeviceStep(cur, next, target string, extra []string) error {
	cmds := append([]string(nil), extra...)
	if next != cur {
		ws.swLog("Gerät: TRANSPORTMODE %s → %s", cur, next)
		cmds = append(cmds, "SET TRANSPORTMODE="+next)
	}
	for _, c := range extra {
		ws.swLog("Gerät: %s", c)
	}
	for _, c := range cmds {
		lines, err := ws.cmds.SendCommand(c, 0)
		if err != nil {
			return fmt.Errorf("%s: %v – Gerät unverändert bis zum Neustart", c, err)
		}
		if msg := firstError(lines); msg != "" {
			return fmt.Errorf("%s abgelehnt: %s – Gerät unverändert bis zum Neustart", c, msg)
		}
	}
	rebootAt := time.Now()
	ws.swLog("Gerät startet neu …")
	ws.cmds.SendCommand("REBOOT", time.Second) // Antwort kommt evtl. nicht mehr an
	// die WLAN-Verbindung von vor dem Neustart ist tot - sofort schliessen,
	// damit die Anwahl (TCPMODE=SERVER) nicht erst auf Keepalive wartet
	if ws.cmds.link.DropPath(PathTCP) {
		log.Printf("Umschaltung: WLAN-Verbindung von vor dem Neustart geschlossen")
	}
	time.Sleep(switchRebootPause)

	end := rebootAt.Add(switchModeWait)
	missing := ""
	for time.Now().Before(end) {
		path, miss := ws.modeReady(next, target, rebootAt)
		missing = miss
		if path != "" {
			cn := ws.freshConfignet()
			// net_confirm_deadline_s fehlt bei abgeschnittenem confignet
			// (Firmware 4.27, HYBRID) - nach unserem REBOOT mit neuem Modus und
			// net_pending laeuft das Bestaetigungsfenster in jedem Fall
			if cn != nil && strings.EqualFold(cn.TransportActive, next) && cn.NetPending {
				ws.swLog("Gerät läuft mit %s%s, neuer Weg steht – bestätige über %s", next, tcpModeNote(cn), map[string]string{PathAdapter: "den Adapter", PathTCP: "WLAN"}[path])
				lines, err := ws.cmds.SendCommandVia(path, "NET CONFIRM", 0)
				if err == nil && firstError(lines) == "" {
					if cn2 := ws.freshConfignet(); cn2 != nil && !cn2.NetPending {
						ws.swLog("Bestätigt: Gerät bleibt auf %s", next)
						return nil
					}
				}
				missing = "NET CONFIRM nicht angenommen"
				if err != nil {
					missing += ": " + err.Error()
				} else if m := firstError(lines); m != "" {
					missing += ": " + m
				}
			} else if cn != nil && !cn.NetPending && strings.EqualFold(cn.TransportActive, cur) && time.Since(rebootAt) > 30*time.Second {
				missing = "Gerät hat den neuen Modus nicht übernommen"
				break
			}
		}
		time.Sleep(switchPoll)
	}
	if strings.Contains(missing, "keine WLAN-Verbindung") {
		if cn := ws.deviceState.Snapshot().Confignet; cn != nil && cn.WifiIP != "" && cn.WifiIP != "none" {
			if strings.EqualFold(cn.TCPMode, "server") {
				missing += fmt.Sprintf(" – das Gerät ist im WLAN (%s), der Stand-PC erreicht es aber nicht: Adresse/LISTENPORT prüfen", cn.WifiIP)
			} else {
				missing += fmt.Sprintf(" – das Gerät ist im WLAN (%s), erreicht aber den Stand-PC unter %s:%d nicht: HOST/PORT prüfen", cn.WifiIP, cn.Host, cn.Port)
			}
		}
	}
	ws.swLogErr(true, "%s mit %s nicht erreicht (%s) – keine Bestätigung, das Gerät springt von selbst auf %s zurück", next, next, missing, cur)
	// Ruecksprung abwarten, damit die Meldung stimmt und der Stand-PC das
	// Geraet danach wieder erreicht
	back := rebootAt.Add(switchModeWait + switchRollback)
	for time.Now().Before(back) {
		if cn := ws.freshConfignet(); cn != nil && strings.EqualFold(cn.TransportActive, cur) && !cn.NetPending {
			return fmt.Errorf("Wechsel auf %s fehlgeschlagen (%s) – Gerät wieder auf %s", next, missing, cur)
		}
		time.Sleep(switchPoll * 2)
	}
	return fmt.Errorf("Wechsel auf %s fehlgeschlagen (%s), Rücksprung auf %s nicht bestätigt – Gerät prüfen", next, missing, cur)
}

func tcpModeNote(cn *ConfignetTelegram) string {
	if cn.TCPMode == "" {
		return ""
	}
	return " (TCPMODE " + strings.ToUpper(cn.TCPMode) + ")"
}

func firstError(lines []json.RawMessage) string {
	for _, l := range lines {
		var h struct {
			Type string `json:"type"`
			Msg  string `json:"msg"`
		}
		if json.Unmarshal(l, &h) == nil && h.Type == "error" {
			return h.Msg
		}
	}
	return ""
}

// ── Admin-Oberflaeche ────────────────────────────────────────────────────────

// handleAdminSwitchGet: Auftrag (laufend oder zuletzt) und aktueller Stand.
func (ws *WebServer) handleAdminSwitchGet(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{
		"job":          ws.switchSnapshot(),
		"link":         ws.cfg.Transport,
		"adapter_addr": ws.cfg.AdapterAddr,
		"tcp_dial":     ws.cfg.TCPDial,
		"lane":         ws.cfg.LaneNo,
	}
	if cn := ws.deviceState.Snapshot().Confignet; cn != nil {
		dev := map[string]any{"transport": cn.Transport, "transport_active": cn.TransportActive,
			"net_pending": cn.NetPending, "wlan": strings.TrimSpace(cn.SSID) != ""}
		if cn.TCPMode != "" { // Firmware ab 4.30.0
			dev["tcp_mode"] = strings.ToUpper(cn.TCPMode)
			if cn.ListenPort != nil {
				dev["listen_port"] = *cn.ListenPort
			}
			ip := cn.IP
			if cn.StaticIP == 0 || ip == "" {
				ip = cn.WifiIP
			}
			if ip == "none" {
				ip = ""
			}
			dev["ip"] = ip
			dev["static_ip"] = cn.StaticIP != 0
		}
		// Pruefungen je Ziel und WLAN-Verbindungsaufbau (Anzeige vor dem Start)
		checks := map[string]any{}
		for _, t := range []string{"WLAN", "HYBRID"} {
			for _, m := range []string{"CLIENT", "SERVER"} {
				e, w := ws.switchChecks(t, m, cn)
				checks[t+"/"+m] = map[string]any{"errors": e, "warnings": w}
			}
		}
		dev["checks"] = checks
		out["device"] = dev
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

// handleAdminSwitchStart: POST {target, adapter_addr}.
func (ws *WebServer) handleAdminSwitchStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Target      string `json:"target"`
		AdapterAddr string `json:"adapter_addr"`
		TCPMode     string `json:"tcp_mode"`
		TCPDial     string `json:"tcp_dial"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "ungueltiger Body", http.StatusBadRequest)
		return
	}
	token, exp := "", time.Time{}
	if c, err := r.Cookie(adminSessionCookie); err == nil {
		ws.mu.Lock()
		exp = ws.adminSessions[c.Value]
		ws.mu.Unlock()
		token = c.Value
	}
	if err := ws.StartTransportSwitch(body.Target, body.AdapterAddr, body.TCPMode, body.TCPDial, "Admin-Oberfläche", token, exp, 0); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	ws.handleAdminSwitchGet(w, r)
}

// switchReport: Kurzfassung fuer den Server (LinkReport.Switch).
type switchReport struct {
	Target  string `json:"target"`
	Running bool   `json:"running"`
	OK      bool   `json:"ok"`
	Msg     string `json:"msg,omitempty"`
	Error   string `json:"error,omitempty"`
}

func (ws *WebServer) switchReportNow() *switchReport {
	j := ws.switchSnapshot()
	if j == nil || (!j.running() && time.Since(*j.Finished) > 10*time.Minute) {
		return nil
	}
	rep := &switchReport{Target: j.Target, Running: j.running(), OK: j.OK, Error: j.Error}
	if n := len(j.Log); n > 0 {
		rep.Msg = j.Log[n-1].Msg
	}
	return rep
}

// linkModeOf: TRANSPORTMODE, zu dem eine Anbindung des Stand-PC passt
// ("" = USB-Varianten ohne Geraete-Umschaltung).
func linkModeOf(transport string) string {
	for m, t := range deviceModeLink {
		if t == transport {
			return m
		}
	}
	return ""
}
