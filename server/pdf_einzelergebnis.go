// ============================================================================
// pdf_einzelergebnis.go – PDF-Einzelergebnis (Ergebniskarte) einer Session:
// Kopfdaten, Gesamtergebnis der Scheibe (inkl. Trefferbild), je Serie
// Ergebnis + Einzelschüsse + eigenes Trefferbild. Nur Wertungsschüsse
// (kind='match') - Probeschüsse gehören nicht in das offizielle Ergebnis.
//
// Serien-Gruppierung (Chunking der geordneten Schussliste in Bloecke von
// shots_per_series) UND die "annulliert zaehlt als 0"-Regel spiegeln bewusst
// 1:1 seriesBoxesHTML()/renderDetail() in web/ergebnisse.html - das PDF ist
// die gedruckte Fassung genau dieser Bildschirmansicht, nicht eine eigene
// Neuberechnung mit eigenen Regeln. Die Scheiben-Grafik (Ringfarben,
// gefuellter Spiegel, Auto-Zoom) spiegelt ebenso 1:1 buildTarget()/
// computeViewR() aus web/ergebnis-ansicht.html.
// ============================================================================
package main

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"net/http"
	"sort"

	"github.com/go-pdf/fpdf"
	"rsc.io/qr"
	"strconv"
)

// pdfShot: Schuss mit bereits aufgeloesten effektiven Werten (Korrektur hat
// Vorrang vor Originalmessung, siehe SessionShots/ergebnis-ansicht.html eff*).
type pdfShot struct {
	ShotNo         int
	Status         string // valid | annulled | cross_shot_in
	XMM, YMM       float64
	HasPos         bool // false: manuell/Wertmaschine ohne Lage - nicht einzeichnen
	Ring           int
	Decimal        float64
	InnerTen       bool
	CenterDistance float64 // "Teiler": Abstand zur Mitte, in 1/100mm (roher DB-Wert)
	HasTeiler      bool    // false: kein Teiler erfasst (z.B. Serien-/Gesamtwert)
	PartNo         int     // Teil einer mehrteiligen Disziplin (0 = einteilig)
}

// displayStatuses: siehe DISPLAY_STATUSES in web/ergebnisse.html - technisch
// verworfene/virtuelle Eintraege verschieben sonst die Seriennummerierung.
var pdfDisplayStatuses = map[string]bool{"valid": true, "annulled": true, "cross_shot_in": true}

func (s *Store) getSessionMatchShots(ctx context.Context, sessionID string) ([]pdfShot, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT shot_no, status::text,
		       COALESCE(corrected_x_mm, x_mm), COALESCE(corrected_y_mm, y_mm),
		       COALESCE(corrected_ring, ring), COALESCE(corrected_decimal_value, decimal_value),
		       COALESCE(corrected_is_inner_ten, is_inner_ten),
		       COALESCE(corrected_center_distance, center_distance), COALESCE(part_no, 0)
		FROM shots
		WHERE session_id=$1 AND kind='match'
		ORDER BY shot_no`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []pdfShot
	for rows.Next() {
		var sh pdfShot
		// Lage, Ring, Zehntel und Teiler koennen bei manuell/per Wertmaschine
		// erfassten Ergebnissen fehlen (NULL)
		var x, y, dec, cd *float64
		var ring *int
		if err := rows.Scan(&sh.ShotNo, &sh.Status, &x, &y,
			&ring, &dec, &sh.InnerTen, &cd, &sh.PartNo); err != nil {
			return nil, err
		}
		if x != nil && y != nil {
			sh.XMM, sh.YMM, sh.HasPos = *x, *y, true
		}
		if ring != nil {
			sh.Ring = *ring
		}
		if dec != nil {
			sh.Decimal = *dec
		}
		if cd != nil {
			sh.CenterDistance, sh.HasTeiler = *cd, true
		}
		if pdfDisplayStatuses[sh.Status] {
			out = append(out, sh)
		}
	}
	// ShotNo wird hier auf die Position innerhalb der Wertungsschuesse
	// umnummeriert (1..N) - der rohe DB-Wert shot_no zaehlt fortlaufend UEBER
	// die ganze Session inkl. Probeschuessen mit, wodurch die Wertung nicht
	// bei 1 begonnen haette (Bugfix: "Nummerierung beginnt nicht bei 1").
	// Identisches Prinzip wie die Schussnummern in web/index.html
	// (renderShots: shotNo = serStart+i+1, aus der Array-Position statt aus
	// einem gespeicherten Feld).
	for i := range out {
		out[i].ShotNo = i + 1
	}
	return out, rows.Err()
}

// pdfSeries: ein Block von shots_per_series Schuessen.
type pdfSeries struct {
	No    int
	Shots []pdfShot
}

func chunkIntoSeries(shots []pdfShot, shotsPerSeries int) []pdfSeries {
	if shotsPerSeries <= 0 {
		shotsPerSeries = 10
	}
	var out []pdfSeries
	for i := 0; i < len(shots); i += shotsPerSeries {
		end := i + shotsPerSeries
		if end > len(shots) {
			end = len(shots)
		}
		out = append(out, pdfSeries{No: len(out) + 1, Shots: shots[i:end]})
	}
	return out
}

// ringSum/decimalSum: annullierte Schuesse zaehlen als 0 (siehe
// seriesBoxesHTML in web/ergebnisse.html), tauchen aber weiterhin einzeln auf.
func ringSum(shots []pdfShot) int {
	sum := 0
	for _, s := range shots {
		if s.Status != "annulled" {
			sum += s.Ring
		}
	}
	return sum
}
func decimalSum(shots []pdfShot) float64 {
	sum := 0.0
	for _, s := range shots {
		if s.Status != "annulled" {
			sum += s.Decimal
		}
	}
	return sum
}
func innerTenCount(shots []pdfShot) int {
	n := 0
	for _, s := range shots {
		if s.Status != "annulled" && s.InnerTen {
			n++
		}
	}
	return n
}

// fmtWertung: Primaerwert nach Disziplin-Wertung, Alternativwert informativ
// in Klammern - siehe Auftrag "gewertetes Ergebnis darstellen, alternative
// Wertung in Klammern".
func fmtWertung(decimalScoring bool, rings int, decimal float64) string {
	if decimalScoring {
		return fmt.Sprintf("%s (%d)", deFloat1(decimal), rings)
	}
	return fmt.Sprintf("%d (%s)", rings, deFloat1(decimal))
}

// bestTeilerLine: die n Schuesse (nur gueltige, nicht annullierte) mit dem
// kleinsten Teiler, aufsteigend sortiert, in EINER Zeile
// "45(3.), 66(16.), 78(12.)" - Wert(Schussnummer.).
func bestTeilerLine(shots []pdfShot, n int) string {
	var valid []pdfShot
	for _, s := range shots {
		if s.Status == "valid" && s.HasTeiler {
			valid = append(valid, s)
		}
	}
	sort.SliceStable(valid, func(i, j int) bool { return valid[i].CenterDistance < valid[j].CenterDistance })
	if len(valid) > n {
		valid = valid[:n]
	}
	parts := make([]string, len(valid))
	for i, s := range valid {
		parts[i] = fmt.Sprintf("%.0f(%d.)", s.CenterDistance, s.ShotNo)
	}
	return joinComma(parts)
}

// autoZoomFractions: feste Zoomstufen (Anteil des Aussenradius), identisch zu
// ZOOM_FIXED in web/ergebnis-ansicht.html.
var autoZoomFractions = []float64{0.0626, 0.2418, 0.4209, 0.60, 1.00}

// computeAutoViewR: kleinste Zoomstufe, bei der der Mittelpunkt jedes
// uebergebenen Schusses noch im Bild ist - identisch zu computeViewR()
// (Modus "Auto") in web/ergebnis-ansicht.html.
func computeAutoViewR(shots []pdfShot, outerR float64) float64 {
	if outerR <= 0 {
		return 0
	}
	if len(shots) == 0 {
		return outerR
	}
	maxR := 0.0
	for _, s := range shots {
		if !s.HasPos {
			continue
		}
		if d := math.Hypot(s.XMM, s.YMM); d > maxR {
			maxR = d
		}
	}
	if maxR == 0 {
		hasPos := false
		for _, s := range shots {
			hasPos = hasPos || s.HasPos
		}
		if !hasPos {
			return outerR // keine Lage bekannt (manuelle Erfassung): ganze Scheibe
		}
	}
	for _, f := range autoZoomFractions {
		if r := f * outerR; r >= maxR {
			return r
		}
	}
	return outerR
}

// drawTargetGraphic zeichnet die "echte" Scheibe (grauer Hintergrund,
// gefuellter Spiegel, Ringkonturen, gestrichelter Innenzehner) zentriert in
// ein Quadrat der Kantenlaenge 2*boxHalf um (cx,cy), im Auto-Zoom auf die
// uebergebenen Schuesse zugeschnitten (identisch zu buildTarget()/
// computeViewR() in web/ergebnis-ansicht.html) - moeglichst randlos, damit
// die Grafik den verfuegbaren Platz maximal ausnutzt.
func drawTargetGraphic(pdf *fpdf.Fpdf, geo TargetGeometry, caliberMM float64, cx, cy, boxHalf float64, shots []pdfShot) {
	if len(geo.Rings) == 0 && geo.Glueck == nil {
		return
	}
	// Im Auto-Zoom kann der eingeblendete Scheibenausschnitt (viewR) viel
	// kleiner sein als der Aussenring, wodurch die auf boxHalf skalierten
	// Ringkreise weit ueber das Quadrat hinausragen wuerden - Clipping haelt
	// die Grafik exakt im vorgesehenen Bereich (siehe Bugfix "Serien-Grafiken
	// ueberlappen sich").
	pdf.ClipRect(cx-boxHalf, cy-boxHalf, 2*boxHalf, 2*boxHalf, false)
	defer pdf.ClipEnd()
	// Beschriftungen (Ringnummern/Schussnummern) ausserhalb des Ausschnitts
	// duerfen keinen automatischen Seitenumbruch ausloesen - der wuerde
	// mitten im Clipping eine neue Seite beginnen und das PDF zerstoeren.
	autoBreak, breakMargin := pdf.GetAutoPageBreak()
	pdf.SetAutoPageBreak(false, breakMargin)
	defer pdf.SetAutoPageBreak(autoBreak, breakMargin)

	rings := append([]RingGeom{}, geo.Rings...)
	sort.Slice(rings, func(i, j int) bool { return rings[i].D > rings[j].D }) // groesster Durchmesser zuerst
	outerR := 0.0
	if geo.Glueck != nil {
		outerR = geo.Glueck.WindowR
	} else {
		outerR = rings[0].D / 2
	}
	if outerR <= 0 {
		return
	}

	viewR := computeAutoViewR(shots, outerR)
	pad := math.Max(viewR*0.07, caliberMM*0.8)
	viewHalf := viewR + pad
	scale := boxHalf / viewHalf

	circleXY := func(mmX, mmY float64) (float64, float64) { return cx + mmX*scale, cy - mmY*scale }

	if geo.Glueck != nil {
		drawGlueckPDF(pdf, geo.Glueck, cx, cy, scale)
	} else {
		drawRingsPDF(pdf, geo, rings, outerR, cx, cy, scale, boxHalf)
	}
	drawShotsPDF(pdf, shots, caliberMM, scale, circleXY)
}

// drawRingsPDF: Ringscheibe (Hintergrund, Spiegel, Ringe, Nummern, Innenzehner).
func drawRingsPDF(pdf *fpdf.Fpdf, geo TargetGeometry, rings []RingGeom, outerR, cx, cy, scale, boxHalf float64) {

	// Hintergrund - deutlich heller als das gedruckte Scheibenpapier, damit
	// sich die Schuesse (auch ausserhalb des Spiegels) klar davon abheben.
	pdf.SetFillColor(248, 247, 244)
	pdf.Circle(cx, cy, outerR*scale, "F")

	// Gefuellter Spiegel (dunkelste Ringe, siehe RingGeom.Filled)
	darkR := 0.0
	for _, rg := range rings {
		if rg.Filled && rg.D/2 > darkR {
			darkR = rg.D / 2
		}
	}
	if darkR > 0 {
		pdf.SetFillColor(28, 28, 28)
		pdf.Circle(cx, cy, darkR*scale, "F")
	}

	// Ringkonturen
	strokeW := math.Max(outerR*0.004, 0.08) * scale
	pdf.SetLineWidth(strokeW)
	for _, rg := range rings {
		if rg.Filled {
			pdf.SetDrawColor(160, 160, 160)
		} else {
			pdf.SetDrawColor(110, 110, 110)
		}
		pdf.Circle(cx, cy, rg.D/2*scale, "D")
	}

	// Ringnummern in der Mitte jedes Ringbands, waagrecht und senkrecht
	// (wie auf der gedruckten Scheibe) - im Spiegel hell, ausserhalb dunkel.
	// Nur wenn das Band in der aktuellen Zoomstufe breit genug ist.
	for i, rg := range rings {
		innerD := 0.0
		if i+1 < len(rings) {
			innerD = rings[i+1].D
		}
		bandW := (rg.D - innerD) / 2 * scale
		// keine 9 (wie auf Original-Scheiben, zu gedraengt) und keine 10
		if rg.V >= 9 || bandW < 1.2 || (rg.D+innerD)/4*scale > boxHalf {
			continue
		}
		midR := (rg.D + innerD) / 4 * scale
		if rg.D/2 <= darkR+1e-9 {
			pdf.SetTextColor(235, 235, 235)
		} else {
			pdf.SetTextColor(70, 70, 70)
		}
		fs := math.Min(bandW*0.75, 5.5)
		pdf.SetFontUnitSize(fs)
		label := fmt.Sprintf("%d", rg.V)
		for _, d := range [][2]float64{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
			pdf.SetXY(cx+d[0]*midR-bandW/2, cy+d[1]*midR-bandW/2)
			pdf.CellFormat(bandW, bandW, label, "", 0, "CM", false, 0, "")
		}
	}
	pdf.SetTextColor(0, 0, 0)

	// Innenzehner (gestrichelt, falls vorgesehen)
	if geo.InnerTenD > 0 {
		pdf.SetDrawColor(160, 160, 160)
		if geo.InnerTenDashed {
			dl := strokeW * 5
			pdf.SetDashPattern([]float64{dl, dl}, 0)
		}
		pdf.Circle(cx, cy, geo.InnerTenD/2*scale, "D")
		pdf.SetDashPattern([]float64{}, 0)
	}
}

// drawShotsPDF: Schuesse mit Schussnummer.
func drawShotsPDF(pdf *fpdf.Fpdf, shots []pdfShot, caliberMM, scale float64, circleXY func(x, y float64) (float64, float64)) {
	// Schuesse: Randfarbe + Fuellfarbe nach Ring (identisch zu
	// shotColorByRing()/COLORS in web/ergebnis-ansicht.html), mit
	// Schussnummer in Kontrastfarbe darauf - macht Treffer auch im dunklen
	// Spiegel klar erkennbar (Bugfix: "Schuesse auf dunklem Untergrund
	// schlecht sichtbar").
	dotR := math.Max(caliberMM/2*scale, 1.4)
	borderW := math.Max(dotR*0.12, 0.08)
	for _, s := range shots {
		if !s.HasPos {
			continue
		}
		x, y := circleXY(s.XMM, s.YMM)
		fr, fg, fb := shotFillColor(s)
		pdf.SetFillColor(fr, fg, fb)
		pdf.SetDrawColor(26, 26, 26)
		pdf.SetLineWidth(borderW)
		pdf.Circle(x, y, dotR, "FD")

		tr2, tg2, tb2 := contrastTextColor(fr, fg, fb)
		pdf.SetTextColor(tr2, tg2, tb2)
		pdf.SetFontUnitSize(dotR * 1.05)
		pdf.SetXY(x-dotR, y-dotR)
		pdf.CellFormat(2*dotR, 2*dotR, fmt.Sprintf("%d", s.ShotNo), "", 0, "CM", false, 0, "")
	}
	pdf.SetTextColor(0, 0, 0) // nachfolgender Text setzt seine Fontgroesse ohnehin selbst neu
}

// shotFillColor: Fuellfarbe nach Ring, identisch zu COLORS/shotColorByRing()
// in web/ergebnis-ansicht.html (annullierte Schuesse: Grau).
func shotFillColor(s pdfShot) (int, int, int) {
	if s.Status != "valid" {
		return 0x66, 0x66, 0x66
	}
	switch {
	case s.Ring >= 10:
		return 0xe0, 0x40, 0x40
	case s.Ring == 9:
		return 0xf3, 0xfb, 0x06
	default:
		return 0x4a, 0xb8, 0xff
	}
}

// contrastTextColor: Schwarz oder Weiss, je nachdem was auf der Fuellfarbe
// besser lesbar ist (identische Formel wie contrastColor() im Frontend).
func contrastTextColor(r, g, b int) (int, int, int) {
	lum := (0.299*float64(r) + 0.587*float64(g) + 0.114*float64(b)) / 255
	if lum > 0.5 {
		return 0, 0, 0
	}
	return 255, 255, 255
}

func joinComma(parts []string) string { return joinSep(parts, ", ") }

func joinSep(parts []string, sep string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += sep
		}
		out += p
	}
	return out
}

// buildEinzelergebnisPDF erzeugt die Ergebniskarte: Kopf, Gesamtergebnis der
// Scheibe (mit moeglichst grossem Trefferbild rechts), danach je Serie ein
// Block (Trefferbild links, Ergebnis + Einzelschuesse rechts) - 6 Serien je
// Seite, weitere Serien auf Folgeseiten.
// qrText != "": QR-Code fuer die App "My Shootings" am Ende (buildResultQR).
func buildEinzelergebnisPDF(header SessionResultHeader, shots []pdfShot, geo TargetGeometry, caliberMM float64, qrText string) (*fpdf.Fpdf, error) {
	pdf, tr := newReportPDF()
	left, top, right, _ := pdf.GetMargins()
	pageW, _ := pdf.GetPageSize()
	usableW := pageW - left - right

	name := header.ShooterName
	if name == "" {
		name = "Anonym"
	}
	pdf.SetHeaderFunc(func() {
		if pdf.PageNo() == 1 {
			return
		}
		pdf.SetY(top - 6)
		pdf.SetFont("Helvetica", "", 8)
		pdf.SetTextColor(130, 130, 130)
		pdf.CellFormat(usableW, 4, tr(name+" · "+header.Discipline+" · Fortsetzung"), "", 1, "L", false, 0, "")
		pdf.SetTextColor(0, 0, 0)
	})

	// ── Kopf + Gesamtergebnis: Text links, Scheiben-Grafik rechts ────────
	// Die Grafik beginnt oben buendig mit der Titelzeile (blockTop = oberer
	// Seitenrand, wie gefordert "gleicher Abstand nach oben wie die oberste
	// Zeile") und nutzt die gesamte verbleibende Hoehe/Breite - Groesse wird
	// erst NACH dem Textblock final bestimmt (mind. aus Breite und Hoehe),
	// damit sie moeglichst gross wird, ohne den Textblock zu ueberragen.
	const gap = 4.0
	const leftW = 92.0
	rightW := usableW - leftW - gap
	blockTop := pdf.GetY()

	pdf.SetFont("Helvetica", "B", 16)
	pdf.CellFormat(leftW, 9, tr(name), "", 1, "L", false, 0, "")

	pdf.SetFont("Helvetica", "", 10)
	var metaParts []string
	if header.Discipline != "" {
		metaParts = append(metaParts, "Scheibe/Disziplin: "+header.Discipline)
	}
	if header.ClubName != "" {
		metaParts = append(metaParts, "Verein: "+header.ClubName)
	}
	if header.SportKlasse != "" {
		metaParts = append(metaParts, "Sportklasse: "+header.SportKlasse)
	}
	if d := fmtDateDE(header.StartedAt); d != "" {
		metaParts = append(metaParts, "Datum: "+d)
	}
	metaParts = append(metaParts, fmt.Sprintf("Stand: %d", header.LaneNo))
	pdf.SetX(left)
	pdf.MultiCell(leftW, 6, tr(joinSep(metaParts, "  ·  ")), "", "L", false)
	pdf.Ln(3)
	pdf.SetDrawColor(180, 180, 180)
	pdf.Line(left, pdf.GetY(), left+leftW, pdf.GetY())
	pdf.Ln(5)

	// Glücksscheiben: nur Punkte (kein Zehntelwert, kein Innenzehner)
	glueck := geo.Glueck != nil
	wertung := func(sh []pdfShot) string {
		if glueck {
			return fmt.Sprintf("%d Punkte", ringSum(sh))
		}
		return fmtWertung(header.DecimalScoring, ringSum(sh), decimalSum(sh))
	}
	pdf.SetX(left)
	pdf.SetFont("Helvetica", "B", 12)
	pdf.CellFormat(leftW, 7, tr("Gesamtergebnis"), "", 1, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", 10)
	pdf.SetX(left)
	pdf.CellFormat(leftW, 6, tr("Ergebnis Gesamt: "+wertung(shots)), "", 1, "L", false, 0, "")
	if !glueck {
		pdf.SetX(left)
		pdf.CellFormat(leftW, 6, tr(fmt.Sprintf("Innenzehner: %d", innerTenCount(shots))), "", 1, "L", false, 0, "")
	}
	pdf.SetX(left)
	pdf.MultiCell(leftW, 6, tr("5 Beste Teiler: "+bestTeilerLine(shots, 5)), "", "L", false)
	leftBottom := pdf.GetY()

	var blockBottom float64
	if n := len(geo.Parts); n > 1 {
		// Mehrteilige Disziplin: je Teil eine Scheibe mit dessen Schuessen
		const labelH = 5.0
		colW := rightW / float64(n)
		half := math.Min(colW-2, leftBottom-blockTop-labelH) / 2
		pdf.SetFont("Helvetica", "", 8)
		for i, pg := range geo.Parts {
			cx := pageW - right - rightW + colW*float64(i) + colW/2
			cy := blockTop + half
			drawTargetGraphic(pdf, pg, caliberMM, cx, cy, half, shotsOfPart(shots, i+1))
			pdf.SetXY(cx-colW/2, cy+half+0.5)
			pdf.CellFormat(colW, 4, tr(pg.PartName), "", 0, "C", false, 0, "")
		}
		blockBottom = math.Max(leftBottom, blockTop+2*half+labelH)
	} else {
		gfxHalf := math.Min(rightW, leftBottom-blockTop) / 2
		gfxCx := pageW - right - gfxHalf
		gfxCy := blockTop + gfxHalf
		drawTargetGraphic(pdf, geo, caliberMM, gfxCx, gfxCy, gfxHalf, shots)
		blockBottom = math.Max(leftBottom, blockTop+2*gfxHalf)
	}
	pdf.SetY(blockBottom + 3)
	pdf.Line(left, pdf.GetY(), pageW-right, pdf.GetY())
	pdf.Ln(4)

	// ── Serien ────────────────────────────────────────────────────────────
	series := chunkIntoSeries(shots, header.ShotsPerSeries)
	const perPage = 6
	const rowH = 28.0
	const seriesGfxHalf = 13.5

	textX := left + 2*seriesGfxHalf + gap
	textAreaW := usableW - 2*seriesGfxHalf - gap

	for i, ser := range series {
		if i > 0 && i%perPage == 0 {
			pdf.AddPage()
		}
		rowTop := pdf.GetY()

		gfxCx := left + seriesGfxHalf
		gfxCy := rowTop + rowH/2
		pdf.SetDrawColor(210, 210, 210)
		pdf.SetLineWidth(0.15)
		pdf.Rect(left, rowTop, 2*seriesGfxHalf, rowH, "D")
		serGeo := geo
		if len(ser.Shots) > 0 {
			serGeo = geo.ForPart(ser.Shots[0].PartNo) // Scheibe des Teils der Serie
		}
		drawTargetGraphic(pdf, serGeo, caliberMM, gfxCx, gfxCy, seriesGfxHalf-0.5, ser.Shots)

		pdf.SetXY(textX, rowTop)
		pdf.SetFont("Helvetica", "B", 11)
		label := fmt.Sprintf("Serie %d: %s", ser.No, wertung(ser.Shots))
		if len(geo.Parts) > 1 && len(ser.Shots) > 0 {
			label = fmt.Sprintf("Serie %d (%s): %s", ser.No, geo.ForPart(ser.Shots[0].PartNo).PartName, wertung(ser.Shots))
		}
		pdf.CellFormat(textAreaW, 7, tr(label), "", 1, "L", false, 0, "")

		shotsY := rowTop + 9
		n := len(ser.Shots)
		if n > 0 {
			cellW := textAreaW / float64(n)
			pdf.SetFont("Helvetica", "", 10)
			for j, s := range ser.Shots {
				v := deFloat1(s.Decimal)
				if !header.DecimalScoring {
					v = fmt.Sprintf("%d", s.Ring)
				}
				if s.Status == "annulled" {
					v = "(" + v + ")"
				}
				pdf.SetXY(textX+float64(j)*cellW, shotsY)
				pdf.CellFormat(cellW, 6, tr(v), "", 0, "C", false, 0, "")
			}
			// Zweite Zeile (grau, in Klammern) mit der jeweils anderen
			// Wertungsart: bei Zehntelwertung der ganze Ring, sonst der
			// Zehntelwert. Annullierte Schuesse (oben bereits in Klammern)
			// bleiben hier leer, damit sie nicht doppelt erscheinen.
			pdf.SetFont("Helvetica", "", 9)
			pdf.SetTextColor(110, 110, 110)
			for j, s := range ser.Shots {
				if s.Status == "annulled" || glueck {
					continue
				}
				v := deFloat1(s.Decimal)
				if header.DecimalScoring {
					v = fmt.Sprintf("%d", s.Ring)
				}
				pdf.SetXY(textX+float64(j)*cellW, shotsY+6)
				pdf.CellFormat(cellW, 5, tr("("+v+")"), "", 0, "C", false, 0, "")
			}
			pdf.SetTextColor(0, 0, 0)
		}

		pdf.SetXY(left, rowTop+rowH)
		if (i+1)%perPage != 0 && i != len(series)-1 {
			pdf.SetDrawColor(225, 225, 225)
			pdf.Line(left, pdf.GetY(), pageW-right, pdf.GetY())
		}
		pdf.Ln(1.5)
	}

	if qrText != "" {
		drawResultQRPDF(pdf, tr, qrText)
	}
	return pdf, pdf.Error()
}

// buildSessionPDF erzeugt das Einzelergebnis-PDF einer Session - gemeinsam
// genutzt vom Download (getSessionPDF) und der Ergebnis-Ausgabe am Stand-PC
// (Mail/Druck, siehe ergebnis_ausgabe.go). Fehler mit Status (404 wenn
// Session/Wertungsschuesse fehlen).
func (a *APIServer) buildSessionPDF(ctx context.Context, sessionID string) ([]byte, SessionResultHeader, []pdfShot, error) {
	header, err := a.store.GetSessionResultHeader(ctx, sessionID)
	if err != nil {
		return nil, header, nil, &httpError{code: 404, msg: "Session nicht gefunden"}
	}
	shots, err := a.store.getSessionMatchShots(ctx, sessionID)
	if err != nil {
		return nil, header, nil, err
	}
	if len(shots) == 0 {
		return nil, header, nil, &httpError{code: 404, msg: "Keine Wertungsschüsse für dieses Ergebnis."}
	}
	var caliberMM float64
	if targetID, _, _, _, err := a.store.SessionTargets(ctx, sessionID); err == nil {
		if td, err := a.store.LoadTargetDef(ctx, targetID); err == nil {
			caliberMM = td.CaliberMM
		}
	}
	geo, _ := a.store.resolveTargetGeometry(ctx, sessionID) // Zero-Value -> PDF ohne Trefferbild
	// QR-Code fuer die App (nur bis qrMaxShots, sonst ohne)
	qrText := ""
	if len(shots) <= qrMaxShots {
		if ls, err := a.store.ausgabeSessionByID(ctx, sessionID); err == nil && ls != nil {
			qrText, _ = a.buildResultQR(ctx, ls)
		}
	}
	pdf, err := buildEinzelergebnisPDF(header, shots, geo, caliberMM, qrText)
	if err != nil {
		return nil, header, shots, fmt.Errorf("PDF-Erzeugung fehlgeschlagen: %w", err)
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, header, shots, fmt.Errorf("PDF-Ausgabe fehlgeschlagen: %w", err)
	}
	return buf.Bytes(), header, shots, nil
}

func (a *APIServer) getSessionPDF(w http.ResponseWriter, r *http.Request) {
	data, header, _, err := a.buildSessionPDF(r.Context(), r.PathValue("id"))
	if err != nil {
		code := http.StatusInternalServerError
		if he, ok := err.(*httpError); ok {
			code = he.code
		}
		http.Error(w, err.Error(), code)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `inline; filename="`+pdfFilenameSafe(header.ShooterName)+`.pdf"`)
	w.Write(data)
}

// drawResultQRPDF: QR-Code (40 mm) mit Hinweis unter den Serien, bei
// Platzmangel auf einer neuen Seite.
func drawResultQRPDF(pdf *fpdf.Fpdf, tr func(string) string, text string) {
	code, err := qr.Encode(text, qr.L)
	if err != nil {
		return
	}
	const size = 40.0
	left, _, _, _ := pdf.GetMargins()
	_, pageH := pdf.GetPageSize()
	_, bottom := pdf.GetAutoPageBreak()
	y := pdf.GetY() + 4
	if y+size > pageH-bottom {
		pdf.AddPage()
		y = pdf.GetY()
	}
	m := size / float64(code.Size)
	pdf.SetFillColor(0, 0, 0)
	for row := 0; row < code.Size; row++ {
		for x := 0; x < code.Size; {
			if !code.Black(x, row) {
				x++
				continue
			}
			x0 := x
			for x < code.Size && code.Black(x, row) {
				x++
			}
			// minimal ueberlappen, damit keine Haarlinien zwischen Modulen entstehen
			pdf.Rect(left+float64(x0)*m, y+float64(row)*m, float64(x-x0)*m+0.02, m+0.02, "F")
		}
	}
	tx := left + size + 6
	pdf.SetXY(tx, y+12)
	pdf.SetFont("Helvetica", "B", 11)
	pdf.CellFormat(100, 6, tr("Ergebnis in die App übernehmen"), "", 2, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", 9)
	pdf.SetTextColor(90, 90, 90)
	pdf.SetX(tx)
	pdf.MultiCell(100, 4.5, tr("Mit der App „My Shootings“ scannen: enthält alle Wertungsschüsse mit Trefferlage."), "", "L", false)
	pdf.SetTextColor(0, 0, 0)
	pdf.SetY(y + size)
}

// drawGlueckPDF: Glücksscheibe (Katalog glueck.go) wie web/glueck.js –
// Hintergrund, Ziele, Deko, Werte, Uhr-Marken; außerhalb des Blendenkreises
// (Ø 170 mm) abgeschnitten.
func drawGlueckPDF(pdf *fpdf.Fpdf, g *GlueckTarget, cx, cy, scale float64) {
	W := g.WindowR
	pdf.ClipCircle(cx, cy, W*scale, false)
	drawGlueckShapesPDF(pdf, g, cx, cy, scale, glueckPDFOpts{})
	pdf.ClipEnd()
	pdf.SetDrawColor(26, 26, 26)
	pdf.SetLineWidth(math.Max(0.8*scale, 0.1))
	pdf.Circle(cx, cy, W*scale, "D")
	pdf.SetTextColor(0, 0, 0)
}

// glueckPDFOpts: Druckvarianten (glueck_druck.go); Nullwert = wie Anzeige.
type glueckPDFOpts struct {
	OhneHintergrund bool // Flächenhintergrund (Bg[0]) weglassen, Farbe sparen
	OhneMarken      bool // Uhr-Marken am Rand des Sichtkreises weglassen
}

// glueckKonturMM: Mindest-Konturstärke der Ziele beim Druck ohne Hintergrund.
const glueckKonturMM = 0.6

// glueckPDFHell: sehr helle, kaum farbige Farbe (Karten-Creme, Hellgrau,
// Weiß) – kräftige helle Farben wie Sterngelb zählen nicht dazu.
func glueckPDFHell(c [3]int) bool {
	lo, hi := min(c[0], c[1], c[2]), max(c[0], c[1], c[2])
	return 0.299*float64(c[0])+0.587*float64(c[1])+0.114*float64(c[2]) > 200 && hi-lo < 60
}

// drawGlueckShapesPDF: alle Formen der Scheibe (Hintergrund, Ziele, Deko,
// Werte, Uhr-Marken) ohne Blende – auch für den Druck in Originalgröße
// (glueck_druck.go, scale 1).
//
// OhneHintergrund: die Fläche Bg[0] (Sichtkreis bzw. ganze Karte) und Böden
// bis an den Ausschnittrand (IsGlueckWindowFill) entfallen.
// Damit die Scheibe auf weißem Papier lesbar bleibt, werden helle Füllungen
// weiß, Ziele ohne Kontur bekommen eine dünne Kontur, und bei Scheiben mit
// dunklem Hintergrund (Sterne, Dart) werden helle Texte außerhalb der Ziele
// (Deko-Ebene) dunkel.
func drawGlueckShapesPDF(pdf *fpdf.Fpdf, g *GlueckTarget, cx, cy, scale float64, o glueckPDFOpts) {
	pt := func(x, y float64) fpdf.PointType { return fpdf.PointType{X: cx + x*scale, Y: cy - y*scale} }
	W := g.WindowR
	dunklerHg := false
	if len(g.Bg) > 0 {
		if c, ok := hexRGB(g.Bg[0].Fill); ok {
			dunklerHg = !glueckPDFHell(c) && 0.299*float64(c[0])+0.587*float64(c[1])+0.114*float64(c[2]) < 110
		}
	}
	const (
		rolleZone = iota
		rolleDeko
		rolleSonst
	)
	ink := [3]int{35, 31, 28}
	shapeAs := func(s GShape, rolle int) {
		fill, hasFill := hexRGB(s.Fill)
		stroke, hasStroke := hexRGB(s.Stroke)
		if o.OhneHintergrund {
			if s.K == "t" {
				if dunklerHg && rolle == rolleDeko && glueckPDFHell(fill) {
					fill = ink
				}
			} else if hasFill && glueckPDFHell(fill) {
				fill = [3]int{255, 255, 255}
			}
			// Ziele brauchen ohne Hintergrund eine kräftige Kontur, damit
			// man sie beim Zielen erkennt (z. B. gelbe Sterne auf Weiß).
			if rolle == rolleZone && s.K != "t" {
				if !hasStroke {
					stroke, hasStroke = ink, true
				}
				s.SW = math.Max(s.SW, glueckKonturMM/math.Max(scale, 1e-9))
			}
		}
		style := ""
		if hasFill && s.K != "l" {
			pdf.SetFillColor(fill[0], fill[1], fill[2])
			style += "F"
		}
		if hasStroke {
			pdf.SetDrawColor(stroke[0], stroke[1], stroke[2])
			sw := s.SW
			if sw == 0 {
				sw = 0.3
			}
			pdf.SetLineWidth(math.Max(sw*scale, 0.05))
			style += "D"
		}
		switch s.K {
		case "c":
			if style != "" {
				p := pt(s.X, s.Y)
				pdf.Circle(p.X, p.Y, s.R*scale, style)
			}
		case "p":
			if style != "" {
				pts := make([]fpdf.PointType, len(s.Pts))
				for i, q := range s.Pts {
					pts[i] = pt(q[0], q[1])
				}
				pdf.Polygon(pts, style)
			}
		case "l":
			if hasStroke {
				for i := 1; i < len(s.Pts); i++ {
					a, b := pt(s.Pts[i-1][0], s.Pts[i-1][1]), pt(s.Pts[i][0], s.Pts[i][1])
					pdf.Line(a.X, a.Y, b.X, b.Y)
				}
			}
		case "t":
			p := pt(s.X, s.Y)
			fs := s.FS * scale
			if fs < 0.8 {
				return // zu klein zum Lesen
			}
			pdf.SetTextColor(fill[0], fill[1], fill[2])
			pdf.SetFont("Helvetica", "B", 0)
			pdf.SetFontUnitSize(fs)
			pdf.SetXY(p.X-fs*2, p.Y-fs/2)
			pdf.CellFormat(fs*4, fs, s.Text, "", 0, "CM", false, 0, "")
		}
	}
	for i, s := range g.Bg {
		if o.OhneHintergrund && (i == 0 || IsGlueckWindowFill(&s)) {
			continue
		}
		shapeAs(s, rolleSonst)
	}
	for _, z := range g.Zones {
		shapeAs(z.Shape, rolleZone)
	}
	for _, s := range g.Fg {
		shapeAs(s, rolleDeko)
	}
	for _, z := range g.Zones {
		if z.Label != nil {
			shapeAs(*z.Label, rolleSonst)
		}
	}
	if g.Orient && !o.OhneMarken {
		pdf.SetDrawColor(85, 85, 85)
		for i := 0; i < 12; i++ {
			a := float64(i) * math.Pi / 6
			L := 4.5
			if i%3 == 0 {
				L = 9
			}
			p1, p2 := pt(W*math.Sin(a), W*math.Cos(a)), pt((W-L)*math.Sin(a), (W-L)*math.Cos(a))
			pdf.SetLineWidth(0.6 * scale)
			pdf.Line(p1.X, p1.Y, p2.X, p2.Y)
		}
	}
}

// hexRGB: "#rrggbb" oder Kurzform "#rgb" -> RGB; false bei leer/ungültig.
func hexRGB(h string) ([3]int, bool) {
	var c [3]int
	if len(h) == 4 && h[0] == '#' { // #rgb -> #rrggbb (Seile, Konturen #333, Text #fff)
		h = "#" + h[1:2] + h[1:2] + h[2:3] + h[2:3] + h[3:4] + h[3:4]
	}
	if len(h) != 7 || h[0] != '#' {
		return c, false
	}
	for i := 0; i < 3; i++ {
		v, err := strconv.ParseUint(h[1+2*i:3+2*i], 16, 8)
		if err != nil {
			return c, false
		}
		c[i] = int(v)
	}
	return c, true
}

// shotsOfPart: Schuesse eines Teils (mehrteilige Disziplin; 0 zaehlt als 1).
func shotsOfPart(shots []pdfShot, partNo int) []pdfShot {
	var out []pdfShot
	for _, sh := range shots {
		p := sh.PartNo
		if p == 0 {
			p = 1
		}
		if p == partNo {
			out = append(out, sh)
		}
	}
	return out
}
