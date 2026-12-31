// ============================================================================
// session.go – Anbindung an den zentralen Server + Probe/Wertung-Steuerung
//
// Der Stand-PC pollt GET {server_url}/api/lanes/{lane_no}/session und
// uebernimmt automatisch:
//   - die aktive session_id (fuer die DB-Schreibung)
//   - die KALIBRIERUNG des Stands (Sensorpositionen, Blechwinkel,
//     Offsets, Schallgeschwindigkeit) -> der TDOA-Solver wird zur
//     Laufzeit ausgetauscht; die lokale config.json dient nur noch
//     als Fallback fuer den Offline-/Trainingsbetrieb
//   - die Disziplin (Name -> DisciplineDef aus Standardtabelle)
//   - den Modus (mode): Server kann direkt "wertung" signalisieren
//
// Modus-Regeln:
//   - Start ist immer "probe", ausser die Disziplin hat TrialShots == 0
//   - Umschalten probe -> wertung: jederzeit moeglich; setzt History zurueck
//   - Umschalten wertung -> probe: nur wenn noch kein Wertungsschuss
//     abgegeben wurde (wertungCount == 0)
//   - Sessionwechsel: immer Neustart mit "probe"
//
// ============================================================================
package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"
)

const (
	ModeProbe   = "probe"
	ModeWertung = "wertung"
)

// serverSession: Antwort von /api/lanes/{no}/session
type serverSession struct {
	SessionID   string `json:"session_id"`
	Status      string `json:"status"`
	Discipline  string `json:"discipline"`
	Mode        string `json:"mode"`        // optionales Signal: "wertung" -> sofort umschalten
	Maintenance bool   `json:"maintenance"` // Wartungs-Schuetze, siehe maintenance_rawlog.go
	// Fotokalibrierung: Papiervorschub aus (nur bei Wartung), maintenance_paper.go
	PaperFeedOff bool `json:"paper_feed_off"`
	Shooter     string `json:"shooter"`
	EventName   string `json:"event_name"`
	EventType   string `json:"event_type"` // einzel | runde | gruppe
	// Stechschuss (server/rwk_stechen.go): Durchgang (0 = kein Stechen) und
	// das Gesamtergebnis der Wertungs-Session fuer die Anzeige
	StechenNo     int           `json:"stechen_no"`
	Timing        *serverTiming `json:"timing"` // Schiesszeit, siehe timing.go
	BaseTotal     string        `json:"base_total"`
	SensorPosRaw  []sensorXY    `json:"sensor_pos"`
	PlateAngleDeg float64       `json:"plate_angle_deg"`
	SoundSpeedMPS float64       `json:"sound_speed_mps"`
	PlateOffsetX  float64       `json:"plate_offset_x"`
	PlateOffsetY  float64       `json:"plate_offset_y"`

	// Disziplinparameter, vom Server autoritativ mitgeliefert (siehe
	// server/store.go ActiveSessionForLane) - ersetzt den frueheren
	// Namens-Lookup gegen die lokale disciplines.json, der bei Abweichungen
	// zwischen Server und Stand-PC (fehlender/veralteter lokaler Eintrag)
	// dazu fuehrte, dass Probe/Wertung-Zaehlung und Scheiben-Abschluss nie
	// griffen.
	TrialShots     int  `json:"trial_shots"`
	ScoringShots   int  `json:"scoring_shots"`
	ShotsPerSeries int  `json:"shots_per_series"`
	DecimalScoring bool `json:"decimal_scoring"`
	TargetNo       int  `json:"target_no"`
	// Wertungsmethode bei Glücksscheiben (siehe glueck.go)
	GlueckWertung string `json:"glueck_wertung"`
	// Anzeige: "voll" (Standard), "teilverdeckt" (Trefferbild grafisch, aber
	// Ring/Zehntel/Teiler als "-"), "verdeckt" (auch kein Trefferbild) -
	// siehe server/store.go ActiveSessionForLane und web.go maskShot.
	Anzeige string `json:"anzeige"`

	// Authoritativer Schusszaehler-Stand dieser Session, server-seitig aus
	// den tatsaechlich gespeicherten Schuessen ermittelt (server/store.go
	// ActiveSessionForLane) - wird bei JEDER neuen Zuweisung dieser Session
	// uebernommen (Neustart am selben Stand-PC, aber auch Standwechsel auf
	// einen ANDEREN Stand-PC, der lokal keine Vorgeschichte fuer diese
	// Session hat). Verhindert doppelte/falsche Seriennummern und falsches
	// Probe/Wertung-Zaehlen nach einem Standwechsel.
	LastShotNo        int `json:"last_shot_no"`
	ProbeCount        int `json:"probe_count"` // mehrteilig: im aktuellen Teil
	WertungShotsFired int `json:"wertung_shots_fired"`

	// Mehrteilige Disziplin (series.go): Teile, aktueller Teil (1-basiert,
	// nach den gespeicherten Wertungsschuessen) und "Serie starten" aus der
	// Standsteuerung
	Parts         []PartDef `json:"parts"`
	PartNo        int       `json:"part_no"`
	SeriesStartMs int64     `json:"series_start_ms"`
	SeriesSeq     int       `json:"series_seq"`
	SeriesHard    bool      `json:"series_hard"` // Zeitmodus "hard" des Wettkampfs fuer den Serien-Takt
}

// Das Datenmodell speichert Sensorpositionen als [{"x":..,"y":..}]
type sensorXY struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// PSLaneInfoLocal: Antwort von /api/lanes/{no}/preisschiessen - Spiegel von
// PSLaneInfo im zentralen Server (server/preisschiessen.go). nil/absent
// bedeutet: an diesem Stand laeuft aktuell kein Preisschiessen.
type PSLaneInfoLocal struct {
	PreisschiessenName string  `json:"preisschiessen_name"`
	TeilnehmerID       string  `json:"teilnehmer_id"`
	TeilnehmerNr       int     `json:"teilnehmer_nr"`
	ShooterName        string  `json:"shooter_name"`
	Guthaben           float64 `json:"guthaben"`
	Pending            bool    `json:"pending"`
	// NeedsTeilnehmer: Stand ist fuer Preisschiessen-Selbstbedienung
	// reserviert und wartet auf die Selbstauswahl eines Teilnehmers (siehe
	// server/preisschiessen.go PSLaneInfo.NeedsTeilnehmer) - alle
	// Teilnehmer-Felder oben sind dann leer.
	NeedsTeilnehmer    bool           `json:"needs_teilnehmer,omitempty"`
	CurrentScheibeName string         `json:"current_scheibe_name,omitempty"`
	CurrentTargetColor string         `json:"current_target_color,omitempty"`
	ScheibenTypen      []PSScheibeTyp `json:"scheiben_typen"`
	Angebot            PSAngebotLocal `json:"angebot"`
}

type PSScheibeTyp struct {
	ScheibeID string `json:"scheibe_id"`
	Name      string `json:"name"`
	Gekauft   int    `json:"gekauft"`
	Beendet   int    `json:"beendet"`
}

type PSAngebotLocal struct {
	Scheiben []PSAngebotItem `json:"scheiben"`
	Sets     []PSAngebotItem `json:"sets"`
}

// PSAngebotItem deckt sowohl PSScheibe als auch PSSet ab - vom Browser
// werden nur id/name/price genutzt.
type PSAngebotItem struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Price float64 `json:"price"`
}

// StatusInfo wird an den Browser gesendet wenn sich Modus oder Disziplin aendern.
type StatusInfo struct {
	LaneNo         int            `json:"lane_no"`
	Mode           string         `json:"mode"`
	Discipline     *DisciplineDef `json:"discipline"`
	DisciplineName string         `json:"discipline_name,omitempty"` // Klarname (Fallback wenn kein lok. Match)
	Shooter        string         `json:"shooter"`
	EventName      string         `json:"event_name,omitempty"`
	EventType      string         `json:"event_type,omitempty"`   // einzel | runde | gruppe
	StechenNo      int            `json:"stechen_no,omitempty"`   // Stechschuss-Durchgang (0 = keiner)
	BaseTotal      string         `json:"base_total,omitempty"`   // Gesamtergebnis bei Stechschuss
	Timer          TimerInfo      `json:"timer"`                  // Schiesszeit (timing.go)
	UILocked       bool           `json:"ui_locked"`              // Bedienung gesperrt (uilock.go)
	NowMs          int64          `json:"now_ms"`                 // Stand-PC-Uhr beim Senden (Abgleich im Browser)
	WertungCount   int            `json:"wertung_count"`          // abgegebene Wertungsschuesse
	Notification   string         `json:"notification,omitempty"` // einmaliger Hinweis fuer den Browser
	HistoryGen     int            `json:"history_gen"`            // aendert sich bei jedem ResetHistory (Session-/Modus-/Disziplinwechsel)
	DevMode        bool           `json:"dev_mode"`               // Entwicklermodus (Schuesse per Mausklick), global vom Server
	Push           bool           `json:"push,omitempty"`         // stehende Verbindung zum Server (push.go)
	Standalone     bool           `json:"standalone,omitempty"`   // Betrieb ohne Server (lokale Durchgaenge)
	SessionID      string         `json:"session_id,omitempty"`   // nur im Standalone-Betrieb (lokale Session)
}

type SessionManager struct {
	cfg         *Config
	web         *WebServer
	disciplines []DisciplineDef // geladene Disziplinliste

	mu        sync.RWMutex
	sessionID string
	shooter   string
	// maintenance: aktuelle Session ist eine Wartungs-Session (siehe
	// maintenance_rawlog.go - dann werden die Rohdaten automatisch aktiviert)
	maintenance bool
	paperOff    bool // Wartung mit abgeschaltetem Papiervorschub (maintenance_paper.go)
	solver      *TDOASolver
	shotNo      int // PC-seitiger Zaehler, 1-basiert je Session

	mode              string         // ModeProbe | ModeWertung
	discipline        *DisciplineDef // aktuelle Disziplin; nil = keine
	rawDiscipline     string         // Disziplinname vom Server (auch wenn kein lokaler Match)
	probeCount        int            // Probeschuesse in dieser Disziplinen-Phase
	wertungCount      int            // Wertungsschuesse in dieser Session (gedeckelt auf ScoringShots)
	wertungShotsFired int            // ALLE Wertungsschuesse inkl. Ueberzahl (fuer Serien-Nummerierung)
	eventName         string         // Veranstaltungsname (leer = Training/kein Event)
	eventType         string         // einzel | runde | gruppe
	stechenNo         int            // Stechschuss-Durchgang (0 = keiner)
	baseTotal         string         // Gesamtergebnis der Wertungs-Session beim Stechschuss
	timing            serverTiming   // Schiesszeit vom Server (timing.go)
	clockOffsetMs     int64          // Server-Uhr minus Stand-PC-Uhr
	wertungSinceMs    int64          // lokaler Wechsel in die Wertung (0 = unbekannt)
	uiLocked          bool           // Bedienung gesperrt (uilock.go)

	// Mehrteilige Disziplin und Serien-Takt (series.go)
	baseDiscipline    *DisciplineDef // ganze Disziplin mit Teilen (nil = einteilig)
	partIdx           int            // laufender Teil (0-basiert)
	seriesOffset      int            // Wertungsserien der vorigen Teile
	probeSeriesOffset int            // Probeserien der vorigen Teile
	seriesStartMs     int64          // Start der laufenden Serie (0 = keine)
	seriesShots       int            // gezaehlte Schuesse der laufenden Serie
	seriesWindows     map[int]bool   // Schnellfeuer: belegte Feuerfenster
	seriesSeq         int            // zuletzt uebernommener Serienstart der Standsteuerung
	seriesFilled      bool           // Fehlschuesse der laufenden Serie schon eingetragen
	seriesHard        bool           // Serien-Takt wird durchgesetzt (Zeitmodus hard des Wettkampfs)
	pendingMissed     int            // noch einzutragende Fehlschuesse (Serienstart der Standsteuerung)
	emitMissed        func()         // traegt einen Fehlschuss 0 ein (main.go)

	psInfo  *PSLaneInfoLocal    // Preisschiessen-Zustand des Stands; nil = kein Preisschiessen
	wkInfo  *WKSelfServiceLocal // Wettkampf-Selbstbedienung (wk_selfservice.go); nil = keine
	devMode bool                // Entwicklermodus (Schuesse per Mausklick), global vom Server gepollt
	// standaloneReady: Run() hat im Standalone-Betrieb einen gespeicherten
	// Durchgang wiederhergestellt bzw. geprueft - erst danach schreibt ein
	// Disziplinwechsel die State-Datei (sonst ueberschriebe die Start-
	// Disziplin aus main() den wiederherzustellenden Zustand).
	standaloneReady bool
	// Serverbetrieb: firstPollDone = erster Abruf beim Server versucht (vorher
	// wird die State-Datei nicht ueberschrieben); serverSeen = Server hat
	// mindestens einmal geantwortet (danach keine Offline-Wiederherstellung).
	firstPollDone bool
	serverSeen    bool
	// Weckruf vom Server (push.go): wakeCh stoesst einen Abfragezyklus an,
	// pushConnected = stehende Verbindung aktiv (Abfrage dann nur alle 10 s)
	wakeCh        chan struct{}
	pushConnected bool

	// fuer PollNow() (sofortiges Nachziehen nach lokaler Aktion, ohne auf
	// den naechsten 3s-Tick zu warten) - in Run() gesetzt.
	pollClient *http.Client
	sessionURL string
	psURL      string
	devModeURL string

	// pollCycleMu serialisiert komplette Poll-Zyklen (poll+pollPreisschiessen+
	// pollDevMode): der periodische 3s-Ticker (Run) und ein durch eine lokale
	// Aktion ausgeloestes PollNow() (z.B. "Scheibe waehlen") liefen bisher
	// unsynchronisiert nebenlaeufig. Traf eine noch laufende, VOR der Aktion
	// gestartete Ticker-Anfrage erst NACH der PollNow()-Antwort ein, ueberschrieb
	// ihr veralteter Preisschiessen-Stand (m.psInfo, per Broadcast an den
	// Browser) den gerade frisch geholten, korrekten - das liess das
	// Selbstbedienungs-Menue am Stand-PC unerwartet mit veralteten/leeren
	// Daten wieder aufspringen. Mit dem Lock wartet PollNow() einen laufenden
	// Ticker-Zyklus einfach ab und holt danach garantiert frische Daten.
	pollCycleMu sync.Mutex
}

func NewSessionManager(cfg *Config, web *WebServer, disciplines []DisciplineDef) *SessionManager {
	return &SessionManager{
		cfg:         cfg,
		web:         web,
		disciplines: disciplines,
		solver:      NewTDOASolver(cfg),
		wakeCh:      make(chan struct{}, 1),
		mode:        ModeProbe,
	}
}

// ReloadDisciplines ersetzt die Disziplinliste zur Laufzeit.
// Die aktuelle Disziplin bleibt erhalten wenn sie noch in der neuen Liste vorhanden ist.
func (m *SessionManager) ReloadDisciplines(defs []DisciplineDef) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.disciplines = defs
	// Aktuelle Disziplin neu suchen; sonst nil
	if m.discipline != nil {
		name := m.discipline.Name
		m.discipline = nil
		for i := range defs {
			if defs[i].Name == name {
				m.discipline = &m.disciplines[i]
				break
			}
		}
	}
	m.web.BroadcastStatus(m.statusLocked())
}

// ListDisciplines gibt die geladene Disziplinliste zurück.
func (m *SessionManager) ListDisciplines() []DisciplineDef {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]DisciplineDef, len(m.disciplines))
	copy(out, m.disciplines)
	return out
}

// LookupDiscipline sucht eine Disziplin nach Name in der geladenen Liste.
func (m *SessionManager) LookupDiscipline(name string) *DisciplineDef {
	for i := range m.disciplines {
		if m.disciplines[i].Name == name {
			return &m.disciplines[i]
		}
	}
	return nil
}

// setDisciplineLocked: Disziplin und Modus setzen. Muss unter m.mu aufgerufen werden.
func (m *SessionManager) setDisciplineLocked(def *DisciplineDef) {
	m.baseDiscipline, m.partIdx = nil, 0
	m.seriesOffset, m.probeSeriesOffset = 0, 0
	m.resetSeriesLocked()
	if def != nil && len(def.Parts) >= 2 {
		// mehrteilig: mit Teil 1 beginnen (series.go)
		m.baseDiscipline = def
		m.enterPartLocked(0)
		m.web.ResetHistory()
		m.web.BroadcastStatus(m.statusLocked())
		return
	}
	m.discipline = def
	m.mode = ModeProbe
	if def != nil && def.TrialShots == 0 {
		m.mode = ModeWertung
	}
	m.probeCount = 0
	m.wertungCount = 0
	m.wertungShotsFired = 0
	m.web.ResetHistory()
	m.web.BroadcastStatus(m.statusLocked())
}

// SetDiscipline schaltet die Disziplin zur Laufzeit um (Schützen-Aktion über Menü).
// Setzt Modus auf Probe und leert den Verlauf.
func (m *SessionManager) SetDiscipline(def *DisciplineDef) {
	m.mu.Lock()
	if def != nil {
		m.rawDiscipline = def.Name
	} else {
		m.rawDiscipline = ""
	}
	// Standalone: jede Disziplinwahl beginnt einen neuen Durchgang (eigene
	// lokale Session), auch die erneute Wahl derselben Disziplin.
	if m.cfg.Standalone {
		m.sessionID = newLocalSessionID()
		m.shotNo = 0
		if m.standaloneReady {
			m.web.RequestTargetChange("neuer Durchgang")
		}
	}
	m.setDisciplineLocked(def)
	if def != nil {
		log.Printf("Disziplin: %s (manuell gesetzt)", def.Name)
	}
	save := m.cfg.Standalone && m.standaloneReady
	m.mu.Unlock()
	if save {
		m.SaveState()
	}
}

// CurrentDisciplineName: Name der aktuellen Disziplin ("" = keine).
func (m *SessionManager) CurrentDisciplineName() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.discipline != nil {
		return m.discipline.Name
	}
	return m.rawDiscipline
}

// newLocalSessionID erzeugt eine zufaellige UUID (Version 4) fuer einen
// lokalen Durchgang im Standalone-Betrieb - weltweit eindeutig, damit der
// Server beim Import einen bereits uebernommenen Durchgang erkennt.
func newLocalSessionID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("local-%d", time.Now().UnixNano())
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// runStandalone: Betrieb ohne Server - den zuletzt laufenden Durchgang
// (State-Datei + Schussprotokoll) wiederherstellen; sonst bleibt der beim
// Start mit der Standard-Disziplin begonnene neue Durchgang aktiv.
func (m *SessionManager) runStandalone() {
	log.Printf("Session: Standalone-Betrieb (ohne Server, lokale Durchgaenge)")
	defer func() {
		m.mu.Lock()
		m.standaloneReady = true
		m.mu.Unlock()
		m.SaveState()
	}()
	saved, err := LoadRecoverState(m.cfg.ShotLogDir, m.cfg.LaneNo)
	if err != nil || saved == nil || saved.SessionID == "" {
		return
	}
	shots := LoadShotsForSession(m.cfg.ShotLogDir, m.cfg.LaneNo, saved.SessionID)
	if len(shots) == 0 {
		return
	}
	m.mu.Lock()
	if def := m.LookupDiscipline(saved.RawDiscipline); def != nil {
		m.discipline = def
		m.rawDiscipline = def.Name
	}
	m.sessionID = saved.SessionID
	if m.hasPartsLocked() && saved.PartIdx != m.partIdx {
		m.enterPartLocked(saved.PartIdx)
	}
	m.shotNo = saved.ShotNo
	m.probeCount = saved.ProbeCount
	m.wertungCount = saved.WertungCount
	m.wertungShotsFired = saved.WertungShotsFired
	m.mode = ModeProbe
	if saved.Mode == ModeWertung {
		m.mode = ModeWertung
	}
	m.mu.Unlock()
	m.web.RestoreHistory(shots)
	m.mu.RLock()
	st := m.statusLocked()
	m.mu.RUnlock()
	m.web.BroadcastStatus(st)
	log.Printf("Session (Standalone): WIEDERHERGESTELLT %s | %s | %d Schüsse",
		saved.SessionID, saved.RawDiscipline, len(shots))
}

// restoreOffline: Serverbetrieb, Server beim Start nicht erreichbar - den
// zuletzt laufenden Durchgang (State-Datei + Schussprotokoll) fortsetzen,
// damit weitere Schuesse in dieselbe Session gehen (DB-Warteschlange bzw.
// Nachschreiben aus dem Protokoll). Meldet sich der Server spaeter mit
// derselben Session, laeuft alles nahtlos weiter; mit einer anderen (oder
// keiner) Session gilt wie immer der Server.
func (m *SessionManager) restoreOffline() {
	defer func() {
		m.mu.Lock()
		m.firstPollDone = true
		m.mu.Unlock()
	}()
	saved, err := LoadRecoverState(m.cfg.ShotLogDir, m.cfg.LaneNo)
	if err != nil || saved == nil || saved.SessionID == "" {
		return
	}
	shots := LoadShotsForSession(m.cfg.ShotLogDir, m.cfg.LaneNo, saved.SessionID)
	if len(shots) == 0 {
		return
	}
	m.mu.Lock()
	def := saved.Discipline
	if def == nil {
		def = m.LookupDiscipline(saved.RawDiscipline)
	}
	if def != nil {
		m.rawDiscipline = saved.RawDiscipline
		m.setDisciplineLocked(def)
	}
	m.sessionID = saved.SessionID
	m.shooter = saved.Shooter
	if m.hasPartsLocked() && saved.PartIdx != m.partIdx {
		m.enterPartLocked(saved.PartIdx)
	}
	m.shotNo = saved.ShotNo
	m.probeCount = saved.ProbeCount
	m.wertungCount = saved.WertungCount
	m.wertungShotsFired = saved.WertungShotsFired
	m.mode = ModeProbe
	if saved.Mode == ModeWertung {
		m.mode = ModeWertung
	}
	m.restoreSeriesLocked(saved, shots)
	visible := m.partShotsLocked(shots)
	m.mu.Unlock()
	m.web.RestoreHistory(visible)
	m.mu.RLock()
	st := m.statusLocked()
	m.mu.RUnlock()
	m.web.BroadcastStatus(st)
	log.Printf("Session (Server nicht erreichbar): WIEDERHERGESTELLT %s | %s | Probe %d | Wertung %d | %d Schüsse",
		saved.SessionID, saved.RawDiscipline, saved.ProbeCount, saved.WertungCount, len(shots))
}

// Solver liefert den aktuell gueltigen TDOA-Solver (lokal oder vom Server)
func (m *SessionManager) Solver() *TDOASolver {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.solver
}

// CurrentMode liefert den aktuellen Modus ("probe" | "wertung").
func (m *SessionManager) CurrentMode() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.mode
}

// CurrentSessionID liefert die ID der aktuell vom Server zugewiesenen Session
// ("" = keine) - fuer web.go handleReleaseLane ("Stand freigeben").
func (m *SessionManager) CurrentSessionID() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.sessionID
}

// MaintenancePaperOff: ob in der laufenden Wartungs-Session der
// Papiervorschub abgeschaltet sein soll.
func (m *SessionManager) MaintenancePaperOff() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.sessionID != "" && m.maintenance && m.paperOff
}

// IsMaintenance: ob gerade eine Wartungs-Session laeuft.
func (m *SessionManager) IsMaintenance() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.sessionID != "" && m.maintenance
}

// CurrentDiscipline liefert die aktuelle Disziplin (nil wenn keine).
func (m *SessionManager) CurrentDiscipline() *DisciplineDef {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.discipline
}

// SetMode schaltet den Modus um. ok=false wenn die Umschaltung nicht erlaubt
// ist (wertung -> probe nach bereits abgegebenen Wertungsschuessen, oder die
// Disziplin hat mit 0 Probeschuessen ueberhaupt keine Probephase); reason
// beschreibt in diesem Fall den Grund fuer die Fehlermeldung im Browser.
func (m *SessionManager) SetMode(newMode string) (ok bool, reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if newMode == m.mode {
		return true, ""
	}
	if !m.shooterMayToggleLocked() {
		return false, "Umschalten nur über die Standsteuerung (zentrale Steuerung)"
	}
	if newMode == ModeProbe {
		if m.discipline != nil && m.discipline.TrialShots == 0 {
			return false, "Disziplin hat keine Probephase (0 Probeschuesse konfiguriert)"
		}
		if m.wertungCount > 0 {
			return false, "Wertungsschuesse bereits abgegeben"
		}
	}
	m.mode = newMode
	m.resetSeriesLocked()
	if newMode == ModeWertung {
		m.web.RequestTargetChange("Probe -> Wertung")
		m.markWertungLocked()
		m.wertungCount = 0
		m.wertungShotsFired = 0
	}
	if newMode == ModeProbe {
		m.probeCount = 0
	}
	m.web.ResetHistory()
	m.web.BroadcastStatus(m.statusLocked())
	log.Printf("Modus: %s", newMode)
	return true, ""
}

// NextShot liefert (sessionID, shot_no, mode, overcount) fuer ein neues
// Telegramm. counts=false (reject-Telegramme, pos_valid=0) zaehlt NICHT als
// Probe-/Wertungsschuss und loest keinen Auto-Switch/Disziplinabschluss aus,
// bekommt aber trotzdem eine fortlaufende shot_no (Meyton-Prinzip: nichts
// wird geloescht/uebersprungen, auch technisch verworfene Telegramme landen
// in der DB). sessionID=="" bedeutet: nicht in die DB schreiben.
// seriesIndex berechnet die 1-basierte Seriennummer fuer den n-ten Schuss
// (n=1,2,3,...) einer Zaehlung (Probe- oder Wertungsschuesse getrennt) bei
// gegebener Serienlaenge. Serien MUESSEN je Session eindeutig und
// deterministisch sein - deshalb wird hier fest aus der laufenden Zaehlung
// berechnet statt irgendwo anders (mehrfach, inkonsistent) hergeleitet.
func seriesIndex(shotIndex, shotsPerSeries int) int {
	if shotsPerSeries <= 0 {
		shotsPerSeries = 10
	}
	return (shotIndex-1)/shotsPerSeries + 1
}

func (m *SessionManager) NextShot(counts bool) (sessionID string, shotNo int, mode string, overcount bool, seriesNo *int) {
	return m.nextShot(counts, true)
}

// nextShot: wie NextShot; inSeries=false fuer Fehlschuesse verpasster
// Schnellfeuer-Fenster (zaehlen nicht in die laufende Serie, series.go).
func (m *SessionManager) nextShot(counts, inSeries bool) (sessionID string, shotNo int, mode string, overcount bool, seriesNo *int) {
	m.mu.Lock()
	defer m.mu.Unlock()

	mode = m.mode

	shotsPerSeries := 10
	if m.discipline != nil && m.discipline.ShotsPerSeries > 0 {
		shotsPerSeries = m.discipline.ShotsPerSeries
	}

	if counts {
		if inSeries {
			m.countSeriesShotLocked()
		}
		switch mode {
		case ModeProbe:
			m.probeCount++
			n := m.probeSeriesOffset + seriesIndex(m.probeCount, shotsPerSeries)
			seriesNo = &n
			disc := m.discipline
			// zentral: kein Wechsel durch ausgeschoepfte Probeschuesse, nur
			// ueber die Standsteuerung (timing.go)
			if disc != nil && disc.TrialShots > 0 && m.probeCount >= disc.TrialShots && m.shooterMayToggleLocked() {
				// Letzter Probeschuss erreicht: automatisch auf Wertung umschalten
				m.mode = ModeWertung
				m.resetSeriesLocked()
				m.web.RequestTargetChange("Probeserie beendet")
				m.markWertungLocked()
				m.wertungCount = 0
				m.wertungShotsFired = 0
				m.web.ResetHistory()
				st := m.statusLocked()
				st.Notification = "Probeserie beendet – Wertung beginnt"
				m.web.BroadcastStatus(st)
				log.Printf("Probe beendet (%d Schuesse) – automatisch auf Wertung umgeschaltet",
					m.probeCount)
			}

		case ModeWertung:
			// wertungShotsFired zaehlt ALLE Wertungsschuesse inkl. Ueberzahl
			// (fuer eine luecken- und mehrdeutigkeitsfreie Serien-Nummerierung),
			// wertungCount bleibt wie bisher auf ScoringShots gedeckelt.
			m.wertungShotsFired++
			n := m.seriesOffset + seriesIndex(m.wertungShotsFired, shotsPerSeries)
			seriesNo = &n
			disc := m.discipline
			if disc != nil && disc.ScoringShots > 0 && m.wertungCount >= disc.ScoringShots {
				// Wertung bereits abgeschlossen – Ueberanzahl-Schuss
				overcount = true
			} else {
				m.wertungCount++
				if disc != nil && disc.ScoringShots > 0 && m.wertungCount >= disc.ScoringShots && m.advancePartLocked() {
					// mehrteilig: naechster Teil beginnt (series.go)
				} else if disc != nil && disc.ScoringShots > 0 && m.wertungCount >= disc.ScoringShots {
					// Letzter Wertungsschuss: Disziplin beendet
					st := m.statusLocked()
					st.Notification = "Disziplin beendet"
					m.web.BroadcastStatus(st)
					log.Printf("Disziplin beendet (%d Wertungsschuesse)", m.wertungCount)
				}
			}
		}
	}

	if m.sessionID == "" {
		return "", 0, mode, overcount, seriesNo
	}
	m.shotNo++
	return m.sessionID, m.shotNo, mode, overcount, seriesNo
}

// PreisschiessenAwaitingChoice: true wenn dieser Stand gerade einem
// Preisschiessen-Teilnehmer zugewiesen ist, der noch keine Scheibe zum
// Schiessen gewaehlt hat (Auswahlmenue offen) - entweder die allererste
// Zuweisung, oder weil die zuletzt geschossene Scheibe bereits die
// erforderliche Schusszahl erreicht hat. In BEIDEN Faellen kann ein jetzt
// eintreffender Schuss keiner Scheibe zugeordnet werden: im zweiten Fall
// zeigt m.sessionID noch auf die bereits abgeschlossene alte Session (die
// zugrundeliegende DB-Session bleibt technisch "aktiv", bis der Schuetze die
// naechste Scheibe waehlt) - ein sessionID=="" -Check allein wuerde diesen
// Fall verpassen. Bei anderen Wettkaempfen (keine Scheibenauswahl, immer
// eine fest zugewiesene Session) kommt dieser Zustand nicht vor.
func (m *SessionManager) PreisschiessenAwaitingChoice() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.psInfo != nil && m.psInfo.Pending
}

// WarnPreisschiessenNoScheibe informiert den Stand-PC-Bildschirm per
// Notification, dass gerade ein Schuss verworfen wurde, weil im
// Preisschiessen-Auswahlmenue noch keine Scheibe gewaehlt ist (siehe
// PreisschiessenAwaitingChoice, aufgerufen aus main.go).
func (m *SessionManager) WarnPreisschiessenNoScheibe() {
	m.mu.RLock()
	st := m.statusLocked()
	m.mu.RUnlock()
	st.Notification = "Schuss ungültig – bitte zuerst im Menü eine Scheibe wählen!"
	m.web.BroadcastStatus(st)
}

// Status liefert eine Kopie des aktuellen Status fuer den Browser.
func (m *SessionManager) Status() StatusInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.statusLocked()
}

// statusLocked: muss unter m.mu gehalten werden.
func (m *SessionManager) statusLocked() StatusInfo {
	discName := m.rawDiscipline
	if m.discipline != nil {
		discName = m.discipline.Name
	}
	return StatusInfo{
		LaneNo:         m.cfg.LaneNo,
		Mode:           m.mode,
		Discipline:     m.discipline,
		DisciplineName: discName,
		Shooter:        m.shooter,
		EventName:      m.eventName,
		EventType:      m.eventType,
		StechenNo:      m.stechenNo,
		BaseTotal:      m.baseTotal,
		Timer:          m.timerWithSeriesLocked(),
		UILocked:       m.uiLocked,
		NowMs:          nowMs(),
		WertungCount:   m.wertungCount,
		HistoryGen:     m.web.HistoryGen(),
		DevMode:        m.devMode || m.cfg.DevMode,
		Push:           m.pushConnected,
		Standalone:     m.cfg.Standalone,
		SessionID:      standaloneSessionID(m.cfg, m.sessionID),
	}
}

func standaloneSessionID(cfg *Config, sid string) string {
	if cfg.Standalone {
		return sid
	}
	return ""
}

// SaveState speichert den aktuellen Session-Zustand auf Disk.
// Darf von beliebigen Goroutinen ohne gehaltenen Lock aufgerufen werden.
func (m *SessionManager) SaveState() {
	m.mu.RLock()
	if !m.cfg.Standalone && m.cfg.ServerURL != "" && !m.firstPollDone {
		// Start im Serverbetrieb: erst nach dem ersten Server-Abruf (bzw. der
		// Offline-Wiederherstellung) schreiben, sonst ginge der Zustand des
		// laufenden Durchgangs verloren
		m.mu.RUnlock()
		return
	}
	def := m.discipline
	if m.baseDiscipline != nil {
		def = m.baseDiscipline
	}
	state := RecoverState{
		Discipline:        def,
		SeriesStartMs:     m.seriesStartMs,
		SeriesFilled:      m.seriesFilled,
		SessionID:         m.sessionID,
		Shooter:           m.shooter,
		RawDiscipline:     m.rawDiscipline,
		Mode:              m.mode,
		ShotNo:            m.shotNo,
		ProbeCount:        m.probeCount,
		WertungCount:      m.wertungCount,
		WertungShotsFired: m.wertungShotsFired,
		PartIdx:           m.partIdx,
	}
	m.mu.RUnlock()
	if err := SaveRecoverState(m.cfg.ShotLogDir, m.cfg.LaneNo, state); err != nil {
		log.Printf("State speichern: %v", err)
	}
}

// tryRestore versucht den Zustand aus der lokalen State-Datei wiederherzustellen,
// sofern die übergebene sessionID mit der gespeicherten übereinstimmt.
// Muss unter m.mu aufgerufen werden. Liefert true, wenn die sichtbare
// Trefferliste dabei wiederhergestellt wurde (siehe restoreHistoryFromServer
// als Fallback in poll(), wenn dieser Stand-PC-Prozess selbst keine lokale
// Vorgeschichte fuer die Session hat).
func (m *SessionManager) tryRestoreLocked(sessionID string) bool {
	saved, err := LoadRecoverState(m.cfg.ShotLogDir, m.cfg.LaneNo)
	if err != nil {
		log.Printf("State lesen: %v", err)
		return false
	}
	if saved == nil || saved.SessionID != sessionID {
		return false
	}
	shots := LoadShotsForSession(m.cfg.ShotLogDir, m.cfg.LaneNo, sessionID)
	if len(shots) == 0 {
		return false
	}
	m.shotNo = saved.ShotNo
	m.probeCount = saved.ProbeCount
	m.wertungCount = saved.WertungCount
	m.wertungShotsFired = saved.WertungShotsFired
	if saved.Mode == ModeWertung {
		m.mode = ModeWertung
	}
	m.restoreSeriesLocked(saved, shots)
	m.web.RestoreHistory(m.partShotsLocked(shots)) // greift intern auf ws.mu – muss OHNE m.mu aufgerufen werden
	log.Printf("Session: WIEDERHERGESTELLT %s | Probe %d | Wertung %d | %d Schüsse",
		sessionID, m.probeCount, m.wertungCount, len(shots))
	return true
}

// serverShotRow bildet das JSON-Format von GET /api/sessions/{id}/shots ab
// (server/store.go Store.SessionShots) - nur die fuer die Anzeige relevanten
// Felder.
type serverShotRow struct {
	ShotNo         int     `json:"shot_no"`
	Kind           string  `json:"kind"`
	Status         string  `json:"status"`
	XMM            float64 `json:"x_mm"`
	YMM            float64 `json:"y_mm"`
	Ring           int     `json:"ring"`
	Decimal        float64 `json:"decimal"`
	InnerTen       bool    `json:"inner_ten"`
	CenterDistance float64 `json:"center_distance"`
	FiredAt        string  `json:"fired_at"`
	PartNo         int     `json:"part_no"`
}

// fetchServerShots laedt die bereits gespeicherten Schuesse einer Session
// vom zentralen Server - Fallback fuer die sichtbare Trefferliste, wenn
// dieser Stand-PC-Prozess selbst keine lokale Vorgeschichte dafuer hat (z.B.
// nach "Stand freigeben" + erneuter Wahl derselben Scheibe: die Session wird
// serverseitig reaktiviert/fortgesetzt, siehe Store.AssignTeilnehmerLane,
// aber die lokale Recover-Datei wurde beim Freigeben bewusst geloescht).
// Macht bewusst KEINEN Gebrauch von m.mu - wird von poll() VOR dem Lock
// aufgerufen, damit ein waehrend des Requests eintreffender echter Schuss
// (NextShot haelt ebenfalls m.mu) nicht blockiert wird.
func (m *SessionManager) fetchServerShots(client *http.Client, sessionID string) []*Shot {
	resp, err := client.Get(m.cfg.ServerURL + "/api/sessions/" + sessionID + "/shots")
	if err != nil {
		log.Printf("Trefferliste vom Server laden: %v", err)
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var rows []serverShotRow
	if err := json.NewDecoder(resp.Body).Decode(&rows); err != nil {
		log.Printf("Trefferliste vom Server: Antwort unlesbar: %v", err)
		return nil
	}
	shots := make([]*Shot, 0, len(rows))
	for _, row := range rows {
		if row.Status == "annulled" {
			continue
		}
		mode := ModeProbe
		if row.Kind == "match" {
			mode = ModeWertung
		}
		shots = append(shots, &Shot{
			SessionID:      sessionID,
			FiredAt:        row.FiredAt,
			XMM:            row.XMM,
			YMM:            row.YMM,
			Ring:           row.Ring,
			Decimal:        row.Decimal,
			InnerTen:       row.InnerTen,
			CenterDistance: row.CenterDistance,
			Mode:           mode,
			Rejected:       row.Status == "rejected",
			PartNo:         row.PartNo,
		})
	}
	return shots
}

// Run pollt den Server. Blockiert nicht – als Goroutine starten.
func (m *SessionManager) Run(ctx context.Context) {
	if m.cfg.Standalone {
		m.runStandalone()
		return
	}
	if m.cfg.ServerURL == "" {
		log.Printf("Session: kein server_url konfiguriert – lokaler Betrieb "+
			"(statische session_id %q)", m.cfg.SessionID)
		m.mu.Lock()
		m.sessionID = m.cfg.SessionID
		// Lokale Wiederherstellung ohne Server
		if m.sessionID != "" {
			saved, _ := LoadRecoverState(m.cfg.ShotLogDir, m.cfg.LaneNo)
			if saved != nil && saved.SessionID == m.sessionID {
				shots := LoadShotsForSession(m.cfg.ShotLogDir, m.cfg.LaneNo, m.sessionID)
				if len(shots) > 0 {
					m.shotNo = saved.ShotNo
					m.probeCount = saved.ProbeCount
					m.wertungCount = saved.WertungCount
					m.wertungShotsFired = saved.WertungShotsFired
					if saved.Mode == ModeWertung {
						m.mode = ModeWertung
					}
					m.mu.Unlock()
					m.web.RestoreHistory(shots)
					log.Printf("Session (lokal): WIEDERHERGESTELLT | %d Schüsse", len(shots))
					return
				}
			}
		}
		m.mu.Unlock()
		return
	}

	url := fmt.Sprintf("%s/api/lanes/%d/session",
		m.cfg.ServerURL, m.cfg.LaneNo)
	psURL := fmt.Sprintf("%s/api/lanes/%d/preisschiessen",
		m.cfg.ServerURL, m.cfg.LaneNo)
	devModeURL := m.cfg.ServerURL + "/api/settings/standpc-dev-mode"
	client := &http.Client{Timeout: 3 * time.Second}
	m.pollClient, m.sessionURL, m.psURL, m.devModeURL = client, url, psURL, devModeURL
	go m.runSpielPoll(ctx) // Spiele der Kachel "Spiele" (spiel.go)
	go m.runTrainingPoll(ctx) // Trainingswettkampf mit virtuellen Gegnern (training.go)
	go m.runPush(ctx) // Weckruf vom Server (push.go)
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()

	m.pollCycle(client, url, psURL, devModeURL)
	lastFull := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.wakeCh:
			m.pollCycle(client, url, psURL, devModeURL)
			lastFull = time.Now()
		case <-ticker.C:
			if m.PushConnected() && time.Since(lastFull) < pushFallback {
				// Push steht: nur die lokalen Zeitregeln, keine Abfrage
				m.localTick()
				continue
			}
			m.pollCycle(client, url, psURL, devModeURL)
			lastFull = time.Now()
		}
	}
}

// localTick: zeitabhaengige Regeln ohne Server-Abfrage (automatische
// Umschaltung nach Probezeit, Fehlschuesse verpasster Schnellfeuer-Fenster).
func (m *SessionManager) localTick() {
	m.pollCycleMu.Lock()
	defer m.pollCycleMu.Unlock()
	m.flushMissed()
	m.tickTiming()
	m.flushMissed()
}

// pollCycle fuehrt einen kompletten Poll-Zyklus (Session, Preisschiessen,
// Entwicklermodus) aus, unter pollCycleMu serialisiert gegen parallele
// Zyklen aus Run() (Ticker) und PollNow() - siehe Kommentar bei
// pollCycleMu fuer den damit behobenen Race-Bug.
func (m *SessionManager) pollCycle(client *http.Client, url, psURL, devModeURL string) {
	m.pollCycleMu.Lock()
	defer m.pollCycleMu.Unlock()
	m.poll(client, url)
	m.flushMissed()
	m.pollUILock(client)
	m.tickTiming()
	m.flushMissed()
	m.pollPreisschiessen(client, psURL)
	m.pollWKSelfService(client)
	m.pollDevMode(client, devModeURL)
	m.web.pollOTA(client) // Firmware-Update-Auftrag der Update-Kachel (ota.go)
}

// PollNow zieht Session-, Preisschiessen- und Entwicklermodus-Zustand sofort
// nach, statt auf den naechsten 3s-Tick zu warten - fuer schnelles Feedback
// nach einer lokalen Aktion (Scheibe gewaehlt, Scheibe/Set gebucht).
func (m *SessionManager) PollNow() {
	if m.pollClient == nil {
		return
	}
	m.pollCycle(m.pollClient, m.sessionURL, m.psURL, m.devModeURL)
}

// pollDevMode holt den globalen Entwicklermodus-Schalter (Schuesse per
// Mausklick, ueber die Server-Einstellungen gesetzt) und broadcastet den
// Status erneut, wenn er sich geaendert hat.
func (m *SessionManager) pollDevMode(client *http.Client, url string) {
	resp, err := client.Get(url)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		log.Printf("Entwicklermodus: Antwort unlesbar: %v", err)
		return
	}
	m.mu.Lock()
	changed := m.devMode != body.Enabled
	m.devMode = body.Enabled
	st := m.statusLocked()
	m.mu.Unlock()
	if changed {
		m.web.BroadcastStatus(st)
	}
}

// DevMode liefert den aktuell gepollten Entwicklermodus-Zustand.
func (m *SessionManager) DevMode() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.devMode || m.cfg.DevMode
}

// pollPreisschiessen holt den Preisschiessen-Zustand des Stands und
// broadcastet ihn an den Browser (auch wenn er sich nicht geaendert hat -
// das Payload ist klein, ein Diff lohnt sich nicht).
func (m *SessionManager) pollPreisschiessen(client *http.Client, url string) {
	resp, err := client.Get(url)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	var info *PSLaneInfoLocal
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		log.Printf("Preisschiessen: Antwort unlesbar: %v", err)
		return
	}
	m.mu.Lock()
	m.psInfo = info
	m.mu.Unlock()
	m.web.BroadcastPreisschiessen(info)
}

// PSInfo liefert den zuletzt gepollten Preisschiessen-Zustand (nil = keins).
func (m *SessionManager) PSInfo() *PSLaneInfoLocal {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.psInfo
}

func (m *SessionManager) poll(client *http.Client, url string) {
	resp, err := client.Get(url)
	if err != nil {
		m.mu.Lock()
		first := !m.serverSeen && !m.firstPollDone
		m.mu.Unlock()
		if first {
			// Stand-PC startet, Server nicht erreichbar (z. B. nach
			// Stromausfall faehrt der Server langsamer hoch): laufenden
			// Durchgang aus State-Datei + Schussprotokoll fortsetzen
			m.restoreOffline()
		}
		return
	}
	defer resp.Body.Close()
	m.mu.Lock()
	m.serverSeen, m.firstPollDone = true, true
	m.mu.Unlock()
	if resp.StatusCode != http.StatusOK {
		return
	}

	var s *serverSession
	if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
		log.Printf("Session: Antwort unlesbar: %v", err)
		return
	}

	newID := ""
	if s != nil {
		newID = s.SessionID
	}

	// Bei einem Sessionwechsel auf eine Session mit bereits vorhandenen
	// Schuessen (last_shot_no>0, z.B. eine per "Stand freigeben" beendete
	// und jetzt wiederaufgenommene Scheibe) muss die sichtbare Trefferliste
	// ggf. vom Server nachgeladen werden - siehe fetchServerShots/Fallback
	// unten. Der Request laeuft bewusst HIER, VOR dem Haupt-Lock weiter unten
	// (Netzwerk-I/O darf m.mu nicht blockieren, siehe NextShot).
	var serverShots []*Shot
	m.mu.Lock()
	needsHistoryFetch := newID != "" && newID != m.sessionID && s.LastShotNo > 0
	m.mu.Unlock()
	if needsHistoryFetch {
		serverShots = m.fetchServerShots(client, newID)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	// --- Papiervorschub der Wartung (jederzeit umschaltbar) ---
	if off := s != nil && s.Maintenance && s.PaperFeedOff; off != m.paperOff {
		m.paperOff = off
		if m.web != nil {
			go m.web.syncMaintenancePaper()
		}
	}

	// --- Modus-Signal vom Server (unabhaengig vom Sessionwechsel) ---
	if s != nil && s.Mode == ModeWertung && m.mode == ModeProbe &&
		(!m.hasPartsLocked() || s.PartNo == m.partIdx+1) {
		m.mode = ModeWertung
		m.web.RequestTargetChange("Probe -> Wertung (Server)")
		m.markWertungLocked()
		m.probeCount = 0
		m.wertungCount = 0
		m.wertungShotsFired = 0
		m.resetSeriesLocked()
		m.web.ResetHistory()
		m.web.BroadcastStatus(m.statusLocked())
		log.Printf("Modus: wertung (Server-Signal)")
	}

	if newID == m.sessionID {
		// Schiesszeit kann sich jederzeit aendern ("Zeit starten"), ebenso
		// "Serie starten" aus der Standsteuerung (series.go)
		changed := s != nil && m.applyTimingLocked(s.Timing)
		if s != nil && s.SeriesHard != m.seriesHard {
			m.seriesHard, changed = s.SeriesHard, true
		}
		if s != nil && m.applyServerSeriesLocked(s.SeriesSeq, s.SeriesStartMs, false) {
			changed = true
		}
		if changed {
			m.web.BroadcastStatus(m.statusLocked())
		}
		return
	}
	m.wertungSinceMs = 0
	if s != nil {
		m.applyTimingLocked(s.Timing)
	} else {
		m.applyTimingLocked(nil)
	}

	// --- Sessionwechsel ---
	if newID == "" {
		log.Printf("Session: Stand freigegeben (war %s)", m.sessionID)
		m.sessionID = ""
		m.shooter = ""
		m.maintenance = false
		if m.web != nil {
			go m.web.syncMaintenance()
		}
		m.rawDiscipline = ""
		m.shotNo = 0
		m.probeCount = 0
		m.wertungCount = 0
		m.wertungShotsFired = 0
		m.mode = ModeProbe
		m.discipline = nil
		m.baseDiscipline, m.partIdx, m.seriesSeq = nil, 0, 0
		m.resetSeriesLocked()
		m.eventName = ""
		m.eventType = ""
		m.stechenNo, m.baseTotal = 0, ""
		m.solver = NewTDOASolver(m.cfg)
		m.web.ResetHistory()
		m.web.BroadcastStatus(m.statusLocked())
		ClearRecoverState(m.cfg.ShotLogDir, m.cfg.LaneNo)
		return
	}

	// Kalibrierung vom Server
	sensors := make([]SensorPos, len(s.SensorPosRaw))
	for i, p := range s.SensorPosRaw {
		sensors[i] = SensorPos{X: p.X, Y: p.Y}
	}
	if len(sensors) >= 3 {
		m.solver = NewTDOASolverParams(sensors, s.SoundSpeedMPS,
			s.PlateAngleDeg, s.PlateOffsetX, s.PlateOffsetY)
	} else {
		log.Printf("Session: Server-Kalibrierung unvollstaendig – "+
			"behalte lokale (Sensoren: %d)", len(sensors))
	}

	// Disziplin + Modus (via setDisciplineLocked, haelt bereits m.mu).
	// Die Parameter kommen direkt vom Server (autoritativ) statt per Namen
	// aus der lokalen disciplines.json nachgeschlagen zu werden - so greifen
	// Probe/Wertung-Zaehlung und automatischer Scheibenabschluss zuverlaessig,
	// auch wenn der Disziplinname lokal nicht (mehr) bekannt ist.
	m.rawDiscipline = s.Discipline
	m.setDisciplineLocked(&DisciplineDef{
		Name:           s.Discipline,
		TargetNo:       s.TargetNo,
		TrialShots:     s.TrialShots,
		ScoringShots:   s.ScoringShots,
		ShotsPerSeries: s.ShotsPerSeries,
		DecimalScoring: s.DecimalScoring,
		Anzeige:        s.Anzeige,
		GlueckWertung:  s.GlueckWertung,
		Parts:          s.Parts,
	})
	if m.discipline != nil {
		log.Printf("Session: Disziplin %s (Probe %d / Wertung %d)",
			m.discipline.Name, m.discipline.TrialShots, m.discipline.ScoringShots)
	}

	m.sessionID = newID
	m.shooter = s.Shooter
	if s.LastShotNo == 0 {
		// neue Scheibe (keine fortgesetzte mit bereits vorhandenen Schuessen)
		m.web.RequestTargetChange("neue Scheibe")
	}
	m.maintenance = s.Maintenance
	if m.web != nil {
		// RAWLOG fuer Wartungs-Sessions sofort abgleichen (nicht erst beim
		// naechsten Takt), damit schon der erste Schuss Rohdaten hat - laeuft
		// nach Freigabe von m.mu (Goroutine).
		go m.web.syncMaintenance()
	}
	m.eventName = s.EventName
	m.eventType = s.EventType
	m.stechenNo, m.baseTotal = s.StechenNo, s.BaseTotal

	// Zaehler-Baseline IMMER vom Server uebernehmen (autoritativ aus den
	// tatsaechlich gespeicherten Schuessen) - deckt sowohl einen Neustart am
	// selben Stand-PC als auch einen Standwechsel auf einen ANDEREN Stand-PC
	// ab, der lokal keine Vorgeschichte fuer diese Session hat. Ohne das
	// wuerden Zaehlung und Serien-Nummerierung nach einem Standwechsel bei 0
	// neu beginnen und mit bereits gespeicherten Schuessen kollidieren.
	m.shotNo = s.LastShotNo
	wertung := s.WertungShotsFired
	if m.hasPartsLocked() && s.PartNo > 1 {
		// mehrteilig: in den Teil des Servers springen, Wertungsschuesse der
		// vorigen Teile abziehen
		m.enterPartLocked(s.PartNo - 1)
		for k := 0; k < m.partIdx; k++ {
			wertung -= m.baseDiscipline.Parts[k].ScoringShots
		}
		if wertung < 0 {
			wertung = 0
		}
	}
	m.probeCount = s.ProbeCount
	m.wertungShotsFired = wertung
	m.wertungCount = wertung
	if m.discipline != nil && m.discipline.ScoringShots > 0 && m.wertungCount > m.discipline.ScoringShots {
		m.wertungCount = m.discipline.ScoringShots
	}
	m.seriesSeq = 0
	m.seriesHard = s.SeriesHard
	m.applyServerSeriesLocked(s.SeriesSeq, s.SeriesStartMs, true)
	if wertung > 0 {
		m.mode = ModeWertung
	}
	// Server kann direkt Wertung erzwingen
	if s.Mode == ModeWertung {
		m.mode = ModeWertung
	}

	// Lokale Zustandsdatei kann die Baseline oben noch verfeinern, wenn
	// DIESER Stand-PC die Session bereits kennt (Neustart am selben Stand) -
	// insbesondere fuer noch nicht beim Server bestaetigte Schuesse aus der
	// DB-Retry-Queue. Stellt bei Uebereinstimmung ausserdem die sichtbare
	// Trefferliste wieder her. Kennt dieser Stand-PC-Prozess die Session
	// lokal nicht (z.B. "Stand freigeben" hat die lokale Recover-Datei
	// geloescht, oder echter Standwechsel), wird die Trefferliste ersatzweise
	// aus der oben (VOR dem Lock) bereits vom Server geladenen Liste
	// wiederhergestellt.
	if !m.tryRestoreLocked(newID) && len(serverShots) > 0 {
		m.web.RestoreHistory(m.partShotsLocked(serverShots))
		log.Printf("Session: Trefferliste vom Server wiederhergestellt (%d Schuesse)", len(serverShots))
	}
	if m.seriesStartMs > 0 {
		// laufende Serie (Serienstart vom Server uebernommen): Schuesse
		// seit Serienbeginn nachzaehlen
		hist := LoadShotsForSession(m.cfg.ShotLogDir, m.cfg.LaneNo, newID)
		if len(hist) == 0 {
			hist = serverShots
		}
		m.recountSeriesLocked(hist)
	}
	m.web.BroadcastStatus(m.statusLocked())
	log.Printf("Session: NEU %s | %s | %s | v=%.0f m/s | Modus: %s",
		newID, s.Shooter, s.Discipline, s.SoundSpeedMPS, m.mode)
}
