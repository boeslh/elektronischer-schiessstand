// ============================================================================
// glueck.go – Glücksscheiben (Christbaum, Sonne/Mond/Sterne, Ostereier,
// Luftballons, Schachbrett 7x7..10x10, Dartscheibe) in den Größen voll/halb.
//
// Die Firmware braucht dafür nichts Neues: Sie liefert wie immer x/y in mm
// bezogen auf die Scheibenmitte. Die Wertung ist eine reine Geometrie-Abfrage
// auf dem Stand-PC (und gleichlautend auf dem Server, server/glueck.go ist
// eine 1:1-Kopie dieser Datei – Änderungen immer in beiden Dateien).
//
// Grundregeln
//   - Alle wertenden Ziele liegen innerhalb des 2er-Rings der LP-Scheibe
//     (Ø 139,5 mm -> r 69,75 mm); die halbe Größe ist exakt auf 50 %
//     verkleinert (r 34,875 mm). Kaliber bleibt bei der halben Scheibe gleich.
//   - Jedes Ziel ist ein Kreis oder ein Polygon mit Punktwert.
//   - Wertungsmethode (in der Disziplin wählbar, sonst Vorschlag der Scheibe):
//     "zentrum"        – maßgeblich ist die Lochmitte
//     "lochrand-best"  – getroffen ist jedes Ziel, das der Lochrand berührt
//     (wie "Rand zählt"); es zählt das mit dem höchsten Wert
//     "lochrand-summe" – wie lochrand-best, aber die Werte aller berührten
//     Ziele werden addiert
//   - Bei "zentrum" und mehreren Zielen unter der Lochmitte (überlappende
//     Ziele) zählt ebenfalls das mit dem höchsten Wert.
//   - Kein Ziel getroffen = 0 Punkte.
//   - Teiler (1/100 mm) = Abstand Lochmitte -> Bezugspunkt des gewerteten
//     Ziels (bei Fehlschuss: Abstand zur Scheibenmitte). Damit lässt sich bei
//     Punktgleichheit wie gewohnt über den Teiler entscheiden.
//
// Koordinaten: mm, Ursprung Scheibenmitte, y nach OBEN (wie die Firmware).
// Die Browser-Darstellung spiegelt y (SVG zeichnet nach unten).
// ============================================================================
package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// GlueckLimitR: Radius des LP-2er-Rings – kein wertendes Ziel der eigenen
// Scheiben liegt außerhalb.
const GlueckLimitR = 139.5 / 2

// GlueckWindowR: Radius des Kreises in der Frontblende (Ø 170 mm). Nur was
// innerhalb liegt, sieht der Schütze; die Anzeige blendet den Rest ab.
const GlueckWindowR = 170.0 / 2

// GShape: ein Zeichen- bzw. Wertungselement.
//
//	K = "c" Kreis (X, Y, R)
//	    "p" geschlossenes Polygon (Pts)
//	    "l" offene Linie (Pts), nur Dekoration
//	    "t" Text (X, Y, Text, FS)
type GShape struct {
	K      string       `json:"k"`
	X      float64      `json:"x,omitempty"`
	Y      float64      `json:"y,omitempty"`
	R      float64      `json:"r,omitempty"`
	Pts    [][2]float64 `json:"pts,omitempty"`
	Fill   string       `json:"fill,omitempty"`
	Stroke string       `json:"stroke,omitempty"`
	SW     float64      `json:"sw,omitempty"`
	Text   string       `json:"text,omitempty"`
	FS     float64      `json:"fs,omitempty"`
}

// GZone: ein wertendes Ziel.
type GZone struct {
	Shape GShape     `json:"shape"`
	V     int        `json:"v"`               // Punktwert
	Name  string     `json:"name"`            // z.B. "Stern", "D20", "Feld C4"
	Ref   [2]float64 `json:"ref"`             // Bezugspunkt für den Teiler
	Label *GShape    `json:"label,omitempty"` // aufgedruckter Wert (Text)
}

// GlueckTarget: komplette Glücksscheibe.
type GlueckTarget struct {
	No      int      `json:"no"`     // Scheibennummer (target_no): 101.. voll, 201.. halb, 301.. Vordrucke
	Key     string   `json:"key"`    // z.B. "christbaum"
	Name    string   `json:"name"`   // Anzeigename
	Size    string   `json:"size"`   // "voll" | "halb" | "LP" | "LG"
	Source  string   `json:"source"` // "eigen" (nur elektronisch) | "vordruck" (gedruckte Karte) | "spiel" (Spielscheibe)
	BestNr  string   `json:"best_nr,omitempty"`
	Scoring string   `json:"scoring"`  // vorgeschlagene Wertungsmethode (GlueckZentrum, ...)
	LimitR  float64  `json:"limit_r"`  // Radius, in dem alle wertenden Ziele liegen
	WindowR float64  `json:"window_r"` // Ausschnitt der Frontblende (Ø 170 mm)
	Orient  bool     `json:"orient"`   // Orientierungshilfen zeichnen (leeres Band)
	MinV    int      `json:"min_v"`    // niedrigster Einzelwert (kann negativ sein)
	MaxV    int      `json:"max_v"`    // höchster Einzelwert
	Bg      []GShape `json:"bg"`       // Hintergrund (unter den Zielen)
	Zones   []GZone  `json:"zones"`    // wertende Ziele (Zeichenreihenfolge)
	Fg      []GShape `json:"fg"`       // Dekoration über den Zielen
	// Spielscheiben (Source "spiel"): Ringe 1..6 mit Sechstel-Wertung statt
	// Zielen mit festen Punkten; RingW = Ringbreite in mm (0 = keine).
	RingW float64 `json:"ring_w,omitempty"`
}

// Wertungsmethoden (Disziplin-Einstellung).
const (
	GlueckZentrum       = "zentrum"
	GlueckLochrandBest  = "lochrand-best"
	GlueckLochrandSumme = "lochrand-summe"
)

// GlueckMethods: alle Methoden mit Anzeigenamen (Reihenfolge für Auswahllisten).
var GlueckMethods = []struct{ Key, Name string }{
	{GlueckZentrum, "Zentrum"},
	{GlueckLochrandBest, "Lochrand – bester Wert"},
	{GlueckLochrandSumme, "Lochrand – Summe"},
}

// ValidGlueckMethod: bekannte Methode?
func ValidGlueckMethod(m string) bool {
	for _, x := range GlueckMethods {
		if x.Key == m {
			return true
		}
	}
	return false
}

// GlueckHit: Wertung eines Schusses.
type GlueckHit struct {
	Value          int
	Zone           int     // Index des höchstwertigen getroffenen Ziels, -1 = Fehlschuss
	Hits           int     // Anzahl getroffener Ziele
	ZoneName       string  // Name des gewerteten Ziels
	CenterDistance float64 // Teiler in 1/100 mm (eine Nachkommastelle)
	Sechstel       int     // Spielscheiben: Sechstel 1..6 im getroffenen Ring (0 = keine)
}

// ScoreGlueck wertet einen Schuss (Lochmitte x/y in mm) aus. method = ""
// nimmt den Vorschlag der Scheibe.
func (t *GlueckTarget) ScoreGlueck(xMM, yMM, caliberMM float64, method string) GlueckHit {
	if t.RingW > 0 {
		return t.scoreRinge(xMM, yMM, caliberMM)
	}
	method = t.method(method)
	tol := 0.0
	if method != GlueckZentrum {
		tol = caliberMM / 2
	}
	best := GlueckHit{Zone: -1}
	bestRef := math.Inf(1)
	sum := 0
	var names []string
	for i := range t.Zones {
		z := &t.Zones[i]
		if shapeSignedDist(&z.Shape, xMM, yMM) > tol+1e-9 {
			continue
		}
		best.Hits++
		sum += z.V
		names = append(names, strings.TrimPrefix(z.Name, "Feld "))
		ref := math.Hypot(xMM-z.Ref[0], yMM-z.Ref[1])
		if best.Zone < 0 || z.V > best.Value || (z.V == best.Value && ref < bestRef) {
			best.Value, best.Zone, best.ZoneName = z.V, i, z.Name
			bestRef = ref
		}
	}
	if best.Zone < 0 {
		bestRef = math.Hypot(xMM, yMM)
	} else if method == GlueckLochrandSumme && best.Hits > 1 {
		best.Value = sum
		best.ZoneName = strings.Join(names, " + ")
	}
	best.CenterDistance = math.Round(bestRef*100*10) / 10
	return best
}

// method: gültige Methode oder Vorschlag der Scheibe.
func (t *GlueckTarget) method(m string) string {
	if ValidGlueckMethod(m) {
		return m
	}
	return t.Scoring
}

// WorstTeilerGlueck: schlechtester Teiler, der zu einem Punktwert passt
// (manuelle Erfassung ohne Koordinaten). Für 0 Punkte: 5 mm außerhalb der
// Scheibe, sonst der größte Abstand eines Punktes des schlechtesten Ziels mit
// diesem Wert zu seinem Bezugspunkt (plus Kaliber/2 bei Lochrand-Wertung).
// ok=false, wenn es kein Ziel mit diesem Wert gibt.
func (t *GlueckTarget) WorstTeilerGlueck(value int, caliberMM float64, method string) (float64, bool) {
	tol := 0.0
	if t.method(method) != GlueckZentrum {
		tol = caliberMM / 2
	}
	if value == 0 {
		return math.Round((t.LimitR+5)*100*10) / 10, true
	}
	worst, found := 0.0, false
	for i := range t.Zones {
		z := &t.Zones[i]
		if z.V != value {
			continue
		}
		found = true
		d := shapeMaxDist(&z.Shape, z.Ref[0], z.Ref[1]) + tol
		worst = math.Max(worst, d)
	}
	return math.Round(worst*100*10) / 10, found
}

// ---------------------------------------------------------------------------
// Geometrie
// ---------------------------------------------------------------------------

// shapeSignedDist: Abstand von (x,y) zum Rand der Form, negativ = innen.
func shapeSignedDist(s *GShape, x, y float64) float64 {
	switch s.K {
	case "c":
		return math.Hypot(x-s.X, y-s.Y) - s.R
	case "p":
		d := math.Inf(1)
		n := len(s.Pts)
		inside := false
		for i, j := 0, n-1; i < n; j, i = i, i+1 {
			a, b := s.Pts[j], s.Pts[i]
			d = math.Min(d, segDist(x, y, a, b))
			if (b[1] > y) != (a[1] > y) &&
				x < (a[0]-b[0])*(y-b[1])/(a[1]-b[1])+b[0] {
				inside = !inside
			}
		}
		if inside {
			return -d
		}
		return d
	}
	return math.Inf(1)
}

func segDist(x, y float64, a, b [2]float64) float64 {
	dx, dy := b[0]-a[0], b[1]-a[1]
	l2 := dx*dx + dy*dy
	t := 0.0
	if l2 > 0 {
		t = math.Max(0, math.Min(1, ((x-a[0])*dx+(y-a[1])*dy)/l2))
	}
	return math.Hypot(x-(a[0]+t*dx), y-(a[1]+t*dy))
}

// shapeMaxDist: größter Abstand eines Formpunktes zu (x,y).
func shapeMaxDist(s *GShape, x, y float64) float64 {
	switch s.K {
	case "c":
		return math.Hypot(x-s.X, y-s.Y) + s.R
	case "p", "l":
		m := 0.0
		for _, p := range s.Pts {
			m = math.Max(m, math.Hypot(p[0]-x, p[1]-y))
		}
		return m
	}
	return 0
}

// shapeExtent: größter Abstand eines Formpunktes zur Scheibenmitte.
func shapeExtent(s *GShape) float64 { return shapeMaxDist(s, 0, 0) }

// ---------------------------------------------------------------------------
// Bausteine
// ---------------------------------------------------------------------------

func gCircle(x, y, r float64, fill string) GShape {
	return GShape{K: "c", X: x, Y: y, R: r, Fill: fill, Stroke: "#333", SW: 0.3}
}

func gPoly(pts [][2]float64, fill string) GShape {
	return GShape{K: "p", Pts: pts, Fill: fill, Stroke: "#333", SW: 0.3}
}

func gText(x, y float64, text string, fs float64, fill string) *GShape {
	return &GShape{K: "t", X: x, Y: y, Text: text, FS: fs, Fill: fill}
}

// starPts: Stern mit n Zacken, Spitze nach oben.
func starPts(cx, cy, ro, ri float64, n int) [][2]float64 {
	pts := make([][2]float64, 0, 2*n)
	for i := 0; i < 2*n; i++ {
		r := ro
		if i%2 == 1 {
			r = ri
		}
		a := math.Pi/2 + float64(i)*math.Pi/float64(n)
		pts = append(pts, [2]float64{cx + r*math.Cos(a), cy + r*math.Sin(a)})
	}
	return pts
}

// eggPts: Ei (oben schmaler), gedreht um rotDeg (gegen den Uhrzeigersinn).
func eggPts(cx, cy, rx, ry, rotDeg float64) [][2]float64 {
	const n = 40
	rot := rotDeg * math.Pi / 180
	pts := make([][2]float64, 0, n)
	for i := 0; i < n; i++ {
		t := 2 * math.Pi * float64(i) / n
		x := rx * math.Cos(t) * (1 - 0.18*math.Sin(t))
		y := ry * math.Sin(t)
		pts = append(pts, [2]float64{
			cx + x*math.Cos(rot) - y*math.Sin(rot),
			cy + x*math.Sin(rot) + y*math.Cos(rot),
		})
	}
	return pts
}

// ellipsePts: Ellipse als Polygon.
func ellipsePts(cx, cy, rx, ry float64) [][2]float64 {
	const n = 36
	pts := make([][2]float64, 0, n)
	for i := 0; i < n; i++ {
		t := 2 * math.Pi * float64(i) / n
		pts = append(pts, [2]float64{cx + rx*math.Cos(t), cy + ry*math.Sin(t)})
	}
	return pts
}

// crescentPts: Mondsichel = Kreis (cx,cy,R) ohne Kreis (cx+dx,cy+dy,r2).
// Die beiden Kreise müssen sich schneiden.
func crescentPts(cx, cy, R, dx, dy, r2 float64) [][2]float64 {
	const n = 48
	d := math.Hypot(dx, dy)
	phi := math.Atan2(dy, dx)
	th := math.Acos((R*R + d*d - r2*r2) / (2 * R * d))
	var pts [][2]float64
	// äußerer Bogen auf dem großen Kreis, von der Schneidekreis-Seite weg
	for i := 0; i <= n; i++ {
		a := phi + th + (2*math.Pi-2*th)*float64(i)/n
		pts = append(pts, [2]float64{cx + R*math.Cos(a), cy + R*math.Sin(a)})
	}
	// innerer Bogen auf dem Schneidekreis zurück (durch die Seite zur Mitte)
	ccx, ccy := cx+dx, cy+dy
	b0 := math.Atan2(pts[n][1]-ccy, pts[n][0]-ccx)
	b1 := math.Atan2(pts[0][1]-ccy, pts[0][0]-ccx)
	for b1 > b0 {
		b1 -= 2 * math.Pi
	}
	// Richtung so wählen, dass der Bogen über phi+pi (zur Mitte hin) läuft
	mid := (b0 + b1) / 2
	if math.Cos(mid-(phi+math.Pi)) < 0 {
		b1 += 2 * math.Pi
	}
	for i := 1; i < n; i++ {
		a := b0 + (b1-b0)*float64(i)/n
		pts = append(pts, [2]float64{ccx + r2*math.Cos(a), ccy + r2*math.Sin(a)})
	}
	return pts
}

// sectorPts: Ringsektor r1..r2, Winkel a0..a1 (Grad, mathematisch).
func sectorPts(r1, r2, a0, a1 float64) [][2]float64 {
	const steps = 6
	var pts [][2]float64
	for i := 0; i <= steps; i++ {
		a := (a0 + (a1-a0)*float64(i)/steps) * math.Pi / 180
		pts = append(pts, [2]float64{r2 * math.Cos(a), r2 * math.Sin(a)})
	}
	for i := steps; i >= 0; i-- {
		a := (a0 + (a1-a0)*float64(i)/steps) * math.Pi / 180
		pts = append(pts, [2]float64{r1 * math.Cos(a), r1 * math.Sin(a)})
	}
	return pts
}

func centroid(pts [][2]float64) [2]float64 {
	var x, y float64
	for _, p := range pts {
		x += p[0]
		y += p[1]
	}
	return [2]float64{x / float64(len(pts)), y / float64(len(pts))}
}

// zone: Ziel mit Wert und (bei Bedarf) aufgedrucktem Wert in der Mitte.
func zone(s GShape, v int, name string, label bool, labelFS float64, labelFill string) GZone {
	z := GZone{Shape: s, V: v, Name: name}
	if s.K == "c" {
		z.Ref = [2]float64{s.X, s.Y}
	} else {
		z.Ref = centroid(s.Pts)
	}
	if label {
		z.Label = gText(z.Ref[0], z.Ref[1], fmt.Sprint(v), labelFS, labelFill)
	}
	return z
}

// ---------------------------------------------------------------------------
// Scheiben (Vollgröße; die halbe Größe entsteht durch scaleGlueck)
// ---------------------------------------------------------------------------

const paper = "#f4f1ea"

// paperBg: Hintergrund über den ganzen Blendenausschnitt (keine Kante bei
// r 69,75 mm, die es auf dem leeren Band nicht gibt). Bleibt bei der halben
// Größe unverkleinert (siehe scaleGlueck).
func paperBg() GShape {
	return GShape{K: "c", R: GlueckWindowR, Fill: paper}
}

func glueckChristbaum() GlueckTarget {
	t := GlueckTarget{Key: "christbaum", Name: "Christbaum", Scoring: GlueckLochrandBest}
	t.Bg = []GShape{paperBg(),
		{K: "p", Pts: [][2]float64{{-7, -38}, {7, -38}, {7, -52}, {-7, -52}}, Fill: "#6d4c41", Stroke: "#333", SW: 0.3},
	}
	green := []string{"#2e7d32", "#388e3c", "#43a047"}
	tiers := [][][2]float64{
		{{-46, -38}, {46, -38}, {0, 8}},
		{{-36, -12}, {36, -12}, {0, 28}},
		{{-26, 12}, {26, 12}, {0, 46}},
	}
	for i, p := range tiers {
		z := zone(gPoly(p, green[i]), 1, "Baum", false, 0, "")
		z.Ref = [2]float64{0, 0}
		t.Zones = append(t.Zones, z)
	}
	// Baum-Wert einmal gut lesbar aufdrucken
	t.Fg = append(t.Fg, *gText(36, -34, "1", 4.5, "#c8e6c9"))
	balls := []struct {
		x, y, r float64
		v       int
		c       string
	}{
		{-30, -30, 6, 3, "#c62828"}, {22, -28, 6, 3, "#1565c0"},
		{0, -21, 5, 5, "#f9a825"}, {-26, -14, 5, 4, "#6a1b9a"},
		{-12, -4, 5, 5, "#00838f"}, {16, 0, 4.5, 6, "#c62828"},
		{-8, 16, 4.5, 6, "#1565c0"}, {12, 26, 4, 8, "#6a1b9a"},
		{-4, 36, 3.5, 9, "#c62828"},
	}
	for _, b := range balls {
		t.Zones = append(t.Zones, zone(gCircle(b.x, b.y, b.r, b.c), b.v, "Kugel", true, b.r*1.1, "#fff"))
	}
	t.Zones = append(t.Zones, zone(gPoly(starPts(0, 53, 9.5, 4, 5), "#ffd600"), 10, "Stern", true, 4, "#5d4037"))
	return t
}

func glueckSonneMondSterne() GlueckTarget {
	t := GlueckTarget{Key: "sonne-mond-sterne", Name: "Sonne, Mond und Sterne", Scoring: GlueckLochrandBest}
	sky := paperBg()
	sky.Fill = "#1a237e"
	t.Bg = []GShape{sky}
	// Sonnenstrahlen (1 Punkt), darüber die Sonne (2 Punkte)
	sx, sy := -30.0, 26.0
	for i := 0; i < 12; i++ {
		a := float64(i) * math.Pi / 6
		da := math.Pi / 18
		p := [][2]float64{
			{sx + 14*math.Cos(a-da), sy + 14*math.Sin(a-da)},
			{sx + 24*math.Cos(a), sy + 24*math.Sin(a)},
			{sx + 14*math.Cos(a+da), sy + 14*math.Sin(a+da)},
		}
		z := zone(gPoly(p, "#ffb300"), 1, "Sonnenstrahl", false, 0, "")
		z.Ref = [2]float64{sx, sy}
		t.Zones = append(t.Zones, z)
	}
	t.Zones = append(t.Zones, zone(gCircle(sx, sy, 15, "#ffca28"), 2, "Sonne", true, 9, "#bf360c"))
	moon := zone(gPoly(crescentPts(30, 24, 17, 8, 5, 14.5), "#fff59d"), 5, "Mond", false, 0, "")
	moon.Label = gText(19, 15, "5", 6, "#1a237e")
	t.Zones = append(t.Zones, moon)
	stars := []struct {
		x, y, ro float64
		v        int
	}{
		{-40, -22, 9, 6}, {22, -20, 8, 7}, {-8, -38, 7, 8},
		{44, -30, 6, 9}, {-14, -4, 6, 9},
		{2, 6, 5, 10}, {12, -52, 5, 10}, {-52, -4, 5, 10},
	}
	for _, s := range stars {
		t.Zones = append(t.Zones, zone(gPoly(starPts(s.x, s.y, s.ro, s.ro*0.42, 5), "#fff176"), s.v, "Stern", true, s.ro*0.55, "#1a237e"))
	}
	return t
}

func glueckOstereier() GlueckTarget {
	t := GlueckTarget{Key: "ostereier", Name: "Ostereier", Scoring: GlueckLochrandBest}
	grass := paperBg()
	grass.Fill = "#e8f5e9"
	t.Bg = []GShape{grass,
		{K: "p", Pts: ellipsePts(0, -32, 52, 15), Fill: "#a1887f", Stroke: "#5d4037", SW: 0.4},
	}
	eggs := []struct {
		x, y, rx, ry, rot float64
		v                 int
		c                 string
	}{
		{-30, -18, 10, 14, -15, 3, "#e57373"}, {-8, -14, 11, 15, 5, 2, "#64b5f6"},
		{16, -18, 10, 14, 12, 3, "#81c784"}, {37, -14, 8, 11, -20, 5, "#ba68c8"},
		{-38, 10, 6, 8, 10, 7, "#aed581"}, {-20, 14, 8, 11, 10, 6, "#ffb74d"},
		{6, 16, 9, 12, -8, 4, "#4dd0e1"}, {28, 18, 6, 8, 15, 8, "#f06292"},
		{0, 44, 5, 6.5, 0, 10, "#ffd600"},
	}
	for _, e := range eggs {
		name := "Ei"
		if e.v == 10 {
			name = "goldenes Ei"
		}
		t.Zones = append(t.Zones, zone(gPoly(eggPts(e.x, e.y, e.rx, e.ry, e.rot), e.c), e.v, name, true, e.rx*0.9, "#fff"))
	}
	// Vordere Nestkante über den unteren Eiern
	t.Fg = []GShape{{K: "l", Pts: [][2]float64{{-52, -32}, {-30, -42}, {0, -46}, {30, -42}, {52, -32}}, Stroke: "#5d4037", SW: 1.2}}
	return t
}

func glueckLuftballons() GlueckTarget {
	t := GlueckTarget{Key: "luftballons", Name: "Luftballons", Scoring: GlueckLochrandBest}
	sky := paperBg()
	sky.Fill = "#e3f2fd"
	t.Bg = []GShape{sky}
	balloons := []struct {
		x, y, rx float64
		v        int
		c        string
	}{
		{-34, 22, 11, 2, "#e53935"}, {-10, 34, 10, 3, "#1e88e5"},
		{14, 38, 9, 4, "#fdd835"}, {36, 20, 9, 5, "#43a047"},
		{2, 12, 8, 5, "#fb8c00"}, {-26, -2, 8, 6, "#8e24aa"},
		{24, -2, 7, 7, "#ec407a"}, {-6, -14, 6, 8, "#00acc1"},
		{16, -22, 5, 10, "#ffd600"},
	}
	for _, b := range balloons {
		ry := b.rx * 1.2
		// Schnur (Deko, unter den Ballons) zum gemeinsamen Knoten unten
		t.Bg = append(t.Bg, GShape{K: "l", Pts: [][2]float64{{b.x, b.y - ry}, {(b.x + 0) / 2, (b.y - ry - 58) / 2}, {0, -58}}, Stroke: "#555", SW: 0.4})
		t.Zones = append(t.Zones, zone(gPoly(ellipsePts(b.x, b.y, b.rx, ry), b.c), b.v, "Ballon", true, b.rx*0.9, "#fff"))
	}
	return t
}

// lcg: eigener Zufallsgenerator, damit die Feldwerte für immer gleich bleiben
// (gedruckte Scheibe und Wertung müssen übereinstimmen).
type lcg uint32

func (l *lcg) next() uint32 {
	*l = lcg(uint32(*l)*1664525 + 1013904223)
	return uint32(*l) >> 8
}

// schachWerte: Werte 1..10 für n*n Felder – niedrige Werte häufiger
// (Gewicht 11-v), mindestens eine 10, feste Mischung je Brettgröße.
func schachWerte(n int) []int {
	cells := n * n
	weights := 0
	for v := 1; v <= 10; v++ {
		weights += 11 - v
	}
	vals := make([]int, 0, cells)
	for v := 10; v >= 1; v-- {
		c := int(math.Round(float64(cells*(11-v)) / float64(weights)))
		if c < 1 {
			c = 1
		}
		for i := 0; i < c && len(vals) < cells; i++ {
			vals = append(vals, v)
		}
	}
	for len(vals) < cells {
		vals = append(vals, 1)
	}
	r := lcg(uint32(n) * 7919)
	for i := len(vals) - 1; i > 0; i-- {
		j := int(r.next() % uint32(i+1))
		vals[i], vals[j] = vals[j], vals[i]
	}
	return vals
}

func glueckSchach(n int) GlueckTarget {
	t := GlueckTarget{
		Key:     fmt.Sprintf("schach-%dx%d", n, n),
		Name:    fmt.Sprintf("Schachbrett %d×%d", n, n),
		Scoring: GlueckZentrum,
	}
	t.Bg = []GShape{paperBg()}
	const side = 98.0 // Halbdiagonale 69,3 mm < 69,75 mm
	cell := side / float64(n)
	vals := schachWerte(n)
	for row := 0; row < n; row++ {
		for col := 0; col < n; col++ {
			x0 := -side/2 + float64(col)*cell
			y1 := side/2 - float64(row)*cell
			fill, txt := "#f0d9b5", "#5d4037"
			if (row+col)%2 == 1 {
				fill, txt = "#b58863", "#fff"
			}
			s := GShape{K: "p", Pts: [][2]float64{{x0, y1}, {x0 + cell, y1}, {x0 + cell, y1 - cell}, {x0, y1 - cell}}, Fill: fill}
			name := fmt.Sprintf("Feld %c%d", 'A'+col, n-row)
			t.Zones = append(t.Zones, zone(s, vals[row*n+col], name, true, cell*0.45, txt))
		}
	}
	t.Fg = []GShape{{K: "p", Pts: [][2]float64{{-side / 2, side / 2}, {side / 2, side / 2}, {side / 2, -side / 2}, {-side / 2, -side / 2}}, Stroke: "#333", SW: 0.5}}
	return t
}

// Dartscheibe: Proportionen wie beim Steeldart, Bull und Doppel-/Triple-Ring
// aber etwas breiter, damit sie mit 4,5 mm Kaliber treffbar bleiben.
var dartNumbers = []int{20, 1, 18, 4, 13, 6, 10, 15, 2, 17, 3, 19, 7, 16, 8, 11, 14, 9, 12, 5}

// dartGeom: Radien einer Dartscheibe (mm) und Farben.
type dartGeom struct {
	bull, outerBull, tripleIn, triple, doubleIn, double             float64
	light, dark, ringLight, ringDark, bullFill, outerBullFill, line string
}

// dartZones: Segmente (Single/Triple/Double) und Bull einer Dartscheibe.
func dartZones(g dartGeom) []GZone {
	var zs []GZone
	for i, num := range dartNumbers {
		mid := 90 - float64(i)*18 // 20 oben, im Uhrzeigersinn
		a0, a1 := mid-9, mid+9
		single, ring := g.light, g.ringLight
		if i%2 == 0 {
			single, ring = g.dark, g.ringDark
		}
		add := func(r1, r2 float64, mult int, fill, prefix string) {
			s := GShape{K: "p", Pts: sectorPts(r1, r2, a0, a1), Fill: fill, Stroke: g.line, SW: 0.2}
			zs = append(zs, GZone{Shape: s, V: num * mult, Name: fmt.Sprintf("%s%d", prefix, num)})
		}
		add(g.outerBull, g.tripleIn, 1, single, "S")
		add(g.tripleIn, g.triple, 3, ring, "T")
		add(g.triple, g.doubleIn, 1, single, "S")
		add(g.doubleIn, g.double, 2, ring, "D")
	}
	return append(zs,
		GZone{Shape: GShape{K: "c", R: g.outerBull, Fill: g.outerBullFill, Stroke: g.line, SW: 0.2}, V: 25, Name: "Single Bull"},
		GZone{Shape: GShape{K: "c", R: g.bull, Fill: g.bullFill, Stroke: g.line, SW: 0.2}, V: 50, Name: "Bullseye"},
	)
}

// dartNumberLabels: Segmentzahlen auf Radius r.
func dartNumberLabels(r, fs float64, fill func(i int) string) []GShape {
	var out []GShape
	for i, num := range dartNumbers {
		a := (90 - float64(i)*18) * math.Pi / 180
		out = append(out, *gText(r*math.Cos(a), r*math.Sin(a), fmt.Sprint(num), fs, fill(i)))
	}
	return out
}

func glueckDart() GlueckTarget {
	t := GlueckTarget{Key: "dart", Name: "Dartscheibe", Scoring: GlueckZentrum}
	black := paperBg()
	black.Fill = "#212121"
	t.Bg = []GShape{black}
	t.Zones = dartZones(dartGeom{
		bull: 2.5, outerBull: 6.5, tripleIn: 37, triple: 42, doubleIn: 61, double: 66,
		light: "#f5e6c8", dark: "#1b1b1b", ringLight: "#2e7d32", ringDark: "#c62828",
		bullFill: "#c62828", outerBullFill: "#2e7d32", line: "#9e9e9e",
	})
	t.Fg = dartNumberLabels(67.9, 3.2, func(int) string { return "#fff" })
	return t
}

// scaleGlueck: verkleinerte Kopie (halbe Größe).
func scaleGlueck(t GlueckTarget, f float64) GlueckTarget {
	ss := func(s GShape) GShape {
		s.X *= f
		s.Y *= f
		s.R *= f
		s.SW *= f
		s.FS *= f
		if s.Pts != nil {
			p := make([][2]float64, len(s.Pts))
			for i, q := range s.Pts {
				p[i] = [2]float64{q[0] * f, q[1] * f}
			}
			s.Pts = p
		}
		return s
	}
	out := t
	out.LimitR = t.LimitR * f
	out.Bg, out.Fg, out.Zones = nil, nil, nil
	for _, s := range t.Bg {
		switch {
		case s.K == "c" && IsGlueckWindowFill(&s):
			out.Bg = append(out.Bg, s) // Hintergrund füllt weiter den Ausschnitt
		case IsGlueckWindowFill(&s):
			// Boden (windowBelow): Höhe mitskalieren, Breite bleibt der Ausschnitt
			g := s
			g.Pts = windowBelow(s.Pts[0][1] * f)
			out.Bg = append(out.Bg, g)
		default:
			out.Bg = append(out.Bg, ss(s))
		}
	}
	for _, s := range t.Fg {
		out.Fg = append(out.Fg, ss(s))
	}
	for _, z := range t.Zones {
		z.Shape = ss(z.Shape)
		z.Ref = [2]float64{z.Ref[0] * f, z.Ref[1] * f}
		if z.Label != nil {
			l := ss(*z.Label)
			z.Label = &l
		}
		out.Zones = append(out.Zones, z)
	}
	return out
}

// GlueckBaseNo: Scheibennummern 101.. (voll) und 201.. (halb).
const (
	GlueckVollBase = 100
	GlueckHalbBase = 200
	// Vordrucke: gedruckte Karten (Best.-Nr. auf der Karte), siehe glueck_vordruck.go
	GlueckVordruckBase = 300
	// Spielscheiben (Kachel Spiele): Ringe 1..6 im Spiegel der LG-/LP-Scheibe
	GlueckSpielBase = 400
)

var glueckCatalog map[int]*GlueckTarget

// GlueckCatalog: alle Glücksscheiben nach Scheibennummer.
func GlueckCatalog() map[int]*GlueckTarget {
	if glueckCatalog != nil {
		return glueckCatalog
	}
	designs := []GlueckTarget{
		glueckChristbaum(),      // 101 / 201
		glueckSonneMondSterne(), // 102 / 202
		glueckOstereier(),       // 103 / 203
		glueckLuftballons(),     // 104 / 204
		glueckSchach(7),         // 105 / 205
		glueckSchach(8),         // 106 / 206
		glueckSchach(9),         // 107 / 207
		glueckSchach(10),        // 108 / 208
		glueckDart(),            // 109 / 209
		glueckHalloween(),       // 110 / 210
		glueckFlaschen(),        // 111 / 211
		glueckBlumen(),          // 112 / 212
		glueckGeldscheine(),     // 113 / 213
	}
	m := make(map[int]*GlueckTarget, 2*len(designs)+16)
	for i, d := range designs {
		d.LimitR = GlueckLimitR
		d.Source = "eigen"
		d.Orient = true
		voll := d
		voll.No = GlueckVollBase + i + 1
		voll.Size = "voll"
		halb := scaleGlueck(d, 0.5)
		halb.No = GlueckHalbBase + i + 1
		halb.Size = "halb"
		m[voll.No] = &voll
		m[halb.No] = &halb
	}
	for i, d := range glueckVordrucke() {
		d.No = GlueckVordruckBase + i + 1
		d.Source = "vordruck"
		m[d.No] = &d
	}
	for i, d := range glueckSpielscheiben() {
		d.No = GlueckSpielBase + i + 1
		d.Source = "spiel"
		m[d.No] = &d
	}
	for _, t := range m {
		if t.WindowR == 0 {
			t.WindowR = GlueckWindowR
		}
		t.MinV, t.MaxV = t.Zones[0].V, t.Zones[0].V
		for _, z := range t.Zones {
			t.MinV, t.MaxV = min(t.MinV, z.V), max(t.MaxV, z.V)
		}
	}
	glueckCatalog = m
	return m
}

// GlueckList: Katalog sortiert nach Nummer (für Auswahllisten).
func GlueckList() []*GlueckTarget {
	c := GlueckCatalog()
	out := make([]*GlueckTarget, 0, len(c))
	for _, t := range c {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].No < out[j].No })
	return out
}

// ---------------------------------------------------------------------------
// Weitere Motive (110–113 / 210–213): Halloween, Flaschenschießen, Blumen,
// Geldscheine. Neue Motive immer HINTEN an designs anhängen – die Nummern
// der vorhandenen Scheiben dürfen sich nicht verschieben.
// ---------------------------------------------------------------------------

// rotPt: Abbildung lokaler Koordinaten (x, y) um (cx, cy), gedreht um deg.
func rotPt(cx, cy, deg float64) func(x, y float64) [2]float64 {
	a := deg * math.Pi / 180
	c, s := math.Cos(a), math.Sin(a)
	return func(x, y float64) [2]float64 { return [2]float64{cx + x*c - y*s, cy + x*s + y*c} }
}

// rectPts: gedrehtes Rechteck um (cx, cy).
func rectPts(cx, cy, w, h, deg float64) [][2]float64 {
	T := rotPt(cx, cy, deg)
	return [][2]float64{T(-w/2, -h/2), T(w/2, -h/2), T(w/2, h/2), T(-w/2, h/2)}
}

// IsGlueckWindowFill: Hintergrundfläche, die bis an den Rand des
// Blendenausschnitts reicht (ganzer Kreis oder Boden aus windowBelow).
// Bleibt bei der halben Größe so breit wie der Ausschnitt und entfällt beim
// Druck "ohne Hintergrund".
func IsGlueckWindowFill(s *GShape) bool {
	if s.Stroke != "" {
		return false
	}
	switch s.K {
	case "c":
		return s.X == 0 && s.Y == 0 && math.Abs(s.R-GlueckWindowR) < 1e-9
	case "p":
		if len(s.Pts) < 3 {
			return false
		}
		for _, p := range s.Pts {
			if math.Abs(math.Hypot(p[0], p[1])-GlueckWindowR) > 1e-6 {
				return false
			}
		}
		return true
	}
	return false
}

// windowBelow: Teil des Blendenausschnitts unterhalb von y0 (Boden).
func windowBelow(y0 float64) [][2]float64 {
	R := GlueckWindowR
	x := math.Sqrt(R*R - y0*y0)
	a0, a1 := math.Atan2(y0, -x), math.Atan2(y0, x)
	const n = 48
	pts := make([][2]float64, 0, n+1)
	for i := 0; i <= n; i++ {
		a := a0 + (a1-a0)*float64(i)/n
		pts = append(pts, [2]float64{R * math.Cos(a), R * math.Sin(a)})
	}
	return pts
}

// flowerPts: Blüte mit n Blütenblättern; depth = Einschnitt (0..1),
// p < 1 runde, p > 1 spitze Blätter.
func flowerPts(cx, cy, r float64, n int, depth, p, rotDeg float64) [][2]float64 {
	m := max(72, 9*n)
	rot := rotDeg * math.Pi / 180
	pts := make([][2]float64, 0, m)
	for i := 0; i < m; i++ {
		a := 2 * math.Pi * float64(i) / float64(m)
		rr := r * ((1 - depth) + depth*math.Pow(math.Abs(math.Cos(float64(n)*(a-rot)/2)), p))
		pts = append(pts, [2]float64{cx + rr*math.Cos(a), cy + rr*math.Sin(a)})
	}
	return pts
}

// batPts: Fledermaus, Spannweite 2·s.
func batPts(cx, cy, s float64) [][2]float64 {
	u := [][2]float64{
		{-1, 0.3}, {-0.75, 0.05}, {-0.55, 0.2}, {-0.4, -0.05}, {-0.2, 0.1}, {-0.08, -0.25}, {0, -0.1},
		{0.08, -0.25}, {0.2, 0.1}, {0.4, -0.05}, {0.55, 0.2}, {0.75, 0.05}, {1, 0.3},
		{0.5, 0.38}, {0.15, 0.25}, {0.1, 0.42}, {0.05, 0.3}, {-0.05, 0.3}, {-0.1, 0.42}, {-0.15, 0.25}, {-0.5, 0.38},
	}
	pts := make([][2]float64, len(u))
	for i, q := range u {
		pts[i] = [2]float64{cx + q[0]*s, cy + q[1]*s}
	}
	return pts
}

func glueckHalloween() GlueckTarget {
	t := GlueckTarget{Key: "halloween", Name: "Halloween", Scoring: GlueckLochrandBest}
	night := paperBg()
	night.Fill = "#4a2c5e"
	t.Bg = []GShape{night, {K: "p", Pts: windowBelow(-44), Fill: "#2e1d3a"}}
	// Kürbis aus fünf Rippen (1 Punkt), außen nach innen gezeichnet
	lobes := []struct{ x, y, rx, ry float64 }{
		{-36, -8, 18, 29}, {36, -8, 18, 29}, {-20, -6, 24, 35}, {20, -6, 24, 35}, {0, -5, 30, 38},
	}
	cols := []string{"#e65100", "#e65100", "#ef6c00", "#ef6c00", "#f57c00"}
	for i, l := range lobes {
		z := zone(gPoly(ellipsePts(l.x, l.y, l.rx, l.ry), cols[i]), 1, "Kürbis", false, 0, "")
		z.Ref = [2]float64{0, -5}
		t.Zones = append(t.Zones, z)
	}
	t.Fg = append(t.Fg, *gText(-42, -16, "1", 5, "#ffe0b2"))
	stem := zone(gPoly([][2]float64{{-5, 30}, {5, 30}, {6, 41}, {10, 47}, {5, 48}, {-1, 42}, {-5, 41}}, "#558b2f"), 3, "Stiel", false, 0, "")
	stem.Label = gText(0, 36, "3", 3.5, "#fff")
	t.Zones = append(t.Zones, stem)
	// Geschnitztes Gesicht (leuchtet)
	glow, edge := "#ffca28", "#8d4a00"
	carve := func(pts [][2]float64, v int, name string, fs float64) GZone {
		z := zone(GShape{K: "p", Pts: pts, Fill: glow, Stroke: edge, SW: 0.5}, v, name, true, fs, "#5d2a00")
		return z
	}
	t.Zones = append(t.Zones,
		carve([][2]float64{{-22, 6}, {-8, 6}, {-15, 19}}, 8, "Auge", 5),
		carve([][2]float64{{8, 6}, {22, 6}, {15, 19}}, 8, "Auge", 5),
		carve([][2]float64{{-4, -4}, {4, -4}, {0, 3}}, 10, "Nase", 3.2),
	)
	mouth := carve([][2]float64{
		{-26, -8}, {-16, -10}, {-12, -10}, {-9, -16}, {-6, -10.5}, {6, -10.5}, {9, -16}, {12, -10}, {16, -10}, {26, -8},
		{22, -15}, {15, -21}, {4, -24.5}, {0, -18}, {-4, -24.5}, {-15, -21}, {-22, -15},
	}, 5, "Mund", 4.5)
	mouth.Ref = [2]float64{0, -15}
	mouth.Label = gText(-17, -14, "5", 4.5, "#5d2a00")
	t.Zones = append(t.Zones, mouth)
	// Vollmond und Fledermäuse
	t.Zones = append(t.Zones, zone(gCircle(-40, 38, 10, "#f5e6a8"), 4, "Mond", true, 6, "#4a2c5e"))
	for _, b := range []struct{ x, y, s float64 }{{30, 46, 10}, {48, 32, 8}} {
		z := zone(gPoly(batPts(b.x, b.y, b.s), "#120c18"), 6, "Fledermaus", false, 0, "")
		z.Ref = [2]float64{b.x, b.y + 0.1*b.s}
		z.Label = gText(b.x, b.y+0.12*b.s, "6", b.s*0.3, "#fff")
		t.Zones = append(t.Zones, z)
	}
	return t
}

// bottlePts: Flasche, Boden bei yb, Breite w, Höhe h.
func bottlePts(x, yb, w, h float64) [][2]float64 {
	neck, body, sh := w*0.36, h*0.58, h*0.14
	return [][2]float64{
		{x - w/2, yb}, {x + w/2, yb}, {x + w/2, yb + body}, {x + w*0.38, yb + body + sh*0.55},
		{x + neck/2, yb + body + sh}, {x + neck/2, yb + h}, {x - neck/2, yb + h},
		{x - neck/2, yb + body + sh}, {x - w*0.38, yb + body + sh*0.55}, {x - w/2, yb + body},
	}
}

func glueckFlaschen() GlueckTarget {
	t := GlueckTarget{Key: "flaschen", Name: "Flaschenschießen", Scoring: GlueckLochrandBest}
	sky := paperBg()
	sky.Fill = "#fbe3b4"
	wood, woodDark, plank := "#8d6e63", "#4e342e", "#a1887f"
	t.Bg = []GShape{sky,
		{K: "c", X: 46, Y: 48, R: 9, Fill: "#ffcc80"}, // Sonne
		{K: "p", Pts: windowBelow(-46), Fill: "#d7a86e"},
	}
	// Zaun: drei Pfosten, oberes Brett (y 6..10) und Strebe auf halber Höhe (y -26..-22)
	for _, x := range []float64{-56, -20, 16} {
		t.Bg = append(t.Bg, GShape{K: "p", Pts: [][2]float64{{x - 2.5, -52}, {x + 2.5, -52}, {x + 2.5, 14}, {x, 16}, {x - 2.5, 14}}, Fill: wood, Stroke: woodDark, SW: 0.4})
	}
	for _, y := range []float64{6, -26} {
		t.Bg = append(t.Bg, GShape{K: "p", Pts: [][2]float64{{-66, y}, {32, y}, {32, y + 4}, {-66, y + 4}}, Fill: plank, Stroke: woodDark, SW: 0.4})
	}
	// Wasserfass
	t.Bg = append(t.Bg,
		GShape{K: "p", Pts: [][2]float64{{34, -48}, {56, -48}, {58.5, -32}, {56, -16}, {34, -16}, {31.5, -32}}, Fill: wood, Stroke: woodDark, SW: 0.4},
		GShape{K: "l", Pts: [][2]float64{{33, -42}, {57, -42}}, Stroke: "#37474f", SW: 1.2},
		GShape{K: "l", Pts: [][2]float64{{32, -32}, {58.5, -32}}, Stroke: "#37474f", SW: 1.2},
		GShape{K: "l", Pts: [][2]float64{{33, -21}, {57, -21}}, Stroke: "#37474f", SW: 1.2},
		GShape{K: "p", Pts: ellipsePts(45, -16, 11, 2.2), Fill: "#6d4c41", Stroke: woodDark, SW: 0.4},
	)
	colors := map[byte]string{'g': "#2e7d32", 'b': "#6d4c41", 'a': "#ef8f00", 'u': "#1e88e5", 'c': "#9fd8f0"}
	bottles := []struct {
		x, yb, h, w float64
		v           int
		c           byte
	}{
		// oben auf dem Brett
		{-52, 10, 22, 9, 2, 'g'}, {-40, 10, 26, 10, 1, 'b'}, {-28, 10, 18, 8, 5, 'a'}, {-16, 10, 14, 6, 9, 'u'},
		{-4, 10, 24, 9, 3, 'g'}, {8, 10, 16, 7, 7, 'c'}, {20, 10, 20, 8, 4, 'b'},
		// auf der Strebe
		{-50, -22, 20, 9, 3, 'a'}, {-37, -22, 16, 7, 6, 'g'}, {-24, -22, 24, 10, 1, 'b'}, {-11, -22, 13, 6, 10, 'u'},
		{2, -22, 18, 8, 5, 'c'}, {15, -22, 22, 9, 2, 'g'}, {26, -22, 14, 6, 8, 'a'},
		// auf dem Fass
		{39, -16, 20, 8, 6, 'b'}, {51, -16, 15, 6, 9, 'g'},
	}
	for _, b := range bottles {
		z := zone(gPoly(bottlePts(b.x, b.yb, b.w, b.h), colors[b.c]), b.v, "Flasche", false, 0, "")
		ly := b.yb + b.h*0.29
		z.Ref = [2]float64{b.x, b.yb + b.h*0.4}
		// Etikett (Deko) mit dem Wert
		t.Fg = append(t.Fg, GShape{K: "p", Pts: [][2]float64{{b.x - b.w*0.4, ly - b.h*0.13}, {b.x + b.w*0.4, ly - b.h*0.13}, {b.x + b.w*0.4, ly + b.h*0.13}, {b.x - b.w*0.4, ly + b.h*0.13}}, Fill: "#f5ecd0"})
		z.Label = gText(b.x, ly, fmt.Sprint(b.v), math.Min(b.w*0.55, b.h*0.22), "#3e2723")
		t.Zones = append(t.Zones, z)
	}
	return t
}

func glueckBlumen() GlueckTarget {
	t := GlueckTarget{Key: "blumen", Name: "Blumen", Scoring: GlueckLochrandBest}
	sky := paperBg()
	sky.Fill = "#eef6fb"
	t.Bg = []GShape{sky, {K: "p", Pts: windowBelow(-48), Fill: "#c5e1a5"}}
	stem := func(pts ...[2]float64) {
		t.Bg = append(t.Bg, GShape{K: "l", Pts: pts, Stroke: "#558b2f", SW: 1.4})
	}
	leaf := func(x, y, rot float64) {
		t.Bg = append(t.Bg, GShape{K: "p", Pts: eggPts(x, y, 8, 3.2, rot), Fill: "#66bb6a", Stroke: "#33691e", SW: 0.3})
	}
	stem([2]float64{-30, 18}, [2]float64{-29, -50})
	stem([2]float64{20, 30}, [2]float64{14, -50})
	stem([2]float64{36, -6}, [2]float64{32, -50})
	stem([2]float64{-6, -10}, [2]float64{-6, -50})
	stem([2]float64{-48, -22}, [2]float64{-46, -50})
	stem([2]float64{-6, 42}, [2]float64{0, 20}, [2]float64{8, 0}, [2]float64{8, -50})
	leaf(-22, -26, 30)
	leaf(-13, -36, 150)
	leaf(22, -30, 25)
	leaf(39, -36, 150)
	// Blüte (Blätter, Wert in der Blattkrone) mit Mitte (höherer Wert)
	flower := func(cx, cy, r float64, n int, depth, p, rot float64, fill string, v int, cr float64, cfill string, cv int, fs float64) {
		z := zone(gPoly(flowerPts(cx, cy, r, n, depth, p, rot), fill), v, "Blüte", false, 0, "")
		z.Ref = [2]float64{cx, cy}
		z.Label = gText(cx, cy-(cr+r)/2, fmt.Sprint(v), fs, "#4e342e")
		t.Zones = append(t.Zones, z)
		if cr > 0 {
			lf := "#fff"
			if c, ok := glueckHex(cfill); ok && 0.299*c[0]+0.587*c[1]+0.114*c[2] > 170 {
				lf = "#4e342e" // dunkle Zahl auf heller Mitte
			}
			t.Zones = append(t.Zones, zone(gCircle(cx, cy, cr, cfill), cv, "Blütenmitte", true, cr*1.0, lf))
		}
	}
	flower(-30, 18, 22, 16, 0.35, 1.5, 0, "#fbc02d", 1, 9, "#6d4c41", 3, 4.5)  // Sonnenblume
	flower(20, 30, 15, 14, 0.45, 0.7, 0, "#ffffff", 2, 4.5, "#f9a825", 6, 3.6) // Margerite
	flower(36, -6, 12, 5, 0.5, 0.5, 90, "#f48fb1", 5, 3.2, "#fff59d", 8, 3.2)  // Kirschblüte
	flower(-48, -22, 7, 5, 0.5, 0.5, 90, "#64b5f6", 6, 2, "#fff176", 10, 2.4)  // Vergissmeinnicht
	flower(-6, 42, 8, 6, 0.4, 1, 0, "#9575cd", 7, 2.5, "#ffee58", 9, 2.6)      // Aster
	// Tulpe
	tulip := make([][2]float64, 0, 10)
	for _, q := range [][2]float64{{-6, 6}, {-3, 2}, {0, 7}, {3, 2}, {6, 6}, {5, -2}, {3, -6}, {0, -7}, {-3, -6}, {-5, -2}} {
		tulip = append(tulip, [2]float64{-6 + q[0]*1.4, -10 + q[1]*1.4})
	}
	tz := zone(gPoly(tulip, "#e53935"), 4, "Tulpe", false, 0, "")
	tz.Ref = [2]float64{-6, -10}
	tz.Label = gText(-6, -11, "4", 5, "#fff")
	t.Zones = append(t.Zones, tz)
	return t
}

// glueckHex: "#rrggbb" -> RGB (0..255).
func glueckHex(h string) ([3]float64, bool) {
	var c [3]float64
	if len(h) != 7 || h[0] != '#' {
		return c, false
	}
	for i := 0; i < 3; i++ {
		var v int
		if _, err := fmt.Sscanf(h[1+2*i:3+2*i], "%02x", &v); err != nil {
			return c, false
		}
		c[i] = float64(v)
	}
	return c, true
}

// banknote: Geldschein mit lustigem Porträt; Wert = Dollarbetrag.
func banknote(t *GlueckTarget, cx, cy, w, h, rot float64, v int, look string) {
	T := rotPt(cx, cy, rot)
	paperC, ink, name := "#c5e1a5", "#1b5e20", fmt.Sprintf("%d-Dollar-Schein", v)
	if look == "blüte" {
		paperC, ink, name = "#f8bbd0", "#880e4f", "Falschgeld"
	}
	z := zone(GShape{K: "p", Pts: rectPts(cx, cy, w, h, rot), Fill: paperC, Stroke: ink, SW: 0.4}, v, name, false, 0, "")
	z.Ref = [2]float64{cx, cy}
	text := fmt.Sprintf("$%d", v)
	if look == "blüte" {
		text = "$3"
	}
	lp := T(-w*0.2, 0)
	z.Label = gText(lp[0], lp[1], text, h*0.42, ink)
	t.Zones = append(t.Zones, z)
	in := rectPts(cx, cy, w-2.4, h-2.4, rot)
	t.Fg = append(t.Fg, GShape{K: "p", Pts: in, Stroke: ink, SW: 0.25})
	// Porträt
	r := h * 0.33
	px, py := w*0.24, 0.0
	pc := T(px, py)
	t.Fg = append(t.Fg, GShape{K: "c", X: pc[0], Y: pc[1], R: r, Fill: "#f1f8e9", Stroke: ink, SW: 0.25})
	dot := func(x, y, rr float64) {
		p := T(px+x*r, py+y*r)
		t.Fg = append(t.Fg, GShape{K: "c", X: p[0], Y: p[1], R: rr * r, Fill: ink})
	}
	line := func(sw float64, pts ...[2]float64) {
		q := make([][2]float64, len(pts))
		for i, p := range pts {
			q[i] = T(px+p[0]*r, py+p[1]*r)
		}
		t.Fg = append(t.Fg, GShape{K: "l", Pts: q, Stroke: ink, SW: sw * r})
	}
	poly := func(fill string, pts ...[2]float64) {
		q := make([][2]float64, len(pts))
		for i, p := range pts {
			q[i] = T(px+p[0]*r, py+p[1]*r)
		}
		t.Fg = append(t.Fg, GShape{K: "p", Pts: q, Fill: fill})
	}
	// Grinsen
	smile := make([][2]float64, 0, 9)
	for i := 0; i <= 8; i++ {
		a := math.Pi*(1.15) + math.Pi*0.7*float64(i)/8
		smile = append(smile, [2]float64{0.45 * math.Cos(a), -0.12 + 0.45*math.Sin(a)})
	}
	switch look {
	case "blüte": // schielt
		line(0.08, [2]float64{-0.45, 0.35}, [2]float64{-0.2, 0.1})
		line(0.08, [2]float64{-0.45, 0.1}, [2]float64{-0.2, 0.35})
		line(0.08, [2]float64{0.2, 0.35}, [2]float64{0.45, 0.1})
		line(0.08, [2]float64{0.2, 0.1}, [2]float64{0.45, 0.35})
		line(0.08, smile...)
	case "brille": // Sonnenbrille
		poly(ink, [2]float64{-0.62, 0.38}, [2]float64{-0.06, 0.38}, [2]float64{-0.12, 0.05}, [2]float64{-0.55, 0.05})
		poly(ink, [2]float64{0.06, 0.38}, [2]float64{0.62, 0.38}, [2]float64{0.55, 0.05}, [2]float64{0.12, 0.05})
		line(0.08, smile...)
	case "hut": // Cowboyhut
		poly("#6d4c41", [2]float64{-1.1, 0.72}, [2]float64{1.1, 0.72}, [2]float64{0.55, 0.85}, [2]float64{0.45, 1.25}, [2]float64{-0.45, 1.25}, [2]float64{-0.55, 0.85})
		dot(-0.3, 0.25, 0.09)
		dot(0.3, 0.25, 0.09)
		line(0.08, smile...)
	case "zwinkern":
		dot(-0.3, 0.25, 0.09)
		line(0.08, [2]float64{0.18, 0.25}, [2]float64{0.42, 0.25})
		line(0.08, smile...)
	case "zunge":
		dot(-0.3, 0.25, 0.09)
		dot(0.3, 0.25, 0.09)
		line(0.08, smile...)
		poly("#e57373", [2]float64{-0.12, -0.5}, [2]float64{0.12, -0.5}, [2]float64{0.12, -0.72}, [2]float64{0, -0.8}, [2]float64{-0.12, -0.72})
	default: // Schnurrbart
		dot(-0.3, 0.25, 0.09)
		dot(0.3, 0.25, 0.09)
		poly(ink, [2]float64{-0.5, -0.12}, [2]float64{-0.1, -0.02}, [2]float64{0, -0.1}, [2]float64{0.1, -0.02}, [2]float64{0.5, -0.12}, [2]float64{0.2, -0.22}, [2]float64{0, -0.16}, [2]float64{-0.2, -0.22})
		line(0.08, smile[2:7]...)
	}
}

func glueckGeldscheine() GlueckTarget {
	t := GlueckTarget{Key: "geldscheine", Name: "Geldscheine", Scoring: GlueckLochrandBest}
	table := paperBg()
	table.Fill = "#efe6d2"
	t.Bg = []GShape{table}
	// Je kleiner der Schein, desto mehr ist er wert; die Blüte kostet Punkte.
	notes := []struct {
		x, y, w, h, rot float64
		v               int
		look            string
	}{
		{-24, 31, 44, 20, 8, 1, "bart"}, {28, 31, 38, 17, -10, 2, "zunge"},
		{-38, 4, 32, 14, -12, 5, "zwinkern"}, {12, 7, 30, 13, 12, 10, "bart"},
		{-8, -26, 26, 11.5, 5, 20, "hut"}, {40, -18, 22, 10, -20, 50, "zwinkern"},
		{14, -50, 18, 8, 0, 100, "brille"}, {-36, -35, 24, 11, 25, -10, "blüte"},
	}
	const f = 1.1
	for _, n := range notes {
		banknote(&t, n.x*1.04, n.y*1.04, n.w*f, n.h*f, n.rot, n.v, n.look)
	}
	return t
}

// ---------------------------------------------------------------------------
// Spielscheiben 401 (LG) / 402 (LP) für die Kachel Spiele: sechs Ringe 1..6
// komplett im schwarzen Spiegel der normalen Scheibe, damit wie gewohnt auf
// den Spiegel gezielt wird. Außen bleibt ein schwarzer 0-Ring frei, auch ein
// knapp gewerteter 1er liegt damit noch auf der Karte. Statt Zehnteln gibt es
// Sechstel 1..6 (1 = äußerer Rand des Rings, 6 = innen; gespeichert als
// Nachkommastelle, z.B. 4,3 = Ring 4, Sechstel 3).
//
//   - Ring: "Rand zählt" wie bei Ringscheiben (Lochrand berührt den Ring)
//   - Sechstel: linear über den Lochmittenabstand wie die Zehntelwertung –
//     innerer Radius des Rings + Kaliber/2 ... äußerer Radius + Kaliber/2
//     (Ringbreite = Radius des 6ers + Kaliber/2, wie bei LG/LP 10er + 2,25)
//   - LG: Ringbreite 2,5 mm, Ringe = Linien der LG-Ringe 10..5 (Ø 0,5..25,5),
//     Spiegel Ø 30,5 -> 0-Ring 2,5 mm
//   - LP: alle Ringe gleich breit, auch der 0-Ring: 7 Ringe füllen den
//     Spiegel (r 29,75 = 7 x Ringbreite - Kaliber/2) -> Ringbreite 32/7 mm
//     (≈ 4,57), 6er Ø ≈ 4,64, 1er Ø ≈ 50,36
//
// Ausschließlich hier gewertet (scoreRinge); die Ringscheiben-Wertung
// (score.go) bleibt unberührt.
// ---------------------------------------------------------------------------

func glueckSpielscheiben() []GlueckTarget {
	return []GlueckTarget{
		spielscheibe("LG", 2.5, 30.5, 25),              // 401
		spielscheibe("LP", (59.5/2+4.5/2)/7, 59.5, 80), // 402
	}
}

func spielscheibe(size string, w, spiegelD, windowR float64) GlueckTarget {
	const kal = 4.5
	r6 := w - kal/2 // Radius des 6ers (LG 0,25 / LP 1,75)
	t := GlueckTarget{Key: "spiel-ringe-" + strings.ToLower(size), Name: "Spielscheibe 1–6 " + size,
		Size: size, Scoring: GlueckLochrandBest, Orient: false, RingW: w, WindowR: windowR}
	t.Bg = []GShape{{K: "c", R: windowR, Fill: "#f4f1ea"}, {K: "c", R: spiegelD / 2, Fill: "#111111"}}
	fs := w * 0.55
	for v := 1; v <= 6; v++ {
		r := r6 + float64(6-v)*w
		sh := GShape{K: "c", R: r, Fill: "#111111", Stroke: "#f4f1ea", SW: 0.2}
		if v == 6 && size == "LG" {
			sh.Fill, sh.Stroke = "#f4f1ea", ""
		}
		t.Zones = append(t.Zones, GZone{Shape: sh, V: v, Name: fmt.Sprintf("Ring %d", v)})
		if v < 6 {
			m := r - w/2
			for _, x := range []float64{-m, m} {
				t.Fg = append(t.Fg, *gText(x, 0, fmt.Sprint(v), fs, "#f4f1ea"))
			}
		}
	}
	// 0-Ring (schwarz, wertet nicht)
	m := (r6 + 5*w + spiegelD/2) / 2
	for _, x := range []float64{-m, m} {
		t.Fg = append(t.Fg, *gText(x, 0, "0", fs, "#8a8a8a"))
	}
	t.LimitR = r6 + 5*w
	return t
}

// scoreRinge: Wertung der Spielscheiben (Ring 1..6 + Sechstel 1..6).
func (t *GlueckTarget) scoreRinge(xMM, yMM, caliberMM float64) GlueckHit {
	r := math.Hypot(xMM, yMM)
	h := GlueckHit{Zone: -1, CenterDistance: math.Round(r*100*10) / 10}
	rEff := math.Max(0, r-caliberMM/2)
	for i := len(t.Zones) - 1; i >= 0; i-- { // innen (6) zuerst
		z := &t.Zones[i]
		if rEff > z.Shape.R+1e-9 {
			continue
		}
		f := (z.Shape.R + caliberMM/2 - r) / t.RingW
		sx := int(math.Floor(f*6)) + 1
		sx = max(1, min(6, sx))
		h.Value, h.Zone, h.Hits, h.Sechstel = z.V, i, 1, sx
		h.ZoneName = fmt.Sprintf("%d,%d", z.V, sx)
		return h
	}
	return h
}
