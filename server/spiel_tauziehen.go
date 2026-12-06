// ============================================================================
// spiel_tauziehen.go – Mannschafts-Tauziehen: Rot gegen Blau.
//
// Regeln (vom Nutzer festgelegt, 2026-12-06):
//   - Jeder Spieler gehört zu Mannschaft Rot oder Blau (Auswahl je Spieler
//     beim Anlegen, steht in SpielOptionen.Teams).
//   - Geschossen wird abwechselnd Rot, Blau, Rot, Blau …, innerhalb einer
//     Mannschaft der Reihe nach. Jeder Schuss zieht das Seil um seinen Wert
//     zur eigenen Seite.
//   - Hat eine Mannschaft weniger Schützen, schießen ihre Schützen reihum
//     öfter: je Runde gibt ein Schütze einen zweiten Schuss ab (bei 3 gegen
//     2: Runde 1 b1 b2 b1, Runde 2 b2 b1 b2 …). Eine Runde = so viele Schüsse
//     je Mannschaft, wie die größere Mannschaft Schützen hat.
//   - Option "markierung" (5..100, Standard 15): wer das Seil so weit zu
//     sich zieht, gewinnt. Geprüft wird nur, wenn beide Mannschaften gleich
//     oft geschossen haben (nach jedem Paar Rot/Blau) – Blau darf nach einem
//     Rot-Schuss über die Markierung noch zurückziehen (Nutzerwunsch).
//   - Option "runden" (1..99, Standard 15): danach gewinnt die Mannschaft,
//     zu der das Seil hängt; genau in der Mitte = unentschieden.
//   - Pausierte Schützen werden übersprungen, ihre Mannschaft schießt mit
//     den übrigen weiter (reihum). Sind alle einer Mannschaft pausiert,
//     wartet das Spiel.
//   - Plätze: Sieger-Mannschaft alle Platz 1, die andere Platz 2;
//     unentschieden alle Platz 1. Pos = vom Spieler gezogene Summe.
//
// ============================================================================
package main

import (
	"encoding/json"
	"fmt"
)

type tauziehenBrett struct {
	Markierung int `json:"markierung"`
}

type tauziehen struct{}

func init() { registriereSpiel(tauziehen{}) }

func (tauziehen) Info() SpielTypInfo {
	wert := spielOptionWert
	wert.Label = "Schusswert"
	return SpielTypInfo{
		Key:  "tauziehen",
		Name: "Mannschafts-Tauziehen",
		Icon: "🪢",
		Beschreibung: "Mannschaft Rot gegen Blau: abwechselnd zieht jeder Schuss das Seil um seinen Wert zur eigenen " +
			"Seite. Wer das Seil bis zur Markierung zieht, gewinnt – sonst nach der letzten Runde die Mannschaft, " +
			"zu der das Seil hängt. Hat eine Mannschaft weniger Schützen, schießt je Runde einer von ihnen zweimal.",
		Optionen: []SpielOptionDef{
			spielOptionScheibe,
			wert,
			{Key: "markierung", Label: "Markierung (Abstand von der Mitte)", Typ: "zahl", Standard: "15", Min: 5, Max: 100,
				Hilfe: "Zieht eine Mannschaft das Seil so weit zu sich, hat sie gewonnen. Mit Zehntelstelle geht es schneller als mit Ganzring."},
			{Key: "runden", Label: "Runden", Typ: "zahl", Standard: "15", Min: 1, Max: 99,
				Hilfe: "Eine Runde: jeder Schütze der größeren Mannschaft schießt einmal, die kleinere gleich oft (einer reihum zweimal). " +
					"Danach gewinnt die Mannschaft, zu der das Seil hängt."},
		},
	}
}

func (tauziehen) Mannschaften() []string { return mannschaftNamen }
func (tauziehen) MinSpieler() int        { return 2 }

func tauziehenBrettLesen(raw json.RawMessage) tauziehenBrett {
	var b tauziehenBrett
	_ = json.Unmarshal(raw, &b)
	if b.Markierung < 1 {
		b.Markierung = 15
	}
	return b
}

func (tauziehen) Brett(o SpielOptionen) json.RawMessage {
	m := o.Markierung
	if m < 5 || m > 100 {
		m = 15
	}
	raw, _ := json.Marshal(tauziehenBrett{Markierung: m})
	return raw
}

func (tauziehen) Naechster(raw json.RawMessage, o SpielOptionen, z *SpielZustand) int {
	return mannschaftNaechster(o, z)
}

func (tauziehen) StartZustand(raw json.RawMessage, o SpielOptionen, z *SpielZustand) {
	mannschaftStart(o, z)
}

func (tauziehen) Bewege(raw json.RawMessage, o SpielOptionen, pos []int, fertig []bool, sp, wert int) ZugErgebnis {
	return ZugErgebnis{Von: pos[sp], Nach: pos[sp], Pfad: []Schritt{}, Text: fmt.Sprintf("%d", wert)}
}

// seilText: "Seil 5 zu Rot" / "Seil in der Mitte".
func tauziehenSeilText(seil int) string {
	switch {
	case seil < 0:
		return fmt.Sprintf("Seil %d zu Rot", -seil)
	case seil > 0:
		return fmt.Sprintf("Seil %d zu Blau", seil)
	}
	return "Seil in der Mitte"
}

func (tauziehen) ZugMitZustand(raw json.RawMessage, o SpielOptionen, z *SpielZustand, sp, wert int) ZugErgebnis {
	t := mannschaftZug(o, z, sp)
	von := z.Pos[sp]
	e := ZugErgebnis{Von: von, Nach: von, Pfad: []Schritt{}}
	if wert < 0 {
		wert = 0
	}
	dir := -1 // Rot zieht nach links (negativ)
	if t == 1 {
		dir = 1
	}
	z.Seil += dir * wert // nicht begrenzt: die Gegenmannschaft darf noch zurückziehen
	seil := z.Seil
	e.Seil = &seil
	e.Nach = von + wert
	if wert == 0 {
		e.Text = "0 – kein Zug · " + tauziehenSeilText(seil)
	} else {
		e.Text = fmt.Sprintf("%s zieht %d → %s", mannschaftNamen[t], wert, tauziehenSeilText(seil))
	}
	return e
}

func tauziehenSiegerNachSeil(seil int) int {
	switch {
	case seil < 0:
		return 0
	case seil > 0:
		return 1
	}
	return -1
}

// NachZug: Markierung erreicht oder alle Runden geschossen?
func (tauziehen) NachZug(raw json.RawMessage, o SpielOptionen, z *SpielZustand, sp int, e *ZugErgebnis) bool {
	b := tauziehenBrettLesen(raw)
	ueber := z.Seil <= -b.Markierung || z.Seil >= b.Markierung
	if ueber && z.TeamZuege[0] != z.TeamZuege[1] {
		// erst werten, wenn die andere Mannschaft gleichgezogen hat
		andere := 0
		if z.TeamZuege[1] < z.TeamZuege[0] {
			andere = 1
		}
		e.Text += fmt.Sprintf(" – Markierung erreicht, %s hat noch einen Schuss", mannschaftNamen[andere])
		return false
	}
	if ueber {
		s := tauziehenSiegerNachSeil(z.Seil)
		mannschaftPlaetze(o, z, s)
		e.Ziel, e.Platz = true, 1
		e.Text += fmt.Sprintf(" – Mannschaft %s gewinnt!", mannschaftNamen[s])
		return true
	}
	if mannschaftRundenVorbei(o, z) {
		s := tauziehenSiegerNachSeil(z.Seil)
		mannschaftPlaetze(o, z, s)
		z.Runde = o.Runden
		if s < 0 {
			e.Text += " – alle Runden geschossen: unentschieden!"
		} else {
			e.Text += fmt.Sprintf(" – alle Runden geschossen: Mannschaft %s gewinnt!", mannschaftNamen[s])
		}
		return true
	}
	return false
}

// Werten ("Jetzt werten"): nach Seillage.
func (tauziehen) Werten(raw json.RawMessage, o SpielOptionen, z *SpielZustand) {
	mannschaftPlaetze(o, z, tauziehenSiegerNachSeil(z.Seil))
}
