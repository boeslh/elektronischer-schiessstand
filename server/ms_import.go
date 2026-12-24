// ============================================================================
// ms_import.go – Import der Meisterschafts-Planung aus dem Planungsprogramm
// (CSV, Semikolon, ISO-8859-1 oder UTF-8, eine Zeile je Start, z. B.
// "Gaumeisterschaft_2023.csv").
//
// Zwei Schritte (POST /api/meisterschaften/{id}/import, multipart):
//   - mode=vorschau: Disziplinen (Nummer/Name, Anzahl, vorgeschlagene eigene
//     Disziplin), Schiessorte, neue Schuetzen/Vereine/Klassen
//   - mode=import mit zuordnung (JSON {disziplinen:{ext_no:discipline_id},
//     lokale_orte:[...]}): legt an bzw. aktualisiert
//
// Abgleich: Schuetzen per Passnummer, Vereine per Vereinsnummer
// (clubs.external_no), Klassen per Klassennummer; fehlende werden angelegt,
// vorhandene Schuetzen nicht veraendert (nur fehlendes Geburtsdatum/
// Geschlecht ergaenzt). Durchgang = Datum + Zeit + Ort + Nummer; Durchgang 0
// bzw. ohne Zeit bleibt ungeplant. Mannschaft = Verein + Disziplin +
// Mannschaftsklasse + Mannschaftsnummer, Mitglieder aus den Spalten
// "Mannschaftsschuetze 2/3". Wiederholter Import aktualisiert die Planung.
//
// Zweites Format: Meyton-Starterliste (Text, Semikolon, ohne Kopfzeile, eine
// Zeile je Start), parseMSMeyton:
//
//	ID;"Nachname, Vorname";Pass;"Mannschaft|Verein";MannschaftsNr;"Verein";VereinsNr;Stand;
//	-c;"Klassennr";-t;"Klasse";-m;"Disziplinkennzahl";-D;"JJJJMMTTHHMM"
//
// Feld 5 = Mannschaftsnummer (0 = keine), Feld 4 ist dann die Mannschaft
// ("Verein 1", "Verein 2").
// Disziplinkennzahl 210040 = Regel 2.10 mit 40 Wertungsschuessen ->
// Disziplin der Ausschreibung "2.10", eigene Disziplin mit rule_no "2.10"
// und 40 Wertungsschuessen. Ohne Startnummer, Geburtsdatum, Geschlecht, Mannschaftsklasse
// und Schiessort: alle Durchgaenge gelten als an dieser Anlage, Durchgaenge
// werden ueber den Beginn zugeordnet, vorhandene Startnummern und
// Mannschaftsklassen bleiben.
// ============================================================================
package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type msCSVRow map[string]string

// msStartKey: Start = Schuetze + Disziplin der Ausschreibung.
type msStartKey struct{ shooter, dis string }

func (r msCSVRow) get(k string) string {
	v := strings.TrimSpace(r[k])
	// Excel-Schreibweise ="1.10"
	if strings.HasPrefix(v, `="`) && strings.HasSuffix(v, `"`) {
		v = v[2 : len(v)-1]
	}
	return strings.TrimSpace(v)
}

func (r msCSVRow) int(k string) int {
	n, _ := strconv.Atoi(r.get(k))
	return n
}

// msDecode: BOM entfernen, ISO-8859-1 nach UTF-8.
func msDecode(data []byte) []byte {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(data) {
		rs := make([]rune, len(data))
		for i, b := range data {
			rs[i] = rune(b) // ISO-8859-1
		}
		data = []byte(string(rs))
	}
	return data
}

// parseMSFile: Format erkennen (Meyton-Starterliste oder CSV mit Kopfzeile).
func parseMSFile(data []byte) ([]msCSVRow, error) {
	data = msDecode(data)
	first := string(data)
	if i := strings.IndexAny(first, "\r\n"); i >= 0 {
		first = first[:i]
	}
	if strings.Contains(first, ";-m;") || strings.Contains(first, ";-c;") {
		return parseMSMeyton(data)
	}
	return parseMSCSV(data)
}

// msMeytonDis: Kennzahl 210040 -> Regelnummer "2.10", 40 Wertungsschuesse.
func msMeytonDis(code string) (extNo string, shots int, ok bool) {
	code = strings.TrimSpace(code)
	if len(code) < 6 {
		return "", 0, false
	}
	if _, err := strconv.Atoi(code); err != nil {
		return "", 0, false
	}
	// Hauptgruppe einstellig (1 Gewehr, 2 Pistole ...), dann zwei Stellen
	// Disziplin, Rest = Schusszahl. 7-stellig z. B. 2170005 = 2.17 LP-Mehrkampf
	// (zwei Teile, Schusszahl hier nicht die Wertungsschuesse).
	shots, _ = strconv.Atoi(code[3:])
	return code[:1] + "." + code[1:3], shots, true
}

// msMeytonTeamNo: "SV Beispiel 2" -> 2 (Mannschaftsnummer am Ende).
func msMeytonTeamNo(name string) int {
	f := strings.Fields(name)
	if len(f) < 2 {
		return 1
	}
	if n, err := strconv.Atoi(f[len(f)-1]); err == nil && n > 0 {
		return n
	}
	return 1
}

// parseMSMeyton: Meyton-Starterliste in dieselben Zeilen wie die CSV.
func parseMSMeyton(data []byte) ([]msCSVRow, error) {
	cr := csv.NewReader(bytes.NewReader(data))
	cr.Comma = ';'
	cr.LazyQuotes = true
	cr.FieldsPerRecord = -1
	var out []msCSVRow
	line := 0
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		line++
		if err != nil {
			return nil, errBadRequest(fmt.Sprintf("Starterliste Zeile %d fehlerhaft: %v", line, err))
		}
		if len(rec) == 0 || (len(rec) == 1 && strings.TrimSpace(rec[0]) == "") {
			continue
		}
		if len(rec) < 8 {
			return nil, errBadRequest(fmt.Sprintf("Starterliste Zeile %d: zu wenige Felder", line))
		}
		opt := map[string]string{}
		for i := 8; i+1 < len(rec); i += 2 {
			opt[strings.TrimSpace(rec[i])] = strings.TrimSpace(rec[i+1])
		}
		extNo, shots, ok := msMeytonDis(opt["-m"])
		if !ok {
			return nil, errBadRequest(fmt.Sprintf("Starterliste Zeile %d: Disziplinkennzahl „%s“ unbekannt", line, opt["-m"]))
		}
		name := strings.TrimSpace(rec[1])
		last, first := name, ""
		if i := strings.Index(name, ","); i >= 0 {
			last, first = strings.TrimSpace(name[:i]), strings.TrimSpace(name[i+1:])
		}
		row := msCSVRow{
			"_format": "meyton", "_schuss": strconv.Itoa(shots), "_kennzahl": opt["-m"], "_id": strings.TrimSpace(rec[0]),
			"Passnummer": strings.TrimSpace(rec[2]), "Nachname": last, "Vorname": first,
			"Verein": strings.TrimSpace(rec[5]), "Vereinsnummer": strings.TrimSpace(rec[6]),
			"Standnummer":   strings.TrimSpace(rec[7]),
			"Klassennummer": opt["-c"], "Klasse": opt["-t"],
			"Disziplinnummer": extNo,
		}
		if n, _ := strconv.Atoi(strings.TrimSpace(rec[4])); n > 0 {
			row["_team"], row["_teamno"] = strings.TrimSpace(rec[3]), strconv.Itoa(n)
		}
		if d := opt["-D"]; d != "" {
			t, err := time.ParseInLocation("200601021504", d, time.Local)
			if err != nil {
				return nil, errBadRequest(fmt.Sprintf("Starterliste Zeile %d: Termin „%s“ ungültig", line, d))
			}
			row["Schießdatum"], row["Schießzeit"] = t.Format("2006-01-02"), t.Format("15:04:05")
		}
		if row["Passnummer"] == "" && last == "" {
			continue
		}
		out = append(out, row)
	}
	if len(out) == 0 {
		return nil, errBadRequest("Die Starterliste enthält keine Starts")
	}
	return out, nil
}

func (r msCSVRow) meyton() bool { return r["_format"] == "meyton" }

// msDisNames: Namen der Disziplinen nach DSB-Nummer, wenn die Datei keinen
// Namen mitliefert (Meyton-Starterliste).
var msDisNames = map[string]string{"1.10": "Luftgewehr", "1.11": "Luftgewehr Auflage",
	"2.10": "Luftpistole", "2.11": "Luftpistole Auflage", "2.20": "Freie Pistole",
	"2.30": "Sportpistole", "2.40": "Zentralfeuerpistole", "2.45": "Großkaliberpistole",
	"1.40": "KK 3x20", "1.80": "KK liegend", "1.12": "Luftgewehr Mix", "2.12": "Luftpistole Mix",
	"2.17": "Luftpistole Mehrkampf", "2.18": "Luftpistole Standard"}

// parseMSCSV: Kopfzeile + Zeilen (bereits dekodiert, msDecode).
func parseMSCSV(data []byte) ([]msCSVRow, error) {
	cr := csv.NewReader(bytes.NewReader(data))
	cr.Comma = ';'
	cr.LazyQuotes = true
	cr.FieldsPerRecord = -1
	head, err := cr.Read()
	if err != nil {
		return nil, errBadRequest("Datei ist leer oder keine CSV-Datei")
	}
	for i := range head {
		head[i] = strings.TrimSpace(head[i])
	}
	has := map[string]bool{}
	for _, h := range head {
		has[h] = true
	}
	for _, need := range []string{"Passnummer", "Nachname", "Vorname", "Disziplinnummer", "Disziplin"} {
		if !has[need] {
			return nil, errBadRequest("Spalte „" + need + "“ fehlt – keine Datei aus dem Planungsprogramm?")
		}
	}
	var out []msCSVRow
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, errBadRequest("CSV fehlerhaft: " + err.Error())
		}
		row := msCSVRow{}
		for i, v := range rec {
			if i < len(head) {
				row[head[i]] = v
			}
		}
		if row.get("Passnummer") == "" && row.get("Nachname") == "" {
			continue
		}
		out = append(out, row)
	}
	return out, nil
}

// normOrt: "Neufahrn, Echingerstr.1" und "Neufahrn,Echingerstr.1" gleich.
func normOrt(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	return strings.ReplaceAll(s, ", ", ",")
}

// msRowTime: Beginn des Durchgangs (nil = ungeplant).
func msRowTime(r msCSVRow) *time.Time {
	d, z := r.get("Schießdatum"), r.get("Schießzeit")
	if d == "" || (!r.meyton() && r.int("Durchgang") == 0) {
		return nil
	}
	if z == "" {
		z = "00:00:00"
	}
	for _, f := range []string{"2006-01-02 15:04:05", "02.01.2006 15:04:05", "2006-01-02 15:04", "02.01.2006 15:04"} {
		if t, err := time.ParseInLocation(f, d+" "+z, time.Local); err == nil {
			return &t
		}
	}
	return nil
}

func parseDE(s string) any {
	if t, err := time.Parse("02.01.2006", strings.TrimSpace(s)); err == nil {
		return t
	}
	return nil
}

// suggestDisciplineRule: eigene Disziplin mit der Regelnummer der
// Ausschreibung ("2.10") und - wenn bekannt (Meyton-Kennzahl) - derselben
// Zahl an Wertungsschuessen; ohne Schusszahl die mit den meisten
// Wertungsschuessen (LP-40 statt LP-20). exact = Schusszahl passt.
func suggestDisciplineRule(extNo string, shots int, discs []Discipline) (id string, exact bool) {
	bestShots := -1
	for _, d := range discs {
		if extNo == "" || strings.TrimSpace(d.RuleNo) != extNo {
			continue
		}
		// mehrteilige Disziplin (z. B. 2.17 Mehrkampf): die Kennzahl nennt
		// keine Wertungsschuesse - die Regelnummer genuegt
		if d.Teile > 0 {
			return d.ID, true
		}
		if shots > 0 && d.MatchShotCount == shots {
			return d.ID, true
		}
		if d.MatchShotCount > bestShots {
			id, bestShots = d.ID, d.MatchShotCount
		}
	}
	return id, shots <= 0
}

// suggestDiscipline: eigene Disziplin zu "Luftgewehr", "Luftpistole Auflage" ...
func suggestDiscipline(name string, discs []Discipline) string {
	n := strings.ToLower(name)
	prefix := ""
	switch {
	case strings.Contains(n, "gewehr"):
		prefix = "LG"
	case strings.Contains(n, "pistole"):
		prefix = "LP"
	default:
		return ""
	}
	auflage := strings.Contains(n, "auflage")
	best, bestShots := "", -1
	for _, d := range discs {
		u := strings.ToUpper(d.Name)
		if !strings.HasPrefix(u, prefix) || strings.HasPrefix(u, "SPIEL") || strings.Contains(u, "TEST") {
			continue
		}
		isA := len(u) > 2 && u[2] == 'A'
		// die Meisterschaftsdisziplin hat die meisten Wertungsschuesse (LG-40 statt LG-1-W)
		if isA == auflage && d.MatchShotCount > bestShots {
			best, bestShots = d.ID, d.MatchShotCount
		}
	}
	return best
}

type msImportZuordnung struct {
	Disziplinen map[string]string `json:"disziplinen"` // ext_no -> discipline_id
	LokaleOrte  []string          `json:"lokale_orte"`
}

type msImportVorschau struct {
	Format        string `json:"format"` // csv | meyton
	Zeilen        int    `json:"zeilen"`
	Meisterschaft string `json:"meisterschaft"`
	Sportjahr     string `json:"sportjahr"`
	Disziplinen   []struct {
		ExtNo        string `json:"ext_no"`
		Name         string `json:"name"`
		Anzahl       int    `json:"anzahl"`
		DisciplineID string `json:"discipline_id"`
	} `json:"disziplinen"`
	Orte []struct {
		Ort    string `json:"ort"`
		Anzahl int    `json:"anzahl"`
		Lokal  bool   `json:"lokal"`
	} `json:"orte"`
	NeueSchuetzen int      `json:"neue_schuetzen"`
	NeueVereine   int      `json:"neue_vereine"`
	NeueKlassen   int      `json:"neue_klassen"`
	Durchgaenge   int      `json:"durchgaenge"`
	Mannschaften  int      `json:"mannschaften"`
	Ungeplant     int      `json:"ungeplant"`
	Hinweise      []string `json:"hinweise"`
	// Abgleich mit der vorhandenen Planung
	Neu        []string `json:"neu"`        // Starts, die angelegt werden
	Umgeplant  []string `json:"umgeplant"`  // Stand/Durchgang geaendert
	Mannschaft []string `json:"mannschaft"` // Mannschaftszugehoerigkeit geaendert
	Fehlend    []string `json:"fehlend"`    // geplant, aber nicht in der Datei (bleiben)
}

// msDisName: Name der Disziplin der Ausschreibung (Datei, vorhandene
// Disziplin der Meisterschaft, DSB-Nummer).
func msDisName(fromFile, existing, extNo string) string {
	switch {
	case fromFile != "":
		return fromFile
	case existing != "":
		return existing
	case msDisNames[extNo] != "":
		return msDisNames[extNo]
	}
	return "Disziplin " + extNo
}

// msPlanStart: vorhandener Start fuer den Abgleich in der Vorschau.
type msPlanStart struct {
	name, extNo, team string
	lane              int
	at                *time.Time
	seen              bool
}

func (s *Store) msPlanStarts(ctx context.Context, eventID string) (map[string]*msPlanStart, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT COALESCE(sh.pass_no,''), sh.last_name || ', ' || sh.first_name, COALESCE(md.ext_no,''),
		       COALESCE(st.lane_no,0), dg.starts_at, COALESCE(t.name,'')
		FROM starters st JOIN shooters sh ON sh.id = st.shooter_id
		LEFT JOIN ms_disziplinen md ON md.id = st.ms_disziplin_id
		LEFT JOIN ms_durchgaenge dg ON dg.id = st.durchgang_id
		LEFT JOIN teams t ON t.id = st.team_id
		WHERE st.event_id = $1::uuid`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*msPlanStart{}
	for rows.Next() {
		var pass string
		x := &msPlanStart{}
		if err := rows.Scan(&pass, &x.name, &x.extNo, &x.lane, &x.at, &x.team); err != nil {
			return nil, err
		}
		if pass != "" {
			out[pass+"|"+x.extNo] = x
		}
	}
	return out, rows.Err()
}

func msFmtAt(t *time.Time, lane int) string {
	s := "ungeplant"
	if t != nil {
		s = t.In(time.Local).Format("02.01. 15:04")
	}
	if lane > 0 {
		s += fmt.Sprintf(" Stand %d", lane)
	}
	return s
}

type msImportErgebnis struct {
	Starter       int      `json:"starter"`
	NeueStarter   int      `json:"neue_starter"`
	NeueSchuetzen int      `json:"neue_schuetzen"`
	NeueVereine   int      `json:"neue_vereine"`
	NeueKlassen   int      `json:"neue_klassen"`
	Durchgaenge   int      `json:"durchgaenge"`
	Mannschaften  int      `json:"mannschaften"`
	Hinweise      []string `json:"hinweise"`
}

func (s *Store) msImportVorschau(ctx context.Context, eventID string, rows []msCSVRow) (*msImportVorschau, error) {
	m, err := s.GetMeisterschaft(ctx, eventID)
	if err != nil {
		return nil, err
	}
	discs, err := s.ListDisciplines(ctx)
	if err != nil {
		return nil, err
	}
	existing, _ := s.ListMSDisziplinen(ctx, eventID)
	exMap, exName := map[string]string{}, map[string]string{}
	for _, d := range existing {
		exMap[d.ExtNo], exName[d.ExtNo] = d.DisciplineID, d.Name
	}
	v := &msImportVorschau{Format: "csv", Zeilen: len(rows), Hinweise: []string{},
		Neu: []string{}, Umgeplant: []string{}, Mannschaft: []string{}, Fehlend: []string{}}
	if len(rows) > 0 && rows[0].meyton() {
		v.Format = "meyton"
	}
	schuss := map[string]int{}
	plan, err := s.msPlanStarts(ctx, eventID)
	if err != nil {
		return nil, err
	}
	km, err := msKlassenMap(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	kmMissing := map[string]bool{}
	dn := map[string]int{}
	dname := map[string]string{}
	var dorder []string
	on := map[string]int{}
	var oorder []string
	pass, clubs, classes := map[string]bool{}, map[string]bool{}, map[string]bool{}
	dg, teams := map[string]bool{}, map[string]bool{}
	for _, r := range rows {
		if v.Meisterschaft == "" {
			v.Meisterschaft, v.Sportjahr = r.get("Meisterschaft"), r.get("Sportjahr")
		}
		no := r.get("Disziplinnummer")
		if _, ok := dn[no]; !ok {
			dorder = append(dorder, no)
			dname[no] = msDisName(r.get("Disziplin"), exName[no], no)
			schuss[no] = r.int("_schuss")
		} else if n := r.int("_schuss"); n != schuss[no] {
			v.Hinweise = append(v.Hinweise, fmt.Sprintf("Disziplin %s kommt mit unterschiedlicher Schusszahl vor (%d / %d)", no, schuss[no], n))
		}
		dn[no]++
		t := msRowTime(r)
		if t != nil && r.meyton() {
			dg[t.Format(time.RFC3339)] = true
		} else if t != nil {
			o := normOrt(r.get("Schießort"))
			if _, ok := on[o]; !ok {
				oorder = append(oorder, o)
			}
			on[o]++
			dg[t.Format(time.RFC3339)+"|"+o+"|"+r.get("Durchgang")] = true
		} else {
			v.Ungeplant++
		}
		// Abgleich mit der vorhandenen Planung
		who := r.get("Nachname") + ", " + r.get("Vorname") + " (" + dname[no] + ")"
		lane := r.int("Standnummer")
		if t == nil {
			lane = 0
		}
		if x := plan[r.get("Passnummer")+"|"+no]; x == nil {
			v.Neu = append(v.Neu, who+" – "+msFmtAt(t, lane))
		} else {
			x.seen = true
			sameAt := (x.at == nil && t == nil) || (x.at != nil && t != nil && x.at.Equal(*t))
			if !sameAt || x.lane != lane {
				v.Umgeplant = append(v.Umgeplant, who+": "+msFmtAt(x.at, x.lane)+" → "+msFmtAt(t, lane))
			}
			if r.meyton() && x.team != r.get("_team") {
				switch {
				case x.team == "":
					v.Mannschaft = append(v.Mannschaft, who+": neu in "+r.get("_team"))
				case r.get("_team") == "":
					v.Mannschaft = append(v.Mannschaft, who+": nicht mehr in "+x.team)
				default:
					v.Mannschaft = append(v.Mannschaft, who+": "+x.team+" → "+r.get("_team"))
				}
			}
		}
		if p := r.get("Passnummer"); p != "" {
			pass[p] = true
		}
		for _, k := range []string{"Vereinsnummer", "Nummer Stammverein"} {
			if c := r.get(k); c != "" && c != "0" {
				clubs[c] = true
			}
		}
		for _, k := range []string{"Nummer Klasse E", "Klassennummer", "Nummer Klasse M"} {
			if c := r.get(k); c != "" && c != "0" {
				classes[c] = true
			}
		}
		if r.int("Mannschaftsnummer Verein") > 0 {
			teams[r.get("Vereinsnummer")+"|"+no+"|"+r.get("Nummer Klasse M")+"|"+r.get("Mannschaftsnummer Verein")] = true
		}
		if tm := r.get("_team"); tm != "" {
			tc, ok := msMeytonTeamClass(km, r)
			if !ok {
				kmMissing[no+" / Klasse "+r.get("Klassennummer")+" "+r.get("Klasse")] = true
			}
			teams[r.get("Vereinsnummer")+"|"+no+"|"+tm+"|"+tc] = true
		}
	}
	// geplant, aber nicht in der Datei - nur Disziplinen der Datei
	for _, x := range plan {
		if !x.seen && dn[x.extNo] > 0 {
			v.Fehlend = append(v.Fehlend, x.name+" ("+msDisName("", exName[x.extNo], x.extNo)+") – "+msFmtAt(x.at, x.lane))
		}
	}
	sort.Strings(v.Fehlend)
	for _, no := range dorder {
		id := exMap[no]
		if id == "" {
			var exact bool
			id, exact = suggestDisciplineRule(no, schuss[no], discs)
			if !exact {
				v.Hinweise = append(v.Hinweise, fmt.Sprintf("Keine eigene Disziplin mit Nummer %s und %d Wertungsschüssen – bitte zuordnen bzw. anlegen.", no, schuss[no]))
				id = ""
			}
		}
		if id == "" && schuss[no] == 0 {
			id = suggestDiscipline(dname[no], discs)
		}
		// bereits zugeordnete Disziplin mit anderer Schusszahl als in der Datei
		if n := schuss[no]; n > 0 && id != "" {
			for _, d := range discs {
				if d.ID == id && d.MatchShotCount != n {
					v.Hinweise = append(v.Hinweise, fmt.Sprintf("Disziplin %s: die Datei verlangt %d Wertungsschüsse, %s hat %d.", no, n, d.Name, d.MatchShotCount))
				}
			}
		}
		v.Disziplinen = append(v.Disziplinen, struct {
			ExtNo        string `json:"ext_no"`
			Name         string `json:"name"`
			Anzahl       int    `json:"anzahl"`
			DisciplineID string `json:"discipline_id"`
		}{no, dname[no], dn[no], id})
	}
	loc := strings.ToLower(strings.TrimSpace(m.Location))
	for i, o := range oorder {
		lokal := (loc == "" && i == 0) || (loc != "" && strings.Contains(strings.ToLower(o), loc))
		v.Orte = append(v.Orte, struct {
			Ort    string `json:"ort"`
			Anzahl int    `json:"anzahl"`
			Lokal  bool   `json:"lokal"`
		}{o, on[o], lokal})
	}
	sort.SliceStable(v.Orte, func(i, j int) bool { return v.Orte[i].Anzahl > v.Orte[j].Anzahl })
	count := func(q string, keys map[string]bool) int {
		list := make([]string, 0, len(keys))
		for k := range keys {
			list = append(list, k)
		}
		var n int
		_ = s.pool.QueryRow(ctx, q, list).Scan(&n)
		return len(list) - n
	}
	v.NeueSchuetzen = count(`SELECT COUNT(*) FROM shooters WHERE pass_no = ANY($1)`, pass)
	v.NeueVereine = count(`SELECT COUNT(*) FROM clubs WHERE external_no = ANY($1)`, clubs)
	v.NeueKlassen = count(`SELECT COUNT(*) FROM shooter_classes WHERE code = ANY($1)`, classes)
	v.Durchgaenge, v.Mannschaften = len(dg), len(teams)
	for _, m := range sortedKeys(kmMissing) {
		v.Hinweise = append(v.Hinweise, "Keine Mannschaftsklasse zugeordnet für "+m+
			" – es wird die Einzelklasse verwendet (Reiter Disziplinen → Mannschaftsklassen)")
	}
	if v.Format == "meyton" {
		v.Hinweise = append(v.Hinweise, "Meyton-Starterliste: alle Durchgänge gelten als an dieser Anlage. "+
			"Startnummern, Geburtsdaten und Mannschaftsklassen sind nicht enthalten – vorhandene bleiben erhalten.")
	}
	if v.Ungeplant > 0 {
		v.Hinweise = append(v.Hinweise, fmt.Sprintf("%d Starts ohne Durchgang (Durchgang 0) – bitte nach dem Import einplanen.", v.Ungeplant))
	}
	return v, nil
}

// MSImport: Planung uebernehmen (eine Transaktion).
func (s *Store) MSImport(ctx context.Context, eventID string, rows []msCSVRow, z msImportZuordnung) (*msImportErgebnis, error) {
	m, err := s.GetMeisterschaft(ctx, eventID)
	if err != nil {
		return nil, err
	}
	res := &msImportErgebnis{Hinweise: []string{}}
	lokal := map[string]bool{}
	for _, o := range z.LokaleOrte {
		lokal[normOrt(o)] = true
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	// Meisterschaft: Sportjahr/Ebene aus der Datei, falls noch leer
	if len(rows) > 0 && !rows[0].meyton() {
		r := rows[0]
		ebene := m.Ebene
		ms := strings.ToLower(r.get("Meisterschaft"))
		for k, n := range msEbenen {
			if strings.Contains(ms, strings.ToLower(strings.TrimSuffix(n, "meisterschaft"))) {
				ebene = k
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO ms_settings (event_id, ebene, sportjahr) VALUES ($1::uuid, $2, $3)
			ON CONFLICT (event_id) DO UPDATE SET
			  sportjahr = CASE WHEN ms_settings.sportjahr = '' THEN EXCLUDED.sportjahr ELSE ms_settings.sportjahr END`,
			eventID, ebene, r.get("Sportjahr")); err != nil {
			return nil, err
		}
	}

	// Disziplinen
	msDis := map[string]string{} // ext_no -> ms_disziplinen.id
	msDisc := map[string]string{}
	for _, r := range rows {
		no := r.get("Disziplinnummer")
		if _, ok := msDis[no]; ok {
			continue
		}
		discID := z.Disziplinen[no]
		if discID == "" {
			return nil, errBadRequest("Disziplin " + no + " " + r.get("Disziplin") + ": eigene Disziplin zuordnen")
		}
		var id string
		// ohne Namen in der Datei (Meyton) bleibt ein vorhandener Name
		if err := tx.QueryRow(ctx, `
			INSERT INTO ms_disziplinen (event_id, ext_no, name, discipline_id, team_size)
			VALUES ($1::uuid, $2, $3, $4::uuid,
			        -- Mix und mehrteilige Disziplinen (Mehrkampf): Mannschaften zu zweit
			        (SELECT 2 FROM disciplines d WHERE d.id = $4::uuid
			           AND ($3 ILIKE '%mix%' OR d.name ILIKE '%mix%' OR d.parts IS NOT NULL)))
			ON CONFLICT (event_id, ext_no) DO UPDATE SET
			  name = CASE WHEN $5 THEN EXCLUDED.name ELSE ms_disziplinen.name END,
			  discipline_id = EXCLUDED.discipline_id
			RETURNING id::text`, eventID, no, msDisName(r.get("Disziplin"), "", no), discID,
			r.get("Disziplin") != "").Scan(&id); err != nil {
			return nil, fmt.Errorf("Disziplin %s: %w", no, err)
		}
		msDis[no], msDisc[no] = id, discID
	}

	// Vereine, Klassen, Schuetzen (gecacht)
	clubCache := map[string]string{}
	club := func(no, name string) (string, error) {
		if no == "" || no == "0" {
			if name == "" {
				return "", nil
			}
			no = ""
		}
		key := no + "|" + name
		if id, ok := clubCache[key]; ok {
			return id, nil
		}
		var id string
		err := tx.QueryRow(ctx, `SELECT id::text FROM clubs WHERE ($1 <> '' AND external_no = $1)
			OR ($1 = '' AND name = $2) ORDER BY (external_no = $1) DESC LIMIT 1`, no, name).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `INSERT INTO clubs (name, external_no) VALUES ($1, NULLIF($2,'')) RETURNING id::text`,
				name, no).Scan(&id)
			res.NeueVereine++
		}
		if err != nil {
			return "", fmt.Errorf("Verein %s: %w", name, err)
		}
		clubCache[key] = id
		return id, nil
	}
	classCache := map[string]string{}
	class := func(code, name string) (string, error) {
		if code == "" || code == "0" {
			return "", nil
		}
		if id, ok := classCache[code]; ok {
			return id, nil
		}
		var id string
		err := tx.QueryRow(ctx, `SELECT id::text FROM shooter_classes WHERE code = $1`, code).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `INSERT INTO shooter_classes (code, name) VALUES ($1, $2) RETURNING id::text`,
				code, name).Scan(&id)
			res.NeueKlassen++
		}
		if err != nil {
			return "", fmt.Errorf("Klasse %s: %w", name, err)
		}
		classCache[code] = id
		return id, nil
	}
	shooterCache := map[string]string{}
	shooter := func(r msCSVRow, clubID string) (string, error) {
		p := r.get("Passnummer")
		if id, ok := shooterCache[p]; ok {
			return id, nil
		}
		g := strings.ToUpper(r.get("Geschlecht"))
		if g != "M" && g != "W" {
			g = ""
		}
		var id string
		err := tx.QueryRow(ctx, `SELECT id::text FROM shooters WHERE pass_no = $1`, p).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) || p == "" {
			err = tx.QueryRow(ctx, `
				INSERT INTO shooters (last_name, first_name, birth_date, pass_no, club_id, gender)
				VALUES ($1, $2, $3, NULLIF($4,''), NULLIF($5,'')::uuid, NULLIF($6,''))
				RETURNING id::text`, r.get("Nachname"), r.get("Vorname"), parseDE(r.get("Geburtsdatum")),
				p, clubID, g).Scan(&id)
			res.NeueSchuetzen++
		} else if err == nil {
			_, err = tx.Exec(ctx, `UPDATE shooters SET birth_date = COALESCE(birth_date, $2),
				gender = COALESCE(gender, NULLIF($3,'')) WHERE id = $1::uuid`, id, parseDE(r.get("Geburtsdatum")), g)
		}
		if err != nil {
			return "", fmt.Errorf("Schütze %s %s: %w", r.get("Vorname"), r.get("Nachname"), err)
		}
		if p != "" {
			shooterCache[p] = id
		}
		return id, nil
	}

	// Durchgaenge
	var dgList []MSDurchgang
	if l, err := s.ListMSDurchgaenge(ctx, eventID); err == nil {
		dgList = l
	}
	dgCache := map[string]string{}
	for _, d := range dgList {
		if t, err := time.Parse(time.RFC3339, d.StartsAt); err == nil {
			dgCache[t.Format(time.RFC3339)+"|"+normOrt(d.Ort)+"|"+strconv.Itoa(d.Nr)] = d.ID
		}
	}
	maxNr := 0
	for _, d := range dgList {
		if d.Nr > maxNr {
			maxNr = d.Nr
		}
	}
	durchgang := func(r msCSVRow) (string, *time.Time, error) {
		t := msRowTime(r)
		if t == nil {
			return "", nil, nil
		}
		if r.meyton() {
			// Meyton: Durchgang ueber den Beginn (an dieser Anlage bevorzugt)
			key := "meyton|" + t.Format(time.RFC3339)
			if id, ok := dgCache[key]; ok {
				return id, t, nil
			}
			id := ""
			for _, d := range dgList {
				if at, err := time.Parse(time.RFC3339, d.StartsAt); err == nil && at.Equal(*t) && (id == "" || d.Lokal) {
					id = d.ID
				}
			}
			if id == "" {
				maxNr++
				if err := tx.QueryRow(ctx, `INSERT INTO ms_durchgaenge (event_id, nr, starts_at, ort, lokal)
					VALUES ($1::uuid, $2, $3, $4, TRUE) RETURNING id::text`, eventID, maxNr, *t, m.Location).Scan(&id); err != nil {
					return "", nil, err
				}
				res.Durchgaenge++
			}
			dgCache[key] = id
			return id, t, nil
		}
		o := normOrt(r.get("Schießort"))
		key := t.Format(time.RFC3339) + "|" + o + "|" + strconv.Itoa(r.int("Durchgang"))
		if id, ok := dgCache[key]; ok {
			return id, t, nil
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO ms_durchgaenge (event_id, nr, starts_at, ort, lokal)
			VALUES ($1::uuid, $2, $3, $4, $5) RETURNING id::text`, eventID, r.int("Durchgang"), *t, o, lokal[o]).Scan(&id); err != nil {
			return "", nil, err
		}
		res.Durchgaenge++
		dgCache[key] = id
		return id, t, nil
	}

	// Starts
	starterOf := map[msStartKey]string{}
	{
		r2, err := tx.Query(ctx, `SELECT id::text, shooter_id::text, COALESCE(ms_disziplin_id::text,'') FROM starters WHERE event_id=$1::uuid`, eventID)
		if err != nil {
			return nil, err
		}
		for r2.Next() {
			var id, sh, d string
			if r2.Scan(&id, &sh, &d) == nil {
				starterOf[msStartKey{sh, d}] = id
			}
		}
		r2.Close()
	}
	// Meyton: neue Durchgaenge in zeitlicher Reihenfolge nummerieren
	if len(rows) > 0 && rows[0].meyton() {
		sorted := append([]msCSVRow(nil), rows...)
		sort.SliceStable(sorted, func(i, j int) bool {
			return sorted[i].get("Schießdatum")+sorted[i].get("Schießzeit") < sorted[j].get("Schießdatum")+sorted[j].get("Schießzeit")
		})
		for _, r := range sorted {
			if _, _, err := durchgang(r); err != nil {
				return nil, err
			}
		}
	}
	passToShooter := map[string]string{}
	for _, r := range rows {
		no := r.get("Disziplinnummer")
		clubID, err := club(r.get("Vereinsnummer"), r.get("Verein"))
		if err != nil {
			return nil, err
		}
		homeClub := clubID
		if r.get("Nummer Stammverein") != "" && r.get("Nummer Stammverein") != "0" {
			if homeClub, err = club(r.get("Nummer Stammverein"), r.get("Stammverein")); err != nil {
				return nil, err
			}
		}
		shID, err := shooter(r, homeClub)
		if err != nil {
			return nil, err
		}
		passToShooter[r.get("Passnummer")] = shID
		clsE := r.get("Nummer Klasse E")
		if clsE == "" || clsE == "0" {
			clsE = r.get("Klassennummer")
		}
		nameE := r.get("Klasse E")
		if nameE == "" {
			nameE = r.get("Klasse")
		}
		classID, err := class(clsE, nameE)
		if err != nil {
			return nil, err
		}
		teamClassID, err := class(r.get("Nummer Klasse M"), r.get("Klasse M"))
		if err != nil {
			return nil, err
		}
		dgID, t, err := durchgang(r)
		if err != nil {
			return nil, err
		}
		lane := r.int("Standnummer")
		if dgID == "" {
			lane = 0
		}
		var startTime any
		if t != nil {
			startTime = *t
		}
		key := msStartKey{shID, msDis[no]}
		if id, ok := starterOf[key]; ok {
			// ohne Angabe in der Datei (Meyton) bleiben Startnummer und Mannschaftsklasse
			if _, err := tx.Exec(ctx, `UPDATE starters SET discipline_id=$2::uuid, class_id=NULLIF($3,'')::uuid,
				team_class_id=COALESCE(NULLIF($4,'')::uuid, team_class_id), club_id=NULLIF($5,'')::uuid,
				start_no=COALESCE(NULLIF($6,''), start_no),
				durchgang_id=NULLIF($7,'')::uuid, lane_no=NULLIF($8,0), start_time=$9 WHERE id=$1::uuid`,
				id, msDisc[no], classID, teamClassID, clubID, r.get("Startnummer"), dgID, lane, startTime); err != nil {
				return nil, err
			}
		} else {
			var id string
			if err := tx.QueryRow(ctx, `INSERT INTO starters (event_id, shooter_id, discipline_id, class_id,
				team_class_id, club_id, start_no, durchgang_id, lane_no, ms_disziplin_id, start_time)
				VALUES ($1::uuid, $2::uuid, $3::uuid, NULLIF($4,'')::uuid, NULLIF($5,'')::uuid, NULLIF($6,'')::uuid,
				        NULLIF($7,''), NULLIF($8,'')::uuid, NULLIF($9,0), $10::uuid, $11)
				RETURNING id::text`, eventID, shID, msDisc[no], classID, teamClassID, clubID, r.get("Startnummer"),
				dgID, lane, msDis[no], startTime).Scan(&id); err != nil {
				return nil, fmt.Errorf("Start %s %s (%s): %w", r.get("Vorname"), r.get("Nachname"), r.get("Disziplin"), err)
			}
			starterOf[key] = id
			res.NeueStarter++
		}
		res.Starter++
	}

	// Mannschaften
	teamDone := map[string]bool{}
	for _, r := range rows {
		nr := r.int("Mannschaftsnummer Verein")
		if nr <= 0 {
			continue
		}
		no := r.get("Disziplinnummer")
		clubID, _ := club(r.get("Vereinsnummer"), r.get("Verein"))
		classID, _ := class(r.get("Nummer Klasse M"), r.get("Klasse M"))
		key := clubID + "|" + no + "|" + classID + "|" + strconv.Itoa(nr)
		if teamDone[key] {
			continue
		}
		teamDone[key] = true
		var teamID string
		err := tx.QueryRow(ctx, `SELECT id::text FROM teams WHERE event_id=$1::uuid AND club_id IS NOT DISTINCT FROM NULLIF($2,'')::uuid
			AND ms_disziplin_id=$3::uuid AND class_id IS NOT DISTINCT FROM NULLIF($4,'')::uuid AND team_no=$5`,
			eventID, clubID, msDis[no], classID, nr).Scan(&teamID)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `INSERT INTO teams (name, club_id, event_id, team_no, class_id, ms_disziplin_id)
				VALUES ($1, NULLIF($2,'')::uuid, $3::uuid, $4, NULLIF($5,'')::uuid, $6::uuid) RETURNING id::text`,
				fmt.Sprintf("%s %d", r.get("Verein"), nr), clubID, eventID, nr, classID, msDis[no]).Scan(&teamID)
			res.Mannschaften++
		}
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE starters SET team_id = NULL WHERE team_id = $1::uuid`, teamID); err != nil {
			return nil, err
		}
		for _, p := range []string{r.get("Passnummer"), r.get("Passnummer Mannschaftsschütze 2"), r.get("Passnummer Mannschaftsschütze 3")} {
			if p == "" || p == "0" {
				continue
			}
			sh := passToShooter[p]
			sid := starterOf[msStartKey{sh, msDis[no]}]
			if sid == "" {
				res.Hinweise = append(res.Hinweise, fmt.Sprintf("Mannschaft %s %d: Passnummer %s ist in %s nicht gemeldet",
					r.get("Verein"), nr, p, r.get("Disziplin")))
				continue
			}
			if _, err := tx.Exec(ctx, `UPDATE starters SET team_id=$1::uuid, team_class_id=COALESCE(NULLIF($3,'')::uuid, team_class_id)
				WHERE id=$2::uuid`, teamID, sid, classID); err != nil {
				return nil, err
			}
		}
	}
	// CSV: Zuordnung Einzelklasse -> Mannschaftsklasse je Disziplin lernen
	// (fuer spaetere Meyton-Starterlisten, migrations/117)
	for _, r := range rows {
		if r.meyton() {
			continue
		}
		clsE := r.get("Nummer Klasse E")
		if clsE == "" || clsE == "0" {
			clsE = r.get("Klassennummer")
		}
		clsM := r.get("Nummer Klasse M")
		if clsE == "" || clsE == "0" || clsM == "" || clsM == "0" {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ms_klassen_map (ext_no, class_code, team_class_code) VALUES ($1, $2, $3)
			ON CONFLICT (ext_no, class_code) DO UPDATE SET team_class_code = EXCLUDED.team_class_code, updated_at = now()
			WHERE ms_klassen_map.team_class_code <> EXCLUDED.team_class_code`,
			r.get("Disziplinnummer"), clsE, clsM); err != nil {
			return nil, err
		}
	}
	if err := s.msImportMeytonTeams(ctx, tx, eventID, rows, msDis, passToShooter, starterOf, club, class, res); err != nil {
		return nil, err
	}
	if err := writeAudit(ctx, tx, auditEntry{Action: "ms_import",
		Details: map[string]any{"meisterschaft": m.Name, "starter": res.Starter, "neu": res.NeueStarter}}); err != nil {
		return nil, err
	}
	return res, tx.Commit(ctx)
}

// POST /api/meisterschaften/{id}/import (multipart: file, mode, zuordnung)
func (a *APIServer) msImport(w http.ResponseWriter, r *http.Request) (any, error) {
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		return nil, errBadRequest("Upload fehlerhaft")
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		return nil, errBadRequest("Datei fehlt")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 16<<20))
	if err != nil {
		return nil, err
	}
	rows, err := parseMSFile(data)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errBadRequest("Die Datei enthält keine Starts")
	}
	id := r.PathValue("id")
	if r.FormValue("mode") != "import" {
		return a.store.msImportVorschau(r.Context(), id, rows)
	}
	var z msImportZuordnung
	if err := json.Unmarshal([]byte(r.FormValue("zuordnung")), &z); err != nil {
		return nil, errBadRequest("Zuordnung fehlt")
	}
	return a.store.MSImport(r.Context(), id, rows, z)
}

// msKlassenMap: Zuordnung Einzelklasse -> Mannschaftsklasse je Disziplin der
// Ausschreibung (migrations/117), Schluessel "ext_no|class_code".
func msKlassenMap(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}) (map[string]string, error) {
	rows, err := q.Query(ctx, `SELECT ext_no, class_code, team_class_code FROM ms_klassen_map`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var e, c, t string
		if err := rows.Scan(&e, &c, &t); err != nil {
			return nil, err
		}
		out[e+"|"+c] = t
	}
	return out, rows.Err()
}

// msMeytonTeamClass: Mannschaftsklasse (Code) eines Mannschaftsschuetzen der
// Meyton-Starterliste; ok=false = keine Zuordnung (Einzelklasse verwendet).
func msMeytonTeamClass(km map[string]string, r msCSVRow) (code string, ok bool) {
	c := r.get("Klassennummer")
	if t, found := km[r.get("Disziplinnummer")+"|"+c]; found {
		return t, true
	}
	return c, false
}

// msImportMeytonTeams: Mannschaften aus der Meyton-Starterliste - Zeilen mit
// Mannschaftsnummer (Feld 5) derselben Disziplin. Meyton nennt nur "Verein
// 1"; die Mannschaftsklasse ergibt sich aus der Einzelklasse (ms_klassen_map),
// so trennen sich z. B. "Verein 1" Damen und "Verein 1" Damen III. Zuordnung
// zu einer vorhandenen Mannschaft ueber Verein, Disziplin, Nummer und
// Mannschaftsklasse. Schuetzen, die nicht mehr als Mannschaftsschuetze
// gefuehrt sind, verlassen die Mannschaft.
func (s *Store) msImportMeytonTeams(ctx context.Context, tx pgx.Tx, eventID string, rows []msCSVRow,
	msDis map[string]string, passToShooter map[string]string, starterOf map[msStartKey]string,
	club func(no, name string) (string, error), class func(code, name string) (string, error),
	res *msImportErgebnis) error {
	if len(rows) == 0 || !rows[0].meyton() {
		return nil
	}
	km, err := msKlassenMap(ctx, tx)
	if err != nil {
		return err
	}
	// Klassennamen aus der Datei (fuer neu anzulegende Mannschaftsklassen)
	className := map[string]string{}
	for _, r := range rows {
		if c := r.get("Klassennummer"); c != "" && className[c] == "" {
			className[c] = r.get("Klasse")
		}
	}
	type team struct {
		name, clubID, dis, classID string
		nr                         int
		members                    []string
	}
	teams := map[string]*team{}
	var order []string
	missing := map[string]bool{}
	for _, r := range rows {
		no := r.get("Disziplinnummer")
		sid := starterOf[msStartKey{passToShooter[r.get("Passnummer")], msDis[no]}]
		if sid == "" {
			continue
		}
		if r.get("_team") == "" {
			// kein Mannschaftsschuetze (mehr)
			if _, err := tx.Exec(ctx, `UPDATE starters SET team_id = NULL WHERE id = $1::uuid`, sid); err != nil {
				return err
			}
			continue
		}
		clubID, err := club(r.get("Vereinsnummer"), r.get("Verein"))
		if err != nil {
			return err
		}
		tcCode, ok := msMeytonTeamClass(km, r)
		if !ok {
			missing[no+" / Klasse "+r.get("Klassennummer")+" "+r.get("Klasse")] = true
		}
		name := className[tcCode]
		if name == "" {
			name = "Klasse " + tcCode
		}
		classID, err := class(tcCode, name)
		if err != nil {
			return err
		}
		nr := r.int("_teamno")
		if nr <= 0 {
			nr = msMeytonTeamNo(r.get("_team"))
		}
		key := clubID + "|" + no + "|" + strconv.Itoa(nr) + "|" + classID
		t := teams[key]
		if t == nil {
			t = &team{name: r.get("_team"), clubID: clubID, dis: msDis[no], classID: classID, nr: nr}
			teams[key] = t
			order = append(order, key)
		}
		t.members = append(t.members, sid)
	}
	for _, key := range order {
		t := teams[key]
		var teamID string
		err := tx.QueryRow(ctx, `SELECT id::text FROM teams WHERE event_id=$1::uuid
			AND club_id IS NOT DISTINCT FROM NULLIF($2,'')::uuid AND ms_disziplin_id=$3::uuid AND team_no=$4
			AND class_id IS NOT DISTINCT FROM NULLIF($5,'')::uuid
			ORDER BY id LIMIT 1`, eventID, t.clubID, t.dis, t.nr, t.classID).Scan(&teamID)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `INSERT INTO teams (name, club_id, event_id, team_no, class_id, ms_disziplin_id)
				VALUES ($1, NULLIF($2,'')::uuid, $3::uuid, $4, NULLIF($5,'')::uuid, $6::uuid)
				RETURNING id::text`, t.name, t.clubID, eventID, t.nr, t.classID, t.dis).Scan(&teamID)
			res.Mannschaften++
		}
		if err != nil {
			return fmt.Errorf("Mannschaft %s: %w", t.name, err)
		}
		if _, err := tx.Exec(ctx, `UPDATE starters SET team_id = NULL WHERE team_id = $1::uuid`, teamID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE starters SET team_id = $1::uuid, team_class_id = NULLIF($3,'')::uuid
			WHERE id = ANY($2::uuid[]) AND COALESCE(ak,'') <> 'ak'`, teamID, t.members, t.classID); err != nil {
			return err
		}
		if n := s.msTeamSizeFor(ctx, tx, eventID, t.dis); len(t.members) > n {
			res.Hinweise = append(res.Hinweise, fmt.Sprintf("Mannschaft %s hat %d Schützen (vorgesehen %d)", t.name, len(t.members), n))
		}
	}
	for _, m := range sortedKeys(missing) {
		res.Hinweise = append(res.Hinweise, "Keine Mannschaftsklasse zugeordnet für "+m+
			" – Einzelklasse verwendet (Reiter Disziplinen → Mannschaftsklassen)")
	}
	return nil
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// msTeamSizeFor: Schuetzen je Mannschaft in einer Disziplin der
// Ausschreibung (eigene Groesse, sonst die der Meisterschaft, sonst 3).
func (s *Store) msTeamSizeFor(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, eventID, msDisziplinID string) int {
	n := 3
	_ = q.QueryRow(ctx, `SELECT COALESCE((SELECT team_size FROM ms_disziplinen WHERE id = NULLIF($2,'')::uuid),
		(SELECT team_size FROM ms_settings WHERE event_id = $1::uuid), 3)`, eventID, msDisziplinID).Scan(&n)
	return n
}
