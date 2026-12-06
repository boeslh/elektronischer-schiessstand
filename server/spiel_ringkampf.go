// ============================================================================
// spiel_ringkampf.go – Ringkampf: Kampf um einen gemeinsamen Vorrat an
// Ringwerten.
//
// Regeln (vom Nutzer festgelegt, 2026-12-06):
//   - Jeder Wert (Ganzring bzw. Zehntel-/Sechstelstelle) ist gleich oft
//     vorhanden (Option "vorrat", 2..20, Standard 3). Bis 2026-12-06 war es
//     ein Faktor × Spieleranzahl ("faktor") – alte Spiele rechnen so weiter.
//   - Wer einen Wert schießt, holt sich einen davon, solange noch welche
//     übrig sind. Ist der Wert vergriffen, zählt der Schuss 0.
//   - Option "minwert": schlechtester Wert, der noch zählt (z.B. 3 → 1 und 2
//     sind aus dem Spiel, als wären sie schon vergriffen).
//   - Tabelle nach Summe der geholten Werte, bei Gleichstand nach Anzahl
//     geholter Werte (Nutzerentscheidung).
//   - Ende nach "runden" Schüssen je Spieler oder früher, sobald kein
//     zählbarer Wert mehr übrig ist (Nutzerentscheidung).
//
// Position (Pos) = Punkte; der Vorrat steht im Zustand (Vorrat, Schuesse,
// Anzahl) und ergibt sich wie alles andere aus dem Nachspielen.
// ============================================================================
package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

type ringkampfBrett struct {
	Min    int `json:"min"`              // schlechtester Wert, der zählt
	Max    int `json:"max"`              // höchster Wert (10, 9 bei Zehntel, 6 Spielscheibe)
	Anzahl int `json:"anzahl,omitempty"` // Vorrat je Wert
	Faktor int `json:"faktor,omitempty"` // nur alte Spiele: Vorrat = Faktor × Spieleranzahl
}

type ringkampf struct{}

func init() { registriereSpiel(ringkampf{}) }

func (ringkampf) Info() SpielTypInfo {
	wert := spielOptionWert
	wert.Label = "Schusswert"
	return SpielTypInfo{
		Key:  "ringkampf",
		Name: "Ringkampf",
		Icon: "🥊",
		Beschreibung: "Alle kämpfen um einen gemeinsamen Vorrat an Ringwerten: jeder Wert ist ein Mehrfaches der " +
			"Spieleranzahl vorhanden. Wer einen Wert schießt, holt sich einen davon – ist er vergriffen, zählt " +
			"der Schuss 0. Es gewinnt die höchste Summe.",
		Optionen: []SpielOptionDef{
			spielOptionScheibe,
			wert,
			{Key: "vorrat", Label: "Vorrat je Wert", Typ: "zahl", Standard: "3", Min: 2, Max: 20,
				Hilfe: "So oft ist jeder Wert vorhanden (z. B. 3: drei Zehner, drei Neuner …)."},
			{Key: "minwert", Label: "Schlechtester Wert, der zählt", Typ: "zahl", Standard: "1", Min: 1, Max: 10,
				Hilfe: "Kleinere Werte sind aus dem Spiel, als wären sie schon vergriffen (z. B. 3: die 1 und 2 zählen 0)."},
			{Key: "runden", Label: "Runden (Schüsse je Spieler)", Typ: "zahl", Standard: "10", Min: 1, Max: 99,
				Hilfe: "Das Spiel endet nach so vielen Schüssen je Spieler – oder früher, wenn kein Wert mehr übrig ist."},
		},
	}
}

// ringkampfMax: höchster Wert je nach Scheibe und Schusswert.
func ringkampfMax(o SpielOptionen) int {
	switch {
	case o.spielscheibe():
		return 6
	case o.Wert == "zehntel":
		return 9
	}
	return 10
}

// vorrat: Anzahl je Wert (alte Spiele: Faktor × Spieleranzahl).
func (b ringkampfBrett) vorrat(n int) int {
	if b.Anzahl > 0 {
		return b.Anzahl
	}
	return b.Faktor * n
}

func ringkampfBrettLesen(raw json.RawMessage) ringkampfBrett {
	var b ringkampfBrett
	_ = json.Unmarshal(raw, &b)
	if b.Max <= 0 {
		b.Max = 10
	}
	if b.Min < 1 {
		b.Min = 1
	}
	if b.Min > b.Max {
		b.Min = b.Max
	}
	if b.Anzahl < 1 && b.Faktor < 1 {
		b.Anzahl = 3
	}
	return b
}

func (ringkampf) Brett(o SpielOptionen) json.RawMessage {
	raw, _ := json.Marshal(ringkampfBrett{Min: o.MinWert, Max: ringkampfMax(o), Anzahl: o.Vorrat})
	raw, _ = json.Marshal(ringkampfBrettLesen(raw)) // Grenzen prüfen
	return raw
}

func (ringkampf) StartZustand(raw json.RawMessage, o SpielOptionen, z *SpielZustand) {
	b := ringkampfBrettLesen(raw)
	n := len(z.Pos)
	z.Vorrat = make([]int, b.Max+1)
	for v := b.Min; v <= b.Max; v++ {
		z.Vorrat[v] = b.vorrat(n)
	}
	z.Schuesse = make([]int, n)
	z.Anzahl = make([]int, n)
	z.Runde = 1
}

// Bewege wird nicht benutzt (ZugMitZustand), nur für das Interface.
func (ringkampf) Bewege(raw json.RawMessage, o SpielOptionen, pos []int, fertig []bool, sp, wert int) ZugErgebnis {
	return ZugErgebnis{Von: pos[sp], Nach: pos[sp], Pfad: []Schritt{}, Text: fmt.Sprintf("%d", wert)}
}

func (ringkampf) ZugMitZustand(raw json.RawMessage, o SpielOptionen, z *SpielZustand, sp, wert int) ZugErgebnis {
	b := ringkampfBrettLesen(raw)
	von := z.Pos[sp]
	e := ZugErgebnis{Von: von, Nach: von, Pfad: []Schritt{}}
	if z.Schuesse != nil {
		z.Schuesse[sp]++
	}
	switch {
	case wert <= 0:
		e.Text = "0 – kein Wert"
	case wert < b.Min:
		e.Text = fmt.Sprintf("%d zählt nicht (erst ab %d) – 0", wert, b.Min)
	case wert >= len(z.Vorrat) || z.Vorrat[wert] <= 0:
		e.Text = fmt.Sprintf("keine %d mehr übrig – 0", wert)
	default:
		z.Vorrat[wert]--
		if z.Anzahl != nil {
			z.Anzahl[sp]++
		}
		e.Genommen = wert
		e.Nach = von + wert
		e.Pfad = append(e.Pfad, Schritt{Feld: e.Nach, Art: "ring"})
		if z.Vorrat[wert] > 0 {
			e.Text = fmt.Sprintf("%d geholt → %d Punkte (noch %d× die %d)", wert, e.Nach, z.Vorrat[wert], wert)
		} else {
			e.Text = fmt.Sprintf("%d geholt → %d Punkte (die letzte %d!)", wert, e.Nach, wert)
		}
	}
	return e
}

// NachZug: Vorrat leer → Spiel vorbei (Plätze nach Summe, dann Anzahl).
func (ringkampf) NachZug(raw json.RawMessage, o SpielOptionen, z *SpielZustand, sp int, e *ZugErgebnis) bool {
	for _, n := range z.Vorrat {
		if n > 0 {
			return false
		}
	}
	z.werten()
	e.Text += " – alle Werte vergeben!"
	return true
}

// ringkampfVorratText: übrige Werte für Stand-PC und App, z.B.
// "10×3 · 9×– · 8×4" (nur Werte, die noch zählen).
func ringkampfVorratText(raw json.RawMessage, vorrat []int) string {
	b := ringkampfBrettLesen(raw)
	var t []string
	for v := min(b.Max, len(vorrat)-1); v >= b.Min; v-- {
		if vorrat[v] > 0 {
			t = append(t, fmt.Sprintf("%d×%d", v, vorrat[v]))
		} else {
			t = append(t, fmt.Sprintf("%d×–", v))
		}
	}
	return strings.Join(t, " · ")
}
