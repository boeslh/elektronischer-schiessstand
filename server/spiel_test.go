package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSchussWert(t *testing.T) {
	cases := []struct {
		art  string
		ring int
		dec  float64
		want int
	}{
		{"ring", 9, 9.7, 9}, {"ring", 10, 10.9, 10}, {"ring", 0, 0, 0},
		{"zehntel", 9, 9.7, 7}, {"zehntel", 10, 10.0, 0}, {"zehntel", 10, 10.9, 9},
		{"zehntel", 8, 8.1, 1}, {"zehntel", 0, 0, 0},
	}
	for _, c := range cases {
		if got := SchussWert(c.art, c.ring, c.dec); got != c.want {
			t.Errorf("SchussWert(%s,%d,%.1f)=%d, erwartet %d", c.art, c.ring, c.dec, got, c.want)
		}
	}
}

func schlammZug(t *testing.T, o SpielOptionen, pos []int, sp, wert int) ZugErgebnis {
	t.Helper()
	m := schlammrennen{}
	return m.Bewege(m.Brett(SpielOptionen{}), o, pos, make([]bool, len(pos)), sp, wert)
}

func TestSchlammrennenRegeln(t *testing.T) {
	genau := SpielOptionen{Wert: "ring", Ziel: "genau"}
	ueber := SpielOptionen{Wert: "ring", Ziel: "ueber"}

	// normaler Zug
	if e := schlammZug(t, genau, []int{0, 0}, 0, 5); e.Nach != 5 || len(e.Pfad) != 5 {
		t.Errorf("0+5: %+v", e)
	}
	// 0 = kein Zug
	if e := schlammZug(t, genau, []int{12, 0}, 0, 0); e.Nach != 12 || len(e.Pfad) != 0 {
		t.Errorf("Wert 0: %+v", e)
	}
	// Rutsche vor (7 -> 29) und zurück (94 -> 67)
	if e := schlammZug(t, genau, []int{2, 0}, 0, 5); e.Nach != 29 {
		t.Errorf("Rutsche vor: %+v", e)
	}
	if e := schlammZug(t, genau, []int{90, 0}, 0, 4); e.Nach != 67 {
		t.Errorf("Rutsche zurück: %+v", e)
	}
	// besetztes Feld wird übersprungen
	if e := schlammZug(t, genau, []int{10, 15}, 0, 5); e.Nach != 16 {
		t.Errorf("besetzt: %+v", e)
	}
	// zwei besetzte Felder hintereinander
	if e := schlammZug(t, genau, []int{10, 15, 16}, 0, 5); e.Nach != 17 {
		t.Errorf("zweimal besetzt: %+v", e)
	}
	// Überspringen landet auf Rutschenende -> rutscht (22 besetzt -> 23 -> 51)
	if e := schlammZug(t, genau, []int{20, 22}, 0, 2); e.Nach != 51 {
		t.Errorf("Sprung auf Rutsche: %+v", e)
	}
	// Rutschenziel besetzt -> in Rutschrichtung weiter (7 -> 29 besetzt -> 30)
	if e := schlammZug(t, genau, []int{2, 29}, 0, 5); e.Nach != 30 {
		t.Errorf("Rutschenziel besetzt: %+v", e)
	}
	// Rutsche zurück, Ziel besetzt -> rückwärts weiter (94 -> 67 besetzt -> 66)
	if e := schlammZug(t, genau, []int{90, 67}, 0, 4); e.Nach != 66 {
		t.Errorf("Rutsche zurück, besetzt: %+v", e)
	}
	// genau: exakt ins Ziel
	if e := schlammZug(t, genau, []int{97, 0}, 0, 3); e.Nach != 100 || !e.Ziel {
		t.Errorf("genau Ziel: %+v", e)
	}
	// genau: Rückprall 98 + 5 -> 100 -> 97
	if e := schlammZug(t, genau, []int{98, 0}, 0, 5); e.Nach != 97 || e.Ziel {
		t.Errorf("Rückprall: %+v", e)
	}
	// Rückprall auf Rutschenende (96 + 6 -> 100 -> 98? nein: 96+6 = 102 -> 98)
	if e := schlammZug(t, genau, []int{96, 0}, 0, 6); e.Nach != 98 {
		t.Errorf("Rückprall 2: %+v", e)
	}
	// Rückprall auf besetztes Feld -> rückwärts überspringen
	if e := schlammZug(t, genau, []int{98, 97}, 0, 5); e.Nach != 96 {
		t.Errorf("Rückprall besetzt: %+v", e)
	}
	// ueber: Überschreiten zählt
	if e := schlammZug(t, ueber, []int{98, 0}, 0, 5); e.Nach != 100 || !e.Ziel {
		t.Errorf("ueber: %+v", e)
	}
	// Start/Ziel nehmen mehrere auf
	m := schlammrennen{}
	e := m.Bewege(m.Brett(SpielOptionen{}), genau, []int{97, 100}, []bool{false, true}, 0, 3)
	if !e.Ziel {
		t.Errorf("Ziel mit fertigem Spieler: %+v", e)
	}
}

func TestSpielAblauf(t *testing.T) {
	m := schlammrennen{}
	b := m.Brett(SpielOptionen{})
	o := SpielOptionen{Wert: "ring", Ziel: "ueber"}
	// 4 Spieler: Spieler 0 rast ins Ziel, dann 1, dann 2 -> Ende, 3 Platz 4
	var werte []int
	// Runde für Runde: Spieler 0..3
	for r := 0; r < 12; r++ {
		werte = append(werte, 10, 9, 8, 1)
	}
	z, erg := spielNachspielen(m, b, o, 4, schussFolge(werte...))
	if !z.Ende || z.Dran != -1 {
		t.Fatalf("Spiel nicht beendet: %+v", z)
	}
	if z.Platz[0] != 1 || z.Platz[3] != 4 {
		t.Errorf("Plätze: %v (Pos %v)", z.Platz, z.Pos)
	}
	seen := map[int]bool{}
	for _, p := range z.Platz {
		if p < 1 || p > 4 || seen[p] {
			t.Errorf("Plätze ungültig: %v", z.Platz)
		}
		seen[p] = true
	}
	// wer im Ziel ist, setzt aus: nach Ziel von Spieler 0 kommt er nicht mehr dran
	zielZug := -1
	for i, e := range erg {
		if e.Spieler == 0 && e.Ziel {
			zielZug = i
		}
		if zielZug >= 0 && i > zielZug && e.Spieler == 0 {
			t.Fatalf("Spieler 0 zieht nach dem Ziel noch: Zug %d", i)
		}
	}
	// 2 Spieler: Ende, sobald einer im Ziel ist
	z2, _ := spielNachspielen(m, b, o, 2, schussFolge(10, 1, 10, 1, 10, 1, 10, 1, 10, 1, 10, 1, 10, 1, 10, 1, 10, 1, 10, 1, 10, 1))
	if !z2.Ende || z2.Platz[0] != 1 || z2.Platz[1] != 2 {
		t.Errorf("2 Spieler: %+v", z2)
	}
	// Zustand ist JSON-fähig
	if _, err := json.Marshal(z); err != nil {
		t.Fatal(err)
	}
}

func TestSchlammBrettGueltig(t *testing.T) {
	seen := map[int]bool{}
	for _, r := range schlammStandardBrett.Rutschen {
		for _, f := range []int{r.A, r.B} {
			if f <= 1 || f >= 100 || seen[f] {
				t.Errorf("Rutschenfeld %d ungültig/doppelt", f)
			}
			seen[f] = true
		}
	}
	if len(schlammStandardBrett.Rutschen) != 4 {
		t.Errorf("4 Rutschen erwartet")
	}
}

// Die preisanzeige zeigt Spiele mit einer Kopie von web/spiel.js und kennt
// die Spielnamen aus einer eigenen Liste - beides muss zum Server passen.
func TestSpielKopieUndNamenInPreisanzeige(t *testing.T) {
	orig, err := os.ReadFile("web/spiel.js")
	if err != nil {
		t.Fatal(err)
	}
	kopie, err := os.ReadFile("../preisanzeige/spiel.js")
	if err != nil {
		t.Fatal(err)
	}
	if string(orig) != string(kopie) {
		t.Error("preisanzeige/spiel.js weicht von server/web/spiel.js ab – Datei kopieren")
	}
	src, err := os.ReadFile("../preisanzeige/spiel.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, typ := range SpielTypen() {
		if want := fmt.Sprintf("%q: %q", typ.Key, typ.Name); !strings.Contains(string(src), want) {
			t.Errorf("preisanzeige/spiel.go spielTypNamen: %s fehlt", want)
		}
		if !strings.Contains(string(orig), typ.Key) {
			t.Errorf("web/spiel.js kennt das Spiel %q nicht", typ.Key)
		}
	}
}

func TestSchlammrennenText(t *testing.T) {
	o := SpielOptionen{Wert: "ring", Ziel: "genau"}
	cases := []struct {
		pos  []int
		wert int
		want string
	}{
		{[]int{0, 0}, 7, "7 → Feld 7, rutscht vor auf 29"},
		{[]int{10, 15}, 5, "5 → Feld 15, besetzt, springt weiter auf 16"},
		{[]int{98, 0}, 5, "5 → Feld 97, prallt am Ziel zurück"},
		{[]int{97, 0}, 3, "3 → im Ziel"},
		{[]int{90, 0}, 4, "4 → Feld 94, rutscht zurück auf 67"},
	}
	for _, c := range cases {
		if e := schlammZug(t, o, c.pos, 0, c.wert); e.Text != c.want {
			t.Errorf("%v + %d: %q, erwartet %q", c.pos, c.wert, e.Text, c.want)
		}
	}
}

// SPIEL_DUMP=datei.json go test -run TestSpielDokuDump schreibt ein
// Beispielspiel (erfundene Spieler, echte Regeln) im Format der Anzeige -
// für die Screenshots der Dokumentation (docs/tools/screenshots.py).
func TestSpielDokuDump(t *testing.T) {
	p := os.Getenv("SPIEL_DUMP")
	if p == "" {
		t.Skip()
	}
	m := schlammrennen{}
	sp := Spiel{ID: "doku", Typ: "schlammrennen", TypName: "Schlammrennen", Name: "Schlammrennen am Vereinsabend",
		Optionen: SpielOptionen{Wert: "ring", Ziel: "genau", Runden: 5}, Brett: m.Brett(SpielOptionen{}), Status: "laeuft",
		AktiveStaende: []int{1, 2},
		Spieler: []SpielSpieler{
			{Nr: 0, Name: "Anna Huber", LaneNo: 1, Scheibe: "LG", Farbe: spielFarben[0]},
			{Nr: 1, Name: "Georg Brandl", LaneNo: 1, Scheibe: "LG", Farbe: spielFarben[1]},
			{Nr: 2, Name: "Lena Moser", LaneNo: 2, Scheibe: "LP", Farbe: spielFarben[2]},
			{Nr: 3, Name: "Xaver Thaler", LaneNo: 3, Scheibe: "LG", Farbe: spielFarben[3]},
		}}
	schuesse := []float64{9.4, 10.2, 7.8, 8.9, 10.5, 6.3, 9.9, 9.1, 8.7, 10.1, 9.6, 7.2, 10.4, 9.0, 8.8, 9.7, 10.6, 8.1, 9.3}
	z := neuerZustand(len(sp.Spieler))
	var zuege []SpielZug
	ts := time.Date(2027, 1, 15, 19, 30, 0, 0, time.Local)
	for i, d := range schuesse {
		ring := int(d)
		dec := d
		lane := sp.Spieler[z.Dran].LaneNo
		if i == 7 { // ein Schuss vom falschen Stand
			raw, _ := json.Marshal(map[string]string{"text": "nicht gewertet – " + sp.Spieler[z.Dran].Name + " ist dran"})
			zuege = append(zuege, SpielZug{Seq: len(zuege) + 1, Art: "schuss", LaneNo: 3, Ring: &ring, Decimal: &dec, Ergebnis: raw, Ts: ts})
			continue
		}
		if i == 15 { // Xaver muss weg: pausiert, Stand 3 frei
			nr := 3
			spielPausieren(m, sp.Brett, sp.Optionen, &z, nr, true)
			for _, t := range []struct{ art, text string }{{"pause", "Xaver Thaler pausiert"}, {"freigabe", "Stand 3 freigegeben"}} {
				raw, _ := json.Marshal(map[string]string{"text": t.text})
				zuege = append(zuege, SpielZug{Seq: len(zuege) + 1, Art: t.art, SpielerNr: &nr, LaneNo: 3, Ergebnis: raw, Ts: ts})
			}
		}
		wert := SchussWert(sp.Optionen.Wert, ring, dec)
		e := spielZug(m, sp.Brett, sp.Optionen, &z, wert, RueckWert(sp.Optionen, ring, dec))
		nr := e.Spieler
		raw, _ := json.Marshal(e)
		zuege = append(zuege, SpielZug{Seq: len(zuege) + 1, Art: "schuss", SpielerNr: &nr, LaneNo: lane, Ring: &ring, Decimal: &dec,
			Wert: wert, Gewertet: true, Ergebnis: raw, Ts: ts})
		ts = ts.Add(40 * time.Second)
	}
	sp.Zustand, _ = json.Marshal(z)
	b, _ := json.Marshal(SpielAnzeige{Spiel: sp, Zuege: zuege})
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// testBrett: Schlammrennen-Brett ohne Rutschen (Züge gut vorhersagbar).
func testBrett() json.RawMessage {
	b, _ := json.Marshal(schlammBrett{Felder: 100, Spalten: 10})
	return b
}

func TestSpielRundenNachZiel(t *testing.T) {
	m := schlammrennen{}
	o := SpielOptionen{Wert: "ring", Ziel: "ueber", Runden: 2}
	// 4 Spieler; Spieler 0 zieht immer 10 und ist nach 10 Zügen im Ziel.
	var ev []spielEreignis
	for r := 0; r < 10; r++ {
		ev = append(ev, schussFolge(10, 1, 1, 1)...)
	}
	z, _ := spielNachspielen(m, testBrett(), o, 4, ev[:37]) // Spieler 0 im Ziel nach seinem 10. Zug
	if z.Platz[0] != 1 || z.Ende || z.Dran != 1 || z.Runde != 1 {
		t.Fatalf("nach Zieleinlauf: %+v", z)
	}
	// noch 2 Runden für 1..3 = 6 Züge, dann Ende
	z, _ = spielNachspielen(m, testBrett(), o, 4, append(ev[:37:37], schussFolge(1, 1, 1, 1, 1)...))
	if z.Ende || z.Dran != 3 || z.Runde != 2 {
		t.Fatalf("Runde 2: %+v", z)
	}
	z, _ = spielNachspielen(m, testBrett(), o, 4, append(ev[:37:37], schussFolge(1, 1, 1, 1, 1, 1)...))
	if !z.Ende || z.Platz[0] != 1 {
		t.Fatalf("Ende nach 2 Runden erwartet: %+v", z)
	}
	// weitere Schüsse ändern nichts mehr
	z2, _ := spielNachspielen(m, testBrett(), o, 4, append(ev[:37:37], schussFolge(1, 1, 1, 1, 1, 1, 5, 5)...))
	if z2.Zuege != z.Zuege {
		t.Errorf("Züge nach Spielende gezählt")
	}
}

func TestSpielPause(t *testing.T) {
	m := schlammrennen{}
	o := SpielOptionen{Wert: "ring", Ziel: "genau", Runden: 5}
	ev := schussFolge(3, 4) // 0 -> 3, 1 -> 4, Spieler 2 ist dran
	ev = append(ev, spielEreignis{Art: "pause", Spieler: 2})
	z, _ := spielNachspielen(m, testBrett(), o, 3, ev)
	if z.Dran != 0 || !z.Pausiert[2] {
		t.Fatalf("Pause des Spielers am Zug: %+v", z)
	}
	ev = append(ev, schussFolge(2, 2, 2)...) // 0, 1, 0 (2 übersprungen)
	z, erg := spielNachspielen(m, testBrett(), o, 3, ev)
	if z.Pos[2] != 0 || z.Pos[0] != 7 || z.Dran != 1 {
		t.Fatalf("Pausierter übersprungen: %+v %+v", z, erg)
	}
	ev = append(ev, spielEreignis{Art: "weiter", Spieler: 2}, spielEreignis{Art: "schuss", Wert: 2})
	z, _ = spielNachspielen(m, testBrett(), o, 3, ev)
	if z.Pausiert[2] || z.Dran != 2 {
		t.Fatalf("wieder dabei, nach Spieler 1 kommt 2: %+v", z)
	}
	// alle pausiert -> niemand dran, Spiel läuft weiter
	ev2 := append(schussFolge(3), spielEreignis{Art: "pause", Spieler: 0}, spielEreignis{Art: "pause", Spieler: 1},
		spielEreignis{Art: "pause", Spieler: 2})
	z, _ = spielNachspielen(m, testBrett(), o, 3, ev2)
	if z.Dran != -1 || z.Ende {
		t.Fatalf("alle pausiert: %+v", z)
	}
	z, _ = spielNachspielen(m, testBrett(), o, 3, append(ev2, spielEreignis{Art: "weiter", Spieler: 1}))
	if z.Dran != 1 {
		t.Fatalf("nach Fortsetzen dran: %+v", z)
	}
	// vorzeitig werten: Plätze nach Position, pausierte eingeschlossen
	z, _ = spielNachspielen(m, testBrett(), o, 3, append(ev, spielEreignis{Art: "ende"}))
	if !z.Ende || z.Platz[1] != 1 || z.Platz[0] != 2 || z.Platz[2] != 3 {
		t.Fatalf("Werten: %+v", z)
	}
}

func TestSpielOptionenNormalisieren(t *testing.T) {
	m := schlammrennen{}
	if o := normalisiereOptionen(m, SpielOptionen{}); o.Runden != 5 || o.Ziel != "genau" || o.Wert != "ring" {
		t.Errorf("Standard: %+v", o)
	}
	if o := normalisiereOptionen(m, SpielOptionen{Runden: 120}); o.Runden != 5 {
		t.Errorf("zu groß: %+v", o)
	}
	if o := normalisiereOptionen(m, SpielOptionen{Runden: 1, Ziel: "ueber"}); o.Runden != 1 || o.Ziel != "ueber" {
		t.Errorf("gültig: %+v", o)
	}
}

func TestSpielRueckwaerts(t *testing.T) {
	m := schlammrennen{}
	o := SpielOptionen{Wert: "ring", Rueck: "zehntel", Ziel: "genau"}
	if o2 := normalisiereOptionen(m, SpielOptionen{}); o2.Rueck != "ohne" {
		t.Errorf("Standard Rückwärtszug: %q", o2.Rueck)
	}
	if w, r := SchussWert(o.Wert, 9, 9.7), RueckWert(o, 9, 9.7); w != 9 || r != 7 {
		t.Errorf("9,7: vor %d zurück %d", w, r)
	}
	if r := RueckWert(SpielOptionen{Wert: "ring", Rueck: "ohne"}, 9, 9.7); r != 0 {
		t.Errorf("ohne: %d", r)
	}
	bew := func(pos []int, wert int) ZugErgebnis {
		return m.Bewege(m.Brett(SpielOptionen{}), o, pos, make([]bool, len(pos)), 0, wert)
	}
	if e := bew([]int{20}, -7); e.Nach != 13 || e.Text != "7 zurück → Feld 13" {
		t.Errorf("20-7: %d %q", e.Nach, e.Text)
	}
	if e := bew([]int{3}, -7); e.Nach != 0 || len(e.Pfad) != 3 {
		t.Errorf("3-7: %d %v", e.Nach, e.Pfad)
	}
	if e := bew([]int{33}, -4); e.Nach != 7 {
		t.Errorf("33-4 (Rutsche 29→7): %d %q", e.Nach, e.Text)
	}
	if e := bew([]int{20, 15}, -5); e.Nach != 14 {
		t.Errorf("20-5 über besetztes 15: %d %q", e.Nach, e.Text)
	}

	z := neuerZustand(2)
	e := spielZug(m, m.Brett(SpielOptionen{}), o, &z, 9, 7)
	if z.Pos[0] != 2 || e.Nach != 2 || e.Rueck != 7 || z.Dran != 1 {
		t.Errorf("0+9-7: pos %d, %+v", z.Pos[0], e)
	}
	// mit dem Vorwärtszug im Ziel: kein Rückwärtszug
	z = neuerZustand(2)
	z.Pos[0] = 95
	e = spielZug(m, m.Brett(SpielOptionen{}), o, &z, 5, 3)
	if z.Platz[0] != 1 || e.Rueck != 0 || z.Pos[0] != 100 {
		t.Errorf("95+5 ins Ziel: %+v %+v", z, e)
	}
	// Nachspielen mit gespeichertem Rückwärtswert
	zs, _ := spielNachspielen(m, m.Brett(SpielOptionen{}), o, 2, []spielEreignis{{Art: "schuss", Wert: 9, Rueck: 7}, {Art: "schuss", Wert: 4, Rueck: 1}})
	if zs.Pos[0] != 2 || zs.Pos[1] != 3 {
		t.Errorf("Nachspielen: %v", zs.Pos)
	}
}

func TestPferderennen(t *testing.T) {
	m := pferderennen{}
	o := normalisiereOptionen(m, SpielOptionen{})
	if o.Laenge != "80" || o.Hindernisse != "hindernis" || o.Ziel != "ueber" || o.Scheibe != "spiel" || o.Huerde != 5 {
		t.Fatalf("Standard: %+v", o)
	}
	var b pferdBrett
	_ = json.Unmarshal(m.Brett(o), &b)
	if b.Felder != 80 || len(b.Huerden) != 4 || len(b.Wasser) != 3 {
		t.Fatalf("Brett: %+v", b)
	}
	var flach pferdBrett
	_ = json.Unmarshal(m.Brett(SpielOptionen{Laenge: "60", Hindernisse: "flach"}), &flach)
	if flach.Felder != 60 || len(flach.Huerden)+len(flach.Wasser) != 0 {
		t.Fatalf("Flach: %+v", flach)
	}
	brett := json.RawMessage(`{"felder":80,"huerden":[14],"wasser":[24]}`)
	zug := func(o SpielOptionen, von, wert int) ZugErgebnis {
		return m.Bewege(brett, o, []int{von, 50}, []bool{false, false}, 0, wert)
	}
	// Hürde 14, Standard 5: mit 4 verweigert (bleibt auf 13), mit 5 drüber
	if e := zug(o, 12, 4); e.Nach != 13 || !strings.Contains(e.Text, "verweigert") {
		t.Errorf("12+4: %d %q", e.Nach, e.Text)
	}
	if e := zug(o, 13, 1); e.Nach != 13 {
		t.Errorf("13+1 vor der Hürde: %d %q", e.Nach, e.Text)
	}
	if e := zug(o, 12, 5); e.Nach != 17 || e.Pfad[1].Art != "sprung" {
		t.Errorf("12+5: %d %v", e.Nach, e.Pfad)
	}
	// Hürdenwert einstellbar; alte Spiele ohne Wert: 3
	o2 := o
	o2.Huerde = 2
	if e := zug(o2, 12, 2); e.Nach != 14 {
		t.Errorf("Hürde 2, 12+2: %d %q", e.Nach, e.Text)
	}
	o2.Huerde = 0
	if e := zug(o2, 12, 3); e.Nach != 15 {
		t.Errorf("altes Spiel, 12+3: %d %q", e.Nach, e.Text)
	}
	if o3 := normalisiereOptionen(m, SpielOptionen{Huerde: 11}); o3.Huerde != 5 {
		t.Errorf("Hürde 11 -> %d", o3.Huerde)
	}
	// Wassergraben 24: 3 zurück
	if e := zug(o, 20, 4); e.Nach != 21 || !strings.Contains(e.Text, "Wassergraben") {
		t.Errorf("20+4: %d %q", e.Nach, e.Text)
	}
	// andere Pferde blockieren nicht (eigene Spur)
	if e := m.Bewege(brett, o, []int{45, 50}, []bool{false, false}, 0, 5); e.Nach != 50 {
		t.Errorf("45+5 neben Pferd auf 50: %d", e.Nach)
	}
	// Ziel erreichen genügt / genau mit Rückprall
	if e := zug(o, 77, 9); e.Nach != 80 || !e.Ziel {
		t.Errorf("77+9 über: %d", e.Nach)
	}
	genau := o
	genau.Ziel = "genau"
	if e := zug(genau, 77, 5); e.Nach != 78 || e.Ziel {
		t.Errorf("77+5 genau: %d", e.Nach)
	}
	// rückwärts: Hürde egal, Wasser zählt
	if e := zug(o, 16, -3); e.Nach != 13 {
		t.Errorf("16-3: %d", e.Nach)
	}
	if e := zug(o, 26, -2); e.Nach != 21 {
		t.Errorf("26-2 ins Wasser: %d %q", e.Nach, e.Text)
	}
	if e := zug(o, 2, -5); e.Nach != 0 {
		t.Errorf("2-5: %d", e.Nach)
	}
	// ganzes Spiel über die gemeinsame Engine
	z, _ := spielNachspielen(m, m.Brett(o), o, 2, schussFolge(10, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10))
	if !z.Ende || z.Platz[0] != 1 {
		t.Errorf("Spielende: %+v", z)
	}
}

// TestPferdDokuDump: Beispiel-Pferderennen mit erfundenen Spielern für die
// Doku (docs/tools/screenshots.py, Umgebungsvariable PFERD_DUMP).
func TestPferdDokuDump(t *testing.T) {
	p := os.Getenv("PFERD_DUMP")
	if p == "" {
		t.Skip()
	}
	m := pferderennen{}
	o := normalisiereOptionen(m, SpielOptionen{})
	sp := Spiel{ID: "doku-pferd", Typ: "pferderennen", TypName: "Pferderennen", Name: "Großer Preis vom Schützenheim",
		Optionen: o, Brett: m.Brett(o), Status: "laeuft", AktiveStaende: []int{1, 2, 3},
		Spieler: []SpielSpieler{
			{Nr: 0, Name: "Anna Huber", LaneNo: 1, Scheibe: "LG", Farbe: spielFarben[0]},
			{Nr: 1, Name: "Georg Brandl", LaneNo: 1, Scheibe: "LG", Farbe: spielFarben[1]},
			{Nr: 2, Name: "Lena Moser", LaneNo: 2, Scheibe: "LP", Farbe: spielFarben[2]},
			{Nr: 3, Name: "Xaver Thaler", LaneNo: 3, Scheibe: "LG", Farbe: spielFarben[3]},
			{Nr: 4, Name: "Rosa Eder", LaneNo: 3, Scheibe: "LG", Farbe: spielFarben[4]},
		}}
	schuesse := []float64{9.4, 10.2, 7.8, 8.9, 10.5, 6.3, 9.9, 9.1, 8.7, 10.1, 9.6, 7.2, 10.4, 9.0, 8.8, 9.7, 2.6, 8.1, 9.3, 10.0,
		9.5, 8.4, 10.3, 9.2, 7.9}
	z := neuerZustand(len(sp.Spieler))
	var zuege []SpielZug
	ts := time.Date(2027, 2, 5, 19, 30, 0, 0, time.Local)
	for _, d := range schuesse {
		ring, dec := int(d), d
		lane := sp.Spieler[z.Dran].LaneNo
		wert := SchussWert(o.Wert, ring, dec)
		e := spielZug(m, sp.Brett, o, &z, wert, 0)
		nr := e.Spieler
		raw, _ := json.Marshal(e)
		zuege = append(zuege, SpielZug{Seq: len(zuege) + 1, Art: "schuss", SpielerNr: &nr, LaneNo: lane, Ring: &ring, Decimal: &dec,
			Wert: wert, Gewertet: true, Ergebnis: raw, Ts: ts})
		ts = ts.Add(40 * time.Second)
	}
	sp.Zustand, _ = json.Marshal(z)
	b, _ := json.Marshal(SpielAnzeige{Spiel: sp, Zuege: zuege})
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFuchsjagd(t *testing.T) {
	m := fuchsjagd{}
	o := normalisiereOptionen(m, SpielOptionen{})
	if o.Vorsprung != 10 {
		t.Fatalf("Standard: %+v", o)
	}
	brett := m.Brett(o)
	z := startZustand(m, brett, o, 3)
	if z.Pos[0] != 10 || z.Pos[1] != 0 || z.Dran != 0 {
		t.Fatalf("Start: %+v", z)
	}
	// Jäger zieht an Jägern vorbei; nur ein besetztes Zielfeld zählt
	if e := m.Bewege(brett, o, []int{30, 5, 8}, make([]bool, 3), 1, 6); e.Nach != 11 {
		t.Errorf("5+6 an Jäger auf 8 vorbei: %d %q", e.Nach, e.Text)
	}
	// Nutzerfall: Jäger auf 6 und 4, Wurf 6 vom Start → Feld 5
	if e := m.Bewege(brett, o, []int{30, 6, 4, 0}, make([]bool, 4), 3, 6); e.Nach != 5 || len(e.Pfad) != 5 || !strings.Contains(e.Text, "besetzt") {
		t.Errorf("Start+6 mit Jägern auf 6 und 4: %d %q", e.Nach, e.Text)
	}
	// mehrere besetzte Felder hintereinander: 5,6 besetzt → 4
	if e := m.Bewege(brett, o, []int{30, 6, 5, 0}, make([]bool, 4), 3, 6); e.Nach != 4 {
		t.Errorf("5,6 besetzt: %d", e.Nach)
	}
	// alles zwischen Ausgangs- und Zielfeld besetzt → bleibt stehen
	if e := m.Bewege(brett, o, []int{30, 3, 4, 2}, make([]bool, 4), 3, 2); e.Nach != 2 || len(e.Pfad) != 0 {
		t.Errorf("alles besetzt: %d %v", e.Nach, e.Pfad)
	}
	// rückwärts: Zielfeld besetzt → nächstes freies Feld in Richtung Ausgangsfeld
	if e := m.Bewege(brett, o, []int{30, 10, 7}, make([]bool, 3), 1, -3); e.Nach != 8 {
		t.Errorf("10-3 auf Jäger 7: %d", e.Nach)
	}
	// am Start dürfen viele stehen
	if e := m.Bewege(brett, o, []int{30, 0, 0}, make([]bool, 3), 1, -3); e.Nach != 0 {
		t.Errorf("Start: %d", e.Nach)
	}
	// Jäger holt Fuchs ein und bleibt dort stehen
	if e := m.Bewege(brett, o, []int{12, 5, 0}, make([]bool, 3), 1, 10); e.Nach != 12 || !e.Entscheidet {
		t.Errorf("5+10 Fuchs auf 12: %d %+v", e.Nach, e)
	}
	// Fuchs rückwärts auf einen Jäger
	if e := m.Bewege(brett, o, []int{12, 9, 0}, make([]bool, 3), 0, -5); e.Nach != 9 || !e.Entscheidet {
		t.Errorf("Fuchs 12-5 auf Jäger 9: %d", e.Nach)
	}

	// ganzes Spiel: Fuchs 10, Jäger 1 holt ihn ein
	zs, erg := spielNachspielen(m, brett, o, 3, schussFolge(2, 9, 1, 3, 9))
	// Fuchs 12, J1 9, J2 1, Fuchs 15, J1 18 -> eingeholt auf 15
	if !zs.Ende || zs.Pos[1] != 15 || zs.Platz[1] != 1 || zs.Platz[2] != 2 || zs.Platz[0] != 3 {
		t.Fatalf("gefangen: %+v", zs)
	}
	if !strings.Contains(erg[len(erg)-1].Text, "gefangen") {
		t.Errorf("Text: %q", erg[len(erg)-1].Text)
	}
	// Fuchs entkommt
	var folge []int
	for r := 0; r < 9; r++ {
		folge = append(folge, 10, 1, 1)
	}
	zs, _ = spielNachspielen(m, brett, o, 3, schussFolge(folge...))
	if !zs.Ende || zs.Platz[0] != 1 || zs.Pos[0] != 100 {
		t.Fatalf("entkommen: %+v", zs)
	}
	// gefangen: Rückwärtszug aus demselben Schuss entfällt
	z = startZustand(m, brett, o, 2)
	z.Dran = 1
	e := spielZug(m, brett, o, &z, 10, 4)
	if !z.Ende || z.Pos[1] != 10 || e.Rueck != 0 {
		t.Errorf("Rückwärtszug nach Fang: %+v %+v", z, e)
	}
	// mindestens 2 Spieler
	in := spielEingabe{Typ: "fuchsjagd", Name: "x"}
	in.Spieler = append(in.Spieler, spielEingabeSpieler{"a", 1, "LG", 0})
	if _, err := in.pruefen(); err == nil {
		t.Errorf("1 Spieler angenommen")
	}
}

// TestFuchsDokuDump: Beispiel-Fuchsjagd mit erfundenen Spielern für die Doku
// (docs/tools/screenshots.py, Umgebungsvariable FUCHS_DUMP).
func TestFuchsDokuDump(t *testing.T) {
	p := os.Getenv("FUCHS_DUMP")
	if p == "" {
		t.Skip()
	}
	m := fuchsjagd{}
	o := normalisiereOptionen(m, SpielOptionen{})
	sp := Spiel{ID: "doku-fuchs", Typ: "fuchsjagd", TypName: "Fuchsjagd", Name: "Fuchsjagd im Schützenwald",
		Optionen: o, Brett: m.Brett(o), Status: "laeuft", AktiveStaende: []int{1, 2},
		Spieler: []SpielSpieler{
			{Nr: 0, Name: "Lena Moser", LaneNo: 1, Scheibe: "LG", Farbe: spielFarben[0]},
			{Nr: 1, Name: "Georg Brandl", LaneNo: 2, Scheibe: "LG", Farbe: spielFarben[1]},
			{Nr: 2, Name: "Anna Huber", LaneNo: 2, Scheibe: "LG", Farbe: spielFarben[2]},
			{Nr: 3, Name: "Xaver Thaler", LaneNo: 1, Scheibe: "LG", Farbe: spielFarben[3]},
		}}
	schuesse := []float64{9.4, 7.2, 6.1, 8.3, 10.1, 8.6, 7.9, 5.5, 8.8, 9.2, 6.6, 7.7, 9.7, 8.1, 9.0, 6.4, 3.2}
	z := startZustand(m, sp.Brett, o, len(sp.Spieler))
	var zuege []SpielZug
	ts := time.Date(2027, 3, 5, 19, 30, 0, 0, time.Local)
	for _, d := range schuesse {
		if z.Dran < 0 {
			break
		}
		ring, dec := int(d), d
		lane := sp.Spieler[z.Dran].LaneNo
		wert := SchussWert(o.Wert, ring, dec)
		e := spielZug(m, sp.Brett, o, &z, wert, 0)
		nr := e.Spieler
		raw, _ := json.Marshal(e)
		zuege = append(zuege, SpielZug{Seq: len(zuege) + 1, Art: "schuss", SpielerNr: &nr, LaneNo: lane, Ring: &ring, Decimal: &dec,
			Wert: wert, Gewertet: true, Ergebnis: raw, Ts: ts})
		ts = ts.Add(40 * time.Second)
	}
	sp.Zustand, _ = json.Marshal(z)
	b, _ := json.Marshal(SpielAnzeige{Spiel: sp, Zuege: zuege})
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRingkampf(t *testing.T) {
	m := ringkampf{}
	o := normalisiereOptionen(m, SpielOptionen{Scheibe: "ring"})
	if o.Vorrat != 3 || o.MinWert != 1 || o.Runden != 10 || o.Wert != "ring" {
		t.Fatalf("Standard: %+v", o)
	}
	// 2 Spieler, je Wert 2 Stück; zählt ab 3; 3 Runden
	o.Vorrat, o.MinWert, o.Runden = 2, 3, 3
	brett := m.Brett(o)
	z := startZustand(m, brett, o, 2)
	if len(z.Vorrat) != 11 || z.Vorrat[10] != 2 || z.Vorrat[3] != 2 || z.Vorrat[2] != 0 || z.Runde != 1 {
		t.Fatalf("Start: %+v", z)
	}
	// A 9, B 9, A 9 (vergriffen → 0), B 2 (zählt nicht), A 10, B 0
	var erg []ZugErgebnis
	for _, w := range []int{9, 9, 9, 2, 10} {
		erg = append(erg, spielZug(m, brett, o, &z, w, 0))
	}
	if z.Pos[0] != 19 || z.Pos[1] != 9 || z.Vorrat[9] != 0 || z.Vorrat[10] != 1 {
		t.Fatalf("Punkte/Vorrat: %+v", z)
	}
	if erg[2].Genommen != 0 || !strings.Contains(erg[2].Text, "keine 9") || !strings.Contains(erg[3].Text, "erst ab 3") {
		t.Errorf("Texte: %q / %q", erg[2].Text, erg[3].Text)
	}
	if z.Ende || z.Dran != 1 || z.Runde != 3 {
		t.Fatalf("vor letztem Schuss: %+v", z)
	}
	spielZug(m, brett, o, &z, 0, 0)
	if !z.Ende || z.Platz[0] != 1 || z.Platz[1] != 2 {
		t.Fatalf("Ende nach 3 Runden: %+v", z)
	}

	// Gleichstand: gleiche Summe, mehr geholte Werte gewinnt (A 10, B 4+6)
	o2 := normalisiereOptionen(m, SpielOptionen{Scheibe: "ring"})
	o2.Runden = 2
	b2 := m.Brett(o2)
	z2 := startZustand(m, b2, o2, 2)
	for _, w := range []int{10, 4, 0, 6} {
		spielZug(m, b2, o2, &z2, w, 0)
	}
	if !z2.Ende || z2.Platz[1] != 1 || z2.Platz[0] != 2 {
		t.Fatalf("Gleichstand nach Anzahl: %+v", z2)
	}

	// Vorrat leer → Spiel vorbei; Spielscheibe: Werte 1..6
	o3 := normalisiereOptionen(m, SpielOptionen{Scheibe: "spiel", MinWert: 6})
	o3.Vorrat = 2
	b3 := m.Brett(o3)
	z3 := startZustand(m, b3, o3, 2)
	if len(z3.Vorrat) != 7 || z3.Vorrat[6] != 2 {
		t.Fatalf("Spielscheibe: %+v", z3)
	}
	spielZug(m, b3, o3, &z3, 6, 0)
	e := spielZug(m, b3, o3, &z3, 6, 0)
	if !z3.Ende || !strings.Contains(e.Text, "alle Werte vergeben") {
		t.Fatalf("Vorrat leer: %+v %q", z3, e.Text)
	}
	// Zehntel: höchster Wert 9, minwert über Maximum wird begrenzt
	o4 := normalisiereOptionen(m, SpielOptionen{Wert: "zehntel", MinWert: 10, Scheibe: "ring"})
	if b := ringkampfBrettLesen(m.Brett(o4)); b.Max != 9 || b.Min != 9 {
		t.Fatalf("Zehntel: %+v", b)
	}

	// Nachspielen mit Pause: B pausiert, A schießt weiter bis zu seinen Runden
	o5 := normalisiereOptionen(m, SpielOptionen{Scheibe: "ring"})
	o5.Runden = 2
	b5 := m.Brett(o5)
	ev := []spielEreignis{{Art: "schuss", Wert: 5}, {Art: "pause", Spieler: 1}, {Art: "schuss", Wert: 7}}
	z5, _ := spielNachspielen(m, b5, o5, 2, ev)
	if z5.Ende || z5.Dran != -1 || z5.Pos[0] != 12 {
		t.Fatalf("Pause: %+v", z5)
	}
	z5, _ = spielNachspielen(m, b5, o5, 2, append(ev, spielEreignis{Art: "weiter", Spieler: 1},
		spielEreignis{Art: "schuss", Wert: 8}, spielEreignis{Art: "schuss", Wert: 3}))
	if !z5.Ende || z5.Pos[1] != 11 || z5.Platz[0] != 1 {
		t.Fatalf("nach Pause: %+v", z5)
	}
}

// TestRingkampfDokuDump: Ringkampf-Spiel mit erfundenen Spielern für die
// Doku-Bilder (RING_DUMP=Datei).
func TestRingkampfDokuDump(t *testing.T) {
	p := os.Getenv("RING_DUMP")
	if p == "" {
		t.Skip()
	}
	m := ringkampf{}
	o := normalisiereOptionen(m, SpielOptionen{Vorrat: 4, MinWert: 3, Runden: 6})
	sp := Spiel{ID: "doku-ring", Typ: "ringkampf", TypName: "Ringkampf", Name: "Ringkampf am Vereinsabend",
		Optionen: o, Brett: m.Brett(o), Status: "laeuft", AktiveStaende: []int{1, 2},
		Spieler: []SpielSpieler{
			{Nr: 0, Name: "Lena Moser", LaneNo: 1, Scheibe: "LG", Farbe: spielFarben[0]},
			{Nr: 1, Name: "Georg Brandl", LaneNo: 2, Scheibe: "LG", Farbe: spielFarben[1]},
			{Nr: 2, Name: "Anna Huber", LaneNo: 2, Scheibe: "LG", Farbe: spielFarben[2]},
			{Nr: 3, Name: "Xaver Thaler", LaneNo: 1, Scheibe: "LG", Farbe: spielFarben[3]},
		}}
	schuesse := []float64{9.4, 10.2, 9.1, 8.3, 10.1, 9.6, 7.9, 10.5, 8.8, 9.2, 2.6, 8.7, 10.3, 7.1, 9.0, 6.4, 8.2}
	z := startZustand(m, sp.Brett, o, len(sp.Spieler))
	var zuege []SpielZug
	ts := time.Date(2027, 3, 5, 19, 30, 0, 0, time.Local)
	for _, d := range schuesse {
		if z.Dran < 0 {
			break
		}
		ring, dec := int(d), d
		lane := sp.Spieler[z.Dran].LaneNo
		wert := SchussWert(o.Wert, ring, dec)
		e := spielZug(m, sp.Brett, o, &z, wert, 0)
		nr := e.Spieler
		raw, _ := json.Marshal(e)
		zuege = append(zuege, SpielZug{Seq: len(zuege) + 1, Art: "schuss", SpielerNr: &nr, LaneNo: lane, Ring: &ring, Decimal: &dec,
			Wert: wert, Gewertet: true, Ergebnis: raw, Ts: ts})
		ts = ts.Add(40 * time.Second)
	}
	sp.Zustand, _ = json.Marshal(z)
	b, _ := json.Marshal(SpielAnzeige{Spiel: sp, Zuege: zuege})
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Alte Ringkampf-Spiele (Brett mit "faktor") rechnen weiter mit
// Faktor × Spieleranzahl, neue mit der direkten Anzahl.
func TestRingkampfAltesBrett(t *testing.T) {
	m := ringkampf{}
	o := normalisiereOptionen(m, SpielOptionen{Scheibe: "ring"})
	z := startZustand(m, json.RawMessage(`{"max":6,"min":2,"faktor":2}`), o, 3)
	if z.Vorrat[6] != 6 || z.Vorrat[1] != 0 {
		t.Fatalf("altes Brett: %v", z.Vorrat)
	}
	z = startZustand(m, m.Brett(o), o, 3)
	if z.Vorrat[10] != 3 {
		t.Fatalf("neues Brett: %v", z.Vorrat)
	}
	if b := ringkampfBrettLesen(m.Brett(normalisiereOptionen(m, SpielOptionen{Vorrat: 25}))); b.Anzahl != 3 {
		t.Fatalf("Grenze: %+v", b)
	}
}

func TestTauziehen(t *testing.T) {
	m := tauziehen{}
	o := normalisiereOptionen(m, SpielOptionen{Scheibe: "ring"})
	if o.Markierung != 15 || o.Runden != 15 {
		t.Fatalf("Standard: %+v", o)
	}
	// Rot: 0, 2, 4 – Blau: 1, 3 (eine Mannschaft kleiner)
	o.Teams = []int{0, 1, 0, 1, 0}
	o.Runden = 2
	brett := m.Brett(o)
	z := startZustand(m, brett, o, 5)
	if z.Dran != 0 {
		t.Fatalf("Start: Rot zuerst, %+v", z)
	}
	var folge []int
	for k := 0; k < 12 && !z.Ende; k++ {
		folge = append(folge, z.Dran)
		spielZug(m, brett, o, &z, 1, 0) // Seil bleibt klein
	}
	// Runde 1: R0 B1 R2 B3 R4 B1, Runde 2: R0 B3 R2 B1 R4 B3
	want := []int{0, 1, 2, 3, 4, 1, 0, 3, 2, 1, 4, 3}
	if fmt.Sprint(folge) != fmt.Sprint(want) {
		t.Fatalf("Reihenfolge %v, erwartet %v", folge, want)
	}
	if !z.Ende || z.Seil != 0 || z.Platz[0] != 1 || z.Platz[1] != 1 {
		t.Fatalf("Ende nach 2 Runden unentschieden: %+v", z)
	}

	// Markierung erreicht: Blau zieht 10+10, Rot 2 → Seil +18 ≥ 15
	o2 := normalisiereOptionen(m, SpielOptionen{})
	o2.Teams = []int{0, 1}
	b2 := m.Brett(o2)
	z2 := startZustand(m, b2, o2, 2)
	spielZug(m, b2, o2, &z2, 2, 0)
	e := spielZug(m, b2, o2, &z2, 10, 0)
	if z2.Ende || z2.Seil != 8 || e.Seil == nil || *e.Seil != 8 {
		t.Fatalf("Seil: %+v", z2)
	}
	spielZug(m, b2, o2, &z2, 1, 0)
	e = spielZug(m, b2, o2, &z2, 10, 0)
	if !z2.Ende || z2.Seil != 17 || z2.Platz[1] != 1 || z2.Platz[0] != 2 || !strings.Contains(e.Text, "Blau gewinnt") {
		t.Fatalf("Markierung: %+v %q", z2, e.Text)
	}
	// Rot erreicht die Markierung zuerst – Blau hat noch einen Schuss und zieht zurück
	z5 := startZustand(m, b2, o2, 2)
	for _, w := range []int{10, 1, 10} { // Seil -10, -9, -19
		e = spielZug(m, b2, o2, &z5, w, 0)
	}
	if z5.Ende || z5.Seil != -19 || !strings.Contains(e.Text, "Blau hat noch einen Schuss") {
		t.Fatalf("Markierung vor Gleichstand: %+v %q", z5, e.Text)
	}
	spielZug(m, b2, o2, &z5, 9, 0) // -10: wieder unter der Markierung
	if z5.Ende || z5.Seil != -10 {
		t.Fatalf("Blau zieht zurück: %+v", z5)
	}
	spielZug(m, b2, o2, &z5, 6, 0) // -16
	e = spielZug(m, b2, o2, &z5, 0, 0)
	if !z5.Ende || z5.Platz[0] != 1 || !strings.Contains(e.Text, "Rot gewinnt") {
		t.Fatalf("Rot gewinnt nach Blaus Schuss: %+v %q", z5, e.Text)
	}

	// Pause: Rot 0 pausiert → Rot 2 schießt für die Mannschaft; Jetzt werten nach Seil
	o3 := normalisiereOptionen(m, SpielOptionen{})
	o3.Teams = []int{0, 1, 0, 1}
	b3 := m.Brett(o3)
	ev := []spielEreignis{{Art: "pause", Spieler: 0}, {Art: "schuss", Wert: 9}, {Art: "schuss", Wert: 3}, {Art: "schuss", Wert: 7}}
	z3, erg := spielNachspielen(m, b3, o3, 4, ev)
	if erg[0].Spieler != 2 || erg[2].Spieler != 2 || z3.Seil != -13 || z3.Dran != 3 {
		t.Fatalf("Pause: %+v %+v", z3, erg)
	}
	z3, _ = spielNachspielen(m, b3, o3, 4, append(ev, spielEreignis{Art: "ende"}))
	if !z3.Ende || z3.Platz[0] != 1 || z3.Platz[2] != 1 || z3.Platz[1] != 2 {
		t.Fatalf("Jetzt werten: %+v", z3)
	}
	// Alle Roten pausiert → niemand dran
	z4, _ := spielNachspielen(m, b3, o3, 4, []spielEreignis{{Art: "pause", Spieler: 0}, {Art: "pause", Spieler: 2}})
	if z4.Dran != -1 || z4.Ende {
		t.Fatalf("alle Roten pausiert: %+v", z4)
	}
}

func TestTauziehenEingabe(t *testing.T) {
	e := spielEingabe{Typ: "tauziehen"}
	for i, tm := range []int{0, 0} {
		e.Spieler = append(e.Spieler, spielEingabeSpieler{fmt.Sprint("s", i), 1, "LG", tm})
	}
	if _, err := e.pruefen(); err == nil || !strings.Contains(err.Error(), "Blau") {
		t.Fatalf("Blau leer: %v", err)
	}
	e.Spieler[1].Team = 1
	if _, err := e.pruefen(); err != nil || fmt.Sprint(e.Optionen.Teams) != "[0 1]" {
		t.Fatalf("ok: %v %v", err, e.Optionen.Teams)
	}
}

// TestTauziehenDokuDump: Tauziehen 3 gegen 2 mit erfundenen Spielern für
// die Doku-Bilder (TAU_DUMP=Datei).
func TestTauziehenDokuDump(t *testing.T) {
	p := os.Getenv("TAU_DUMP")
	if p == "" {
		t.Skip()
	}
	m := tauziehen{}
	o := normalisiereOptionen(m, SpielOptionen{Wert: "zehntel"})
	o.Teams = []int{0, 1, 0, 1, 0}
	sp := Spiel{ID: "doku-tau", Typ: "tauziehen", TypName: "Mannschafts-Tauziehen", Name: "Tauziehen Jugend gegen Senioren",
		Optionen: o, Brett: m.Brett(o), Status: "laeuft", AktiveStaende: []int{1, 2},
		Spieler: []SpielSpieler{
			{Nr: 0, Name: "Lena Moser", LaneNo: 1, Scheibe: "LG", Farbe: spielTeamFarben[0][0]},
			{Nr: 1, Name: "Georg Brandl", LaneNo: 2, Scheibe: "LG", Farbe: spielTeamFarben[1][0]},
			{Nr: 2, Name: "Anna Huber", LaneNo: 1, Scheibe: "LG", Farbe: spielTeamFarben[0][1]},
			{Nr: 3, Name: "Xaver Thaler", LaneNo: 2, Scheibe: "LG", Farbe: spielTeamFarben[1][1]},
			{Nr: 4, Name: "Rosi Wimmer", LaneNo: 1, Scheibe: "LG", Farbe: spielTeamFarben[0][2]},
		}}
	schuesse := []float64{9.4, 10.2, 9.1, 8.3, 10.1, 9.6, 7.9, 10.5, 8.8, 9.2, 6.6, 8.7, 10.3, 7.1}
	z := startZustand(m, sp.Brett, o, len(sp.Spieler))
	var zuege []SpielZug
	ts := time.Date(2027, 3, 5, 19, 30, 0, 0, time.Local)
	for _, d := range schuesse {
		if z.Dran < 0 {
			break
		}
		ring, dec := int(d), d
		lane := sp.Spieler[z.Dran].LaneNo
		wert := SchussWert(o.Wert, ring, dec)
		e := spielZug(m, sp.Brett, o, &z, wert, 0)
		nr := e.Spieler
		raw, _ := json.Marshal(e)
		zuege = append(zuege, SpielZug{Seq: len(zuege) + 1, Art: "schuss", SpielerNr: &nr, LaneNo: lane, Ring: &ring, Decimal: &dec,
			Wert: wert, Gewertet: true, Ergebnis: raw, Ts: ts})
		ts = ts.Add(40 * time.Second)
	}
	sp.Zustand, _ = json.Marshal(z)
	b, _ := json.Marshal(SpielAnzeige{Spiel: sp, Zuege: zuege})
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTurmbau(t *testing.T) {
	m := turmbau{}
	o := normalisiereOptionen(m, SpielOptionen{})
	if o.Hoehe != 10 || o.MinWert != 3 || o.Runden != 40 || o.Scheibe != "spiel" {
		t.Fatalf("Standard: %+v", o)
	}
	b := turmBrettLesen(m.Brett(o))
	if b.Hoehe != 10 || len(b.Reihen) != 10 || b.Max != 6 || b.Min != 3 {
		t.Fatalf("Brett: %+v", b)
	}
	for _, r := range b.Reihen {
		for _, v := range r {
			if len(r) != 5 || v < 3 || v > 6 {
				t.Fatalf("Steinwert: %v", r)
			}
		}
	}
	// festes Brett: 2 Reihen
	o.Teams, o.Runden = []int{0, 1}, 10
	brett := json.RawMessage(`{"hoehe":2,"min":3,"max":6,"reihen":[[3,4,4,5,6],[6,6,6,6,6]]}`)
	z := startZustand(m, brett, o, 2)
	zug := func(w int) ZugErgebnis { return spielZug(m, brett, o, &z, w, 0) }
	e := zug(4) // Rot: 4
	if e.Stein == nil || fmt.Sprint(e.Stein) != "[0 0 1]" || z.Pos[0] != 1 || !strings.Contains(e.Text, "3 · 4 · 5 · 6") {
		t.Fatalf("erster Stein: %+v %q", e, e.Text)
	}
	e = zug(2) // Blau: passt nicht
	if e.Stein != nil || !strings.Contains(e.Text, "passt nicht") {
		t.Fatalf("passt nicht: %q", e.Text)
	}
	// Rot nicht 6 in Reihe 2, solange Reihe 1 offen: 6 passt in Reihe 1 (einmal)
	for _, w := range []int{4, 0, 3, 0, 5, 0} {
		zug(w)
	}
	if z.Reihe[0] != 0 || turmSteine(&z, 0) != 4 {
		t.Fatalf("Reihe 1 noch offen: %+v", z)
	}
	e = zug(6) // Rot: Reihe 1 voll
	if z.Reihe[0] != 1 || !strings.Contains(e.Text, "Reihe 1 fertig") {
		t.Fatalf("Reihe fertig: %+v %q", z, e.Text)
	}
	for _, w := range []int{0, 6, 0, 6, 0, 6, 0, 6, 0} {
		zug(w)
	}
	e = zug(6) // Rot: Turm fertig – Blau hat noch einen Schuss
	if z.Ende || !strings.Contains(e.Text, "Blau hat noch einen Schuss") {
		t.Fatalf("Ausgleichsschuss: %+v %q", z, e.Text)
	}
	if z.Dran != 1 {
		t.Fatalf("Blau dran: %d", z.Dran)
	}
	e = zug(0)
	if !z.Ende || z.Platz[0] != 1 || z.Platz[1] != 2 || !strings.Contains(e.Text, "Rot gewinnt") {
		t.Fatalf("Rot gewinnt: %+v %q", z, e.Text)
	}

	// Runden vorbei: mehr Steine gewinnt; Jetzt werten ebenso
	o2 := o
	o2.Runden = 1
	z2, _ := spielNachspielen(m, brett, o2, 2, schussFolge(0, 3))
	if !z2.Ende || z2.Platz[1] != 1 || z2.Platz[0] != 2 {
		t.Fatalf("nach Runden: %+v", z2)
	}
	z3, _ := spielNachspielen(m, brett, o, 2, append(schussFolge(3, 0), spielEreignis{Art: "ende"}))
	if !z3.Ende || z3.Platz[0] != 1 || z3.Platz[1] != 2 {
		t.Fatalf("Jetzt werten: %+v", z3)
	}
	if s := turmZusatz(brett, &z3); s != "Rot Reihe 1/2: 4 · 4 · 5 · 6 | Blau Reihe 1/2: 3 · 4 · 4 · 5 · 6" {
		t.Fatalf("Zusatz: %q", s)
	}
}

// TestTurmbauDokuDump: Turmbau 2 gegen 2 mit erfundenen Spielern für die
// Doku-Bilder (TURM_DUMP=Datei).
func TestTurmbauDokuDump(t *testing.T) {
	p := os.Getenv("TURM_DUMP")
	if p == "" {
		t.Skip()
	}
	m := turmbau{}
	o := normalisiereOptionen(m, SpielOptionen{Hoehe: 6})
	o.Teams = []int{0, 1, 0, 1}
	brett := json.RawMessage(`{"hoehe":6,"min":3,"max":6,"reihen":[[5,3,6,4,4],[6,3,5,5,4],[4,6,6,3,5],[3,5,4,6,6],[5,4,3,6,5],[6,6,4,3,5]]}`)
	sp := Spiel{ID: "doku-turm", Typ: "turmbau", TypName: "Turmbau", Name: "Turmbau beim Burgfest",
		Optionen: o, Brett: brett, Status: "laeuft", AktiveStaende: []int{1, 2},
		Spieler: []SpielSpieler{
			{Nr: 0, Name: "Lena Moser", LaneNo: 1, Scheibe: "LG", Farbe: spielTeamFarben[0][0]},
			{Nr: 1, Name: "Georg Brandl", LaneNo: 2, Scheibe: "LG", Farbe: spielTeamFarben[1][0]},
			{Nr: 2, Name: "Anna Huber", LaneNo: 1, Scheibe: "LG", Farbe: spielTeamFarben[0][1]},
			{Nr: 3, Name: "Xaver Thaler", LaneNo: 2, Scheibe: "LG", Farbe: spielTeamFarben[1][1]},
		}}
	schuesse := []float64{5.4, 6.2, 3.1, 3.3, 6.1, 5.6, 4.9, 4.5, 4.8, 2.2, 6.6, 6.7, 3.3, 4.1, 5.0, 4.4,
		5.2, 6.3, 4.6, 3.1, 6.1, 5.5, 6.4, 1.2, 3.3, 6.6, 5.1, 4.9}
	z := startZustand(m, sp.Brett, o, len(sp.Spieler))
	var zuege []SpielZug
	ts := time.Date(2027, 3, 5, 19, 30, 0, 0, time.Local)
	for _, d := range schuesse {
		if z.Dran < 0 {
			break
		}
		ring, dec := int(d), d
		lane := sp.Spieler[z.Dran].LaneNo
		wert := SchussWert(o.Wert, ring, dec)
		e := spielZug(m, sp.Brett, o, &z, wert, 0)
		nr := e.Spieler
		raw, _ := json.Marshal(e)
		zuege = append(zuege, SpielZug{Seq: len(zuege) + 1, Art: "schuss", SpielerNr: &nr, LaneNo: lane, Ring: &ring, Decimal: &dec,
			Wert: wert, Gewertet: true, Ergebnis: raw, Ts: ts})
		ts = ts.Add(40 * time.Second)
	}
	sp.Zustand, _ = json.Marshal(z)
	b, _ := json.Marshal(SpielAnzeige{Spiel: sp, Zuege: zuege})
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}
