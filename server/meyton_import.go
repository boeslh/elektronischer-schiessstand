// ============================================================================
// meyton_import.go – Ergebnisse einer Meyton-Anlage (SSMDB2, MariaDB/MySQL)
// in eine Vereinsabend-Saison übernehmen (web/vereinsabende.html, Reiter
// "Meyton-Import"). Löst die alte Vereinsabend-Software ab.
//
// Regeln (Nutzervorgaben 2026-12-07):
//   - Auswahl nach Zeitraum (Tag des ERSTEN Schusses, Std. heute),
//     Starterliste (Std. je Saison: preisschiessen.meyton_starterliste) und
//     Scheibe: "zuordnung" = nur Meyton-Scheiben, die einer Saison-Scheibe
//     zugeordnet sind (ps_scheiben.meyton_muster, regulärer Ausdruck über den
//     ganzen Namen), "regex" = eigener Ausdruck, "alle".
//   - Schießtag = Tag des ersten Schusses (Scheiben laufen in Meyton teils
//     über mehrere Abende) oder ein fest gewählter Ziel-Tag; weicht er vom
//     Tag des letzten Schusses ab, wird er per Schießtag-Korrektur gesetzt.
//   - Automatik: je Schütze, Tag und Saison-Scheibe nur die LETZTE
//     vollständige Scheibe (Trefferzahl >= Schusszahl der Disziplin), und
//     nur, wenn an diesem Tag noch keine dieser Art importiert ist. Die
//     Liste zeigt alle, vorgehakt sind genau diese.
//   - Schütze per Passnummer (SportpassID = shooters.pass_no), sonst per
//     Name; noch kein Teilnehmer -> automatisch angemeldet; nicht in der
//     Datenbank -> überspringen oder im Dialog anlegen (Oberfläche).
//   - Kauf wie an der Kasse (Preis vom Guthaben, Kaufzeit = Meyton-Zeit),
//     alle Einzelschüsse mit Lage/Ring/Zehntel/Teiler (entry_source
//     'meyton'), Anwesenheit des Tages wird automatisch gesetzt.
//   - Jede Meyton-Scheibe nur einmal je Saison
//     (ps_kauf_scheiben.meyton_scheiben_id, migrations/104).
//
// Meyton-Einheiten: Treffer.x/y in 1/100 mm, Ring ×10, Ring01 = Zehntelwert
// ×10, Teiler01 = Teiler ×10 (Teiler in 1/100 mm wie shots.center_distance),
// Text "0F" = Fehlschuss; Scheiben.TotalRing/TotalRing01/BesterTeiler01 ×10.
// ============================================================================
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ----------------------------------------------------------------------------
// Verbindung
// ----------------------------------------------------------------------------

type meytonConfig struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	User        string `json:"user"`
	Password    string `json:"password,omitempty"`
	DB          string `json:"db"`
	HasPassword bool   `json:"has_password"`
}

func (s *Store) loadMeytonConfig(ctx context.Context) (meytonConfig, error) {
	var c meytonConfig
	err := s.pool.QueryRow(ctx, `
		SELECT meyton_host, meyton_port, meyton_user, meyton_password, meyton_db
		FROM app_settings WHERE id=1`).Scan(&c.Host, &c.Port, &c.User, &c.Password, &c.DB)
	if errors.Is(err, pgx.ErrNoRows) {
		return meytonConfig{Port: 3306, DB: "SSMDB2"}, nil
	}
	c.HasPassword = c.Password != ""
	return c, err
}

// saveMeytonConfig: leeres Passwort = bisheriges behalten.
func (s *Store) saveMeytonConfig(ctx context.Context, c meytonConfig) error {
	if c.Port <= 0 {
		c.Port = 3306
	}
	if strings.TrimSpace(c.DB) == "" {
		c.DB = "SSMDB2"
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE app_settings SET meyton_host=$1, meyton_port=$2, meyton_user=$3,
		       meyton_password = CASE WHEN $4 = '' THEN meyton_password ELSE $4 END,
		       meyton_db=$5
		WHERE id=1`, strings.TrimSpace(c.Host), c.Port, strings.TrimSpace(c.User), c.Password, strings.TrimSpace(c.DB))
	return err
}

func openMeyton(c meytonConfig) (*sql.DB, error) {
	if c.Host == "" {
		return nil, errBadRequest("Meyton-Datenbank ist nicht eingerichtet (Reiter „Meyton-Import“ → Verbindung).")
	}
	mc := mysql.NewConfig()
	mc.User = c.User
	mc.Passwd = c.Password
	mc.Net = "tcp"
	mc.Addr = fmt.Sprintf("%s:%d", c.Host, c.Port)
	mc.DBName = c.DB
	mc.ParseTime = true
	mc.Loc = time.Local
	mc.Timeout = 5 * time.Second
	mc.ReadTimeout = 60 * time.Second
	db, err := sql.Open("mysql", mc.FormatDSN())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(2)
	return db, nil
}

func meytonFehler(err error) error {
	var he *httpError
	if errors.As(err, &he) {
		return err
	}
	return &httpError{code: 502, msg: "Meyton-Datenbank: " + err.Error()}
}

// ----------------------------------------------------------------------------
// Lesen
// ----------------------------------------------------------------------------

type meytonScheibe struct {
	ID           int64
	Starterliste string
	Nachname     string
	Vorname      string
	Geschlecht   string
	Pass         int64
	Verein       string
	Klasse       string
	Disziplin    string
	Status       string
	Treffer      int
	TotalRing    int
	TotalRing01  int
	Teiler01     int
	OhneLage     int // aufgefüllte/ungültige Schüsse ohne Trefferlage ("0P", "inv")
	Erster       time.Time
	Letzter      time.Time
}

// meytonScheibenLesen: alle Scheiben, deren ERSTER Schuss im Zeitraum
// [von, bis] (Tage, inklusive) liegt. Der Scheiben-Zeitstempel ist der
// Abschluss (>= erster Schuss) und grenzt die Treffer-Gruppierung ein.
func meytonScheibenLesen(ctx context.Context, db *sql.DB, von, bis time.Time, starterliste string) ([]meytonScheibe, error) {
	bisEx := bis.AddDate(0, 0, 1)
	q := `
		SELECT s.ScheibenID, s.Starterliste, s.Nachname, s.Vorname, s.Geschlecht, s.SportpassID,
		       s.Verein, s.Klasse, s.Disziplin, s.Status, s.Trefferzahl, s.TotalRing, s.TotalRing01,
		       s.BesterTeiler01, t.ol, t.mi, t.ma
		FROM Scheiben s
		JOIN (SELECT ScheibenID, MIN(Zeitstempel) mi, MAX(Zeitstempel) ma,
		             SUM(x = 2147483647 OR y = 2147483647) ol FROM Treffer
		      WHERE ScheibenID IN (SELECT ScheibenID FROM Scheiben WHERE Zeitstempel >= ?)
		      GROUP BY ScheibenID) t ON t.ScheibenID = s.ScheibenID
		WHERE t.mi >= ? AND t.mi < ?`
	args := []any{von, von, bisEx}
	if starterliste != "" {
		q += ` AND s.Starterliste = ?`
		args = append(args, starterliste)
	}
	q += ` ORDER BY t.mi`
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []meytonScheibe
	for rows.Next() {
		var m meytonScheibe
		if err := rows.Scan(&m.ID, &m.Starterliste, &m.Nachname, &m.Vorname, &m.Geschlecht, &m.Pass,
			&m.Verein, &m.Klasse, &m.Disziplin, &m.Status, &m.Treffer, &m.TotalRing, &m.TotalRing01,
			&m.Teiler01, &m.OhneLage, &m.Erster, &m.Letzter); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

type meytonTreffer struct {
	Stellung, Nr, Serie int
	X, Y                int
	Innenzehner         bool
	Text                string
	Ring, Ring01        int
	Teiler01            int
	Zeit                time.Time
}

func meytonTrefferLesen(ctx context.Context, db *sql.DB, scheibenID int64) ([]meytonTreffer, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT Stellung, Treffer, Serie, x, y, Innenzehner, Text, Ring, Ring01, Teiler01, Zeitstempel
		FROM Treffer WHERE ScheibenID = ? ORDER BY Stellung, Treffer`, scheibenID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []meytonTreffer
	for rows.Next() {
		var t meytonTreffer
		if err := rows.Scan(&t.Stellung, &t.Nr, &t.Serie, &t.X, &t.Y, &t.Innenzehner, &t.Text,
			&t.Ring, &t.Ring01, &t.Teiler01, &t.Zeit); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// meytonOhneLage: Meyton füllt eine vorzeitig beendete Scheibe mit "0P"
// auf und kennt ungültige Schüsse ("inv") - beide ohne Trefferlage
// (Platzhalter 2147483647). Werden als 0 ohne Lage übernommen.
const meytonOhneLage = 2147483647

// keineLage: Fehlschuss ("0F"), aufgefüllt ("0P") oder ungültig ("inv").
func (t meytonTreffer) keineLage() bool {
	return t.X == meytonOhneLage || t.Y == meytonOhneLage || t.Teiler01 == meytonOhneLage ||
		(t.Ring == 0 && strings.ContainsAny(t.Text, "Ff"))
}

// ----------------------------------------------------------------------------
// Vorschau
// ----------------------------------------------------------------------------

type meytonParams struct {
	Von          string `json:"von"`
	Bis          string `json:"bis"`
	Starterliste string `json:"starterliste"`
	Filter       string `json:"filter"` // zuordnung | regex | alle
	Regex        string `json:"regex"`
	ZielTag      string `json:"ziel_tag"` // leer = wie Meyton (Tag des ersten Schusses)
}

type MeytonZeile struct {
	MeytonID      string  `json:"meyton_id"` // als Text (int64 in JS)
	Starterliste  string  `json:"starterliste"`
	Nachname      string  `json:"nachname"`
	Vorname       string  `json:"vorname"`
	Geschlecht    string  `json:"geschlecht"` // M | W | ""
	Pass          string  `json:"pass"`
	Verein        string  `json:"verein"`
	Klasse        string  `json:"klasse"`
	Disziplin     string  `json:"disziplin"`
	Status        string  `json:"status"`
	Treffer       int     `json:"treffer"`
	OhneLage      int     `json:"ohne_lage"` // davon aufgefüllt/ungültig (0P, inv)
	Ringe         float64 `json:"ringe"`
	Zehntel       float64 `json:"zehntel"`
	Teiler        float64 `json:"teiler"`
	Erster        string  `json:"erster"`
	Letzter       string  `json:"letzter"`
	Tag           string  `json:"tag"`
	MehrereTage   bool    `json:"mehrere_tage"`
	ScheibeID     string  `json:"scheibe_id"`
	ScheibeName   string  `json:"scheibe_name"`
	SollSchuesse  int     `json:"soll_schuesse"`
	Komplett      bool    `json:"komplett"`
	ShooterID     string  `json:"shooter_id"`
	ShooterName   string  `json:"shooter_name"`
	ShooterUeber  string  `json:"shooter_ueber"` // pass | name
	TeilnehmerID  string  `json:"teilnehmer_id"`
	Importiert    bool    `json:"importiert"`
	Vorschlag     bool    `json:"vorschlag"`
	Hinweis       string  `json:"hinweis"`
	erster        time.Time
	letzter       time.Time
	disciplineID  string
	shooterSchlue string
}

type meytonZielScheibe struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Muster       string `json:"muster"`
	SollSchuesse int    `json:"soll_schuesse"`
	disciplineID string
	re           *regexp.Regexp
}

type MeytonVorschau struct {
	Zeilen      []MeytonZeile       `json:"zeilen"`
	Scheiben    []meytonZielScheibe `json:"scheiben"`
	Disziplinen []map[string]any    `json:"disziplinen"`
	Von         string              `json:"von"`
	Bis         string              `json:"bis"`
}

func meytonMusterRegexp(m string) (*regexp.Regexp, error) {
	m = strings.TrimSpace(m)
	if m == "" {
		return nil, nil
	}
	return regexp.Compile(`(?i)^(?:` + m + `)$`)
}

func (s *Store) meytonZielScheiben(ctx context.Context, psID string) ([]meytonZielScheibe, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT sc.id, sc.name, sc.meyton_muster, d.match_shot_count, d.id
		FROM ps_scheiben sc JOIN disciplines d ON d.id = sc.discipline_id
		WHERE sc.preisschiessen_id = $1 AND sc.active AND d.scoring_mode = 'elektronisch'
		ORDER BY sc.sort_order, sc.name`, psID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []meytonZielScheibe{}
	for rows.Next() {
		var z meytonZielScheibe
		if err := rows.Scan(&z.ID, &z.Name, &z.Muster, &z.SollSchuesse, &z.disciplineID); err != nil {
			return nil, err
		}
		z.re, _ = meytonMusterRegexp(z.Muster) // beim Speichern geprüft
		out = append(out, z)
	}
	return out, rows.Err()
}

func meytonTagParse(s string, def time.Time) (time.Time, error) {
	if s == "" {
		return def, nil
	}
	t, err := time.ParseInLocation("2006-01-02", s, time.Local)
	if err != nil {
		return t, errBadRequest("Datum muss im Format JJJJ-MM-TT sein")
	}
	return t, nil
}

func normName(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// meytonVorschau liest Meyton und ordnet alles zu (ohne etwas zu schreiben).
func (s *Store) meytonVorschau(ctx context.Context, db *sql.DB, psID string, p meytonParams) (MeytonVorschau, error) {
	heute := time.Now()
	heute = time.Date(heute.Year(), heute.Month(), heute.Day(), 0, 0, 0, 0, time.Local)
	von, err := meytonTagParse(p.Von, heute)
	if err != nil {
		return MeytonVorschau{}, err
	}
	bis, err := meytonTagParse(p.Bis, von)
	if err != nil {
		return MeytonVorschau{}, err
	}
	if bis.Before(von) {
		return MeytonVorschau{}, errBadRequest("„bis“ liegt vor „von“")
	}
	if p.ZielTag != "" {
		if _, err := meytonTagParse(p.ZielTag, heute); err != nil {
			return MeytonVorschau{}, err
		}
	}
	var filterRe *regexp.Regexp
	switch p.Filter {
	case "", "zuordnung", "alle":
	case "regex":
		if filterRe, err = meytonMusterRegexp(p.Regex); err != nil {
			return MeytonVorschau{}, errBadRequest("Ungültiger regulärer Ausdruck: " + err.Error())
		}
	default:
		return MeytonVorschau{}, errBadRequest("unbekannter Filter")
	}

	ziele, err := s.meytonZielScheiben(ctx, psID)
	if err != nil {
		return MeytonVorschau{}, err
	}
	scheiben, err := meytonScheibenLesen(ctx, db, von, bis, p.Starterliste)
	if err != nil {
		return MeytonVorschau{}, meytonFehler(err)
	}

	// Schützen + Teilnehmer + bereits Importiertes
	type shooterInfo struct{ id, name string }
	perPass := map[string]shooterInfo{}
	perName := map[string][]shooterInfo{}
	rows, err := s.pool.Query(ctx, `SELECT id, COALESCE(pass_no,''), last_name, COALESCE(first_name,'') FROM shooters WHERE NOT virtual`)
	if err != nil {
		return MeytonVorschau{}, err
	}
	for rows.Next() {
		var id, pass, ln, fn string
		if err := rows.Scan(&id, &pass, &ln, &fn); err != nil {
			rows.Close()
			return MeytonVorschau{}, err
		}
		si := shooterInfo{id, strings.TrimSpace(ln + ", " + fn)}
		if p := strings.TrimLeft(strings.TrimSpace(pass), "0"); p != "" {
			perPass[p] = si
		}
		k := normName(ln) + "|" + normName(fn)
		perName[k] = append(perName[k], si)
	}
	rows.Close()

	teilnehmer := map[string]string{} // shooter -> teilnehmer
	rows, err = s.pool.Query(ctx, `SELECT shooter_id, id FROM ps_teilnehmer WHERE preisschiessen_id=$1`, psID)
	if err != nil {
		return MeytonVorschau{}, err
	}
	for rows.Next() {
		var sh, t string
		if err := rows.Scan(&sh, &t); err != nil {
			rows.Close()
			return MeytonVorschau{}, err
		}
		teilnehmer[sh] = t
	}
	rows.Close()

	importiert := map[int64]bool{}
	tagBelegt := map[string]bool{} // shooter|scheibe|tag schon importiert
	rows, err = s.pool.Query(ctx, `
		SELECT ks.meyton_scheiben_id, t.shooter_id, ks.scheibe_id,
		       COALESCE(ks.schiesstag_override, se.finished_at::date)::text
		FROM ps_kauf_scheiben ks
		JOIN ps_kaeufe k ON k.id = ks.kauf_id AND k.returned_at IS NULL
		JOIN ps_teilnehmer t ON t.id = k.teilnehmer_id
		LEFT JOIN sessions se ON se.id = ks.session_id
		WHERE ks.preisschiessen_id = $1 AND ks.meyton_scheiben_id IS NOT NULL`, psID)
	if err != nil {
		return MeytonVorschau{}, err
	}
	for rows.Next() {
		var mid int64
		var sh, sc string
		var tag *string
		if err := rows.Scan(&mid, &sh, &sc, &tag); err != nil {
			rows.Close()
			return MeytonVorschau{}, err
		}
		importiert[mid] = true
		if tag != nil {
			tagBelegt[sh+"|"+sc+"|"+*tag] = true
		}
	}
	rows.Close()

	res := MeytonVorschau{Zeilen: []MeytonZeile{}, Scheiben: ziele, Von: von.Format("2006-01-02"), Bis: bis.Format("2006-01-02")}
	diszZahl := map[string]int{}
	diszZiel := map[string]string{}
	for _, m := range scheiben {
		var ziel *meytonZielScheibe
		for i := range ziele {
			if ziele[i].re != nil && ziele[i].re.MatchString(m.Disziplin) {
				ziel = &ziele[i]
				break
			}
		}
		diszZahl[m.Disziplin]++
		if ziel != nil {
			diszZiel[m.Disziplin] = ziel.Name
		}
		switch {
		case p.Filter == "regex" && (filterRe == nil || !filterRe.MatchString(m.Disziplin)):
			continue
		case (p.Filter == "" || p.Filter == "zuordnung") && ziel == nil:
			continue
		}
		z := MeytonZeile{
			MeytonID: strconv.FormatInt(m.ID, 10), Starterliste: m.Starterliste,
			Nachname: m.Nachname, Vorname: m.Vorname, Verein: m.Verein, Klasse: m.Klasse,
			Disziplin: m.Disziplin, Status: m.Status, Treffer: m.Treffer, OhneLage: m.OhneLage,
			Ringe: float64(m.TotalRing) / 10, Zehntel: float64(m.TotalRing01) / 10, Teiler: float64(m.Teiler01) / 10,
			Erster: m.Erster.Format(time.RFC3339), Letzter: m.Letzter.Format(time.RFC3339),
			Tag:         m.Erster.Format("2006-01-02"),
			MehrereTage: m.Erster.Format("2006-01-02") != m.Letzter.Format("2006-01-02"),
			Importiert:  importiert[m.ID],
			erster:      m.Erster, letzter: m.Letzter,
		}
		switch m.Geschlecht {
		case "male":
			z.Geschlecht = "M"
		case "female":
			z.Geschlecht = "W"
		}
		if m.Pass > 0 {
			z.Pass = strconv.FormatInt(m.Pass, 10)
		}
		if p.ZielTag != "" {
			z.Tag = p.ZielTag
		}
		if ziel != nil {
			z.ScheibeID, z.ScheibeName, z.SollSchuesse = ziel.ID, ziel.Name, ziel.SollSchuesse
			z.disciplineID = ziel.disciplineID
			z.Komplett = ziel.SollSchuesse <= 0 || m.Treffer-m.OhneLage >= ziel.SollSchuesse
		}
		if si, ok := perPass[strings.TrimLeft(z.Pass, "0")]; ok && z.Pass != "" {
			z.ShooterID, z.ShooterName, z.ShooterUeber = si.id, si.name, "pass"
		} else if l := perName[normName(m.Nachname)+"|"+normName(m.Vorname)]; len(l) == 1 {
			z.ShooterID, z.ShooterName, z.ShooterUeber = l[0].id, l[0].name, "name"
		} else if len(l) > 1 {
			z.Hinweis = fmt.Sprintf("%d Schützen mit diesem Namen – bitte Passnummer pflegen", len(l))
		}
		if z.ShooterID != "" {
			z.TeilnehmerID = teilnehmer[z.ShooterID]
			z.shooterSchlue = z.ShooterID
		} else {
			z.shooterSchlue = "pass:" + z.Pass + "|" + normName(m.Nachname) + "|" + normName(m.Vorname)
		}
		res.Zeilen = append(res.Zeilen, z)
	}

	// Vorschlag: je Schütze/Tag/Saison-Scheibe die letzte vollständige.
	beste := map[string]int{}
	for i, z := range res.Zeilen {
		if z.Importiert || z.ScheibeID == "" || !z.Komplett || z.Hinweis != "" {
			continue
		}
		if z.ShooterID != "" && tagBelegt[z.ShooterID+"|"+z.ScheibeID+"|"+z.Tag] {
			continue
		}
		k := z.shooterSchlue + "|" + z.ScheibeID + "|" + z.Tag
		if j, ok := beste[k]; !ok || z.letzter.After(res.Zeilen[j].letzter) {
			beste[k] = i
		}
	}
	for _, i := range beste {
		res.Zeilen[i].Vorschlag = true
	}

	sort.SliceStable(res.Zeilen, func(i, j int) bool {
		a, b := res.Zeilen[i], res.Zeilen[j]
		if a.Tag != b.Tag {
			return a.Tag < b.Tag
		}
		if na, nb := normName(a.Nachname+" "+a.Vorname), normName(b.Nachname+" "+b.Vorname); na != nb {
			return na < nb
		}
		return a.erster.Before(b.erster)
	})
	for d, n := range diszZahl {
		res.Disziplinen = append(res.Disziplinen, map[string]any{"name": d, "anzahl": n, "scheibe": diszZiel[d]})
	}
	sort.Slice(res.Disziplinen, func(i, j int) bool {
		return res.Disziplinen[i]["name"].(string) < res.Disziplinen[j]["name"].(string)
	})
	return res, nil
}

// ----------------------------------------------------------------------------
// Import
// ----------------------------------------------------------------------------

var meytonImportMu sync.Mutex // virtuelle Bahn: Importe nacheinander

type meytonErgebnis struct {
	MeytonID string `json:"meyton_id"`
	Name     string `json:"name"`
	Scheibe  string `json:"scheibe"`
	Tag      string `json:"tag"`
	Status   string `json:"status"` // ok | uebersprungen | fehler
	Text     string `json:"text"`
}

// meytonZeileImportieren übernimmt eine Meyton-Scheibe auf die Saison-
// Scheibe ziel (Teilnehmer anmelden, kaufen, Schüsse, Schießtag,
// Anwesenheit). Rückgabe: Hinweistext (z.B. Guthaben im Minus).
func (s *Store) meytonZeileImportieren(ctx context.Context, db *sql.DB, psID string, z MeytonZeile,
	ziel meytonZielScheibe, teilnahmeScheibe, actor string) (string, error) {

	var hinweise []string
	treffer, err := meytonTrefferLesen(ctx, db, mustInt64(z.MeytonID))
	if err != nil {
		return "", meytonFehler(err)
	}
	if len(treffer) == 0 {
		return "", errors.New("keine Treffer in Meyton")
	}

	// 1. Teilnehmer
	tid := z.TeilnehmerID
	if tid == "" {
		if err := s.pool.QueryRow(ctx, `SELECT id FROM ps_teilnehmer WHERE preisschiessen_id=$1 AND shooter_id=$2`,
			psID, z.ShooterID).Scan(&tid); errors.Is(err, pgx.ErrNoRows) {
			t, err := s.CreateTeilnehmer(ctx, psID, z.ShooterID)
			if err != nil {
				return "", fmt.Errorf("Anmeldung: %w", err)
			}
			tid = t.ID
			hinweise = append(hinweise, "als Teilnehmer angemeldet")
		} else if err != nil {
			return "", err
		}
	}

	// Kaufzeit: kurz vor dem ersten Schuss, auf dem Ziel-Tag
	tag, _ := time.ParseInLocation("2006-01-02", z.Tag, time.Local)
	e := z.erster
	kaufZeit := time.Date(tag.Year(), tag.Month(), tag.Day(), e.Hour(), e.Minute(), e.Second(), 0, time.Local).Add(-time.Minute)

	// 2. Scheibe: offene Einheit (z.B. aus der Einlage) oder Kauf ohne Prüfungen
	ksID, kaufID, err := s.meytonEinheit(ctx, tid, psID, ziel, kaufZeit)
	if err != nil {
		return "", err
	}
	rueckgabe := func() {
		if kaufID == "" {
			return // vorhandene Einheit bleibt einfach offen
		}
		if err := s.Ruckgabe(ctx, kaufID); err != nil {
			log.Printf("Meyton-Import: Rückgabe von Kauf %s fehlgeschlagen: %v", kaufID, err)
		}
	}

	// 3. Session mit allen Schüssen
	sessionID, err := s.AssignVirtualLane(ctx, ziel.disciplineID, "", z.ShooterID)
	if err != nil {
		rueckgabe()
		return "", err
	}
	fail := func(err error) (string, error) {
		s.abortOnFailure(ctx, sessionID)
		rueckgabe()
		return "", err
	}
	tx2, err := s.pool.Begin(ctx)
	if err != nil {
		return fail(err)
	}
	defer tx2.Rollback(ctx)
	for i, t := range treffer {
		var x, y, cd *float64
		ring, dec := t.Ring/10, float64(t.Ring01)/10
		if !t.keineLage() {
			xv, yv, cv := float64(t.X)/100, float64(t.Y)/100, float64(t.Teiler01)/10
			x, y, cd = &xv, &yv, &cv
		} else {
			ring, dec = 0, 0
		}
		serie := t.Serie
		if serie < 1 {
			serie = 1
		}
		if _, err := tx2.Exec(ctx, `
			INSERT INTO shots (session_id, shot_no, kind, status, position_no, series_no, fired_at,
			                   sensor_hits, entry_source, aggregate_count,
			                   x_mm, y_mm, ring, decimal_value, is_inner_ten, center_distance)
			VALUES ($1,$2,'match','valid',$3,$4,$5, 0,'meyton',1, $6,$7,$8,$9,$10,$11)`,
			sessionID, i+1, t.Stellung, serie, t.Zeit, x, y, ring, dec, t.Innenzehner, cd); err != nil {
			return fail(fmt.Errorf("Schuss %d: %w", i+1, err))
		}
	}
	listName := "Meyton"
	if z.Starterliste != "" {
		listName = "Meyton: " + z.Starterliste
	}
	if _, err := tx2.Exec(ctx, `
		UPDATE sessions SET status='finished', started_at=$2, finished_at=$3, list_name=$4 WHERE id=$1`,
		sessionID, z.erster, z.letzter, listName); err != nil {
		return fail(err)
	}
	if _, err := tx2.Exec(ctx, `UPDATE ps_kauf_scheiben SET session_id=$2, meyton_scheiben_id=$3 WHERE id=$1`,
		ksID, sessionID, mustInt64(z.MeytonID)); err != nil {
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" {
			return fail(errors.New("bereits importiert"))
		}
		return fail(err)
	}
	if _, err := tx2.Exec(ctx, `
		INSERT INTO audit_log (action, session_id, actor, details, ip)
		VALUES ('manual_score_entry', $1::uuid, $2::text,
		        jsonb_build_object('source','meyton','meyton_scheiben_id',$3::text,'starterliste',$4::text,'count',$5::int,
		                           'summe_neu',$7::jsonb), $6)`,
		sessionID, actor, z.MeytonID, z.Starterliste, len(treffer), auditIP(ctx),
		sessionErgebnis(ctx, tx2, sessionID)); err != nil {
		return fail(err)
	}
	if err := tx2.Commit(ctx); err != nil {
		return fail(err)
	}

	// 4. Schießtag: Tag des letzten Schusses gilt automatisch, sonst Korrektur
	if z.letzter.Format("2006-01-02") != z.Tag {
		tagStr := z.Tag
		if err := s.SetSchiesstagOverride(ctx, ksID, &tagStr, actor); err != nil {
			hinweise = append(hinweise, "Schießtag nicht gesetzt: "+err.Error())
		}
	}

	// 5. Anwesenheit (ohne Guthaben-Limit)
	if teilnahmeScheibe != "" {
		neu, err := s.meytonAnwesenheit(ctx, tid, teilnahmeScheibe, z.Tag, kaufZeit, actor)
		switch {
		case err != nil:
			hinweise = append(hinweise, "Anwesenheit nicht gesetzt: "+err.Error())
		case neu:
			hinweise = append(hinweise, "Anwesenheit gesetzt")
		}
	}
	return strings.Join(hinweise, " · "), nil
}

// meytonEinheit liefert die Scheiben-Einheit, auf die importiert wird:
// zuerst eine noch offene (unbeschossene) Einheit dieser Scheibe des
// Teilnehmers (z.B. aus seinem Einlage-Set), sonst ein Kauf der Scheibe zu
// ihrem Preis - OHNE die Kauf-Einschränkungen (Klasse, Verein, Set-
// Voraussetzung, Höchstmengen) und ohne Guthaben-Limit (Nutzervorgabe
// 2026-12-07). kaufID ist nur bei einem neuen Kauf gesetzt (Rückgabe bei
// Fehlern). Kaufzeit und Buchung tragen die Meyton-Zeit.
func (s *Store) meytonEinheit(ctx context.Context, tid, psID string, ziel meytonZielScheibe, kaufZeit time.Time) (ksID, kaufID string, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT ks.id FROM ps_kauf_scheiben ks
		JOIN ps_kaeufe k ON k.id = ks.kauf_id AND k.returned_at IS NULL
		WHERE k.teilnehmer_id = $1 AND ks.scheibe_id = $2 AND ks.session_id IS NULL
		ORDER BY k.purchased_at, ks.serial_no LIMIT 1`, tid, ziel.ID).Scan(&ksID)
	if err == nil {
		return ksID, "", nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", "", err
	}
	if kaufID, err = s.meytonKaufen(ctx, tid, psID, ziel.ID, kaufZeit); err != nil {
		return "", "", fmt.Errorf("Kauf: %w", err)
	}
	err = s.pool.QueryRow(ctx, `SELECT id FROM ps_kauf_scheiben WHERE kauf_id=$1 ORDER BY serial_no LIMIT 1`, kaufID).Scan(&ksID)
	return ksID, kaufID, err
}

// meytonKaufen kauft eine Scheibe ohne Prüfungen und ohne Limit; Kauf und
// Guthaben-Buchung tragen die Zeit kaufZeit.
func (s *Store) meytonKaufen(ctx context.Context, tid, psID, scheibeID string, kaufZeit time.Time) (string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	ids, _, err := s.purchaseItems(ctx, tx, tid, psID, []CartItem{{Typ: "scheibe", ScheibeID: scheibeID, ohnePruefung: true}})
	if err != nil {
		return "", err
	}
	if len(ids) != 1 {
		return "", errors.New("Kauf fehlgeschlagen")
	}
	if _, err := tx.Exec(ctx, `UPDATE ps_kaeufe SET purchased_at=$2 WHERE id=$1`, ids[0], kaufZeit); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE ps_kauf_scheiben SET created_at=$2 WHERE kauf_id=$1`, ids[0], kaufZeit); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE ps_guthaben_buchungen SET created_at=$2 WHERE kauf_id=$1`, ids[0], kaufZeit); err != nil {
		return "", err
	}
	return ids[0], tx.Commit(ctx)
}

// meytonAnwesenheit trägt die Anwesenheit des Tages ein (Teilnahme-Scheibe
// kaufen ohne Limit, abschließen, Schießtag setzen), falls noch keine da ist.
func (s *Store) meytonAnwesenheit(ctx context.Context, tid, scheibeID, tag string, kaufZeit time.Time, actor string) (bool, error) {
	var da bool
	if err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (
		  SELECT 1 FROM ps_kauf_scheiben ks
		  JOIN ps_kaeufe k ON k.id = ks.kauf_id AND k.returned_at IS NULL
		  JOIN sessions se ON se.id = ks.session_id
		  WHERE k.teilnehmer_id = $1 AND ks.scheibe_id = $2
		    AND COALESCE(ks.schiesstag_override, se.finished_at::date) = $3::date)`,
		tid, scheibeID, tag).Scan(&da); err != nil || da {
		return false, err
	}
	var psID string
	if err := s.pool.QueryRow(ctx, `SELECT preisschiessen_id FROM ps_teilnehmer WHERE id=$1`, tid).Scan(&psID); err != nil {
		return false, err
	}
	kaufID, err := s.meytonKaufen(ctx, tid, psID, scheibeID, kaufZeit)
	if err != nil {
		return false, err
	}
	var ksID, discID string
	var shots int
	if err := s.pool.QueryRow(ctx, `
		SELECT ks.id, d.id, d.match_shot_count FROM ps_kauf_scheiben ks
		JOIN ps_scheiben sc ON sc.id = ks.scheibe_id JOIN disciplines d ON d.id = sc.discipline_id
		WHERE ks.kauf_id = $1 LIMIT 1`, kaufID).Scan(&ksID, &discID, &shots); err != nil {
		_ = s.Ruckgabe(ctx, kaufID)
		return false, err
	}
	if err := s.finishTeilnahmeUnit(ctx, ksID, discID, tid, shots); err != nil {
		_ = s.Ruckgabe(ctx, kaufID)
		return false, err
	}
	// Zeit der Anwesenheit = erster Schuss des Abends (statt Importzeit)
	if _, err := s.pool.Exec(ctx, `
		UPDATE sessions SET started_at = $2, finished_at = $2
		WHERE id = (SELECT session_id FROM ps_kauf_scheiben WHERE id = $1)`,
		ksID, kaufZeit.Add(time.Minute)); err != nil {
		return false, err
	}
	return true, s.SetSchiesstagOverride(ctx, ksID, &tag, actor)
}

func mustInt64(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

// ----------------------------------------------------------------------------
// HTTP
// ----------------------------------------------------------------------------

func (a *APIServer) meytonVerbinden(ctx context.Context) (*sql.DB, error) {
	c, err := a.store.loadMeytonConfig(ctx)
	if err != nil {
		return nil, err
	}
	return openMeyton(c)
}

// GET /api/meyton/einstellungen
func (a *APIServer) getMeytonEinstellungen(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireTile(w, r, "preisschiessen"); err != nil {
		return nil, err
	}
	c, err := a.store.loadMeytonConfig(r.Context())
	c.Password = ""
	return c, err
}

// PUT /api/meyton/einstellungen {host, port, user, password, db}
func (a *APIServer) putMeytonEinstellungen(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	c, err := decodeBody[meytonConfig](r)
	if err != nil {
		return nil, errBadRequest("ungültiger Body")
	}
	if err := a.store.saveMeytonConfig(r.Context(), c); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

// GET /api/meyton/starterlisten – Starterlisten mit Anzahl und letztem Schuss
func (a *APIServer) getMeytonStarterlisten(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireTile(w, r, "preisschiessen"); err != nil {
		return nil, err
	}
	db, err := a.meytonVerbinden(r.Context())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.QueryContext(r.Context(), `
		SELECT Starterliste, COUNT(*), MAX(Zeitstempel) FROM Scheiben
		GROUP BY Starterliste ORDER BY MAX(Zeitstempel) DESC`)
	if err != nil {
		return nil, meytonFehler(err)
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var name string
		var n int
		var letzte sql.NullTime
		if err := rows.Scan(&name, &n, &letzte); err != nil {
			return nil, meytonFehler(err)
		}
		e := map[string]any{"name": name, "anzahl": n}
		if letzte.Valid {
			e["letzte"] = letzte.Time.Format("2006-01-02")
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (a *APIServer) meytonSaison(w http.ResponseWriter, r *http.Request) (Preisschiessen, error) {
	if _, err := a.requireTile(w, r, "preisschiessen"); err != nil {
		return Preisschiessen{}, err
	}
	return a.store.GetPreisschiessen(r.Context(), r.PathValue("id"))
}

// POST /api/preisschiessen/{id}/meyton/vorschau  (meytonParams)
func (a *APIServer) postMeytonVorschau(w http.ResponseWriter, r *http.Request) (any, error) {
	ps, err := a.meytonSaison(w, r)
	if err != nil {
		return nil, err
	}
	p, err := decodeBody[meytonParams](r)
	if err != nil {
		return nil, errBadRequest("ungültiger Body")
	}
	db, err := a.meytonVerbinden(r.Context())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return a.store.meytonVorschau(r.Context(), db, ps.ID, p)
}

// POST /api/preisschiessen/{id}/meyton/import
// {…meytonParams, auto: bool, auswahl: [{meyton_id, scheibe_id}]}
func (a *APIServer) postMeytonImport(w http.ResponseWriter, r *http.Request) (any, error) {
	ps, err := a.meytonSaison(w, r)
	if err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		meytonParams
		Auto    bool `json:"auto"`
		Auswahl []struct {
			MeytonID  string `json:"meyton_id"`
			ScheibeID string `json:"scheibe_id"`
		} `json:"auswahl"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungültiger Body")
	}
	ctx := withAuditQuelle(r.Context(), "meyton")
	actor := psManualActor(a, w, r)
	db, err := a.meytonVerbinden(ctx)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	meytonImportMu.Lock()
	defer meytonImportMu.Unlock()

	v, err := a.store.meytonVorschau(ctx, db, ps.ID, body.meytonParams)
	if err != nil {
		return nil, err
	}
	ziele := map[string]meytonZielScheibe{}
	for _, z := range v.Scheiben {
		ziele[z.ID] = z
	}
	teilnahme := ""
	if tsc, err := a.store.listTeilnahmeScheiben(ctx, ps.ID); err == nil && len(tsc) > 0 {
		teilnahme = tsc[0].ID
	}

	type auftrag struct {
		z       MeytonZeile
		scheibe string
	}
	var auftraege []auftrag
	if body.Auto {
		for _, z := range v.Zeilen {
			if z.Vorschlag {
				auftraege = append(auftraege, auftrag{z, z.ScheibeID})
			}
		}
	} else {
		perID := map[string]MeytonZeile{}
		for _, z := range v.Zeilen {
			perID[z.MeytonID] = z
		}
		for _, sel := range body.Auswahl {
			z, ok := perID[sel.MeytonID]
			if !ok {
				auftraege = append(auftraege, auftrag{MeytonZeile{MeytonID: sel.MeytonID}, ""})
				continue
			}
			sc := sel.ScheibeID
			if sc == "" {
				sc = z.ScheibeID
			}
			auftraege = append(auftraege, auftrag{z, sc})
		}
	}

	out := []meytonErgebnis{}
	zaehler := map[string]int{}
	for _, au := range auftraege {
		z := au.z
		e := meytonErgebnis{MeytonID: z.MeytonID, Name: strings.TrimSpace(z.Nachname + ", " + z.Vorname),
			Tag: z.Tag, Status: "uebersprungen"}
		ziel, okZiel := ziele[au.scheibe]
		if okZiel {
			e.Scheibe = ziel.Name
		}
		switch {
		case z.Disziplin == "" && z.Nachname == "":
			e.Text = "nicht mehr in der Auswahl (Filter geändert?)"
		case z.Importiert:
			e.Text = "bereits importiert"
		case !okZiel:
			e.Text = "keine Saison-Scheibe zugeordnet"
		case z.ShooterID == "":
			e.Text = "Schütze nicht in der Datenbank"
			if z.Hinweis != "" {
				e.Text = z.Hinweis
			}
		default:
			z.disciplineID = ziel.disciplineID
			hinweis, err := a.store.meytonZeileImportieren(ctx, db, ps.ID, z, ziel, teilnahme, actor)
			if err != nil {
				e.Status, e.Text = "fehler", err.Error()
			} else {
				e.Status, e.Text = "ok", hinweis
			}
		}
		zaehler[e.Status]++
		out = append(out, e)
	}
	return map[string]any{"ergebnisse": out, "ok": zaehler["ok"], "uebersprungen": zaehler["uebersprungen"],
		"fehler": zaehler["fehler"]}, nil
}

// PUT /api/preisschiessen/{id}/meyton/starterliste {starterliste} – Standard merken
func (a *APIServer) putMeytonStarterliste(w http.ResponseWriter, r *http.Request) (any, error) {
	ps, err := a.meytonSaison(w, r)
	if err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		Starterliste string `json:"starterliste"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungültiger Body")
	}
	if _, err := a.store.pool.Exec(r.Context(), `UPDATE preisschiessen SET meyton_starterliste=$2 WHERE id=$1`,
		ps.ID, strings.TrimSpace(body.Starterliste)); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}
