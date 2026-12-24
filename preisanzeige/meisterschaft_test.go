package main

import "testing"

// Platzierung: abgeschlossen nach Ergebnis (Gleichstand Serien von hinten),
// offen nach Hochrechnung; ohne Schuss und AK am Ende ohne Platz.
func TestMSAnzRank(t *testing.T) {
	rows := []msAnzRow{
		{Name: "A", Total: 360, rankBy: 360, Complete: true, Shots: 40, Series: []float64{90, 90, 90, 90}},
		{Name: "B", Total: 360, rankBy: 360, Complete: true, Shots: 40, Series: []float64{89, 90, 90, 91}},
		{Name: "C", Total: 190, HR: 380, rankBy: 380, Shots: 20}, // Hochrechnung 380 -> vorn
		{Name: "D", rankBy: 0},                                    // ohne Schuss
		{Name: "E", Total: 395, rankBy: 395, Complete: true, Shots: 40, AK: true},
		{Name: "F", Total: 180, HR: 360, rankBy: 360, Shots: 20}, // HR 360 wie A/B, offen -> kein Stechen
	}
	msAnzRank(rows)
	want := []struct {
		n string
		p int
	}{{"C", 1}, {"B", 2}, {"A", 3}, {"F", 3}, {"D", 0}, {"E", 0}}
	for i, w := range want {
		if rows[i].Name != w.n || rows[i].Place != w.p {
			t.Fatalf("Zeile %d: %s/%d, erwartet %s/%d", i+1, rows[i].Name, rows[i].Place, w.n, w.p)
		}
	}
}
