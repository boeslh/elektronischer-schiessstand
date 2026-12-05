// ============================================================================
// glueck_vordruck.go – gedruckte Glücksscheiben der Meyton-Glücksscheiben-
// sätze (Hersteller Krüger; LG-Satz 6320 = 6321/6322/6323/6324/6326/6327,
// LP-Karten 6331–6337). Karten 176 mm mit vier 9-mm-Befestigungslöchern,
// Best.-Nr. auf der Karte. Maße aus 300-dpi-Scans
// (input/Meyton-Vorlagen), Bezug Kartenmitte = Mitte der vier Löcher.
//
// Die Karte ist größer als der Kreis in der Frontblende (Ø 170 mm). Bei den
// quadratischen LP-Rastern (125 mm) liegen die vier Eckfelder größtenteils
// hinter der Blende – sie werten nicht und werden grau abgedeckt gezeichnet.
// Die Nachbarfelder reichen höchstens bis r 80 mm und bleiben sichtbar.
//
// server/glueck_vordruck.go ist eine 1:1-Kopie dieser Datei.
// ============================================================================
package main

import (
	"fmt"
	"math"
)

const (
	cardHalf  = 87.9 // halbe Kartenbreite (175,8 mm)
	cardCream = "#eef0cf"
	cardInk   = "#231f1c"
)

func cardBg(fill string) GShape {
	h := cardHalf
	return GShape{K: "p", Pts: [][2]float64{{-h, h}, {h, h}, {h, -h}, {-h, -h}}, Fill: fill}
}

// gridStyle: Aussehen eines Zahlenrasters.
type gridStyle struct {
	dark      func(r, c int) bool // dunkles Feld?
	darkFill  string
	lightFill string
	darkText  string
	lightText string
	box       bool    // heller Kasten hinter dem Wert auf dunklen Feldern
	fs        float64 // Schriftgröße relativ zur Feldbreite
}

// vordruckGrid: n×n-Raster mit Seitenlänge side, Werte zeilenweise von oben.
// dropCorners: Eckfelder werten nicht (hinter der Frontblende).
func vordruckGrid(side float64, vals [][]int, st gridStyle, dropCorners bool) (zones []GZone, bg, fg []GShape) {
	n := len(vals)
	cell := side / float64(n)
	for row := 0; row < n; row++ {
		for col := 0; col < n; col++ {
			x0 := -side/2 + float64(col)*cell
			y1 := side/2 - float64(row)*cell
			pts := [][2]float64{{x0, y1}, {x0 + cell, y1}, {x0 + cell, y1 - cell}, {x0, y1 - cell}}
			corner := (row == 0 || row == n-1) && (col == 0 || col == n-1)
			if dropCorners && corner {
				bg = append(bg, GShape{K: "p", Pts: pts, Fill: "#c8c8c8", Stroke: cardInk, SW: 0.4})
				fg = append(fg,
					GShape{K: "l", Pts: [][2]float64{pts[0], pts[2]}, Stroke: "#888", SW: 0.6},
					GShape{K: "l", Pts: [][2]float64{pts[1], pts[3]}, Stroke: "#888", SW: 0.6})
				continue
			}
			dark := st.dark != nil && st.dark(row, col)
			fill, txt := st.lightFill, st.lightText
			if dark {
				fill, txt = st.darkFill, st.darkText
			}
			v := vals[row][col]
			z := zone(GShape{K: "p", Pts: pts, Fill: fill, Stroke: cardInk, SW: 0.4}, v,
				fmt.Sprintf("Feld %c%d", 'A'+col, n-row), true, cell*st.fs, txt)
			if dark && st.box {
				b := cell * 0.2
				cx, cy := z.Ref[0], z.Ref[1]
				fg = append(fg, GShape{K: "p", Pts: [][2]float64{{cx - b, cy + b}, {cx + b, cy + b}, {cx + b, cy - b}, {cx - b, cy - b}}, Fill: st.lightFill})
				z.Label.Fill = cardInk
			}
			zones = append(zones, z)
		}
	}
	return
}

func checker(r, c int) bool { return (r+c)%2 == 0 }

// --- Zahlenraster 10×10 (Best.-Nr. 6333 LP / 6323 LG) ----------------------

func vordruck10x10(lp bool) GlueckTarget {
	vals := make([][]int, 10)
	for r := range vals {
		row := []int{1, 3, 5, 9}
		if r%2 == 1 {
			row = []int{5, 9, 1, 3}
		}
		for c := 0; c < 10; c++ {
			vals[r] = append(vals[r], row[c%4])
		}
	}
	st := gridStyle{lightFill: cardCream, lightText: cardInk, fs: 0.36}
	t := GlueckTarget{Key: "vordruck-10x10", Name: "Zahlenraster 10×10", Scoring: GlueckLochrandBest}
	side := 90.0
	t.Size, t.BestNr = "LG", "6323"
	if lp {
		side, t.Size, t.BestNr = 125, "LP", "6333"
	}
	zs, bg, fg := vordruckGrid(side, vals, st, lp)
	t.Bg = append([]GShape{cardBg(cardCream)}, bg...)
	t.Zones, t.Fg = zs, fg
	return t
}

// --- Zahlenraster 7×7, Werte 1–49 (Best.-Nr. 6334 LP, 6324 LG) --

func vordruck7x7(lp bool) GlueckTarget {
	vals := [][]int{
		{38, 37, 5, 23, 31, 28, 27},
		{24, 44, 3, 36, 32, 33, 30},
		{18, 6, 10, 11, 34, 14, 26},
		{25, 9, 29, 8, 48, 21, 17},
		{22, 2, 42, 46, 4, 1, 20},
		{7, 19, 35, 39, 40, 41, 15},
		{43, 13, 45, 12, 47, 16, 49},
	}
	st := gridStyle{lightFill: cardCream, lightText: cardInk, fs: 0.3}
	t := GlueckTarget{Key: "vordruck-7x7", Name: "Zahlenraster 7×7", Size: "LG", BestNr: "6324", Scoring: GlueckLochrandBest}
	side := 90.0 // LG: Maße wie 6323 angenommen (kein Scan vorhanden)
	if lp {
		side, t.Size, t.BestNr = 125, "LP", "6334"
	}
	zs, bg, fg := vordruckGrid(side, vals, st, lp)
	t.Bg = append([]GShape{cardBg(cardCream)}, bg...)
	t.Zones, t.Fg = zs, fg
	return t
}

// --- Schach 5×5, Werte 1–24 und −10 in der Mitte (6332 LP, 6322 LG) --

func vordruckSchach5x5(lp bool) GlueckTarget {
	vals := [][]int{
		{22, 6, 19, 5, 21},
		{3, 15, 10, 16, 4},
		{18, 11, -10, 9, 20},
		{2, 14, 12, 13, 1},
		{23, 7, 17, 8, 24},
	}
	st := gridStyle{dark: checker, darkFill: cardInk, lightFill: cardCream, darkText: cardCream, lightText: cardInk, fs: 0.22}
	t := GlueckTarget{Key: "vordruck-schach-5x5", Name: "Schach 5×5", Size: "LG", BestNr: "6322", Scoring: GlueckLochrandBest}
	side := 90.0 // LG: Maße wie 6323 angenommen (kein Scan vorhanden)
	if lp {
		side, t.Size, t.BestNr = 125, "LP", "6332"
	}
	zs, bg, fg := vordruckGrid(side, vals, st, lp)
	for i := range zs {
		if zs[i].V == -10 {
			zs[i].Label.FS *= 1.9
		}
	}
	t.Bg = append([]GShape{cardBg(cardCream)}, bg...)
	t.Zones, t.Fg = zs, fg
	return t
}

// --- Glücks-Schach 6×6 mit Glückskreisen und Glücksschwein ----------------
// (Best.-Nr. 6331 LP, 6321 LG). Felder −90..80; auf den Kreuzungspunkten
// Kreise 96–100 und ein Schwein (95), die über den Feldern liegen.

func vordruckGlueckSchach(lp bool) GlueckTarget {
	vals := [][]int{
		{10, -40, 40, -30, 30, -20},
		{-20, 50, -60, 60, -50, 10},
		{20, -60, 70, -80, 60, -20},
		{-20, 60, -80, 70, -70, 20},
		{10, -90, 80, -90, 80, -60},
		{-20, 30, -40, 40, -30, 10},
	}
	st := gridStyle{dark: checker, darkFill: cardInk, lightFill: cardCream, darkText: cardCream, lightText: cardInk, box: true, fs: 0.27}
	f := 90.0 / 125
	t := GlueckTarget{Key: "vordruck-glueck-schach", Name: "Glücks-Schach 6×6", Size: "LG", BestNr: "6321", Scoring: GlueckLochrandBest}
	if lp {
		f, t.Size, t.BestNr = 1, "LP", "6331"
	}
	zs, bg, fg := vordruckGrid(125*f, vals, st, lp)
	c := 125.0 / 6 * f
	kreise := []struct {
		x, y, d float64
		v       int
	}{
		{-c, c, 8.3, 96}, {0, c, 6.1, 98}, {c, c, 8.3, 96},
		{-c, 0, 6.1, 98}, {0, 0, 3.9, 100}, {c, 0, 6.1, 98},
		{-c, -c, 4.6, 99}, {0, -c, 6.1, 98},
	}
	for _, k := range kreise {
		z := zone(GShape{K: "c", X: k.x, Y: k.y, R: k.d / 2 * f, Fill: cardCream, Stroke: cardInk, SW: 0.3}, k.v, "Glückskreis", true, k.d*f*0.36, cardInk)
		zs = append(zs, z)
	}
	// Glücksschwein rechts unten auf dem Kreuzungspunkt (vereinfacht als Ellipse)
	px, py := 21.5*f, -21.8*f
	pig := zone(GShape{K: "p", Pts: ellipsePts(px, py, 6.3*f, 4.5*f), Fill: cardCream, Stroke: cardInk, SW: 0.3}, 95, "Glücksschwein", true, 3*f, cardInk)
	zs = append(zs, pig)
	fg = append(fg,
		GShape{K: "c", X: px - 6.6*f, Y: py + 0.5*f, R: 1.3 * f, Fill: cardCream, Stroke: cardInk, SW: 0.3}, // Rüssel
		GShape{K: "p", Pts: [][2]float64{{px - 3*f, py + 3.8*f}, {px - 1.5*f, py + 6*f}, {px - 0.5*f, py + 4.2*f}}, Fill: cardCream, Stroke: cardInk, SW: 0.3})
	t.Bg = append([]GShape{cardBg(cardCream)}, bg...)
	t.Zones, t.Fg = zs, fg
	return t
}

// --- Sterne (Best.-Nr. 6337 LP, 6327 LG) ---------------------------------
// Neun gleich große Sterne auf dunkelblauem Grund, Spitze um 18° nach rechts
// gedreht. Auf der Karte stehen keine Werte – sie sind hier festgelegt
// (sternWerte, gleiche Reihenfolge wie die Positionen) und werden in der
// Anzeige nicht aufgedruckt. Der Stern oben rechts am Blendenrand hat den
// kleinsten Wert.

func vordruckSterne(lp bool) GlueckTarget {
	t := GlueckTarget{Key: "vordruck-sterne", Name: "Sterne", Scoring: GlueckLochrandBest}
	var pos [][2]float64
	var ro, ri float64
	if lp {
		t.Size, t.BestNr, ro, ri = "LP", "6337", 16.9, 6.8
		pos = [][2]float64{{47.9, 49.8}, {-46.4, 45.5}, {-4.7, 30.3}, {20.3, 15.1}, {-32.3, -4.5},
			{42.6, -9.9}, {12.1, -25.2}, {-32.2, -48.9}, {42.7, -50.1}}
	} else {
		t.Size, t.BestNr, ro, ri = "LG", "6327", 12.1, 4.8
		pos = [][2]float64{{34.7, 35.8}, {-33.3, 32.8}, {-3.3, 21.8}, {14.7, 10.8}, {-23.3, -3.2},
			{30.7, -7.3}, {8.7, -18.2}, {-23.2, -35.2}, {30.7, -36.2}}
	}
	sternWerte := []int{1, 3, 7, 9, 5, 4, 10, 2, 6}
	t.Bg = []GShape{cardBg("#2d3050")}
	for i, p := range pos {
		pts := rotatePts(starPts(p[0], p[1], ro, ri, 5), p[0], p[1], -18)
		t.Zones = append(t.Zones, zone(GShape{K: "p", Pts: pts, Fill: "#ede77a"}, sternWerte[i], "Stern", false, 0, ""))
	}
	return t
}

func rotatePts(pts [][2]float64, cx, cy, deg float64) [][2]float64 {
	a := deg * math.Pi / 180
	out := make([][2]float64, len(pts))
	for i, p := range pts {
		x, y := p[0]-cx, p[1]-cy
		out[i] = [2]float64{cx + x*math.Cos(a) - y*math.Sin(a), cy + x*math.Sin(a) + y*math.Cos(a)}
	}
	return out
}

// --- Dartscheibe (Best.-Nr. 6336 LP, 6326 LG) -----------------------------
// Zahlen stehen im äußeren Single-Feld, kein Zahlenring außen.

func vordruckDart(lp bool) GlueckTarget {
	t := GlueckTarget{Key: "vordruck-dart", Name: "Dartscheibe", Scoring: GlueckLochrandBest}
	g := dartGeom{
		light: "#f3efd6", dark: cardInk, ringLight: "#1d8a78", ringDark: "#c8323a",
		bullFill: "#c8323a", outerBullFill: "#1d8a78", line: "#555",
	}
	if lp {
		t.Size, t.BestNr = "LP", "6336"
		g.bull, g.outerBull, g.tripleIn, g.triple, g.doubleIn, g.double = 2.5, 6.0, 36.6, 39.5, 59.8, 62.7
	} else {
		t.Size, t.BestNr = "LG", "6326"
		g.bull, g.outerBull, g.tripleIn, g.triple, g.doubleIn, g.double = 1.6, 4.0, 26.3, 28.3, 42.9, 45.0
	}
	t.Bg = []GShape{cardBg(cardCream)}
	t.Zones = dartZones(g)
	labelR := (g.triple + g.doubleIn) / 2
	t.Fg = dartNumberLabels(labelR, 0.25*(g.doubleIn-g.triple), func(i int) string {
		if i%2 == 0 {
			return g.light
		}
		return cardInk
	})
	return t
}

// glueckVordrucke: Reihenfolge = Scheibennummer 301, 302, ...
func glueckVordrucke() []GlueckTarget {
	list := []GlueckTarget{
		vordruckDart(true), vordruckDart(false), // 301, 302
		vordruckGlueckSchach(true), vordruckGlueckSchach(false), // 303, 304
		vordruck10x10(true), vordruck10x10(false), // 305, 306
		vordruck7x7(true),                           // 307
		vordruckSchach5x5(true),                     // 308
		vordruckSterne(true), vordruckSterne(false), // 309, 310
		vordruck7x7(false),       // 311 (6324, Maße angenommen)
		vordruckSchach5x5(false), // 312 (6322, Maße angenommen)
	}
	for i := range list {
		t := &list[i]
		t.Key += "-" + map[string]string{"LP": "lp", "LG": "lg"}[t.Size]
		if t.BestNr != "" {
			t.Name = fmt.Sprintf("%s %s (Vordruck %s)", t.Name, t.Size, t.BestNr)
		} else {
			t.Name = fmt.Sprintf("%s %s (Nachbau)", t.Name, t.Size)
		}
		t.LimitR = 0
		for _, z := range t.Zones {
			t.LimitR = math.Max(t.LimitR, shapeExtent(&z.Shape))
		}
	}
	return list
}
