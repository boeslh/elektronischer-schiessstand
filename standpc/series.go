// ============================================================================
// series.go – Mehrteilige Disziplinen und Serien-Takt (server/
// discipline_parts.go, migrations/115).
//
// Teile: Der Server liefert je Session die Teile (z. B. 2.17 LP-Mehrkampf:
// Praezision auf der LP-Scheibe, Schnellfeuer auf Scheibe 8). Der Stand-PC
// schiesst sie nacheinander - je Teil Probe, dann Wertung. Waehrend eines
// Teils ist m.discipline eine aus dem Teil abgeleitete Disziplin (Scheibe,
// Probe-/Wertungsschuesse, Serienlaenge), damit Wertung (scorerFor) und
// Scheibenbild ohne Sonderfall stimmen; m.baseDiscipline haelt die ganze
// Disziplin. Seriennummern laufen ueber alle Teile durch (seriesOffset), am
// Schuss steht der Teil (Shot.PartNo -> shots.part_no).
//
// Serien-Takt je Teil, jede Serie wird gestartet - vom Schuetzen ("Serie
// starten" am Stand-PC, nicht bei zentralem Umschalten) oder zentral in der
// Standsteuerung (series_seq/series_start_ms vom Server):
//
//	praezision    die Serie hat series_time_s Sekunden
//	schnellfeuer  je Schuss sf_pause_s Pause, danach sf_window_s Feuer
//	              (Anzeige ACHTUNG / FEUER), so oft wie die Serie Schuesse hat
//
// Bei Zeitmodus "hard" werden Schuesse ohne laufende Serie, nach der
// Serienzeit, in der Pause oder ein zweiter Schuss im selben Feuerfenster
// nicht gewertet; sonst zeigt der Stand-PC nur die Signale.
// ============================================================================
package main

import (
	"log"
	"time"
)

const (
	SeriesPraezision   = "praezision"
	SeriesSchnellfeuer = "schnellfeuer"
)

// PartDef: ein Teil einer mehrteiligen Disziplin (vom Server).
type PartDef struct {
	Name           string `json:"name"`
	TargetNo       int    `json:"target_no"`
	TargetName     string `json:"target_name,omitempty"`
	TrialShots     int    `json:"trial_shots"`
	ScoringShots   int    `json:"scoring_shots"`
	ShotsPerSeries int    `json:"shots_per_series"`
	SeriesMode     string `json:"series_mode,omitempty"`
	SeriesTimeS    int    `json:"series_time_s,omitempty"`
	SFPauseS       int    `json:"sf_pause_s,omitempty"`
	SFWindowS      int    `json:"sf_window_s,omitempty"`
}

func (p PartDef) sps() int {
	if p.ShotsPerSeries > 0 {
		return p.ShotsPerSeries
	}
	return 10
}

func ceilDiv(a, b int) int {
	if b <= 0 || a <= 0 {
		return 0
	}
	return (a + b - 1) / b
}

// partDiscipline: aus Teil i abgeleitete Disziplin (Scheibe und Zaehlung des
// Teils, Anzeige-Felder der ganzen Disziplin).
func partDiscipline(base *DisciplineDef, i int) *DisciplineDef {
	p := base.Parts[i]
	d := *base
	d.TargetNo = p.TargetNo
	d.TrialShots = p.TrialShots
	d.ScoringShots = p.ScoringShots
	d.ShotsPerSeries = p.sps()
	d.PartNo = i + 1
	d.PartCount = len(base.Parts)
	d.PartName = p.Name
	d.SeriesMode = p.SeriesMode
	return &d
}

// hasPartsLocked: laeuft eine mehrteilige Disziplin?
func (m *SessionManager) hasPartsLocked() bool {
	return m.baseDiscipline != nil && len(m.baseDiscipline.Parts) >= 2
}

// partLocked: aktueller Teil (nil = einteilige Disziplin).
func (m *SessionManager) partLocked() *PartDef {
	if !m.hasPartsLocked() || m.partIdx >= len(m.baseDiscipline.Parts) {
		return nil
	}
	return &m.baseDiscipline.Parts[m.partIdx]
}

// CurrentPartNo: Teil fuer den naechsten Schuss (0 = einteilig).
func (m *SessionManager) CurrentPartNo() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !m.hasPartsLocked() {
		return 0
	}
	return m.partIdx + 1
}

// enterPartLocked: Teil i beginnen - Scheibe/Zaehlung des Teils, Probe
// (bzw. gleich Wertung ohne Probeschuesse), Serien-Offsets, Serie neu.
func (m *SessionManager) enterPartLocked(i int) {
	base := m.baseDiscipline
	if i < 0 {
		i = 0
	}
	if i >= len(base.Parts) {
		i = len(base.Parts) - 1
	}
	m.partIdx = i
	m.discipline = partDiscipline(base, i)
	m.mode = ModeProbe
	if m.discipline.TrialShots == 0 {
		m.mode = ModeWertung
	}
	m.probeCount, m.wertungCount, m.wertungShotsFired = 0, 0, 0
	m.seriesOffset, m.probeSeriesOffset = 0, 0
	for k := 0; k < i; k++ {
		p := base.Parts[k]
		m.seriesOffset += ceilDiv(p.ScoringShots, p.sps())
		m.probeSeriesOffset += ceilDiv(p.TrialShots, p.sps())
	}
	m.resetSeriesLocked()
}

// advancePartLocked: letzter Wertungsschuss eines Teils - naechster Teil.
// false = es war der letzte Teil.
func (m *SessionManager) advancePartLocked() bool {
	if !m.hasPartsLocked() || m.partIdx+1 >= len(m.baseDiscipline.Parts) {
		return false
	}
	done := m.baseDiscipline.Parts[m.partIdx].Name
	m.enterPartLocked(m.partIdx + 1)
	m.wertungSinceMs = 0
	m.web.RequestTargetChange("nächster Teil")
	m.web.ResetHistory()
	st := m.statusLocked()
	st.Notification = done + " beendet – " + m.discipline.PartName + ": Probe"
	if m.mode == ModeWertung {
		st.Notification = done + " beendet – " + m.discipline.PartName + ": Wertung"
	}
	m.web.BroadcastStatus(st)
	log.Printf("Teil %d beendet – weiter mit Teil %d (%s)", m.partIdx, m.partIdx+1, m.discipline.PartName)
	return true
}

// ── Serien-Takt ──────────────────────────────────────────────────────────

// SeriesInfo: Zustand der Serie fuer die Anzeige (Teil von TimerInfo).
type SeriesInfo struct {
	Mode      string `json:"mode"`               // praezision | schnellfeuer
	No        int    `json:"no"`                 // Nummer der (naechsten) Serie im Modus (Probe/Wertung)
	Probe     bool   `json:"probe"`              // Probeserie
	Len       int    `json:"len"`                // Schuesse der Serie
	StartMs   int64  `json:"start_ms,omitempty"` // 0 = nicht gestartet
	Shots     int    `json:"shots"`              // gezaehlte Schuesse der laufenden Serie
	TimeS     int    `json:"time_s,omitempty"`   // praezision
	PauseS    int    `json:"pause_s,omitempty"`  // schnellfeuer
	WindowS   int    `json:"window_s,omitempty"` // schnellfeuer
	Done      bool   `json:"done"`               // Serie beendet (Zeit oder Schuesse)
	CanStart  bool   `json:"can_start"`          // Schuetze darf "Serie starten"
	Enforced  bool   `json:"enforced"`           // hard: Schuesse ausserhalb der Zeit ungueltig
	Finished  bool   `json:"finished,omitempty"` // Teil/Disziplin ohne weitere Serie
	PartLabel string `json:"part_label,omitempty"`
}

// seriesEnforcedLocked: Zeitmodus "hard" - der Serien-Takt wird
// durchgesetzt (ungueltige Schuesse, Fehlschuesse fuer verpasste Fenster).
func (m *SessionManager) seriesEnforcedLocked() bool {
	return m.seriesHard || m.timing.Mode == TimeModeHard
}

func (m *SessionManager) resetSeriesLocked() {
	m.seriesStartMs = 0
	m.seriesShots = 0
	m.seriesWindows = nil
	m.seriesFilled = false
}

// seriesLenLocked: Schuesse der aktuellen/naechsten Serie (Serienlaenge,
// am Ende des Teils ggf. weniger).
func (m *SessionManager) seriesLenLocked() int {
	p := m.partLocked()
	if p == nil {
		return 0
	}
	sps := p.sps()
	total, done := p.ScoringShots, m.wertungCount
	if m.mode == ModeProbe {
		total, done = p.TrialShots, m.probeCount
	}
	if m.seriesStartMs > 0 {
		done -= m.seriesShots // Stand bei Serienbeginn
	}
	n := sps - done%sps
	if rest := total - done; total > 0 && rest > 0 && rest < n {
		n = rest
	}
	return n
}

// seriesDurationMs: Dauer einer gestarteten Serie.
func seriesDurationMs(p *PartDef, n int) int64 {
	switch p.SeriesMode {
	case SeriesPraezision:
		return int64(p.SeriesTimeS) * 1000
	case SeriesSchnellfeuer:
		return int64(n*(p.SFPauseS+p.SFWindowS)) * 1000
	}
	return 0
}

// seriesInfoLocked: Anzeigezustand der Serie (nil = kein Serien-Takt).
func (m *SessionManager) seriesInfoLocked() *SeriesInfo {
	p := m.partLocked()
	if p == nil || p.SeriesMode == "" || m.sessionID == "" {
		return nil
	}
	si := &SeriesInfo{Mode: p.SeriesMode, Probe: m.mode == ModeProbe, TimeS: p.SeriesTimeS,
		PauseS: p.SFPauseS, WindowS: p.SFWindowS, Enforced: m.seriesEnforcedLocked(),
		CanStart: m.timing.Switch != SwitchZentral}
	si.PartLabel = p.Name
	done := m.wertungCount
	if si.Probe {
		done = m.probeCount
	}
	si.Len = m.seriesLenLocked()
	if m.seriesStartMs > 0 {
		si.StartMs, si.Shots = m.seriesStartMs, m.seriesShots
		si.No = (done-m.seriesShots)/p.sps() + 1
		if m.seriesShots >= si.Len || nowMs() > m.seriesStartMs+seriesDurationMs(p, si.Len) {
			si.Done = true
		}
	} else {
		si.No = done/p.sps() + 1
	}
	if !si.Probe && p.ScoringShots > 0 && m.wertungCount >= p.ScoringShots {
		si.Finished = true
	}
	return si
}

// startSeriesLocked: Serie ab startMs (Stand-PC-Zeit). Eine laufende,
// nicht beendete Serie wird nicht neu gestartet.
func (m *SessionManager) startSeriesLocked(startMs int64, who string) (bool, string) {
	si := m.seriesInfoLocked()
	if si == nil {
		return false, "Kein Serien-Modus"
	}
	if si.Finished {
		return false, "Alle Serien geschossen"
	}
	if si.StartMs > 0 && !si.Done {
		return false, "Die Serie läuft bereits"
	}
	m.seriesStartMs = startMs
	m.seriesShots = 0
	m.seriesWindows = nil
	m.seriesFilled = false
	log.Printf("Serie gestartet (%s, %s)", who, si.Mode)
	return true, ""
}

// StartSeries: "Serie starten" durch den Schuetzen am Stand-PC.
func (m *SessionManager) StartSeries() (bool, string) {
	m.flushMissed() // verpasste Fenster der vorigen Serie zuerst eintragen
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.timing.Switch == SwitchZentral {
		return false, "Serienstart nur über die Standsteuerung"
	}
	ok, reason := m.startSeriesLocked(nowMs(), "Schütze")
	if ok {
		m.web.BroadcastStatus(m.statusLocked())
		go m.SaveState() // Serienstart ueberlebt einen Neustart (recover.go)
	}
	return ok, reason
}

// restoreSeriesLocked: Serie aus der State-Datei uebernehmen (Neustart),
// sofern der Server keine (neuere) geliefert hat und der Teil stimmt.
func (m *SessionManager) restoreSeriesLocked(saved *RecoverState, shots []*Shot) {
	if saved == nil || saved.SeriesStartMs <= 0 || m.partLocked() == nil || saved.PartIdx != m.partIdx {
		return
	}
	if m.seriesStartMs == 0 || saved.SeriesStartMs > m.seriesStartMs {
		m.seriesStartMs = saved.SeriesStartMs
		m.seriesFilled = saved.SeriesFilled
	}
	m.recountSeriesLocked(shots)
}

// applyServerSeriesLocked: "Serie starten" aus der Standsteuerung
// (series_seq erhoeht). initial = beim Uebernehmen einer Session: nur eine
// noch laufende Serie wiederherstellen.
func (m *SessionManager) applyServerSeriesLocked(seq int, startMs int64, initial bool) bool {
	if seq == m.seriesSeq {
		return false
	}
	m.seriesSeq = seq
	if seq == 0 || startMs <= 0 {
		return false
	}
	local := m.toLocal(startMs)
	if initial {
		p := m.partLocked()
		if p == nil || nowMs() > local+seriesDurationMs(p, m.seriesLenLocked()) {
			return false
		}
		m.seriesStartMs, m.seriesShots, m.seriesWindows = local, 0, nil
		return true
	}
	// verpasste Fenster der vorigen Serie vor dem Neustart vormerken
	// (eingetragen nach dem Poll, flushMissed)
	m.pendingMissed += m.takeMissedLocked()
	ok, _ := m.startSeriesLocked(local, "Standsteuerung")
	return ok
}

// checkSeriesLocked: Begruendung, wenn ein Schuss nach dem Serien-Takt
// nicht gewertet werden darf (nur bei "hard"); "" = in Ordnung.
func (m *SessionManager) checkSeriesLocked() (reason, note string) {
	si := m.seriesInfoLocked()
	if si == nil || !si.Enforced || si.Finished {
		return "", ""
	}
	p := m.partLocked()
	now := nowMs()
	if si.StartMs == 0 {
		return "Serie nicht gestartet", "Serie nicht gestartet – Schuss wird nicht gewertet"
	}
	if si.Shots >= si.Len {
		return "Serie beendet", "Serie beendet – bitte nächste Serie starten"
	}
	el := now - si.StartMs
	switch p.SeriesMode {
	case SeriesPraezision:
		if el > int64(p.SeriesTimeS)*1000 {
			return "Serienzeit abgelaufen", "Serienzeit abgelaufen – Schuss wird nicht gewertet"
		}
	case SeriesSchnellfeuer:
		cycle := int64(p.SFPauseS+p.SFWindowS) * 1000
		j := int(el / cycle)
		if j >= si.Len {
			return "Serie beendet", "Serie beendet – Schuss wird nicht gewertet"
		}
		if el-int64(j)*cycle < int64(p.SFPauseS)*1000 {
			return "Schuss in der Pause", "Zu früh – Schuss in der Pause wird nicht gewertet"
		}
		if m.seriesWindows[j] {
			return "zweiter Schuss im Feuerfenster", "Nur ein Schuss je Feuerzeit – Schuss wird nicht gewertet"
		}
	}
	return "", ""
}

// countSeriesShotLocked: gezaehlter Schuss in der laufenden Serie.
func (m *SessionManager) countSeriesShotLocked() {
	p := m.partLocked()
	if p == nil || p.SeriesMode == "" || m.seriesStartMs == 0 {
		return
	}
	m.seriesShots++
	if p.SeriesMode == SeriesSchnellfeuer {
		cycle := int64(p.SFPauseS+p.SFWindowS) * 1000
		if cycle > 0 {
			if m.seriesWindows == nil {
				m.seriesWindows = map[int]bool{}
			}
			m.seriesWindows[int((nowMs()-m.seriesStartMs)/cycle)] = true
		}
	}
}

// recountSeriesLocked: nach einem Neustart die Schuesse der laufenden Serie
// (seit seriesStartMs, im aktuellen Teil und Modus) aus der Schussliste
// nachzaehlen - sonst beginnt die Serie nach dem Neustart wieder bei 0, wird
// nie voll und die naechste laesst sich nicht starten.
func (m *SessionManager) recountSeriesLocked(shots []*Shot) {
	p := m.partLocked()
	if p == nil || p.SeriesMode == "" || m.seriesStartMs == 0 {
		return
	}
	cycle := int64(p.SFPauseS+p.SFWindowS) * 1000
	m.seriesShots, m.seriesWindows = 0, nil
	for _, s := range shots {
		if s.Rejected || s.Missed || s.Overcount || s.Mode != m.mode {
			continue
		}
		if pn := s.PartNo; (pn == 0 && m.partIdx != 0) || (pn != 0 && pn != m.partIdx+1) {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, s.FiredAt)
		if err != nil || t.UnixMilli() < m.seriesStartMs {
			continue
		}
		m.seriesShots++
		if p.SeriesMode == SeriesSchnellfeuer && cycle > 0 {
			if m.seriesWindows == nil {
				m.seriesWindows = map[int]bool{}
			}
			m.seriesWindows[int((t.UnixMilli()-m.seriesStartMs)/cycle)] = true
		}
	}
}

// partShotsLocked: Trefferliste beim Wiederherstellen auf den laufenden Teil
// beschraenken (die Schuesse der vorigen Teile gehoeren auf eine andere
// Scheibe).
func (m *SessionManager) partShotsLocked(shots []*Shot) []*Shot {
	if !m.hasPartsLocked() {
		return shots
	}
	out := make([]*Shot, 0, len(shots))
	for _, s := range shots {
		p := s.PartNo
		if p == 0 {
			p = 1
		}
		if p == m.partIdx+1 {
			out = append(out, s)
		}
	}
	return out
}

// takeMissedLocked: Schnellfeuerserie (hard) zeitlich vorbei - Zahl der
// Feuerfenster ohne gewerteten Schuss; jedes zaehlt als Fehlschuss 0.
// Einmal je Serie.
func (m *SessionManager) takeMissedLocked() int {
	p := m.partLocked()
	if p == nil || p.SeriesMode != SeriesSchnellfeuer || m.seriesStartMs == 0 || m.seriesFilled ||
		!m.seriesEnforcedLocked() {
		return 0
	}
	n := m.seriesLenLocked()
	if nowMs() <= m.seriesStartMs+seriesDurationMs(p, n) {
		return 0
	}
	m.seriesFilled = true
	if m.seriesShots >= n {
		return 0
	}
	return n - m.seriesShots
}

// flushMissed: faellige Fehlschuesse eintragen (ausserhalb von m.mu, der
// Eintrag laeuft durch die normale Schuss-Verarbeitung in main.go).
func (m *SessionManager) flushMissed() {
	m.mu.Lock()
	n := m.pendingMissed + m.takeMissedLocked()
	m.pendingMissed = 0
	emit := m.emitMissed
	m.mu.Unlock()
	if emit == nil {
		return
	}
	for i := 0; i < n; i++ {
		emit()
	}
}
