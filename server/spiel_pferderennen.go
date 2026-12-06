// ============================================================================
// spiel_pferderennen.go – Pferderennen: eine Runde auf der Ovalbahn, jedes
// Pferd in seiner eigenen Spur (Pferde behindern sich nicht). Start (0) und
// Ziel (Feld N) liegen auf der Zielgeraden.
//
// Regeln (vom Nutzer festgelegt bzw. bestätigt):
//   - Länge 60 / 80 / 100 Felder (Standard 80)
//   - Zugweite = Schusswert (gemeinsame Optionen wie beim Schlammrennen:
//     Spielscheibe, Vorwärts-/Rückwärtszug, Runden nach dem Zieleinlauf)
//   - Ziel "ueber" (Standard): Ziel erreicht oder überschritten = im Ziel;
//     "genau": wer über das Ziel hinauskommt, prallt um den Rest zurück
//   - Hindernisrennen (Option): Hürden und Wassergräben
//     · Hürde H steht zwischen Feld H-1 und H. Ein Zug unter dem
//     Hürdenwert (Option "huerde", 1..10, Standard 5) reicht nicht zum
//     Springen: das Pferd verweigert und bleibt vor der Hürde stehen.
//     · Wer auf einem Wassergraben landet, fällt pferdWasserZurueck Felder
//     zurück (auch beim Rückwärtszug).
//   - Rückwärtszug: Feld für Feld zurück bis höchstens zum Start, Hürden
//     spielen rückwärts keine Rolle
//
// ============================================================================
package main

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
)

const (
	pferdHuerdeAlt     = 3 // Spiele ohne Option "huerde" (vor ihrer Einführung)
	pferdWasserZurueck = 3
)

type pferdBrett struct {
	Felder  int   `json:"felder"`
	Huerden []int `json:"huerden"`
	Wasser  []int `json:"wasser"`
}

type pferderennen struct{}

func init() { registriereSpiel(pferderennen{}) }

func (pferderennen) Info() SpielTypInfo {
	return SpielTypInfo{
		Key:  "pferderennen",
		Name: "Pferderennen",
		Icon: "🏇",
		Beschreibung: "Eine Runde auf der Ovalbahn, jedes Pferd in seiner eigenen Spur. Beim " +
			"Hindernisrennen verweigert ein Pferd vor der Hürde, wenn der Zug kleiner als der Hürdenwert ist, und wer " +
			"im Wassergraben landet, fällt 3 Felder zurück.",
		Optionen: []SpielOptionDef{
			spielOptionScheibe,
			spielOptionWert,
			spielOptionRueck,
			{Key: "laenge", Label: "Streckenlänge", Standard: "80", Werte: []SpielOptionWert{
				{V: "60", Label: "60 Felder"}, {V: "80", Label: "80 Felder"}, {V: "100", Label: "100 Felder"},
			}},
			{Key: "hindernisse", Label: "Rennen", Standard: "hindernis", Werte: []SpielOptionWert{
				{V: "hindernis", Label: "Hindernisrennen (Hürden + Wassergraben)"},
				{V: "flach", Label: "Flachrennen"},
			}},
			{Key: "huerde", Label: "Hürde", Typ: "zahl", Standard: "5", Min: 1, Max: 10,
				Hilfe: "Mindestzug, um über eine Hürde zu springen; mit einem kleineren Zug verweigert das Pferd " +
					"und bleibt vor der Hürde stehen (nur Hindernisrennen)."},
			{Key: "ziel", Label: "Ziel erreichen", Standard: "ueber", Werte: []SpielOptionWert{
				{V: "ueber", Label: "Erreichen oder überschreiten"},
				{V: "genau", Label: "Genau treffen (sonst Rückprall)"},
			}},
			spielOptionRunden,
		},
	}
}

// pferdHindernisse: Hürden und Wassergräben gleichmäßig über die Strecke.
func pferdHindernisse(n int) (huerden, wasser []int) {
	for _, f := range []float64{0.17, 0.41, 0.65, 0.87} {
		huerden = append(huerden, int(math.Round(f*float64(n))))
	}
	for _, f := range []float64{0.29, 0.53, 0.77} {
		wasser = append(wasser, int(math.Round(f*float64(n))))
	}
	return
}

func (pferderennen) Brett(o SpielOptionen) json.RawMessage {
	n, err := strconv.Atoi(o.Laenge)
	if err != nil || (n != 60 && n != 80 && n != 100) {
		n = 80
	}
	b := pferdBrett{Felder: n, Huerden: []int{}, Wasser: []int{}}
	if o.Hindernisse != "flach" {
		b.Huerden, b.Wasser = pferdHindernisse(n)
	}
	raw, _ := json.Marshal(b)
	return raw
}

func enthaelt(l []int, f int) bool {
	for _, x := range l {
		if x == f {
			return true
		}
	}
	return false
}

func (pferderennen) Bewege(raw json.RawMessage, o SpielOptionen, pos []int, fertig []bool, sp, wert int) ZugErgebnis {
	var b pferdBrett
	if err := json.Unmarshal(raw, &b); err != nil || b.Felder <= 0 {
		b = pferdBrett{Felder: 80}
	}
	ziel := b.Felder
	von := pos[sp]
	e := ZugErgebnis{Von: von, Nach: von, Pfad: []Schritt{}}
	if wert == 0 {
		e.Text = "0 – kein Zug"
		return e
	}
	ort := func(f int) string {
		switch {
		case f >= ziel:
			return "im Ziel"
		case f <= 0:
			return "Start"
		}
		return fmt.Sprintf("Feld %d", f)
	}
	huerde := o.Huerde
	if huerde <= 0 {
		huerde = pferdHuerdeAlt
	}
	p := von
	var notiz []string
	if wert < 0 {
		for i := 0; i < -wert && p > 0; i++ {
			p--
			e.Pfad = append(e.Pfad, Schritt{p, "zurueck"})
		}
		e.Text = fmt.Sprintf("%d zurück → %s", -wert, ort(p))
	} else {
		dir, prall, verweigert := 1, false, false
		for i := 0; i < wert; i++ {
			if p == ziel && o.Ziel == "ueber" {
				break
			}
			if p == ziel {
				dir, prall = -1, true
			}
			if dir > 0 && enthaelt(b.Huerden, p+1) && wert < huerde {
				verweigert = true
				break
			}
			p += dir
			art := "lauf"
			switch {
			case dir < 0:
				art = "prall"
			case enthaelt(b.Huerden, p):
				art = "sprung"
			}
			e.Pfad = append(e.Pfad, Schritt{p, art})
		}
		e.Text = fmt.Sprintf("%d → %s", wert, ort(p))
		if verweigert {
			notiz = append(notiz, "verweigert an der Hürde")
		}
		if prall {
			notiz = append(notiz, "prallt am Ziel zurück")
		}
	}
	if p > 0 && p < ziel && enthaelt(b.Wasser, p) {
		w := p
		for i := 0; i < pferdWasserZurueck && p > 0; i++ {
			p--
			e.Pfad = append(e.Pfad, Schritt{p, "wasser"})
		}
		notiz = append(notiz, fmt.Sprintf("fällt in den Wassergraben (Feld %d) und muss zurück auf %s", w, ort(p)))
	}
	for _, n := range notiz {
		e.Text += ", " + n
	}
	e.Nach = p
	e.Ziel = p >= ziel
	return e
}
