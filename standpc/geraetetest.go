// ============================================================================
// geraetetest.go – Verkabelungstest eines (neuen) Stands, gestartet vom
// Server (Einstellungen → Schießstände → „Test“).
//
// Laeuft ueber die konfigurierte Anbindung des Messrahmens (ws.cmds, also
// WLAN, Adapter oder USB) und protokolliert jeden Schritt:
//
//	2× Licht aus / an (je 1 s)                         Teil "licht"
//	2× Papiervorschub um PAPERFEED (TESTSHOOTPAPER, 4 s) Teil "vorschub"
//	2× Scheibenwechsler LG / LP (ACTION DISCIPLINE, 4 s) Teil "servo"
//	1× Temperatur (STATUS, DHT)                          Teil "temperatur"
//	Sensorphase: Mikrofone / Piezo / Frontplatte         Teil "sensoren"
//
// Ohne "teile" laeuft alles, sonst nur die genannten Teile (Verbindung,
// STATUS/SHOW, immer).
//
// Waehrend des ganzen Tests steht die Firmware im Sensor-Testmodus (SET
// TESTMODE=1): jede Sensor-Ausloesung kommt als Klartextzeile
// ("AIR0 links-unten  +0.000 ms"), es entsteht kein Schuss und kein
// Papiervorschub durch Antippen. Ueber WLAN/USB kommen diese Zeilen als
// Klartext, ueber den Adapter ab Firmware 4.31.0 als {"type":"test","msg"}
// (transport.go) - aeltere Firmware sendet dort nichts, das Protokoll weist
// darauf hin.
//
// Am Ende (auch bei Abbruch/Fehler): TESTMODE=0, Licht wieder automatisch,
// der Scheibenwechsler-Abgleich (zone_hole.go) stellt die Disziplin des
// Stands wieder her.
// ============================================================================
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// geraetetestAktiv: syncZoneHole() stellt waehrend des Tests nichts zurueck.
var geraetetestAktiv atomic.Bool

// gtWdh: Wiederholungen von Licht, Vorschub und Scheibenwechsler.
const gtWdh = 2

// gtTeile: waehlbare Teile in fester Reihenfolge.
var gtTeile = []string{"licht", "vorschub", "servo", "temperatur", "sensoren"}

var gtTeilName = map[string]string{"licht": "Licht", "vorschub": "Papiervorschub", "servo": "Scheibenwechsler",
	"temperatur": "Temperatur", "sensoren": "Mikrofone & Piezo"}

type gtEintrag struct {
	T    float64 `json:"t"`   // Sekunden seit Start
	Art  string  `json:"art"` // info | ok | fehler | warn | sensor | schritt
	Text string  `json:"text"`
}

type geraetetest struct {
	mu       sync.Mutex
	laeuft   bool
	start    time.Time
	ende     time.Time
	schritt  string
	log      []gtEintrag
	sensoren map[string]int
	cancel   context.CancelFunc
	ergebnis string // "" | ok | abgebrochen | fehler
	teile    []string
}

var gt geraetetest

// Namen wie in der Firmware (TEST_SENSOR_NAMES), Reihenfolge fuer die Anzeige.
var gtSensorNamen = []string{"AIR0 links-unten", "AIR1 rechts-unten", "AIR2 links-oben",
	"AIR3 rechts-oben", "AIR4 links-mitte", "AIR5 rechts-mitte", "PIEZO stahlplatte", "FRONT frontplatte"}

var gtSensorZeile = regexp.MustCompile(`^((?:AIR\d|PIEZO|FRONT)\b.*?)\s+\+(-?[0-9.]+) ms$`)

func (g *geraetetest) add(art, format string, a ...any) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.log = append(g.log, gtEintrag{T: time.Since(g.start).Seconds(), Art: art, Text: fmt.Sprintf(format, a...)})
}

// klartext: Testmodus-Zeilen der Firmware (CommandManager-Tap).
func (g *geraetetest) klartext(line string) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return
	}
	if m := gtSensorZeile.FindStringSubmatch(line); m != nil {
		name := strings.Join(strings.Fields(m[1]), " ")
		g.mu.Lock()
		g.sensoren[name]++
		g.mu.Unlock()
		g.add("sensor", "%s  +%s ms", name, m[2])
		return
	}
	if strings.Trim(line, "-") == "" {
		g.add("info", "– Ruhe (5 s ohne Sensor) –")
		return
	}
	g.add("info", "Messrahmen: %s", line)
}

// POST /api/geraetetest {"sensor_s":30,"teile":["licht",...]} (nur vom Server)
func (ws *WebServer) handleGeraetetestStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SensorS int      `json:"sensor_s"`
		Teile   []string `json:"teile"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "ungültiger Body", http.StatusBadRequest)
			return
		}
	}
	if body.SensorS <= 0 {
		body.SensorS = 30
	}
	if body.SensorS > 300 {
		body.SensorS = 300
	}
	teile, err := gtTeileAuswahl(body.Teile)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if ws.cmds == nil {
		http.Error(w, "keine Verbindung zum Messrahmen konfiguriert", http.StatusServiceUnavailable)
		return
	}
	if ws.sessions != nil && ws.sessions.CurrentSessionID() != "" {
		http.Error(w, "Auf dem Stand läuft ein Durchgang – zuerst freigeben", http.StatusConflict)
		return
	}
	gt.mu.Lock()
	if gt.laeuft {
		gt.mu.Unlock()
		http.Error(w, "Test läuft bereits", http.StatusConflict)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	gt.laeuft, gt.start, gt.ende, gt.schritt, gt.ergebnis = true, time.Now(), time.Time{}, "Start", ""
	gt.log, gt.sensoren, gt.cancel, gt.teile = nil, map[string]int{}, cancel, teile
	gt.mu.Unlock()
	go ws.runGeraetetest(ctx, teile, time.Duration(body.SensorS)*time.Second)
	ws.writeGeraetetest(w, 0)
}

// POST /api/geraetetest/stop
// gtTeileAuswahl prueft die gewaehlten Teile und bringt sie in die feste
// Reihenfolge; leer = alle.
func gtTeileAuswahl(in []string) ([]string, error) {
	if len(in) == 0 {
		return append([]string{}, gtTeile...), nil
	}
	gew := map[string]bool{}
	for _, t := range in {
		if _, ok := gtTeilName[t]; !ok {
			return nil, fmt.Errorf("unbekannter Testteil %q", t)
		}
		gew[t] = true
	}
	var out []string
	for _, t := range gtTeile {
		if gew[t] {
			out = append(out, t)
		}
	}
	return out, nil
}

func (ws *WebServer) handleGeraetetestStop(w http.ResponseWriter, r *http.Request) {
	gt.mu.Lock()
	if gt.laeuft && gt.cancel != nil {
		gt.cancel()
	}
	gt.mu.Unlock()
	ws.writeGeraetetest(w, 0)
}

// GET /api/geraetetest?ab=N - Zustand und Protokoll ab Eintrag N
func (ws *WebServer) handleGeraetetestGet(w http.ResponseWriter, r *http.Request) {
	ab, _ := strconv.Atoi(r.URL.Query().Get("ab"))
	ws.writeGeraetetest(w, ab)
}

func (ws *WebServer) writeGeraetetest(w http.ResponseWriter, ab int) {
	gt.mu.Lock()
	if ab < 0 || ab > len(gt.log) {
		ab = len(gt.log)
	}
	sens := make([]map[string]any, 0, len(gtSensorNamen))
	for _, n := range gtSensorNamen {
		sens = append(sens, map[string]any{"name": n, "anzahl": gt.sensoren[n]})
	}
	for n, c := range gt.sensoren { // unbekannte Namen (andere Firmware)
		bekannt := false
		for _, k := range gtSensorNamen {
			bekannt = bekannt || k == n
		}
		if !bekannt {
			sens = append(sens, map[string]any{"name": n, "anzahl": c})
		}
	}
	out := map[string]any{
		"laeuft": gt.laeuft, "schritt": gt.schritt, "ergebnis": gt.ergebnis,
		"log": append([]gtEintrag{}, gt.log[ab:]...), "n": len(gt.log), "sensoren": sens,
		"transport": ws.cfg.Transport, "lane_no": ws.cfg.LaneNo, "teile": gt.teile,
	}
	if !gt.start.IsZero() {
		out["start"] = gt.start.Format(time.RFC3339)
	}
	gt.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

func (g *geraetetest) setSchritt(s string) {
	g.mu.Lock()
	g.schritt = s
	g.mu.Unlock()
	g.add("schritt", "%s", s)
}

// gtCmd sendet einen Befehl und protokolliert Antwort bzw. Fehler.
func (ws *WebServer) gtCmd(cmd string) (map[string]any, bool) {
	lines, err := ws.cmds.SendCommand(cmd, 3*time.Second)
	if err != nil {
		gt.add("fehler", "%s: %v", cmd, err)
		return nil, false
	}
	var first map[string]any
	for _, l := range lines {
		var m map[string]any
		if json.Unmarshal(l, &m) != nil {
			continue
		}
		if m["type"] == "error" {
			gt.add("fehler", "%s: Messrahmen meldet %v", cmd, m["msg"])
			return m, false
		}
		if first == nil {
			first = m
		}
	}
	return first, true
}

// gtWait wartet d, false = abgebrochen.
func gtWait(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func num(m map[string]any, k string) (float64, bool) {
	v, ok := m[k].(float64)
	return v, ok
}

func (ws *WebServer) runGeraetetest(ctx context.Context, teile []string, sensorDauer time.Duration) {
	mit := map[string]bool{}
	var namen []string
	for _, t := range teile {
		mit[t] = true
		namen = append(namen, gtTeilName[t])
	}
	geraetetestAktiv.Store(true)
	fehler := 0
	abgebrochen := false
	verbunden := false
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Gerätetest: Absturz abgefangen: %v", r)
			gt.add("fehler", "interner Fehler: %v", r)
			fehler++
		}
		// Aufraeumen immer, auch nach Abbruch
		ws.cmds.SetPlainTap(nil)
		if verbunden {
			ws.gtCmd("SET TESTMODE=0")
			ws.gtCmd("ACTION LIGHT=AUTO")
		}
		geraetetestAktiv.Store(false)
		gt.mu.Lock()
		gt.laeuft, gt.ende, gt.schritt = false, time.Now(), "Ende"
		switch {
		case abgebrochen:
			gt.ergebnis = "abgebrochen"
		case fehler > 0:
			gt.ergebnis = "fehler"
		default:
			gt.ergebnis = "ok"
		}
		erg := gt.ergebnis
		gt.mu.Unlock()
		if verbunden {
			gt.add("info", "Testmodus aus, Licht wieder automatisch, Scheibenwechsler folgt wieder der Disziplin des Stands")
		}
		gt.add("info", "Ergebnis: %s (%d Fehler)", erg, fehler)
		log.Printf("Gerätetest beendet: %s (%d Fehler)", erg, fehler)
	}()
	// warte: true = abgebrochen (dann Abbruch protokolliert)
	var warte func(d time.Duration) bool
	check := func(ok bool) {
		if !ok {
			fehler++
		}
	}
	stop := func() bool {
		if ctx.Err() != nil {
			abgebrochen = true
			gt.add("warn", "Test abgebrochen")
			return true
		}
		return false
	}

	warte = func(d time.Duration) bool {
		gtWait(ctx, d)
		return stop()
	}

	// 1. Verbindung / Geraet
	gt.setSchritt("Verbindung zum Messrahmen")
	gt.add("info", "Stand %d, Anbindung laut Stand-PC: %s", ws.cfg.LaneNo, transportLabel(ws.cfg.Transport))
	if len(teile) == len(gtTeile) {
		gt.add("info", "Kompletter Test")
	} else {
		gt.add("info", "Einzeltest: %s", strings.Join(namen, ", "))
	}
	st, ok := ws.gtCmd("STATUS")
	if !ok {
		fehler++
		gt.add("fehler", "Messrahmen antwortet nicht – Verkabelung/Anbindung prüfen, Test beendet")
		return
	}
	verbunden = true
	gt.add("ok", "Messrahmen antwortet: Firmware %v, Platine %v, MAC %v, Transport der Firmware %v",
		st["version"], st["board"], st["mac"], st["transport"])
	disc, _ := st["discipline"].(string)
	cfgT, _ := ws.gtCmd("SHOW")
	feed, hasFeed := num(cfgT, "paper_feed_mm")
	lp, _ := num(cfgT, "servo_lp_deg")
	lg, _ := num(cfgT, "servo_lg_deg")
	if hasFeed {
		gt.add("info", "Papiervorschub %.1f mm, Servo LP %.0f° / LG %.0f°, Scheibenwechsler steht auf %s", feed, lp, lg, strings.ToUpper(orDash(disc)))
	}
	if ver, _ := st["version"].(string); mit["sensoren"] && ws.cfg.Transport == "adapter" && !fwMindestens(ver, 4, 31) {
		gt.add("warn", "Anbindung „nur Adapter“: Firmware %s sendet die Sensor-Testzeilen nur über WLAN/USB (über den Adapter erst ab 4.31.0) – Mikrofone/Piezo werden hier nicht angezeigt", orDash(ver))
	}

	// Testmodus: Sensoren melden sich als Klartext, kein Schuss
	ws.cmds.SetPlainTap(gt.klartext)
	if _, ok := ws.gtCmd("SET TESTMODE=1"); !ok {
		fehler++
		gt.add("warn", "Sensor-Testmodus nicht verfügbar – Sensoren werden nicht protokolliert")
	} else {
		gt.add("ok", "Sensor-Testmodus an (Ausl\u00f6sungen erzeugen keinen Schuss)")
	}
	if stop() {
		return
	}

	// 2. Licht
	if mit["licht"] {
		gt.setSchritt(fmt.Sprintf("Licht %d× aus / an", gtWdh))
		for i := 1; i <= gtWdh; i++ {
			_, ok := ws.gtCmd("ACTION LIGHT=OFF")
			check(ok)
			gt.add("info", "Licht aus (%d/%d)", i, gtWdh)
			if warte(time.Second) {
				return
			}
			_, ok = ws.gtCmd("ACTION LIGHT=ON")
			check(ok)
			gt.add("info", "Licht an (%d/%d)", i, gtWdh)
			if warte(time.Second) {
				return
			}
		}
	}

	// 3. Papiervorschub
	if mit["vorschub"] {
		gt.setSchritt(fmt.Sprintf("Papiervorschub %d×", gtWdh))
		for i := 1; i <= gtWdh; i++ {
			_, ok := ws.gtCmd("TESTSHOOTPAPER")
			check(ok)
			if ok {
				if hasFeed {
					gt.add("ok", "Vorschub %.1f mm gestartet (%d/%d)", feed, i, gtWdh)
				} else {
					gt.add("ok", "Vorschub gestartet (%d/%d)", i, gtWdh)
				}
			}
			if warte(4 * time.Second) {
				return
			}
		}
	}

	// 4. Scheibenwechsler
	switch {
	case !mit["servo"]:
	case disc == "":
		gt.add("warn", "Firmware ohne Scheibenwechsler (vor 4.25.0) – Servo-Test übersprungen")
	default:
		gt.setSchritt(fmt.Sprintf("Scheibenwechsler %d× LG / LP", gtWdh))
		for i := 1; i <= gtWdh; i++ {
			for _, d := range []string{"LG", "LP"} {
				m, ok := ws.gtCmd("ACTION DISCIPLINE=" + d)
				check(ok)
				if ok {
					deg, _ := num(m, "servo_deg")
					gt.add("ok", "Servo auf %s (%.0f°) (%d/%d)", d, deg, i, gtWdh)
				}
				if warte(4 * time.Second) {
					return
				}
			}
		}
	}

	// 5. Temperatur
	if mit["temperatur"] {
		ws.gtTemperatur(cfgT, &fehler)
	}

	// 6. Sensoren
	if !mit["sensoren"] {
		return
	}
	gt.setSchritt(fmt.Sprintf("Sensoren: jetzt Mikrofone, Piezo und Frontplatte nacheinander antippen (%d s)", int(sensorDauer.Seconds())))
	if warte(sensorDauer) {
		return
	}
	gt.mu.Lock()
	var fehlen []string
	for _, n := range gtSensorNamen {
		if gt.sensoren[n] == 0 {
			fehlen = append(fehlen, n)
		}
	}
	gt.mu.Unlock()
	if len(fehlen) == 0 {
		gt.add("ok", "Alle Sensoren haben ausgelöst")
	} else {
		gt.add("warn", "Nicht ausgelöst: %s (Frontplatte nur, wenn verbaut)", strings.Join(fehlen, ", "))
	}
}

// gtTemperatur: Temperatur/Luftfeuchte aus STATUS protokollieren.
func (ws *WebServer) gtTemperatur(cfgT map[string]any, fehler *int) {
	gt.setSchritt("Temperatur")
	st, ok := ws.gtCmd("STATUS")
	if !ok {
		*fehler++
		return
	}
	t, hasT := num(st, "temp_c")
	rh, hasRh := num(st, "rh_pct")
	mps, _ := num(st, "sound_act_mps")
	switch {
	case hasT && hasRh:
		gt.add("ok", "Temperatur %.1f °C, Luftfeuchte %.0f %%, Schallgeschwindigkeit %.1f m/s", t, rh, mps)
	case hasT:
		gt.add("ok", "Temperatur %.1f °C, Schallgeschwindigkeit %.1f m/s", t, mps)
	case st["sound_src"] == "dht":
		gt.add("fehler", "Temperatursensor (DHT) eingeschaltet, aber noch keine gültige Messung – Anschluss prüfen")
		*fehler++
	default:
		ts, _ := num(cfgT, "temp_set_c")
		gt.add("warn", "Kein Temperatursensor aktiv (SET DHT=0) – feste Temperatur %.1f °C, Schallgeschwindigkeit %.1f m/s", ts, mps)
	}
}

// fwMindestens: Firmware-Version "4.31.0" (auch "4.31.0-xyz") >= major.minor.
func fwMindestens(ver string, major, minor int) bool {
	p := strings.SplitN(strings.SplitN(ver, "-", 2)[0], ".", 3)
	if len(p) < 2 {
		return false
	}
	ma, err1 := strconv.Atoi(p[0])
	mi, err2 := strconv.Atoi(p[1])
	if err1 != nil || err2 != nil {
		return false
	}
	return ma > major || (ma == major && mi >= minor)
}

func orDash(s string) string {
	if s == "" {
		return "–"
	}
	return s
}

func transportLabel(t string) string {
	switch t {
	case "tcp":
		return "WLAN"
	case "tcp+adapter":
		return "WLAN + Adapter"
	case "adapter":
		return "nur Adapter"
	case "serial":
		return "USB"
	case "both":
		return "USB + WLAN"
	}
	return t
}
