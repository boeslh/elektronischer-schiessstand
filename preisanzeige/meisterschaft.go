// ============================================================================
// meisterschaft.go – Anzeige-Typ "meisterschaft": Ergebnislisten einer
// Meisterschaft (server/ms_ergebnis.go) live auf einem Bildschirm.
//
// params (server/web/anzeigen.html):
//
//	{"meisterschaft_id": "...", "gruppen": ["e:<ms_disziplin>:<klasse>",
//	 "m:<ms_disziplin>:<mannschaftsklasse>", ...], "seconds": 10}
//
// Gruppen-Schluessel wie in server/ms_ergebnis.go (e = Einzel, m =
// Mannschaft); leere Liste = alle Listen der Meisterschaft.
//
// Wertung wie server/ms_ergebnis.go (Kopie - eigenes Modul): Gesamt, bei
// Gleichstand Serien von hinten, dann Zehner; AK am Ende ohne Platz
// (Mitarbeiter-AK normal); Mannschaft = Summe der Mitglieder. Zusaetzlich
// fuer noch nicht abgeschlossene Ergebnisse die Hochrechnung (Schnitt x
// Schusszahl, wie beim Rundenwettkampf, rwk_dynamisch.go hochrechnung):
// platziert wird nach Ergebnis bzw. Hochrechnung. Mannschaften: Summe der
// Hochrechnungen der Mitglieder (ohne Schuss 0).
//
// Die Seite holt die Daten als JSON (/anzeige/{id}/meisterschaft.json),
// misst, wie viele Zeilen auf den Bildschirm passen, und blaettert: Seiten
// einer Liste, dann die naechste Liste, je nach "seconds" Sekunden; nach
// jedem Wechsel werden die Daten neu geholt.
// ============================================================================
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type msAnzParams struct {
	MeisterschaftID string   `json:"meisterschaft_id"`
	Gruppen         []string `json:"gruppen"`
	Seconds         int      `json:"seconds"`
}

func (p *msAnzParams) defaults() {
	if p.Seconds < 3 {
		p.Seconds = 10
	}
	if p.Seconds > 300 {
		p.Seconds = 300
	}
}

// msAnzRow: eine Zeile der Anzeige (Schuetze bzw. Mannschaft).
type msAnzRow struct {
	Place      int       `json:"place"` // 0 = ohne Platz (kein Schuss, AK)
	Name       string    `json:"name"`
	Sub        string    `json:"sub"` // Verein bzw. Mannschaftsschuetzen
	Series     []float64 `json:"series"`
	Total      float64   `json:"total"`
	HR         float64   `json:"hr"` // Hochrechnung (nur unvollstaendig)
	Shots      int       `json:"shots"`
	MatchShots int       `json:"match_shots"`
	Complete   bool      `json:"complete"`
	AK         bool      `json:"ak"`

	tens   int
	rankBy float64 // Ergebnis bzw. Hochrechnung
}

type msAnzGroup struct {
	Key     string     `json:"key"`
	Art     string     `json:"art"` // einzel | mannschaft
	Title   string     `json:"title"`
	Decimal bool       `json:"decimal"`
	SeriesN int        `json:"series_n"`
	Rows    []msAnzRow `json:"rows"`

	extNo, classCode string
}

type msAnzData struct {
	Name   string       `json:"name"`
	Groups []msAnzGroup `json:"groups"`
	Stand  string       `json:"stand"`
}

type msAnzStarter struct {
	id, last, first, club, msDis, classID, teamID, ak string
	disName, extNo, className, classCode              string
	matchShots, sps                                   int
	decimal                                           bool
	series                                            []float64
	total                                             float64
	tens, shots                                       int
}

func (s *msAnzStarter) hr() (float64, bool) {
	v, ok := hochrechnung(s.total, s.shots, s.matchShots)
	if ok {
		v = math.Round(v*10) / 10
	}
	return v, ok
}

// msAnzCompare: <0 wenn a vor b - nach Ergebnis/Hochrechnung; bei
// Gleichstand abgeschlossener Ergebnisse Serien von hinten, dann Zehner.
func msAnzCompare(a, b msAnzRow) int {
	const eps = 1e-6
	if math.Abs(a.rankBy-b.rankBy) > eps {
		if a.rankBy > b.rankBy {
			return -1
		}
		return 1
	}
	if !a.Complete || !b.Complete {
		return 0
	}
	n := len(a.Series)
	if len(b.Series) > n {
		n = len(b.Series)
	}
	for i := n - 1; i >= 0; i-- {
		var av, bv float64
		if i < len(a.Series) {
			av = a.Series[i]
		}
		if i < len(b.Series) {
			bv = b.Series[i]
		}
		if math.Abs(av-bv) > eps {
			if av > bv {
				return -1
			}
			return 1
		}
	}
	switch {
	case a.tens > b.tens:
		return -1
	case a.tens < b.tens:
		return 1
	}
	return 0
}

// msAnzRank: sortieren und Plaetze vergeben (AK und ohne Schuss am Ende,
// ohne Platz; Gleichstand = gleicher Platz).
func msAnzRank(rows []msAnzRow) {
	rank := func(r msAnzRow) int { // 0 = gewertet, 1 = ohne Schuss, 2 = AK
		switch {
		case r.AK:
			return 2
		case r.Shots == 0:
			return 1
		}
		return 0
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if rank(a) != rank(b) {
			return rank(a) < rank(b)
		}
		if c := msAnzCompare(a, b); c != 0 {
			return c < 0
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Sub < b.Sub // gleichnamige: feste Reihenfolge (Verein)
	})
	for i := range rows {
		if rank(rows[i]) != 0 {
			continue
		}
		rows[i].Place = i + 1
		if i > 0 && rank(rows[i-1]) == 0 && msAnzCompare(rows[i-1], rows[i]) == 0 {
			rows[i].Place = rows[i-1].Place
		}
	}
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

// loadMSAnzeige: Listen einer Meisterschaft (gruppen leer = alle).
func loadMSAnzeige(ctx context.Context, pool *pgxpool.Pool, eventID string, gruppen []string) (*msAnzData, error) {
	d := &msAnzData{Stand: time.Now().Format("15:04")}
	if err := pool.QueryRow(ctx, `SELECT name FROM events WHERE id = $1::uuid AND type = 'meister'`, eventID).Scan(&d.Name); err != nil {
		return nil, fmt.Errorf("Meisterschaft nicht gefunden")
	}
	rows, err := pool.Query(ctx, `
		SELECT st.id::text, sh.last_name, sh.first_name, COALESCE(c.name,''),
		       st.ms_disziplin_id::text, COALESCE(st.class_id::text,''), COALESCE(st.team_id::text,''), COALESCE(st.ak,''),
		       md.name, md.ext_no, COALESCE(cl.name,''), COALESCE(cl.code,''),
		       d.match_shot_count, COALESCE(d.shots_per_series,10), d.decimal_scoring
		FROM starters st
		JOIN shooters sh ON sh.id = st.shooter_id
		JOIN ms_disziplinen md ON md.id = st.ms_disziplin_id
		JOIN disciplines d ON d.id = st.discipline_id
		LEFT JOIN clubs c ON c.id = COALESCE(st.club_id, sh.club_id)
		LEFT JOIN shooter_classes cl ON cl.id = st.class_id
		WHERE st.event_id = $1::uuid`, eventID)
	if err != nil {
		return nil, err
	}
	starters := map[string]*msAnzStarter{}
	var order []*msAnzStarter
	for rows.Next() {
		s := &msAnzStarter{}
		if err := rows.Scan(&s.id, &s.last, &s.first, &s.club, &s.msDis, &s.classID, &s.teamID, &s.ak,
			&s.disName, &s.extNo, &s.className, &s.classCode, &s.matchShots, &s.sps, &s.decimal); err != nil {
			rows.Close()
			return nil, err
		}
		if s.sps <= 0 {
			s.sps = 10
		}
		starters[s.id] = s
		order = append(order, s)
	}
	rows.Close()

	// Schuesse der besten Session je Start (wie server/ms_ergebnis.go)
	srows, err := pool.Query(ctx, `
		WITH best AS (
			SELECT DISTINCT ON (st.id) st.id AS starter_id, se.id AS session_id
			FROM starters st
			JOIN sessions se ON se.starter_id = st.id AND se.status::text <> 'aborted' AND se.stechen_no IS NULL
			LEFT JOIN v_session_results v ON v.session_id = se.id
			WHERE st.event_id = $1::uuid
			ORDER BY st.id, COALESCE(v.shot_count,0) DESC, se.started_at DESC NULLS LAST
		)
		SELECT b.starter_id::text, COALESCE(ss.series_no, 0),
		       (COALESCE(ss.eff_ring, floor(ss.eff_decimal_value)) - COALESCE(ss.penalty_rings,0))::float8,
		       (COALESCE(ss.eff_decimal_value, ss.eff_ring) - COALESCE(ss.penalty_rings,0))::float8,
		       COALESCE(ss.aggregate_count, 1)
		FROM best b JOIN v_scoring_shots ss ON ss.effective_session_id = b.session_id
		ORDER BY b.starter_id, ss.shot_no`, eventID)
	if err != nil {
		return nil, err
	}
	cum := map[string]int{}
	for srows.Next() {
		var sid string
		var ser, cnt int
		var ring, dec float64
		if srows.Scan(&sid, &ser, &ring, &dec, &cnt) != nil {
			continue
		}
		s := starters[sid]
		if s == nil {
			continue
		}
		v := ring
		if s.decimal {
			v = dec
		}
		if ser <= 0 {
			ser = cum[sid]/s.sps + 1
		}
		for len(s.series) < ser {
			s.series = append(s.series, 0)
		}
		s.series[ser-1] += v
		s.total += v
		if cnt <= 1 && ring >= 10 {
			s.tens++
		}
		s.shots += cnt
		cum[sid] += cnt
	}
	srows.Close()
	for _, s := range order {
		for i := range s.series {
			s.series[i] = round1(s.series[i])
		}
		s.total = round1(s.total)
	}

	want := map[string]bool{}
	for _, g := range gruppen {
		want[g] = true
	}
	use := func(key string) bool { return len(want) == 0 || want[key] }
	groups := map[string]*msAnzGroup{}
	var gorder []string
	addGroup := func(key, art, title, extNo, classCode string, decimal bool) *msAnzGroup {
		g := groups[key]
		if g == nil {
			g = &msAnzGroup{Key: key, Art: art, Title: title, Decimal: decimal, extNo: extNo, classCode: classCode}
			groups[key] = g
			gorder = append(gorder, key)
		}
		return g
	}
	// Einzel
	for _, s := range order {
		key := "e:" + s.msDis + ":" + s.classID
		if !use(key) {
			continue
		}
		g := addGroup(key, "einzel", strings.TrimSpace(s.disName+" · "+s.className), s.extNo, s.classCode, s.decimal)
		r := msAnzRow{Name: s.last + ", " + s.first, Sub: s.club, Series: s.series, Total: s.total, Shots: s.shots,
			MatchShots: s.matchShots, AK: s.ak == "ak", tens: s.tens, rankBy: s.total}
		r.Complete = s.matchShots > 0 && s.shots >= s.matchShots
		if hr, ok := s.hr(); ok && !r.Complete {
			r.HR, r.rankBy = hr, hr
		}
		g.Rows = append(g.Rows, r)
	}
	// Mannschaften
	trows, err := pool.Query(ctx, `
		SELECT t.id::text, t.name, t.ms_disziplin_id::text, COALESCE(t.class_id::text,''), COALESCE(cl.name,''),
		       COALESCE(cl.code,''), md.name, md.ext_no, COALESCE(md.team_size, ms.team_size, 3), d.decimal_scoring
		FROM teams t
		JOIN ms_disziplinen md ON md.id = t.ms_disziplin_id
		JOIN disciplines d ON d.id = md.discipline_id
		LEFT JOIN ms_settings ms ON ms.event_id = t.event_id
		LEFT JOIN shooter_classes cl ON cl.id = t.class_id
		WHERE t.event_id = $1::uuid`, eventID)
	if err != nil {
		return nil, err
	}
	for trows.Next() {
		var id, name, msDis, classID, className, classCode, disName, extNo string
		var size int
		var decimal bool
		if trows.Scan(&id, &name, &msDis, &classID, &className, &classCode, &disName, &extNo, &size, &decimal) != nil {
			continue
		}
		key := "m:" + msDis + ":" + classID
		if !use(key) {
			continue
		}
		g := addGroup(key, "mannschaft", strings.TrimSpace(disName+" · "+className+" · Mannschaft"), extNo, classCode, decimal)
		r := msAnzRow{Name: name, Complete: true}
		var members []string
		n := 0
		for _, s := range order {
			if s.teamID != id || s.ak == "ak" {
				continue
			}
			n++
			members = append(members, s.last)
			r.Total += s.total
			r.tens += s.tens
			r.Shots += s.shots
			r.MatchShots += s.matchShots
			for i, v := range s.series {
				for len(r.Series) <= i {
					r.Series = append(r.Series, 0)
				}
				r.Series[i] += v
			}
			hr, ok := s.hr()
			if !ok {
				hr = 0
			}
			r.HR += hr
			if s.matchShots == 0 || s.shots < s.matchShots {
				r.Complete = false
			}
		}
		if n < size {
			r.Complete = false
		}
		for i := range r.Series {
			r.Series[i] = round1(r.Series[i])
		}
		r.Total, r.HR = round1(r.Total), round1(r.HR)
		r.Sub = strings.Join(members, ", ")
		r.rankBy = r.Total
		if !r.Complete {
			r.rankBy = r.HR
		} else {
			r.HR = 0
		}
		g.Rows = append(g.Rows, r)
	}
	trows.Close()

	for _, k := range gorder {
		g := groups[k]
		msAnzRank(g.Rows)
		for _, r := range g.Rows {
			if len(r.Series) > g.SeriesN {
				g.SeriesN = len(r.Series)
			}
		}
	}
	// Reihenfolge: wie konfiguriert, sonst Einzel vor Mannschaft, Nummer, Klasse
	pos := map[string]int{}
	for i, k := range gruppen {
		pos[k] = i
	}
	sort.SliceStable(gorder, func(i, j int) bool {
		a, b := groups[gorder[i]], groups[gorder[j]]
		if len(pos) > 0 {
			return pos[a.Key] < pos[b.Key]
		}
		if a.Art != b.Art {
			return a.Art == "einzel"
		}
		if a.extNo != b.extNo {
			return a.extNo < b.extNo
		}
		return a.classCode < b.classCode
	})
	for _, k := range gorder {
		d.Groups = append(d.Groups, *groups[k])
	}
	return d, nil
}

func (h *anzeigeHandler) handleMSJSON(w http.ResponseWriter, r *http.Request) {
	slot := loadAnzeigeSlot(r.Context(), h.pool, r.PathValue("id"))
	var p msAnzParams
	_ = json.Unmarshal(slot.Params, &p)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if slot.Type != "meisterschaft" || p.MeisterschaftID == "" {
		json.NewEncoder(w).Encode(map[string]string{"error": "keine Meisterschaft konfiguriert"})
		return
	}
	d, err := loadMSAnzeige(r.Context(), h.pool, p.MeisterschaftID, p.Gruppen)
	if err != nil {
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	json.NewEncoder(w).Encode(d)
}

func renderMSAnzeige(w io.Writer, slot anzeigeSlot) {
	var p msAnzParams
	_ = json.Unmarshal(slot.Params, &p)
	p.defaults()
	fmt.Fprintf(w, msAnzPage, html.EscapeString(nzMS(slot.Name, "Meisterschaft")), slot.ID, p.Seconds)
}

func nzMS(s, d string) string {
	if strings.TrimSpace(s) == "" {
		return d
	}
	return s
}

// msAnzPage: %s Titel, %d Slot-ID, %d Sekunden je Seite.
const msAnzPage = `<!DOCTYPE html>
<html lang="de"><head><meta charset="UTF-8">
<title>%s</title>
<style>
  :root{--bg:#0c0f14;--panel:#141a22;--line:#26303c;--text:#e6edf3;--dim:#7d8b99;--acc:#4ab8a0;--hr:#e0b050}
  *{box-sizing:border-box;margin:0;padding:0}
  body{background:var(--bg);color:var(--text);font-family:system-ui,sans-serif;height:100vh;overflow:hidden;
       display:flex;flex-direction:column;padding:1.2vh 1.4vw;font-size:clamp(13px,1.55vw,34px)}
  #head{display:flex;align-items:baseline;gap:1em;border-bottom:2px solid var(--line);padding-bottom:.35em;margin-bottom:.4em}
  #ms{font-size:.75em;color:var(--dim);white-space:nowrap}
  #title{font-size:1.35em;font-weight:800;flex:1;min-width:0;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
  #page{font-size:.7em;color:var(--dim);white-space:nowrap}
  #clock{font-size:1.1em;font-weight:800;font-variant-numeric:tabular-nums}
  #body{flex:1;min-height:0;overflow:hidden}
  table{width:100%%;border-collapse:collapse;table-layout:auto}
  th{font-size:.6em;color:var(--dim);font-weight:600;text-transform:uppercase;letter-spacing:.05em;text-align:left;padding:.2em .4em;border-bottom:1px solid var(--line)}
  td{padding:.18em .4em;border-bottom:1px solid rgba(255,255,255,.06);white-space:nowrap;vertical-align:baseline}
  tr:nth-child(even) td{background:rgba(255,255,255,.025)}
  .pl{text-align:right;font-weight:800;width:3em}
  .nm{font-weight:700;overflow:hidden;text-overflow:ellipsis;max-width:40vw}
  .sub{font-size:.62em;color:var(--dim);font-weight:400;margin-left:.5em}
  .sr{font-size:.75em;color:var(--dim);text-align:right;font-variant-numeric:tabular-nums}
  .num{text-align:right;font-variant-numeric:tabular-nums}
  .tot{font-weight:800;color:var(--acc);font-size:1.1em}
  .hr{color:var(--hr);font-weight:700}
  .sc{font-size:.65em;color:var(--dim)}
  tr.ak td{opacity:.55}
  tr.open .tot{color:var(--text)}
  #foot{font-size:.55em;color:var(--dim);display:flex;justify-content:space-between;padding-top:.3em}
  #msg{color:var(--dim);display:flex;align-items:center;justify-content:center;height:100%%;font-size:1.3em;text-align:center}
</style></head><body>
<div id="head"><span id="ms"></span><span id="title"></span><span id="page"></span><span id="clock"></span></div>
<div id="body"><div id="msg">lädt …</div></div>
<div id="foot"><span>HR = Hochrechnung (Platzierung bei noch nicht abgeschlossenen Ergebnissen) · AK = außer Konkurrenz</span><span id="stand"></span></div>
<script>
const SLOT = %d, SECONDS = %d;
let data = null, pages = [], idx = 0;
const esc = s => String(s ?? '').replace(/[&<>"]/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]));
const fmt = (v, dec) => dec ? v.toFixed(1).replace('.', ',') : String(Math.round(v));
function clock() { document.getElementById('clock').textContent = new Date().toLocaleTimeString('de-DE', {hour:'2-digit', minute:'2-digit'}); }
setInterval(clock, 1000); clock();
function rowHTML(g, r) {
  const n = g.series_n, ser = Array.from({length: n}, (_, i) => '<td class="sr">' + (r.series && r.series[i] != null ? fmt(r.series[i], g.decimal) : '') + '</td>').join('');
  const place = r.ak ? 'AK' : (r.place ? r.place + '.' : '');
  const hr = !r.complete && r.shots ? '<span class="hr">' + fmt(r.hr, g.decimal) + '</span>' : '';
  const sc = !r.complete && r.shots ? '<span class="sc">' + r.shots + '/' + r.match_shots + '</span>' : '';
  return '<tr class="' + (r.ak ? 'ak ' : '') + (r.complete ? '' : 'open') + '"><td class="pl">' + place + '</td>' +
    '<td class="nm">' + esc(r.name) + (r.sub ? '<span class="sub">' + esc(r.sub) + '</span>' : '') + '</td>' + ser +
    '<td class="num sc">' + sc + '</td><td class="num tot">' + (r.shots ? fmt(r.total, g.decimal) : '–') + '</td><td class="num">' + hr + '</td></tr>';
}
function tableHTML(g, rows) {
  const ser = Array.from({length: g.series_n}, (_, i) => '<th class="num">' + (i + 1) + '</th>').join('');
  return '<table><thead><tr><th class="pl">Pl.</th><th>' + (g.art === 'mannschaft' ? 'Mannschaft' : 'Name') + '</th>' + ser +
    '<th></th><th class="num">Gesamt</th><th class="num">HR</th></tr></thead><tbody>' + rows.map(r => rowHTML(g, r)).join('') + '</tbody></table>';
}
// Seiten: je Liste so viele Zeilen, wie auf den Bildschirm passen
function buildPages() {
  const body = document.getElementById('body');
  pages = [];
  for (const g of data.groups || []) {
    if (!g.rows.length) { pages.push({g, rows: [], no: 1, of: 1}); continue; }
    body.innerHTML = tableHTML(g, g.rows);
    const head = body.querySelector('thead').offsetHeight;
    const trs = [...body.querySelectorAll('tbody tr')];
    const avail = body.clientHeight - head;
    let chunks = [], cur = [], used = 0;
    trs.forEach((tr, i) => {
      const h = tr.offsetHeight;
      if (cur.length && used + h > avail) { chunks.push(cur); cur = []; used = 0; }
      cur.push(g.rows[i]); used += h;
    });
    if (cur.length) chunks.push(cur);
    chunks.forEach((rows, i) => pages.push({g, rows, no: i + 1, of: chunks.length}));
  }
}
function show() {
  const body = document.getElementById('body');
  if (!pages.length) { body.innerHTML = '<div id="msg">Keine Ergebnislisten</div>'; return; }
  if (idx >= pages.length) idx = 0;
  const p = pages[idx];
  document.getElementById('title').textContent = p.g.title;
  document.getElementById('page').textContent = p.of > 1 ? 'Seite ' + p.no + '/' + p.of : '';
  body.innerHTML = p.rows.length ? tableHTML(p.g, p.rows) : '<div id="msg">Noch keine Starts</div>';
}
async function load() {
  try {
    const r = await fetch(location.pathname.replace(/\/$/, '') + '/meisterschaft.json', {cache: 'no-store'});
    const d = await r.json();
    if (d.error) { document.getElementById('body').innerHTML = '<div id="msg">' + esc(d.error) + '</div>'; data = null; return; }
    data = d;
    document.getElementById('ms').textContent = d.name;
    document.getElementById('stand').textContent = 'Stand ' + d.stand;
    const cur = pages[idx];
    buildPages();
    // gleiche Liste/Seite beibehalten, falls vorhanden
    if (cur) { const j = pages.findIndex(p => p.g.key === cur.g.key && p.no === cur.no); idx = j >= 0 ? j : 0; }
  } catch (e) { /* naechster Versuch beim naechsten Wechsel */ }
}
async function tick() {
  idx++;
  if (idx >= pages.length) idx = 0;
  await load();
  if (data) show();
}
load().then(() => { idx = 0; if (data) show(); setInterval(tick, SECONDS * 1000); });
window.addEventListener('resize', () => { if (data) { buildPages(); show(); } });
</script></body></html>`
