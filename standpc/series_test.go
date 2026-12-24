package main

import "testing"

func mkMehrkampf() *DisciplineDef {
	return &DisciplineDef{Name: "LP-MK", TargetNo: 7, ScoringShots: 40, ShotsPerSeries: 5, Parts: []PartDef{
		{Name: "Präzision", TargetNo: 7, TrialShots: 5, ScoringShots: 20, ShotsPerSeries: 5, SeriesMode: SeriesPraezision, SeriesTimeS: 150},
		{Name: "Schnellfeuer", TargetNo: 8, TrialShots: 5, ScoringShots: 20, ShotsPerSeries: 5, SeriesMode: SeriesSchnellfeuer, SFPauseS: 7, SFWindowS: 3},
	}}
}

func newTestManager() *SessionManager {
	cfg := &Config{LaneNo: 1}
	return &SessionManager{cfg: cfg, web: &WebServer{cfg: cfg}, sessionID: "s1", mode: ModeProbe}
}

// Ablauf: Teil 1 Probe -> Wertung -> Teil 2 (Scheibe 8) Probe -> Wertung,
// Seriennummern laufen durch, Teil am Schuss.
func TestPartsFlow(t *testing.T) {
	m := newTestManager()
	m.timing = serverTiming{Mode: TimeModeSoft}
	m.setDisciplineLocked(mkMehrkampf())
	if m.discipline.TargetNo != 7 || m.discipline.PartNo != 1 || m.mode != ModeProbe {
		t.Fatalf("Start: %+v %s", m.discipline, m.mode)
	}
	shoot := func(n int) (last *int, part int) {
		for i := 0; i < n; i++ {
			part = m.CurrentPartNo()
			_, _, _, _, last = m.NextShot(true)
		}
		return
	}
	shoot(5) // Probe Teil 1 -> automatisch Wertung
	if m.mode != ModeWertung {
		t.Fatalf("nach Probe: %s", m.mode)
	}
	ser, part := shoot(20)
	if *ser != 4 || part != 1 {
		t.Fatalf("Teil 1 Ende: Serie %d Teil %d", *ser, part)
	}
	if m.discipline.PartNo != 2 || m.discipline.TargetNo != 8 || m.mode != ModeProbe {
		t.Fatalf("Teil 2: %+v %s", m.discipline, m.mode)
	}
	ser, part = shoot(5)
	if *ser != 2 || part != 2 || m.mode != ModeWertung { // Probeserie 2 (1 war Teil 1)
		t.Fatalf("Probe Teil 2: Serie %d Teil %d %s", *ser, part, m.mode)
	}
	ser, _ = shoot(5)
	if *ser != 5 {
		t.Fatalf("erste Wertungsserie Teil 2: %d", *ser)
	}
	ser, _ = shoot(15)
	if *ser != 8 {
		t.Fatalf("letzte Serie: %d", *ser)
	}
	if _, _, _, over, _ := m.NextShot(true); !over {
		t.Fatal("41. Schuss muss Ueberzahl sein")
	}
}

// Schnellfeuer bei "hard": nur ein Schuss je Feuerfenster, nicht in der Pause.
func TestSchnellfeuerTakt(t *testing.T) {
	m := newTestManager()
	m.timing = serverTiming{Mode: TimeModeHard}
	m.setDisciplineLocked(mkMehrkampf())
	m.enterPartLocked(1)
	m.mode = ModeWertung
	if r, _ := m.checkSeriesLocked(); r != "Serie nicht gestartet" {
		t.Fatalf("ohne Start: %q", r)
	}
	if ok, _ := m.startSeriesLocked(nowMs(), "test"); !ok {
		t.Fatal("Start")
	}
	if r, _ := m.checkSeriesLocked(); r != "Schuss in der Pause" {
		t.Fatalf("Pause: %q", r)
	}
	m.seriesStartMs -= 8000 // 8 s nach Start: erstes Feuerfenster
	if r, _ := m.checkSeriesLocked(); r != "" {
		t.Fatalf("Fenster 1: %q", r)
	}
	m.NextShot(true)
	if r, _ := m.checkSeriesLocked(); r != "zweiter Schuss im Feuerfenster" {
		t.Fatalf("zweiter Schuss: %q", r)
	}
	m.seriesStartMs -= 10000 // Fenster 2
	if r, _ := m.checkSeriesLocked(); r != "" {
		t.Fatalf("Fenster 2: %q", r)
	}
	m.seriesStartMs -= 60000 // Serie vorbei
	if r, _ := m.checkSeriesLocked(); r != "Serie beendet" {
		t.Fatalf("nach der Serie: %q", r)
	}
	si := m.seriesInfoLocked()
	if !si.Done || si.Len != 5 || si.No != 1 {
		t.Fatalf("Info: %+v", si)
	}
	if ok, _ := m.startSeriesLocked(nowMs(), "test"); !ok {
		t.Fatal("neue Serie")
	}
	if si = m.seriesInfoLocked(); si.No != 1 || si.Shots != 0 { // 1 Schuss gezaehlt -> Serie 1 laeuft weiter (Rest 4)
		t.Fatalf("neue Serie: %+v", si)
	}
}

// Praezision: Serienzeit; soft wertet trotzdem.
func TestPraezisionSerie(t *testing.T) {
	m := newTestManager()
	m.timing = serverTiming{Mode: TimeModeHard}
	m.setDisciplineLocked(mkMehrkampf())
	m.mode = ModeWertung
	m.startSeriesLocked(nowMs()-151000, "test")
	if r, _ := m.checkSeriesLocked(); r != "Serienzeit abgelaufen" {
		t.Fatalf("hard: %q", r)
	}
	m.timing.Mode = TimeModeSoft
	if r, _ := m.checkSeriesLocked(); r != "" {
		t.Fatalf("soft: %q", r)
	}
	m.timing.Switch = SwitchZentral
	if ok, _ := m.StartSeries(); ok {
		t.Fatal("zentral: Schuetze darf nicht starten")
	}
}

// Schnellfeuer (hard): verpasste Feuerfenster werden nach der Serie als
// Fehlschuss 0 eingetragen - einmal je Serie, nicht bei soft.
func TestSchnellfeuerFehlschuss(t *testing.T) {
	m := newTestManager()
	m.timing = serverTiming{Mode: TimeModeHard}
	m.setDisciplineLocked(mkMehrkampf())
	m.enterPartLocked(1)
	m.mode = ModeWertung
	emitted := 0
	m.emitMissed = func() { emitted++; m.nextShot(true, false) }
	m.startSeriesLocked(nowMs()-8000, "test") // Fenster 1 offen
	m.NextShot(true)                          // 1 Schuss gewertet
	m.flushMissed()
	if emitted != 0 {
		t.Fatalf("waehrend der Serie: %d", emitted)
	}
	m.seriesStartMs -= 60000 // Serie vorbei
	m.flushMissed()
	m.flushMissed()
	if emitted != 4 || m.wertungCount != 5 {
		t.Fatalf("Fehlschuesse %d, Wertung %d", emitted, m.wertungCount)
	}
	if ok, _ := m.startSeriesLocked(nowMs(), "test"); !ok {
		t.Fatal("naechste Serie")
	}
	if si := m.seriesInfoLocked(); si.No != 2 || si.Len != 5 {
		t.Fatalf("Serie 2: %+v", si)
	}
	// soft: keine Fehlschuesse
	m.timing.Mode = TimeModeSoft
	m.seriesStartMs -= 60000
	m.flushMissed()
	if emitted != 4 {
		t.Fatalf("soft: %d", emitted)
	}
}
