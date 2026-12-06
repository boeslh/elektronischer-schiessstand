// ============================================================================
// spiel_fuchsjagd.go – Fuchsjagd: ein Pfad mit 100 Feldern durch den Wald.
// Der erste Spieler der Zugreihenfolge ist der Fuchs, alle anderen sind
// Jäger.
//
// Regeln (vom Nutzer festgelegt):
//   - Der Fuchs startet mit Vorsprung (Option "vorsprung", 1..20, Standard
//     10 Felder) und schießt als Erster.
//   - Holt ein Jäger den Fuchs ein (erreicht sein Feld), ist der Fuchs
//     gefangen: der Jäger hat gewonnen. Ein Jäger, der weiter ziehen könnte,
//     bleibt auf dem Feld des Fuchses stehen.
//   - Erreicht der Fuchs das Ziel (Feld 100, erreichen genügt), bevor er
//     eingeholt wird, hat er gewonnen.
//   - Endet ein Jäger auf dem Feld eines anderen Jägers, bleibt er auf dem
//     nächsten freien Feld davor stehen (Vorbeiziehen ist erlaubt; am Start
//     dürfen beliebig viele stehen). Korrigiert 2026-12-06 nach Nutzerhinweis:
//     Jäger auf 4 und 6, Wurf 6 → Feld 5 (nicht 3).
//   - Plätze: Sieger 1., die übrigen Jäger nach Position, ein gefangener
//     Fuchs zuletzt.
//   - Rückwärtszug (Option): auch rückwärts gilt das nächste freie Feld
//     (in Richtung Ausgangsfeld); kommt der Fuchs rückwärts auf das Feld eines Jägers, ist
//     er gefangen.
//
// ============================================================================
package main

import (
	"encoding/json"
	"fmt"
	"sort"
)

const fuchsFelder = 100

type fuchsBrett struct {
	Felder    int `json:"felder"`
	Vorsprung int `json:"vorsprung"`
}

type fuchsjagd struct{}

func init() { registriereSpiel(fuchsjagd{}) }

func (fuchsjagd) Info() SpielTypInfo {
	return SpielTypInfo{
		Key:  "fuchsjagd",
		Name: "Fuchsjagd",
		Icon: "🦊",
		Beschreibung: "Ein Pfad mit 100 Feldern durch den Wald. Der erste Spieler ist der Fuchs und startet mit " +
			"Vorsprung, alle anderen jagen ihn. Holt ein Jäger den Fuchs ein, hat er gewonnen – erreicht der " +
			"Fuchs vorher das Ziel, gewinnt der Fuchs. Ist das Zielfeld von einem Jäger besetzt, bleibt der Jäger auf dem freien Feld davor stehen.",
		Optionen: []SpielOptionDef{
			spielOptionScheibe,
			spielOptionWert,
			spielOptionRueck,
			{Key: "vorsprung", Label: "Vorsprung des Fuchses", Typ: "zahl", Standard: "10", Min: 1, Max: 20,
				Hilfe: "Der Fuchs (erster Spieler der Zugreihenfolge) startet so viele Felder vor den Jägern."},
		},
	}
}

func (fuchsjagd) MinSpieler() int { return 2 }

func fuchsBrettLesen(raw json.RawMessage) fuchsBrett {
	var b fuchsBrett
	if err := json.Unmarshal(raw, &b); err != nil || b.Felder <= 0 {
		b.Felder = fuchsFelder
	}
	if b.Vorsprung <= 0 {
		b.Vorsprung = 10
	}
	return b
}

func (fuchsjagd) Brett(o SpielOptionen) json.RawMessage {
	v := o.Vorsprung
	if v < 1 || v > 20 {
		v = 10
	}
	raw, _ := json.Marshal(fuchsBrett{Felder: fuchsFelder, Vorsprung: v})
	return raw
}

func (fuchsjagd) StartPos(raw json.RawMessage, o SpielOptionen, pos []int) {
	if len(pos) > 0 {
		pos[0] = fuchsBrettLesen(raw).Vorsprung
	}
}

func (fuchsjagd) Bewege(raw json.RawMessage, o SpielOptionen, pos []int, fertig []bool, sp, wert int) ZugErgebnis {
	b := fuchsBrettLesen(raw)
	ziel := b.Felder
	von := pos[sp]
	e := ZugErgebnis{Von: von, Nach: von, Pfad: []Schritt{}}
	if wert == 0 {
		e.Text = "0 – kein Zug"
		return e
	}
	dir, n := 1, wert
	if wert < 0 {
		dir, n = -1, -wert
	}
	art := "lauf"
	if dir < 0 {
		art = "zurueck"
	}
	jaegerAuf := func(f int) int {
		for i := 1; i < len(pos); i++ {
			if i != sp && pos[i] == f && f > 0 {
				return i
			}
		}
		return -1
	}
	p := von
	notiz := ""
	for k := 0; k < n; k++ {
		q := p + dir
		if q < 0 || (sp == 0 && p >= ziel) {
			break
		}
		if sp == 0 {
			// Fuchs: rückwärts auf einen Jäger (auch am Start) = gefangen
			gefangen := false
			for i := 1; i < len(pos); i++ {
				gefangen = gefangen || pos[i] == q
			}
			if gefangen {
				p = q
				e.Pfad = append(e.Pfad, Schritt{p, art})
				e.Entscheidet = true
				break
			}
		} else {
			if q == pos[0] { // Fuchs eingeholt
				p = q
				e.Pfad = append(e.Pfad, Schritt{p, art})
				e.Entscheidet = true
				break
			}
		}
		p = q
		e.Pfad = append(e.Pfad, Schritt{p, art})
		if sp == 0 && p >= ziel {
			e.Entscheidet = true
		}
	}
	// Jäger: Zielfeld von einem anderen Jäger besetzt → nächstes freies Feld
	// davor (in Richtung Ausgangsfeld); vorbeiziehen ist erlaubt.
	if sp != 0 && !e.Entscheidet && p != von && jaegerAuf(p) >= 0 {
		besetzt := p
		for p != von && jaegerAuf(p) >= 0 {
			p -= dir
			e.Pfad = e.Pfad[:len(e.Pfad)-1]
		}
		notiz = fmt.Sprintf(" (Feld %d besetzt)", besetzt)
	}
	ort := fmt.Sprintf("Feld %d", p)
	switch {
	case p >= ziel:
		ort = "im Ziel"
	case p <= 0:
		ort = "Start"
	}
	if dir < 0 {
		e.Text = fmt.Sprintf("%d zurück → %s", n, ort)
	} else {
		e.Text = fmt.Sprintf("%d → %s", n, ort)
	}
	e.Text += notiz
	e.Nach = p
	return e
}

// NachZug: Fuchs gefangen oder entkommen?
func (fuchsjagd) NachZug(raw json.RawMessage, o SpielOptionen, z *SpielZustand, sp int, e *ZugErgebnis) bool {
	b := fuchsBrettLesen(raw)
	n := len(z.Pos)
	if n < 2 {
		return false
	}
	jaeger := make([]int, 0, n-1)
	for i := 1; i < n; i++ {
		jaeger = append(jaeger, i)
	}
	nachPos := func(l []int) {
		sort.SliceStable(l, func(a, c int) bool { return z.Pos[l[a]] > z.Pos[l[c]] })
	}
	if z.Pos[0] >= b.Felder {
		nachPos(jaeger)
		z.Platz[0] = 1
		for k, i := range jaeger {
			z.Platz[i] = k + 2
		}
		e.Ziel, e.Platz = true, 1
		e.Text += " – der Fuchs ist entkommen!"
		return true
	}
	faenger := -1
	if sp != 0 && z.Pos[sp] == z.Pos[0] {
		faenger = sp
	} else {
		for _, i := range jaeger {
			if z.Pos[i] == z.Pos[0] {
				faenger = i
			}
		}
	}
	if faenger < 0 {
		return false
	}
	rest := []int{}
	for _, i := range jaeger {
		if i != faenger {
			rest = append(rest, i)
		}
	}
	nachPos(rest)
	z.Platz[faenger] = 1
	for k, i := range rest {
		z.Platz[i] = k + 2
	}
	z.Platz[0] = n
	if faenger == sp {
		e.Platz = 1
		e.Text += " – Fuchs gefangen!"
	} else {
		e.Text += " – der Fuchs läuft dem Jäger in die Arme!"
	}
	return true
}
