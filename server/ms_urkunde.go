// ============================================================================
// ms_urkunde.go – Einzel- und Mannschaftsurkunden einer Meisterschaft.
//
// Vorlage (ms_vorlagen): Hintergrund (JPEG, PNG oder die erste Seite einer
// PDF-Vorlage, per gofpdi als Vektor eingebettet), Schrift (eingebaut Times/Helvetica/
// Courier oder eine hochgeladene TrueType-Schrift, ms_fonts) und Textzeilen
// (layout): Text mit Platzhaltern, Hoehe auf der Seite (mm), Groesse (pt),
// Stil, Ausrichtung. Die Zeile "{mitglieder}" setzt bei Mannschaftsurkunden
// je Schuetze Name und Ergebnis.
//
// Beim Druck waehlbar: mit Hintergrund (weisses Papier) oder nur Text
// (vorgedrucktes Papier). Gedruckt werden die Plaetze 1..N je Ergebnisliste.
// ============================================================================
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
	"github.com/go-pdf/fpdf/contrib/gofpdi"
	"github.com/jackc/pgx/v5"
)

type msLine struct {
	Text  string  `json:"text"`
	Y     float64 `json:"y"`     // mm von oben (Grundlinie der Zeile ~ Mitte)
	Size  float64 `json:"size"`  // pt
	Style string  `json:"style"` // "", "B", "I", "BI"
	Align string  `json:"align"` // C | L | R
	X     float64 `json:"x"`     // mm: bei L linker Rand, bei R rechter Abstand, {mitglieder}: Einzug
}

type MSVorlage struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Art       string   `json:"art"`
	Font      string   `json:"font"`
	Layout    []msLine `json:"layout"`
	HasBG     bool     `json:"has_bg"`
	UpdatedAt string   `json:"updated_at"`
}

var msBuiltinFonts = []string{"Times", "Helvetica", "Courier"}

// Standard-Layouts nach dem Muster der Gau-Urkunde (A4 hochkant).
func msDefaultLayout(art string) []msLine {
	if art == "mannschaft" {
		return []msLine{
			{Text: "{meisterschaft}", Y: 142, Size: 34, Style: "B", Align: "C"},
			{Text: "Mannschaftsurkunde", Y: 162, Size: 24, Style: "B", Align: "C"},
			{Text: "{disziplin}", Y: 173, Size: 24, Style: "B", Align: "C"},
			{Text: "{klasse}", Y: 185, Size: 18, Style: "B", Align: "C"},
			{Text: "{platz}. Platz", Y: 197, Size: 24, Style: "B", Align: "C"},
			{Text: "{ergebnis} {einheit}", Y: 208, Size: 18, Style: "B", Align: "C"},
			{Text: "{mannschaft}", Y: 220, Size: 22, Style: "B", Align: "C"},
			{Text: "{mitglieder}", Y: 231, Size: 12, Style: "B", Align: "L", X: 52},
			{Text: "{datum}      {unterzeichner}", Y: 270, Size: 9, Align: "C"},
		}
	}
	return []msLine{
		{Text: "{meisterschaft}", Y: 154, Size: 34, Style: "B", Align: "C"},
		{Text: "{disziplin}", Y: 172, Size: 24, Style: "B", Align: "C"},
		{Text: "{klasse}", Y: 185, Size: 18, Style: "B", Align: "C"},
		{Text: "{platz}. Platz", Y: 201, Size: 22, Style: "B", Align: "C"},
		{Text: "{ergebnis} {einheit}", Y: 216, Size: 18, Style: "B", Align: "C"},
		{Text: "{name}", Y: 230, Size: 20, Style: "B", Align: "C"},
		{Text: "{verein}", Y: 244, Size: 14, Style: "B", Align: "C"},
		{Text: "{datum}      {unterzeichner}", Y: 262, Size: 9, Align: "C"},
	}
}

// ── Store ────────────────────────────────────────────────────────────────

func (s *Store) ListMSVorlagen(ctx context.Context) ([]MSVorlage, error) {
	rows, err := s.pool.Query(ctx, `SELECT id::text, name, art, font, layout, bg_data IS NOT NULL, updated_at
		FROM ms_vorlagen ORDER BY art, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MSVorlage{}
	for rows.Next() {
		var v MSVorlage
		var raw []byte
		var up time.Time
		if err := rows.Scan(&v.ID, &v.Name, &v.Art, &v.Font, &raw, &v.HasBG, &up); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(raw, &v.Layout)
		v.UpdatedAt = up.Format(time.RFC3339)
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) getMSVorlage(ctx context.Context, id string) (*MSVorlage, []byte, string, error) {
	var v MSVorlage
	var raw, bg []byte
	var mime *string
	err := s.pool.QueryRow(ctx, `SELECT id::text, name, art, font, layout, bg_data, bg_mime FROM ms_vorlagen WHERE id=$1::uuid`, id).
		Scan(&v.ID, &v.Name, &v.Art, &v.Font, &raw, &bg, &mime)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, "", &httpError{code: http.StatusNotFound, msg: "Vorlage nicht gefunden"}
	}
	if err != nil {
		return nil, nil, "", err
	}
	_ = json.Unmarshal(raw, &v.Layout)
	v.HasBG = bg != nil
	m := ""
	if mime != nil {
		m = *mime
	}
	return &v, bg, m, nil
}

func (s *Store) SaveMSVorlage(ctx context.Context, v MSVorlage) (string, error) {
	if strings.TrimSpace(v.Name) == "" {
		return "", errBadRequest("Name fehlt")
	}
	if v.Art != "mannschaft" {
		v.Art = "einzel"
	}
	if v.Font == "" {
		v.Font = "Times"
	}
	if len(v.Layout) == 0 && v.ID == "" {
		v.Layout = msDefaultLayout(v.Art)
	}
	raw, _ := json.Marshal(v.Layout)
	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO ms_vorlagen (id, name, art, font, layout)
		VALUES (COALESCE(NULLIF($1,'')::uuid, gen_random_uuid()), $2, $3, $4, $5::jsonb)
		ON CONFLICT (id) DO UPDATE SET name=EXCLUDED.name, art=EXCLUDED.art, font=EXCLUDED.font,
		       layout=EXCLUDED.layout, updated_at=now()
		RETURNING id::text`, v.ID, strings.TrimSpace(v.Name), v.Art, v.Font, string(raw)).Scan(&id)
	return id, err
}

// msLoadFont: TrueType-Daten einer hochgeladenen Schrift (nil = eingebaut).
func (s *Store) msLoadFont(ctx context.Context, name string) []byte {
	for _, b := range msBuiltinFonts {
		if b == name {
			return nil
		}
	}
	var data []byte
	_ = s.pool.QueryRow(ctx, `SELECT data FROM ms_fonts WHERE name=$1`, name).Scan(&data)
	return data
}

// importPDFPage: erste Seite einer PDF-Vorlage als Hintergrund (Vektor,
// samt Ebenen und Transparenz). gofpdi bricht bei defekten Dateien per
// panic ab - das wird hier in einen Fehler umgewandelt.
func importPDFPage(pdf *fpdf.Fpdf, imp *gofpdi.Importer, data []byte) (tpl int, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("PDF-Vorlage lässt sich nicht einlesen: %v", r)
		}
	}()
	rs := io.ReadSeeker(bytes.NewReader(data))
	tpl = imp.ImportPageFromStream(pdf, &rs, 1, "/MediaBox")
	return tpl, nil
}

// checkPDFVorlage: laesst sich die PDF als Hintergrund verwenden?
func checkPDFVorlage(data []byte) error {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.AddPage()
	imp := gofpdi.NewImporter()
	tpl, err := importPDFPage(pdf, imp, data)
	if err != nil {
		return err
	}
	func() {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("PDF-Vorlage lässt sich nicht verwenden: %v", r)
			}
		}()
		imp.UseImportedTemplate(pdf, tpl, 0, 0, 210, 297)
		err = pdf.Output(io.Discard)
	}()
	return err
}

// ── PDF ──────────────────────────────────────────────────────────────────

type msUrkundeDaten struct {
	Werte      map[string]string
	Mitglieder [][2]string // Name, Ergebnis
}

func msDE(v float64, dec bool) string {
	return strings.ReplaceAll(msFmt(v, dec), ".", ",")
}

// msUrkundePDF: eine Seite je Datensatz.
func (s *Store) msUrkundePDF(ctx context.Context, v *MSVorlage, bg []byte, bgMime string, daten []msUrkundeDaten, mitHintergrund bool) (*fpdf.Fpdf, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetAutoPageBreak(false, 0)
	pdf.SetMargins(0, 0, 0)
	pageW, pageH := pdf.GetPageSize()
	font := v.Font
	tr := func(s string) string { return s }
	// eigene Schrift: eine TTF-Datei = ein Schnitt (fett/kursiv als eigene
	// Schriftdatei hochladen), Stil der Zeilen wird dann ignoriert
	ownFont := false
	if data := s.msLoadFont(ctx, font); data != nil {
		pdf.AddUTF8FontFromBytes("urk", "", data)
		font, ownFont = "urk", true
	} else {
		if font == "" {
			font = "Times"
		}
		tr = pdf.UnicodeTranslatorFromDescriptor("")
	}
	bgName := ""
	var bgTpl func()
	if mitHintergrund && len(bg) > 0 && strings.Contains(bgMime, "pdf") {
		imp := gofpdi.NewImporter()
		tpl, err := importPDFPage(pdf, imp, bg)
		if err != nil {
			return nil, err
		}
		bgTpl = func() { imp.UseImportedTemplate(pdf, tpl, 0, 0, pageW, pageH) }
	} else if mitHintergrund && len(bg) > 0 {
		typ := "JPG"
		if strings.Contains(bgMime, "png") {
			typ = "PNG"
		}
		pdf.RegisterImageOptionsReader("bg", fpdf.ImageOptions{ImageType: typ}, bytes.NewReader(bg))
		if pdf.Err() {
			return nil, fmt.Errorf("Hintergrund: %v", pdf.Error())
		}
		bgName = "bg"
	}
	repl := func(t string, w map[string]string) string {
		for k, val := range w {
			t = strings.ReplaceAll(t, "{"+k+"}", val)
		}
		return strings.TrimSpace(t)
	}
	for _, d := range daten {
		pdf.AddPage()
		if bgName != "" {
			pdf.ImageOptions(bgName, 0, 0, pageW, pageH, false, fpdf.ImageOptions{}, 0, "")
		}
		if bgTpl != nil {
			bgTpl()
		}
		for _, ln := range v.Layout {
			size := ln.Size
			if size <= 0 {
				size = 14
			}
			style := strings.ToUpper(ln.Style)
			if (style != "B" && style != "I" && style != "BI") || ownFont {
				style = ""
			}
			pdf.SetFont(font, style, size)
			h := size * 0.3528 // pt -> mm
			if strings.TrimSpace(ln.Text) == "{mitglieder}" {
				x := ln.X
				if x <= 0 {
					x = 50
				}
				y := ln.Y
				for _, m := range d.Mitglieder {
					pdf.SetXY(x, y-h/2)
					pdf.CellFormat(pageW-2*x, h, tr(m[0]), "", 0, "L", false, 0, "")
					pdf.SetXY(x, y-h/2)
					pdf.CellFormat(pageW-2*x, h, tr(m[1]), "", 0, "R", false, 0, "")
					y += h * 1.6
				}
				continue
			}
			text := repl(ln.Text, d.Werte)
			if text == "" {
				continue
			}
			align := strings.ToUpper(ln.Align)
			x, w := 0.0, pageW
			switch align {
			case "L":
				x, w = ln.X, pageW-ln.X
			case "R":
				x, w = 0, pageW-ln.X
			default:
				align = "C"
			}
			pdf.SetXY(x, ln.Y-h/2)
			pdf.CellFormat(w, h, tr(text), "", 0, align, false, 0, "")
		}
	}
	if len(daten) == 0 {
		pdf.AddPage()
		pdf.SetFont("Helvetica", "", 12)
		pdf.SetXY(20, 30)
		pdf.CellFormat(0, 8, "Keine Platzierten in der Auswahl", "", 0, "L", false, 0, "")
	}
	return pdf, pdf.Error()
}

func msBaseWerte(m Meisterschaft) map[string]string {
	datum := fmtDateDE(m.UrkundeDatum)
	if datum == "" {
		datum = time.Now().Format("02.01.2006")
	}
	return map[string]string{
		"meisterschaft": m.Name, "ebene": msEbenen[m.Ebene], "jahr": m.Sportjahr,
		"veranstalter": m.Veranstalter, "ort": m.UrkundeOrt, "datum": datum, "unterzeichner": m.UrkundeName,
		"einheit": "Ringe",
	}
}

func copyWerte(base map[string]string) map[string]string {
	out := make(map[string]string, len(base)+12)
	for k, v := range base {
		out[k] = v
	}
	return out
}

// GET /api/meisterschaften/{id}/urkunden.pdf?art=einzel|mannschaft&gruppe=&bis=&hintergrund=1&vorlage=
func (a *APIServer) msUrkundenPDF(w http.ResponseWriter, r *http.Request) {
	if !a.msPDFAllowed(w, r) {
		return
	}
	ctx, id, q := r.Context(), r.PathValue("id"), r.URL.Query()
	m, err := a.store.GetMeisterschaft(ctx, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	art := q.Get("art")
	if art != "mannschaft" {
		art = "einzel"
	}
	vid := q.Get("vorlage")
	if vid == "" {
		vid = m.VorlageEinzel
		if art == "mannschaft" {
			vid = m.VorlageMannschaft
		}
	}
	if vid == "" {
		http.Error(w, "Keine Urkunden-Vorlage gewählt (Meisterschaft → Urkunden)", http.StatusBadRequest)
		return
	}
	v, bg, mime, err := a.store.getMSVorlage(ctx, vid)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	bis := m.UrkundePlaetze
	if n, err := strconv.Atoi(q.Get("bis")); err == nil && n > 0 {
		bis = n
	}
	groups, err := a.store.MSErgebnisse(ctx, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	groups = msFilterGroups(groups, art, q.Get("gruppe"))
	base := msBaseWerte(m)
	var daten []msUrkundeDaten
	for _, g := range groups {
		for _, e := range g.Einzel {
			if e.Place < 1 || e.Place > bis {
				continue
			}
			wv := copyWerte(base)
			wv["disziplin"], wv["klasse"], wv["platz"] = g.Disziplin, g.Klasse, strconv.Itoa(e.Place)
			wv["ergebnis"] = msDE(e.Total, g.Decimal)
			wv["vorname"], wv["nachname"] = e.FirstName, e.LastName
			wv["name"] = e.FirstName + " " + e.LastName
			wv["verein"], wv["mannschaft"] = e.ClubName, e.TeamName
			daten = append(daten, msUrkundeDaten{Werte: wv})
		}
		for _, t := range g.Teams {
			if t.Place < 1 || t.Place > bis {
				continue
			}
			wv := copyWerte(base)
			wv["disziplin"], wv["klasse"], wv["platz"] = g.Disziplin, g.Klasse, strconv.Itoa(t.Place)
			wv["ergebnis"] = msDE(t.Total, g.Decimal)
			wv["mannschaft"], wv["verein"], wv["name"] = t.Name, t.ClubName, t.Name
			d := msUrkundeDaten{Werte: wv}
			for _, e := range t.Members2 {
				d.Mitglieder = append(d.Mitglieder, [2]string{e.FirstName + " " + e.LastName, msDE(e.Total, g.Decimal) + " Ringe"})
			}
			daten = append(daten, d)
		}
	}
	pdf, err := a.store.msUrkundePDF(ctx, v, bg, mime, daten, q.Get("hintergrund") != "0")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `inline; filename="`+pdfFilenameSafe(m.Name+" Urkunden")+`.pdf"`)
	_ = pdf.Output(w)
}

// GET /api/ms-vorlagen/{vid}/vorschau.pdf?hintergrund=1 – Beispieldaten
func (a *APIServer) msVorlageVorschau(w http.ResponseWriter, r *http.Request) {
	if !a.msPDFAllowed(w, r) {
		return
	}
	ctx := r.Context()
	v, bg, mime, err := a.store.getMSVorlage(ctx, r.PathValue("vid"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	wv := map[string]string{"meisterschaft": "Gaumeisterschaft 2026", "ebene": "Gaumeisterschaft", "jahr": "2026",
		"veranstalter": "Musterschützengau", "ort": "Musterstadt", "datum": time.Now().Format("02.01.2006"),
		"unterzeichner": "Erika Musterfrau", "einheit": "Ringe", "disziplin": "Luftgewehr Auflage",
		"klasse": "Senioren I / w", "platz": "2", "ergebnis": "305,4", "vorname": "Max", "nachname": "Mustermann",
		"name": "Max Mustermann", "verein": "SV Musterhausen", "mannschaft": "SV Musterhausen 1"}
	d := msUrkundeDaten{Werte: wv}
	if v.Art == "mannschaft" {
		wv["ergebnis"], wv["name"] = "892,8", wv["mannschaft"]
		d.Mitglieder = [][2]string{{"Max Mustermann", "307,4 Ringe"}, {"Erika Musterfrau", "293,3 Ringe"}, {"Hans Beispiel", "292,1 Ringe"}}
	}
	pdf, err := a.store.msUrkundePDF(ctx, v, bg, mime, []msUrkundeDaten{d}, r.URL.Query().Get("hintergrund") != "0")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	_ = pdf.Output(w)
}

// ── HTTP Vorlagen / Schriften ────────────────────────────────────────────

func (a *APIServer) msListVorlagen(w http.ResponseWriter, r *http.Request) (any, error) {
	list, err := a.store.ListMSVorlagen(r.Context())
	if err != nil {
		return nil, err
	}
	fonts, err := a.store.listMSFonts(r.Context())
	if err != nil {
		return nil, err
	}
	names := append([]string{}, msBuiltinFonts...)
	for _, f := range fonts {
		names = append(names, f.Name)
	}
	return map[string]any{"vorlagen": list, "schriften": names,
		"standard": map[string]any{"einzel": msDefaultLayout("einzel"), "mannschaft": msDefaultLayout("mannschaft")}}, nil
}

func (a *APIServer) msSaveVorlage(w http.ResponseWriter, r *http.Request) (any, error) {
	v, err := decodeBody[MSVorlage](r)
	if err != nil {
		return nil, errBadRequest("ungültiger Body")
	}
	v.ID = r.PathValue("vid")
	id, err := a.store.SaveMSVorlage(r.Context(), v)
	if err != nil {
		return nil, err
	}
	return map[string]string{"id": id}, nil
}

func (a *APIServer) msDeleteVorlage(w http.ResponseWriter, r *http.Request) (any, error) {
	_, err := a.store.pool.Exec(r.Context(), `DELETE FROM ms_vorlagen WHERE id=$1::uuid`, r.PathValue("vid"))
	return map[string]bool{"ok": true}, err
}

func readUpload(r *http.Request, max int64) ([]byte, string, error) {
	if err := r.ParseMultipartForm(max); err != nil {
		return nil, "", errBadRequest("Upload fehlerhaft")
	}
	f, h, err := r.FormFile("file")
	if err != nil {
		return nil, "", errBadRequest("Datei fehlt")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, max))
	return data, h.Filename, err
}

func (a *APIServer) msUploadHintergrund(w http.ResponseWriter, r *http.Request) (any, error) {
	data, _, err := readUpload(r, 32<<20)
	if err != nil {
		return nil, err
	}
	mime := http.DetectContentType(data)
	switch {
	case strings.HasPrefix(mime, "image/jpeg"), strings.HasPrefix(mime, "image/png"):
	case strings.HasPrefix(mime, "application/pdf"):
		if err := checkPDFVorlage(data); err != nil {
			return nil, errBadRequest(err.Error())
		}
		mime = "application/pdf"
	default:
		return nil, errBadRequest("Hintergrund muss JPEG, PNG oder eine PDF-Datei mit Bild sein")
	}
	tag, err := a.store.pool.Exec(r.Context(), `UPDATE ms_vorlagen SET bg_data=$2, bg_mime=$3, updated_at=now() WHERE id=$1::uuid`,
		r.PathValue("vid"), data, mime)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, &httpError{code: http.StatusNotFound, msg: "Vorlage nicht gefunden"}
	}
	return map[string]any{"ok": true, "bytes": len(data)}, nil
}

func (a *APIServer) msDeleteHintergrund(w http.ResponseWriter, r *http.Request) (any, error) {
	_, err := a.store.pool.Exec(r.Context(), `UPDATE ms_vorlagen SET bg_data=NULL, bg_mime=NULL, updated_at=now() WHERE id=$1::uuid`, r.PathValue("vid"))
	return map[string]bool{"ok": true}, err
}

func (a *APIServer) msGetHintergrund(w http.ResponseWriter, r *http.Request) {
	if !a.msPDFAllowed(w, r) {
		return
	}
	_, bg, mime, err := a.store.getMSVorlage(r.Context(), r.PathValue("vid"))
	if err != nil || bg == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mime)
	_, _ = w.Write(bg)
}

type msFont struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (s *Store) listMSFonts(ctx context.Context) ([]msFont, error) {
	rows, err := s.pool.Query(ctx, `SELECT id::text, name FROM ms_fonts ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []msFont{}
	for rows.Next() {
		var f msFont
		if err := rows.Scan(&f.ID, &f.Name); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (a *APIServer) msListFonts(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.listMSFonts(r.Context())
}

func (a *APIServer) msUploadFont(w http.ResponseWriter, r *http.Request) (any, error) {
	data, fname, err := readUpload(r, 16<<20)
	if err != nil {
		return nil, err
	}
	// TrueType (0x00010000 / "true") oder OpenType mit TrueType-Konturen
	if len(data) < 4 || !(bytes.Equal(data[:4], []byte{0, 1, 0, 0}) || string(data[:4]) == "true") {
		return nil, errBadRequest("Bitte eine TrueType-Schrift (.ttf) hochladen")
	}
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(fname), filepath.Ext(fname))
	}
	for _, b := range msBuiltinFonts {
		if strings.EqualFold(b, name) {
			return nil, errBadRequest("Der Name ist für eine eingebaute Schrift reserviert")
		}
	}
	// Probe: laesst sich die Schrift einbetten?
	probe := fpdf.New("P", "mm", "A4", "")
	probe.AddUTF8FontFromBytes("probe", "", data)
	probe.AddPage()
	probe.SetFont("probe", "", 12)
	probe.CellFormat(10, 5, "ÄÖÜ äöü ß", "", 0, "L", false, 0, "")
	if err := probe.Output(io.Discard); err != nil {
		return nil, errBadRequest("Schrift lässt sich nicht verwenden: " + err.Error())
	}
	var id string
	err = a.store.pool.QueryRow(r.Context(), `INSERT INTO ms_fonts (name, data) VALUES ($1, $2)
		ON CONFLICT (name) DO UPDATE SET data = EXCLUDED.data RETURNING id::text`, name, data).Scan(&id)
	if err != nil {
		return nil, err
	}
	return map[string]string{"id": id, "name": name}, nil
}

func (a *APIServer) msDeleteFont(w http.ResponseWriter, r *http.Request) (any, error) {
	var name string
	_ = a.store.pool.QueryRow(r.Context(), `SELECT name FROM ms_fonts WHERE id=$1::uuid`, r.PathValue("fid")).Scan(&name)
	var used int
	_ = a.store.pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM ms_vorlagen WHERE font=$1`, name).Scan(&used)
	if used > 0 {
		return nil, errBadRequest("Die Schrift wird noch von einer Vorlage verwendet")
	}
	_, err := a.store.pool.Exec(r.Context(), `DELETE FROM ms_fonts WHERE id=$1::uuid`, r.PathValue("fid"))
	return map[string]bool{"ok": true}, err
}
