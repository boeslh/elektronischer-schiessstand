// ============================================================================
// spiel_mannschaft.go – gemeinsame Regeln der Mannschaftsspiele (Tauziehen,
// Turmbau): Rot gegen Blau, Mannschaft je Spieler in SpielOptionen.Teams.
//
//   - abwechselnd Rot, Blau, Rot, Blau …, innerhalb der Mannschaft reihum
//     unter den nicht pausierten Schützen
//   - kleinere Mannschaft: ihre Schützen schießen reihum öfter (je Runde
//     einer doppelt); eine Runde = so viele Schüsse je Mannschaft, wie die
//     größere Mannschaft Schützen hat
//   - Plätze: Sieger-Mannschaft alle Platz 1, die andere Platz 2,
//     unentschieden alle Platz 1
//
// ============================================================================
package main

var mannschaftNamen = []string{"Rot", "Blau"}

// mannschaftStart: Schusszähler je Mannschaft, Runde 1, Rot beginnt.
func mannschaftStart(o SpielOptionen, z *SpielZustand) {
	z.TeamZuege = make([]int, len(mannschaftNamen))
	z.Runde = 1
	z.Dran = mannschaftNaechster(o, z)
}

// mannschaftGleich: beide Mannschaften haben gleich oft geschossen.
func mannschaftGleich(z *SpielZustand) bool {
	return len(z.TeamZuege) == 2 && z.TeamZuege[0] == z.TeamZuege[1]
}

// mannschaftZug: Schuss von Spieler sp zählen, Runde fortschreiben;
// liefert seine Mannschaft.
func mannschaftZug(o SpielOptionen, z *SpielZustand, sp int) int {
	t := mannschaftVon(o, sp)
	if len(z.TeamZuege) == len(mannschaftNamen) {
		z.TeamZuege[t]++
		g := mannschaftRundeGroesse(o, len(z.Pos))
		z.Runde = min(z.TeamZuege[0], z.TeamZuege[1])/g + 1
	}
	return t
}

// mannschaftRundenVorbei: alle Runden geschossen (beide Mannschaften).
func mannschaftRundenVorbei(o SpielOptionen, z *SpielZustand) bool {
	g := mannschaftRundeGroesse(o, len(z.Pos))
	return o.Runden > 0 && len(z.TeamZuege) == 2 && z.TeamZuege[0] >= o.Runden*g && z.TeamZuege[1] >= o.Runden*g
}

// team: Mannschaft von Spieler i (ohne Angabe abwechselnd nach Liste).
func mannschaftVon(o SpielOptionen, i int) int {
	if i < len(o.Teams) && o.Teams[i] >= 0 && o.Teams[i] < len(mannschaftNamen) {
		return o.Teams[i]
	}
	return i % 2
}

// mitglieder: Spieler je Mannschaft in Listenreihenfolge.
func mannschaftMitglieder(o SpielOptionen, n int) [][]int {
	out := make([][]int, len(mannschaftNamen))
	for i := 0; i < n; i++ {
		t := mannschaftVon(o, i)
		out[t] = append(out[t], i)
	}
	return out
}

// rundeGroesse: Schüsse je Mannschaft und Runde (= größere Mannschaft).
func mannschaftRundeGroesse(o SpielOptionen, n int) int {
	g := 1
	for _, m := range mannschaftMitglieder(o, n) {
		g = max(g, len(m))
	}
	return g
}

// Naechster: abwechselnd Rot/Blau (die Mannschaft mit weniger Schüssen,
// bei Gleichstand Rot); in der Mannschaft reihum unter den nicht
// pausierten Schützen.
func mannschaftNaechster(o SpielOptionen, z *SpielZustand) int {
	if z.Ende || len(z.TeamZuege) < len(mannschaftNamen) {
		return -1
	}
	t := 0
	if z.TeamZuege[1] < z.TeamZuege[0] {
		t = 1
	}
	var aktiv []int
	for _, i := range mannschaftMitglieder(o, len(z.Pos))[t] {
		if i >= len(z.Pausiert) || !z.Pausiert[i] {
			aktiv = append(aktiv, i)
		}
	}
	if len(aktiv) == 0 {
		return -1 // alle Schützen dieser Mannschaft pausiert: warten
	}
	return aktiv[z.TeamZuege[t]%len(aktiv)]
}

// mannschaftPlaetze: Sieger-Mannschaft Platz 1, die andere 2 (-1 = unentschieden: alle 1).
func mannschaftPlaetze(o SpielOptionen, z *SpielZustand, sieger int) {
	for i := range z.Platz {
		z.Platz[i] = 1
		if sieger >= 0 && mannschaftVon(o, i) != sieger {
			z.Platz[i] = 2
		}
	}
}
