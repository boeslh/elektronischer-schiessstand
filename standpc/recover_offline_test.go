package main

import (
	"net/http"
	"testing"
	"time"
)

// Neustart im Serverbetrieb, Server nicht erreichbar: der laufende
// Durchgang (Mehrkampf, Teil 2, Wertung) wird aus State-Datei und
// Schussprotokoll fortgesetzt; vor dem ersten Server-Abruf wird die
// State-Datei nicht ueberschrieben.
func TestRestoreOfflineAfterRestart(t *testing.T) {
	dir := t.TempDir()
	cfg := &Config{LaneNo: 3, ShotLogDir: dir, ServerURL: "http://127.0.0.1:1"}

	// "vorher": laufender Durchgang mit Schuessen
	before := &SessionManager{cfg: cfg, web: &WebServer{cfg: cfg}, mode: ModeProbe, firstPollDone: true, serverSeen: true}
	before.setDisciplineLocked(mkMehrkampf())
	before.sessionID, before.shooter = "sess-1", "Muster, Max"
	log, err := NewShotLog(dir, 3)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5+20+5+3; i++ { // Probe T1, Wertung T1, Probe T2, 3 Wertung T2
		sid, no, mode, _, _ := before.NextShot(true)
		s := &Shot{SessionID: sid, FiredAt: time.Now().Format(time.RFC3339Nano), Mode: mode, PartNo: before.CurrentPartNo(), Ring: 9}
		_ = no
		if err := log.Append(s); err != nil {
			t.Fatal(err)
		}
	}
	before.SaveState()
	if before.partIdx != 1 || before.mode != ModeWertung || before.wertungCount != 3 {
		t.Fatalf("Ausgangslage: Teil %d %s %d", before.partIdx, before.mode, before.wertungCount)
	}

	// "nachher": frischer Prozess, Server weg
	m := NewSessionManager(cfg, &WebServer{cfg: cfg}, nil)
	m.SaveState() // vor dem ersten Abruf: darf die Datei nicht ueberschreiben
	m.poll(&http.Client{Timeout: 200 * time.Millisecond}, cfg.ServerURL+"/api/lanes/3/session")
	if m.sessionID != "sess-1" || m.shooter != "Muster, Max" {
		t.Fatalf("nicht wiederhergestellt: %q %q", m.sessionID, m.shooter)
	}
	if !m.hasPartsLocked() || m.partIdx != 1 || m.discipline.TargetNo != 8 {
		t.Fatalf("Teil/Scheibe: %d %+v", m.partIdx, m.discipline)
	}
	if m.mode != ModeWertung || m.wertungCount != 3 || m.shotNo != before.shotNo {
		t.Fatalf("Zaehler: %s Wertung %d Schuss %d (vorher %d)", m.mode, m.wertungCount, m.shotNo, before.shotNo)
	}
	sid, no, _, _, _ := m.NextShot(true)
	if sid != "sess-1" || no != before.shotNo+1 {
		t.Fatalf("naechster Schuss: %q #%d", sid, no)
	}
	// zweiter fehlgeschlagener Abruf aendert nichts mehr
	m.poll(&http.Client{Timeout: 200 * time.Millisecond}, cfg.ServerURL+"/api/lanes/3/session")
	if m.wertungCount != 4 {
		t.Fatalf("nach zweitem Abruf: %d", m.wertungCount)
	}
}

// Neustart in laufender Praezisionsserie: Serienstart kommt vom Server,
// die schon geschossenen Schuesse der Serie werden nachgezaehlt.
func TestRecountSeriesAfterRestart(t *testing.T) {
	m := newTestManager()
	m.seriesHard = true
	m.setDisciplineLocked(mkMehrkampf())
	m.mode = ModeWertung
	start := time.Now().Add(-20 * time.Second)
	m.seriesStartMs = start.UnixMilli()
	m.wertungCount = 8 // Serie 1 voll, Serie 2: 3 Schuss
	at := func(d time.Duration) string { return start.Add(d).Format(time.RFC3339Nano) }
	shots := []*Shot{
		{Mode: ModeWertung, PartNo: 1, FiredAt: at(-30 * time.Second)}, // vorige Serie
		{Mode: ModeWertung, PartNo: 1, FiredAt: at(2 * time.Second)},
		{Mode: ModeWertung, PartNo: 1, FiredAt: at(4 * time.Second), Rejected: true},
		{Mode: ModeWertung, PartNo: 1, FiredAt: at(5 * time.Second)},
		{Mode: ModeWertung, PartNo: 1, FiredAt: at(9 * time.Second)},
		{Mode: ModeProbe, PartNo: 1, FiredAt: at(10 * time.Second)},
	}
	m.recountSeriesLocked(shots)
	if m.seriesShots != 3 {
		t.Fatalf("Serienschuesse %d, erwartet 3", m.seriesShots)
	}
	si := m.seriesInfoLocked()
	if si.No != 2 || si.Shots != 3 || si.Done {
		t.Fatalf("Serie: %+v", si)
	}
}
