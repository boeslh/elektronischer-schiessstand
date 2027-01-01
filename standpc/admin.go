// ============================================================================
// admin.go – passwortgeschuetzte Admin-GUI direkt auf dem Stand-PC (Plan
// Phase C, siehe protokoll-referenz.md Firmware Rev 4.11.2). Erlaubt
// Kalibrierung + Konfigurationsaenderungen auch im Offline-Betrieb, da die
// Befehle lokal vom Stand-PC ausgehen statt vom Server ferngesteuert zu
// werden. Das Passwort wird zentral vom Server gesetzt und per
// PUT /api/admin-password-hash gepusht (siehe web.go
// handlePutAdminPasswordHash) - hier wird nur noch der bcrypt-Hash geprueft.
// ============================================================================
package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

//go:embed web/admin.html
var adminHTML []byte

const adminSessionCookie = "standpc_admin_session"
const adminSessionTTL = 12 * time.Hour

// adminConfigKey beschreibt eine SET-Konfigurationszeile fuer die generische
// Key/Value-Tabelle der Admin-GUI (siehe protokoll-referenz.md Abschnitt 5.2)
// - EIN Eingabefeld + "Speichern" je Zeile, kein Sonderformular je Parameter.
type adminConfigKey struct {
	Key     string `json:"key"`
	Range   string `json:"range"`
	Default string `json:"default"`
	Reboot  bool   `json:"reboot"`
	Desc    string `json:"desc"`
}

// adminConfigKeys: Betriebsparameter (wirken sofort, kein Reboot noetig).
var adminConfigKeys = []adminConfigKey{
	{"LANE", "1-999", "1", false, "Bahnnummer"},
	{"DEBOUNCE", "10-5000 (ms)", "100", false, "Sperrzeit NACH einem gueltigen Schuss"},
	{"REJECTLOCK", "0-2000 (ms)", "5", false, "Sperrzeit NACH einem Reject (z.B. Muendungsknall) - bewusst kurz, siehe DEBOUNCE"},
	{"WINDOW", "1-50 (ms)", "1", false, "Mindest-Sammelfenster"},
	{"DEBUG", "0-3", "0", false, "3 = zusaetzliche Diagnosefelder"},
	{"OUTLIER", "0-500000 (0.001mm)", "5000", false, "Schwelle fuer pos_res_um in clean-Bewertung (nur ALGO=CLASSIC)"},
	{"RADIUS", "0-500000 (0.001mm)", "4000", false, "Umkreis fuer cluster_hits (nur ALGO=CLASSIC)"},
	{"MINCLUSTER", "0-20", "2", false, "Mindest-cluster_hits fuer clean (nur ALGO=CLASSIC)"},
	{"MAXPRECISION", "0-500000 (0.001mm)", "2000", false, "Max. precision_um fuer clean (nur ALGO=CLASSIC)"},
	{"MINMICS", "3-6", "5", false, "Mindestzahl Mics, sonst reject"},
	{"TDOA", "100-5000 (us)", "750", false, "Geometrie-Plausibilitaetsfenster"},
	{"ALGO", "CLASSIC|RIM", "CLASSIC", false, "Rechenweg - CLASSIC: Dreier-Kombinationen + Cluster, RIM: Ausgleichsrechnung mit Lochrand-Modell (ab Firmware 4.21.0 nur noch der Rechenweg, die Erfassung waehlt BUFFER)"},
	{"BUFFER", "0|1", "0 (bei ALGO=RIM ohne gespeicherten Wert 1)", false, "Erfassung: 0 = Sammelfenster ab der ersten Mic-Flanke, 1 = Piezo loest aus, Flanken rueckwirkend aus dem Ringpuffer (robust gegen Muendungsknall). Danach neu kalibrieren (ab Firmware 4.21.0)"},
	{"PELLETR", "0.0-10.0 (mm)", "2.25", false, "Akustischer Lochrand-Radius fuer ALGO=RIM (2.25 = 4,5mm-Diabolo, 0=Punktquelle)"},
	{"MAXSIGMA", "0.0-50.0 (mm)", "2.0", false, "'clean'-Schwelle fuer ALGO=RIM (Gegenstueck zu MAXPRECISION/RADIUS/MINCLUSTER)"},
	{"BSHIFTPCT", "0-100 (%)", "30", false, "Kugeldurchmesser-Korrektur, 0=aus"},
	{"BSHIFTCAP", "0.0-20.0 (mm)", "3.0", false, "Kappung der Korrektur je Mikrofon"},
	{"CLUSTERCORR", "0|1", "1", false, "Endposition aus allen kugeldurchmesser-korrigierten Schnittpunkten mitteln (ab Firmware 4.12.0)"},
	{"CLUSTERITER", "0-10", "5", false, "Nachzentrier-Durchgaenge des Clusters (ab Firmware 4.12.0)"},
	{"LSQ", "0|1", "0", false, "Endposition per Ausgleichsrechnung ueber alle Mics verfeinern (ab Firmware 4.12.0)"},
	{"LSQPELLETR", "0.0-5.0 (mm)", "2.25", false, "Lochrand-Radius fuer LSQ (ab Firmware 4.12.0)"},
	{"PIEZO", "0|1", "1", false, "Piezo als Trigger-Bestaetigung nutzen"},
	{"PIEZOMIN", "0-5000 (us)", "100", false, "nur PAPER-Modus relevant"},
	{"PIEZOMAX", "0-5000 (us)", "1400", false, "Ausreisser-Obergrenze, beide Modi"},
	{"OFFSETX", "-50000..50000 (0.001mm)", "0", false, "konstanter Nachkorrektur-Offset x"},
	{"OFFSETY", "-50000..50000 (0.001mm)", "0", false, "konstanter Nachkorrektur-Offset y"},
	{"TEMP", "-20.0-50.0 (°C)", "20.0", false, "Ersatztemperatur bei DHT=0 bzw. ohne gueltige Messung - daraus die Schallgeschwindigkeit (20 °C = 343,2 m/s), wird von CAL START nicht veraendert (ab Firmware 4.20.0)"},
	{"DHT", "0|1", "0", false, "Schallgeschwindigkeit aus der Temperatur des DHT22 an GPIO15 (ab Firmware 4.15.0)"},
	{"CAPTURE", "ISR|MCPWM", "ISR", true, "Zeitstempel der Mics: ISR = GPIO-Interrupt, MCPWM = Hardware-Capture (GPIO23 unbeschaltet lassen). Wirkt erst nach Neustart; danach CAL RESET + neue Kalibrierung, da die Offsets zum Erfassungsmodus gehoeren (ab Firmware 4.13.0)"},
	{"WALKK", "0.0-1.0", "0.0", false, "Pulsbreiten-Korrektur t += WALKK*(Breite - Mittel), 0 = aus, nur bei aktivem MCPWM wirksam (ab Firmware 4.14.0)"},
	{"WALKCAL", "0|1", "0", false, "CAL START bestimmt WALKK mit (ab Firmware 4.14.0)"},
	{"WALKMAX", "5-500 (us)", "150", false, "groesste plausible Pulsbreite, laengere gelten als ungueltig (ab Firmware 4.14.0)"},
	{"ZONES", "0|1", "0", false, "Zonen-Kalibrierung: je Bereich der Scheibe eigener Satz (Loch der Vorsatzscheibe / neben dem Band / Band + Vorsatz), Saetze kommen per Freigabe aus dem Simulator (ab Firmware 4.17.0)"},
	{"ZHOLE", "0-60000 (0.001mm)", "0", false, "Radius des Lochs der Vorsatzscheibe - setzt der Stand-PC beim Scheibenwechsel automatisch (LG 15250, LP 29750), ab Firmware 4.25.0 ueber ACTION DISCIPLINE (ab Firmware 4.17.0)"},
	{"ZBAND", "0-100000 (0.001mm)", "45000", false, "halbe Breite des Schussbands (ab Firmware 4.17.0)"},
	{"ZBLEND", "0-10000 (0.001mm)", "2250", false, "Ueberblendung an den Zonengrenzen (ab Firmware 4.17.0)"},
	{"ZCALA", "<dist0..5>,<offx>,<offy> | OFF", "OFF", false, "Satz Zone A (Loch der Vorsatzscheibe) - normalerweise per Freigabe aus dem Simulator (ab Firmware 4.17.0, bis 4.19 mit Schallgeschwindigkeit und OFS statt DIST)"},
	{"ZCALB", "<dist0..5>,<offx>,<offy> | OFF", "OFF", false, "Satz Zone B (neben dem Schussband) (ab Firmware 4.17.0)"},
	{"ZCALC", "<dist0..5>,<offx>,<offy> | OFF", "OFF", false, "Satz Zone C (Schussband + Vorsatzscheibe) (ab Firmware 4.17.0)"},
	{"RAWLOG", "0|1", "0", false, "zu jedem gueltigen Schuss alle Rohdaten (Flanken + Parameter) senden - der Simulator kann den Schuss dann exakt nachrechnen (ab Firmware 4.16.0)"},
	{"DIST0", "-10000..10000 (0.001mm)", "0", false, "Entfernungskorrektur Mikrofon 0 (Referenz, normalerweise 0) - verschiebt das Mikrofon entlang seiner Linie zur Scheibenmitte, sonst per CAL START/Kalibrierung vom Server (ab Firmware 4.20.0)"},
	{"DIST1", "-10000..10000 (0.001mm)", "0", false, "Entfernungskorrektur Mikrofon 1 - sonst per CAL START/Kalibrierung vom Server (ab Firmware 4.20.0)"},
	{"DIST2", "-10000..10000 (0.001mm)", "0", false, "Entfernungskorrektur Mikrofon 2 (ab Firmware 4.20.0)"},
	{"DIST3", "-10000..10000 (0.001mm)", "0", false, "Entfernungskorrektur Mikrofon 3 (ab Firmware 4.20.0)"},
	{"DIST4", "-10000..10000 (0.001mm)", "0", false, "Entfernungskorrektur Mikrofon 4 (ab Firmware 4.20.0)"},
	{"DIST5", "-10000..10000 (0.001mm)", "0", false, "Entfernungskorrektur Mikrofon 5 (ab Firmware 4.20.0)"},
	// bis Firmware 4.19 - ab 4.20.0 antwortet das Geraet darauf mit error;
	// die Admin-GUI blendet sie je nach Firmware des Geraets aus
	{"STANDOFFPAPER", "5.0-100.0 (mm)", "28.0", false, "Mic-Standoff (rechtwinklig zur Scheibe) (bis Firmware 4.19)"},
	{"MICHALFX", "5.0-300.0 (mm)", "115.0", false, "horizontaler Mic-Abstand zur Mittellinie (bis Firmware 4.19)"},
	{"SOUNDSPEED", "300.0-400.0 (m/s)", "342.5", false, "Schallgeschwindigkeit bei DHT=0 (bis Firmware 4.19, danach TEMP)"},
	{"OFS0", "-20000..20000 (ns)", "0", false, "Mikrofon-Timing-Offset 0 (bis Firmware 4.19, danach DIST0)"},
	{"OFS1", "-20000..20000 (ns)", "0", false, "Mikrofon-Timing-Offset 1 (bis Firmware 4.19)"},
	{"OFS2", "-20000..20000 (ns)", "0", false, "Mikrofon-Timing-Offset 2 (bis Firmware 4.19)"},
	{"OFS3", "-20000..20000 (ns)", "0", false, "Mikrofon-Timing-Offset 3 (bis Firmware 4.19)"},
	{"OFS4", "-20000..20000 (ns)", "0", false, "Mikrofon-Timing-Offset 4 (bis Firmware 4.19)"},
	{"OFS5", "-20000..20000 (ns)", "0", false, "Mikrofon-Timing-Offset 5 (bis Firmware 4.19)"},
	{"PAPERFEED", "10.0-100.0 (mm)", "50.0", false, "Vorschubstrecke je Ausloesung"},
	{"PAPERSPEED", "0.5-30.0 (mm/s)", "20.0", false, "Geschwindigkeit 1. Haelfte"},
	{"PAPERAUTO", "0|1", "1", false, "automatischen Vorschub ueberhaupt ausfuehren"},
	{"PAPERTRIGGER", "ANY|PIEZO|CLEAN", "PIEZO", false, "wann automatisch vorgeschoben wird"},
	{"PAPERDIR", "0|1", "0", false, "Vorschub-Drehrichtung invertieren"},
	{"PAPERJOGSPEED", "1.0-100.0 (mm/s)", "75.0", false, "Geschwindigkeit manueller Dauerbetrieb"},
	{"SERVOLP", "0-180 (Grad)", "45", false, "Scheibenwechsler: Servo-Winkel der LP-Stellung - steht der Wechsler gerade auf LP, faehrt der Servo sofort nach (ab Firmware 4.25.0)"},
	{"SERVOLG", "0-180 (Grad)", "133", false, "Scheibenwechsler: Servo-Winkel der LG-Stellung - steht der Wechsler gerade auf LG, faehrt der Servo sofort nach (ab Firmware 4.25.0)"},
	{"LGFEED", "0.0-50.0 (mm)", "5.0", false, "Scheibenwechsler: Vorschub 2 s nach dem Umschalten auf LG, nur bei PAPERAUTO=1; 0 = kein Vorschub (ab Firmware 4.29.1)"},
	{"LGOVERSHOOT", "0-10 (Grad)", "0", false, "Scheibenwechsler: beim Wechsel auf LG zuerst um so viele Grad ueber die LG-Stellung hinaus fahren, nach 2 s zurueck auf SERVOLG (direkt vor dem LG-Vorschub); gleicht Spiel in der Mechanik aus, 0 = aus (ab Firmware 4.32.0)"},
	{"FRONT", "0|1", "0", false, "Frontplatten-Sensor auswerten (Treffer neben die Scheibe = 0 an fester Position rechts unten); ohne angeschlossenen Sensor auf 0 lassen, der offene Eingang loest sonst Fehltreffer aus (ab Firmware 4.28.0)"},
	{"CALSHOTS", "3-20", "10", false, "Anzahl Kalibrier-Schuesse fuer CAL START"},
	{"MICEN0", "0|1", "1", false, "Mikrofonkanal 0 beruecksichtigen"},
	{"MICEN1", "0|1", "1", false, "Mikrofonkanal 1 beruecksichtigen"},
	{"MICEN2", "0|1", "1", false, "Mikrofonkanal 2 beruecksichtigen"},
	{"MICEN3", "0|1", "1", false, "Mikrofonkanal 3 beruecksichtigen"},
	{"MICEN4", "0|1", "1", false, "Mikrofonkanal 4 beruecksichtigen"},
	{"MICEN5", "0|1", "1", false, "Mikrofonkanal 5 beruecksichtigen"},
}

// adminKeysFrom420/adminKeysUntil419: Schluessel, die nur Firmware ab Rev
// 4.20.0 bzw. nur bis 4.19 kennt (neue Mikrofon-Anordnung) - die Admin-GUI
// zeigt je nach Geraet nur die passenden.
var adminKeysFrom420 = map[string]bool{
	"TEMP": true, "DIST0": true, "DIST1": true, "DIST2": true, "DIST3": true, "DIST4": true, "DIST5": true,
}
var adminKeysUntil419 = map[string]bool{
	"STANDOFFPAPER": true, "MICHALFX": true, "SOUNDSPEED": true,
	"OFS0": true, "OFS1": true, "OFS2": true, "OFS3": true, "OFS4": true, "OFS5": true,
}

func keyList(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// adminNetworkKeys: Keys des Netzwerk-Sicherheitsnetzes (Neustart + NET CONFIRM)
// (siehe protokoll-referenz.md Abschnitt 7.6) - eigener Tabellenabschnitt
// "Netzwerk" mit Warnhinweis zum 3-Minuten-Bestaetigungsfenster.
var adminNetworkKeys = []adminConfigKey{
	{"SSID", "Text", "\"\" (WLAN aus)", true, "WLAN-Name"},
	{"PASS", "Text", "\"\"", true, "WLAN-Passwort"},
	{"HOST", "IP/Hostname", "192.168.9.2", true, "Ziel-Host (Stand-PC)"},
	{"PORT", "1-65535", "9201", true, "TCP-Port des Stand-PC"},
	{"STATIC", "0|1", "1", true, "statische IP an/aus"},
	{"IP", "IPv4", "192.168.9.21", true, "statische IP-Adresse"},
	{"GW", "IPv4", "192.168.9.1", true, "Gateway"},
	{"SUBNET", "IPv4-Maske", "255.255.255.0", true, "Subnetzmaske"},
	{"DNS", "IPv4 oder leer", "\"\" (=Gateway)", true, "DNS-Server"},
	{"TRANSPORTMODE", "WLAN|HYBRID|SERIAL", "WLAN", true, "Ausgabeweg: WLAN = nur TCP, HYBRID = TCP + Serial-to-Ethernet-Adapter, SERIAL = nur Adapter (WLAN aus). SERIAL erst, wenn der Stand-PC den Adapter erreicht; NET CONFIRM danach ueber den Adapter (ab Firmware 4.23.0)"},
	{"LINKBAUD", "9600-921600", "115200", true, "Baudrate des Adapter-UART (GPIO33/32), muss zum Adapter passen (ab Firmware 4.23.0)"},
	{"LINKAUTH", "0|1", "1", false, "Signatur auf dem Adapter-UART; 0 nur zusammen mit \"adapter_auth\": false in der Stand-PC-Konfiguration (ab Firmware 4.23.0)"},
	{"TCPMODE", "CLIENT|SERVER", "CLIENT", true, "WLAN-Verbindungsaufbau: CLIENT = Gerät verbindet sich mit HOST:PORT, SERVER = Gerät wartet auf LISTENPORT, der Stand-PC verbindet sich (feste IP nötig). Am einfachsten über die automatische Umschaltung oben (ab Firmware 4.30.0)"},
	{"LISTENPORT", "1-65535", "1000", true, "Port, auf dem das Gerät bei TCPMODE=SERVER wartet (ab Firmware 4.30.0)"},
}

// adminKeysFrom421/From423/From425: erst ab dieser Firmware bekannt - die Admin-GUI
// blendet sie bei aelteren Geraeten aus (erkennbar am fehlenden Feld im
// config- bzw. confignet-Telegramm).
var adminKeysFrom421 = map[string]bool{"BUFFER": true}
var adminKeysFrom423 = map[string]bool{"TRANSPORTMODE": true, "LINKBAUD": true, "LINKAUTH": true}
var adminKeysFrom425 = map[string]bool{"SERVOLP": true, "SERVOLG": true}    // Scheibenwechsler
var adminKeysFrom428 = map[string]bool{"FRONT": true}                       // Frontplatten-Sensor abschaltbar
var adminKeysFrom429 = map[string]bool{"LGFEED": true}                      // Vorschub nach Umschalten auf LG (4.29.1)
var adminKeysFrom430 = map[string]bool{"TCPMODE": true, "LISTENPORT": true} // WLAN-Server-Modus
var adminKeysFrom432 = map[string]bool{"LGOVERSHOOT": true}                 // Ueberfahren beim Wechsel auf LG

func (ws *WebServer) registerAdminRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin", ws.handleAdminPage)
	mux.HandleFunc("POST /admin/login", ws.handleAdminLogin)
	mux.HandleFunc("POST /admin/logout", ws.handleAdminLogout)
	mux.HandleFunc("GET /admin/api/keys", ws.requireAdmin(ws.handleAdminKeys))
	mux.HandleFunc("GET /admin/api/status", ws.requireAdmin(ws.handleAdminStatus))
	mux.HandleFunc("GET /admin/api/status/passive", ws.requireAdmin(ws.handleAdminStatusPassive))
	mux.HandleFunc("POST /admin/api/set", ws.requireAdmin(ws.handleAdminSet))
	mux.HandleFunc("POST /admin/api/cal", ws.requireAdmin(ws.handleAdminCal))
	mux.HandleFunc("POST /admin/api/cal/restore", ws.requireAdmin(ws.handleAdminCalRestore))
	mux.HandleFunc("GET /admin/api/transfer", ws.requireAdmin(ws.handleAdminTransfer))
	mux.HandleFunc("POST /admin/api/transfer/apply", ws.requireAdmin(ws.handleAdminTransferApply))
	mux.HandleFunc("GET /admin/api/transfer/configs", ws.requireAdmin(ws.handleAdminTransferConfigs))
	mux.HandleFunc("POST /admin/api/transfer/select", ws.requireAdmin(ws.handleAdminTransferSelect))
	mux.HandleFunc("GET /admin/api/config-history", ws.requireAdmin(ws.handleAdminConfigHistory))
	mux.HandleFunc("GET /admin/api/config-restore", ws.requireAdmin(ws.handleAdminConfigRestoreCheck))
	mux.HandleFunc("POST /admin/api/config-restore/apply", ws.requireAdmin(ws.handleAdminConfigRestoreApply))
	mux.HandleFunc("POST /admin/api/action", ws.requireAdmin(ws.handleAdminAction))
	mux.HandleFunc("POST /admin/api/net", ws.requireAdmin(ws.handleAdminNet))
	mux.HandleFunc("GET /admin/api/link", ws.requireAdmin(ws.handleAdminLinkGet))
	mux.HandleFunc("POST /admin/api/link", ws.requireAdmin(ws.handleAdminLinkSet))
	mux.HandleFunc("GET /admin/api/transport-switch", ws.requireAdmin(ws.handleAdminSwitchGet))
	mux.HandleFunc("POST /admin/api/transport-switch", ws.requireAdmin(ws.handleAdminSwitchStart))
}

// handleAdminPage liefert die Seite immer aus (kein serverseitiges Gating) -
// die Seite selbst zeigt zuerst ein Login-Formular und prueft ihren
// Session-Status per GET /admin/api/status.
func (ws *WebServer) handleAdminPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(adminHTML)
}

func (ws *WebServer) handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "ungueltiger Body", http.StatusBadRequest)
		return
	}

	ws.mu.Lock()
	hash := ws.adminPasswordHash
	ws.mu.Unlock()

	if hash == "" || bcrypt.CompareHashAndPassword([]byte(hash), []byte(body.Password)) != nil {
		http.Error(w, "falsches Passwort", http.StatusUnauthorized)
		return
	}

	token := newSessionToken()
	ws.mu.Lock()
	ws.adminSessions[token] = time.Now().Add(adminSessionTTL)
	ws.mu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     adminSessionCookie,
		Value:    token,
		Path:     "/admin",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(adminSessionTTL.Seconds()),
	})
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

func (ws *WebServer) handleAdminLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(adminSessionCookie); err == nil {
		ws.mu.Lock()
		delete(ws.adminSessions, c.Value)
		ws.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: adminSessionCookie, Value: "", Path: "/admin", MaxAge: -1})
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

// requireAdmin gated jede /admin/api/*-Route auf ein gueltiges,
// nicht-abgelaufenes Session-Cookie.
func (ws *WebServer) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(adminSessionCookie)
		if err != nil {
			http.Error(w, "nicht angemeldet", http.StatusUnauthorized)
			return
		}
		ws.mu.Lock()
		exp, ok := ws.adminSessions[c.Value]
		if ok && time.Now().After(exp) {
			delete(ws.adminSessions, c.Value)
			ok = false
		}
		ws.mu.Unlock()
		if !ok {
			http.Error(w, "Sitzung abgelaufen", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func newSessionToken() string {
	b := make([]byte, 24)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (ws *WebServer) handleAdminKeys(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"config":    adminConfigKeys,
		"network":   adminNetworkKeys,
		"from_420":  keyList(adminKeysFrom420),
		"until_419": keyList(adminKeysUntil419),
		"from_421":  keyList(adminKeysFrom421),
		"from_423":  keyList(adminKeysFrom423),
		"from_425":  keyList(adminKeysFrom425),
		"from_428":  keyList(adminKeysFrom428),
		"from_429":  keyList(adminKeysFrom429),
		"from_430":  keyList(adminKeysFrom430),
		"from_432":  keyList(adminKeysFrom432),
	})
}

// handleAdminStatus fragt STATUS/SHOW/SHOWNET/CAL STATUS frisch beim ESP32 ab
// (Antworten laufen ueber den normalen dispatchLine()-Pfad in den
// DeviceState, siehe transport.go) und liefert danach den aktuellen
// Gesamtzustand zurueck. Einzelne Befehle duerfen fehlschlagen (z.B. kein
// Geraet verbunden) - dann bleibt der jeweils zuletzt bekannte Stand erhalten.
func (ws *WebServer) handleAdminStatus(w http.ResponseWriter, r *http.Request) {
	for _, cmd := range []string{"STATUS", "SHOW", "SHOWNET", "CAL STATUS"} {
		ws.cmds.SendCommand(cmd, 0)
	}
	// Zonen-Saetze (Firmware 4.17.0) - nur wenn das Geraet Zonen kennt
	if c := ws.deviceState.Snapshot().Config; c != nil && c.Zones != nil {
		ws.cmds.SendCommand("SHOWZONES", 0)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(ws.deviceState.Snapshot())
}

// handleAdminStatusPassive liefert den zuletzt bekannten DeviceState-Stand,
// OHNE selbst ein Kommando an den ESP32 zu senden (kein STATUS/SHOW/SHOWNET/
// CAL STATUS-Roundtrip). Der ESP32 meldet waehrend einer laufenden
// Kalibrierung ohnehin pro Schuss unaufgefordert ein neues "cal"-Telegramm
// (siehe schiessstand_firmware.ino processShot -> calActive-Zweig), das
// bereits passiv ueber dispatchLine() in deviceState landet - fuer das
// Nachziehen des Kalibrier-Fortschritts in der Admin-GUI reicht daher reines
// Mitlesen. Aktives Nachfragen im Sekundentakt erzeugt unnoetigen
// WLAN/TCP-Verkehr zum ESP32, der die zeitkritische TDOA-Erfassung waehrend
// der Kalibrierung stoeren kann - siehe web/admin.html calPollTimer.
func (ws *WebServer) handleAdminStatusPassive(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(ws.deviceState.Snapshot())
}

// sendAdminCommand fuehrt einen Befehl aus und liefert entweder die
// Rohantwort(en) oder einen Fehler (kein Geraet verbunden, Timeout, oder ein
// "error"-Telegramm - Firmware-Fehlermeldungen werden 1:1 durchgereicht).
func (ws *WebServer) sendAdminCommand(w http.ResponseWriter, cmd string) {
	lines, err := ws.cmds.SendCommand(cmd, 0)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"responses": lines})
}

func (ws *WebServer) handleAdminSet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Key == "" {
		http.Error(w, "ungueltiger Body", http.StatusBadRequest)
		return
	}
	if msg := ws.checkTransportSetting(body.Key, body.Value); msg != "" {
		http.Error(w, msg, http.StatusConflict)
		return
	}
	ws.sendAdminCommand(w, setCommand(body.Key, body.Value))
	go ws.requestConfigSnapshot() // Aenderung im Konfigurationsverlauf festhalten
}

// checkTransportSetting: Schutz vor einer Einstellung, nach der der Stand-PC
// das Geraet nicht mehr erreicht (Firmware 4.23.0, Adapter). "" = erlaubt.
func (ws *WebServer) checkTransportSetting(key, value string) string {
	v := strings.ToUpper(strings.TrimSpace(value))
	if ws.SwitchRunning() {
		for _, k := range adminNetworkKeys {
			if strings.EqualFold(k.Key, key) {
				return "Es läuft gerade eine automatische Umschaltung des Übertragungswegs"
			}
		}
	}
	switch strings.ToUpper(key) {
	case "TRANSPORTMODE":
		if v != "SERIAL" { // HYBRID ist ohne Adapter am Stand-PC harmlos (laeuft ueber WLAN weiter)
			return ""
		}
		if !ws.cfg.usesAdapter() {
			return "Der Stand-PC ist nicht fuer den Adapter eingerichtet - zuerst oben unter \"Anbindung an diesen Stand-PC\" den Adapter eintragen (WLAN + Adapter)."
		}
		if ws.deviceState == nil || !ws.deviceState.AdapterAliveRecent() {
			return "SERIAL erst einstellen, wenn ueber den Adapter Lebenszeichen ankommen (zuerst TRANSPORTMODE=HYBRID, Neustart, Bestaetigen) - sonst ist das Geraet nach dem Neustart nicht erreichbar und springt nach 3 Minuten zurueck."
		}
	case "TCPMODE":
		if v == "SERVER" && ws.cfg.TCPDial == "" && ws.cfg.Transport != "adapter" {
			return "Der Stand-PC kennt die Adresse des Messrahmens nicht - nach dem Neustart wäre das Gerät über WLAN nicht erreichbar. Die automatische Umschaltung oben (WLAN-Verbindungsaufbau SERVER) stellt beides gemeinsam um."
		}
	case "LINKAUTH":
		if !ws.cfg.usesAdapter() {
			return ""
		}
		if v == "0" && ws.cfg.adapterSigned() {
			return "Der Stand-PC signiert auf dem Adapter-Weg (config.json \"adapter_auth\" fehlt/true) - mit LINKAUTH=0 waeren Telegramme und Befehle unsigniert und wuerden verworfen. Zuerst \"adapter_auth\": false setzen."
		}
		if v == "1" && !ws.cfg.adapterSigned() {
			return "Der Stand-PC ist auf unsignierten Adapter-Betrieb eingestellt (\"adapter_auth\": false) - zuerst dort umstellen."
		}
	}
	return ""
}

// handleAdminCal: CAL START/ABORT/RESET - fuer den atomaren Restore siehe
// handleAdminCalRestore (nutzt CAL IMPORT statt eine feste Aktion).
func (ws *WebServer) handleAdminCal(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action string `json:"action"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "ungueltiger Body", http.StatusBadRequest)
		return
	}
	switch body.Action {
	case "START", "ABORT", "RESET", "STATUS":
		ws.sendAdminCommand(w, "CAL "+body.Action)
	default:
		http.Error(w, "unbekannte Aktion", http.StatusBadRequest)
	}
}

// currentOrQueriedMAC liefert die Geraete-ID; ist sie noch unbekannt (kein
// Telegramm seit Start des Stand-PCs), wird sie per STATUS aktiv erfragt.
// "" = kein Geraet erreichbar.
func (ws *WebServer) currentOrQueriedMAC() string {
	if mac := ws.deviceState.CurrentMAC(); mac != "" {
		return mac
	}
	var st StatusTelegram
	if err := ws.queryTelegram("STATUS", "status", &st); err != nil {
		return ""
	}
	return st.MAC
}

// handleAdminCalRestore holt die Kalibrierungs-Sicherung vom Server und
// schreibt sie atomar per CAL IMPORT zurueck. Reihenfolge:
//  1. Sicherung genau dieser Platine (mac) - Normalfall.
//  2. Gibt es keine (typisch: Platine getauscht, neue mac), die juengste
//     Sicherung des STANDS - aber nur nach ausdruecklicher Bestaetigung
//     (Body {"from_lane":true}): Die Mikrofon-Offsets gleichen Laufzeit-
//     unterschiede von Mikrofonen, Kabeln UND Eingangsstufen der Platine
//     aus - nach einem Tausch sind sie ein guter Ausgangspunkt, sollten aber
//     per CAL START oder Foto-Kalibrierung ueberprueft werden. Ohne
//     Bestaetigung antwortet der Handler mit 409 und den Daten der
//     gefundenen Sicherung, damit die Oberflaeche nachfragen kann.
//
// Nach einer Uebernahme vom Stand wird die Sicherung zusaetzlich unter der
// neuen mac abgelegt - beim naechsten Mal greift dann direkt Schritt 1.
func (ws *WebServer) handleAdminCalRestore(w http.ResponseWriter, r *http.Request) {
	var body struct {
		FromLane bool `json:"from_lane"`
	}
	json.NewDecoder(r.Body).Decode(&body) // leerer Body = Normalfall

	mac := ws.currentOrQueriedMAC()
	if mac == "" {
		http.Error(w, "Kein ESP32 verbunden - die Kalibrierung kann nur auf ein erreichbares Gerät zurückgeschrieben werden.", http.StatusBadGateway)
		return
	}
	source := "mac"
	cal, err := fetchCalibrationBackup(ws.cfg.ServerURL, mac)
	if errors.Is(err, errNoBackup) {
		laneCal, laneErr := fetchCalibrationBackupByLane(ws.cfg.ServerURL, ws.cfg.LaneNo)
		if errors.Is(laneErr, errNoBackup) {
			http.Error(w, fmt.Sprintf("Weder für dieses Gerät (%s) noch für Stand %d ist eine Kalibrierung auf dem Server gesichert.", mac, ws.cfg.LaneNo), http.StatusNotFound)
			return
		}
		if laneErr != nil {
			http.Error(w, laneErr.Error(), http.StatusBadGateway)
			return
		}
		if !body.FromLane {
			writeJSON(w, http.StatusConflict, map[string]any{
				"need_confirm": true, "current_mac": mac, "lane_no": ws.cfg.LaneNo, "backup": laneCal,
			})
			return
		}
		cal, err, source = laneCal, nil, "lane"
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	// Erfassungsmodus: eine Kalibrierung aus dem ISR-Betrieb passt nicht zu
	// MCPWM und umgekehrt (Firmware Rev 4.13.0) - nur auf ein Geraet im
	// selben Modus zurueckspielen.
	var st StatusTelegram
	if err := ws.queryTelegram("STATUS", "status", &st); err != nil {
		http.Error(w, "Gerätestatus nicht lesbar: "+err.Error(), http.StatusBadGateway)
		return
	}
	if msg := captureMismatch(cal.Capture, st.Capture); msg != "" {
		when := ""
		if cal.UpdatedAt != nil {
			when = " vom " + cal.UpdatedAt.Local().Format("02.01.2006 15:04")
		}
		msg = "Gesicherte Gerätekalibrierung" + when + ": " + msg +
			" Eine im Simulator bestimmte Kalibrierung bitte über „Kalibrierung vom Simulator übernehmen“ → „Freigabe prüfen“ auf das Gerät bringen."
		// 412 statt 409: 409 ist fuer die Rueckfrage "Sicherung des Stands
		// uebernehmen?" belegt (admin.html calRestore)
		http.Error(w, msg, http.StatusPreconditionFailed)
		return
	}
	cfg := ws.deviceState.Snapshot().Config
	if cfg == nil {
		var c ConfigTelegram
		if ws.queryTelegram("SHOW", "config", &c) == nil {
			cfg = &c
		}
	}
	cmd, msg := calImportCommand(*cal, cfg)
	if msg != "" {
		http.Error(w, msg, http.StatusPreconditionFailed)
		return
	}
	if err := ws.sendChecked(cmd); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	// WALKK kennt CAL IMPORT nicht - separat setzen (nur wenn gesichert und
	// vom Geraet unterstuetzt).
	if cal.WalkK != nil && cfg != nil && cfg.WalkK != nil {
		if err := ws.sendChecked(fmt.Sprintf("SET WALKK=%.3f", *cal.WalkK)); err != nil {
			http.Error(w, "Kalibrierung übernommen, WALKK fehlgeschlagen: "+err.Error(), http.StatusBadGateway)
			return
		}
	}
	if source == "lane" && cal.MAC != mac {
		capture := ""
		if cal.Capture != nil {
			capture = *cal.Capture
		}
		ws.uploadCalibrationBackup(CalTelegram{MAC: mac, OffsetsNs: cal.OffsetsNs, SoundMps: cal.SoundMps,
			SoundSetMps: cal.SoundSetMps, DistUm: cal.DistUm, WalkK: cal.WalkK, capture: capture})
	}
	go ws.requestConfigSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "source": source, "backup_mac": cal.MAC, "mac": mac})
}

// calImportCommand baut den CAL-IMPORT-Befehl fuer eine Sicherung - oder
// eine Meldung, warum sie nicht zum Geraet passt. Ab Firmware Rev 4.20.0
// DIST0-5 (Entfernungskorrektur), vorher OFS0-5 + SOUNDSPEED (mit
// Nachkommastelle erst ab 4.15.0, erkennbar an sound_set_mps im SHOW). Die
// beiden Arten lassen sich nicht ineinander umrechnen (andere Mikrofon-
// Anordnung). cfg nil = Geraetestand unbekannt, dann nach der Sicherung.
func calImportCommand(cal esp32Calibration, cfg *ConfigTelegram) (cmd, mismatch string) {
	newFw := cal.DistUm != nil
	if cfg != nil {
		newFw = cfg.fw420()
	}
	if newFw {
		if cal.DistUm == nil {
			return "", "Die gesicherte Kalibrierung stammt von einer Firmware vor 4.20.0 (Timing-Offsets) und passt nicht " +
				"zur neuen Mikrofon-Anordnung - bitte neu kalibrieren (CAL START oder im Simulator)."
		}
		d := cal.DistUm
		return fmt.Sprintf("CAL IMPORT DIST0=%d,DIST1=%d,DIST2=%d,DIST3=%d,DIST4=%d,DIST5=%d",
			d[0], d[1], d[2], d[3], d[4], d[5]), ""
	}
	if cal.DistUm != nil {
		return "", "Die gesicherte Kalibrierung stammt von Firmware ab 4.20.0 (Entfernungskorrektur), das Gerät hat " +
			"eine ältere Firmware - erst die Firmware aktualisieren."
	}
	sound := cal.soundSet()
	ss := fmt.Sprintf("%d", int(math.Round(sound)))
	if cfg != nil && cfg.SoundSetMps != nil {
		ss = strconv.FormatFloat(math.Round(sound*10)/10, 'f', 1, 64)
	}
	ofs := cal.OffsetsNs
	return fmt.Sprintf("CAL IMPORT OFS0=%d,OFS1=%d,OFS2=%d,OFS3=%d,OFS4=%d,OFS5=%d,SOUNDSPEED=%s",
		ofs[0], ofs[1], ofs[2], ofs[3], ofs[4], ofs[5], ss), ""
}

// captureMismatch: Fehlermeldung, wenn eine Kalibrierung in einem anderen
// Erfassungsmodus (ISR/MCPWM) bestimmt wurde, als das Geraet gerade
// verwendet - "" wenn passend oder einer der beiden Modi unbekannt ist
// (Sicherung bzw. Firmware vor Rev 4.13.0 = ISR-Betrieb).
func captureMismatch(calCapture *string, deviceCapture string) string {
	cc := "isr"
	if calCapture != nil && *calCapture != "" {
		cc = strings.ToLower(*calCapture)
	}
	dc := strings.ToLower(deviceCapture)
	if dc == "" {
		dc = "isr"
	}
	if cc == dc {
		return ""
	}
	return fmt.Sprintf("Die Kalibrierung wurde im Erfassungsmodus %s bestimmt, das Gerät arbeitet aber mit %s. "+
		"Die Mikrofon-Offsets passen nicht zueinander - bitte neu kalibrieren (CAL START oder im Simulator) oder den Erfassungsmodus angleichen.",
		strings.ToUpper(cc), strings.ToUpper(dc))
}

// handleAdminAction: ACTION LIGHT=ON|OFF|AUTO, ACTION TARGETCHANGE,
// ACTION DISCIPLINE=LP|LG, ACTION SERVO=<0-180> (Scheibenwechsler, Firmware
// Rev 4.25.0), REBOOT.
func (ws *WebServer) handleAdminAction(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Cmd string `json:"cmd"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "ungueltiger Body", http.StatusBadRequest)
		return
	}
	if deg, ok := strings.CutPrefix(body.Cmd, "SERVO="); ok {
		if n, err := strconv.Atoi(deg); err != nil || n < 0 || n > 180 {
			http.Error(w, "Servo-Winkel 0-180", http.StatusBadRequest)
			return
		}
		ws.noteManualServo()
		ws.sendAdminCommand(w, "ACTION "+body.Cmd)
		return
	}
	switch body.Cmd {
	case "DISCIPLINE=LP", "DISCIPLINE=LG":
		// von Hand angefahren: der Abgleich mit der Disziplin des Stands
		// (zone_hole.go) stellt erst nach der Haltezeit zurueck
		ws.noteManualServo()
		ws.sendAdminCommand(w, "ACTION "+body.Cmd)
	case "LIGHT=ON", "LIGHT=OFF", "LIGHT=AUTO", "TARGETCHANGE":
		ws.sendAdminCommand(w, "ACTION "+body.Cmd)
	case "TESTSHOOT":
		// synthetischer Testschuss der Firmware (testshoot.go): prueft die
		// Strecke Rahmen -> Stand-PC, zaehlt nur im Entwicklermodus
		ws.sendAdminCommand(w, "TESTSHOOT")
	case "REBOOT":
		if ws.SwitchRunning() {
			http.Error(w, "Es läuft gerade eine automatische Umschaltung des Übertragungswegs", http.StatusConflict)
			return
		}
		// Neustart des ESP32 - noetig, damit SET CAPTURE bzw. Netzwerk-
		// Aenderungen wirksam werden (reboot_required in der SET-Antwort).
		ws.sendAdminCommand(w, "REBOOT")
	default:
		http.Error(w, "unbekannte Aktion", http.StatusBadRequest)
	}
}

// handleAdminNet: NET STATUS, NET CONFIRM (siehe protokoll-referenz.md
// Abschnitt 5.7/7.6 - Sicherheitsnetz fuer Netzwerk-Fernkonfiguration).
func (ws *WebServer) handleAdminNet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Cmd string `json:"cmd"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "ungueltiger Body", http.StatusBadRequest)
		return
	}
	switch body.Cmd {
	case "STATUS", "CONFIRM":
		ws.sendAdminCommand(w, "NET "+body.Cmd)
	default:
		http.Error(w, "unbekannte Aktion", http.StatusBadRequest)
	}
}
