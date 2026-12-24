package main

// protokoll.go: Protokoll-Seite (Kachel "protokoll") - Anzeige, CSV-Export
// und Bereinigung des audit_log.
//
// Bereinigung: nur Admin, nur Eintraege aelter als mindestens 365 Tage
// (zusaetzlich per Trigger trg_audit_log_protect in der Datenbank erzwungen).
// Vorher wird automatisch ein Backup angelegt; die Bereinigung selbst wird
// protokolliert.

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

const protokollMinTage = 365

// Kategorien der Protokoll-Seite -> Aktionen (action_type).
var protokollKategorien = map[string][]string{
	"schuesse": {"shot_annulled", "shot_value_corrected", "shot_correction_reverted",
		"session_recalibrated", "shot_recorded", "shot_reassigned", "shot_reclassified",
		"penalty_applied", "series_repeated", "malfunction_accepted", "malfunction_rejected",
		"card_yellow", "card_green", "time_adjusted", "calibration_changed", "lane_changed"},
	"ergebnisse": {"manual_score_entry", "ps_kauf_scheibe_vor_nachschuss_marked",
		"ps_kauf_scheibe_schiesstag_corrected", "ps_kauf_scheibe_reassigned"},
	"kasse": {"kasse_aufladung", "kasse_auszahlung", "kasse_kauf", "kasse_rueckgabe"},
	"loeschen": {"competition_deleted", "starter_removed", "shooter_deleted",
		"preisschiessen_deleted", "archive_deleted", "selection_deleted", "factory_reset",
		"backup_restored", "audit_purged"},
	"durchgaenge": {"session_started", "session_finished"},
	"verwaltung":  {"role_switched", "ps_kind_changed", "lane_added", "lane_removed", "ms_import"},
	// Zuordnung nach Quelle/Scheibenart statt Aktion, siehe protokollKategorieSQL
	"import":       {},
	"anwesenheit":  {},
	"wertmaschine": {},
}

// protokollKategorieSQL: Bereich eines Eintrags (Alias a = audit_log,
// d = disciplines der Session). Vorrang haben die Sonderregeln:
//   - import:       Meyton-Import (Ergebnis bzw. Schiesstag aus dem Import)
//   - wertmaschine: Ergebnis von der Wertmaschine
//   - anwesenheit:  Teilnahme-Scheiben (Vereinsabend-Anwesenheit) und das
//     Austragen der Anwesenheit
func protokollKategorieSQL() string {
	var b strings.Builder
	b.WriteString(`CASE
	  WHEN a.action::text = 'manual_score_entry' AND a.details->>'source' = 'meyton' THEN 'import'
	  WHEN a.action::text = 'manual_score_entry' AND a.details->>'source' = 'wertmaschine' THEN 'wertmaschine'
	  WHEN a.action::text = 'shot_annulled' AND a.details->>'reason' = 'Anwesenheit ausgetragen' THEN 'anwesenheit'
	  WHEN a.action::text = 'kasse_rueckgabe' AND a.details->>'notiz' = 'Anwesenheit ausgetragen' THEN 'kasse'
	  WHEN a.action::text IN ('manual_score_entry','ps_kauf_scheibe_schiesstag_corrected')
	       AND d.scoring_mode = 'teilnahme' THEN 'anwesenheit'
	  WHEN a.action::text LIKE 'ps\_kauf\_scheibe\_%' AND (a.details->>'quelle' = 'meyton'
	       OR EXISTS (SELECT 1 FROM audit_log m WHERE m.session_id = a.session_id
	                  AND m.action = 'manual_score_entry' AND m.details->>'source' = 'meyton'
	                  AND m.occurred_at BETWEEN a.occurred_at - interval '1 minute'
	                                        AND a.occurred_at + interval '1 minute')) THEN 'import'
	`)
	keys := make([]string, 0, len(protokollKategorien))
	for k := range protokollKategorien {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		list := protokollKategorien[k]
		if len(list) == 0 {
			continue
		}
		b.WriteString("  WHEN a.action::text IN ('" + strings.Join(list, "','") + "') THEN '" + k + "'\n")
	}
	b.WriteString("  ELSE 'sonstiges' END")
	return b.String()
}

// Bezeichnung abhaengig vom Bereich (Kategorie/Aktion)
var protokollLabelsKat = map[string]string{
	"import/manual_score_entry":                        "Ergebnis importiert (Meyton)",
	"import/ps_kauf_scheibe_schiesstag_corrected":      "Schießtag aus Import",
	"wertmaschine/manual_score_entry":                  "Ergebnis von der Wertmaschine",
	"anwesenheit/manual_score_entry":                   "Anwesenheit erfasst",
	"anwesenheit/ps_kauf_scheibe_schiesstag_corrected": "Anwesenheitstag gesetzt",
	"anwesenheit/shot_annulled":                        "Anwesenheit ausgetragen",
}

var protokollKategorieLabels = map[string]string{
	"schuesse": "Schüsse", "ergebnisse": "Ergebnisse", "kasse": "Kasse", "loeschen": "Löschen",
	"import": "Import", "anwesenheit": "Anwesenheit", "wertmaschine": "Wertmaschine",
	"durchgaenge": "Durchgänge", "verwaltung": "Anmeldung & Verwaltung", "sonstiges": "Sonstiges",
}

var protokollLabels = map[string]string{
	"shot_annulled":                         "Schuss annulliert",
	"shot_value_corrected":                  "Trefferwert korrigiert",
	"shot_correction_reverted":              "Korrektur zurückgenommen",
	"session_recalibrated":                  "Simulation übernommen",
	"manual_score_entry":                    "Ergebnis manuell erfasst",
	"ps_kauf_scheibe_vor_nachschuss_marked": "Vor-/Nachschuss markiert",
	"ps_kauf_scheibe_schiesstag_corrected":  "Schießtag korrigiert",
	"ps_kauf_scheibe_reassigned":            "Scheibe umgebucht",
	"kasse_aufladung":                       "Kasse: Einzahlung",
	"kasse_auszahlung":                      "Kasse: Auszahlung",
	"kasse_kauf":                            "Kasse: Kauf",
	"kasse_rueckgabe":                       "Kasse: Rückgabe",
	"competition_deleted":                   "Wettkampf gelöscht",
	"starter_removed":                       "Starter entfernt",
	"shooter_deleted":                       "Schütze gelöscht",
	"preisschiessen_deleted":                "Preisschießen gelöscht",
	"archive_deleted":                       "Archiv: Wettkämpfe gelöscht",
	"selection_deleted":                     "Daten gelöscht (Import/Export)",
	"factory_reset":                         "Auf Werkseinstellung zurückgesetzt",
	"backup_restored":                       "Backup wiederhergestellt",
	"audit_purged":                          "Protokoll bereinigt",
	"session_started":                       "Durchgang gestartet",
	"session_finished":                      "Durchgang beendet",
	"role_switched":                         "Rollenwechsel",
	"ms_import":                             "Meisterschaft: Planung importiert",
	"ps_kind_changed":                       "Art des Preisschießens geändert",
	"lane_added":                            "Stand hinzugefügt",
	"lane_removed":                          "Stand gelöscht",
}

type ProtokollZeile struct {
	ID          int64          `json:"id"`
	Zeit        time.Time      `json:"zeit"`
	Aktion      string         `json:"aktion"`
	Kategorie   string         `json:"kategorie"`
	Bezeichnung string         `json:"bezeichnung"`
	Text        string         `json:"text"`
	Rolle       string         `json:"rolle"`
	IP          string         `json:"ip"`
	Schuetze    string         `json:"schuetze"`
	Stand       *int           `json:"stand,omitempty"`
	Bezug       string         `json:"bezug"` // Wettkampf / Preisschiessen
	Details     map[string]any `json:"details,omitempty"`
}

type protokollFilter struct {
	von, bis   time.Time
	kategorien []string
	q          string
	limit      int
	offset     int
}

func parseProtokollFilter(r *http.Request) (protokollFilter, error) {
	q := r.URL.Query()
	f := protokollFilter{q: strings.TrimSpace(q.Get("q")), limit: 200, kategorien: []string{}}
	loc := time.Local
	if v := q.Get("von"); v != "" {
		t, err := time.ParseInLocation("2006-01-02", v, loc)
		if err != nil {
			return f, errBadRequest("von: Datum JJJJ-MM-TT erwartet")
		}
		f.von = t
	} else {
		f.von = time.Date(2000, 1, 1, 0, 0, 0, 0, loc)
	}
	if v := q.Get("bis"); v != "" {
		t, err := time.ParseInLocation("2006-01-02", v, loc)
		if err != nil {
			return f, errBadRequest("bis: Datum JJJJ-MM-TT erwartet")
		}
		f.bis = t.AddDate(0, 0, 1)
	} else {
		f.bis = time.Now().AddDate(0, 0, 1)
	}
	if v := q.Get("kategorien"); v != "" {
		for _, k := range strings.Split(v, ",") {
			if _, ok := protokollKategorien[k]; !ok {
				return f, errBadRequest("unbekannte Kategorie: " + k)
			}
			f.kategorien = append(f.kategorien, k)
		}
	}
	if v, err := strconv.Atoi(q.Get("limit")); err == nil && v > 0 && v <= 1000 {
		f.limit = v
	}
	if v, err := strconv.Atoi(q.Get("offset")); err == nil && v >= 0 {
		f.offset = v
	}
	return f, nil
}

func (a *APIServer) queryProtokoll(ctx context.Context, f protokollFilter) ([]ProtokollZeile, int, error) {
	rows, err := a.store.pool.Query(ctx, `
		WITH seite AS (
		    SELECT a.id, k.kat, count(*) OVER () AS total
		    FROM audit_log a
		    LEFT JOIN ui_roles r ON r.role_key = a.actor
		    LEFT JOIN sessions s ON s.id = a.session_id
		    LEFT JOIN shooters sh ON sh.id = s.shooter_id
		    LEFT JOIN events e ON e.id = s.event_id
		    LEFT JOIN disciplines d ON d.id = s.discipline_id
		    CROSS JOIN LATERAL (SELECT `+protokollKategorieSQL()+` AS kat) k
		    WHERE a.occurred_at >= $1 AND a.occurred_at < $2
		      AND (cardinality($3::text[]) = 0 OR k.kat = ANY($3::text[]))
		      AND ($4 = '' OR concat_ws(' ', sh.first_name, sh.last_name, e.name, a.actor,
		                                r.display_name, a.ip, a.details::text) ILIKE '%' || $4 || '%'
		           OR EXISTS (SELECT 1 FROM ps_kauf_scheiben ks
		                      JOIN preisschiessen p ON p.id = ks.preisschiessen_id
		                      WHERE ks.session_id = a.session_id AND p.name ILIKE '%' || $4 || '%'))
		    ORDER BY a.occurred_at DESC, a.id DESC
		    LIMIT $5 OFFSET $6
		)
		SELECT a.id, a.occurred_at, a.action::text, COALESCE(r.display_name, a.actor),
		       COALESCE(a.ip, ''), COALESCE(a.details, '{}'::jsonb),
		       COALESCE(NULLIF(trim(COALESCE(sh.first_name,'') || ' ' || COALESCE(sh.last_name,'')), ''),
		                a.details->>'schuetze', ''),
		       l.lane_no,
		       COALESCE(e.name,
		                (SELECT p.name FROM ps_kauf_scheiben ks JOIN preisschiessen p ON p.id = ks.preisschiessen_id
		                 WHERE ks.session_id = a.session_id LIMIT 1),
		                (SELECT p.name FROM ps_kauf_scheiben ks JOIN preisschiessen p ON p.id = ks.preisschiessen_id
		                 WHERE ks.id = CASE WHEN a.details->>'kauf_scheibe_id' ~ '^[0-9a-f-]{36}$'
		                                    THEN (a.details->>'kauf_scheibe_id')::uuid END),
		                a.details->>'preisschiessen', a.details->>'wettkampf', ''),
		       sht.shot_no, d.name,
		       CASE WHEN a.details ? 'alte_scheibe_id' THEN
		         (SELECT name FROM ps_scheiben WHERE id::text = a.details->>'alte_scheibe_id') END,
		       CASE WHEN a.details ? 'neue_scheibe_id' THEN
		         (SELECT name FROM ps_scheiben WHERE id::text = a.details->>'neue_scheibe_id') END,
		       seite.kat, seite.total
		FROM seite
		JOIN audit_log a ON a.id = seite.id
		LEFT JOIN ui_roles r ON r.role_key = a.actor
		LEFT JOIN sessions s ON s.id = a.session_id
		LEFT JOIN shooters sh ON sh.id = s.shooter_id
		LEFT JOIN lanes l ON l.id = COALESCE(a.lane_id, s.lane_id)
		LEFT JOIN events e ON e.id = s.event_id
		LEFT JOIN disciplines d ON d.id = s.discipline_id
		LEFT JOIN shots sht ON sht.id = a.shot_id
		ORDER BY a.occurred_at DESC, a.id DESC`,
		f.von, f.bis, f.kategorien, f.q, f.limit, f.offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []ProtokollZeile{}
	total := 0
	for rows.Next() {
		var z ProtokollZeile
		var shotNo *int
		var disziplin, alteScheibe, neueScheibe *string
		if err := rows.Scan(&z.ID, &z.Zeit, &z.Aktion, &z.Rolle, &z.IP, &z.Details, &z.Schuetze,
			&z.Stand, &z.Bezug, &shotNo, &disziplin, &alteScheibe, &neueScheibe, &z.Kategorie, &total); err != nil {
			return nil, 0, err
		}
		z.Bezeichnung = protokollLabels[z.Aktion]
		if l, ok := protokollLabelsKat[z.Kategorie+"/"+z.Aktion]; ok {
			z.Bezeichnung = l
		}
		if z.Bezeichnung == "" {
			z.Bezeichnung = z.Aktion
		}
		z.Text = protokollText(z.Aktion, z.Details, shotNo, deref(disziplin), deref(alteScheibe), deref(neueScheibe))
		out = append(out, z)
	}
	return out, total, rows.Err()
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// zahlText: Schuss-/Ergebniswert, Zehntel bevorzugt ("9,8"), sonst Ring.
func zahlText(zehntel, ring any) string {
	if f, ok := zehntel.(float64); ok {
		return strings.Replace(strconv.FormatFloat(f, 'f', 1, 64), ".", ",", 1)
	}
	if f, ok := ring.(float64); ok {
		return strconv.FormatFloat(f, 'f', 0, 64)
	}
	return "–"
}

// schussText: Wert eines Schusses aus {ring, zehntel, art, status}.
func schussText(v any) string {
	m, ok := v.(map[string]any)
	if !ok {
		return ""
	}
	t := zahlText(m["zehntel"], m["ring"])
	if m["art"] == "sighting" {
		t += " Probe"
	}
	if st, _ := m["status"].(string); st != "" && st != "valid" {
		t += " " + st
	}
	return t
}

// summeText: "Ergebnis 95 → 85 Ringe (101,3 → 90,1)" aus summe_alt/summe_neu.
func summeText(d map[string]any) string {
	alt, hatAlt := d["summe_alt"].(map[string]any)
	neu, hatNeu := d["summe_neu"].(map[string]any)
	leer := func(m map[string]any) bool { n, _ := m["schuesse"].(float64); return n == 0 }
	if hatNeu && leer(neu) && (!hatAlt || leer(alt)) {
		return "" // keine Wertungsschuesse (z. B. nur Probe)
	}
	ringe := func(m map[string]any) string { return zahlText(nil, m["ringe"]) }
	zehntel := func(m map[string]any) string {
		if _, ok := m["zehntel"].(float64); ok {
			return zahlText(m["zehntel"], nil)
		}
		return ""
	}
	switch {
	case hatAlt && hatNeu:
		t := "Ergebnis " + ringe(alt) + " → " + ringe(neu) + " Ringe"
		if za, zn := zehntel(alt), zehntel(neu); za != "" && zn != "" {
			t += " (" + za + " → " + zn + ")"
		}
		return t
	case hatNeu:
		t := "Ergebnis " + ringe(neu) + " Ringe"
		if zn := zehntel(neu); zn != "" {
			t += " (" + zn + ")"
		}
		return t
	}
	return ""
}

// protokollText: Klartext-Beschreibung eines Eintrags.
func protokollText(action string, d map[string]any, shotNo *int, disziplin, alteScheibe, neueScheibe string) string {
	str := func(k string) string {
		if v, ok := d[k]; ok && v != nil {
			switch t := v.(type) {
			case string:
				return t
			case float64:
				if t == math.Trunc(t) {
					return strconv.FormatInt(int64(t), 10)
				}
				return strconv.FormatFloat(t, 'f', -1, 64)
			case bool:
				if t {
					return "ja"
				}
				return "nein"
			default:
				b, _ := json.Marshal(t)
				return string(b)
			}
		}
		return ""
	}
	num := func(k string) (float64, bool) {
		switch t := d[k].(type) {
		case float64:
			return t, true
		case string:
			f, err := strconv.ParseFloat(t, 64)
			return f, err == nil
		}
		return 0, false
	}
	euro := func(k string) string {
		if f, ok := num(k); ok {
			return strings.Replace(fmt.Sprintf("%.2f €", f), ".", ",", 1)
		}
		return ""
	}
	wert := func(dec, ring string) string {
		if f, ok := num(dec); ok {
			return strings.Replace(fmt.Sprintf("%.1f", f), ".", ",", 1)
		}
		return str(ring)
	}
	schuss := func() string {
		if shotNo != nil {
			return fmt.Sprintf("Schuss %d", *shotNo)
		}
		if s := str("shot_no"); s != "" {
			return "Schuss " + s
		}
		return "Schuss"
	}
	teilnehmer := func() string {
		parts := []string{}
		if n := str("teilnehmer_nr"); n != "" {
			parts = append(parts, "Nr. "+n)
		}
		if s := str("schuetze"); s != "" {
			parts = append(parts, s)
		}
		return strings.Join(parts, " ")
	}
	join := func(parts ...string) string {
		out := []string{}
		for _, p := range parts {
			if strings.TrimSpace(p) != "" {
				out = append(out, p)
			}
		}
		return strings.Join(out, " · ")
	}
	anzahl := func() string {
		m, ok := d["anzahl"].(map[string]any)
		if !ok {
			return ""
		}
		names := map[string]string{"shooters": "Schützen", "events": "Wettkämpfe", "sessions": "Durchgänge",
			"shots": "Schüsse", "clubs": "Vereine", "teams": "Mannschaften", "disciplines": "Disziplinen",
			"disciplines_removed": "Disziplinen entfernt", "disciplines_kept": "Disziplinen behalten",
			"spiele": "Spiele", "ps_scheiben_zurueckgesetzt": "Preisschießen-Scheiben auf „nicht geschossen“"}
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := []string{}
		for _, k := range keys {
			if m[k] == nil {
				continue
			}
			n := names[k]
			if n == "" {
				n = k
			}
			parts = append(parts, fmt.Sprintf("%v %s", m[k], n))
		}
		return strings.Join(parts, ", ")
	}

	schuesse := func(k string) string {
		if n := str(k); n == "1" {
			return "1 Schuss"
		} else if n != "" {
			return n + " Schüsse"
		}
		return ""
	}
	quelle := func() string {
		switch q := str("source"); q {
		case "manual":
			return "manuell"
		case "wertmaschine":
			return "Wertmaschine"
		case "papier", "paper":
			return "Papierscheibe"
		default:
			return q
		}
	}

	switch action {
	case "shot_annulled":
		w := ""
		if a := schussText(d["alt"]); a != "" {
			w = "(" + a + ")"
		}
		return join(schuss()+" "+w, "Grund: "+str("reason"), summeText(d))
	case "shot_value_corrected":
		return join(schuss()+": "+wert("old_decimal", "old_ring")+" → "+wert("new_decimal", "new_ring"), summeText(d))
	case "shot_correction_reverted":
		if a, n := schussText(d["alt"]), schussText(d["neu"]); a != "" || n != "" {
			return join(schuss()+": "+a+" → "+n+" (Originalwert)", summeText(d))
		}
		return schuss()
	case "session_recalibrated":
		teile := []string{}
		if list, ok := d["aenderungen"].([]any); ok {
			for i, x := range list {
				if i == 8 {
					teile = append(teile, fmt.Sprintf("… (%d weitere)", len(list)-8))
					break
				}
				if m, ok := x.(map[string]any); ok {
					probe := ""
					if m["art"] == "sighting" {
						probe = " (Probe)"
					}
					teile = append(teile, fmt.Sprintf("Nr. %v%s: %s → %s", m["nr"], probe,
						zahlText(m["alt_zehntel"], m["alt_ring"]), zahlText(m["neu_zehntel"], m["neu_ring"])))
				}
			}
			if len(list) == 0 {
				teile = append(teile, "keine Wertänderung")
			}
		}
		return join(schuesse("updated_count")+" neu berechnet", strings.Join(teile, "; "), summeText(d), disziplin)
	case "manual_score_entry":
		eingabe := ""
		if list, ok := d["werte"].([]any); ok && len(list) == 1 && str("granularity") == "total" {
			if m, ok := list[0].(map[string]any); ok {
				eingabe = "Gesamt " + zahlText(m["zehntel"], m["ring"])
			}
		} else if ok && len(list) > 0 && len(list) <= 10 {
			vals := []string{}
			for _, x := range list {
				if m, ok := x.(map[string]any); ok {
					vals = append(vals, zahlText(m["zehntel"], m["ring"]))
				}
			}
			eingabe = "Werte " + strings.Join(vals, ", ")
		}
		if str("source") == "meyton" {
			return join("Meyton-Import", "Starterliste "+str("starterliste"), schuesse("count"), summeText(d))
		}
		anzahl := schuesse("count")
		if str("granularity") == "total" {
			anzahl = ""
		}
		return join("Quelle: "+quelle(), eingabe, anzahl, summeText(d), disziplin)
	case "ps_kauf_scheibe_vor_nachschuss_marked":
		alt := str("alter_schiesstag")
		if alt == "" {
			return "Als Vor-/Nachschuss markiert, Schießtag: " + str("neuer_schiesstag")
		}
		return "Als Vor-/Nachschuss markiert, Schießtag " + alt + " → " + str("neuer_schiesstag")
	case "ps_kauf_scheibe_schiesstag_corrected":
		if alt := str("alter_schiesstag"); alt != "" {
			return "Schießtag " + alt + " → " + str("neuer_schiesstag")
		}
		return "Neuer Schießtag: " + str("neuer_schiesstag")
	case "ps_kauf_scheibe_reassigned":
		a, n := str("alte_scheibe"), str("neue_scheibe")
		if a == "" {
			a = alteScheibe
		}
		if n == "" {
			n = neueScheibe
		}
		return a + " → " + n
	case "kasse_aufladung", "kasse_auszahlung", "kasse_kauf", "kasse_rueckgabe":
		return join(euro("betrag"), str("artikel"), teilnehmer(), str("notiz"))
	case "competition_deleted":
		return join(str("wettkampf"), str("datum"), str("starter")+" Starter", str("sessions")+" Durchgänge")
	case "starter_removed":
		return join(str("schuetze"), str("wettkampf"))
	case "shooter_deleted":
		return join(str("schuetze"), str("verein"))
	case "preisschiessen_deleted":
		n := 0
		if b, ok := d["buchungen"].([]any); ok {
			n = len(b)
		}
		return join(str("preisschiessen"), str("teilnehmer")+" Teilnehmer",
			fmt.Sprintf("%d Kassenbuchungen (gesichert)", n), "Saldo "+euro("kassensaldo"))
	case "archive_deleted":
		names := []string{}
		if list, ok := d["wettkaempfe"].([]any); ok {
			for _, x := range list {
				if m, ok := x.(map[string]any); ok {
					names = append(names, fmt.Sprint(m["name"]))
				}
			}
		}
		return join(strings.Join(names, ", "), str("sessions")+" Durchgänge", schuesse("schuesse"))
	case "selection_deleted":
		kats := []string{}
		for _, k := range []string{"stammdaten", "disziplinen", "wettkaempfe", "ergebnisse"} {
			if d[k] == true {
				kats = append(kats, k)
			}
		}
		zeitraum := ""
		if str("von") != "" {
			zeitraum = "Ergebnisse " + str("von") + " – " + str("bis")
		}
		return join("Kategorien: "+strings.Join(kats, ", "), zeitraum, anzahl())
	case "factory_reset":
		return anzahl()
	case "backup_restored":
		return join("Datei "+str("datei"), str("protokoll_ergaenzt")+" Protokolleinträge ergänzt")
	case "audit_purged":
		return join(str("geloescht")+" Einträge gelöscht", "älter als "+str("tage")+" Tage", "vor "+str("grenze"))
	case "session_started":
		if d["maintenance"] == true {
			return join("Wartung", disziplin)
		}
		if s := str("stechen_no"); s != "" {
			return join("Stechen "+s, "Paarung "+str("pair_no"), disziplin)
		}
		return disziplin
	case "session_finished":
		if str("status") == "aborted" {
			return join("abgebrochen", disziplin)
		}
		return disziplin
	case "lane_added":
		t := "Stand " + str("lane_no")
		if n := str("name"); n != "" {
			t += " (" + n + ")"
		}
		if d["reaktiviert"] == true {
			t += " · wieder aufgenommen"
		}
		if s := str("dienst"); s != "" {
			t += " · lokaler Dienst " + s
			if ad := str("adapter"); ad != "" {
				t += " · Adapter " + ad
			}
		}
		return t
	case "lane_removed":
		t := "Stand " + str("lane_no")
		if s := str("dienst"); s != "" {
			t += " · lokaler Dienst " + s + " entfernt"
		}
		return t
	case "role_switched":
		return "→ " + str("role")
	case "ps_kind_changed":
		return str("von") + " → " + str("nach")
	}
	b, _ := json.Marshal(d)
	return string(b)
}

// GET /api/protokoll
func (a *APIServer) getProtokoll(w http.ResponseWriter, r *http.Request) (any, error) {
	f, err := parseProtokollFilter(r)
	if err != nil {
		return nil, err
	}
	zeilen, total, err := a.queryProtokoll(r.Context(), f)
	if err != nil {
		return nil, err
	}
	return map[string]any{"zeilen": zeilen, "gesamt": total, "limit": f.limit, "offset": f.offset}, nil
}

// GET /api/protokoll.csv - gleiche Filter, ohne Seitenbegrenzung (max. 100000).
func (a *APIServer) getProtokollCSV(w http.ResponseWriter, r *http.Request) {
	if _, err := a.requireTile(w, r, "protokoll"); err != nil {
		writeAccessDeniedPage(w, err)
		return
	}
	f, err := parseProtokollFilter(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	f.limit, f.offset = 100000, 0
	// parseProtokollFilter begrenzt limit auf 1000 - hier bewusst ueberschrieben.
	zeilen, _, err := a.queryProtokoll(r.Context(), f)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition",
		fmt.Sprintf(`attachment; filename="protokoll-%s.csv"`, time.Now().Format("2006-01-02")))
	w.Write([]byte("\xEF\xBB\xBF")) // BOM fuer Excel
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	cw.Write([]string{"Zeit", "Kategorie", "Aktion", "Beschreibung", "Schütze", "Stand",
		"Wettkampf/Preisschießen", "Rolle", "IP", "Details"})
	for _, z := range zeilen {
		stand := ""
		if z.Stand != nil {
			stand = strconv.Itoa(*z.Stand)
		}
		det, _ := json.Marshal(z.Details)
		cw.Write([]string{z.Zeit.Local().Format("02.01.2006 15:04:05"), protokollKategorieLabels[z.Kategorie], z.Bezeichnung,
			z.Text, z.Schuetze, stand, z.Bezug, z.Rolle, z.IP, string(det)})
	}
	cw.Flush()
}

// GET /api/protokoll/bereinigen?tage=N (Admin): Vorschau.
func (a *APIServer) getProtokollBereinigen(w http.ResponseWriter, r *http.Request) (any, error) {
	tage, err := parseBereinigenTage(r.URL.Query().Get("tage"))
	if err != nil {
		return nil, err
	}
	var n int64
	var aeltester *time.Time
	if err := a.store.pool.QueryRow(r.Context(), `
		SELECT count(*), min(occurred_at) FROM audit_log
		WHERE occurred_at < now() - make_interval(days => $1)`, tage).Scan(&n, &aeltester); err != nil {
		return nil, err
	}
	return map[string]any{"tage": tage, "anzahl": n, "aeltester": aeltester,
		"grenze": time.Now().AddDate(0, 0, -tage).Format("2006-01-02")}, nil
}

// POST /api/protokoll/bereinigen {tage} (Admin): Eintraege aelter als tage loeschen.
func (a *APIServer) postProtokollBereinigen(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		Tage int `json:"tage"`
	}](r)
	if err != nil {
		return nil, errBadRequest("tage erforderlich")
	}
	tage, err := parseBereinigenTage(strconv.Itoa(body.Tage))
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	backup, err := a.createBackup(ctx)
	if err != nil {
		return nil, fmt.Errorf("Sicherheits-Backup vor der Bereinigung fehlgeschlagen, abgebrochen: %w", err)
	}
	tx, err := a.store.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `DELETE FROM audit_log WHERE occurred_at < now() - make_interval(days => $1)`, tage)
	if err != nil {
		return nil, err
	}
	grenze := time.Now().AddDate(0, 0, -tage).Format("2006-01-02")
	if err := writeAudit(ctx, tx, auditEntry{Action: "audit_purged", Details: map[string]any{
		"tage": tage, "grenze": grenze, "geloescht": tag.RowsAffected(), "backup": backup}}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return map[string]any{"geloescht": tag.RowsAffected(), "grenze": grenze, "backup": backup}, nil
}

func parseBereinigenTage(s string) (int, error) {
	tage, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0, errBadRequest("Anzahl Tage erforderlich")
	}
	if tage < protokollMinTage {
		return 0, errBadRequest(fmt.Sprintf("Nur Einträge älter als mindestens %d Tage dürfen gelöscht werden", protokollMinTage))
	}
	if tage > 36500 {
		return 0, errBadRequest("Anzahl Tage zu groß")
	}
	return tage, nil
}
