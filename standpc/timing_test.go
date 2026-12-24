package main

import "testing"

// Stechschuss: Vorbereitungszeit vor der Schiesszeit (server/rwk_stechen.go).
func TestTimerPrep(t *testing.T) {
	m := &SessionManager{sessionID: "x"}
	start := nowMs()
	m.timing = serverTiming{Mode: TimeModeSoft, Combined: true, MatchTimeS: 50, PrepS: 120, StartMs: start}
	ti := m.timerLocked()
	if ti.PrepDeadlineMs != start+120000 {
		t.Fatalf("prep: %d", ti.PrepDeadlineMs-start)
	}
	if ti.DeadlineMs != start+170000 {
		t.Fatalf("deadline: %d", ti.DeadlineMs-start)
	}
	m.timing.PrepS = 0
	if ti = m.timerLocked(); ti.PrepDeadlineMs != 0 || ti.DeadlineMs != start+50000 {
		t.Fatalf("ohne prep: %+v", ti)
	}
}
