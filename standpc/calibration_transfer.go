// ============================================================================
// calibration_transfer.go – im Simulator freigegebene Kalibrierung vom Server
// holen und auf den ESP32 schreiben (Admin-GUI, ohne serielle Verbindung).
//
// Gegenstueck zu server/calibration_transfer.go: Der Server liefert die
// fertige Liste aus Firmware-Schluessel und SET-Wert. Hier wird sie mit der
// aktuellen Geraetekonfiguration (SHOW) verglichen und NUR das Abweichende
// geschrieben:
//   - DIST0-5 gemeinsam per "CAL IMPORT" (atomar in der Firmware: erst
//     alles validieren, dann schreiben - ein Verbindungsabbruch hinterlaesst
//     so keine halb uebernommene Kalibrierung; bis Firmware 4.19 OFS0-5 +
//     SOUNDSPEED),
//   - alle uebrigen Werte einzeln per "SET <Key>=<Value>",
//   - MICLAYOUT wird nur verglichen: die Mikrofon-Anordnung ist fest in der
//     Firmware, eine Kalibrierung fuer eine andere Anordnung wird abgelehnt.
//
// Danach wird SHOW erneut gelesen und verglichen; das Ergebnis geht an den
// Server zurueck, damit im Simulator sichtbar ist, ob/wann die Freigabe auf
// welchem Geraet angekommen ist.
//
// Bewusst immer manuell ausgeloest (Admin-GUI), nie automatisch: eine
// Konfigurationsaenderung waehrend des Schiessbetriebs soll nicht unbemerkt
// passieren.
// ============================================================================
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type firmwareSetting struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type calibrationTransfer struct {
	LaneNo   int               `json:"lane_no"`
	Settings []firmwareSetting `json:"settings"`
	// Capture: Erfassungsmodus ("isr"|"mcpwm") der Schuesse, aus denen die
	// Freigabe im Simulator berechnet wurde ("" = unbekannt) - die Offsets
	// passen nur zu einem Geraet im selben Modus (Firmware Rev 4.13.0).
	Capture    string     `json:"capture"`
	Note       string     `json:"note"`
	CreatedBy  string     `json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
	AppliedAt  *time.Time `json:"applied_at"`
	AppliedMAC *string    `json:"applied_mac"`
	AppliedOK  *bool      `json:"applied_ok"`
}

func fetchCalibrationTransfer(serverURL string, laneNo int) (*calibrationTransfer, int, error) {
	if serverURL == "" {
		return nil, http.StatusServiceUnavailable, fmt.Errorf("kein Server konfiguriert")
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(fmt.Sprintf("%s/api/lanes/%d/calibration-transfer", serverURL, laneNo))
	if err != nil {
		return nil, http.StatusBadGateway, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, http.StatusNotFound, fmt.Errorf("für Stand %d ist im Simulator keine Kalibrierung freigegeben", laneNo)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, http.StatusBadGateway, fmt.Errorf("Server antwortete mit %s", resp.Status)
	}
	var t calibrationTransfer
	if err := json.NewDecoder(resp.Body).Decode(&t); err != nil {
		return nil, http.StatusBadGateway, err
	}
	return &t, http.StatusOK, nil
}

func reportCalibrationTransferApplied(serverURL string, laneNo int, createdAt time.Time, mac string, ok bool, result any) error {
	data, err := json.Marshal(map[string]any{"created_at": createdAt, "mac": mac, "ok": ok, "result": result})
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Post(fmt.Sprintf("%s/api/lanes/%d/calibration-transfer/applied", serverURL, laneNo),
		"application/json", bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Server antwortete mit %s", resp.Status)
	}
	return nil
}

// currentSettingValue liefert den aktuellen Geraetewert eines Firmware-
// Schluessels aus dem SHOW-Telegramm - im selben Format/derselben Einheit
// wie der SET-Befehl (MAXSIGMA: SET in mm, Telegramm in 0.001mm).
func currentSettingValue(c *ConfigTelegram, key string) (string, bool) {
	f2 := func(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }
	itoa := strconv.Itoa
	if strings.HasPrefix(key, "OFS") && len(key) == 4 {
		if k := int(key[3] - '0'); k >= 0 && k < 6 && c.MicOffsetNs != nil {
			return itoa(c.MicOffsetNs[k]), true
		}
	}
	if strings.HasPrefix(key, "DIST") && len(key) == 5 {
		if k := int(key[4] - '0'); k >= 0 && k < 6 && c.MicDistUm != nil {
			return itoa(c.MicDistUm[k]), true
		}
	}
	if strings.HasPrefix(key, "MICEN") && len(key) == 6 {
		if k := int(key[5] - '0'); k >= 0 && k < 6 {
			return itoa(c.MicEnabled[k]), true
		}
	}
	switch key {
	case "MICLAYOUT":
		// bis Firmware 4.19 nicht gemeldet - damals immer flach
		if c.MicLayout == "" {
			return "flat", true
		}
		return c.MicLayout, true
	case "TEMP":
		if c.TempSetC == nil {
			return "", false
		}
		return strconv.FormatFloat(*c.TempSetC, 'f', 1, 64), true
	case "STANDOFFPAPER":
		if c.StandoffPaperMm == nil {
			return "", false
		}
		return f2(*c.StandoffPaperMm), true
	case "MICHALFX":
		if c.MicHalfXMm == nil {
			return "", false
		}
		return f2(*c.MicHalfXMm), true
	case "OFFSETX":
		return itoa(c.OffsetXUm), true
	case "OFFSETY":
		return itoa(c.OffsetYUm), true
	case "SOUNDSPEED":
		if c.SoundSetMps != nil { // Firmware >= 4.15.0: genauer Wert
			return strconv.FormatFloat(*c.SoundSetMps, 'f', 1, 64), true
		}
		if c.SoundMps == nil { // ab Firmware 4.20.0 entfallen (TEMP)
			return "", false
		}
		return itoa(*c.SoundMps), true
	// seit Firmware Rev 4.13-4.15 - aeltere Firmware meldet sie nicht (ok=false)
	case "CAPTURE":
		if c.Capture == "" {
			return "", false
		}
		return strings.ToUpper(c.Capture), true
	case "WALKK":
		if c.WalkK == nil {
			return "", false
		}
		return strconv.FormatFloat(*c.WalkK, 'f', 3, 64), true
	case "WALKCAL":
		return optItoa(c.WalkCal)
	case "WALKMAX":
		return optItoa(c.WalkMaxUs)
	case "DHT":
		return optItoa(c.Dht)
	case "RAWLOG":
		return optItoa(c.RawLog)
	// Zonen-Kalibrierung (Firmware Rev 4.17.0) - ZBAND/ZBLEND/ZCAL<Zone>
	// stehen nicht im config, sondern in der SHOWZONES-Antwort (ZoneSets)
	case "ZONES":
		return optItoa(c.Zones)
	case "ZHOLE":
		return optItoa(c.ZHoleUm)
	case "ZBAND", "ZBLEND", "ZCALA", "ZCALB", "ZCALC":
		z := c.ZoneSets
		if z == nil {
			return "", false
		}
		switch key {
		case "ZBAND":
			return itoa(z.ZBandUm), true
		case "ZBLEND":
			return itoa(z.ZBlendUm), true
		case "ZCALA":
			return z.A.zcalValue(), true
		case "ZCALB":
			return z.B.zcalValue(), true
		}
		return z.C.zcalValue(), true
	case "BSHIFTPCT":
		return itoa(c.BulletShiftPct), true
	case "BSHIFTCAP":
		return f2(c.BulletShiftCapMm), true
	case "RADIUS":
		return itoa(c.ClusterRadiusUm), true
	// seit Firmware Rev 4.12.0 - aeltere Firmware meldet sie nicht (ok=false)
	case "CLUSTERCORR":
		return optItoa(c.ClusterCorr)
	case "CLUSTERITER":
		return optItoa(c.ClusterIter)
	case "LSQ":
		return optItoa(c.LSQ)
	case "LSQPELLETR":
		if c.LSQPelletRMm == nil {
			return "", false
		}
		return f2(*c.LSQPelletRMm), true
	case "ALGO":
		return strings.ToUpper(c.Algo), true
	case "BUFFER": // seit Firmware Rev 4.21.0
		return optItoa(c.Buffer)
	case "PELLETR":
		return f2(c.PelletRMm), true
	case "MAXSIGMA":
		return f2(float64(c.MaxSigmaUm) / 1000), true
	case "PIEZOMIN":
		return itoa(c.PiezoMinUs), true
	case "PIEZOMAX":
		return itoa(c.PiezoMaxUs), true
	case "MINMICS":
		return itoa(c.MinMics), true
	case "PIEZO":
		return itoa(c.UsePiezo), true
	// uebrige Betriebsparameter (fuer die Konfigurationssicherung, siehe
	// config_backup.go - die Simulator-Freigabe enthaelt nur die obigen)
	case "LANE":
		return itoa(c.Lane), true
	case "DEBOUNCE":
		return itoa(c.DebounceMs), true
	case "REJECTLOCK":
		return itoa(c.RejectLockoutMs), true
	case "WINDOW":
		return itoa(c.WindowMs), true
	case "DEBUG":
		return itoa(c.Debug), true
	case "OUTLIER":
		return itoa(c.OutlierUm), true
	case "MINCLUSTER":
		return itoa(c.MinClusterHits), true
	case "MAXPRECISION":
		return itoa(c.MaxPrecisionUm), true
	case "TDOA":
		return itoa(c.TDOAUs), true
	case "CALSHOTS":
		return itoa(c.CalShots), true
	case "PAPERFEED":
		return f2(c.PaperFeedMm), true
	case "PAPERSPEED":
		return f2(c.PaperSpeedMmps), true
	case "PAPERAUTO":
		return itoa(c.PaperAuto), true
	case "PAPERTRIGGER":
		return strings.ToUpper(c.PaperTrigger), true
	case "PAPERDIR":
		return itoa(c.PaperDirInvert), true
	case "PAPERJOGSPEED":
		return f2(c.PaperJogSpeedMmps), true
	case "SERVOLP": // Scheibenwechsler, Firmware Rev 4.25.0
		return optItoa(c.ServoLpDeg)
	case "SERVOLG":
		return optItoa(c.ServoLgDeg)
	case "FRONT": // Frontplatten-Sensor, Firmware Rev 4.28.0
		return optItoa(c.Front)
	case "LGFEED": // Vorschub nach Umschalten auf LG, Firmware Rev 4.29.1
		if c.LgFeedMm == nil {
			return "", false
		}
		return f2(*c.LgFeedMm), true
	case "LGOVERSHOOT": // Ueberfahren beim Wechsel auf LG, Firmware Rev 4.32.0
		return optItoa(c.LgOvershootDeg)
	}
	return "", false
}

// targetForDevice passt einen Zielwert an die Firmware des Geraets an:
// SOUNDSPEED nimmt erst ab Rev 4.15.0 Nachkommastellen an (erkennbar an
// sound_set_mps im SHOW) - fuer aeltere Firmware wird ganzzahlig gerundet
// (nur noch fuer gespeicherte Konfigurationen von Geraeten bis 4.19).
func targetForDevice(c *ConfigTelegram, s firmwareSetting) string {
	if s.Key == "SOUNDSPEED" && c != nil && c.SoundSetMps == nil {
		if f, err := strconv.ParseFloat(s.Value, 64); err == nil {
			return strconv.Itoa(int(math.Round(f)))
		}
	}
	return s.Value
}

func optItoa(v *int) (string, bool) {
	if v == nil {
		return "", false
	}
	return strconv.Itoa(*v), true
}

// settingEqual: Zahlen mit Toleranz (Float-Werte kommen als %.2f), sonst
// Textvergleich ohne Gross-/Kleinschreibung (ALGO).
func settingEqual(a, b string) bool {
	fa, errA := strconv.ParseFloat(a, 64)
	fb, errB := strconv.ParseFloat(b, 64)
	if errA == nil && errB == nil {
		return math.Abs(fa-fb) < 0.005
	}
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

type transferItem struct {
	Key     string `json:"key"`
	Current string `json:"current"` // "" = unbekannt (Geraet nicht verbunden bzw. Schluessel nicht im SHOW)
	Target  string `json:"target"`
	Changed bool   `json:"changed"`
	// Unsupported: Geraet ist verbunden, kennt den Schluessel aber nicht
	// (aeltere Firmware, z.B. CLUSTERCORR vor Rev 4.12.0) - wird nicht
	// geschrieben (SET wuerde mit Fehler abgelehnt) und zaehlt nicht als
	// Abweichung.
	Unsupported bool `json:"unsupported,omitempty"`
}

func diffTransfer(c *ConfigTelegram, settings []firmwareSetting) []transferItem {
	items := make([]transferItem, 0, len(settings))
	for _, s := range settings {
		s.Value = targetForDevice(c, s)
		it := transferItem{Key: s.Key, Target: s.Value, Changed: true}
		if c != nil {
			if cur, ok := currentSettingValue(c, s.Key); ok {
				it.Current = cur
				it.Changed = !settingEqual(cur, s.Value)
			} else if firmwareOptionalKeys[s.Key] {
				it.Changed, it.Unsupported = false, true
			}
		}
		items = append(items, it)
	}
	return items
}

// firmwareOptionalKeys: Schluessel, die erst neuere Firmware kennt - fehlen
// sie im SHOW eines verbundenen Geraets, werden sie bei der Uebernahme
// uebersprungen statt als Fehler zu enden.
var firmwareOptionalKeys = map[string]bool{
	"CLUSTERCORR": true, "CLUSTERITER": true, "LSQ": true, "LSQPELLETR": true,
	"CAPTURE": true, "WALKK": true, "WALKCAL": true, "WALKMAX": true, "DHT": true, "RAWLOG": true,
	"ZONES": true, "ZHOLE": true, "ZBAND": true, "ZBLEND": true, "ZCALA": true, "ZCALB": true, "ZCALC": true,
	"BUFFER": true, "SERVOLP": true, "SERVOLG": true, "FRONT": true, "LGFEED": true, "LGOVERSHOOT": true,
}

// layoutMismatch: Fehlermeldung, wenn die Freigabe fuer eine andere
// Mikrofon-Anordnung bestimmt wurde, als das Geraet hat (Firmware Rev
// 4.20.0) - "" wenn passend oder kein Geraet verbunden.
func layoutMismatch(items []transferItem) string {
	for _, it := range items {
		if it.Key == "MICLAYOUT" && it.Changed && it.Current != "" {
			return fmt.Sprintf("Die Kalibrierung gilt für die Mikrofon-Anordnung „%s“, das Gerät hat „%s“ "+
				"(Firmware ab 4.20.0: „angled“, vorher „flat“). Im Simulator mit der passenden Anordnung neu kalibrieren.",
				it.Target, it.Current)
		}
	}
	return ""
}

// setCommand: SET-Befehl fuer einen Schluessel - die Zonen-Saetze
// (ZCALA/B/C) gehen als "SET ZCAL=<Zone>,<Werte>" (Firmware Rev 4.17.0).
func setCommand(key, value string) string {
	if strings.HasPrefix(key, "ZCAL") && len(key) == 5 {
		return fmt.Sprintf("SET ZCAL=%s,%s", key[4:], value)
	}
	return fmt.Sprintf("SET %s=%s", key, value)
}

// readDeviceConfig: SHOW und - bei Firmware mit Zonen - SHOWZONES, damit
// auch die Zonen-Saetze verglichen werden koennen.
func (ws *WebServer) readDeviceConfig(c *ConfigTelegram) error {
	if err := ws.queryTelegram("SHOW", "config", c); err != nil {
		return err
	}
	if c.Zones != nil {
		var z ZonesTelegram
		if err := ws.queryTelegram("SHOWZONES", "zones", &z); err == nil {
			c.ZoneSets = &z
		}
	}
	return nil
}

func isCalImportKey(key string) bool {
	return key == "SOUNDSPEED" || (strings.HasPrefix(key, "OFS") && len(key) == 4) ||
		(strings.HasPrefix(key, "DIST") && len(key) == 5)
}

// transferCommands baut die Befehlsfolge fuer die abweichenden Werte: ein
// CAL IMPORT (mit ALLEN Kalibrierwerten - DIST0-5 bzw. bis Firmware 4.19
// OFS0-5 + SOUNDSPEED -, damit sie garantiert zusammenpassen), dann je ein
// SET. MICLAYOUT wird nie gesendet (fest in der Firmware).
func transferCommands(items []transferItem) []string {
	var cmds []string
	calChanged := false
	var cal []string
	for _, it := range items {
		if isCalImportKey(it.Key) {
			cal = append(cal, it.Key+"="+it.Target)
			calChanged = calChanged || it.Changed
		}
	}
	if calChanged {
		cmds = append(cmds, "CAL IMPORT "+strings.Join(cal, ","))
	}
	for _, it := range items {
		if it.Changed && !isCalImportKey(it.Key) && it.Key != "MICLAYOUT" {
			cmds = append(cmds, setCommand(it.Key, it.Target))
		}
	}
	return cmds
}

func countChanged(items []transferItem) int {
	n := 0
	for _, it := range items {
		if it.Changed {
			n++
		}
	}
	return n
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// handleAdminTransfer: GET /admin/api/transfer - Freigabe vom Server holen,
// Geraetekonfiguration frisch lesen und die Unterschiede liefern.
func (ws *WebServer) handleAdminTransfer(w http.ResponseWriter, r *http.Request) {
	t, status, err := fetchCalibrationTransfer(ws.cfg.ServerURL, ws.cfg.LaneNo)
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}
	var cfg ConfigTelegram
	showErr := ws.readDeviceConfig(&cfg)
	var cur *ConfigTelegram
	if showErr == nil {
		cur = &cfg
	}
	items := diffTransfer(cur, t.Settings)
	resp := map[string]any{
		"lane_no": ws.cfg.LaneNo, "transfer": t, "items": items, "changed": countChanged(items),
		"mac": ws.deviceState.CurrentMAC(), "device_connected": showErr == nil,
	}
	if msg := ws.transferCaptureMismatch(t); msg != "" {
		resp["capture_error"] = msg
	}
	if msg := layoutMismatch(items); msg != "" {
		resp["layout_error"] = msg
	}
	if showErr != nil {
		resp["device_error"] = showErr.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}

// sendChecked sendet einen Befehl und wertet die Antwort aus: SendCommand
// liefert eine Firmware-Fehlermeldung ({"type":"error","msg":...}) als
// normale Antwortzeile, nicht als Fehler - ein abgelehnter Wert (z.B.
// ausserhalb des Wertebereichs) wuerde sonst als uebernommen gelten.
func (ws *WebServer) sendChecked(cmd string) error {
	_, err := ws.sendCheckedReboot(cmd)
	return err
}

// sendCheckedReboot wie sendChecked, meldet zusaetzlich, ob die Firmware
// fuer die Aenderung einen Neustart verlangt ("reboot_required":true, z.B.
// SET CAPTURE oder Netzwerk-Schluessel).
func (ws *WebServer) sendCheckedReboot(cmd string) (bool, error) {
	lines, err := ws.cmds.SendCommand(cmd, 0)
	if err != nil {
		return false, err
	}
	reboot := false
	for _, l := range lines {
		var t struct {
			Type           string `json:"type"`
			Msg            string `json:"msg"`
			RebootRequired bool   `json:"reboot_required"`
		}
		if json.Unmarshal(l, &t) == nil {
			if t.Type == "error" {
				return false, fmt.Errorf("Gerät meldet Fehler: %s", t.Msg)
			}
			reboot = reboot || t.RebootRequired
		}
	}
	return reboot, nil
}

// queryTelegram sendet cmd und dekodiert die erste Antwortzeile vom Typ
// typ direkt aus der Antwort - unabhaengig davon, wann dispatchLine() den
// DeviceState aktualisiert (dort wird die Zeile erst NACH der Zustellung an
// SendCommand verarbeitet).
func (ws *WebServer) queryTelegram(cmd, typ string, v any) error {
	if cfg, ok := v.(*ConfigTelegram); ok && typ == "config" && ws.deviceState != nil {
		return ws.queryConfig(cmd, cfg)
	}
	lines, err := ws.cmds.SendCommand(cmd, 0)
	if err != nil {
		return err
	}
	for _, l := range lines {
		var h struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(l, &h) == nil && h.Type == typ {
			return json.Unmarshal(l, v)
		}
	}
	return fmt.Errorf("keine %q-Antwort auf %s", typ, cmd)
}

// queryConfig: Sonderfall von queryTelegram fuer SHOW. Die Firmware (bis
// Rev 4.11.5) haengt "corr" nur an Zeilen an, die in ihren 160-Byte-
// Hilfspuffer passen - das ~900 Byte lange config-Telegramm kommt daher
// OHNE corr an, SendCommand lief in den Timeout ("Gerät nicht erreichbar:
// keine Antwort innerhalb von 2s" bei der Kalibrier-Uebernahme). Statt der
// korrelierten Antwort zaehlt deshalb das erste config-Telegramm, das nach
// dem Senden eintrifft (dispatchLine -> DeviceState.SetConfig) - funktioniert
// mit alter wie mit korrigierter Firmware gleichermassen.
func (ws *WebServer) queryConfig(cmd string, v *ConfigTelegram) error {
	seq, changed := ws.deviceState.ConfigWatch()
	errCh := make(chan error, 1)
	go func() {
		_, err := ws.cmds.SendCommand(cmd, 0)
		errCh <- err
	}()
	timeout := time.NewTimer(defaultCommandTimeout)
	defer timeout.Stop()
	for {
		select {
		case <-changed:
			if c := ws.deviceState.ConfigAfter(seq); c != nil {
				*v = *c
				return nil
			}
			_, changed = ws.deviceState.ConfigWatch()
		case err := <-errCh:
			if err != nil {
				return err // nicht gesendet (keine Verbindung) oder Timeout
			}
			errCh = nil // corr-Antwort ohne config: weiter auf das Telegramm warten
		case <-timeout.C:
			return fmt.Errorf("keine %q-Antwort auf %s innerhalb von %s", "config", cmd, defaultCommandTimeout)
		}
	}
}

type transferStep struct {
	Cmd   string `json:"cmd"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// applyResult: Ergebnis von applySettings (Antwort der Admin-GUI und
// Rueckmeldung an den Server).
type applyResult struct {
	OK bool `json:"ok"`
	// RebootRequired: mindestens eine Aenderung wirkt erst nach einem
	// Neustart des Geraets (SET CAPTURE).
	RebootRequired bool           `json:"reboot_required,omitempty"`
	Steps          []transferStep `json:"steps"`
	Remaining      []transferItem `json:"remaining"`
	MAC            string         `json:"mac"`
}

// applySettings schreibt die von settings abweichenden Werte auf das Geraet
// (CAL IMPORT fuer OFS0-5/SOUNDSPEED, sonst SET) und prueft per SHOW nach.
// Gemeinsam genutzt von der Simulator-Freigabe und der Wiederherstellung
// aus dem Konfigurationsverlauf. Liefert bei Vorbedingungsfehlern (Geraet
// nicht erreichbar, laufende Kalibrierung) HTTP-Status + Fehler.
func (ws *WebServer) applySettings(settings []firmwareSetting) (applyResult, int, error) {
	// Waehrend CAL START darf nichts umgestellt werden (die Firmware sammelt
	// dann gerade Kalibrierschuesse mit den bisherigen Offsets).
	var cal CalTelegram
	if err := ws.queryTelegram("CAL STATUS", "cal", &cal); err != nil {
		return applyResult{}, http.StatusBadGateway, fmt.Errorf("Gerät nicht erreichbar: %w", err)
	}
	if cal.State == "waiting" || cal.State == "start" {
		return applyResult{}, http.StatusConflict, fmt.Errorf("Am Gerät läuft gerade eine Kalibrierung (CAL START) - erst abschließen oder abbrechen.")
	}
	var before ConfigTelegram
	if err := ws.readDeviceConfig(&before); err != nil {
		return applyResult{}, http.StatusBadGateway, fmt.Errorf("Gerätekonfiguration nicht lesbar: %w", err)
	}

	items := diffTransfer(&before, settings)
	if msg := layoutMismatch(items); msg != "" {
		return applyResult{}, http.StatusConflict, fmt.Errorf("%s", msg)
	}

	res := applyResult{Steps: []transferStep{}, Remaining: []transferItem{}}
	for _, cmd := range transferCommands(items) {
		st := transferStep{Cmd: cmd, OK: true}
		reboot, err := ws.sendCheckedReboot(cmd)
		if err != nil {
			st.OK, st.Error = false, err.Error()
		}
		res.RebootRequired = res.RebootRequired || reboot
		res.Steps = append(res.Steps, st)
	}

	var afterCfg ConfigTelegram
	var after []transferItem
	if err := ws.readDeviceConfig(&afterCfg); err != nil {
		after = diffTransfer(nil, settings) // Kontrolle nicht moeglich -> alles als offen melden
	} else {
		after = diffTransfer(&afterCfg, settings)
	}
	for _, it := range after {
		if it.Changed {
			res.Remaining = append(res.Remaining, it)
		}
	}
	res.OK = len(res.Remaining) == 0
	for _, st := range res.Steps {
		res.OK = res.OK && st.OK
	}
	res.MAC = ws.deviceState.CurrentMAC()
	return res, http.StatusOK, nil
}

// handleAdminTransferApply: POST /admin/api/transfer/apply {created_at} -
// schreibt die Abweichungen genau der Freigabe, die der Admin angezeigt
// bekam (created_at), prueft per SHOW nach und meldet an den Server.
func (ws *WebServer) handleAdminTransferApply(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CreatedAt time.Time `json:"created_at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "ungueltiger Body", http.StatusBadRequest)
		return
	}
	t, status, err := fetchCalibrationTransfer(ws.cfg.ServerURL, ws.cfg.LaneNo)
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}
	if !t.CreatedAt.Equal(body.CreatedAt) {
		http.Error(w, "Die Freigabe wurde im Simulator inzwischen geändert - bitte erneut prüfen.", http.StatusConflict)
		return
	}
	if msg := ws.transferCaptureMismatch(t); msg != "" {
		http.Error(w, msg, http.StatusConflict)
		return
	}
	res, status, err := ws.applySettings(t.Settings)
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}
	resp := map[string]any{"ok": res.OK, "steps": res.Steps, "remaining": res.Remaining, "mac": res.MAC,
		"reboot_required": res.RebootRequired}
	if err := reportCalibrationTransferApplied(ws.cfg.ServerURL, ws.cfg.LaneNo, t.CreatedAt, res.MAC, res.OK,
		map[string]any{"steps": res.Steps, "remaining": res.Remaining}); err != nil {
		resp["report_error"] = "Rückmeldung an den Server fehlgeschlagen: " + err.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}

// transferCaptureMismatch prueft, ob die Freigabe zum aktiven Erfassungsmodus
// des Geraets passt (siehe captureMismatch) - "" wenn ja oder unbekannt.
func (ws *WebServer) transferCaptureMismatch(t *calibrationTransfer) string {
	if t.Capture == "" {
		return ""
	}
	var st StatusTelegram
	if err := ws.queryTelegram("STATUS", "status", &st); err != nil {
		return ""
	}
	c := t.Capture
	return captureMismatch(&c, st.Capture)
}

// ---------------------------------------------------------------------------
// Beliebige gespeicherte Kalibrierung dieses Stands waehlen (statt nur der
// zuletzt im Simulator freigegebenen): der Server setzt sie als Freigabe,
// danach laeuft alles wie gewohnt (pruefen, uebernehmen, Rueckmeldung).
// ---------------------------------------------------------------------------

// handleAdminTransferConfigs: GET /admin/api/transfer/configs - die fuer
// diesen Stand im Simulator gespeicherten Kalibrierungen (neueste zuerst).
func (ws *WebServer) handleAdminTransferConfigs(w http.ResponseWriter, r *http.Request) {
	if ws.cfg.ServerURL == "" {
		http.Error(w, "kein Server konfiguriert", http.StatusServiceUnavailable)
		return
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(fmt.Sprintf("%s/api/lanes/%d/simulator-configs", ws.cfg.ServerURL, ws.cfg.LaneNo))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		http.Error(w, "Server antwortete mit "+resp.Status, http.StatusBadGateway)
		return
	}
	var list []json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// handleAdminTransferSelect: POST /admin/api/transfer/select {id} - die
// gewaehlte Kalibrierung beim Server als Freigabe fuer diesen Stand setzen.
func (ws *WebServer) handleAdminTransferSelect(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ID == "" {
		http.Error(w, "id erforderlich", http.StatusBadRequest)
		return
	}
	if ws.cfg.ServerURL == "" {
		http.Error(w, "kein Server konfiguriert", http.StatusServiceUnavailable)
		return
	}
	data, _ := json.Marshal(body)
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Post(fmt.Sprintf("%s/api/lanes/%d/calibration-transfer/from-config", ws.cfg.ServerURL, ws.cfg.LaneNo),
		"application/json", bytes.NewReader(data))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		json.NewDecoder(resp.Body).Decode(&e)
		if e.Error == "" {
			e.Error = "Server antwortete mit " + resp.Status
		}
		http.Error(w, e.Error, http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
