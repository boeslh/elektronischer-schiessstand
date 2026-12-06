// ============================================================================
// spiel_turmbau.go – Turmbau: Rot und Blau bauen je einen Burgturm.
//
// Regeln (vom Nutzer festgelegt, 2026-12-06):
//   - Ein Turm hat "hoehe" Reihen (5..10, Standard 10) zu je 5 Steinen.
//     Jeder Stein trägt einen zufälligen Wert zwischen "minwert" (Standard
//     3) und dem Höchstwert der Scheibe (Spielscheibe 6, Ganzring 10,
//     Zehntelstelle 9); doppelte Werte sind erlaubt. Beide Türme sind gleich
//     (die Werte stehen im Spielbrett).
//   - Reihenfolge wie beim Tauziehen (spiel_mannschaft.go): abwechselnd
//     Rot/Blau, die kleinere Mannschaft schießt reihum öfter.
//   - Ein Schuss setzt einen Stein der aktuellen Reihe mit genau diesem Wert
//     (egal welches Mannschaftsmitglied). Die nächste Reihe beginnt erst,
//     wenn alle Steine der aktuellen Reihe gesetzt sind.
//   - Wer den Turm zuerst fertig hat, gewinnt – gewertet wird erst, wenn
//     beide Mannschaften gleich oft geschossen haben; werden beide im selben
//     Paar fertig: unentschieden.
//   - Option "runden" (10..99, Standard 40): danach entscheidet die Zahl der
//     Steine (gleich viele = unentschieden). "Jetzt werten" ebenso.
//   - Pos = vom Spieler gesetzte Steine.
//
// ============================================================================
package main

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
)

const turmBreite = 5

type turmBrett struct {
	Hoehe  int     `json:"hoehe"`
	Min    int     `json:"min"`
	Max    int     `json:"max"`
	Reihen [][]int `json:"reihen"` // von unten nach oben, je 5 Werte
}

type turmbau struct{}

func init() { registriereSpiel(turmbau{}) }

func (turmbau) Info() SpielTypInfo {
	wert := spielOptionWert
	wert.Label = "Schusswert"
	return SpielTypInfo{
		Key:  "turmbau",
		Name: "Turmbau",
		Icon: "🏰",
		Beschreibung: "Mannschaft Rot gegen Blau: jede baut einen Burgturm aus Reihen zu je 5 Steinen mit zufälligen " +
			"Werten (beide Türme gleich). Ein Schuss setzt einen Stein der aktuellen Reihe mit genau diesem Wert; " +
			"die nächste Reihe beginnt erst, wenn die aktuelle voll ist. Wer zuerst fertig ist, gewinnt.",
		Optionen: []SpielOptionDef{
			spielOptionScheibe,
			wert,
			{Key: "hoehe", Label: "Höhe des Turms (Reihen)", Typ: "zahl", Standard: "10", Min: 5, Max: 10,
				Hilfe: "Jede Reihe hat 5 Steine."},
			{Key: "minwert", Label: "Kleinster Steinwert", Typ: "zahl", Standard: "3", Min: 1, Max: 10,
				Hilfe: "Die Steine bekommen zufällige Werte von diesem Wert bis zum Höchstwert (Spielscheibe 6, Ganzring 10, Zehntelstelle 9)."},
			{Key: "runden", Label: "Höchstens Runden", Typ: "zahl", Standard: "40", Min: 10, Max: 99,
				Hilfe: "Ist bis dahin kein Turm fertig, gewinnt die Mannschaft mit den meisten Steinen."},
		},
	}
}

func (turmbau) Mannschaften() []string { return mannschaftNamen }
func (turmbau) MinSpieler() int        { return 2 }

// Brett: zufällige Steinwerte, für beide Türme gleich.
func (turmbau) Brett(o SpielOptionen) json.RawMessage {
	b := turmBrett{Hoehe: o.Hoehe, Min: o.MinWert, Max: ringkampfMax(o)}
	if b.Hoehe < 5 || b.Hoehe > 10 {
		b.Hoehe = 10
	}
	b.Min = max(1, min(b.Min, b.Max))
	for r := 0; r < b.Hoehe; r++ {
		reihe := make([]int, turmBreite)
		for k := range reihe {
			reihe[k] = b.Min + rand.IntN(b.Max-b.Min+1)
		}
		b.Reihen = append(b.Reihen, reihe)
	}
	raw, _ := json.Marshal(b)
	return raw
}

func turmBrettLesen(raw json.RawMessage) turmBrett {
	var b turmBrett
	_ = json.Unmarshal(raw, &b)
	if b.Hoehe <= 0 || b.Hoehe > len(b.Reihen) {
		b.Hoehe = len(b.Reihen)
	}
	return b
}

func (turmbau) StartZustand(raw json.RawMessage, o SpielOptionen, z *SpielZustand) {
	z.Reihe = make([]int, len(mannschaftNamen))
	z.Belegt = make([][]bool, len(mannschaftNamen))
	for t := range z.Belegt {
		z.Belegt[t] = make([]bool, turmBreite)
	}
	mannschaftStart(o, z)
}

func (turmbau) Naechster(raw json.RawMessage, o SpielOptionen, z *SpielZustand) int {
	return mannschaftNaechster(o, z)
}

func (turmbau) Bewege(raw json.RawMessage, o SpielOptionen, pos []int, fertig []bool, sp, wert int) ZugErgebnis {
	return ZugErgebnis{Von: pos[sp], Nach: pos[sp], Pfad: []Schritt{}, Text: fmt.Sprintf("%d", wert)}
}

// turmSteine: gesetzte Steine einer Mannschaft.
func turmSteine(z *SpielZustand, t int) int {
	if t >= len(z.Reihe) {
		return 0
	}
	n := z.Reihe[t] * turmBreite
	for _, b := range z.Belegt[t] {
		if b {
			n++
		}
	}
	return n
}

// turmOffen: noch fehlende Werte der aktuellen Reihe (z.B. "10 · 8 · 7").
func turmOffen(b turmBrett, z *SpielZustand, t int) string {
	if t >= len(z.Reihe) || z.Reihe[t] >= b.Hoehe {
		return ""
	}
	var w []string
	for k, v := range b.Reihen[z.Reihe[t]] {
		if !z.Belegt[t][k] {
			w = append(w, fmt.Sprint(v))
		}
	}
	return strings.Join(w, " · ")
}

func turmFertig(b turmBrett, z *SpielZustand, t int) bool {
	return t < len(z.Reihe) && z.Reihe[t] >= b.Hoehe
}

func (turmbau) ZugMitZustand(raw json.RawMessage, o SpielOptionen, z *SpielZustand, sp, wert int) ZugErgebnis {
	b := turmBrettLesen(raw)
	t := mannschaftZug(o, z, sp)
	von := z.Pos[sp]
	e := ZugErgebnis{Von: von, Nach: von, Pfad: []Schritt{}}
	if turmFertig(b, z, t) || len(z.Belegt) <= t {
		e.Text = "Turm schon fertig"
		return e
	}
	r := z.Reihe[t]
	platz := -1
	for k, v := range b.Reihen[r] {
		if v == wert && !z.Belegt[t][k] {
			platz = k
			break
		}
	}
	if platz < 0 {
		e.Text = fmt.Sprintf("%d passt nicht – Reihe %d braucht %s", wert, r+1, turmOffen(b, z, t))
		return e
	}
	z.Belegt[t][platz] = true
	e.Stein = []int{t, r, platz}
	e.Nach = von + 1
	e.Text = fmt.Sprintf("%s setzt eine %d", mannschaftNamen[t], wert)
	voll := true
	for _, x := range z.Belegt[t] {
		voll = voll && x
	}
	switch {
	case !voll:
		e.Text += fmt.Sprintf(" – Reihe %d braucht noch %s", r+1, turmOffen(b, z, t))
	case r+1 >= b.Hoehe:
		z.Reihe[t] = b.Hoehe
		e.Text += " – der Turm ist fertig!"
	default:
		z.Reihe[t] = r + 1
		z.Belegt[t] = make([]bool, turmBreite)
		e.Text += fmt.Sprintf(" – Reihe %d fertig, weiter mit %s", r+1, turmOffen(b, z, t))
	}
	return e
}

// turmPlaetzeNachSteinen: mehr Steine gewinnt, gleich viele = unentschieden.
func turmSiegerNachSteinen(z *SpielZustand) int {
	a, c := turmSteine(z, 0), turmSteine(z, 1)
	switch {
	case a > c:
		return 0
	case c > a:
		return 1
	}
	return -1
}

// NachZug: Turm fertig (erst bei gleich vielen Schüssen) oder Runden vorbei?
func (turmbau) NachZug(raw json.RawMessage, o SpielOptionen, z *SpielZustand, sp int, e *ZugErgebnis) bool {
	b := turmBrettLesen(raw)
	f0, f1 := turmFertig(b, z, 0), turmFertig(b, z, 1)
	if (f0 || f1) && !mannschaftGleich(z) {
		andere := 0
		if z.TeamZuege[1] < z.TeamZuege[0] {
			andere = 1
		}
		e.Text += fmt.Sprintf(" – %s hat noch einen Schuss", mannschaftNamen[andere])
		return false
	}
	switch {
	case f0 && f1:
		mannschaftPlaetze(o, z, -1)
		e.Text += " – beide Türme im selben Zug fertig: unentschieden!"
		return true
	case f0 || f1:
		s := 0
		if f1 {
			s = 1
		}
		mannschaftPlaetze(o, z, s)
		e.Ziel, e.Platz = true, 1
		e.Text += fmt.Sprintf(" – Mannschaft %s gewinnt!", mannschaftNamen[s])
		return true
	}
	if mannschaftRundenVorbei(o, z) {
		s := turmSiegerNachSteinen(z)
		mannschaftPlaetze(o, z, s)
		z.Runde = o.Runden
		if s < 0 {
			e.Text += " – alle Runden geschossen, gleich viele Steine: unentschieden!"
		} else {
			e.Text += fmt.Sprintf(" – alle Runden geschossen: Mannschaft %s hat mehr Steine und gewinnt!", mannschaftNamen[s])
		}
		return true
	}
	return false
}

// Werten ("Jetzt werten"): nach Zahl der Steine.
func (turmbau) Werten(raw json.RawMessage, o SpielOptionen, z *SpielZustand) {
	mannschaftPlaetze(o, z, turmSiegerNachSteinen(z))
}

// turmZusatz: Stand der Türme für Stand-PC und App, z.B.
// "Rot Reihe 3/10: 10 · 8 · 7 | Blau Reihe 2/10: 9".
func turmZusatz(raw json.RawMessage, z *SpielZustand) string {
	b := turmBrettLesen(raw)
	var t []string
	for k, n := range mannschaftNamen {
		if turmFertig(b, z, k) {
			t = append(t, n+" fertig")
			continue
		}
		if k < len(z.Reihe) {
			t = append(t, fmt.Sprintf("%s Reihe %d/%d: %s", n, z.Reihe[k]+1, b.Hoehe, turmOffen(b, z, k)))
		}
	}
	return strings.Join(t, " | ")
}
