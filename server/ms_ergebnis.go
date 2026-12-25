// ============================================================================
// ms_ergebnis.go – Ergebnislisten einer Meisterschaft (Bildschirm, PDF, XML).
//
// Einzel: je Disziplin der Ausschreibung und Klasse. Mannschaft: je
// Disziplin und Mannschaftsklasse, Summe der Mannschaftsschuetzen.
// Wertung in Zehntel bei Zehntel-Disziplinen, sonst Ringe.
//
// Gleichstand: vorne ist, wer die bessere letzte Serie hat, dann die
// vorletzte usw.; sind alle Serien gleich, zaehlen die meisten Zehner. Bei
// Mannschaften dieselbe Regel mit den Seriensummen und Zehnern der
// Mannschaft. Wer auch dann gleich ist, erhaelt denselben Platz.
//
// AK (ausser Konkurrenz, starters.ak='ak'): am Ende der Einzelliste ohne
// Platz, nicht in Mannschaften, nicht im XML. AK von Mitarbeitern der
// Meisterschaft (ak='mitarbeiter') wird normal gewertet.
//
// XML: Meyton-Ergebnisliste (rl:ResultList, Version 0.2.2) fuer den Export
// in das Planungsprogramm - ein ResultRecord je Einzelstart mit Serien und
// Schuessen.
// ============================================================================
package main

import (
	"context"
	"encoding/xml"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
)

type msShot struct {
	No      int        `json:"no"`
	Series  int        `json:"series"`
	Ring    float64    `json:"ring"`
	Decimal float64    `json:"decimal"`
	Inner   bool       `json:"inner"`
	X, Y    *float64   `json:"-"`
	Teiler  *float64   `json:"-"`
	At      *time.Time `json:"-"`
	Count   int        `json:"-"` // >1: Serien-/Gesamteingabe
}

type msResult struct {
	MSStarter
	Place     int       `json:"place"`
	Series    []float64 `json:"series"`
	Total     float64   `json:"total"`
	Tens      int       `json:"tens"`
	InnerTens int       `json:"inner_tens"`
	Shots     int       `json:"shots"`
	Complete  bool      `json:"complete"`
	Durchgang string    `json:"durchgang"`  // Beginn RFC3339
	TensKnown bool      `json:"tens_known"` // false bei Serien-/Gesamteingabe
	shotList  []msShot
	sessionAt *time.Time
}

type msTeamResult struct {
	MSMannschaft
	Place    int        `json:"place"`
	Series   []float64  `json:"series"`
	Total    float64    `json:"total"`
	Tens     int        `json:"tens"`
	Complete bool       `json:"complete"`
	Members2 []msResult `json:"mitglieder"`
}

type msGroup struct {
	Key         string         `json:"key"`
	Art         string         `json:"art"` // einzel | mannschaft
	Disziplin   string         `json:"disziplin"`
	ExtNo       string         `json:"ext_no"`
	Klasse      string         `json:"klasse"`
	ClassCode   string         `json:"class_code"`
	Decimal     bool           `json:"decimal"`
	SeriesN     int            `json:"series_n"`
	Durchgaenge []string       `json:"durchgaenge"`
	Einzel      []msResult     `json:"einzel,omitempty"`
	Teams       []msTeamResult `json:"mannschaften,omitempty"`
	msDis       MSDisziplin
}

// msCompare: <0 wenn a vor b (Gesamt, Serien von hinten, Zehner).
func msCompare(at, bt float64, as, bs []float64, aTens, bTens int) int {
	const eps = 1e-6
	if math.Abs(at-bt) > eps {
		if at > bt {
			return -1
		}
		return 1
	}
	n := len(as)
	if len(bs) > n {
		n = len(bs)
	}
	for i := n - 1; i >= 0; i-- {
		var av, bv float64
		if i < len(as) {
			av = as[i]
		}
		if i < len(bs) {
			bv = bs[i]
		}
		if math.Abs(av-bv) > eps {
			if av > bv {
				return -1
			}
			return 1
		}
	}
	switch {
	case aTens > bTens:
		return -1
	case aTens < bTens:
		return 1
	}
	return 0
}

// msLoadResults: Ergebnis je Start (beste Session per starter_id).
func (s *Store) msLoadResults(ctx context.Context, eventID string) (map[string]*msResult, []MSStarter, error) {
	starters, err := s.ListMSStarter(ctx, eventID)
	if err != nil {
		return nil, nil, err
	}
	spsByStarter := map[string]int{}
	rows, err := s.pool.Query(ctx, `
		WITH best AS (
			SELECT DISTINCT ON (st.id) st.id AS starter_id, se.id AS session_id, se.started_at,
			       d.shots_per_series
			FROM starters st
			JOIN disciplines d ON d.id = st.discipline_id
			JOIN sessions se ON se.starter_id = st.id AND se.status::text <> 'aborted' AND se.stechen_no IS NULL
			LEFT JOIN v_session_results v ON v.session_id = se.id
			WHERE st.event_id = $1::uuid
			ORDER BY st.id, COALESCE(v.shot_count,0) DESC, se.started_at DESC NULLS LAST
		)
		SELECT b.starter_id::text, b.started_at, COALESCE(b.shots_per_series, 10),
		       ss.shot_no, COALESCE(ss.series_no, 0), (COALESCE(ss.eff_ring, floor(ss.eff_decimal_value)) - COALESCE(ss.penalty_rings,0))::float8,
		       (COALESCE(ss.eff_decimal_value, ss.eff_ring) - COALESCE(ss.penalty_rings,0))::float8,
		       COALESCE(ss.eff_is_inner_ten, FALSE),
		       COALESCE(ss.corrected_x_mm, ss.x_mm)::float8, COALESCE(ss.corrected_y_mm, ss.y_mm)::float8,
		       ss.eff_center_distance::float8, ss.fired_at, COALESCE(ss.aggregate_count, 1)
		FROM best b JOIN v_scoring_shots ss ON ss.effective_session_id = b.session_id
		ORDER BY b.starter_id, ss.shot_no`, eventID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	shots := map[string][]msShot{}
	at := map[string]*time.Time{}
	for rows.Next() {
		var sid string
		var sa *time.Time
		var sps int
		var sh msShot
		if err := rows.Scan(&sid, &sa, &sps, &sh.No, &sh.Series, &sh.Ring, &sh.Decimal, &sh.Inner,
			&sh.X, &sh.Y, &sh.Teiler, &sh.At, &sh.Count); err != nil {
			return nil, nil, err
		}
		shots[sid] = append(shots[sid], sh)
		at[sid] = sa
		spsByStarter[sid] = sps
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	dgAt := map[string]string{}
	if dl, err := s.ListMSDurchgaenge(ctx, eventID); err == nil {
		for _, d := range dl {
			dgAt[d.ID] = d.StartsAt
		}
	}
	out := map[string]*msResult{}
	for _, st := range starters {
		r := &msResult{MSStarter: st, shotList: shots[st.ID], sessionAt: at[st.ID], TensKnown: true}
		r.Durchgang = dgAt[st.DurchgangID]
		sps := spsByStarter[st.ID]
		if sps <= 0 {
			sps = 10
		}
		cum := 0
		for _, sh := range r.shotList {
			v := sh.Ring
			if st.Decimal {
				v = sh.Decimal
			}
			ser := sh.Series
			if ser <= 0 {
				ser = cum/sps + 1
			}
			for len(r.Series) < ser {
				r.Series = append(r.Series, 0)
			}
			r.Series[ser-1] += v
			r.Total += v
			if sh.Count > 1 {
				r.TensKnown = false
			} else if sh.Ring >= 10 {
				r.Tens++
			}
			if sh.Inner {
				r.InnerTens++
			}
			r.Shots += sh.Count
			cum += sh.Count
		}
		for i := range r.Series {
			r.Series[i] = math.Round(r.Series[i]*10) / 10
		}
		r.Total = math.Round(r.Total*10) / 10
		r.Complete = st.MatchShots == 0 || r.Shots >= st.MatchShots
		out[st.ID] = r
	}
	return out, starters, nil
}

// MSErgebnisse: alle Gruppen (Einzel, dann Mannschaft).
func (s *Store) MSErgebnisse(ctx context.Context, eventID string) ([]msGroup, error) {
	res, starters, err := s.msLoadResults(ctx, eventID)
	if err != nil {
		return nil, err
	}
	dis, err := s.ListMSDisziplinen(ctx, eventID)
	if err != nil {
		return nil, err
	}
	disByID := map[string]MSDisziplin{}
	for _, d := range dis {
		disByID[d.ID] = d
	}
	groups := map[string]*msGroup{}
	var order []string
	dgSet := map[string]map[string]bool{}
	for _, st := range starters {
		key := "e:" + st.MSDisziplinID + ":" + st.ClassID
		g := groups[key]
		if g == nil {
			d := disByID[st.MSDisziplinID]
			g = &msGroup{Key: key, Art: "einzel", Disziplin: d.Name, ExtNo: d.ExtNo, Klasse: st.ClassName,
				ClassCode: st.ClassCode, Decimal: d.DecimalScoring, msDis: d}
			groups[key] = g
			order = append(order, key)
			dgSet[key] = map[string]bool{}
		}
		r := res[st.ID]
		if r.Durchgang != "" {
			dgSet[key][r.Durchgang] = true
		}
		g.Einzel = append(g.Einzel, *r)
	}
	for _, key := range order {
		g := groups[key]
		rankEinzel(g)
		for d := range dgSet[key] {
			g.Durchgaenge = append(g.Durchgaenge, d)
		}
		sort.Strings(g.Durchgaenge)
	}
	// Mannschaften
	teams, err := s.ListMSMannschaften(ctx, eventID)
	if err != nil {
		return nil, err
	}
	var torder []string
	for _, t := range teams {
		key := "m:" + t.MSDisziplinID + ":" + t.ClassID
		g := groups[key]
		if g == nil {
			d := disByID[t.MSDisziplinID]
			g = &msGroup{Key: key, Art: "mannschaft", Disziplin: d.Name, ExtNo: d.ExtNo, Klasse: t.ClassName,
				Decimal: d.DecimalScoring, msDis: d}
			groups[key] = g
			torder = append(torder, key)
			dgSet[key] = map[string]bool{}
		}
		tr := msTeamResult{MSMannschaft: t}
		teamSize := disByID[t.MSDisziplinID].TeamSizeEff
		if teamSize <= 0 {
			teamSize = 3
		}
		tr.Complete = len(t.Members) >= teamSize
		for _, sid := range t.Members {
			r := res[sid]
			if r == nil || msAK(*r) {
				continue
			}
			tr.Members2 = append(tr.Members2, *r)
			tr.Total += r.Total
			tr.Tens += r.Tens
			for i, v := range r.Series {
				for len(tr.Series) <= i {
					tr.Series = append(tr.Series, 0)
				}
				tr.Series[i] += v
			}
			if !r.Complete {
				tr.Complete = false
			}
			if r.Durchgang != "" {
				dgSet[key][r.Durchgang] = true
			}
		}
		for i := range tr.Series {
			tr.Series[i] = math.Round(tr.Series[i]*10) / 10
		}
		tr.Total = math.Round(tr.Total*10) / 10
		sort.SliceStable(tr.Members2, func(i, j int) bool {
			return msCompare(tr.Members2[i].Total, tr.Members2[j].Total, tr.Members2[i].Series, tr.Members2[j].Series,
				tr.Members2[i].Tens, tr.Members2[j].Tens) < 0
		})
		g.Teams = append(g.Teams, tr)
	}
	sort.SliceStable(order, func(i, j int) bool { return groupLess(groups[order[i]], groups[order[j]]) })
	sort.SliceStable(torder, func(i, j int) bool { return groupLess(groups[torder[i]], groups[torder[j]]) })
	out := []msGroup{}
	for _, k := range order {
		out = append(out, *groups[k])
	}
	for _, k := range torder {
		g := groups[k]
		rankTeams(g)
		for d := range dgSet[k] {
			g.Durchgaenge = append(g.Durchgaenge, d)
		}
		sort.Strings(g.Durchgaenge)
		out = append(out, *g)
	}
	return out, nil
}

func groupLess(a, b *msGroup) bool {
	if a.ExtNo != b.ExtNo {
		return a.ExtNo < b.ExtNo
	}
	if a.ClassCode != b.ClassCode {
		return a.ClassCode < b.ClassCode
	}
	return a.Klasse < b.Klasse
}

// msAK: Start ausser Konkurrenz ohne Platz (Mitarbeiter-AK wird gewertet).
func msAK(e msResult) bool { return e.AK == "ak" }

func rankEinzel(g *msGroup) {
	sort.SliceStable(g.Einzel, func(i, j int) bool {
		a, b := g.Einzel[i], g.Einzel[j]
		if msAK(a) != msAK(b) {
			return !msAK(a)
		}
		if (a.Shots > 0) != (b.Shots > 0) {
			return a.Shots > 0
		}
		if c := msCompare(a.Total, b.Total, a.Series, b.Series, a.Tens, b.Tens); c != 0 {
			return c < 0
		}
		if a.LastName+a.FirstName != b.LastName+b.FirstName {
			return a.LastName+a.FirstName < b.LastName+b.FirstName
		}
		// gleichnamige Starts: feste Reihenfolge (sonst wechselt sie je Abruf)
		if a.ClubName != b.ClubName {
			return a.ClubName < b.ClubName
		}
		return a.ID < b.ID
	})
	for i := range g.Einzel {
		e := &g.Einzel[i]
		if len(e.Series) > g.SeriesN {
			g.SeriesN = len(e.Series)
		}
		if e.Shots == 0 || msAK(*e) {
			continue
		}
		e.Place = i + 1
		if i > 0 {
			p := g.Einzel[i-1]
			if p.Shots > 0 && !msAK(p) && msCompare(p.Total, e.Total, p.Series, e.Series, p.Tens, e.Tens) == 0 {
				e.Place = p.Place
			}
		}
	}
}

func rankTeams(g *msGroup) {
	has := func(t msTeamResult) bool { return len(t.Series) > 0 }
	sort.SliceStable(g.Teams, func(i, j int) bool {
		a, b := g.Teams[i], g.Teams[j]
		if has(a) != has(b) {
			return has(a)
		}
		if c := msCompare(a.Total, b.Total, a.Series, b.Series, a.Tens, b.Tens); c != 0 {
			return c < 0
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
	for i := range g.Teams {
		t := &g.Teams[i]
		if len(t.Series) > g.SeriesN {
			g.SeriesN = len(t.Series)
		}
		if !has(*t) {
			continue
		}
		t.Place = i + 1
		if i > 0 {
			p := g.Teams[i-1]
			if has(p) && msCompare(p.Total, t.Total, p.Series, t.Series, p.Tens, t.Tens) == 0 {
				t.Place = p.Place
			}
		}
	}
}

// msFilterGroups: art (einzel|mannschaft|leer) und gruppe (Key, leer = alle).
func msFilterGroups(groups []msGroup, art, key string) []msGroup {
	var out []msGroup
	for _, g := range groups {
		if (art == "" || art == "alle" || g.Art == art) && (key == "" || g.Key == key) {
			out = append(out, g)
		}
	}
	return out
}

func (a *APIServer) msErgebnisse(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.MSErgebnisse(r.Context(), r.PathValue("id"))
}

// ── PDF ──────────────────────────────────────────────────────────────────

func msFmt(v float64, dec bool) string {
	if dec {
		return fmt.Sprintf("%.1f", v)
	}
	return fmt.Sprintf("%.0f", v)
}

var msWochentag = []string{"Sonntag", "Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag"}

func msDurchgangText(iso string) string {
	t, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return ""
	}
	t = t.In(time.Local)
	return fmt.Sprintf("%s, %s   Startzeit: %s", msWochentag[t.Weekday()], t.Format("02.01.2006"), t.Format("15:04"))
}

func (a *APIServer) msErgebnissePDF(w http.ResponseWriter, r *http.Request) {
	if !a.msPDFAllowed(w, r) {
		return
	}
	ctx, id := r.Context(), r.PathValue("id")
	m, err := a.store.GetMeisterschaft(ctx, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	groups, err := a.store.MSErgebnisse(ctx, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	groups = msFilterGroups(groups, r.URL.Query().Get("art"), r.URL.Query().Get("gruppe"))
	pdf := buildMSErgebnisPDF(m, groups)
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `inline; filename="`+pdfFilenameSafe(m.Name+" Ergebnisse")+`.pdf"`)
	if err := pdf.Output(w); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func buildMSErgebnisPDF(m Meisterschaft, groups []msGroup) *fpdf.Fpdf {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(15, 14, 15)
	pdf.SetAutoPageBreak(true, 16)
	tr := pdf.UnicodeTranslatorFromDescriptor("")
	stamp := time.Now().Format("02.01.2006 um 15:04")
	pdf.SetFooterFunc(func() {
		pdf.SetY(-11)
		pdf.SetFont("Helvetica", "", 7)
		pdf.SetTextColor(110, 110, 110)
		pdf.CellFormat(0, 4, tr("Ergebnisliste · generiert am "+stamp), "", 0, "R", false, 0, "")
		pdf.SetTextColor(0, 0, 0)
	})
	left, _, right, _ := pdf.GetMargins()
	pageW, _ := pdf.GetPageSize()
	usable := pageW - left - right
	header := func(g msGroup, title string) {
		pdf.AddPage()
		pdf.SetFont("Helvetica", "B", 14)
		pdf.CellFormat(0, 7, tr(m.Name), "", 1, "C", false, 0, "")
		pdf.SetFont("Helvetica", "", 9)
		if d := fmtDateRangeDE(m.StartsOn, m.EndsOn); d != "" {
			pdf.CellFormat(0, 5, tr(d), "", 1, "C", false, 0, "")
		}
		pdf.Ln(5)
		pdf.SetFont("Helvetica", "B", 11)
		pdf.CellFormat(0, 6, tr("ERGEBNISSE"), "", 1, "L", false, 0, "")
		pdf.CellFormat(0, 6, tr(strings.ToUpper(title)), "", 1, "L", false, 0, "")
		pdf.SetFont("Helvetica", "", 9)
		for i, d := range g.Durchgaenge {
			lbl := ""
			if i == 0 {
				lbl = "Durchgänge:"
			}
			pdf.CellFormat(28, 4.5, tr(lbl), "", 0, "L", false, 0, "")
			pdf.CellFormat(0, 4.5, tr(msDurchgangText(d)), "", 1, "L", false, 0, "")
		}
		pdf.Ln(3)
	}
	for _, g := range groups {
		sn := g.SeriesN
		if sn == 0 {
			sn = 1
		}
		serW := 14.0
		if sn > 6 {
			serW = 84.0 / float64(sn)
		}
		wPlatz, wSnr, wPnr, wTot := 12.0, 13.0, 20.0, 17.0
		hatAK := false
		wName := usable - wPlatz - wSnr - wPnr - wTot - serW*float64(sn)
		cols := func(bold bool) {
			pdf.SetFont("Helvetica", "B", 8)
			pdf.SetFillColor(235, 235, 235)
			pdf.CellFormat(wPlatz, 6, tr("Platz"), "B", 0, "L", true, 0, "")
			pdf.CellFormat(wSnr, 6, tr("SNr"), "B", 0, "L", true, 0, "")
			if g.Art == "einzel" {
				pdf.CellFormat(wName, 6, tr("Name / Verein"), "B", 0, "L", true, 0, "")
				pdf.CellFormat(wPnr, 6, tr("PNr"), "B", 0, "L", true, 0, "")
			} else {
				pdf.CellFormat(wName, 6, tr("Mannschaft / Schütze"), "B", 0, "L", true, 0, "")
				pdf.CellFormat(wPnr, 6, tr("Nr / PassNr"), "B", 0, "L", true, 0, "")
			}
			for i := 0; i < sn; i++ {
				pdf.CellFormat(serW, 6, fmt.Sprintf("%d", i+1), "B", 0, "R", true, 0, "")
			}
			pdf.CellFormat(wTot, 6, tr("Total"), "B", 1, "R", true, 0, "")
		}
		series := func(list []float64, dec bool) {
			for i := 0; i < sn; i++ {
				v := ""
				if i < len(list) {
					v = msFmt(list[i], dec)
				}
				pdf.CellFormat(serW, 5, v, "", 0, "R", false, 0, "")
			}
		}
		title := g.Disziplin + " " + g.Klasse
		if g.Art == "mannschaft" {
			title += " Mannschaft"
		}
		header(g, title)
		cols(true)
		if g.Art == "einzel" {
			for _, e := range g.Einzel {
				if e.Shots == 0 {
					continue
				}
				if pdf.GetY() > 270 {
					header(g, title+" (Fortsetzung)")
					cols(true)
				}
				pdf.SetFont("Helvetica", "B", 9)
				platz := fmt.Sprintf("%d.", e.Place)
				if msAK(e) {
					platz, hatAK = "AK", true
				}
				pdf.CellFormat(wPlatz, 5, platz, "", 0, "R", false, 0, "")
				pdf.SetFont("Helvetica", "", 9)
				pdf.CellFormat(wSnr, 5, tr(e.StartNo), "", 0, "L", false, 0, "")
				pdf.CellFormat(wName, 5, truncateToWidth(pdf, tr, e.LastName+", "+e.FirstName, wName-1), "", 0, "L", false, 0, "")
				pdf.CellFormat(wPnr, 5, tr(e.PassNo), "", 0, "L", false, 0, "")
				series(e.Series, g.Decimal)
				pdf.SetFont("Helvetica", "B", 9)
				tot := msFmt(e.Total, g.Decimal)
				if !e.Complete {
					tot += "*"
				}
				pdf.CellFormat(wTot, 5, tot, "", 1, "R", false, 0, "")
				pdf.SetFont("Helvetica", "", 7.5)
				pdf.SetTextColor(90, 90, 90)
				pdf.CellFormat(wPlatz+wSnr, 4, "", "", 0, "L", false, 0, "")
				pdf.CellFormat(0, 4, truncateToWidth(pdf, tr, e.ClubName, wName+wPnr), "", 1, "L", false, 0, "")
				pdf.SetTextColor(0, 0, 0)
				pdf.Ln(0.8)
			}
		} else {
			for _, t := range g.Teams {
				if len(t.Series) == 0 {
					continue
				}
				if pdf.GetY() > 255 {
					header(g, title+" (Fortsetzung)")
					cols(true)
				}
				pdf.SetFont("Helvetica", "B", 9)
				pdf.CellFormat(wPlatz, 5, fmt.Sprintf("%d.", t.Place), "", 0, "R", false, 0, "")
				pdf.CellFormat(wSnr, 5, "", "", 0, "L", false, 0, "")
				pdf.CellFormat(wName, 5, truncateToWidth(pdf, tr, t.Name, wName-1), "", 0, "L", false, 0, "")
				no := ""
				if t.TeamNo > 0 {
					no = fmt.Sprintf("%d", t.TeamNo)
				}
				pdf.CellFormat(wPnr, 5, no, "", 0, "L", false, 0, "")
				series(t.Series, g.Decimal)
				tot := msFmt(t.Total, g.Decimal)
				if !t.Complete {
					tot += "*"
				}
				pdf.CellFormat(wTot, 5, tot, "", 1, "R", false, 0, "")
				pdf.SetFont("Helvetica", "", 8.5)
				for _, e := range t.Members2 {
					pdf.CellFormat(wPlatz, 4.5, "", "", 0, "L", false, 0, "")
					pdf.CellFormat(wSnr, 4.5, tr(e.StartNo), "", 0, "L", false, 0, "")
					pdf.CellFormat(wName, 4.5, truncateToWidth(pdf, tr, e.LastName+", "+e.FirstName, wName-1), "", 0, "L", false, 0, "")
					pdf.CellFormat(wPnr, 4.5, tr(e.PassNo), "", 0, "L", false, 0, "")
					series(e.Series, g.Decimal)
					pdf.CellFormat(wTot, 4.5, msFmt(e.Total, g.Decimal), "", 1, "R", false, 0, "")
				}
				pdf.Ln(1.5)
			}
		}
		pdf.Ln(2)
		pdf.SetFont("Helvetica", "", 7)
		pdf.SetTextColor(110, 110, 110)
		note := "Bei Gleichstand entscheidet die bessere letzte Serie, dann die vorletzte usw., danach die Zahl der Zehner. * = Ergebnis unvollständig."
		if hatAK {
			note += " AK = außer Konkurrenz (ohne Platzierung)."
		}
		pdf.MultiCell(0, 3.5, tr(note), "", "L", false)
		pdf.SetTextColor(0, 0, 0)
	}
	if len(groups) == 0 {
		pdf.AddPage()
		pdf.SetFont("Helvetica", "", 11)
		pdf.CellFormat(0, 8, tr("Keine Ergebnisse"), "", 1, "L", false, 0, "")
	}
	return pdf
}

// ── XML (Meyton-Ergebnisliste) ───────────────────────────────────────────

type xmlValue struct {
	Result int64  `xml:"Result"`
	Unit   string `xml:"Unit"`
}

type xmlShot struct {
	ShotID     int        `xml:"ShotID,attr"`
	IsInnerTen string     `xml:"IsInnerTen,attr,omitempty"`
	Coordinate *xmlCoord  `xml:"Coordinate,omitempty"`
	RingValue  []xmlValue `xml:"RingValue"`
	TimeStamp  *xmlTS     `xml:"TimeStamp,omitempty"`
}

type xmlCoord struct {
	C struct {
		Resolution int   `xml:"Resolution,attr"`
		X          int64 `xml:"X"`
		Y          int64 `xml:"Y"`
	} `xml:"CCoordinate"`
}

type xmlTS struct {
	DateTime  string `xml:"DateTime"`
	Hundredth int    `xml:"Hundredth"`
}

type xmlNameID struct {
	Name string `xml:"Name"`
	ID   string `xml:"ID"`
}

type xmlRecord struct {
	StartListID string `xml:"StartListID,attr"`
	StartID     string `xml:"StartID,attr"`
	LaneNo      int    `xml:"LaneNo,attr"`
	TargetID    string `xml:"TargetID,attr"`
	Shooter     struct {
		SportPassID string `xml:"SportPassID"`
		FamilyName  string `xml:"FamilyName"`
		GivenName   string `xml:"GivenName"`
		Gender      string `xml:"Gender"`
	} `xml:"Shooter"`
	MatchClass xmlNameID `xml:"MatchClass"`
	Club       xmlNameID `xml:"Club"`
	Federation struct {
		Name    string `xml:"Name"`
		ID      string `xml:"ID"`
		FedCode string `xml:"FedCode"`
	} `xml:"Federation"`
	Team        xmlNameID `xml:"Team"`
	Discipline  xmlNameID `xml:"Discipline"`
	Total       xmlValue  `xml:"Total"`
	ShotNoTotal int       `xml:"ShotNoTotal"`
	Aimings     struct {
		AimingData struct {
			AimingID     int `xml:"AimingID,attr"`
			AimingShotNo int `xml:"AimingShotNo"`
			Series       []struct {
				SeriesID   int      `xml:"SeriesID,attr"`
				ValueSerie xmlValue `xml:"ValueSerie"`
			} `xml:"Series"`
			AimingTotal xmlValue  `xml:"AimingTotal"`
			Shot        []xmlShot `xml:"Shot"`
		} `xml:"AimingData"`
	} `xml:"Aimings"`
}

func (a *APIServer) msErgebnisseXML(w http.ResponseWriter, r *http.Request) {
	if !a.msPDFAllowed(w, r) {
		return
	}
	ctx, id := r.Context(), r.PathValue("id")
	m, err := a.store.GetMeisterschaft(ctx, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	groups, err := a.store.MSErgebnisse(ctx, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	res, _, err := a.store.msLoadResults(ctx, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	dgNr := map[string]int{}
	if dl, err := a.store.ListMSDurchgaenge(ctx, id); err == nil {
		for _, d := range dl {
			dgNr[d.ID] = d.Nr
		}
	}
	groups = msFilterGroups(groups, "einzel", r.URL.Query().Get("gruppe"))
	var records []xmlRecord
	for _, g := range groups {
		for _, e0 := range g.Einzel {
			e := res[e0.ID]
			if e == nil || e.Shots == 0 || msAK(*e) {
				continue
			}
			records = append(records, msXMLRecord(g, e, dgNr[e.DurchgangID]))
		}
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+pdfFilenameSafe(m.Name+" Ergebnisse")+`.xml"`)
	fmt.Fprint(w, xml.Header)
	fmt.Fprint(w, `<rl:ResultList xmlns:rl="http://meyton.org/2011/Schema/ResultList" xmlns:me="http://meyton.org/2011/Schema/MEXmlTypes" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:schemaLocation="http://meyton.org/2011/Schema/ResultList file:/tftpboot/XML/Schema/Ergebnisliste.xsd" Version="0.2.2">`+"\n")
	enc := xml.NewEncoder(w)
	enc.Indent("    ", "    ")
	for _, rec := range records {
		if err := enc.EncodeElement(rec, xml.StartElement{Name: xml.Name{Local: "ResultRecord"}}); err != nil {
			return
		}
	}
	enc.Flush()
	fmt.Fprint(w, "\n</rl:ResultList>\n")
}

func msXMLRecord(g msGroup, e *msResult, dgNr int) xmlRecord {
	unit, mul := "Ring", 1.0
	if g.Decimal {
		unit, mul = "ZehntelRing", 10
	}
	val := func(v float64) xmlValue { return xmlValue{Result: int64(math.Round(v * mul)), Unit: unit} }
	var rec xmlRecord
	rec.StartListID = fmt.Sprintf("%d", dgNr)
	rec.StartID = e.StartNo
	rec.LaneNo = e.LaneNo
	if len(e.SessionID) >= 8 {
		rec.TargetID = e.SessionID[:8]
	}
	rec.Shooter.SportPassID = e.PassNo
	rec.Shooter.FamilyName = e.LastName
	rec.Shooter.GivenName = e.FirstName
	rec.Shooter.Gender = strings.ToUpper(e.Gender)
	rec.MatchClass = xmlNameID{Name: e.ClassName, ID: e.ClassCode}
	rec.Club = xmlNameID{Name: e.ClubName, ID: e.ClubNo}
	rec.Federation.ID = "0"
	if e.TeamName != "" {
		rec.Team = xmlNameID{Name: e.TeamName, ID: "0"}
	} else {
		rec.Team = xmlNameID{Name: e.ClubName, ID: "0"}
	}
	dn, did := g.msDis.ExportName, g.msDis.ExportID
	if dn == "" {
		dn = g.msDis.Name
	}
	if did == "" {
		did = g.msDis.ExtNo
	}
	rec.Discipline = xmlNameID{Name: dn, ID: did}
	rec.Total = val(e.Total)
	rec.ShotNoTotal = e.Shots
	ad := &rec.Aimings.AimingData
	ad.AimingID = 1
	ad.AimingShotNo = e.Shots
	for i, v := range e.Series {
		ad.Series = append(ad.Series, struct {
			SeriesID   int      `xml:"SeriesID,attr"`
			ValueSerie xmlValue `xml:"ValueSerie"`
		}{i + 1, val(v)})
	}
	ad.AimingTotal = val(e.Total)
	for i, sh := range e.shotList {
		if sh.Count > 1 {
			continue // Serien-/Gesamteingabe ohne Einzelschuesse
		}
		x := xmlShot{ShotID: i + 1}
		if sh.Inner {
			x.IsInnerTen = "true"
		}
		if sh.X != nil && sh.Y != nil {
			c := &xmlCoord{}
			c.C.Resolution = 100
			c.C.X = int64(math.Round(*sh.X * 100))
			c.C.Y = int64(math.Round(*sh.Y * 100))
			x.Coordinate = c
		}
		v := sh.Ring
		if g.Decimal {
			v = sh.Decimal
		}
		x.RingValue = append(x.RingValue, val(v))
		if sh.Teiler != nil {
			x.RingValue = append(x.RingValue, xmlValue{Result: int64(math.Round(*sh.Teiler)), Unit: "Teiler"})
		}
		if sh.At != nil {
			x.TimeStamp = &xmlTS{DateTime: sh.At.UTC().Format("2006-01-02T15:04:05Z"), Hundredth: sh.At.Nanosecond() / 10_000_000}
		}
		ad.Shot = append(ad.Shot, x)
	}
	return rec
}
