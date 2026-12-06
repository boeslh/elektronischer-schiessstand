// ============================================================================
// spiel_schlammrennen.go – Schlammrennen: 100 Felder in Schlangenlinien vom
// Start (0) zum Ziel (100), 4 Schlammrutschen. Eine Rutsche verbindet zwei
// Felder; wer auf einem ihrer Enden landet, rutscht zum anderen Ende – je
// nach Ende also vor oder zurück.
//
// Regeln (vom Nutzer festgelegt):
//   - Zugweite = Schusswert (Ganzring bzw. Zehntelstelle), 0 = kein Zug
//   - Rückwärtszug (Option): Feld für Feld zurück, höchstens bis zum Start;
//     besetzte Felder werden rückwärts übersprungen, Rutschen gelten
//   - Ziel "genau": wer über 100 hinauskommt, prallt um den Rest zurück;
//     Ziel "ueber": 100 erreicht oder überschritten = im Ziel
//   - besetztes Feld (1..99) wird in Laufrichtung übersprungen, auch am Ende
//     einer Rutsche; landet man dadurch auf einem Rutschenende, rutscht man
//   - Start und Ziel nehmen beliebig viele Spieler auf
//
// ============================================================================
package main

import (
	"encoding/json"
	"fmt"
)

type schlammRutsche struct {
	A int `json:"a"`
	B int `json:"b"`
}

type schlammBrett struct {
	Felder   int              `json:"felder"`
	Spalten  int              `json:"spalten"`
	Rutschen []schlammRutsche `json:"rutschen"`
}

// Spielbrett: 10 x 10, Feld 1 unten links, Reihen abwechselnd nach rechts
// und links. Rutschen über 2-3 Reihen, keine an Start/Ziel.
var schlammStandardBrett = schlammBrett{
	Felder: 100, Spalten: 10,
	Rutschen: []schlammRutsche{{7, 29}, {23, 51}, {44, 76}, {67, 94}},
}

type schlammrennen struct{}

func init() { registriereSpiel(schlammrennen{}) }

func (schlammrennen) Info() SpielTypInfo {
	return SpielTypInfo{
		Key:  "schlammrennen",
		Name: "Schlammrennen",
		Icon: "🐷",
		Beschreibung: "100 Felder in Schlangenlinien vom Start zum Ziel. Wer auf dem Ende einer " +
			"Schlammrutsche landet, rutscht zum anderen Ende – vor oder zurück. Besetzte " +
			"Felder werden übersprungen.",
		Optionen: []SpielOptionDef{
			spielOptionScheibe,
			spielOptionWert,
			spielOptionRueck,
			{Key: "ziel", Label: "Ziel erreichen", Standard: "genau", Werte: []SpielOptionWert{
				{V: "genau", Label: "Genau treffen (sonst Rückprall)"},
				{V: "ueber", Label: "Erreichen oder überschreiten"},
			}},
			spielOptionRunden,
		},
	}
}

func (schlammrennen) Brett(SpielOptionen) json.RawMessage {
	b, _ := json.Marshal(schlammStandardBrett)
	return b
}

func (schlammrennen) Bewege(raw json.RawMessage, o SpielOptionen, pos []int, fertig []bool, sp, wert int) ZugErgebnis {
	var b schlammBrett
	if err := json.Unmarshal(raw, &b); err != nil || b.Felder <= 0 {
		b = schlammStandardBrett
	}
	ziel := b.Felder
	von := pos[sp]
	e := ZugErgebnis{Von: von, Nach: von, Pfad: []Schritt{}}
	if wert == 0 {
		e.Text = "0 – kein Zug"
		return e
	}
	zurueck := wert < 0

	besetzt := func(f int) bool {
		if f <= 0 || f >= ziel {
			return false
		}
		for i, p := range pos {
			if i != sp && !fertig[i] && p == f {
				return true
			}
		}
		return false
	}

	p, dir := von, 1
	prall := false
	if zurueck {
		dir = -1
		for i := 0; i < -wert && p > 0; i++ {
			p--
			e.Pfad = append(e.Pfad, Schritt{p, "zurueck"})
		}
	} else if o.Ziel == "ueber" && p+wert >= ziel {
		for p < ziel {
			p++
			e.Pfad = append(e.Pfad, Schritt{p, "lauf"})
		}
	} else {
		for i := 0; i < wert; i++ {
			if p == ziel {
				dir, prall = -1, true
			}
			p += dir
			art := "lauf"
			if dir < 0 {
				art = "prall"
			}
			e.Pfad = append(e.Pfad, Schritt{p, art})
		}
	}

	ort := func(f int) string {
		switch {
		case f >= ziel:
			return "ins Ziel"
		case f <= 0:
			return "zum Start"
		}
		return fmt.Sprintf("auf %d", f)
	}
	gelandet := p
	var notiz []string
	if prall {
		notiz = append(notiz, "prallt am Ziel zurück")
	}
	benutzt := map[int]bool{}
	springt := false
	for guard := 0; guard < 4*ziel; guard++ {
		if p <= 0 || p >= ziel {
			break
		}
		if besetzt(p) {
			p += dir
			e.Pfad = append(e.Pfad, Schritt{p, "sprung"})
			springt = true
			continue
		}
		if springt {
			notiz = append(notiz, "besetzt, springt weiter "+ort(p))
			springt = false
		}
		ri, nach := -1, 0
		for i, r := range b.Rutschen {
			if benutzt[i] {
				continue
			}
			if r.A == p {
				ri, nach = i, r.B
			} else if r.B == p {
				ri, nach = i, r.A
			}
		}
		if ri < 0 {
			break
		}
		benutzt[ri] = true
		if nach > p {
			dir = 1
			notiz = append(notiz, "rutscht vor "+ort(nach))
		} else {
			dir = -1
			notiz = append(notiz, "rutscht zurück "+ort(nach))
		}
		p = nach
		e.Pfad = append(e.Pfad, Schritt{p, "rutsche"})
	}
	if springt {
		notiz = append(notiz, "besetzt, springt weiter "+ort(p))
	}

	e.Nach = p
	e.Ziel = p >= ziel
	if zurueck {
		e.Text = fmt.Sprintf("%d zurück → ", -wert)
		if gelandet <= 0 {
			e.Text += "Start"
		} else {
			e.Text += fmt.Sprintf("Feld %d", gelandet)
		}
	} else if gelandet >= ziel {
		e.Text = fmt.Sprintf("%d → im Ziel", wert)
	} else {
		e.Text = fmt.Sprintf("%d → Feld %d", wert, gelandet)
	}
	for _, n := range notiz {
		e.Text += ", " + n
	}
	return e
}
