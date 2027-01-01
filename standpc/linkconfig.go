package main

// linkconfig.go: Anbindung der Messplatine (transport / adapter_addr) zur
// Laufzeit aendern - ueber die Admin-Oberflaeche des Stand-PCs oder als
// Auftrag der Server-Oberflaeche (Einstellungen -> Anbindung der
// Messplatinen).
//
// Ablauf: Die Aenderung wird in die Konfigurationsdatei des Stands
// geschrieben (config.json bzw. config-laneNN.json, uebrige Eintraege und
// ihre Reihenfolge bleiben erhalten, die vorherige Fassung als .bak).
// Danach beendet sich der Stand-PC geordnet mit Exit-Code 3 - systemd
// startet den Dienst wegen Restart=on-failure neu (RestartSec, Standard
// 10 s). So braucht es keinen root-Helfer zum Neustarten.
//
// Auftraege des Servers kommen als Antwort auf den Live-Status
// (PUT /api/lanes/{n}/livestate, alle 3 s): Der Stand-PC meldet seine
// aktuelle Anbindung mit, der Server antwortet mit einem offenen Auftrag.
// Der Stand-PC holt ihn also selbst ab - der Server braucht keinen
// (ungeschuetzten) Zugriff auf den Stand-PC.

import (
	"bytes"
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
	"sync/atomic"
	"time"
)

// restartRequested: main() beendet sich danach mit Exit-Code 3 (Neustart
// durch systemd).
var restartRequested atomic.Bool

const restartExitCode = 3

var linkTransports = map[string]bool{"serial": true, "tcp": true, "both": true, "adapter": true, "tcp+adapter": true}

// LinkReport geht mit dem Live-Status an den Server.
type LinkReport struct {
	Transport   string `json:"transport"`
	AdapterAddr string `json:"adapter_addr,omitempty"`
	TCPDial     string `json:"tcp_dial,omitempty"` // Messrahmen im WLAN-Server-Modus (tcp.go)
	Editable    bool   `json:"editable"`
	Restart     bool   `json:"restart"` // Neustart durch systemd moeglich
	Reason      string `json:"reason,omitempty"`
	ConfigFile  string `json:"config_file,omitempty"`
	ServerKey   bool   `json:"server_key"`         // server_psk_hex eingerichtet
	Frame       *bool  `json:"frame,omitempty"`    // Messrahmen erreichbar (linkstate.go FrameConnected)
	ErrorID     int64  `json:"error_id,omitempty"` // Auftrag, der nicht ausgefuehrt werden konnte
	Error       string `json:"error,omitempty"`
	// Switch: automatische Umschaltung des Uebertragungswegs (transport_switch.go)
	Switch *switchReport `json:"switch,omitempty"`
}

// LinkRequest kommt als Antwort auf den Live-Status vom Server.
type LinkRequest struct {
	ID          int64  `json:"id"`
	Transport   string `json:"transport"`
	AdapterAddr string `json:"adapter_addr"`
	// TCPDial: Adresse des Messrahmens im WLAN-Server-Modus ("" = Geraet
	// verbindet sich wie bisher selbst, nil = unveraendert lassen)
	TCPDial *string `json:"tcp_dial,omitempty"`
}

type linkCfgState struct {
	mu       sync.Mutex
	cfgPath  string
	busyID   int64 // Auftrag wird gerade ausgefuehrt (Neustart laeuft)
	errID    int64
	errMsg   string
	applying bool
}

// underSystemd: systemd setzt INVOCATION_ID fuer jeden Dienststart.
func underSystemd() bool { return os.Getenv("INVOCATION_ID") != "" }

// validateLink prueft eine gewuenschte Anbindung (gleiche Regeln wie loadConfig).
func validateLink(transport, addr string) error {
	if !linkTransports[transport] {
		return fmt.Errorf("Transport muss serial, tcp, both, adapter oder tcp+adapter sein, nicht %q", transport)
	}
	if transport == "adapter" || transport == "tcp+adapter" || addr != "" {
		host, port, err := net.SplitHostPort(addr)
		if err != nil || host == "" {
			return fmt.Errorf("Adapter-Adresse muss IP:Port sein (z.B. 192.168.9.71:1000), nicht %q", addr)
		}
		if p, err := strconv.Atoi(port); err != nil || p < 1 || p > 65535 {
			return fmt.Errorf("ungueltiger Port %q", port)
		}
	}
	return nil
}

// usesTCP: Anbindung mit WLAN-Weg (Listener/Anwahl, tcp.go)?
func usesTCP(transport string) bool {
	return transport == "tcp" || transport == "both" || transport == "tcp+adapter"
}

// validateLinkDial: Anwahl-Adresse (tcp_dial) passt zur Anbindung.
func validateLinkDial(transport, dial string) error {
	if dial == "" {
		return nil
	}
	if !usesTCP(transport) {
		return fmt.Errorf("Die Adresse des Messrahmens (WLAN-Server-Modus) gilt nur mit WLAN, nicht mit %q", transport)
	}
	return validateDialAddr(dial)
}

func (ws *WebServer) linkReport() LinkReport {
	rep := LinkReport{Transport: ws.cfg.Transport, AdapterAddr: ws.cfg.AdapterAddr, TCPDial: ws.cfg.TCPDial, ServerKey: len(ws.serverPSK) > 0}
	ws.link.mu.Lock()
	rep.ConfigFile = ws.link.cfgPath
	rep.ErrorID, rep.Error = ws.link.errID, ws.link.errMsg
	ws.link.mu.Unlock()
	rep.Editable, rep.Restart, rep.Reason = ws.linkEditable()
	rep.Switch = ws.switchReportNow()
	if ws.deviceState != nil {
		f := ws.deviceState.FrameConnected()
		rep.Frame = &f
	}
	return rep
}

// linkEditable: Darf die Anbindung hier geaendert werden?
func (ws *WebServer) linkEditable() (editable, restart bool, reason string) {
	path := ws.link.cfgPath
	if path == "" {
		return false, false, "Konfigurationsdatei unbekannt"
	}
	sd := underSystemd()
	if !sd && ws.cfg.Standalone {
		// eingebauter Stand-PC der Android-App: die App schreibt die
		// Konfiguration bei jedem Start neu
		return false, false, "Stand-PC der App – Adapter bzw. Adresse des Messrahmens in den Einstellungen der App eintragen"
	}
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return false, false, "Konfigurationsdatei nicht beschreibbar: " + err.Error()
	}
	f.Close()
	if !sd {
		return true, false, "Stand-PC läuft nicht als systemd-Dienst – Änderung wirkt erst nach einem Neustart von Hand"
	}
	return true, true, ""
}

// applyLink schreibt die neue Anbindung in die Konfigurationsdatei und
// loest (unter systemd) den Neustart aus. restart=false: nur gespeichert.
func (ws *WebServer) applyLink(transport, addr, dial, who string) (restart bool, err error) {
	transport = strings.TrimSpace(transport)
	addr = strings.TrimSpace(addr)
	dial = strings.TrimSpace(dial)
	if err := validateLink(transport, addr); err != nil {
		return false, err
	}
	if err := validateLinkDial(transport, dial); err != nil {
		return false, err
	}
	editable, canRestart, reason := ws.linkEditable()
	if !editable {
		return false, errors.New(reason)
	}
	ws.link.mu.Lock()
	defer ws.link.mu.Unlock()
	if ws.link.applying {
		return false, errors.New("Änderung wird bereits übernommen, Stand-PC startet neu")
	}
	if err := rewriteConfigLink(ws.link.cfgPath, transport, addr, dial); err != nil {
		return false, err
	}
	log.Printf("Anbindung geaendert (%s): transport=%s adapter_addr=%q tcp_dial=%q -> %s", who, transport, addr, dial, ws.link.cfgPath)
	if !canRestart {
		return false, nil
	}
	ws.restartForLinkLocked()
	return true, nil
}

// relinkAndRestart: Anbindung ohne die Pruefungen von applyLink schreiben
// und neu starten (Umschaltung, transport_switch.go - die prueft vorher).
func (ws *WebServer) relinkAndRestart(transport, addr, dial, who string) error {
	if err := validateLink(transport, addr); err != nil {
		return err
	}
	if err := validateLinkDial(transport, dial); err != nil {
		return err
	}
	if _, canRestart, reason := ws.linkEditable(); !canRestart {
		return errors.New(reason)
	}
	ws.link.mu.Lock()
	defer ws.link.mu.Unlock()
	if ws.link.applying {
		return errors.New("Stand-PC startet bereits neu")
	}
	if err := rewriteConfigLink(ws.link.cfgPath, transport, addr, dial); err != nil {
		return err
	}
	log.Printf("Anbindung geaendert (%s): transport=%s adapter_addr=%q tcp_dial=%q -> %s", who, transport, addr, dial, ws.link.cfgPath)
	ws.restartForLinkLocked()
	return nil
}

// selbstBeenden bricht den Haupt-Kontext ab (gesetzt in main).
var selbstBeenden func()

// restartForLinkLocked: geordnet beenden, systemd startet neu (unter ws.link.mu).
func (ws *WebServer) restartForLinkLocked() {
	ws.link.applying = true
	restartRequested.Store(true)
	go func() {
		time.Sleep(800 * time.Millisecond) // Antwort an den Browser/Server noch zustellen
		log.Printf("Neustart des Stand-PCs fuer die neue Anbindung (Exit-Code %d, systemd startet neu)", restartExitCode)
		if selbstBeenden != nil {
			selbstBeenden() // geordnet beenden wie bei systemctl stop
		}
		time.Sleep(15 * time.Second)
		os.Exit(restartExitCode) // falls das geordnete Beenden haengt
	}()
}

// handleServerLinkRequest: Auftrag aus der Antwort auf den Live-Status.
func (ws *WebServer) handleServerLinkRequest(req *LinkRequest) {
	if req == nil || req.ID == 0 {
		return
	}
	ws.link.mu.Lock()
	skip := ws.link.applying || ws.link.busyID == req.ID || ws.link.errID == req.ID
	ws.link.mu.Unlock()
	dial := ws.cfg.TCPDial
	if req.TCPDial != nil {
		dial = strings.TrimSpace(*req.TCPDial)
	}
	if !usesTCP(req.Transport) {
		dial = ""
	}
	if skip || ws.SwitchRunning() || (req.Transport == ws.cfg.Transport && req.AdapterAddr == ws.cfg.AdapterAddr && dial == ws.cfg.TCPDial) {
		return
	}
	ws.link.mu.Lock()
	ws.link.busyID = req.ID
	ws.link.mu.Unlock()
	// Wechsel des Uebertragungswegs (WLAN/HYBRID/SERIAL) bei erreichbarem
	// Geraet automatisch mit umstellen (transport_switch.go); ist das Geraet
	// nicht erreichbar (z.B. falsche Adapter-Adresse), nur die Anbindung
	// des Stand-PC aendern wie bisher.
	if mode := linkModeOf(req.Transport); mode != "" && ws.deviceState != nil {
		tcpMode := "" // unveraendert
		if req.TCPDial != nil && mode != "SERIAL" {
			tcpMode = map[bool]string{true: "SERVER", false: "CLIENT"}[dial != ""]
		}
		if cn := ws.deviceState.Snapshot().Confignet; cn != nil && cn.TransportActive != "" &&
			ws.deviceState.FrameConnected() && (!strings.EqualFold(cn.TransportActive, mode) ||
			(tcpMode != "" && cn.TCPMode != "" && !strings.EqualFold(cn.TCPMode, tcpMode))) {
			if err := ws.StartTransportSwitch(mode, req.AdapterAddr, tcpMode, dial, "Server", "", time.Time{}, req.ID); err != nil {
				log.Printf("Umschaltung vom Server nicht gestartet: %v", err)
				ws.link.mu.Lock()
				ws.link.errID, ws.link.errMsg = req.ID, err.Error()
				ws.link.mu.Unlock()
			}
			return
		}
	}
	if _, err := ws.applyLink(req.Transport, req.AdapterAddr, dial, "Server"); err != nil {
		log.Printf("Anbindung vom Server nicht uebernommen: %v", err)
		ws.link.mu.Lock()
		ws.link.errID, ws.link.errMsg = req.ID, err.Error()
		ws.link.mu.Unlock()
	}
}

// rewriteConfigLink setzt transport/adapter_addr/tcp_dial in der JSON-Datei;
// die uebrigen Eintraege bleiben in ihrer Reihenfolge erhalten. Leere
// Adressen entfernen den Eintrag.
func rewriteConfigLink(path, transport, addr, dial string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	keys, vals, err := orderedTopLevel(data)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	set := func(k string, v any) {
		raw, _ := json.Marshal(v)
		for i := range keys {
			if keys[i] == k {
				vals[i] = raw
				return
			}
		}
		keys = append(keys, k)
		vals = append(vals, raw)
	}
	setOrDrop := func(k, v string) {
		if v != "" {
			set(k, v)
			return
		}
		for i := range keys { // leer = Eintrag entfernen
			if keys[i] == k {
				keys = append(keys[:i], keys[i+1:]...)
				vals = append(vals[:i], vals[i+1:]...)
				return
			}
		}
	}
	set("transport", transport)
	setOrDrop("adapter_addr", addr)
	setOrDrop("tcp_dial", dial)

	var buf bytes.Buffer
	buf.WriteString("{")
	for i, k := range keys {
		if i > 0 {
			buf.WriteString(",")
		}
		kb, _ := json.Marshal(k)
		buf.Write(kb)
		buf.WriteString(":")
		buf.Write(vals[i])
	}
	buf.WriteString("}")
	var out bytes.Buffer
	if err := json.Indent(&out, buf.Bytes(), "", "  "); err != nil {
		return err
	}
	out.WriteString("\n")
	// Probe: laedt die neue Datei fehlerfrei?
	var probe Config
	if err := json.Unmarshal(out.Bytes(), &probe); err != nil {
		return err
	}

	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	_ = os.WriteFile(path+".bak", data, st.Mode().Perm())
	tmp := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".tmp")
	if err := os.WriteFile(tmp, out.Bytes(), st.Mode().Perm()); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// orderedTopLevel liest die Schluessel eines JSON-Objekts in Dateireihenfolge.
func orderedTopLevel(data []byte) ([]string, []json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return nil, nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, nil, errors.New("kein JSON-Objekt")
	}
	var keys []string
	var vals []json.RawMessage
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		k, ok := t.(string)
		if !ok {
			return nil, nil, errors.New("ungueltiger Schluessel")
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, nil, err
		}
		keys = append(keys, k)
		vals = append(vals, v)
	}
	return keys, vals, nil
}

// ── Admin-Oberflaeche ────────────────────────────────────────────────────────

func (ws *WebServer) handleAdminLinkGet(w http.ResponseWriter, r *http.Request) {
	rep := ws.linkReport()
	out := map[string]any{"link": rep}
	if ws.deviceState != nil {
		out["lane"] = ws.cfg.LaneNo
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

func (ws *WebServer) handleAdminLinkSet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Transport   string `json:"transport"`
		AdapterAddr string `json:"adapter_addr"`
		TCPDial     string `json:"tcp_dial"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "ungueltiger Body: "+err.Error(), http.StatusBadRequest)
		return
	}
	if !usesTCP(strings.TrimSpace(body.Transport)) {
		body.TCPDial = ""
	}
	if ws.SwitchRunning() {
		http.Error(w, "Es läuft gerade eine automatische Umschaltung", http.StatusConflict)
		return
	}
	if strings.TrimSpace(body.Transport) == ws.cfg.Transport && strings.TrimSpace(body.AdapterAddr) == ws.cfg.AdapterAddr &&
		strings.TrimSpace(body.TCPDial) == ws.cfg.TCPDial {
		http.Error(w, "keine Änderung", http.StatusBadRequest)
		return
	}
	restart, err := ws.applyLink(body.Transport, body.AdapterAddr, body.TCPDial, "Admin-Oberflaeche")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "restart": restart})
}
