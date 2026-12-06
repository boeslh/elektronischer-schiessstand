package main

import (
	"encoding/json"
	"math"
	"os"
	"testing"
)

// Kein wertendes Ziel darf außerhalb des LP-2er-Rings liegen (halbe Größe: 50 %).
func TestGlueckZieleInnerhalbLP2erRing(t *testing.T) {
	for no, g := range GlueckCatalog() {
		if g.Source != "eigen" {
			continue
		}
		limit := GlueckLimitR
		if g.Size == "halb" {
			limit /= 2
		}
		if len(g.Zones) == 0 {
			t.Errorf("%d %s: keine Ziele", no, g.Name)
		}
		for _, z := range g.Zones {
			if e := shapeExtent(&z.Shape); e > limit+1e-9 {
				t.Errorf("%d %s: Ziel %s (%d) reicht bis r=%.2f mm > %.3f", no, g.Name, z.Name, z.V, e, limit)
			}
		}
	}
}

func TestGlueckKatalogNummern(t *testing.T) {
	c := GlueckCatalog()
	if len(c) != 40 {
		t.Fatalf("erwartet 40 Scheiben, %d", len(c))
	}
	for _, no := range []int{311, 312} {
		if c[no] == nil || c[no].Size != "LG" || c[no].LimitR > 45*math.Sqrt2+0.01 {
			t.Fatalf("LG-Karte %d fehlt oder zu groß", no)
		}
	}
	for no := 301; no <= 312; no++ {
		if c[no] == nil || c[no].Source != "vordruck" || c[no].BestNr == "" {
			t.Fatalf("Vordruck %d fehlt", no)
		}
	}
	for i := 1; i <= 13; i++ {
		v, h := c[100+i], c[200+i]
		if v == nil || h == nil || v.Key != h.Key || v.Size != "voll" || h.Size != "halb" {
			t.Fatalf("Paar %d unvollständig", i)
		}
		if math.Abs(h.LimitR*2-v.LimitR) > 1e-9 || len(v.Zones) != len(h.Zones) {
			t.Fatalf("%s halb ist keine 50%%-Kopie", v.Key)
		}
	}
}

func TestGlueckWertung(t *testing.T) {
	c := GlueckCatalog()
	cal := 4.5
	cases := []struct {
		no   int
		x, y float64
		want int
		name string
	}{
		{101, 0, 53, 10, "Stern"},      // Sternmitte
		{101, 0, -30, 1, "Baum"},       // Baum ohne Kugel
		{101, -30, -30, 3, "Kugel"},    // rote Kugel
		{101, -30, -23.5, 3, "Kugel"},  // Lochrand berührt Kugel (r 6 + 2,25)
		{101, 60, 0, 0, ""},            // daneben
		{201, 0, 26.5, 10, "Stern"},    // halb: Stern bei y 26,5
		{109, 0, 0, 50, "Bullseye"},    // Dart Mitte
		{109, 0, 4, 25, "Single Bull"}, // Single Bull
		{109, 0, 39.5, 60, "T20"},      // Triple 20
		{109, 0, 63.5, 40, "D20"},      // Double 20
		{109, 0, 50, 20, "S20"},        // Single 20
		{109, 50, 0, 6, "S6"},          // rechts = 6
		{109, 0, 68, 0, ""},            // Zahlenring
		{102, -30, 26, 2, "Sonne"},     // Sonne
		{102, 2, 6, 10, "Stern"},       // kleiner Stern
		{102, 30, 24, 0, ""},           // Mondmitte ist ausgeschnitten
		{102, 14.5, 22, 5, "Mond"},     // Mondsichel
		{103, 0, 44, 10, "goldenes Ei"},
		{104, 16, -22, 10, "Ballon"},
	}
	for _, tc := range cases {
		h := c[tc.no].ScoreGlueck(tc.x, tc.y, cal, "")
		if h.Value != tc.want || h.ZoneName != tc.name {
			t.Errorf("%d (%.1f/%.1f): %d %q, erwartet %d %q", tc.no, tc.x, tc.y, h.Value, h.ZoneName, tc.want, tc.name)
		}
	}
	// "mitte": ein Schuss knapp neben dem Brett zählt nicht, obwohl der Lochrand es berührt
	if h := c[105].ScoreGlueck(50, 0, cal, ""); h.Value != 0 {
		t.Errorf("Schach: Lochmitte außerhalb sollte 0 sein, %d", h.Value)
	}
}

// Schachbrett: jedes Feld wertet seinen aufgedruckten Wert, Werte 1..10, mind. eine 10.
func TestGlueckSchachFelder(t *testing.T) {
	for _, no := range []int{105, 106, 107, 108, 205, 208} {
		g := GlueckCatalog()[no]
		has10 := false
		for _, z := range g.Zones {
			if z.V < 1 || z.V > 10 {
				t.Fatalf("%s: Wert %d", g.Name, z.V)
			}
			has10 = has10 || z.V == 10
			if h := g.ScoreGlueck(z.Ref[0], z.Ref[1], 4.5, ""); h.Value != z.V || h.ZoneName != z.Name {
				t.Fatalf("%s %s: %d statt %d", g.Name, z.Name, h.Value, z.V)
			}
		}
		if !has10 {
			t.Errorf("%s: keine 10", g.Name)
		}
	}
}

func TestGlueckWorstTeiler(t *testing.T) {
	g := GlueckCatalog()[101]
	if d, ok := g.WorstTeilerGlueck(0, 4.5, ""); !ok || d != math.Round((GlueckLimitR+5)*1000)/10 {
		t.Errorf("0 Punkte: %v %v", d, ok)
	}
	d, ok := g.WorstTeilerGlueck(10, 4.5, "")
	if !ok || d < 950 || d > 1200 {
		t.Errorf("Stern: %v %v", d, ok)
	}
	if _, ok := g.WorstTeilerGlueck(2, 4.5, ""); ok {
		t.Errorf("Christbaum hat keinen 2er")
	}
}

// GLUECK_DUMP=datei.json go test -run TestGlueckDump schreibt den Katalog (Vorschau).
func TestGlueckDump(t *testing.T) {
	p := os.Getenv("GLUECK_DUMP")
	if p == "" {
		t.Skip()
	}
	b, _ := json.Marshal(GlueckList())
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Vordrucke: jedes wertende Ziel liegt mit seiner Mitte im Blendenkreis und
// reicht höchstens knapp darüber hinaus; die Eckfelder der LP-Raster werten nicht.
func TestGlueckVordruckeImBlendenkreis(t *testing.T) {
	for no, g := range GlueckCatalog() {
		if g.Source != "vordruck" {
			continue
		}
		for _, z := range g.Zones {
			if r := math.Hypot(z.Ref[0], z.Ref[1]); r > GlueckWindowR-10 {
				t.Errorf("%d %s: %s Mitte bei r=%.1f", no, g.Name, z.Name, r)
			}
			if e := shapeExtent(&z.Shape); e > GlueckWindowR+2 {
				t.Errorf("%d %s: %s reicht bis r=%.1f", no, g.Name, z.Name, e)
			}
		}
	}
	// LP-Raster: Ecke wertet 0, Nachbarfeld wertet
	c := GlueckCatalog()
	for _, no := range []int{303, 305, 307, 308} {
		if h := c[no].ScoreGlueck(-60, 60, 4.5, ""); h.Value != 0 || h.Zone >= 0 {
			t.Errorf("%s: Eckfeld wertet %d", c[no].Name, h.Value)
		}
	}
	if h := c[307].ScoreGlueck(-35.7, 53.6, 4.5, ""); h.Value != 37 {
		t.Errorf("7x7 B7: %d", h.Value)
	}
	// LG-Raster: Ecke wertet
	if h := c[306].ScoreGlueck(-40.5, 40.5, 4.5, ""); h.Value != 1 {
		t.Errorf("LG 10x10 Ecke: %d", h.Value)
	}
}

func TestGlueckVordruckWertung(t *testing.T) {
	c := GlueckCatalog()
	cal := 4.5
	cases := []struct {
		no   int
		x, y float64
		want int
	}{
		{301, 0, 38, 60},        // T20 LP
		{301, 0, 61, 40},        // D20 LP
		{301, 0, 0, 50},         // Bull LP
		{302, 0, 27.3, 60},      // T20 LG
		{302, 0, 44, 40},        // D20 LG
		{303, 0, 0, 100},        // 100er-Kreis
		{303, 0, 3.5, 100},      // Lochrand berührt 100er-Kreis (r 1,95 + 2,25)
		{303, 10.4, 10.4, -80},  // Feld -80 (Zeile 3, Spalte 4)
		{303, 21.5, -21.8, 95},  // Glücksschwein
		{303, -31.2, 52.1, -40}, // Feld -40 oben (Spalte B)
		{304, 0, 0, 100},        // LG
		{308, 0, 0, -10},        // Schach 5x5 Mitte
		{308, 25, 50, 5},        // Zeile 1, Spalte 4
		{309, 47.9, 49.8, 1},    // Stern LP
		{309, 0, 0, 0},          // zwischen den Sternen
		{310, -3.3, 21.8, 7},    // Stern LG
	}
	for _, tc := range cases {
		if h := c[tc.no].ScoreGlueck(tc.x, tc.y, cal, ""); h.Value != tc.want {
			t.Errorf("%d %s (%.1f/%.1f): %d (%s), erwartet %d", tc.no, c[tc.no].Name, tc.x, tc.y, h.Value, h.ZoneName, tc.want)
		}
	}
	// 7x7: Werte 1..49 ohne die vier Ecken (38, 27, 43, 49)
	seen := map[int]bool{}
	for _, z := range c[307].Zones {
		seen[z.V] = true
	}
	for v := 1; v <= 49; v++ {
		corner := v == 38 || v == 27 || v == 43 || v == 49
		if seen[v] == corner {
			t.Errorf("7x7: Wert %d vorhanden=%v", v, seen[v])
		}
	}
	if c[303].MinV != -90 || c[303].MaxV != 100 {
		t.Errorf("Glücks-Schach min/max %d/%d", c[303].MinV, c[303].MaxV)
	}
}

// Die drei Wertungsmethoden am Glücks-Schach: Loch bei (0,5/3,5) berührt den
// 100er-Kreis sowie die Felder 70 (links) und −80 (rechts), die Lochmitte
// liegt im Feld −80.
func TestGlueckMethoden(t *testing.T) {
	g := GlueckCatalog()[303]
	cases := []struct {
		m    string
		want int
		hits int
	}{
		{GlueckZentrum, -80, 1},
		{GlueckLochrandBest, 100, 3},
		{GlueckLochrandSumme, 90, 3},
		{"", 100, 3}, // Vorschlag der Scheibe: Lochrand – bester Wert
	}
	for _, tc := range cases {
		h := g.ScoreGlueck(0.5, 3.5, 4.5, tc.m)
		if h.Value != tc.want || h.Hits != tc.hits {
			t.Errorf("%q: %d (%d Ziele, %s), erwartet %d (%d)", tc.m, h.Value, h.Hits, h.ZoneName, tc.want, tc.hits)
		}
	}
	// Teiler bei der Summe: Abstand zum höchstwertigen Ziel (100er-Kreis in der Mitte)
	if h := g.ScoreGlueck(0.5, 3.5, 4.5, GlueckLochrandSumme); h.CenterDistance != 353.6 {
		t.Errorf("Teiler Summe: %v", h.CenterDistance)
	}
	// Fehlschuss bleibt 0 bei allen Methoden
	for _, m := range []string{GlueckZentrum, GlueckLochrandBest, GlueckLochrandSumme} {
		if h := g.ScoreGlueck(80, 0, 4.5, m); h.Value != 0 || h.Zone != -1 {
			t.Errorf("%s: Fehlschuss %d", m, h.Value)
		}
	}
}

// Spielscheiben 401/402: Ringe 1..6 im Spiegel, Sechstel 1..6.
func TestSpielscheiben(t *testing.T) {
	c := GlueckCatalog()
	cases := []struct {
		no       int
		r        float64
		ring, s6 int
	}{
		{401, 0, 6, 6}, {401, 2.4, 6, 1}, {401, 2.6, 5, 6}, {401, 7.4, 4, 1},
		{401, 14.9, 1, 1}, {401, 15.1, 0, 0},
		{402, 0, 6, 6}, {402, 4.4, 6, 1}, {402, 4.7, 5, 6}, {402, 27.3, 1, 1}, {402, 27.6, 0, 0},
	}
	for _, k := range cases {
		g := c[k.no]
		if g == nil || g.Source != "spiel" || g.RingW <= 0 {
			t.Fatalf("Spielscheibe %d fehlt", k.no)
		}
		h := g.ScoreGlueck(0, -k.r, 4.5, "")
		if h.Value != k.ring || h.Sechstel != k.s6 {
			t.Errorf("%d r=%.1f: Ring %d Sechstel %d, erwartet %d/%d", k.no, k.r, h.Value, h.Sechstel, k.ring, k.s6)
		}
	}
	// LP: 0-Ring so breit wie die übrigen Ringe
	if lp := c[402]; math.Abs(29.75-lp.Zones[0].Shape.R-lp.RingW) > 1e-9 {
		t.Errorf("402: 0-Ring %.3f mm, Ringbreite %.3f mm", 29.75-lp.Zones[0].Shape.R, lp.RingW)
	}
	// Ringe komplett im Spiegel, außen bleibt ein 0-Ring
	for no, spiegel := range map[int]float64{401: 30.5, 402: 59.5} {
		g := c[no]
		if g.Zones[0].Shape.R >= spiegel/2 {
			t.Errorf("%d: 1er-Ring nicht im Spiegel", no)
		}
	}
	// Scorer: Sechstel als Nachkommastelle
	sc := NewGlueckScorer(c[401], 4.5, "")
	if res := sc.Score(7.4, 0); res.Ring != 4 || math.Abs(res.Decimal-4.1) > 1e-9 || res.GlueckZiel != "4,1" {
		t.Errorf("Scorer: %+v", res)
	}
}
