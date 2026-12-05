package main

import (
	"bytes"
	"math"
	"os"
	"testing"
)

// glueck.go und glueck_vordruck.go sind 1:1-Kopien des Stand-PC – beide
// Seiten müssen gleich werten (Stand-PC live, Server bei Korrektur/Simulator).
// Die Preisanzeige zeichnet mit derselben Kopie, die Online-Anzeige und die
// Preisanzeige betten web/glueck.js als glueck.js ein.
func TestGlueckKopieIdentischMitStandPC(t *testing.T) {
	kopien := []struct{ eigen, fremd string }{
		{"glueck.go", "../standpc/glueck.go"},
		{"glueck_vordruck.go", "../standpc/glueck_vordruck.go"},
		{"glueck.go", "../preisanzeige/glueck.go"},
		{"glueck_vordruck.go", "../preisanzeige/glueck_vordruck.go"},
		{"web/glueck.js", "../preisanzeige/glueck.js"},
		{"web/glueck.js", "../online/glueck.js"},
	}
	for _, k := range kopien {
		a, err1 := os.ReadFile(k.eigen)
		b, err2 := os.ReadFile(k.fremd)
		if err2 != nil {
			t.Logf("%s nicht vorhanden – übersprungen", k.fremd)
			continue
		}
		if err1 != nil || !bytes.Equal(a, b) {
			t.Errorf("%s weicht von %s ab", k.eigen, k.fremd)
		}
	}
}

// Scorer.Score/WorstTeiler werten bei Glücksscheiben nach dem Katalog.
func TestScorerGlueck(t *testing.T) {
	g := GlueckCatalog()[303]
	td := &TargetDef{Name: g.Name, CaliberMM: 4.5, Glueck: g, GlueckMethod: GlueckLochrandSumme}
	sc := NewScorer(td)
	if r := sc.Score(0.5, 3.5); r.Ring != 90 || r.Decimal != 90 || r.CenterDistance != 353.6 {
		t.Errorf("Summe: %+v", r)
	}
	td.GlueckMethod = GlueckZentrum
	if r := sc.Score(0.5, 3.5); r.Ring != -80 {
		t.Errorf("Zentrum: %+v", r)
	}
	td.GlueckMethod = ""
	if r := sc.Score(0.5, 3.5); r.Ring != 100 {
		t.Errorf("Vorschlag (Lochrand – bester Wert): %+v", r)
	}
	// manuelle Erfassung: Wert, den es nicht gibt -> 5 mm außerhalb
	if w := sc.WorstTeiler(12345, false); w <= 0 {
		t.Errorf("WorstTeiler: %v", w)
	}
}

// Druckvorlage: alle Katalogscheiben lassen sich drucken, die
// Befestigungslöcher liegen ganz außerhalb des Blendenkreises und auf der Karte.
func TestGlueckDruckPDF(t *testing.T) {
	var list []*GlueckTarget
	list = append(list, GlueckList()...)
	for _, o := range []glueckPDFOpts{{}, {OhneHintergrund: true, OhneMarken: true}} {
		var buf bytes.Buffer
		if err := buildGlueckDruckPDF(list, 1, true, o).Output(&buf); err != nil {
			t.Fatal(o, err)
		}
	}
	pdf := buildGlueckDruckPDF(list, 1, true, glueckPDFOpts{})
	if n := pdf.PageCount(); n != len(list) {
		t.Errorf("%d Seiten, erwartet %d", n, len(list))
	}
	for _, l := range GlueckDruckLoecher() {
		r := math.Hypot(l[0], l[1])
		if r-druckLochD/2 <= GlueckWindowR {
			t.Errorf("Loch %v ragt in den Blendenkreis", l)
		}
		if math.Abs(l[0])+druckLochD/2 >= druckKarte/2 || math.Abs(l[1])+druckLochD/2 >= druckKarte/2 {
			t.Errorf("Loch %v liegt nicht ganz auf der Karte", l)
		}
	}
}

func TestHexRGBKurzform(t *testing.T) {
	if c, ok := hexRGB("#555"); !ok || c != [3]int{0x55, 0x55, 0x55} {
		t.Errorf("#555: %v %v", c, ok)
	}
	if c, ok := hexRGB("#f3efd6"); !ok || c != [3]int{0xf3, 0xef, 0xd6} {
		t.Errorf("#f3efd6: %v %v", c, ok)
	}
	if _, ok := hexRGB(""); ok {
		t.Error("leer gilt als Farbe")
	}
}
