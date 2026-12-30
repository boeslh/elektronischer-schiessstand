// ============================================================================
// meisterschaft.go – Meisterschaften (Kachel "Meisterschaften").
//
// Meisterschaften auf Vereins-, Gau-, Bezirks-, Landes- oder Bundesebene
// laufen gleich ab: Durchgaenge je Disziplin/Klasse mit Staenden werden
// geplant (Import aus dem Planungsprogramm, ms_import.go), vor dem Durchgang
// angepasst (Stand, Durchgang, Mannschaft) und dann per "Staende belegen" auf
// die Stand-PCs gebracht. Ergebnislisten (Einzel je Disziplin+Klasse,
// Mannschaft je Disziplin+Mannschaftsklasse), PDF und XML: ms_ergebnis.go,
// Urkunden: ms_urkunde.go.
//
// Datenmodell (migrations/111): events.type='meister' + ms_settings,
// ms_disziplinen, ms_durchgaenge; Starts in starters (Schuetze, Disziplin,
// Klasse, Mannschaftsklasse, Verein, Startnummer, Durchgang, Stand),
// Mannschaften in teams (ms_disziplin_id, class_id, team_no), Mitglieder
// ueber starters.team_id. Sessions verweisen per starter_id auf den Start -
// ein Schuetze kann mehrere Disziplinen schiessen.
// ============================================================================
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// ── Typen ────────────────────────────────────────────────────────────────

type Meisterschaft struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	StartsOn          string `json:"starts_on"`
	EndsOn            string `json:"ends_on"`
	Location          string `json:"location"`
	Notes             string `json:"notes"`
	Status            string `json:"status"`
	Active            bool   `json:"active"`
	Ebene             string `json:"ebene"`
	Sportjahr         string `json:"sportjahr"`
	Veranstalter      string `json:"veranstalter"`
	TeamSize          int    `json:"team_size"`
	UrkundeOrt        string `json:"urkunde_ort"`
	UrkundeDatum      string `json:"urkunde_datum"`
	UrkundeName       string `json:"urkunde_name"`
	UrkundePlaetze    int    `json:"urkunde_plaetze"`
	VorlageEinzel     string `json:"vorlage_einzel"`
	VorlageMannschaft string `json:"vorlage_mannschaft"`
	StarterCount      int    `json:"starter_count"`
	DurchgangCount    int    `json:"durchgang_count"`
}

type MSDisziplin struct {
	ID             string `json:"id"`
	ExtNo          string `json:"ext_no"`
	Name           string `json:"name"`
	DisciplineID   string `json:"discipline_id"`
	DisciplineName string `json:"discipline_name"`
	DecimalScoring bool   `json:"decimal_scoring"`
	ExportName     string `json:"export_name"`
	ExportID       string `json:"export_id"`
	StarterCount   int    `json:"starter_count"`
	MatchShots     int    `json:"match_shots"`
	PerSeries      int    `json:"shots_per_series"`
	// TeamSize: Schuetzen je Mannschaft in dieser Disziplin (0 = Groesse der
	// Meisterschaft, migrations/116); TeamSizeEff = wirksame Groesse
	TeamSize    int `json:"team_size"`
	TeamSizeEff int `json:"team_size_eff"`
}

type MSDurchgang struct {
	ID       string `json:"id"`
	Nr       int    `json:"nr"`
	StartsAt string `json:"starts_at"` // RFC3339 oder leer
	Ort      string `json:"ort"`
	Lokal    bool   `json:"lokal"`
	Notes    string `json:"notes"`
}

// MSStarter: ein Start (Schuetze in einer Disziplin) mit Planung und
// aktuellem Stand des Ergebnisses.
type MSStarter struct {
	ID            string  `json:"id"`
	ShooterID     string  `json:"shooter_id"`
	LastName      string  `json:"last_name"`
	FirstName     string  `json:"first_name"`
	PassNo        string  `json:"pass_no"`
	Gender        string  `json:"gender"`
	BirthDate     string  `json:"birth_date"`
	ClubID        string  `json:"club_id"`
	ClubName      string  `json:"club_name"`
	ClubNo        string  `json:"club_no"`
	ClassID       string  `json:"class_id"`
	ClassCode     string  `json:"class_code"`
	ClassName     string  `json:"class_name"`
	TeamClassID   string  `json:"team_class_id"`
	TeamClassName string  `json:"team_class_name"`
	MSDisziplinID string  `json:"ms_disziplin_id"`
	DisziplinName string  `json:"disziplin_name"`
	DisciplineID  string  `json:"discipline_id"`
	StartNo       string  `json:"start_no"`
	DurchgangID   string  `json:"durchgang_id"`
	LaneNo        int     `json:"lane_no"`
	TeamID        string  `json:"team_id"`
	TeamName      string  `json:"team_name"`
	SessionID     string  `json:"session_id"`
	SessionStatus string  `json:"session_status"`
	ShotCount     int     `json:"shot_count"`
	MatchShots    int     `json:"match_shots"`
	PerSeries     int     `json:"shots_per_series"`
	TotalRings    int     `json:"total_rings"`
	TotalDecimal  float64 `json:"total_decimal"`
	Decimal       bool    `json:"decimal"`
	ActiveLane    int     `json:"active_lane"` // Stand einer laufenden Session (0 = keine)
	AK            string  `json:"ak"`          // '' | ak | mitarbeiter (migrations/113)
}

type MSMannschaft struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	TeamNo        int      `json:"team_no"`
	ClubID        string   `json:"club_id"`
	ClubName      string   `json:"club_name"`
	ClassID       string   `json:"class_id"`
	ClassName     string   `json:"class_name"`
	MSDisziplinID string   `json:"ms_disziplin_id"`
	DisziplinName string   `json:"disziplin_name"`
	Members       []string `json:"members"` // Starter-IDs
}

var msEbenen = map[string]string{"verein": "Vereinsmeisterschaft", "gau": "Gaumeisterschaft",
	"bezirk": "Bezirksmeisterschaft", "land": "Landesmeisterschaft", "bund": "Bundesmeisterschaft"}

// ── Meisterschaft ────────────────────────────────────────────────────────

const msSelect = `
	SELECT e.id::text, e.name, COALESCE(e.starts_on::text,''), COALESCE(e.ends_on::text,''),
	       COALESCE(e.location,''), COALESCE(e.notes,''), e.status::text, COALESCE(e.active, TRUE),
	       COALESCE(m.ebene,'gau'), COALESCE(m.sportjahr,''), COALESCE(m.veranstalter,''),
	       COALESCE(m.team_size,3), COALESCE(m.urkunde_ort,''), COALESCE(m.urkunde_datum::text,''),
	       COALESCE(m.urkunde_name,''), COALESCE(m.urkunde_plaetze,3),
	       COALESCE(m.vorlage_einzel::text,''), COALESCE(m.vorlage_mannschaft::text,''),
	       (SELECT COUNT(*) FROM starters st WHERE st.event_id = e.id),
	       (SELECT COUNT(*) FROM ms_durchgaenge d WHERE d.event_id = e.id)
	FROM events e LEFT JOIN ms_settings m ON m.event_id = e.id
	WHERE e.type = 'meister'`

func scanMS(row pgx.Row) (Meisterschaft, error) {
	var m Meisterschaft
	err := row.Scan(&m.ID, &m.Name, &m.StartsOn, &m.EndsOn, &m.Location, &m.Notes, &m.Status, &m.Active,
		&m.Ebene, &m.Sportjahr, &m.Veranstalter, &m.TeamSize, &m.UrkundeOrt, &m.UrkundeDatum,
		&m.UrkundeName, &m.UrkundePlaetze, &m.VorlageEinzel, &m.VorlageMannschaft,
		&m.StarterCount, &m.DurchgangCount)
	return m, err
}

func (s *Store) ListMeisterschaften(ctx context.Context, includeArchived bool) ([]Meisterschaft, error) {
	q := msSelect
	if !includeArchived {
		q += ` AND e.status <> 'archived'`
	}
	rows, err := s.pool.Query(ctx, q+` ORDER BY e.starts_on DESC NULLS LAST, e.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Meisterschaft{}
	for rows.Next() {
		m, err := scanMS(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) GetMeisterschaft(ctx context.Context, id string) (Meisterschaft, error) {
	m, err := scanMS(s.pool.QueryRow(ctx, msSelect+` AND e.id = $1::uuid`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return m, &httpError{code: http.StatusNotFound, msg: "Meisterschaft nicht gefunden"}
	}
	return m, err
}

func nullDate(s string) any {
	if t, err := time.Parse("2006-01-02", strings.TrimSpace(s)); err == nil {
		return t
	}
	return nil
}

// SaveMeisterschaft: anlegen (ID leer) oder aendern.
func (s *Store) SaveMeisterschaft(ctx context.Context, m Meisterschaft) (string, error) {
	if strings.TrimSpace(m.Name) == "" {
		return "", errBadRequest("Name fehlt")
	}
	if _, ok := msEbenen[m.Ebene]; !ok {
		m.Ebene = "gau"
	}
	if m.TeamSize <= 0 {
		m.TeamSize = 3
	}
	if m.UrkundePlaetze <= 0 {
		m.UrkundePlaetze = 3
	}
	if m.Status == "" {
		m.Status = "planned"
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	id := m.ID
	if id == "" {
		err = tx.QueryRow(ctx, `
			INSERT INTO events (name, type, starts_on, ends_on, location, notes, active, time_mode, switch_mode)
			VALUES ($1, 'meister', $2, $3, NULLIF($4,''), NULLIF($5,''), TRUE,
			        COALESCE((SELECT default_time_mode FROM app_settings WHERE id=1), 'soft'),
			        COALESCE((SELECT default_switch_mode FROM app_settings WHERE id=1), 'individuell'))
			RETURNING id::text`, m.Name, nullDate(m.StartsOn), nullDate(m.EndsOn), m.Location, m.Notes).Scan(&id)
	} else {
		var tag interface{ RowsAffected() int64 }
		tag, err = tx.Exec(ctx, `
			UPDATE events SET name=$2, starts_on=$3, ends_on=$4, location=NULLIF($5,''), notes=NULLIF($6,''),
			       status=$7::event_status, active=$8, updated_at=now()
			WHERE id=$1::uuid AND type='meister'`,
			id, m.Name, nullDate(m.StartsOn), nullDate(m.EndsOn), m.Location, m.Notes, m.Status, m.Active)
		if err == nil && tag.RowsAffected() == 0 {
			return "", &httpError{code: http.StatusNotFound, msg: "Meisterschaft nicht gefunden"}
		}
	}
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO ms_settings (event_id, ebene, sportjahr, veranstalter, team_size, urkunde_ort, urkunde_datum,
		                         urkunde_name, urkunde_plaetze, vorlage_einzel, vorlage_mannschaft)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9, NULLIF($10,'')::uuid, NULLIF($11,'')::uuid)
		ON CONFLICT (event_id) DO UPDATE SET ebene=EXCLUDED.ebene, sportjahr=EXCLUDED.sportjahr,
		       veranstalter=EXCLUDED.veranstalter, team_size=EXCLUDED.team_size, urkunde_ort=EXCLUDED.urkunde_ort,
		       urkunde_datum=EXCLUDED.urkunde_datum, urkunde_name=EXCLUDED.urkunde_name,
		       urkunde_plaetze=EXCLUDED.urkunde_plaetze, vorlage_einzel=EXCLUDED.vorlage_einzel,
		       vorlage_mannschaft=EXCLUDED.vorlage_mannschaft`,
		id, m.Ebene, m.Sportjahr, m.Veranstalter, m.TeamSize, m.UrkundeOrt, nullDate(m.UrkundeDatum),
		m.UrkundeName, m.UrkundePlaetze, m.VorlageEinzel, m.VorlageMannschaft); err != nil {
		return "", err
	}
	return id, tx.Commit(ctx)
}

// DeleteMeisterschaft: nur ohne geschossene Ergebnisse (sonst archivieren).
func (s *Store) DeleteMeisterschaft(ctx context.Context, id string) error {
	var shots int
	if err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM shots sh JOIN sessions se ON se.id = sh.session_id
		WHERE se.event_id = $1::uuid`, id).Scan(&shots); err != nil {
		return err
	}
	if shots > 0 {
		return errBadRequest("Es liegen bereits Ergebnisse vor – Meisterschaft stattdessen archivieren")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, q := range []string{
		`DELETE FROM sessions WHERE event_id = $1::uuid`,
		`DELETE FROM starters WHERE event_id = $1::uuid`,
		`DELETE FROM teams WHERE event_id = $1::uuid`,
		`DELETE FROM events WHERE id = $1::uuid AND type = 'meister'`,
	} {
		if _, err := tx.Exec(ctx, q, id); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ── Disziplinen ──────────────────────────────────────────────────────────

func (s *Store) ListMSDisziplinen(ctx context.Context, eventID string) ([]MSDisziplin, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT md.id::text, md.ext_no, md.name, md.discipline_id::text, d.name, d.decimal_scoring,
		       md.export_name, md.export_id,
		       (SELECT COUNT(*) FROM starters st WHERE st.ms_disziplin_id = md.id),
		       d.match_shot_count, COALESCE(d.shots_per_series,10),
		       COALESCE(md.team_size, 0),
		       COALESCE(md.team_size, (SELECT team_size FROM ms_settings WHERE event_id = md.event_id), 3)
		FROM ms_disziplinen md JOIN disciplines d ON d.id = md.discipline_id
		WHERE md.event_id = $1::uuid ORDER BY md.ext_no, md.name`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MSDisziplin{}
	for rows.Next() {
		var d MSDisziplin
		if err := rows.Scan(&d.ID, &d.ExtNo, &d.Name, &d.DisciplineID, &d.DisciplineName, &d.DecimalScoring,
			&d.ExportName, &d.ExportID, &d.StarterCount, &d.MatchShots, &d.PerSeries,
			&d.TeamSize, &d.TeamSizeEff); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) SaveMSDisziplin(ctx context.Context, eventID string, d MSDisziplin) (string, error) {
	if strings.TrimSpace(d.Name) == "" || d.DisciplineID == "" {
		return "", errBadRequest("Name und Disziplin erforderlich")
	}
	if strings.TrimSpace(d.ExtNo) == "" {
		d.ExtNo = d.Name
	}
	if d.TeamSize < 0 || d.TeamSize > 10 {
		return "", errBadRequest("Mannschaftsgröße 1 bis 10 (leer = wie die Meisterschaft)")
	}
	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO ms_disziplinen (id, event_id, ext_no, name, discipline_id, export_name, export_id, team_size)
		VALUES (COALESCE(NULLIF($1,'')::uuid, gen_random_uuid()), $2::uuid, $3, $4, $5::uuid, $6, $7, NULLIF($8,0))
		ON CONFLICT (id) DO UPDATE SET ext_no=EXCLUDED.ext_no, name=EXCLUDED.name,
		       discipline_id=EXCLUDED.discipline_id, export_name=EXCLUDED.export_name, export_id=EXCLUDED.export_id,
		       team_size=EXCLUDED.team_size
		RETURNING id::text`, d.ID, eventID, strings.TrimSpace(d.ExtNo), strings.TrimSpace(d.Name),
		d.DisciplineID, d.ExportName, d.ExportID, d.TeamSize).Scan(&id)
	if err != nil {
		if strings.Contains(err.Error(), "ms_disziplinen_event_id_ext_no_key") {
			return "", errBadRequest("Disziplin-Nummer ist schon vergeben")
		}
		return "", err
	}
	// Disziplin der Starts mitziehen (noch ohne Ergebnis)
	_, err = s.pool.Exec(ctx, `UPDATE starters SET discipline_id = $2::uuid WHERE ms_disziplin_id = $1::uuid`, id, d.DisciplineID)
	return id, err
}

// ── Durchgaenge ──────────────────────────────────────────────────────────

func (s *Store) ListMSDurchgaenge(ctx context.Context, eventID string) ([]MSDurchgang, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, nr, starts_at, ort, lokal, notes FROM ms_durchgaenge
		WHERE event_id = $1::uuid ORDER BY starts_at NULLS LAST, nr, ort`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MSDurchgang{}
	for rows.Next() {
		var d MSDurchgang
		var at *time.Time
		if err := rows.Scan(&d.ID, &d.Nr, &at, &d.Ort, &d.Lokal, &d.Notes); err != nil {
			return nil, err
		}
		if at != nil {
			d.StartsAt = at.In(time.Local).Format(time.RFC3339)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func parseMSTime(s string) any {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	for _, f := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(f, s, time.Local); err == nil {
			return t
		}
	}
	return nil
}

func (s *Store) SaveMSDurchgang(ctx context.Context, eventID string, d MSDurchgang) (string, error) {
	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO ms_durchgaenge (id, event_id, nr, starts_at, ort, lokal, notes)
		VALUES (COALESCE(NULLIF($1,'')::uuid, gen_random_uuid()), $2::uuid, $3, $4, $5, $6, $7)
		ON CONFLICT (id) DO UPDATE SET nr=EXCLUDED.nr, starts_at=EXCLUDED.starts_at, ort=EXCLUDED.ort,
		       lokal=EXCLUDED.lokal, notes=EXCLUDED.notes
		RETURNING id::text`, d.ID, eventID, d.Nr, parseMSTime(d.StartsAt), d.Ort, d.Lokal, d.Notes).Scan(&id)
	if err != nil {
		return "", err
	}
	_, err = s.pool.Exec(ctx, `UPDATE starters SET start_time = (SELECT starts_at FROM ms_durchgaenge WHERE id=$1::uuid)
		WHERE durchgang_id = $1::uuid`, id)
	return id, err
}

// ── Starter ──────────────────────────────────────────────────────────────

func (s *Store) ListMSStarter(ctx context.Context, eventID string) ([]MSStarter, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT st.id::text, sh.id::text, sh.last_name, sh.first_name, COALESCE(sh.pass_no,''),
		       COALESCE(sh.gender::text,''), COALESCE(sh.birth_date::text,''),
		       COALESCE(c.id::text,''), COALESCE(c.name,''), COALESCE(c.external_no,''),
		       COALESCE(cl.id::text,''), COALESCE(cl.code,''), COALESCE(cl.name,''),
		       COALESCE(tc.id::text,''), COALESCE(tc.name,''),
		       COALESCE(md.id::text,''), COALESCE(md.name, d.name), st.discipline_id::text,
		       COALESCE(st.start_no,''), COALESCE(st.durchgang_id::text,''), COALESCE(st.lane_no,0),
		       COALESCE(t.id::text,''), COALESCE(t.name,''),
		       COALESCE(best.session_id,''), COALESCE(best.status,''), COALESCE(best.shot_count,0),
		       d.match_shot_count, COALESCE(d.shots_per_series,10), COALESCE(best.total_rings,0), COALESCE(best.total_decimal,0)::float8,
		       d.decimal_scoring, COALESCE(best.active_lane,0), COALESCE(st.ak,'')
		FROM starters st
		JOIN shooters sh ON sh.id = st.shooter_id
		JOIN disciplines d ON d.id = st.discipline_id
		LEFT JOIN clubs c ON c.id = COALESCE(st.club_id, sh.club_id)
		LEFT JOIN shooter_classes cl ON cl.id = st.class_id
		LEFT JOIN shooter_classes tc ON tc.id = st.team_class_id
		LEFT JOIN ms_disziplinen md ON md.id = st.ms_disziplin_id
		LEFT JOIN teams t ON t.id = st.team_id
		LEFT JOIN LATERAL (
			SELECT se.id::text AS session_id, se.status::text AS status,
			       COALESCE(v.shot_count,0) AS shot_count, COALESCE(v.total_rings,0) AS total_rings,
			       COALESCE(v.total_decimal,0) AS total_decimal,
			       CASE WHEN se.status IN ('assigned','sighting','match','paused') THEN l.lane_no END AS active_lane
			FROM sessions se JOIN lanes l ON l.id = se.lane_id
			LEFT JOIN v_session_results v ON v.session_id = se.id
			WHERE se.starter_id = st.id AND se.status::text <> 'aborted'
			ORDER BY (se.status IN ('assigned','sighting','match','paused')) DESC,
			         COALESCE(v.shot_count,0) DESC, se.started_at DESC NULLS LAST
			LIMIT 1
		) best ON TRUE
		WHERE st.event_id = $1::uuid
		ORDER BY COALESCE(md.ext_no,''), COALESCE(cl.code,''), sh.last_name, sh.first_name`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MSStarter{}
	for rows.Next() {
		var x MSStarter
		if err := rows.Scan(&x.ID, &x.ShooterID, &x.LastName, &x.FirstName, &x.PassNo, &x.Gender, &x.BirthDate,
			&x.ClubID, &x.ClubName, &x.ClubNo, &x.ClassID, &x.ClassCode, &x.ClassName,
			&x.TeamClassID, &x.TeamClassName, &x.MSDisziplinID, &x.DisziplinName, &x.DisciplineID,
			&x.StartNo, &x.DurchgangID, &x.LaneNo, &x.TeamID, &x.TeamName,
			&x.SessionID, &x.SessionStatus, &x.ShotCount, &x.MatchShots, &x.PerSeries, &x.TotalRings, &x.TotalDecimal,
			&x.Decimal, &x.ActiveLane, &x.AK); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

type msStarterInput struct {
	ShooterID     string `json:"shooter_id"`
	MSDisziplinID string `json:"ms_disziplin_id"`
	ClassID       string `json:"class_id"`
	TeamClassID   string `json:"team_class_id"`
	ClubID        string `json:"club_id"`
	StartNo       string `json:"start_no"`
	DurchgangID   string `json:"durchgang_id"`
	LaneNo        int    `json:"lane_no"`
	AK            string `json:"ak"`
}

// SaveMSStarter: Start anlegen (id leer) oder Planung aendern.
func (s *Store) SaveMSStarter(ctx context.Context, eventID, id string, in msStarterInput) (string, error) {
	if in.MSDisziplinID == "" {
		return "", errBadRequest("Disziplin fehlt")
	}
	var discID string
	if err := s.pool.QueryRow(ctx, `SELECT discipline_id::text FROM ms_disziplinen WHERE id=$1::uuid AND event_id=$2::uuid`,
		in.MSDisziplinID, eventID).Scan(&discID); err != nil {
		return "", errBadRequest("Disziplin gehört nicht zur Meisterschaft")
	}
	if in.LaneNo < 0 || in.LaneNo > 999 {
		return "", errBadRequest("ungültiger Stand")
	}
	if in.AK != "" && in.AK != "ak" && in.AK != "mitarbeiter" {
		return "", errBadRequest("ungültige AK-Angabe")
	}
	args := []any{eventID, in.ShooterID, discID, in.ClassID, in.TeamClassID, in.ClubID, in.StartNo,
		in.DurchgangID, in.LaneNo, in.MSDisziplinID, in.AK}
	if id == "" {
		if in.ShooterID == "" {
			return "", errBadRequest("Schütze fehlt")
		}
		err := s.pool.QueryRow(ctx, `
			INSERT INTO starters (event_id, shooter_id, discipline_id, class_id, team_class_id, club_id, start_no,
			                      durchgang_id, lane_no, ms_disziplin_id, ak, start_time)
			VALUES ($1::uuid, $2::uuid, $3::uuid, NULLIF($4,'')::uuid, NULLIF($5,'')::uuid,
			        COALESCE(NULLIF($6,'')::uuid, (SELECT club_id FROM shooters WHERE id=$2::uuid)), NULLIF($7,''),
			        NULLIF($8,'')::uuid, NULLIF($9,0), $10::uuid, NULLIF($11,''),
			        (SELECT starts_at FROM ms_durchgaenge WHERE id = NULLIF($8,'')::uuid))
			RETURNING id::text`, args...).Scan(&id)
		if err != nil && strings.Contains(err.Error(), "starters_event_id_shooter_id_discipline_id_start_time_key") {
			return "", errBadRequest("Der Schütze ist in dieser Disziplin und diesem Durchgang schon gemeldet")
		}
		return id, err
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE starters SET discipline_id=$3::uuid, class_id=NULLIF($4,'')::uuid, team_class_id=NULLIF($5,'')::uuid,
		       club_id=COALESCE(NULLIF($6,'')::uuid, club_id), start_no=NULLIF($7,''),
		       durchgang_id=NULLIF($8,'')::uuid, lane_no=NULLIF($9,0), ms_disziplin_id=$10::uuid,
		       ak=NULLIF($11,''),
		       -- AK (ohne Mitarbeiter) zaehlt nicht fuer Mannschaften
		       team_id=CASE WHEN $11 = 'ak' THEN NULL ELSE team_id END,
		       start_time=(SELECT starts_at FROM ms_durchgaenge WHERE id = NULLIF($8,'')::uuid)
		WHERE event_id=$1::uuid AND id=$12::uuid AND $2::text IS NOT NULL`, append(args, id)...)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() == 0 {
		return "", &httpError{code: http.StatusNotFound, msg: "Start nicht gefunden"}
	}
	return id, nil
}

func (s *Store) DeleteMSStarter(ctx context.Context, eventID, id string) error {
	var n int
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM sessions se JOIN shots sh ON sh.session_id = se.id
		WHERE se.starter_id = $1::uuid`, id).Scan(&n)
	if n > 0 {
		return errBadRequest("Der Start hat bereits ein Ergebnis und kann nicht gelöscht werden")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE starter_id = $1::uuid`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM starters WHERE id = $1::uuid AND event_id = $2::uuid`, id, eventID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ── Mannschaften ─────────────────────────────────────────────────────────

func (s *Store) ListMSMannschaften(ctx context.Context, eventID string) ([]MSMannschaft, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT t.id::text, t.name, COALESCE(t.team_no,0), COALESCE(t.club_id::text,''), COALESCE(c.name,''),
		       COALESCE(t.class_id::text,''), COALESCE(cl.name,''), COALESCE(t.ms_disziplin_id::text,''),
		       COALESCE(md.name,''),
		       COALESCE(ARRAY(SELECT st.id::text FROM starters st JOIN shooters sh ON sh.id = st.shooter_id
		                      WHERE st.team_id = t.id ORDER BY sh.last_name, sh.first_name), '{}')
		FROM teams t
		LEFT JOIN clubs c ON c.id = t.club_id
		LEFT JOIN shooter_classes cl ON cl.id = t.class_id
		LEFT JOIN ms_disziplinen md ON md.id = t.ms_disziplin_id
		WHERE t.event_id = $1::uuid
		ORDER BY COALESCE(md.ext_no,''), COALESCE(cl.code,''), t.name`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MSMannschaft{}
	for rows.Next() {
		var m MSMannschaft
		if err := rows.Scan(&m.ID, &m.Name, &m.TeamNo, &m.ClubID, &m.ClubName, &m.ClassID, &m.ClassName,
			&m.MSDisziplinID, &m.DisziplinName, &m.Members); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// SaveMSMannschaft: Mannschaft anlegen/aendern samt Mitgliedern (Starts
// derselben Disziplin).
func (s *Store) SaveMSMannschaft(ctx context.Context, eventID string, m MSMannschaft) (string, error) {
	if m.MSDisziplinID == "" {
		return "", errBadRequest("Disziplin fehlt")
	}
	teamSize := s.msTeamSizeFor(ctx, s.pool, eventID, m.MSDisziplinID)
	if len(m.Members) > teamSize {
		return "", errBadRequest(fmt.Sprintf("Eine Mannschaft hat höchstens %d Schützen", teamSize))
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if strings.TrimSpace(m.Name) == "" {
		_ = tx.QueryRow(ctx, `SELECT COALESCE(name,'') FROM clubs WHERE id = NULLIF($1,'')::uuid`, m.ClubID).Scan(&m.Name)
		if m.TeamNo > 0 {
			m.Name = strings.TrimSpace(fmt.Sprintf("%s %d", m.Name, m.TeamNo))
		}
		if m.Name == "" {
			return "", errBadRequest("Name fehlt")
		}
	}
	var id string
	err = tx.QueryRow(ctx, `
		INSERT INTO teams (id, name, club_id, event_id, team_no, class_id, ms_disziplin_id)
		VALUES (COALESCE(NULLIF($1,'')::uuid, gen_random_uuid()), $2, NULLIF($3,'')::uuid, $4::uuid,
		        NULLIF($5,0), NULLIF($6,'')::uuid, $7::uuid)
		ON CONFLICT (id) DO UPDATE SET name=EXCLUDED.name, club_id=EXCLUDED.club_id, team_no=EXCLUDED.team_no,
		       class_id=EXCLUDED.class_id, ms_disziplin_id=EXCLUDED.ms_disziplin_id
		RETURNING id::text`, m.ID, strings.TrimSpace(m.Name), m.ClubID, eventID, m.TeamNo, m.ClassID, m.MSDisziplinID).Scan(&id)
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE starters SET team_id = NULL WHERE team_id = $1::uuid`, id); err != nil {
		return "", err
	}
	for _, sid := range m.Members {
		var ak, name string
		_ = tx.QueryRow(ctx, `SELECT COALESCE(st.ak,''), sh.first_name || ' ' || sh.last_name
			FROM starters st JOIN shooters sh ON sh.id = st.shooter_id WHERE st.id = $1::uuid`, sid).Scan(&ak, &name)
		if ak == "ak" {
			return "", errBadRequest(name + " startet außer Konkurrenz und kann keiner Mannschaft angehören")
		}
		tag, err := tx.Exec(ctx, `UPDATE starters SET team_id = $1::uuid,
			       team_class_id = COALESCE(NULLIF($4,'')::uuid, team_class_id)
			WHERE id = $2::uuid AND event_id = $3::uuid AND ms_disziplin_id = $5::uuid`,
			id, sid, eventID, m.ClassID, m.MSDisziplinID)
		if err != nil {
			return "", err
		}
		if tag.RowsAffected() == 0 {
			return "", errBadRequest("Mannschaftsschütze gehört nicht zu dieser Disziplin")
		}
	}
	return id, tx.Commit(ctx)
}

func (s *Store) DeleteMSMannschaft(ctx context.Context, eventID, id string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE starters SET team_id = NULL WHERE team_id = $1::uuid AND event_id = $2::uuid`, id, eventID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM teams WHERE id = $1::uuid AND event_id = $2::uuid`, id, eventID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ── Staende belegen ──────────────────────────────────────────────────────

type msBelegung struct {
	StarterID string `json:"starter_id"`
	Name      string `json:"name"`
	LaneNo    int    `json:"lane_no"`
	OK        bool   `json:"ok"`
	Message   string `json:"message,omitempty"`
}

// BelegeMSDurchgang: alle Starts des Durchgangs auf ihre Staende. Starts mit
// Ergebnis oder laufender Session werden uebersprungen.
func (s *Store) BelegeMSDurchgang(ctx context.Context, eventID, durchgangID string) ([]msBelegung, error) {
	starters, err := s.ListMSStarter(ctx, eventID)
	if err != nil {
		return nil, err
	}
	out := []msBelegung{}
	for _, st := range starters {
		if st.DurchgangID != durchgangID {
			continue
		}
		b := msBelegung{StarterID: st.ID, Name: st.LastName + ", " + st.FirstName, LaneNo: st.LaneNo}
		switch {
		case st.LaneNo <= 0:
			b.Message = "kein Stand geplant"
		case st.ActiveLane > 0:
			b.Message = fmt.Sprintf("schießt bereits auf Stand %d", st.ActiveLane)
		case st.MatchShots > 0 && st.ShotCount >= st.MatchShots:
			b.Message = "hat bereits ein Ergebnis"
		default:
			sid, err := s.AssignLane(ctx, st.LaneNo, st.ShooterID, st.DisciplineID, eventID)
			if err == nil {
				_, err = s.pool.Exec(ctx, `UPDATE sessions SET starter_id = $2::uuid WHERE id = $1::uuid`, sid, st.ID)
			}
			if err != nil {
				b.Message = laneAssignError(err)
			} else {
				b.OK = true
			}
		}
		out = append(out, b)
	}
	if len(out) > 0 {
		_, _ = s.pool.Exec(ctx, `UPDATE events SET status='running', updated_at=now()
			WHERE id=$1::uuid AND status='planned'`, eventID)
	}
	return out, nil
}

func laneAssignError(err error) string {
	switch {
	case errors.Is(err, ErrLaneBusy):
		return "Stand ist belegt"
	case errors.Is(err, ErrLanePSPending):
		return ErrLanePSPending.Error()
	case errors.Is(err, ErrLaneInSelfService):
		return ErrLaneInSelfService.Error()
	case errors.Is(err, pgx.ErrNoRows):
		return "Stand gibt es nicht"
	}
	return err.Error()
}

// RecordMSResult: Ergebnis eines Starts manuell (z. B. anderer Schiessort)
// erfassen - Serienwerte bzw. Gesamt, siehe manual_result.go.
func (s *Store) RecordMSResult(ctx context.Context, eventID, starterID, granularity string,
	shots []ManualShotInput, confirmOverwrite bool) (string, error) {
	var shooterID, disciplineID string
	if err := s.pool.QueryRow(ctx, `SELECT shooter_id::text, discipline_id::text FROM starters
		WHERE id=$1::uuid AND event_id=$2::uuid`, starterID, eventID).Scan(&shooterID, &disciplineID); err != nil {
		return "", &httpError{code: http.StatusNotFound, msg: "Start nicht gefunden"}
	}
	var existing string
	_ = s.pool.QueryRow(ctx, `SELECT id::text FROM sessions WHERE starter_id=$1::uuid AND status::text <> 'aborted'
		ORDER BY started_at DESC NULLS LAST LIMIT 1`, starterID).Scan(&existing)
	ctx, _ = withAuditVorher(ctx)
	if err := s.checkOverwrite(ctx, existing, confirmOverwrite); err != nil {
		return "", err
	}
	sessionID, err := s.AssignVirtualLane(ctx, disciplineID, eventID, shooterID)
	if err != nil {
		return "", err
	}
	if _, err := s.pool.Exec(ctx, `UPDATE sessions SET starter_id=$2::uuid WHERE id=$1::uuid`, sessionID, starterID); err != nil {
		s.abortOnFailure(ctx, sessionID)
		return "", err
	}
	if err := s.RecordExternalResult(ctx, sessionID, granularity, shots, "manual", "office"); err != nil {
		s.abortOnFailure(ctx, sessionID)
		return "", err
	}
	return sessionID, nil
}

// msManuellInput: Ergebnis manuell erfassen (in der Regel AK-Starts) -
// Schuetze (vorhanden oder neu), Start und Serien in einem Schritt.
type msManuellInput struct {
	msStarterInput
	Neu *struct {
		LastName  string `json:"last_name"`
		FirstName string `json:"first_name"`
		Gender    string `json:"gender"`
		BirthDate string `json:"birth_date"`
		PassNo    string `json:"pass_no"`
		ClubID    string `json:"club_id"`
	} `json:"neu"`
	manualResultBody
}

// MSManuell legt bei Bedarf Schuetze und Start an und erfasst das Ergebnis.
// Gibt es den Schuetzen in der Disziplin schon, wird dessen Start verwendet
// (Klasse/AK werden uebernommen). Schlaegt das Ergebnis fehl, werden neu
// angelegter Start und Schuetze wieder entfernt.
func (s *Store) MSManuell(ctx context.Context, eventID string, in msManuellInput) (string, error) {
	newShooter := ""
	if in.ShooterID == "" {
		if in.Neu == nil || strings.TrimSpace(in.Neu.LastName) == "" || strings.TrimSpace(in.Neu.FirstName) == "" {
			return "", errBadRequest("Bitte einen Schützen auswählen oder Nach- und Vorname angeben")
		}
		g := strings.ToUpper(strings.TrimSpace(in.Neu.Gender))
		if g != "M" && g != "W" {
			g = ""
		}
		id, err := s.CreateShooterFull(ctx, ShooterFull{LastName: strings.TrimSpace(in.Neu.LastName),
			FirstName: strings.TrimSpace(in.Neu.FirstName), Gender: g, BirthDate: in.Neu.BirthDate,
			PassNo: strings.TrimSpace(in.Neu.PassNo), ClubID: in.Neu.ClubID})
		if err != nil {
			return "", err
		}
		in.ShooterID, newShooter = id, id
	}
	cleanupShooter := func() {
		if newShooter != "" {
			_, _ = s.pool.Exec(context.WithoutCancel(ctx), `DELETE FROM shooters WHERE id=$1::uuid`, newShooter)
		}
	}
	var starterID string
	_ = s.pool.QueryRow(ctx, `SELECT id::text FROM starters WHERE event_id=$1::uuid AND shooter_id=$2::uuid
		AND ms_disziplin_id=$3::uuid LIMIT 1`, eventID, in.ShooterID, in.MSDisziplinID).Scan(&starterID)
	created := starterID == ""
	if !created {
		// Planung des vorhandenen Starts behalten, nur Klasse und AK uebernehmen
		var cur msStarterInput
		if err := s.pool.QueryRow(ctx, `SELECT COALESCE(team_class_id::text,''), COALESCE(club_id::text,''),
			       COALESCE(start_no,''), COALESCE(durchgang_id::text,''), COALESCE(lane_no,0)
			FROM starters WHERE id=$1::uuid`, starterID).Scan(&cur.TeamClassID, &cur.ClubID, &cur.StartNo,
			&cur.DurchgangID, &cur.LaneNo); err != nil {
			return "", err
		}
		cur.MSDisziplinID, cur.ClassID, cur.AK = in.MSDisziplinID, in.ClassID, in.AK
		if in.ClassID == "" {
			_ = s.pool.QueryRow(ctx, `SELECT COALESCE(class_id::text,'') FROM starters WHERE id=$1::uuid`, starterID).Scan(&cur.ClassID)
		}
		cur.ShooterID = in.ShooterID
		if _, err := s.SaveMSStarter(ctx, eventID, starterID, cur); err != nil {
			return "", err
		}
	} else {
		id, err := s.SaveMSStarter(ctx, eventID, "", in.msStarterInput)
		if err != nil {
			cleanupShooter()
			return "", err
		}
		starterID = id
	}
	if _, err := s.RecordMSResult(ctx, eventID, starterID, in.Granularity, in.Shots, in.ConfirmOverwrite); err != nil {
		if created {
			_ = s.DeleteMSStarter(context.WithoutCancel(ctx), eventID, starterID)
			cleanupShooter()
		}
		return "", err
	}
	return starterID, nil
}

// ── HTTP ─────────────────────────────────────────────────────────────────

func (a *APIServer) registerMeisterschaftRoutes(mux *http.ServeMux, webSub fs.FS) {
	t := func(fn handlerFunc) http.HandlerFunc { return a.h(a.withTile("meisterschaft", fn)) }
	mux.HandleFunc("GET /meisterschaften", a.serveHTMLGated(webSub, "meisterschaften.html", "meisterschaft"))
	mux.HandleFunc("GET /api/meisterschaften", t(a.msList))
	mux.HandleFunc("POST /api/meisterschaften", t(a.msSave))
	mux.HandleFunc("GET /api/meisterschaften/{id}", t(a.msGet))
	mux.HandleFunc("PUT /api/meisterschaften/{id}", t(a.msSave))
	mux.HandleFunc("DELETE /api/meisterschaften/{id}", t(a.msDelete))
	mux.HandleFunc("POST /api/meisterschaften/{id}/disziplinen", t(a.msSaveDisziplin))
	mux.HandleFunc("PUT /api/meisterschaften/{id}/disziplinen/{did}", t(a.msSaveDisziplin))
	mux.HandleFunc("DELETE /api/meisterschaften/{id}/disziplinen/{did}", t(a.msDeleteDisziplin))
	mux.HandleFunc("POST /api/meisterschaften/{id}/durchgaenge", t(a.msSaveDurchgang))
	mux.HandleFunc("PUT /api/meisterschaften/{id}/durchgaenge/{did}", t(a.msSaveDurchgang))
	mux.HandleFunc("DELETE /api/meisterschaften/{id}/durchgaenge/{did}", t(a.msDeleteDurchgang))
	mux.HandleFunc("POST /api/meisterschaften/{id}/durchgaenge/{did}/belegen", t(a.msBelegen))
	mux.HandleFunc("POST /api/meisterschaften/{id}/starter", t(a.msSaveStarter))
	mux.HandleFunc("PUT /api/meisterschaften/{id}/starter/{sid}", t(a.msSaveStarter))
	mux.HandleFunc("DELETE /api/meisterschaften/{id}/starter/{sid}", t(a.msDeleteStarter))
	mux.HandleFunc("POST /api/meisterschaften/{id}/starter/{sid}/ergebnis", t(a.msManualResult))
	mux.HandleFunc("POST /api/meisterschaften/{id}/manuell", t(a.msManuell))
	mux.HandleFunc("POST /api/meisterschaften/{id}/mannschaften", t(a.msSaveMannschaft))
	mux.HandleFunc("PUT /api/meisterschaften/{id}/mannschaften/{tid}", t(a.msSaveMannschaft))
	mux.HandleFunc("DELETE /api/meisterschaften/{id}/mannschaften/{tid}", t(a.msDeleteMannschaft))
	mux.HandleFunc("POST /api/meisterschaften/{id}/import", t(a.msImport))
	mux.HandleFunc("GET /api/meisterschaften/{id}/ergebnisse", t(a.msErgebnisse))
	mux.HandleFunc("GET /api/meisterschaften/{id}/ergebnisse.pdf", a.msErgebnissePDF)
	mux.HandleFunc("GET /api/meisterschaften/{id}/ergebnisse.xml", a.msErgebnisseXML)
	mux.HandleFunc("GET /api/meisterschaften/{id}/urkunden.pdf", a.msUrkundenPDF)
	mux.HandleFunc("GET /api/ms-vorlagen", t(a.msListVorlagen))
	mux.HandleFunc("POST /api/ms-vorlagen", t(a.msSaveVorlage))
	mux.HandleFunc("PUT /api/ms-vorlagen/{vid}", t(a.msSaveVorlage))
	mux.HandleFunc("DELETE /api/ms-vorlagen/{vid}", t(a.msDeleteVorlage))
	mux.HandleFunc("POST /api/ms-vorlagen/{vid}/hintergrund", t(a.msUploadHintergrund))
	mux.HandleFunc("DELETE /api/ms-vorlagen/{vid}/hintergrund", t(a.msDeleteHintergrund))
	mux.HandleFunc("GET /api/ms-vorlagen/{vid}/hintergrund", a.msGetHintergrund)
	mux.HandleFunc("GET /api/ms-vorlagen/{vid}/vorschau.pdf", a.msVorlageVorschau)
	mux.HandleFunc("GET /api/ms-klassen", t(a.msListKlassen))
	mux.HandleFunc("PUT /api/ms-klassen", t(a.msSaveKlasse))
	mux.HandleFunc("DELETE /api/ms-klassen", t(a.msDeleteKlasse))
	mux.HandleFunc("GET /api/ms-schriften", t(a.msListFonts))
	mux.HandleFunc("POST /api/ms-schriften", t(a.msUploadFont))
	mux.HandleFunc("DELETE /api/ms-schriften/{fid}", t(a.msDeleteFont))
}

// msPDFAllowed: PDF-/XML-Downloads (Browser-Link, kein JSON-Fehlerobjekt).
func (a *APIServer) msPDFAllowed(w http.ResponseWriter, r *http.Request) bool {
	if _, err := a.requireTile(w, r, "meisterschaft"); err != nil {
		http.Error(w, "Keine Berechtigung", http.StatusForbidden)
		return false
	}
	return true
}

func (a *APIServer) msList(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.ListMeisterschaften(r.Context(), r.URL.Query().Get("include_archived") == "1")
}

func (a *APIServer) msGet(w http.ResponseWriter, r *http.Request) (any, error) {
	ctx, id := r.Context(), r.PathValue("id")
	m, err := a.store.GetMeisterschaft(ctx, id)
	if err != nil {
		return nil, err
	}
	dis, err := a.store.ListMSDisziplinen(ctx, id)
	if err != nil {
		return nil, err
	}
	dg, err := a.store.ListMSDurchgaenge(ctx, id)
	if err != nil {
		return nil, err
	}
	st, err := a.store.ListMSStarter(ctx, id)
	if err != nil {
		return nil, err
	}
	ms, err := a.store.ListMSMannschaften(ctx, id)
	if err != nil {
		return nil, err
	}
	return map[string]any{"meisterschaft": m, "disziplinen": dis, "durchgaenge": dg, "starter": st,
		"mannschaften": ms, "ebenen": msEbenen}, nil
}

func (a *APIServer) msSave(w http.ResponseWriter, r *http.Request) (any, error) {
	m, err := decodeBody[Meisterschaft](r)
	if err != nil {
		return nil, errBadRequest("ungültiger Body")
	}
	m.ID = r.PathValue("id")
	if m.ID != "" && m.Status == "" {
		if cur, err := a.store.GetMeisterschaft(r.Context(), m.ID); err == nil {
			m.Status = cur.Status
		}
	}
	id, err := a.store.SaveMeisterschaft(r.Context(), m)
	if err != nil {
		return nil, err
	}
	return map[string]string{"id": id}, nil
}

func (a *APIServer) msDelete(w http.ResponseWriter, r *http.Request) (any, error) {
	return map[string]bool{"ok": true}, a.store.DeleteMeisterschaft(r.Context(), r.PathValue("id"))
}

func (a *APIServer) msSaveDisziplin(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := decodeBody[MSDisziplin](r)
	if err != nil {
		return nil, errBadRequest("ungültiger Body")
	}
	d.ID = r.PathValue("did")
	id, err := a.store.SaveMSDisziplin(r.Context(), r.PathValue("id"), d)
	if err != nil {
		return nil, err
	}
	return map[string]string{"id": id}, nil
}

func (a *APIServer) msDeleteDisziplin(w http.ResponseWriter, r *http.Request) (any, error) {
	var n int
	_ = a.store.pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM starters WHERE ms_disziplin_id=$1::uuid`, r.PathValue("did")).Scan(&n)
	if n > 0 {
		return nil, errBadRequest("Die Disziplin hat noch Starter")
	}
	_, err := a.store.pool.Exec(r.Context(), `DELETE FROM ms_disziplinen WHERE id=$1::uuid AND event_id=$2::uuid`,
		r.PathValue("did"), r.PathValue("id"))
	return map[string]bool{"ok": true}, err
}

func (a *APIServer) msSaveDurchgang(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := decodeBody[MSDurchgang](r)
	if err != nil {
		return nil, errBadRequest("ungültiger Body")
	}
	d.ID = r.PathValue("did")
	id, err := a.store.SaveMSDurchgang(r.Context(), r.PathValue("id"), d)
	if err != nil {
		return nil, err
	}
	return map[string]string{"id": id}, nil
}

func (a *APIServer) msDeleteDurchgang(w http.ResponseWriter, r *http.Request) (any, error) {
	_, err := a.store.pool.Exec(r.Context(), `DELETE FROM ms_durchgaenge WHERE id=$1::uuid AND event_id=$2::uuid`,
		r.PathValue("did"), r.PathValue("id"))
	return map[string]bool{"ok": true}, err
}

func (a *APIServer) msBelegen(w http.ResponseWriter, r *http.Request) (any, error) {
	res, err := a.store.BelegeMSDurchgang(r.Context(), r.PathValue("id"), r.PathValue("did"))
	if err != nil {
		return nil, err
	}
	return map[string]any{"ergebnis": res}, nil
}

func (a *APIServer) msSaveStarter(w http.ResponseWriter, r *http.Request) (any, error) {
	in, err := decodeBody[msStarterInput](r)
	if err != nil {
		return nil, errBadRequest("ungültiger Body")
	}
	id, err := a.store.SaveMSStarter(r.Context(), r.PathValue("id"), r.PathValue("sid"), in)
	if err != nil {
		return nil, err
	}
	return map[string]string{"id": id}, nil
}

func (a *APIServer) msDeleteStarter(w http.ResponseWriter, r *http.Request) (any, error) {
	return map[string]bool{"ok": true}, a.store.DeleteMSStarter(r.Context(), r.PathValue("id"), r.PathValue("sid"))
}

func (a *APIServer) msManualResult(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[manualResultBody](r)
	if err != nil {
		return nil, errBadRequest("ungültiger Body: " + err.Error())
	}
	if err := body.validate(); err != nil {
		return nil, err
	}
	sid, err := a.store.RecordMSResult(r.Context(), r.PathValue("id"), r.PathValue("sid"), body.Granularity,
		body.Shots, body.ConfirmOverwrite)
	if err != nil {
		return nil, err
	}
	return map[string]string{"session_id": sid}, nil
}

func (a *APIServer) msManuell(w http.ResponseWriter, r *http.Request) (any, error) {
	in, err := decodeBody[msManuellInput](r)
	if err != nil {
		return nil, errBadRequest("ungültiger Body: " + err.Error())
	}
	if err := in.manualResultBody.validate(); err != nil {
		return nil, err
	}
	sid, err := a.store.MSManuell(r.Context(), r.PathValue("id"), in)
	if err != nil {
		return nil, err
	}
	return map[string]string{"starter_id": sid}, nil
}

func (a *APIServer) msSaveMannschaft(w http.ResponseWriter, r *http.Request) (any, error) {
	m, err := decodeBody[MSMannschaft](r)
	if err != nil {
		return nil, errBadRequest("ungültiger Body")
	}
	m.ID = r.PathValue("tid")
	id, err := a.store.SaveMSMannschaft(r.Context(), r.PathValue("id"), m)
	if err != nil {
		return nil, err
	}
	return map[string]string{"id": id}, nil
}

func (a *APIServer) msDeleteMannschaft(w http.ResponseWriter, r *http.Request) (any, error) {
	return map[string]bool{"ok": true}, a.store.DeleteMSMannschaft(r.Context(), r.PathValue("id"), r.PathValue("tid"))
}

// ── Mannschaftsklassen (migrations/117) ──────────────────────────────────

type msKlassenRow struct {
	ExtNo         string `json:"ext_no"`
	ClassCode     string `json:"class_code"`
	ClassName     string `json:"class_name"`
	TeamClassCode string `json:"team_class_code"`
	TeamClassName string `json:"team_class_name"`
}

// GET /api/ms-klassen: Zuordnung Einzelklasse -> Mannschaftsklasse je
// Disziplin der Ausschreibung (gilt fuer alle Meisterschaften).
func (a *APIServer) msListKlassen(w http.ResponseWriter, r *http.Request) (any, error) {
	rows, err := a.store.pool.Query(r.Context(), `
		SELECT k.ext_no, k.class_code, COALESCE(c.name,''), k.team_class_code, COALESCE(t.name,'')
		FROM ms_klassen_map k
		LEFT JOIN shooter_classes c ON c.code = k.class_code
		LEFT JOIN shooter_classes t ON t.code = k.team_class_code
		ORDER BY k.ext_no, k.class_code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []msKlassenRow{}
	for rows.Next() {
		var x msKlassenRow
		if err := rows.Scan(&x.ExtNo, &x.ClassCode, &x.ClassName, &x.TeamClassCode, &x.TeamClassName); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (a *APIServer) msSaveKlasse(w http.ResponseWriter, r *http.Request) (any, error) {
	x, err := decodeBody[msKlassenRow](r)
	if err != nil {
		return nil, errBadRequest("ungültiger Body")
	}
	x.ExtNo, x.ClassCode, x.TeamClassCode = strings.TrimSpace(x.ExtNo), strings.TrimSpace(x.ClassCode), strings.TrimSpace(x.TeamClassCode)
	if x.ExtNo == "" || x.ClassCode == "" || x.TeamClassCode == "" {
		return nil, errBadRequest("Disziplin, Einzelklasse und Mannschaftsklasse angeben")
	}
	_, err = a.store.pool.Exec(r.Context(), `INSERT INTO ms_klassen_map (ext_no, class_code, team_class_code)
		VALUES ($1, $2, $3) ON CONFLICT (ext_no, class_code) DO UPDATE SET team_class_code = EXCLUDED.team_class_code, updated_at = now()`,
		x.ExtNo, x.ClassCode, x.TeamClassCode)
	return map[string]bool{"ok": err == nil}, err
}

func (a *APIServer) msDeleteKlasse(w http.ResponseWriter, r *http.Request) (any, error) {
	_, err := a.store.pool.Exec(r.Context(), `DELETE FROM ms_klassen_map WHERE ext_no = $1 AND class_code = $2`,
		r.URL.Query().Get("ext_no"), r.URL.Query().Get("class_code"))
	return map[string]bool{"ok": err == nil}, err
}
