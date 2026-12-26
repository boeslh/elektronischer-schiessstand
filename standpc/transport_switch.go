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
// Der Auftrag steht in <shot_log_dir>/transport_switch_laneNN.json und wird
// nach jedem Neustart des Stand-PC fortgesetzt. Die Admin-Anmeldung, die den
// Auftrag gestartet hat, wird mitgesichert, damit die Seite den Fortschritt
// ohne neue Anmeldung weiter anzeigen kann.

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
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
	// KeepAddr: bei WLAN die Adapter-Adresse in der Konfiguration behalten
	// (Admin-Oberflaeche); Auftraege des Servers setzen genau ihre Adresse
	KeepAddr bool `json:"keep_addr,omitempty"`
	// Anmeldung der Admin-Oberflaeche ueber den Neustart retten
	SessionToken string    `json:"session_token,omitempty"`
	SessionExp   time.Time `json:"session_exp,omitempty"`
}

func (j *switchJob) running() bool { return j != nil && j.Finished == nil }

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

// StartTransportSwitch: Auftrag anlegen und starten. adapterAddr leer = die
// bisherige Adresse.
func (ws *WebServer) StartTransportSwitch(target, adapterAddr, who, token string, tokenExp time.Time, reqID int64) error {
	target = strings.ToUpper(strings.TrimSpace(target))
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
	if target != "SERIAL" && strings.TrimSpace(cn.SSID) == "" {
		return errors.New("Am Gerät ist kein WLAN eingerichtet (SSID leer) – für " + target + " zuerst SSID/PASS setzen")
	}
	if from == target && ws.cfg.Transport == deviceModeLink[target] && (!needAdapter || ws.cfg.AdapterAddr == adapterAddr) {
		return errors.New("Gerät und Stand-PC sind bereits auf " + target)
	}
	j := &switchJob{
		Target: target, AdapterAddr: adapterAddr, OrigLink: ws.cfg.Transport, OrigAddr: ws.cfg.AdapterAddr,
		FromMode: from, Step: swStepLinkMixed, Started: time.Now(), Who: who, RequestID: reqID, KeepAddr: reqID == 0,
		SessionToken: token, SessionExp: tokenExp,
	}
	ws.sw.mu.Lock()
	ws.sw.job = j
	ws.saveSwitchLocked()
	ws.sw.mu.Unlock()
	ws.swLog("Umschaltung %s → %s gestartet (%s)", from, target, who)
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
var switchRestartFn = func(ws *WebServer, transport, addr string) error {
	return ws.relinkAndRestart(transport, addr, "Umschaltung")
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
			if j.FromMode == target {
				ws.swSetStep(swStepLinkFinal, false) // Geraet bleibt, nur der Stand-PC aendert sich
				continue
			}
			if ws.cfg.Transport == "tcp+adapter" && ws.cfg.AdapterAddr == addr || !ws.needsMixed() {
				ws.swSetStep(swStepDevice, false)
				continue
			}
			ws.swSetStep(swStepDevice, false)
			ws.swLog("Stand-PC hört auf WLAN und Adapter %s (Neustart des Stand-PC)", addr)
			if err := switchRestartFn(ws, "tcp+adapter", addr); err != nil {
				ws.finishSwitch("Stand-PC-Anbindung nicht geändert: " + err.Error())
			}
			return
		case swStepDevice:
			if err := ws.switchDevice(target); err != nil {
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
			if ws.cfg.Transport == want && ws.cfg.AdapterAddr == a {
				continue
			}
			ws.swLog("Stand-PC auf %s umstellen (Neustart des Stand-PC)", linkLabel(want))
			if err := switchRestartFn(ws, want, a); err != nil {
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

// switchFailed: Geraet laeuft im zuletzt bestaetigten Modus weiter - den
// Stand-PC passend dazu einstellen (tcp+adapter erreicht jeden Modus).
func (ws *WebServer) switchFailed(err error) {
	ws.sw.mu.Lock()
	changed, origLink, origAddr := ws.sw.job.Changed, ws.sw.job.OrigLink, ws.sw.job.OrigAddr
	ws.sw.mu.Unlock()
	ws.finishSwitch(err.Error())
	if changed || (ws.cfg.Transport == origLink && ws.cfg.AdapterAddr == origAddr) {
		return
	}
	// Geraet unveraendert: Stand-PC wieder wie vorher
	ws.swLog("Stand-PC zurück auf %s (Neustart des Stand-PC)", linkLabel(origLink))
	if err := switchRestartFn(ws, origLink, origAddr); err != nil {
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

// switchDevice: Geraet ueber HYBRID zum Ziel bringen.
func (ws *WebServer) switchDevice(target string) error {
	cn := ws.waitDevice(switchDeviceWait)
	if cn == nil {
		return errors.New("Messrahmen antwortet nicht – Gerät unverändert")
	}
	if ws.usesAdapterNow() && !ws.deviceState.AdapterConnected() {
		return fmt.Errorf("Adapter %s nicht erreichbar – Gerät unverändert", ws.cfg.AdapterAddr)
	}
	for i := 0; i < 3; i++ {
		cur := strings.ToUpper(cn.TransportActive)
		if cur == target {
			return nil
		}
		next := "HYBRID"
		if cur == "HYBRID" {
			next = target
		}
		if err := ws.switchDeviceStep(cur, next, target); err != nil {
			return err
		}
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

// switchDeviceStep: ein Wechsel des TRANSPORTMODE mit Neustart und
// Bestaetigung ueber den neuen Weg.
func (ws *WebServer) switchDeviceStep(cur, next, target string) error {
	ws.swLog("Gerät: TRANSPORTMODE %s → %s", cur, next)
	lines, err := ws.cmds.SendCommand("SET TRANSPORTMODE="+next, 0)
	if err != nil {
		return fmt.Errorf("SET TRANSPORTMODE=%s: %v – Gerät unverändert", next, err)
	}
	if msg := firstError(lines); msg != "" {
		return fmt.Errorf("SET TRANSPORTMODE=%s abgelehnt: %s – Gerät unverändert", next, msg)
	}
	rebootAt := time.Now()
	ws.swLog("Gerät startet neu …")
	ws.cmds.SendCommand("REBOOT", time.Second) // Antwort kommt evtl. nicht mehr an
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
				ws.swLog("Gerät läuft mit %s, neuer Weg steht – bestätige über %s", next, map[string]string{PathAdapter: "den Adapter", PathTCP: "WLAN"}[path])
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
		"lane":         ws.cfg.LaneNo,
	}
	if cn := ws.deviceState.Snapshot().Confignet; cn != nil {
		out["device"] = map[string]any{"transport": cn.Transport, "transport_active": cn.TransportActive,
			"net_pending": cn.NetPending, "wlan": strings.TrimSpace(cn.SSID) != ""}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

// handleAdminSwitchStart: POST {target, adapter_addr}.
func (ws *WebServer) handleAdminSwitchStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Target      string `json:"target"`
		AdapterAddr string `json:"adapter_addr"`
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
	if err := ws.StartTransportSwitch(body.Target, body.AdapterAddr, "Admin-Oberfläche", token, exp, 0); err != nil {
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
