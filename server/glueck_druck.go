// ============================================================================
// glueck_druck.go – Glücksscheiben in Originalgröße als PDF (Druckvorlage).
//
//	GET /api/glueck/druck.pdf?no=101&no=303&anzahl=2&sichtkreis=1&hintergrund=0&marken=0
//
// Je Scheibe eine A4-Seite (Maßstab 1:1, Einheit mm) mit:
//   - Karte 176 × 176 mm (Schnittlinie), Bezug Kartenmitte = Scheibenmitte,
//   - vier Befestigungslöchern Ø 9 mm im Quadrat mit 141 mm Lochabstand
//     (± 70,5 mm; gemessen an den Meyton-Karten in input/Meyton-Vorlagen,
//     dieselbe Lage gilt für die eigenen Scheiben),
//   - optional dem Sichtkreis der Frontblende (Ø 170 mm, gestrichelt),
//   - einer 100-mm-Kontrollstrecke zum Prüfen des Druckmaßstabs.
//
// hintergrund=0 lässt die Hintergrundfläche weg, marken=0 die Uhr-Marken am
// Rand des Sichtkreises (Optik, Farbe sparen; siehe glueckPDFOpts).
//
// Gezeichnet wird mit drawGlueckShapesPDF – also genau wie in Anzeige und
// Ergebnis-PDF.
// ============================================================================
package main

import (
	"bytes"
	"fmt"
	"net/http"
	"strconv"

	"github.com/go-pdf/fpdf"
)

const (
	druckKarte     = 176.0 // Kartenbreite/-höhe in mm
	druckLochAbst  = 141.0 // Abstand der Lochmitten in mm
	druckLochD     = 9.0   // Lochdurchmesser in mm
	druckKartenTop = 30.0  // Oberkante der Karte auf der Seite
	druckMaxSeiten = 200
)

// GlueckDruckLoecher: Mittelpunkte der Befestigungslöcher (mm, Bezug Scheibenmitte).
func GlueckDruckLoecher() [4][2]float64 {
	h := druckLochAbst / 2
	return [4][2]float64{{-h, h}, {h, h}, {h, -h}, {-h, -h}}
}

func (a *APIServer) glueckDruckPDF(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kat := GlueckCatalog()
	var list []*GlueckTarget
	for _, s := range q["no"] {
		no, err := strconv.Atoi(s)
		if err != nil || kat[no] == nil {
			http.Error(w, "unbekannte Glücksscheibe: "+s, http.StatusBadRequest)
			return
		}
		list = append(list, kat[no])
	}
	if len(list) == 0 {
		http.Error(w, "keine Scheibe gewählt (Parameter no)", http.StatusBadRequest)
		return
	}
	anzahl, _ := strconv.Atoi(q.Get("anzahl"))
	if anzahl < 1 {
		anzahl = 1
	}
	if len(list)*anzahl > druckMaxSeiten {
		http.Error(w, fmt.Sprintf("höchstens %d Seiten je PDF", druckMaxSeiten), http.StatusBadRequest)
		return
	}
	pdf := buildGlueckDruckPDF(list, anzahl, q.Get("sichtkreis") != "0", glueckPDFOpts{
		OhneHintergrund: q.Get("hintergrund") == "0",
		OhneMarken:      q.Get("marken") == "0",
	})
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		http.Error(w, "PDF-Ausgabe fehlgeschlagen: "+err.Error(), http.StatusInternalServerError)
		return
	}
	name := "Gluecksscheiben"
	if len(list) == 1 {
		name = fmt.Sprintf("Gluecksscheibe-%d", list[0].No)
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `inline; filename="`+name+`.pdf"`)
	w.Write(buf.Bytes())
}

func buildGlueckDruckPDF(list []*GlueckTarget, anzahl int, sichtkreis bool, o glueckPDFOpts) *fpdf.Fpdf {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(0, 0, 0)
	pdf.SetAutoPageBreak(false, 0)
	pdf.SetTitle("Glücksscheiben – Druckvorlage", true)
	tr := pdf.UnicodeTranslatorFromDescriptor("")
	pageW, _ := pdf.GetPageSize()
	for _, g := range list {
		for i := 0; i < anzahl; i++ {
			pdf.AddPage()
			glueckDruckSeite(pdf, tr, g, pageW, sichtkreis, o)
		}
	}
	return pdf
}

func glueckDruckSeite(pdf *fpdf.Fpdf, tr func(string) string, g *GlueckTarget, pageW float64, sichtkreis bool, o glueckPDFOpts) {
	cx := pageW / 2
	cy := druckKartenTop + druckKarte/2
	h := druckKarte / 2

	// Kopf
	titel := fmt.Sprintf("Glücksscheibe %d · %s", g.No, g.Name)
	if g.Source == "eigen" {
		titel += " (" + g.Size + ")"
	}
	pdf.SetTextColor(0, 0, 0)
	pdf.SetFont("Helvetica", "B", 13)
	pdf.SetXY(cx-h, 12)
	pdf.CellFormat(druckKarte, 6, tr(titel), "", 1, "L", false, 0, "")
	methode := g.Scoring
	for _, m := range GlueckMethods {
		if m.Key == g.Scoring {
			methode = m.Name
		}
	}
	pdf.SetFont("Helvetica", "", 9)
	pdf.SetTextColor(90, 90, 90)
	pdf.SetX(cx - h)
	pdf.CellFormat(druckKarte, 5, tr(fmt.Sprintf("Werte %d … %d · vorgeschlagene Wertung: %s · Maßstab 1:1",
		g.MinV, g.MaxV, methode)), "", 1, "L", false, 0, "")

	// Scheibe (auf die Karte begrenzt – Vordrucke füllen die ganze Karte)
	pdf.ClipRect(cx-h, cy-h, druckKarte, druckKarte, false)
	drawGlueckShapesPDF(pdf, g, cx, cy, 1, o)
	if sichtkreis {
		pdf.SetDrawColor(120, 120, 120)
		pdf.SetLineWidth(0.25)
		pdf.SetDashPattern([]float64{2, 1.5}, 0)
		pdf.Circle(cx, cy, GlueckWindowR, "D")
		pdf.SetDashPattern([]float64{}, 0)
	}
	// Befestigungslöcher: weiß ausgespart, Kontur und Kreuz zum Lochen
	for _, l := range GlueckDruckLoecher() {
		x, y := cx+l[0], cy-l[1]
		pdf.SetFillColor(255, 255, 255)
		pdf.SetDrawColor(0, 0, 0)
		pdf.SetLineWidth(0.3)
		pdf.Circle(x, y, druckLochD/2, "FD")
		pdf.SetLineWidth(0.15)
		k := druckLochD/2 + 1.5
		pdf.Line(x-k, y, x+k, y)
		pdf.Line(x, y-k, x, y+k)
	}
	pdf.ClipEnd()

	// Schnittlinie und Schnittmarken außerhalb der Karte
	pdf.SetDrawColor(0, 0, 0)
	pdf.SetLineWidth(0.2)
	pdf.Rect(cx-h, cy-h, druckKarte, druckKarte, "D")
	for _, sx := range []float64{-1, 1} {
		for _, sy := range []float64{-1, 1} {
			x, y := cx+sx*h, cy+sy*h
			pdf.Line(x+sx*2, y, x+sx*7, y)
			pdf.Line(x, y+sy*2, x, y+sy*7)
		}
	}

	// Kontrollstrecke 100 mm
	y := cy + h + 16
	x0 := cx - 50
	pdf.SetLineWidth(0.3)
	pdf.Line(x0, y, x0+100, y)
	for i := 0; i <= 10; i++ {
		l := 1.5
		if i%5 == 0 {
			l = 3
		}
		pdf.Line(x0+float64(i)*10, y-l, x0+float64(i)*10, y)
	}
	pdf.SetFont("Helvetica", "", 8)
	pdf.SetTextColor(60, 60, 60)
	pdf.SetXY(x0, y+1)
	pdf.CellFormat(100, 4, tr("Kontrollstrecke 100 mm"), "", 1, "C", false, 0, "")
	pdf.SetXY(cx-h, y+8)
	pdf.MultiCell(druckKarte, 4, tr(fmt.Sprintf(
		"Drucken mit „Tatsächliche Größe“ bzw. 100 %% (nicht „An Seite anpassen“) und die Kontrollstrecke nachmessen. "+
			"Karte entlang der Außenlinie ausschneiden (%.0f × %.0f mm), die vier Befestigungslöcher Ø %.0f mm "+
			"(Lochabstand %.0f mm) ausstanzen.%s",
		druckKarte, druckKarte, druckLochD, druckLochAbst,
		map[bool]string{true: " Gestrichelt: Sichtkreis der Frontblende (Ø 170 mm).", false: ""}[sichtkreis])),
		"", "C", false)
}
