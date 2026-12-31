// ============================================================================
// store.go – Datenbankzugriff des Servers
//
// Arbeitet direkt auf dem zentralen Datenmodell (datenmodell.sql).
// Alle Steuerungs-Operationen schreiben in den audit_log.
// ============================================================================
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct{ pool *pgxpool.Pool }

func NewStore(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		return nil, err
	}
	return &Store{pool: pool}, nil
}

func (s *Store) Close() { s.pool.Close() }

// ----------------------------------------------------------------------------
// DTOs (JSON-Form fuer die API)
// ----------------------------------------------------------------------------

type Lane struct {
	ID         string `json:"id"`
	LaneNo     int    `json:"lane_no"`
	Name       string `json:"name,omitempty"`
	Active     bool   `json:"active"`
	StandPCURL string `json:"standpc_url,omitempty"` // HTTP-Basis-URL des StandPC, z.B. http://192.168.9.2:9001
	// Belegung (NULL-Felder leer, wenn frei)
	SessionID    string `json:"session_id,omitempty"`
	SessionState string `json:"session_state,omitempty"`
	ShooterID    string `json:"shooter_id,omitempty"`
	ShooterName  string `json:"shooter_name,omitempty"`
	Discipline   string `json:"discipline,omitempty"`
	ShotCount    int    `json:"shot_count"`
	TotalRings   int    `json:"total_rings"`
	// Veranstaltung (aus events-Tabelle via session.event_id)
	EventID   string `json:"event_id,omitempty"`
	EventName string `json:"event_name,omitempty"`
	EventType string `json:"event_type,omitempty"` // einzel | runde | gruppe
	// Preisschiessen-Selbstbedienung (ps_lane_selfservice, siehe migrations/047):
	// Stand ist reserviert und wartet auf Teilnehmerauswahl am Stand-PC - hat
	// noch KEINE Session, darf trotzdem nicht regulaer belegt werden.
	PSSelfServiceName string `json:"ps_selfservice_name,omitempty"`
	// PSPendingName: dem Stand ist ein Preisschießen-Teilnehmer zugewiesen,
	// der dort noch seine Scheibe wählen muss (ps_lane_pending), "#Nr Name".
	PSPendingName string `json:"ps_pending_name,omitempty"`
	// Art der Selbstbedienungs-Reservierung: "ps" (Preisschiessen) oder "wk"
	// (Wettkampf, migrations/110 - PSSelfServiceName ist dann der Name des
	// Wettkampfs, SelfServiceEventID seine ID)
	SelfServiceKind    string `json:"selfservice_kind,omitempty"`
	SelfServiceEventID string `json:"selfservice_event_id,omitempty"`
	// Belegung mit dem Wartungs-Schuetzen (sessions.maintenance, migrations/071)
	Maintenance bool `json:"maintenance,omitempty"`
	// Papiervorschub bei der Wartungsbelegung abgeschaltet (migrations/121)
	PaperFeedOff bool `json:"paper_feed_off,omitempty"`
	// Stechschuss-Session (rwk_stechen.go): Durchgang, 0 = keine
	StechenNo int `json:"stechen_no,omitempty"`
	// UILocked: Bedienung an der Schuetzenanzeige gesperrt (migrations/086)
	UILocked bool `json:"ui_locked"`
	// Virtual: virtuelle Bahn (manuelle Erfassung, migrations/057)
	Virtual bool `json:"virtual,omitempty"`
	// Live-Zustand vom StandPC (in-memory, nicht aus DB)
	LiveMode         string  `json:"live_mode,omitempty"`
	LiveWertungCount int     `json:"live_wertung_count,omitempty"`
	LiveTotalRings   int     `json:"live_total_rings,omitempty"`
	LiveTotalDecimal float64 `json:"live_total_decimal,omitempty"`
	LiveLastSeen     int64   `json:"live_last_seen,omitempty"` // Unix-Sekunden; 0 = nie gemeldet
	// LiveAgeMs: Alter der letzten Meldung in ms, auf dem Server gerechnet -
	// die Seiten werten das statt live_last_seen aus, damit eine falsch
	// gehende Uhr des Browsers (Tablet) die Anzeige nicht auf rot stellt
	LiveAgeMs *int64 `json:"live_age_ms,omitempty"`
	// Frame: Messrahmen am Stand-PC verbunden - "ok" | "none"; leer, wenn der
	// Stand-PC nicht aktuell meldet oder es (aeltere Version) nicht mitteilt
	Frame string `json:"frame,omitempty"`
}

// LaneLiveState wird vom StandPC per PUT /api/lanes/{no}/livestate gemeldet.
type LaneLiveState struct {
	Mode         string    `json:"mode"`
	WertungCount int       `json:"wertung_count"`
	TotalRings   int       `json:"total_rings"`
	TotalDecimal float64   `json:"total_decimal"`
	Link         *LaneLinkReport `json:"link,omitempty"` // Anbindung der Messplatine (lanelink.go)
	LastSeenAt   time.Time `json:"-"` // serverseitig gesetzt, nicht vom StandPC
	StandPCURL   string    `json:"-"` // zuletzt gemeldete URL (für Change-Detection)
}

type Shooter struct {
	ID        string `json:"id"`
	LastName  string `json:"last_name"`
	FirstName string `json:"first_name"`
	PassNo    string `json:"pass_no,omitempty"`
	Club      string `json:"club,omitempty"`
	BirthDate string `json:"birth_date,omitempty"` // YYYY-MM-DD - unterscheidet Namensgleiche im Verein
}

type Discipline struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	RuleNo         string `json:"rule_no,omitempty"`
	MatchShotCount int    `json:"match_shot_count"`
	// Scheibe + Wertungsart, damit die Standsteuerung z.B. fuer den
	// Wartungs-Schuetzen nach LG/LP-Scheibe auswaehlen kann
	TargetName  string `json:"target_name,omitempty"`
	ScoringMode string `json:"scoring_mode,omitempty"`
	// Glueck: Disziplin auf einer Gluecksscheibe (targets.glueck_no gesetzt) -
	// fuer die Kalibrierung per Wartungs-Schuetze ungeeignet
	Glueck bool `json:"glueck,omitempty"`
	// Teile: Zahl der Teile einer mehrteiligen Disziplin (0 = einteilig,
	// discipline_parts.go)
	Teile int `json:"teile,omitempty"`
}

type SessionInfo struct {
	ID           string `json:"id"`
	LaneNo       int    `json:"lane_no"`
	Status       string `json:"status"`
	ShooterID    string `json:"shooter_id,omitempty"`
	ShooterName  string `json:"shooter_name,omitempty"`
	DisciplineID string `json:"discipline_id"`
	Discipline   string `json:"discipline"`
	StartedAt    string `json:"started_at,omitempty"`
}

// ----------------------------------------------------------------------------
// Staende
// ----------------------------------------------------------------------------

func (s *Store) ListLanes(ctx context.Context) ([]Lane, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT l.id, l.lane_no, COALESCE(l.name,''), l.active, COALESCE(l.standpc_url,''),
		       COALESCE(se.id::text,''), COALESCE(se.status::text,''),
		       COALESCE(se.shooter_id::text,''),
		       CASE WHEN se.maintenance THEN $1
		            ELSE COALESCE(sh.last_name || ', ' || sh.first_name, '') END,
		       COALESCE(d.name,''),
		       COALESCE(r.shot_count,0), COALESCE(r.total_rings,0),
		       COALESCE(ev.name, (SELECT 'Spiel: ' || sp.name FROM spiel_staende st
		                          JOIN spiele sp ON sp.id = st.spiel_id
		                          WHERE st.session_id = se.id LIMIT 1), ''),
		       COALESCE(ev.type::text,''),
		       COALESCE(ps.name, wev.name, ''),
		       COALESCE(se.maintenance, false), COALESCE(se.stechen_no, 0), l.ui_locked, l.virtual,
		       COALESCE(se.event_id::text,''),
		       CASE WHEN lsv.event_id IS NOT NULL THEN 'wk' WHEN lsv.preisschiessen_id IS NOT NULL THEN 'ps' ELSE '' END,
		       COALESCE(lsv.event_id::text,''),
		       COALESCE(se.maintenance AND se.paper_feed_off, false),
		       COALESCE((SELECT '#' || t.teilnehmer_nr || ' ' || sh2.last_name || ', ' || sh2.first_name
		                 FROM ps_lane_pending lp JOIN ps_teilnehmer t ON t.id = lp.teilnehmer_id
		                 JOIN shooters sh2 ON sh2.id = t.shooter_id
		                 WHERE lp.lane_id = l.id), '')
		FROM lanes l
		LEFT JOIN LATERAL (
		    SELECT * FROM sessions
		    WHERE lane_id = l.id
		      AND status IN ('assigned','sighting','match','paused')
		    ORDER BY started_at DESC NULLS LAST LIMIT 1
		) se ON true
		LEFT JOIN shooters sh    ON sh.id  = se.shooter_id
		LEFT JOIN disciplines d  ON d.id   = se.discipline_id
		LEFT JOIN events ev      ON ev.id  = se.event_id
		LEFT JOIN v_session_results r ON r.session_id = se.id
		LEFT JOIN ps_lane_selfservice lsv ON lsv.lane_id = l.id
		LEFT JOIN preisschiessen ps        ON ps.id = lsv.preisschiessen_id
		LEFT JOIN events wev               ON wev.id = lsv.event_id
		WHERE l.active -- geloeschte Staende (Einstellungen) bleiben fuer die Historie, aber unsichtbar
		ORDER BY l.lane_no`, MaintenanceShooterName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Lane
	for rows.Next() {
		var l Lane
		if err := rows.Scan(&l.ID, &l.LaneNo, &l.Name, &l.Active, &l.StandPCURL,
			&l.SessionID, &l.SessionState, &l.ShooterID, &l.ShooterName, &l.Discipline,
			&l.ShotCount, &l.TotalRings, &l.EventName, &l.EventType,
			&l.PSSelfServiceName, &l.Maintenance, &l.StechenNo, &l.UILocked, &l.Virtual,
			&l.EventID, &l.SelfServiceKind, &l.SelfServiceEventID, &l.PaperFeedOff, &l.PSPendingName); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Store) SetLaneStandpcURL(ctx context.Context, laneNo int, url string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE lanes SET standpc_url=$1 WHERE lane_no=$2`, url, laneNo)
	return err
}

// RegisterLaneStandpc: Selbstanmeldung eines Stand-PCs (Heartbeat mit URL).
// Ein noch unbekannter Stand 1-99 wird dabei angelegt; ein in den
// Einstellungen geloeschter Stand (active=false) bleibt geloescht.
func (s *Store) RegisterLaneStandpc(ctx context.Context, laneNo int, url string) error {
	if laneNo < 1 || laneNo > 99 {
		return s.SetLaneStandpcURL(ctx, laneNo, url)
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO lanes (lane_no, standpc_url) VALUES ($1, $2)
		ON CONFLICT (lane_no) DO UPDATE SET standpc_url = EXCLUDED.standpc_url`, laneNo, url)
	return err
}

// SetLaneLastSeen persistiert den StandPC-Herzschlag (siehe api.go
// setLiveState) - ergaenzend zum In-Memory-Zustand des Servers, damit auch
// andere Prozesse ohne Zugriff darauf (z.B. preisanzeige) erkennen koennen,
// welche Staende gerade online sind.
func (s *Store) SetLaneLastSeen(ctx context.Context, laneNo int) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE lanes SET live_last_seen_at=now() WHERE lane_no=$1`, laneNo)
	return err
}

// TransferSession verschiebt eine Session von ihrer aktuellen Lane auf eine andere.
// Die Ziel-Lane darf keine aktive Session haben.
// TransferSession legt eine laufende Session auf einen anderen Stand
// (Standaktionen -> Transfer). Der Ziel-Stand muss frei sein (keine aktive
// Session, nicht für die Preisschießen-Selbstbedienung reserviert; virtuelle
// Stände nehmen beliebig viele auf). Gehört die Session zu einem laufenden
// Spiel, zieht das Spiel mit um: spiel_staende (über welche Session an
// welchem Stand geschossen wird) und alle Spieler des alten Stands - sonst
// würde das Spiel den Stand weiter beim alten Stand führen ("wer ist dran"
// an der Anzeige, Stand-Freigabe, Spielerwechsel). Die Scheibe (LG/LP)
// steckt in der Disziplin der Session ("Spiel LG"/"Spiel LP") und wandert
// mit; der Ziel-Stand-PC stellt den Scheibenwechsler danach selbst ein.
// Alles in einer Transaktion; der Weckruf an beide Stand-PCs kommt über den
// Trigger auf sessions.lane_id (migrations/118).
func (s *Store) TransferSession(ctx context.Context, sessionID string, toLaneNo int) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var fromLaneNo int
	err = tx.QueryRow(ctx, `
		SELECT l.lane_no FROM sessions se JOIN lanes l ON l.id = se.lane_id
		WHERE se.id = $1::uuid AND se.status IN ('assigned','sighting','match','paused')
		FOR UPDATE OF se`, sessionID).Scan(&fromLaneNo)
	if errors.Is(err, pgx.ErrNoRows) {
		return errBadRequest("Session ist nicht mehr aktiv")
	}
	if err != nil {
		return err
	}
	if fromLaneNo == toLaneNo {
		return errBadRequest(fmt.Sprintf("Session läuft bereits auf Stand %d", toLaneNo))
	}
	var toLaneID string
	var toVirtual bool
	err = tx.QueryRow(ctx, `SELECT id, virtual FROM lanes WHERE lane_no = $1 AND active FOR UPDATE`,
		toLaneNo).Scan(&toLaneID, &toVirtual)
	if errors.Is(err, pgx.ErrNoRows) {
		return errBadRequest(fmt.Sprintf("Stand %d gibt es nicht", toLaneNo))
	}
	if err != nil {
		return err
	}
	var busy, selfService, psPending bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM sessions WHERE lane_id = $1
		                 AND status IN ('assigned','sighting','match','paused')),
		       EXISTS (SELECT 1 FROM ps_lane_selfservice WHERE lane_id = $1),
		       EXISTS (SELECT 1 FROM ps_lane_pending WHERE lane_id = $1)`,
		toLaneID).Scan(&busy, &selfService, &psPending); err != nil {
		return err
	}
	if psPending {
		return errBadRequest(fmt.Sprintf("Stand %d %s", toLaneNo, psPendingMsg))
	}
	if busy && !toVirtual {
		return errBadRequest(fmt.Sprintf("Stand %d ist belegt – bitte zuerst freigeben", toLaneNo))
	}
	if selfService {
		return errBadRequest(fmt.Sprintf("Stand %d ist für die Preisschießen-Selbstbedienung reserviert", toLaneNo))
	}

	// Laufendes Spiel dieser Session?
	var spielID string
	err = tx.QueryRow(ctx, `
		SELECT st.spiel_id::text FROM spiel_staende st JOIN spiele sp ON sp.id = st.spiel_id
		WHERE st.session_id = $1::uuid AND sp.status = 'laeuft'
		LIMIT 1`, sessionID).Scan(&spielID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if spielID != "" {
		if toVirtual {
			return errBadRequest("ein Spiel kann nicht auf einen virtuellen Stand übertragen werden")
		}
		// Pausierte Spieler, die schon dem Ziel-Stand zugeordnet sind, müssen
		// dieselbe Scheibe haben (ein Stand = eine Session = eine Scheibe).
		var konflikt string
		err = tx.QueryRow(ctx, `
			SELECT sh.last_name || ', ' || sh.first_name || ' (' || z.scheibe || ')'
			FROM spiel_spieler z JOIN shooters sh ON sh.id = z.shooter_id
			WHERE z.spiel_id = $1 AND z.lane_no = $2
			  AND z.scheibe <> ALL (SELECT scheibe FROM spiel_spieler WHERE spiel_id = $1 AND lane_no = $3)
			LIMIT 1`, spielID, toLaneNo, fromLaneNo).Scan(&konflikt)
		if err == nil {
			return errBadRequest(fmt.Sprintf("Stand %d ist im Spiel bereits %s zugeordnet – alle Spieler eines Stands brauchen dieselbe Scheibe", toLaneNo, konflikt))
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}

	if _, err := tx.Exec(ctx, `UPDATE sessions SET lane_id = $2 WHERE id = $1::uuid`,
		sessionID, toLaneID); err != nil {
		return err
	}

	if spielID != "" {
		if _, err := tx.Exec(ctx, `
			UPDATE spiel_staende SET lane_no = $3 WHERE spiel_id = $1 AND session_id = $2::uuid`,
			spielID, sessionID, toLaneNo); err != nil {
			return err
		}
		var namen string
		if err := tx.QueryRow(ctx, `
			WITH u AS (
			    UPDATE spiel_spieler SET lane_no = $3 WHERE spiel_id = $1 AND lane_no = $2
			    RETURNING nr, shooter_id)
			SELECT COALESCE(string_agg(btrim(sh.first_name || ' ' || sh.last_name), ', ' ORDER BY u.nr), '')
			FROM u JOIN shooters sh ON sh.id = u.shooter_id`,
			spielID, fromLaneNo, toLaneNo).Scan(&namen); err != nil {
			return err
		}
		text := fmt.Sprintf("Stand %d auf Stand %d übertragen", fromLaneNo, toLaneNo)
		if namen != "" {
			text += " (" + namen + ")"
		}
		raw, _ := json.Marshal(map[string]any{"text": text})
		if _, err := tx.Exec(ctx, `
			INSERT INTO spiel_zuege (spiel_id, seq, art, spieler_nr, lane_no, gewertet, ergebnis)
			VALUES ($1, (SELECT COALESCE(MAX(seq), 0) + 1 FROM spiel_zuege WHERE spiel_id = $1),
			        'stand', NULL, $2, FALSE, $3)`, spielID, toLaneNo, raw); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ImportShot beschreibt einen einzelnen importierten Schuss.
type ImportShot struct {
	ShotNo         int     `json:"shot_no"`
	Kind           string  `json:"kind"`     // "probe" | "match"
	FiredAt        string  `json:"fired_at"` // RFC3339
	XMM            float64 `json:"x_mm"`
	YMM            float64 `json:"y_mm"`
	Ring           int     `json:"ring"`
	Decimal        float64 `json:"decimal"`
	InnerTen       bool    `json:"inner_ten"`
	CenterDistance float64 `json:"center_distance"`
	Seq            int     `json:"seq"`
	RawTNs         []int64 `json:"raw_t_ns"`
	SensorHits     int     `json:"sensor_hits"`
	Confidence     float64 `json:"confidence"`
}

// ImportShots schreibt Schüsse aus einem lokalen JSONL-Log in die Datenbank.
// sessionID ist die DB-Session (muss 'assigned' oder 'sighting'/'match' sein).
func (s *Store) ImportShots(ctx context.Context, sessionID string, shots []ImportShot) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	for _, sh := range shots {
		kind := "match"
		if sh.Kind == "probe" {
			kind = "sighting"
		}
		rawTNs := sh.RawTNs
		if rawTNs == nil {
			rawTNs = []int64{}
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO shots (
				session_id, shot_no, kind, status, fired_at,
				device_seq, raw_t_ns, sensor_hits, confidence,
				x_mm, y_mm, ring, decimal_value, is_inner_ten, center_distance
			) VALUES (
				$1::uuid, $2, $3::shot_kind, 'valid', $4::timestamptz,
				$5, $6, $7, $8,
				$9, $10, $11, $12, $13, $14
			) ON CONFLICT (session_id, shot_no) DO NOTHING`,
			sessionID, sh.ShotNo, kind, sh.FiredAt,
			sh.Seq, rawTNs, sh.SensorHits, sh.Confidence,
			sh.XMM, sh.YMM, sh.Ring, sh.Decimal, sh.InnerTen, sh.CenterDistance)
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// EnsureLanes legt nur beim allerersten Start (noch kein echter Stand
// vorhanden) die Staende 1..count an (hoechstens 10). Danach werden Staende
// in den Einstellungen hinzugefuegt/geloescht bzw. melden sich selbst an -
// sonst kaemen geloeschte Staende ueber den Anzeigebereich zurueck.
func (s *Store) EnsureLanes(ctx context.Context, count int) error {
	var vorhanden bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM lanes WHERE NOT virtual)`).Scan(&vorhanden); err != nil {
		return err
	}
	if vorhanden {
		return nil
	}
	if count > 10 {
		count = 10
	}
	for n := 1; n <= count; n++ {
		_, err := s.pool.Exec(ctx, `
			INSERT INTO lanes (lane_no) VALUES ($1)
			ON CONFLICT (lane_no) DO NOTHING`, n)
		if err != nil {
			return err
		}
	}
	return nil
}

// ----------------------------------------------------------------------------
// Stammdaten
// ----------------------------------------------------------------------------

// ListShooters: Schnellsuche nach Name/Passnummer. prioOnly schränkt auf
// Mitglieder von Vereinen mit Suchpriorität ein (clubs.search_priority);
// ist kein Verein priorisiert, wirkt der Filter nicht (sonst bliebe jede
// Suche leer).
func (s *Store) ListShooters(ctx context.Context, search string, prioOnly bool) ([]Shooter, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT sh.id, sh.last_name, sh.first_name,
		       COALESCE(sh.pass_no,''), COALESCE(c.name,''), COALESCE(sh.birth_date::text,'')
		FROM shooters sh LEFT JOIN clubs c ON c.id = sh.club_id
		WHERE NOT sh.virtual AND (name_beginnt(sh.last_name, sh.first_name, $1)
		       OR ($1 <> '' AND starts_with(lower(COALESCE(sh.pass_no,'')), lower(btrim($1)))))
		  AND (NOT $2 OR COALESCE(c.search_priority, false)
		       OR NOT EXISTS (SELECT 1 FROM clubs WHERE search_priority))
		ORDER BY starts_with(lower(sh.last_name), lower(btrim(split_part($1, ',', 1)))) DESC,
		         sh.last_name, sh.first_name LIMIT 100`, search, prioOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Shooter
	for rows.Next() {
		var sh Shooter
		if err := rows.Scan(&sh.ID, &sh.LastName, &sh.FirstName,
			&sh.PassNo, &sh.Club, &sh.BirthDate); err != nil {
			return nil, err
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

func (s *Store) CreateShooter(ctx context.Context, last, first, passNo string) (string, error) {
	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO shooters (last_name, first_name, pass_no)
		VALUES ($1, $2, NULLIF($3,'')) RETURNING id`,
		last, first, passNo).Scan(&id)
	return id, err
}

func (s *Store) ListDisciplines(ctx context.Context) ([]Discipline, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT d.id, d.name, COALESCE(d.rule_no,''), d.match_shot_count,
		       COALESCE(t.name,''), d.scoring_mode, t.glueck_no IS NOT NULL,
		       COALESCE(jsonb_array_length(d.parts), 0)
		FROM disciplines d
		LEFT JOIN targets t ON t.id = d.target_id
		WHERE d.active ORDER BY d.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Discipline
	for rows.Next() {
		var d Discipline
		if err := rows.Scan(&d.ID, &d.Name, &d.RuleNo, &d.MatchShotCount,
			&d.TargetName, &d.ScoringMode, &d.Glueck, &d.Teile); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ----------------------------------------------------------------------------
// Disziplinen-Verwaltung (CRUD)
// ----------------------------------------------------------------------------

// DisciplineFull enthaelt alle verwaltungsrelevanten Felder einer Disziplin.
type DisciplineFull struct {
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	RuleNo           string  `json:"rule_no"`
	DistanceM        float64 `json:"distance_m"`
	TargetID         string  `json:"target_id"`
	TargetName       string  `json:"target_name"`
	MatchShotCount   int     `json:"match_shot_count"`
	MaxSightingShots *int    `json:"max_sighting_shots"` // nil = unbegrenzt
	ShotsPerSeries   int     `json:"shots_per_series"`
	DecimalScoring   bool    `json:"decimal_scoring"`
	MatchTimeS       *int    `json:"match_time_s"` // nil = keine Begrenzung
	// Zeitregel: CombinedTime (Standard) = MatchTimeS ist die Gesamtzeit fuer
	// Probe und Wertung, sonst SightingTimeS (Probe) + MatchTimeS (Wertung)
	// getrennt. nil beim Update = unveraendert.
	CombinedTime    *bool  `json:"combined_time"`
	SightingTimeS   *int   `json:"sighting_time_s"`
	Active          bool   `json:"active"`
	Notes           string `json:"notes"`
	StandPCTargetNo int    `json:"standpc_target_no"` // Scheibenummer im StandPC (0 = nicht gesetzt)
	// Anzeige steuert, was am Stand-PC während des Schießens tatsächlich
	// gezeigt wird: "voll" (Standard), "teilverdeckt" (Trefferbild grafisch,
	// aber Ring/Zehntel/Teiler als "-"), "verdeckt" (auch kein Trefferbild,
	// nur "-") - siehe standpc/web.go maskShot.
	Anzeige string `json:"anzeige"`
	// ScoringMode: "elektronisch" (Standard, Stand-PC/TDOA) oder "papier"
	// (Papierscheibe, wird per Disag-Wertmaschine oder manuell erfasst -
	// siehe migrations/055, manual_result.go). WertmaschineCaliberMM fuellt
	// das "KAL="-Feld im RM-IV-Konfigstring, nur fuer Zentralfeuer-Scheiben
	// relevant, sonst nil.
	ScoringMode           string   `json:"scoring_mode"`
	WertmaschineCaliberMM *float64 `json:"wertmaschine_caliber_mm"`
	// RMIIIConfigOverride: fest hinterlegter 9-stelliger RM-III-Einstellungs-
	// string, der die automatische Berechnung (wertmaschine_config.go
	// computeRMIIIConfig) ersetzt, wenn nicht leer - siehe migrations/058.
	// Grund: die automatische Berechnung war mit echter Hardware mehrfach
	// nachweislich fehlerhaft (falsche Ziffernbedeutung/Geraete-Eigenheiten),
	// ein manuelles Override ist daher der zuverlaessigere Weg fuer den
	// produktiven Einsatz. Leer = automatische Berechnung wird weiter
	// verwendet.
	RMIIIConfigOverride string `json:"rmiii_config_override"`
	// RMIVConfigOverride: analog RMIIIConfigOverride, aber fuer das RM-IV/
	// RMIII-Win-Protokoll (SCH=...;-Format, siehe migrations/066 und
	// wertmaschine_config.go BuildDisagConfig case "rmiv"). Unabhaengig vom
	// RM-III-Override - eine Papier-Disziplin kann beide gleichzeitig
	// gesetzt haben, je nachdem an welchem Wertungs-PC (rmiii vs.
	// rmiv/rmiii-win) sie erfasst wird.
	RMIVConfigOverride string `json:"rmiv_config_override"`
	// Glücksscheiben (migrations/099): TargetGlueckNo = Katalognummer der
	// gewählten Scheibe (nur lesend, nil = Ringscheibe), GlueckWertung =
	// Wertungsmethode (zentrum/lochrand-best/lochrand-summe, "" = Vorschlag
	// der Scheibe).
	TargetGlueckNo *int   `json:"target_glueck_no"`
	GlueckWertung  string `json:"glueck_wertung"`
	// Parts: Teile einer mehrteiligen Disziplin (leer = einteilig), siehe
	// discipline_parts.go
	Parts []DisciplinePart `json:"parts"`
}

// TargetRef wird fuer Auswahlfelder in der Disziplin-Verwaltung benoetigt.
type TargetRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Glücksscheibe: Katalognummer, vorgeschlagene Wertungsmethode und
	// Herkunft ("eigen"/"vordruck") - nil bei Ringscheiben.
	Glueck *TargetGlueckRef `json:"glueck,omitempty"`
}

type TargetGlueckRef struct {
	No      int    `json:"no"`
	Scoring string `json:"scoring"`
	Source  string `json:"source"`
}

func (s *Store) ListTargets(ctx context.Context) ([]TargetRef, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, name, glueck_no FROM targets ORDER BY glueck_no NULLS FIRST, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TargetRef
	for rows.Next() {
		var t TargetRef
		var no *int
		if err := rows.Scan(&t.ID, &t.Name, &no); err != nil {
			return nil, err
		}
		if g := glueckByNo(no); g != nil {
			t.Glueck = &TargetGlueckRef{No: g.No, Scoring: g.Scoring, Source: g.Source}
		} else if no != nil {
			continue // Katalogscheibe gibt es in dieser Version nicht mehr
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) ListDisciplinesFull(ctx context.Context) ([]DisciplineFull, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT d.id, d.name, COALESCE(d.rule_no,''),
		       d.distance_m, d.target_id, COALESCE(t.name,''),
		       d.match_shot_count, d.max_sighting_shots,
		       d.shots_per_series, d.decimal_scoring,
		       d.match_time_s, d.combined_time, d.sighting_time_s, d.active, COALESCE(d.notes,''),
		       d.standpc_target_no, d.anzeige,
		       d.scoring_mode, d.wertmaschine_caliber_mm,
		       COALESCE(d.rmiii_config_override,''), COALESCE(d.rmiv_config_override,''),
		       t.glueck_no, COALESCE(d.glueck_wertung,''), d.parts
		FROM disciplines d
		LEFT JOIN targets t ON t.id = d.target_id
		ORDER BY d.active DESC, d.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DisciplineFull
	for rows.Next() {
		var d DisciplineFull
		var parts []byte
		if err := rows.Scan(
			&d.ID, &d.Name, &d.RuleNo,
			&d.DistanceM, &d.TargetID, &d.TargetName,
			&d.MatchShotCount, &d.MaxSightingShots,
			&d.ShotsPerSeries, &d.DecimalScoring,
			&d.MatchTimeS, &d.CombinedTime, &d.SightingTimeS, &d.Active, &d.Notes,
			&d.StandPCTargetNo, &d.Anzeige,
			&d.ScoringMode, &d.WertmaschineCaliberMM,
			&d.RMIIIConfigOverride, &d.RMIVConfigOverride,
			&d.TargetGlueckNo, &d.GlueckWertung, &parts,
		); err != nil {
			return nil, err
		}
		if len(parts) > 0 {
			_ = json.Unmarshal(parts, &d.Parts)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) CreateDiscipline(ctx context.Context, d DisciplineFull) (string, error) {
	if err := normalizeParts(&d); err != nil {
		return "", err
	}
	anzeige := d.Anzeige
	if anzeige == "" {
		anzeige = "voll"
	}
	scoringMode := d.ScoringMode
	if scoringMode == "" {
		scoringMode = "elektronisch"
	}
	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO disciplines
		  (name, rule_no, distance_m, target_id,
		   match_shot_count, max_sighting_shots, shots_per_series,
		   decimal_scoring, match_time_s, active, notes, anzeige,
		   scoring_mode, wertmaschine_caliber_mm, rmiii_config_override, rmiv_config_override,
		   combined_time, sighting_time_s, glueck_wertung, parts)
		VALUES ($1, NULLIF($2,''), $3, $4,
		        $5, $6, $7, $8, $9, $10, NULLIF($11,''), $12, $13, $14, NULLIF($15,''), NULLIF($16,''),
		        COALESCE($17, TRUE), $18, NULLIF($19,''), $20::jsonb)
		RETURNING id`,
		d.Name, d.RuleNo, d.DistanceM, d.TargetID,
		d.MatchShotCount, d.MaxSightingShots, d.ShotsPerSeries,
		d.DecimalScoring, d.MatchTimeS, d.Active, d.Notes, anzeige,
		scoringMode, d.WertmaschineCaliberMM, d.RMIIIConfigOverride, d.RMIVConfigOverride,
		d.CombinedTime, d.SightingTimeS, d.GlueckWertung, partsJSON(d.Parts),
	).Scan(&id)
	return id, err
}

func (s *Store) UpdateDiscipline(ctx context.Context, d DisciplineFull) error {
	if err := normalizeParts(&d); err != nil {
		return err
	}
	anzeige := d.Anzeige
	if anzeige == "" {
		anzeige = "voll"
	}
	scoringMode := d.ScoringMode
	if scoringMode == "" {
		scoringMode = "elektronisch"
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE disciplines SET
		  name                    = $1,
		  rule_no                 = NULLIF($2,''),
		  distance_m              = $3,
		  target_id               = $4,
		  match_shot_count        = $5,
		  max_sighting_shots      = $6,
		  shots_per_series        = $7,
		  decimal_scoring         = $8,
		  match_time_s            = $9,
		  active                  = $10,
		  notes                   = NULLIF($11,''),
		  standpc_target_no       = $13,
		  anzeige                 = $14,
		  scoring_mode            = $15,
		  wertmaschine_caliber_mm = $16,
		  rmiii_config_override   = NULLIF($17,''),
		  rmiv_config_override    = NULLIF($18,''),
		  combined_time           = COALESCE($19, combined_time),
		  sighting_time_s         = CASE WHEN $19::bool IS NULL THEN sighting_time_s ELSE $20 END,
		  glueck_wertung          = NULLIF($21,''),
		  parts                   = $22::jsonb
		WHERE id = $12`,
		d.Name, d.RuleNo, d.DistanceM, d.TargetID,
		d.MatchShotCount, d.MaxSightingShots, d.ShotsPerSeries,
		d.DecimalScoring, d.MatchTimeS, d.Active, d.Notes, d.ID, d.StandPCTargetNo, anzeige,
		scoringMode, d.WertmaschineCaliberMM, d.RMIIIConfigOverride, d.RMIVConfigOverride,
		d.CombinedTime, d.SightingTimeS, d.GlueckWertung, partsJSON(d.Parts),
	)
	return err
}

func (s *Store) DeleteDiscipline(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx,
		`DELETE FROM disciplines WHERE id = $1`, id)
	return err
}

// ----------------------------------------------------------------------------
// Sitzungssteuerung – das Kernstueck der Standsteuerung
// ----------------------------------------------------------------------------

var ErrLaneBusy = errors.New("Stand ist bereits belegt")
var ErrLaneInSelfService = errors.New("Stand ist für Selbstbedienung reserviert")

// ErrLanePSPending: dem Stand ist ein Preisschießen-Teilnehmer zugewiesen,
// der dort noch seine Scheibe wählen muss (ps_lane_pending). Wickelt
// ErrLaneInSelfService ein - Stellen, die nur darauf prüfen, behandeln den
// Stand damit ebenfalls als reserviert (HTTP 409).
const psPendingMsg = "ist einem Preisschießen-Teilnehmer zugewiesen, der dort noch seine Scheibe wählen muss – " +
	"am Stand im Preisschießen-Menü „Stand freigeben“ oder die Zuweisung im Preis- & Vereinsschießen aufheben"

var ErrLanePSPending = &wrapErr{msg: "Stand " + psPendingMsg, inner: ErrLaneInSelfService}

// wrapErr: eigene Meldung, errors.Is trifft zusätzlich inner.
type wrapErr struct {
	msg   string
	inner error
}

func (e *wrapErr) Error() string { return e.msg }
func (e *wrapErr) Unwrap() error { return e.inner }

// ErrShooterBusy: der Schuetze steht bereits auf einem anderen (echten)
// Stand - ein Schuetze kann nicht gleichzeitig an zwei Staenden schiessen.
// Die konkrete Meldung (Name, Stand) kommt als wrapErr, errors.Is trifft diese Variable.
var ErrShooterBusy = errors.New("Schütze ist bereits auf einem anderen Stand eingeteilt")

var ErrDisciplinePaperOnly = errors.New("Papierscheiben-Disziplin darf nicht auf eine echte Stand-PC-Bahn zugewiesen werden")

// AssignLane belegt einen Stand: legt eine Session an (Status 'assigned').
// Nutzt die aktuell gueltige Kalibrierung des Stands; existiert keine,
// wird eine Default-Kalibrierung angelegt (Inbetriebnahme-Komfort). Fuer
// eine normale (Buero-/Admin-seitige) Zuweisung ist ein im Preisschiessen-
// Selbstbedienungsmodus reservierter Stand tabu (ErrLaneInSelfService).
func (s *Store) AssignLane(ctx context.Context, laneNo int,
	shooterID, disciplineID, eventID string) (string, error) {
	return s.assignLane(ctx, laneNo, shooterID, disciplineID, eventID, false, false)
}

// MaintenanceShooterName: Anzeigename einer Wartungs-Session (sessions.
// maintenance, siehe migrations/071) - Standsteuerung, Stand-PC-Anzeige und
// Simulator-Ergebnisliste zeigen ihn statt "anonym".
const MaintenanceShooterName = "Wartungs-Schütze"

// AssignLaneMaintenance belegt den Stand mit dem Wartungs-Schuetzen (nur
// Admin, siehe api.go assignLaneMaintenance): anonyme Session ohne
// Veranstaltung mit maintenance=true. Die Schuesse werden vom Stand-PC wie
// jede andere Session samt Rohdaten gespeichert und stehen danach im
// Simulator fuer die Kalibrierung zur Verfuegung.
func (s *Store) AssignLaneMaintenance(ctx context.Context, laneNo int, disciplineID string, paperFeedOff bool) (string, error) {
	id, err := s.assignLane(ctx, laneNo, "", disciplineID, "", false, true)
	if err != nil || !paperFeedOff {
		return id, err
	}
	return id, s.SetMaintenancePaperFeed(ctx, laneNo, true)
}

// ErrNoMaintenance: Stand ist nicht mit dem Wartungs-Schuetzen belegt.
var ErrNoMaintenance = errors.New("Stand ist nicht mit dem Wartungs-Schützen belegt")

// SetMaintenancePaperFeed schaltet den Papiervorschub der laufenden
// Wartungs-Session eines Stands ab (off=true) bzw. wieder ein - fuer die
// Fotokalibrierung (mehrere Schuesse auf dasselbe Papier). Der Stand-PC setzt
// am Messrahmen SET PAPERAUTO (standpc/maintenance_paper.go).
func (s *Store) SetMaintenancePaperFeed(ctx context.Context, laneNo int, off bool) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var sessionID, laneID string
	err = tx.QueryRow(ctx, `
		UPDATE sessions se SET paper_feed_off = $2
		FROM lanes l
		WHERE l.id = se.lane_id AND l.lane_no = $1 AND se.maintenance
		  AND se.status IN ('assigned','sighting','match','paused')
		RETURNING se.id::text, l.id::text`, laneNo, off).Scan(&sessionID, &laneID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNoMaintenance
	}
	if err != nil {
		return err
	}
	if err := writeAudit(ctx, tx, auditEntry{
		Action: "maintenance_paper_feed", SessionID: &sessionID, LaneID: &laneID,
		Details: map[string]any{"lane_no": laneNo, "paper_feed_off": off},
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// AssignLaneSelfService ist die Preisschiessen-interne Variante von
// AssignLane: wird von AssignTeilnehmerLane aufgerufen, NACHDEM sich ein
// Teilnehmer am Selbstbedienungs-Stand selbst eine Scheibe ausgewaehlt hat -
// der Stand ist zu diesem Zeitpunkt bereits (und bleibt laut
// ps_lane_selfservice-Design ueber mehrere Teilnehmer-Durchgaenge hinweg)
// im Selbstbedienungsmodus reserviert. Der Selbstbedienungs-Check in
// assignLane wuerde diesen ganz normalen, erwarteten Ablauf sonst
// faelschlich mit ErrLaneInSelfService blockieren - Bugfix: "Fehler: Stand
// ist im Preisschießen-Selbstbedienungsmodus" beim Scheibe-Auswaehlen.
func (s *Store) AssignLaneSelfService(ctx context.Context, laneNo int,
	shooterID, disciplineID, eventID string) (string, error) {
	return s.assignLane(ctx, laneNo, shooterID, disciplineID, eventID, true, false)
}

func (s *Store) assignLane(ctx context.Context, laneNo int,
	shooterID, disciplineID, eventID string, allowSelfService, maintenance bool) (string, error) {

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)

	var laneID string
	var laneVirtual bool
	if err := tx.QueryRow(ctx,
		`SELECT id, virtual FROM lanes WHERE lane_no=$1 AND active FOR UPDATE`,
		laneNo).Scan(&laneID, &laneVirtual); err != nil {
		return "", fmt.Errorf("Stand %d: %w", laneNo, err)
	}

	// Papierscheiben-Disziplinen (scoring_mode='papier', siehe migrations/055)
	// duerfen nur auf eine virtuelle Bahn (migrations/057) zugewiesen werden -
	// eine echte Stand-PC-Bahn fuer eine Disziplin zu belegen, die gar nicht
	// elektronisch geschossen wird, ergibt physisch keinen Sinn. Umgekehrt
	// bleibt eine elektronische Disziplin auch auf einer virtuellen Bahn
	// erlaubt (z.B. manuelle Nacherfassung eines an anderer Anlage
	// vorgeschossenen Rundenwettkampf-Ergebnisses).
	if !laneVirtual {
		var scoringMode string
		if err := tx.QueryRow(ctx,
			`SELECT scoring_mode FROM disciplines WHERE id=$1`, disciplineID,
		).Scan(&scoringMode); err != nil {
			return "", fmt.Errorf("Disziplin: %w", err)
		}
		if scoringMode == "papier" {
			return "", ErrDisciplinePaperOnly
		}
	}

	// Schon belegt? Gilt nur fuer echte Staende - eine virtuelle Bahn
	// (manuelle Eingabe, Wertmaschinen, Import lokaler Durchgaenge) nimmt
	// beliebig viele gleichzeitige Erfassungen auf, sonst bekaeme z.B. die
	// zweite von zwei parallel abschickenden Wertmaschinen "Stand belegt".
	if !laneVirtual {
		var busy int
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*) FROM sessions
			WHERE lane_id=$1 AND status IN ('assigned','sighting','match','paused')`,
			laneID).Scan(&busy); err != nil {
			return "", err
		}
		if busy > 0 {
			return "", ErrLaneBusy
		}
	}

	// Derselbe Schuetze schon auf einem anderen echten Stand? Advisory-Lock
	// pro Schuetze: zwei gleichzeitige Belegungen auf verschiedenen Staenden
	// sperren sich sonst nicht gegenseitig (FOR UPDATE nur je Stand).
	// Virtuelle Bahnen (manuelle Eingabe, Wertmaschine) zaehlen nicht.
	if !laneVirtual && shooterID != "" {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('assign-shooter:' || $1))`, shooterID); err != nil {
			return "", err
		}
		var andererStand int
		var name string
		err := tx.QueryRow(ctx, `
			SELECT l.lane_no, COALESCE(NULLIF(trim(sh.first_name || ' ' || sh.last_name), ''), 'Schütze')
			FROM sessions se
			JOIN lanes l ON l.id = se.lane_id AND NOT l.virtual
			JOIN shooters sh ON sh.id = se.shooter_id
			WHERE se.shooter_id = $1::uuid AND se.status IN ('assigned','sighting','match','paused')
			ORDER BY l.lane_no LIMIT 1`, shooterID).Scan(&andererStand, &name)
		if err == nil {
			return "", &wrapErr{msg: fmt.Sprintf("%s ist bereits auf Stand %d eingeteilt – dort zuerst freigeben", name, andererStand),
				inner: ErrShooterBusy}
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return "", err
		}
	}

	// Im Preisschiessen-Selbstbedienungsmodus reserviert (ps_lane_selfservice,
	// siehe migrations/047) - hat KEINE aktive Session (busy-Check oben greift
	// nicht), darf aber trotzdem nicht regulaer belegt werden, solange der
	// Stand auf einen sich selbst auswaehlenden Preisschiessen-Teilnehmer
	// wartet. Erst "Preisschiessmodus verlassen" (LeaveSelfServiceMode) gibt
	// den Stand fuer normale Zuweisungen frei.
	var inSelfService bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM ps_lane_selfservice WHERE lane_id=$1)`,
		laneID).Scan(&inSelfService); err != nil {
		return "", err
	}
	if inSelfService && !allowSelfService {
		return "", ErrLaneInSelfService
	}
	// Wartende Preisschießen-Zuweisung (ps_lane_pending): der Stand ist für
	// einen Teilnehmer vorgesehen - eine normale Belegung (Standsteuerung,
	// Spiel, Meisterschaft ...) darf ihn nicht übernehmen, sonst laufen am
	// Stand-PC Preisschießen-Menü und fremde Session gleichzeitig. Der
	// Preisschießen-Ablauf selbst (allowSelfService) belegt genau diesen Stand.
	if !allowSelfService {
		var pending bool
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM ps_lane_pending WHERE lane_id=$1)`, laneID).Scan(&pending); err != nil {
			return "", err
		}
		if pending {
			return "", ErrLanePSPending
		}
	}

	// Aktuelle Kalibrierung holen oder Default anlegen
	var calID string
	err = tx.QueryRow(ctx, `
		SELECT id FROM calibrations
		WHERE lane_id=$1 AND valid_to IS NULL
		ORDER BY valid_from DESC LIMIT 1`, laneID).Scan(&calID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `
			INSERT INTO calibrations
			  (lane_id, sensor_pos, plate_angle_deg, sound_speed_mps, notes)
			VALUES ($1,
			  '[{"x":0,"y":0},{"x":250,"y":0},{"x":250,"y":250},{"x":0,"y":250}]',
			  30, 3000, 'AUTO-DEFAULT – bitte kalibrieren!')
			RETURNING id`, laneID).Scan(&calID)
	}
	if err != nil {
		return "", fmt.Errorf("Kalibrierung: %w", err)
	}

	var sessionID string
	err = tx.QueryRow(ctx, `
		INSERT INTO sessions
		  (lane_id, calibration_id, discipline_id, shooter_id, event_id, status, maintenance)
		VALUES ($1::uuid, $2::uuid, $3::uuid, NULLIF($4,'')::uuid, NULLIF($5,'')::uuid, 'assigned', $6)
		RETURNING id`,
		laneID, calID, disciplineID, shooterID, eventID, maintenance).Scan(&sessionID)
	if err != nil {
		return "", err
	}

	if err := writeAudit(ctx, tx, auditEntry{
		Action: "session_started", SessionID: &sessionID, LaneID: &laneID,
		Details: map[string]any{"shooter": shooterID, "discipline": disciplineID,
			"maintenance": maintenance, "lane_no": laneNo},
	}); err != nil {
		return "", err
	}
	return sessionID, tx.Commit(ctx)
}

// SetSessionStatus: assigned -> sighting -> match -> finished etc.
func (s *Store) SetSessionStatus(ctx context.Context, sessionID, status string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE sessions SET
		  status     = $2::session_status,
		  started_at = CASE WHEN started_at IS NULL
		                     AND $2 IN ('sighting','match')
		                    THEN now() ELSE started_at END,
		  finished_at = CASE WHEN $2 IN ('finished','aborted')
		                     THEN now() ELSE finished_at END,
		  match_started_at = CASE WHEN $2 = 'match' AND match_started_at IS NULL
		                     THEN now() ELSE match_started_at END
		WHERE id = $1`, sessionID, status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errNotFound(fmt.Sprintf("Session %s nicht gefunden", sessionID))
	}
	if status == "match" {
		s.setMatchPart(ctx, sessionID)
	}
	if status == "finished" || status == "aborted" {
		_ = writeAudit(ctx, s.pool, auditEntry{Action: "session_finished", SessionID: &sessionID,
			Details: map[string]any{"status": status}})
	}
	return nil
}

// ActiveSessionForLane: der Endpunkt, den die STAND-PCs pollen.
// Liefert die aktive Session inkl. Kalibrierung als JSON.
func (s *Store) ActiveSessionForLane(ctx context.Context, laneNo int) (map[string]any, error) {
	var (
		sessionID, status, discipline string
		shooterName                   string
		sensorPos                     []byte
		plateAngle, soundSpeed        float64
		offX, offY                    float64
	)
	var eventName, eventType, targetName string
	var trialShots, scoringShots, shotsPerSeries int
	var decimalScoring bool
	var anzeige, glueckWertung string
	var glueckNo *int
	var lastShotNo, probeCount, wertungShotsFired int
	var maintenance, paperFeedOff bool
	var stechenNo, baseRings int
	var baseDecimal float64
	var stechenStart *time.Time
	var tm sessionTiming
	var partsRaw []byte
	var seriesStart *time.Time
	var seriesSeq int
	var matchPart *int
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(ev.time_mode, (SELECT default_time_mode FROM app_settings WHERE id=1), 'soft'),
		       COALESCE(ev.switch_mode, 'individuell'), d.combined_time,
		       COALESCE(d.sighting_time_s, 0), COALESCE(d.match_time_s, 0), se.time_bonus_s,
		       -- zentral: Zeit laeuft nur ab "Zeit starten"
		       CASE WHEN ev.switch_mode = 'zentral' AND NOT d.combined_time AND COALESCE(d.sighting_time_s,0) > 0
		            THEN se.time_started_at ELSE COALESCE(se.time_started_at, se.started_at) END,
		       se.match_started_at, COALESCE(se.time_started_at, se.started_at),
		       COALESCE(se.stechen_no, 0),
		       COALESCE((SELECT total_rings   FROM v_session_results WHERE session_id = se.stechen_of), 0),
		       COALESCE((SELECT total_decimal FROM v_session_results WHERE session_id = se.stechen_of), 0),
		       se.id, se.status, d.name, COALESCE(se.maintenance, false),
		       CASE WHEN se.maintenance THEN $2
		            ELSE COALESCE(sh.last_name || ', ' || sh.first_name, '') END,
		       c.sensor_pos, c.plate_angle_deg, c.sound_speed_mps,
		       c.plate_offset_x, c.plate_offset_y,
		       COALESCE(ev.name, (SELECT 'Spiel: ' || sp.name FROM spiel_staende st
		                          JOIN spiele sp ON sp.id = st.spiel_id
		                          WHERE st.session_id = se.id LIMIT 1), ''),
		       COALESCE(ev.type::text,''),
		       COALESCE(d.max_sighting_shots,-1), d.match_shot_count,
		       d.shots_per_series, d.decimal_scoring, tg.name, d.anzeige,
		       tg.glueck_no, COALESCE(d.glueck_wertung,''),
		       COALESCE((SELECT MAX(shot_no) FROM shots WHERE session_id=se.id), 0),
		       COALESCE((SELECT COUNT(*) FROM shots
		                 WHERE session_id=se.id AND kind='sighting' AND status='valid'), 0),
		       COALESCE((SELECT COUNT(*) FROM shots
		                 WHERE session_id=se.id AND kind='match' AND status='valid'), 0),
		       d.parts, se.series_start_at, se.series_seq, se.match_part,
		       COALESCE(se.maintenance AND se.paper_feed_off, false)
		FROM sessions se
		JOIN lanes l        ON l.id  = se.lane_id
		JOIN disciplines d  ON d.id  = se.discipline_id
		JOIN targets tg     ON tg.id = d.target_id
		JOIN calibrations c ON c.id  = se.calibration_id
		LEFT JOIN shooters sh ON sh.id = se.shooter_id
		LEFT JOIN events ev   ON ev.id = se.event_id
		WHERE l.lane_no = $1
		  AND se.status IN ('assigned','sighting','match','paused')
		ORDER BY se.started_at DESC NULLS LAST LIMIT 1`,
		laneNo, MaintenanceShooterName).Scan(&tm.Mode, &tm.Switch, &tm.Combined, &tm.SightingS, &tm.MatchS, &tm.BonusS,
		&tm.Start, &tm.MatchStart, &stechenStart, &stechenNo, &baseRings, &baseDecimal, &sessionID, &status, &discipline, &maintenance, &shooterName,
		&sensorPos, &plateAngle, &soundSpeed, &offX, &offY,
		&eventName, &eventType,
		&trialShots, &scoringShots, &shotsPerSeries, &decimalScoring, &targetName, &anzeige,
		&glueckNo, &glueckWertung,
		&lastShotNo, &probeCount, &wertungShotsFired,
		&partsRaw, &seriesStart, &seriesSeq, &matchPart, &paperFeedOff)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil // Stand frei -> Stand-PC arbeitet ohne Session
	}
	if err != nil {
		return nil, err
	}
	// StandPC-Scheibennummer (welche der 4 lokal bekannten Scheibenformen
	// LG/ZS/SP/LP der Stand-PC fuer Grafik+Scoring verwenden soll) wird aus
	// dem Scheibennamen abgeleitet, nicht mehr aus einem manuell gepflegten
	// Feld - siehe target_geometry.go matchTargetNoByName. 0 = unbekannt,
	// Stand-PC faellt dann lokal auf Scheibe 1 (LG) zurueck.
	targetNo, _ := matchTargetNoByName(targetName)
	// Glücksscheibe: Katalognummer (101.., siehe glueck.go) - der Stand-PC
	// kennt denselben Katalog und wertet mit glueck_wertung.
	if g := glueckByNo(glueckNo); g != nil {
		targetNo = g.No
	}
	// mode: Signal an den Stand-PC, per Standsteuerung (Server) ausgeloeste
	// Probe->Wertung-Umschaltungen zu uebernehmen (siehe standpc/session.go
	// poll(), Feld serverSession.Mode) - ohne dieses Feld bleibt ein am
	// Server geklickter "Wertung"-Button ohne jede Wirkung auf den Stand-PC:
	// die Session zeigt dort korrekt "match", der Stand-PC zaehlt aber
	// unbeeindruckt in seinem lokalen (weiterhin "probe") Modus weiter.
	mode := ""
	if status == "match" {
		mode = "wertung"
	}
	// Stechschuss (rwk_stechen.go): genau ein Wertungsschuss ohne Probe,
	// Durchgang 1-3 in vollen Ringen, ab dem 4. Zehntel; das Gesamtergebnis
	// der Wertungs-Session wird zur Anzeige mitgeliefert. Schiesszeit 50 s
	// je Stechschuss, vor dem ersten 2 Minuten Vorbereitung (kein Schuss
	// wird gewertet); Countdown mindestens "soft".
	baseTotal := ""
	if stechenNo > 0 {
		trialShots, scoringShots, mode = 0, 1, "wertung"
		if decimalScoring {
			baseTotal = fmt.Sprintf("%.1f", baseDecimal)
		} else {
			baseTotal = fmt.Sprintf("%d", baseRings)
		}
		decimalScoring = stechenNo > stechenRingRounds
		eventName = fmt.Sprintf("%s – Stechschuss %d", eventName, stechenNo)
		tm.Combined, tm.SightingS, tm.MatchS, tm.MatchStart = true, 0, stechenShotS, nil
		tm.Start = stechenStart
		tm.PrepS = 0
		if stechenNo == 1 {
			tm.PrepS = stechenPrepS
		}
		if tm.Mode != "hard" {
			tm.Mode = "soft"
		}
	}
	// Wartung ohne Schiesszeit
	if maintenance {
		tm.MatchS = 0
	}
	// Mehrteilige Disziplin (discipline_parts.go): Teile, aktueller Teil und
	// dessen Probeschuesse; die Wertungsfreigabe der Standsteuerung gilt nur
	// fuer den freigegebenen Teil (sessions.match_part)
	var parts any
	partNo := 0
	if pi, err := s.loadSessionParts(ctx, sessionID, partsRaw, wertungShotsFired); err == nil && pi != nil && stechenNo == 0 {
		parts, partNo, probeCount = pi.Parts, pi.PartNo, pi.ProbeInPart
		if mode == "wertung" && matchPart != nil && *matchPart < partNo {
			mode = ""
		}
	}
	var seriesStartMs int64
	if seriesStart != nil {
		seriesStartMs = seriesStart.UnixMilli()
	}
	return map[string]any{
		"parts":           parts,
		"part_no":         partNo,
		"series_start_ms": seriesStartMs,
		"series_seq":      seriesSeq,
		// Serien-Takt: Zeitmodus des Wettkampfs, auch wenn die Disziplin
		// selbst keine Gesamtzeit hat (timing.mode ist dann "uhrzeit")
		"series_hard": tm.Mode == "hard",
		// Schiesszeit (siehe sessionTiming): der Stand-PC zeigt Uhrzeit oder
		// Countdown rechts unten und sperrt bei "hard" Schuesse nach Ablauf
		"timing":     tm.json(),
		"stechen_no": stechenNo,
		"base_total": baseTotal,
		"session_id": sessionID,
		"status":     status,
		"mode":       mode,
		// Wartungs-Schuetze (migrations/071): der Stand-PC schaltet dafuer
		// automatisch die Rohdaten (SET RAWLOG=1) fuer die Kalibrierung ein,
		// siehe standpc/maintenance_rawlog.go.
		"maintenance":     maintenance,
		// Fotokalibrierung: Papiervorschub am Messrahmen aus (migrations/121,
		// standpc/maintenance_paper.go), nur bei Wartung
		"paper_feed_off":  paperFeedOff,
		"discipline":      discipline,
		"shooter":         shooterName,
		"sensor_pos":      jsonRaw(sensorPos),
		"plate_angle_deg": plateAngle,
		"sound_speed_mps": soundSpeed,
		"plate_offset_x":  offX,
		"plate_offset_y":  offY,
		"event_name":      eventName,
		"event_type":      eventType,
		// Disziplinparameter direkt mitgeliefert (statt dass der Stand-PC sie
		// per Namen aus seiner eigenen, potenziell veralteten/unvollstaendigen
		// disciplines.json nachschlagen muss - Server ist hier die einzige
		// Wahrheitsquelle, siehe Bugfix "Scheibe wird nicht automatisch
		// beendet" bei lokal unbekannten Disziplinnamen).
		"trial_shots":      trialShots,
		"scoring_shots":    scoringShots,
		"shots_per_series": shotsPerSeries,
		"decimal_scoring":  decimalScoring,
		"target_no":        targetNo,
		"glueck_wertung":   glueckWertung,
		// Anzeige-Modus (voll/teilverdeckt/verdeckt) - der Stand-PC blendet
		// Ring/Zehntel/Teiler (und bei "verdeckt" das Trefferbild) je nach
		// Wert aus, siehe standpc/web.go maskShot.
		"anzeige": anzeige,
		// Authoritativer Schusszaehler-Stand dieser Session (server-seitig
		// aus den tatsaechlich gespeicherten Schuessen ermittelt) - der
		// Stand-PC uebernimmt das bei JEDER neuen Zuweisung dieser Session
		// (Neustart am selben Stand, aber auch Standwechsel auf einen ANDEREN
		// Stand-PC), statt sich auf lokale Zustandsdateien zu verlassen, die
		// bei einem Standwechsel naturgemaess nicht existieren wuerden -
		// siehe Bugfix "doppelte Seriennummern nach Standwechsel/Neustart".
		"last_shot_no":        lastShotNo,
		"probe_count":         probeCount,
		"wertung_shots_fired": wertungShotsFired,
	}, nil
}

// sessionTiming: Schiesszeit einer Session fuer den Stand-PC.
type sessionTiming struct {
	Mode       string // uhrzeit | soft | hard
	Switch     string // individuell | zentral | automatisch
	Combined   bool   // Gesamtzeit (MatchS) fuer Probe und Wertung
	SightingS  int    // Probezeit bei getrennten Zeiten
	MatchS     int    // Gesamt- bzw. Wertungszeit, 0 = keine Zeit
	BonusS     int    // Zeitgutschrift
	PrepS      int    // Vorbereitungszeit vor der Schiesszeit (Stechen), kein Schuss gewertet
	Start      *time.Time
	MatchStart *time.Time
}

func (t sessionTiming) json() map[string]any {
	ms := func(p *time.Time) int64 {
		if p == nil {
			return 0
		}
		return p.UnixMilli()
	}
	mode := t.Mode
	if t.MatchS <= 0 {
		mode = "uhrzeit" // ohne Zeit in der Disziplin nur die Uhrzeit
	}
	// Umschalten: bei Gesamtzeit (oder ohne Probezeit) immer individuell
	sw := t.Switch
	if t.Combined || t.SightingS <= 0 || t.MatchS <= 0 || sw == "" {
		sw = "individuell"
	}
	return map[string]any{
		"mode":            mode,
		"switch":          sw,
		"combined":        t.Combined,
		"sighting_time_s": t.SightingS,
		"match_time_s":    t.MatchS,
		"bonus_s":         t.BonusS,
		"prep_s":          t.PrepS,
		"start_ms":        ms(t.Start),
		"match_start_ms":  ms(t.MatchStart),
		"server_now_ms":   time.Now().UnixMilli(),
	}
}

// StartSessionTime: "Zeit starten" (Standsteuerung) fuer die aktive Session
// eines Stands - die Schiesszeit laeuft ab jetzt.
func (s *Store) StartSessionTime(ctx context.Context, laneNo int) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE sessions se SET time_started_at = now(), match_started_at = NULL
		FROM lanes l
		WHERE l.id = se.lane_id AND l.lane_no = $1
		  AND se.status IN ('assigned','sighting','match','paused')
		  AND NOT EXISTS (SELECT 1 FROM shots WHERE session_id = se.id AND kind = 'match')`, laneNo)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("Stand %d: nicht belegt oder Wertung bereits begonnen", laneNo)
	}
	return nil
}

// SessionShots: alle Schuesse einer Session (fuer Anzeige/Reload)
func (s *Store) SessionShots(ctx context.Context, sessionID string) ([]map[string]any, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT shot_no, kind::text, status::text, x_mm, y_mm, ring, decimal_value,
		       is_inner_ten, center_distance, fired_at,
		       corrected_x_mm, corrected_y_mm, corrected_ring, corrected_decimal_value,
		       corrected_is_inner_ten, corrected_center_distance, corrected_at, corrected_by,
		       COALESCE(part_no, 0)
		FROM shots WHERE session_id=$1 ORDER BY shot_no`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var (
			no           int
			kind, status string
			innerTen     bool
			firedAt      time.Time

			// x_mm/y_mm/ring/decimal_value/center_distance sind in der DB
			// nullable (shots-Schema) - bei manuellen/Wertmaschinen-Schuessen
			// real NULL: Sammelzeilen (Serie/Gesamt, siehe manual_result.go)
			// haben keine Einzelposition, und ein vom Geraet als unlesbar
			// gemeldeter Schuss (RM III Ring "?.?") hat weder Ring noch
			// Position. Frueher hier als nicht-Pointer gescannt, was bei
			// solchen Zeilen mit "cannot scan NULL into *float64" abbrach.
			x, y, dec, div *float64
			ring           *int

			cX, cY, cDec, cDiv *float64
			cRing              *int
			cInnerTen          *bool
			cAt                *time.Time
			cBy                *string
			partNo             int
		)
		if err := rows.Scan(&no, &kind, &status, &x, &y, &ring, &dec,
			&innerTen, &div, &firedAt,
			&cX, &cY, &cRing, &cDec, &cInnerTen, &cDiv, &cAt, &cBy, &partNo); err != nil {
			return nil, err
		}
		m := map[string]any{
			"shot_no": no, "kind": kind, "status": status, "x_mm": x, "y_mm": y,
			"ring": ring, "decimal": dec, "inner_ten": innerTen,
			"center_distance": div, "fired_at": firedAt.Format(time.RFC3339),
		}
		if partNo > 0 {
			m["part_no"] = partNo // mehrteilige Disziplin (discipline_parts.go)
		}
		// corrected_* nur setzen, wenn eine Korrektur existiert (sonst im JSON
		// schlicht abwesend - Original bleibt die einzige Quelle der Wahrheit).
		if cRing != nil {
			m["corrected_x_mm"] = *cX
			m["corrected_y_mm"] = *cY
			m["corrected_ring"] = *cRing
			m["corrected_decimal"] = *cDec
			m["corrected_inner_ten"] = cInnerTen != nil && *cInnerTen
			m["corrected_center_distance"] = *cDiv
			if cAt != nil {
				m["corrected_at"] = cAt.Format(time.RFC3339)
			}
			if cBy != nil {
				m["corrected_by"] = *cBy
			}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// Result: Ergebniszeile für die Ergebnisübersicht
type Result struct {
	SessionID          string  `json:"session_id"`
	LaneNo             int     `json:"lane_no"` // für Live-Daten-Merge im Handler
	ShooterName        string  `json:"shooter_name"`
	Discipline         string  `json:"discipline"`
	ShotsPerSeries     int     `json:"shots_per_series"`
	DecimalScoring     bool    `json:"decimal_scoring"`
	EventName          string  `json:"event_name,omitempty"`
	EventType          string  `json:"event_type,omitempty"`
	StartedAt          string  `json:"started_at"`
	FinishedAt         string  `json:"finished_at,omitempty"`
	Status             string  `json:"status"`
	ShotCount          int     `json:"shot_count"`
	TotalRings         int     `json:"total_rings"`
	TotalDecimal       float64 `json:"total_decimal"`
	InnerTens          int     `json:"inner_tens"`
	BestCenterDistance float64 `json:"best_center_distance,omitempty"`
	LiveData           bool    `json:"live_data,omitempty"`   // true = Daten kommen vom StandPC, nicht DB
	Maintenance        bool    `json:"maintenance,omitempty"` // Wartungs-Schuetze (migrations/071)
	// RawShotCount: Schuesse mit Rohdaten (Probe UND Wertung) - nur bei
	// rawDataOnly (Simulator) befuellt; ShotCount zaehlt nur Wertungsschuesse.
	RawShotCount int `json:"raw_shot_count,omitempty"`
}

// SessionResultHeader: Kopfdaten fuer das Einzelergebnis-PDF (siehe
// pdf_einzelergebnis.go) - alles, was NICHT aus den Schuessen selbst folgt.
type SessionResultHeader struct {
	ShooterName    string
	ClubName       string
	SportKlasse    string // Kurzname der Sportklasse (starters.class_id), leer wenn kein Starter/keine Klasse
	Discipline     string
	DecimalScoring bool
	ShotsPerSeries int
	TargetID       string
	LaneNo         int
	StartedAt      string // ISO, leer wenn noch nicht gestartet
}

// GetSessionResultHeader laedt die Kopfdaten einer Session fuer das
// Einzelergebnis-PDF. shooter_id ist nullable (anonymes Training) - ohne
// Schuetze macht ein "Einzelergebnis"-PDF zwar wenig Sinn, wird aber nicht
// hart abgelehnt (ShooterName bleibt dann leer, Aufrufer entscheidet).
func (s *Store) GetSessionResultHeader(ctx context.Context, sessionID string) (SessionResultHeader, error) {
	var h SessionResultHeader
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(sh.last_name || ', ' || sh.first_name, ''),
		       COALESCE(c.name, ''),
		       COALESCE(sc.short_name, sc.name, ''),
		       d.name, d.decimal_scoring, d.shots_per_series, d.target_id::text,
		       l.lane_no, COALESCE(se.started_at::text, '')
		FROM sessions se
		JOIN disciplines d ON d.id = se.discipline_id
		JOIN lanes l       ON l.id = se.lane_id
		LEFT JOIN shooters sh        ON sh.id = se.shooter_id
		LEFT JOIN clubs c            ON c.id  = sh.club_id
		LEFT JOIN starters st        ON st.id = se.starter_id
		LEFT JOIN shooter_classes sc ON sc.id = st.class_id
		WHERE se.id = $1::uuid`, sessionID,
	).Scan(&h.ShooterName, &h.ClubName, &h.SportKlasse,
		&h.Discipline, &h.DecimalScoring, &h.ShotsPerSeries, &h.TargetID,
		&h.LaneNo, &h.StartedAt)
	return h, err
}

// ListResults gibt Ergebnisse gefiltert nach Datum, Schützename und Veranstaltung zurück.
// date:        ISO-Datum (2006-01-02); leer = kein Datumsfilter
// name:        Teilstring Nachname oder Vorname; leer = kein Filter
// eventID:     UUID einer Veranstaltung; leer = kein Filter
// rawDataOnly: true = nur Sessions mit gespeicherten air_ns-Rohdaten (siehe
// migrations/013_shots_telegram_raw.sql) - für den Simulator, der ohne
// Rohdaten nichts neu berechnen kann (siehe simulator.html searchResults).
// maintenance steuert Wartungs-Sessions (sessions.maintenance, migrations/071):
// "" = ausblenden (normale Ergebnisuebersicht), "include" = mitliefern,
// "only" = ausschliesslich Wartungs-Sessions (Simulator/Kalibrierung).
func (s *Store) ListResults(ctx context.Context, date, name, eventID string, rawDataOnly bool, maintenance string) ([]Result, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT se.id,
		       l.lane_no,
		       CASE WHEN se.maintenance THEN $6
		            ELSE COALESCE(sh.last_name || ', ' || sh.first_name, 'Anonym') END,
		       d.name, d.shots_per_series, d.decimal_scoring,
		       COALESCE(ev.name,''), COALESCE(ev.type::text,''),
		       se.started_at,
		       se.finished_at,
		       se.status::text,
		       COALESCE(r.shot_count,0),
		       COALESCE(r.total_rings,0),
		       COALESCE(r.total_decimal,0)::float8,
		       COALESCE(r.inner_tens,0),
		       COALESCE(r.best_center_distance,0)::float8,
		       se.maintenance,
		       CASE WHEN $4 THEN (SELECT COUNT(*) FROM shots sr WHERE sr.session_id = se.id AND sr.air_ns IS NOT NULL)
		            ELSE 0 END
		FROM sessions se
		JOIN lanes l          ON l.id  = se.lane_id
		JOIN disciplines d    ON d.id  = se.discipline_id
		LEFT JOIN shooters sh ON sh.id = se.shooter_id
		LEFT JOIN events ev   ON ev.id = se.event_id
		LEFT JOIN v_session_results r ON r.session_id = se.id
		-- abgebrochene Sessions ohne Wertungsschuesse ausblenden - fuer den
		-- Simulator ($4) aber nicht: eine Wartungs-Serie aus lauter
		-- Probeschuessen endet nach "Stand freigeben" als aborted, ihre
		-- Rohdaten sind trotzdem genau das, was die Kalibrierung braucht.
		WHERE (se.status != 'aborted' OR r.shot_count > 0 OR $4)
		  -- Stechschuss-Sessions (rwk_stechen.go) sind kein eigenes Ergebnis
		  AND (se.stechen_no IS NULL OR $4)
		  AND ($1 = '' OR se.started_at AT TIME ZONE 'Europe/Berlin' >= ($1::date)::timestamptz
		                AND se.started_at AT TIME ZONE 'Europe/Berlin' <  ($1::date + 1)::timestamptz)
		  AND ($2 = '' OR name_beginnt(sh.last_name, sh.first_name, $2)
		       OR (se.maintenance AND name_beginnt($6, '', $2)))
		  AND ($3 = '' OR se.event_id = $3::uuid)
		  -- virtuelle Gegner (training.go) nur in der Ergebnisliste ihres Wettkampfs
		  AND ($3 <> '' OR NOT COALESCE(sh.virtual, false))
		  AND (NOT $4 OR EXISTS (SELECT 1 FROM shots sr WHERE sr.session_id = se.id AND sr.air_ns IS NOT NULL))
		  AND CASE $5 WHEN 'include' THEN true
		              WHEN 'only'    THEN se.maintenance
		              ELSE NOT se.maintenance END
		ORDER BY se.started_at DESC NULLS LAST
		LIMIT 500`,
		date, name, eventID, rawDataOnly, maintenance, MaintenanceShooterName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Result
	for rows.Next() {
		var r Result
		var startedAt *time.Time
		var finishedAt *time.Time
		if err := rows.Scan(&r.SessionID, &r.LaneNo, &r.ShooterName, &r.Discipline,
			&r.ShotsPerSeries, &r.DecimalScoring,
			&r.EventName, &r.EventType,
			&startedAt, &finishedAt, &r.Status,
			&r.ShotCount, &r.TotalRings, &r.TotalDecimal,
			&r.InnerTens, &r.BestCenterDistance, &r.Maintenance, &r.RawShotCount); err != nil {
			return nil, err
		}
		if startedAt != nil {
			r.StartedAt = startedAt.Format(time.RFC3339)
		}
		if finishedAt != nil {
			r.FinishedAt = finishedAt.Format(time.RFC3339)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// AnnulShot: Kampfrichter-Aktion mit Audit-Log
func (s *Store) AnnulShot(ctx context.Context, sessionID string, shotNo int,
	actor, reason string) error {

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	alt := schussWert(ctx, tx, sessionID, shotNo)
	summeAlt := sessionErgebnis(ctx, tx, sessionID)
	var shotID string
	if err := tx.QueryRow(ctx, `
		UPDATE shots SET status='annulled'
		WHERE session_id=$1 AND shot_no=$2 RETURNING id`,
		sessionID, shotNo).Scan(&shotID); err != nil {
		return fmt.Errorf("Schuss %d: %w", shotNo, err)
	}
	if err := writeAudit(ctx, tx, auditEntry{Action: "shot_annulled", SessionID: &sessionID, ShotID: &shotID,
		Actor: actor, Details: map[string]any{"reason": reason, "shot_no": shotNo, "alt": alt,
			"summe_alt": summeAlt, "summe_neu": sessionErgebnis(ctx, tx, sessionID)}}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// jsonRaw verhindert doppeltes JSON-Encoding von jsonb-Spalten
type jsonRaw []byte

func (j jsonRaw) MarshalJSON() ([]byte, error) {
	if len(j) == 0 {
		return []byte("null"), nil
	}
	return j, nil
}

// ----------------------------------------------------------------------------
// Stammdaten – Gaue
// ----------------------------------------------------------------------------

type Gau struct {
	ID        string `json:"id"`
	GauNo     string `json:"gau_no"`
	Name      string `json:"name"`
	ClubCount int    `json:"club_count"`
}

func (s *Store) ListGaue(ctx context.Context) ([]Gau, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT g.id, g.gau_no, g.name,
		       COUNT(c.id) AS club_count
		FROM gaue g
		LEFT JOIN clubs c ON c.gau_id = g.id
		GROUP BY g.id
		ORDER BY g.gau_no`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Gau
	for rows.Next() {
		var g Gau
		if err := rows.Scan(&g.ID, &g.GauNo, &g.Name, &g.ClubCount); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) CreateGau(ctx context.Context, gauNo, name string) (string, error) {
	var id string
	err := s.pool.QueryRow(ctx,
		`INSERT INTO gaue (gau_no, name) VALUES ($1, $2) RETURNING id`,
		gauNo, name).Scan(&id)
	return id, err
}

func (s *Store) UpdateGau(ctx context.Context, id, gauNo, name string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE gaue SET gau_no=$1, name=$2 WHERE id=$3`,
		gauNo, name, id)
	return err
}

func (s *Store) DeleteGau(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM gaue WHERE id=$1`, id)
	return err
}

// ----------------------------------------------------------------------------
// Stammdaten – Vereine (Clubs, erweitertes Modell)
// ----------------------------------------------------------------------------

type ClubFull struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ShortName   string `json:"short_name"`
	ExternalNo  string `json:"external_no"`
	GauID       string `json:"gau_id"`
	GauName     string `json:"gau_name"`
	MemberCount *int   `json:"member_count"`
	// SearchPriority: Mitglieder dieses Vereins erscheinen in Suchen mit
	// "nur priorisierte Vereine" (ListShooters prioOnly).
	SearchPriority bool `json:"search_priority"`
}

type ImportClubEntry struct {
	ExternalNo  string `json:"external_no"`
	Name        string `json:"name"`
	GauNo       string `json:"gau_no"`
	GauName     string `json:"gau_name"`
	MemberCount *int   `json:"member_count"`
}

func (s *Store) ListClubsFull(ctx context.Context) ([]ClubFull, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.name, COALESCE(c.short_name,''),
		       COALESCE(c.external_no,''), COALESCE(c.gau_id::text,''),
		       COALESCE(g.name,''), c.member_count, c.search_priority
		FROM clubs c
		LEFT JOIN gaue g ON g.id = c.gau_id
		ORDER BY c.external_no NULLS LAST, c.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ClubFull
	for rows.Next() {
		var c ClubFull
		if err := rows.Scan(&c.ID, &c.Name, &c.ShortName,
			&c.ExternalNo, &c.GauID, &c.GauName, &c.MemberCount, &c.SearchPriority); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) CreateClub(ctx context.Context, c ClubFull) (string, error) {
	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO clubs (name, short_name, external_no, gau_id, member_count, search_priority)
		VALUES ($1, NULLIF($2,''), NULLIF($3,''), NULLIF($4,'')::uuid, $5, $6)
		RETURNING id`,
		c.Name, c.ShortName, c.ExternalNo, c.GauID, c.MemberCount, c.SearchPriority).Scan(&id)
	return id, err
}

func (s *Store) UpdateClub(ctx context.Context, c ClubFull) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE clubs SET
		    name         = $1,
		    short_name   = NULLIF($2,''),
		    external_no  = NULLIF($3,''),
		    gau_id       = NULLIF($4,'')::uuid,
		    member_count = $5,
		    search_priority = $7
		WHERE id = $6`,
		c.Name, c.ShortName, c.ExternalNo, c.GauID, c.MemberCount, c.ID, c.SearchPriority)
	return err
}

func (s *Store) DeleteClub(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM clubs WHERE id=$1`, id)
	return err
}

// RecalculateClubMemberCount setzt member_count eines Vereins auf die
// tatsächliche Anzahl seiner Mitglieder (shooters.club_id) - wird bei jeder
// Änderung eines Mitglieds (anlegen/bearbeiten/löschen, siehe
// CreateShooterFull/UpdateShooterFull/DeleteShooterFull) automatisch
// aufgerufen, damit member_count nie veraltet.
func (s *Store) RecalculateClubMemberCount(ctx context.Context, clubID string) error {
	if clubID == "" {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE clubs SET member_count = (SELECT COUNT(*) FROM shooters WHERE club_id = clubs.id)
		WHERE id = $1`, clubID)
	return err
}

// RecalculateAllClubMemberCounts setzt member_count bei ALLEN Vereinen neu -
// für den "Mitgliederzahlen neu berechnen"-Button in der Vereinsübersicht
// (Stammdaten) und nach einem CSV-Mitgliederimport (siehe ImportMembers).
func (s *Store) RecalculateAllClubMemberCounts(ctx context.Context) (int, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE clubs SET member_count = (SELECT COUNT(*) FROM shooters WHERE club_id = clubs.id)`)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// ImportClubs importiert Vereine per Upsert auf external_no.
// Wenn createGaue=true, werden fehlende Gaue automatisch angelegt.
// Gibt (neu angelegt, aktualisiert, Fehler) zurück.
func (s *Store) ImportClubs(ctx context.Context, entries []ImportClubEntry, createGaue bool) (int, int, error) {
	gauRows, err := s.pool.Query(ctx, `SELECT gau_no, id::text FROM gaue`)
	if err != nil {
		return 0, 0, err
	}
	defer gauRows.Close()
	gauMap := make(map[string]string)
	for gauRows.Next() {
		var no, id string
		if err := gauRows.Scan(&no, &id); err != nil {
			return 0, 0, err
		}
		gauMap[no] = id
	}
	if err := gauRows.Err(); err != nil {
		return 0, 0, err
	}

	if createGaue {
		seen := make(map[string]bool)
		for _, e := range entries {
			if e.GauNo == "" || seen[e.GauNo] {
				continue
			}
			seen[e.GauNo] = true
			if _, ok := gauMap[e.GauNo]; !ok {
				id, err := s.CreateGau(ctx, e.GauNo, e.GauName)
				if err != nil {
					return 0, 0, fmt.Errorf("Gau %s anlegen: %w", e.GauNo, err)
				}
				gauMap[e.GauNo] = id
			}
		}
	}

	var created, updated int
	for _, e := range entries {
		gauID := gauMap[e.GauNo]
		var wasInserted bool
		err := s.pool.QueryRow(ctx, `
			INSERT INTO clubs (name, external_no, gau_id, member_count)
			VALUES ($1, NULLIF($2,''), NULLIF($3,'')::uuid, $4)
			ON CONFLICT (external_no) DO UPDATE SET
			    name         = EXCLUDED.name,
			    gau_id       = COALESCE(EXCLUDED.gau_id, clubs.gau_id),
			    member_count = EXCLUDED.member_count
			RETURNING (xmax = 0)`,
			e.Name, e.ExternalNo, gauID, e.MemberCount,
		).Scan(&wasInserted)
		if err != nil {
			return created, updated, fmt.Errorf("Verein %q: %w", e.Name, err)
		}
		if wasInserted {
			created++
		} else {
			updated++
		}
	}
	return created, updated, nil
}

// ----------------------------------------------------------------------------
// Stammdaten – Sportklassen
// ----------------------------------------------------------------------------

// ShooterClass entspricht einer Zeile des CSV-Exports "Sportklassen" aus dem
// Verwaltungstool. type/sex werden als numerische Codes wie im Export
// gespeichert (Anzeige uebersetzt clientseitig):
//
//	type: 0=Kugel, 1=Bogen, 2=Kugel Auflage
//	sex:  0=weiblich, 1=maennlich, NULL=offen
type ShooterClass struct {
	ID        string `json:"id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	ShortName string `json:"short_name"`
	MinAge    *int   `json:"min_age"`
	MaxAge    *int   `json:"max_age"`
	Type      *int   `json:"type"`
	Sex       *int   `json:"sex"`
}

func (s *Store) ListShooterClasses(ctx context.Context) ([]ShooterClass, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, code, name, COALESCE(short_name,''), min_age, max_age, type, sex
		FROM shooter_classes
		ORDER BY code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ShooterClass
	for rows.Next() {
		var c ShooterClass
		if err := rows.Scan(&c.ID, &c.Code, &c.Name, &c.ShortName,
			&c.MinAge, &c.MaxAge, &c.Type, &c.Sex); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) CreateShooterClass(ctx context.Context, c ShooterClass) (string, error) {
	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO shooter_classes (code, name, short_name, min_age, max_age, type, sex)
		VALUES ($1, $2, NULLIF($3,''), $4, $5, $6, $7)
		RETURNING id`,
		c.Code, c.Name, c.ShortName, c.MinAge, c.MaxAge, c.Type, c.Sex).Scan(&id)
	return id, err
}

func (s *Store) UpdateShooterClass(ctx context.Context, c ShooterClass) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE shooter_classes SET
		    code       = $1,
		    name       = $2,
		    short_name = NULLIF($3,''),
		    min_age    = $4,
		    max_age    = $5,
		    type       = $6,
		    sex        = $7
		WHERE id = $8`,
		c.Code, c.Name, c.ShortName, c.MinAge, c.MaxAge, c.Type, c.Sex, c.ID)
	return err
}

func (s *Store) DeleteShooterClass(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM shooter_classes WHERE id=$1`, id)
	return err
}

// ImportShooterClasses importiert Sportklassen per Upsert auf (code, type).
// KLASSENNR (code) ist nur innerhalb einer Schießart (type) eindeutig - der
// Export enthält dieselbe Nummer je einmal pro Schießart (siehe Migration
// 020), daher NICHT nur auf code upserten.
// Gibt (neu angelegt, aktualisiert, Fehler) zurück.
func (s *Store) ImportShooterClasses(ctx context.Context, entries []ShooterClass) (int, int, error) {
	var created, updated int
	for _, e := range entries {
		var wasInserted bool
		err := s.pool.QueryRow(ctx, `
			INSERT INTO shooter_classes (code, name, short_name, min_age, max_age, type, sex)
			VALUES ($1, $2, NULLIF($3,''), $4, $5, $6, $7)
			ON CONFLICT (code, type) DO UPDATE SET
			    name       = EXCLUDED.name,
			    short_name = EXCLUDED.short_name,
			    min_age    = EXCLUDED.min_age,
			    max_age    = EXCLUDED.max_age,
			    type       = EXCLUDED.type,
			    sex        = EXCLUDED.sex
			RETURNING (xmax = 0)`,
			e.Code, e.Name, e.ShortName, e.MinAge, e.MaxAge, e.Type, e.Sex,
		).Scan(&wasInserted)
		if err != nil {
			return created, updated, fmt.Errorf("Sportklasse %q: %w", e.Code, err)
		}
		if wasInserted {
			created++
		} else {
			updated++
		}
	}
	return created, updated, nil
}

// RecalculateResult fasst das Ergebnis von RecalculateSportsClasses zusammen.
type RecalculateResult struct {
	Updated        int `json:"updated"`
	SkippedNoData  int `json:"skipped_no_data"`  // Geschlecht oder Geburtsdatum fehlt
	SkippedNoMatch int `json:"skipped_no_match"` // keine passende Sportklasse gefunden
}

// RecalculateSportsClasses ordnet jedem Schützen mit bekanntem Geschlecht und
// Geburtsdatum die Sportklasse zu, deren Altersbereich das im gegebenen
// Sportjahr erreichte Alter (Jahr - Geburtsjahr, Monat/Tag unerheblich)
// enthält und deren Geschlecht passt (shooter_classes.sex NULL = offen, gilt
// für beide). Betrachtet werden dabei NUR Klassen der Schießart Kugel
// (type=0) - die allgemeine Mitglieder-Sportklasse bezieht sich auf Kugel,
// nicht auf Bogen/Kugel Auflage, deren Altersbereiche sich mit Kugel-Klassen
// überschneiden können. Bei mehreren passenden Klassen gewinnt die mit dem
// engeren Altersbereich (unbegrenzte Grenzen zählen als sehr weit). Schützen
// ohne Geschlecht/Geburtsdatum werden übersprungen (sports_class bleibt
// unverändert), ebenso wenn keine passende Klasse existiert.
func (s *Store) RecalculateSportsClasses(ctx context.Context, year int) (RecalculateResult, error) {
	var res RecalculateResult

	type shooterRow struct {
		id     string
		gender string
		byear  *int
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, COALESCE(gender,''), EXTRACT(YEAR FROM birth_date)::int
		FROM shooters`)
	if err != nil {
		return res, err
	}
	var shooterList []shooterRow
	for rows.Next() {
		var sr shooterRow
		if err := rows.Scan(&sr.id, &sr.gender, &sr.byear); err != nil {
			rows.Close()
			return res, err
		}
		shooterList = append(shooterList, sr)
	}
	if err := rows.Err(); err != nil {
		return res, err
	}
	rows.Close()

	type classRow struct {
		code           string
		minAge, maxAge *int
		sex            *int
	}
	classRows, err := s.pool.Query(ctx, `SELECT code, min_age, max_age, sex FROM shooter_classes WHERE type = 0`)
	if err != nil {
		return res, err
	}
	var classes []classRow
	for classRows.Next() {
		var cr classRow
		if err := classRows.Scan(&cr.code, &cr.minAge, &cr.maxAge, &cr.sex); err != nil {
			classRows.Close()
			return res, err
		}
		classes = append(classes, cr)
	}
	if err := classRows.Err(); err != nil {
		return res, err
	}
	classRows.Close()

	const unboundedLow, unboundedHigh = -32768, 32767
	rangeWidth := func(c classRow) int {
		lo, hi := unboundedLow, unboundedHigh
		if c.minAge != nil {
			lo = *c.minAge
		}
		if c.maxAge != nil {
			hi = *c.maxAge
		}
		return hi - lo
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return res, err
	}
	defer tx.Rollback(ctx)

	for _, sr := range shooterList {
		var sexCode int
		switch sr.gender {
		case "M":
			sexCode = 1
		case "W":
			sexCode = 0
		default:
			res.SkippedNoData++
			continue
		}
		if sr.byear == nil {
			res.SkippedNoData++
			continue
		}
		age := year - *sr.byear

		var best *classRow
		for i := range classes {
			c := &classes[i]
			if c.sex != nil && *c.sex != sexCode {
				continue
			}
			if c.minAge != nil && age < *c.minAge {
				continue
			}
			if c.maxAge != nil && age > *c.maxAge {
				continue
			}
			if best == nil || rangeWidth(*c) < rangeWidth(*best) {
				best = c
			}
		}
		if best == nil {
			res.SkippedNoMatch++
			continue
		}
		codeNum, convErr := strconv.Atoi(best.code)
		if convErr != nil {
			res.SkippedNoMatch++
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE shooters SET sports_class=$1 WHERE id=$2`, codeNum, sr.id); err != nil {
			return res, err
		}
		res.Updated++
	}

	if err := tx.Commit(ctx); err != nil {
		return res, err
	}
	return res, nil
}

// ----------------------------------------------------------------------------
// Stammdaten – Schützen (vollständiges Modell)
// ----------------------------------------------------------------------------

// ShooterFull enthält alle Stammdatenfelder eines Schützen.
type ShooterFull struct {
	ID          string `json:"id"`
	LastName    string `json:"last_name"`
	FirstName   string `json:"first_name"`
	Title       string `json:"title"`
	Gender      string `json:"gender"`
	BirthDate   string `json:"birth_date"`
	PassNo      string `json:"pass_no"`
	ClubID      string `json:"club_id"`
	ClubName    string `json:"club_name"`
	Street      string `json:"street"`
	Zip         string `json:"zip"`
	City        string `json:"city"`
	Phone       string `json:"phone"`
	Mobile      string `json:"mobile"`
	Email       string `json:"email"`
	SportsClass *int   `json:"sports_class"`
	AgeGroup    *int   `json:"age_group"`
	EntryDate   string `json:"entry_date"`
	Interests   string `json:"interests"`
	Country     string `json:"country"`
}

// MemberRow repräsentiert eine Zeile der Mitgliederliste-CSV.
type MemberRow struct {
	VereinsNr    string `json:"vereinnr"`
	PassNr       string `json:"passnr"`
	LastName     string `json:"last_name"`
	FirstName    string `json:"first_name"`
	Title        string `json:"title"`
	BirthDate    string `json:"birth_date"`
	Gender       string `json:"gender"`
	Street       string `json:"street"`
	Zip          string `json:"zip"`
	City         string `json:"city"`
	ErstVereinNr string `json:"erst_vereinnr"`
	EntryDate    string `json:"entry_date"`
	MemberYears  int    `json:"member_years"`
	SportsClass  *int   `json:"sports_class"`
	AgeGroup     *int   `json:"age_group"`
	Interests    string `json:"interests"`
	Phone        string `json:"phone"`
	Mobile       string `json:"mobile"`
	Email        string `json:"email"`
}

func (s *Store) ListShootersFull(ctx context.Context, q, clubID string, limit, offset int) ([]ShooterFull, int, error) {
	const base = `
		FROM shooters sh
		LEFT JOIN clubs c ON c.id = sh.club_id
		WHERE NOT sh.virtual AND ($1 = '' OR name_beginnt(sh.last_name, sh.first_name, $1)
		                OR starts_with(lower(COALESCE(sh.pass_no,'')), lower(btrim($1))))
		  AND ($2 = '' OR sh.club_id::text = $2)`

	var total int
	err := s.pool.QueryRow(ctx,
		"SELECT COUNT(*) "+base, q, clubID).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT sh.id, sh.last_name, sh.first_name,
		       COALESCE(sh.title,''),  COALESCE(sh.gender,''),
		       COALESCE(sh.birth_date::text,''), COALESCE(sh.pass_no,''),
		       COALESCE(sh.club_id::text,''),    COALESCE(c.name,''),
		       COALESCE(sh.street,''), COALESCE(sh.zip,''), COALESCE(sh.city,''),
		       COALESCE(sh.phone,''),  COALESCE(sh.mobile,''), COALESCE(sh.email,''),
		       sh.sports_class, sh.age_group,
		       COALESCE(sh.entry_date::text,''), COALESCE(sh.interests,''),
		       COALESCE(sh.country,'GER')
		`+base+`
		ORDER BY sh.last_name, sh.first_name
		LIMIT $3 OFFSET $4`, q, clubID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []ShooterFull
	for rows.Next() {
		var sh ShooterFull
		if err := rows.Scan(
			&sh.ID, &sh.LastName, &sh.FirstName,
			&sh.Title, &sh.Gender, &sh.BirthDate, &sh.PassNo,
			&sh.ClubID, &sh.ClubName,
			&sh.Street, &sh.Zip, &sh.City,
			&sh.Phone, &sh.Mobile, &sh.Email,
			&sh.SportsClass, &sh.AgeGroup,
			&sh.EntryDate, &sh.Interests, &sh.Country,
		); err != nil {
			return nil, 0, err
		}
		out = append(out, sh)
	}
	return out, total, rows.Err()
}

func (s *Store) CreateShooterFull(ctx context.Context, sh ShooterFull) (string, error) {
	bd, _ := time.Parse("2006-01-02", sh.BirthDate)
	ed, _ := time.Parse("2006-01-02", sh.EntryDate)
	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO shooters
		  (last_name, first_name, title, gender, birth_date, pass_no, club_id,
		   street, zip, city, phone, mobile, email,
		   sports_class, age_group, entry_date, interests, country)
		VALUES ($1,$2,NULLIF($3,''),NULLIF($4,''),$5::date,NULLIF($6,''),NULLIF($7,'')::uuid,
		        NULLIF($8,''),NULLIF($9,''),NULLIF($10,''),
		        NULLIF($11,''),NULLIF($12,''),NULLIF($13,''),
		        $14,$15,$16::date,NULLIF($17,''),COALESCE(NULLIF($18,''),'GER'))
		RETURNING id`,
		sh.LastName, sh.FirstName, sh.Title, sh.Gender, nullTime(bd), sh.PassNo, sh.ClubID,
		sh.Street, sh.Zip, sh.City, sh.Phone, sh.Mobile, sh.Email,
		sh.SportsClass, sh.AgeGroup, nullTime(ed), sh.Interests, sh.Country,
	).Scan(&id)
	if err == nil {
		if rcErr := s.RecalculateClubMemberCount(ctx, sh.ClubID); rcErr != nil {
			return id, rcErr
		}
	}
	return id, err
}

func (s *Store) UpdateShooterFull(ctx context.Context, sh ShooterFull) error {
	// Alten Verein VOR dem Update merken - falls der Schuetze den Verein
	// wechselt, muss auch dessen Mitgliederzahl neu berechnet werden, nicht
	// nur die des neuen Vereins.
	var oldClubID string
	if err := s.pool.QueryRow(ctx,
		`SELECT COALESCE(club_id::text,'') FROM shooters WHERE id=$1`, sh.ID,
	).Scan(&oldClubID); err != nil {
		return err
	}

	bd, _ := time.Parse("2006-01-02", sh.BirthDate)
	ed, _ := time.Parse("2006-01-02", sh.EntryDate)
	_, err := s.pool.Exec(ctx, `
		UPDATE shooters SET
		  last_name    = $1,  first_name   = $2,
		  title        = NULLIF($3,''),  gender = NULLIF($4,''),
		  birth_date   = $5::date,       pass_no = NULLIF($6,''),
		  club_id      = NULLIF($7,'')::uuid,
		  street       = NULLIF($8,''),  zip    = NULLIF($9,''),
		  city         = NULLIF($10,''), phone  = NULLIF($11,''),
		  mobile       = NULLIF($12,''), email  = NULLIF($13,''),
		  sports_class = $14,            age_group  = $15,
		  entry_date   = $16::date,      interests  = NULLIF($17,''),
		  country      = COALESCE(NULLIF($18,''),'GER'),
		  updated_at   = now()
		WHERE id = $19`,
		sh.LastName, sh.FirstName, sh.Title, sh.Gender, nullTime(bd), sh.PassNo, sh.ClubID,
		sh.Street, sh.Zip, sh.City, sh.Phone, sh.Mobile, sh.Email,
		sh.SportsClass, sh.AgeGroup, nullTime(ed), sh.Interests, sh.Country, sh.ID,
	)
	if err != nil {
		return err
	}
	if err := s.RecalculateClubMemberCount(ctx, sh.ClubID); err != nil {
		return err
	}
	if oldClubID != sh.ClubID {
		if err := s.RecalculateClubMemberCount(ctx, oldClubID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) DeleteShooterFull(ctx context.Context, id string) error {
	var clubID string
	err := s.pool.QueryRow(ctx,
		`SELECT COALESCE(club_id::text,'') FROM shooters WHERE id=$1`, id,
	).Scan(&clubID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM shooters WHERE id=$1`, id); err != nil {
		return err
	}
	return s.RecalculateClubMemberCount(ctx, clubID)
}

// nullTime gibt nil zurück wenn t das Zero-Value ist, sonst &t.
// pgx behandelt (*time.Time)(nil) als SQL NULL.
func nullTime(t time.Time) interface{} {
	if t.IsZero() {
		return nil
	}
	return t
}

// ImportMembers wendet die Gau-Auswahllogik an und importiert Schützen per Upsert.
//
// Auswahllogik:
//  1. ERSTVEREINNR liegt im Gau (external_no bekannt) → Erstverein zuordnen
//  2. Sonst → Verein mit höchstem MITGLIEDSJAHREVEREIN wählen
func (s *Store) ImportMembers(ctx context.Context, rows []MemberRow) (created, updated, skipped int, err error) {
	// Bekannte Vereine laden (external_no → club_id)
	cRows, err := s.pool.Query(ctx, `SELECT external_no, id::text FROM clubs WHERE external_no IS NOT NULL`)
	if err != nil {
		return 0, 0, 0, err
	}
	defer cRows.Close()
	clubMap := make(map[string]string) // external_no → uuid
	for cRows.Next() {
		var no, id string
		if err := cRows.Scan(&no, &id); err != nil {
			return 0, 0, 0, err
		}
		clubMap[no] = id
	}
	if err := cRows.Err(); err != nil {
		return 0, 0, 0, err
	}
	if len(clubMap) == 0 {
		return 0, 0, 0, errors.New("keine Vereine importiert – bitte zuerst Vereins-CSV importieren")
	}

	// Zeilen nach PassNr gruppieren
	grouped := make(map[string][]MemberRow)
	for _, r := range rows {
		if r.PassNr == "" {
			skipped++
			continue
		}
		grouped[r.PassNr] = append(grouped[r.PassNr], r)
	}

	for passnr, grp := range grouped {
		selected, clubID := selectMemberRow(grp, clubMap)
		if clubID == "" {
			skipped++
			continue
		}

		bd, _ := parseGermanDate(selected.BirthDate)
		ed, _ := parseGermanDate(selected.EntryDate)

		var wasInserted bool
		qerr := s.pool.QueryRow(ctx, `
			INSERT INTO shooters
			  (last_name, first_name, title, gender, birth_date, pass_no, club_id,
			   street, zip, city, phone, mobile, email,
			   sports_class, age_group, entry_date, interests, country, updated_at)
			VALUES ($1,$2,NULLIF($3,''),NULLIF($4,''),$5,NULLIF($6,''),$7::uuid,
			        NULLIF($8,''),NULLIF($9,''),NULLIF($10,''),
			        NULLIF($11,''),NULLIF($12,''),NULLIF($13,''),
			        $14,$15,$16,NULLIF($17,''),'GER',now())
			ON CONFLICT (pass_no) DO UPDATE SET
			  last_name    = EXCLUDED.last_name,
			  first_name   = EXCLUDED.first_name,
			  title        = EXCLUDED.title,
			  gender       = EXCLUDED.gender,
			  birth_date   = EXCLUDED.birth_date,
			  club_id      = EXCLUDED.club_id,
			  street       = EXCLUDED.street,
			  zip          = EXCLUDED.zip,
			  city         = EXCLUDED.city,
			  phone        = EXCLUDED.phone,
			  mobile       = EXCLUDED.mobile,
			  email        = EXCLUDED.email,
			  sports_class = EXCLUDED.sports_class,
			  age_group    = EXCLUDED.age_group,
			  entry_date   = EXCLUDED.entry_date,
			  interests    = EXCLUDED.interests,
			  updated_at   = now()
			RETURNING (xmax = 0)`,
			selected.LastName, selected.FirstName, selected.Title, selected.Gender,
			nullTime(bd), passnr, clubID,
			selected.Street, selected.Zip, selected.City,
			selected.Phone, selected.Mobile, selected.Email,
			selected.SportsClass, selected.AgeGroup, nullTime(ed),
			selected.Interests,
		).Scan(&wasInserted)
		if qerr != nil {
			return created, updated, skipped, fmt.Errorf("Schütze %s %s (Pass %s): %w",
				selected.FirstName, selected.LastName, passnr, qerr)
		}
		if wasInserted {
			created++
		} else {
			updated++
		}
	}
	// Mitgliederzahlen aller Vereine neu berechnen, sobald sich durch den
	// Import tatsächlich etwas geändert hat - einfacher und robuster als die
	// Menge der tatsächlich betroffenen Vereine mitzuführen (Verein kann sich
	// je Zeile ändern, siehe selectMemberRow).
	if created > 0 || updated > 0 {
		if _, err := s.RecalculateAllClubMemberCounts(ctx); err != nil {
			return created, updated, skipped, err
		}
	}
	return created, updated, skipped, nil
}

// selectMemberRow wählt die beste Zeile und gibt den zu verwendenden club_id zurück.
func selectMemberRow(rows []MemberRow, clubMap map[string]string) (MemberRow, string) {
	// Prüfen ob ERSTVEREINNR in unserem Gau liegt
	erstVereinNr := rows[0].ErstVereinNr
	if id, ok := clubMap[erstVereinNr]; ok {
		// Erstverein liegt im Gau: Zeile suchen wo VEREINNR == ERSTVEREINNR
		for _, r := range rows {
			if r.VereinsNr == erstVereinNr {
				return r, id
			}
		}
		// Kein direkter Treffer aber Erstverein bekannt: irgendeine Zeile nehmen
		return rows[0], id
	}

	// Erstverein außerhalb → Verein mit höchstem MITGLIEDSJAHREVEREIN wählen
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].MemberYears != rows[j].MemberYears {
			return rows[i].MemberYears > rows[j].MemberYears
		}
		// Gleichstand: früherer Eintrittsdatum gewinnt
		di, _ := parseGermanDate(rows[i].EntryDate)
		dj, _ := parseGermanDate(rows[j].EntryDate)
		return di.Before(dj)
	})
	best := rows[0]
	return best, clubMap[best.VereinsNr]
}

func parseGermanDate(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, fmt.Errorf("leeres Datum")
	}
	return time.Parse("02.01.2006", s)
}

// ----------------------------------------------------------------------------
// Stammdaten – Mannschaften
// ----------------------------------------------------------------------------

type Team struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ShortName   string `json:"short_name"`
	Season      string `json:"season"`
	Discipline  string `json:"discipline"`
	ClubID      string `json:"club_id"`
	ClubName    string `json:"club_name"`
	GauID       string `json:"gau_id"`
	GauName     string `json:"gau_name"`
	Notes       string `json:"notes"`
	Active      bool   `json:"active"`
	MemberCount int    `json:"member_count"`
}

type TeamMember struct {
	ShooterID string `json:"shooter_id"`
	LastName  string `json:"last_name"`
	FirstName string `json:"first_name"`
	PassNo    string `json:"pass_no"`
	ClubName  string `json:"club_name"`
	Position  *int   `json:"position"`
	JoinedAt  string `json:"joined_at"`
	Notes     string `json:"notes"`
}

func (s *Store) ListTeams(ctx context.Context, clubID, gauID string, activeOnly bool) ([]Team, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT t.id, t.name, COALESCE(t.short_name,''), COALESCE(t.season,''),
		       COALESCE(t.discipline,''),
		       COALESCE(t.club_id::text,''), COALESCE(c.name,''),
		       COALESCE(t.gau_id::text,''),  COALESCE(g.name,''),
		       COALESCE(t.notes,''), t.active,
		       (SELECT COUNT(*) FROM team_members tm WHERE tm.team_id = t.id)
		FROM teams t
		LEFT JOIN clubs c ON c.id = t.club_id
		LEFT JOIN gaue  g ON g.id = t.gau_id
		WHERE t.ms_disziplin_id IS NULL AND NOT t.virtual
		  AND ($1 = '' OR t.club_id::text = $1)
		  AND ($2 = '' OR t.gau_id::text  = $2)
		  AND (NOT $3   OR t.active)
		ORDER BY t.name`, clubID, gauID, activeOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Team
	for rows.Next() {
		var t Team
		if err := rows.Scan(
			&t.ID, &t.Name, &t.ShortName, &t.Season, &t.Discipline,
			&t.ClubID, &t.ClubName, &t.GauID, &t.GauName,
			&t.Notes, &t.Active, &t.MemberCount,
		); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) CreateTeam(ctx context.Context, t Team) (string, error) {
	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO teams (name, short_name, season, discipline, club_id, gau_id, notes, active)
		VALUES ($1, NULLIF($2,''), NULLIF($3,''), NULLIF($4,''),
		        NULLIF($5,'')::uuid, NULLIF($6,'')::uuid, NULLIF($7,''), $8)
		RETURNING id`,
		t.Name, t.ShortName, t.Season, t.Discipline,
		t.ClubID, t.GauID, t.Notes, t.Active,
	).Scan(&id)
	return id, err
}

// UpdateTeam: Kurzname, Saison und Disziplin werden in der Oberflaeche nicht
// mehr gepflegt (wirkten nirgends) - vorhandene Werte bleiben unveraendert
// in der Datenbank stehen und werden hier bewusst nicht ueberschrieben.
func (s *Store) UpdateTeam(ctx context.Context, t Team) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE teams SET
		  name       = $1,
		  club_id    = NULLIF($2,'')::uuid, gau_id = NULLIF($3,'')::uuid,
		  notes      = NULLIF($4,''), active = $5, updated_at = now()
		WHERE id = $6`,
		t.Name, t.ClubID, t.GauID, t.Notes, t.Active, t.ID,
	)
	return err
}

func (s *Store) DeleteTeam(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM teams WHERE id = $1`, id)
	return err
}

func (s *Store) ListTeamMembers(ctx context.Context, teamID string) ([]TeamMember, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT sh.id, sh.last_name, sh.first_name,
		       COALESCE(sh.pass_no,''), COALESCE(c.name,''),
		       tm.position, COALESCE(tm.joined_at::text,''), COALESCE(tm.notes,'')
		FROM team_members tm
		JOIN shooters sh ON sh.id = tm.shooter_id
		LEFT JOIN clubs c ON c.id = sh.club_id
		WHERE tm.team_id = $1
		ORDER BY tm.position NULLS LAST, sh.last_name, sh.first_name`, teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TeamMember
	for rows.Next() {
		var m TeamMember
		if err := rows.Scan(
			&m.ShooterID, &m.LastName, &m.FirstName,
			&m.PassNo, &m.ClubName,
			&m.Position, &m.JoinedAt, &m.Notes,
		); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) AddTeamMember(ctx context.Context, teamID, shooterID string, position *int, joinedAt, notes string) error {
	jd, _ := time.Parse("2006-01-02", joinedAt)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO team_members (team_id, shooter_id, position, joined_at, notes)
		VALUES ($1, $2, $3, $4, NULLIF($5,''))
		ON CONFLICT (team_id, shooter_id) DO UPDATE
		  SET position = EXCLUDED.position,
		      joined_at = EXCLUDED.joined_at,
		      notes = EXCLUDED.notes`,
		teamID, shooterID, position, nullTime(jd), notes,
	)
	return err
}

func (s *Store) RemoveTeamMember(ctx context.Context, teamID, shooterID string) error {
	_, err := s.pool.Exec(ctx,
		`DELETE FROM team_members WHERE team_id=$1 AND shooter_id=$2`,
		teamID, shooterID)
	return err
}

// ----------------------------------------------------------------------------
// Wettkämpfe
// ----------------------------------------------------------------------------

// Competition bildet die events-Tabelle mit Wettkampf-Erweiterungen ab.
type Competition struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Type           string `json:"type"` // einzel | runde | gruppe
	StartsOn       string `json:"starts_on"`
	EndsOn         string `json:"ends_on"`
	Status         string `json:"status"`
	DisciplineID   string `json:"discipline_id"`
	DisciplineName string `json:"discipline_name"`
	Location       string `json:"location"`
	Liga           string `json:"liga"`
	Notes          string `json:"notes"`
	Active         bool   `json:"active"`
	// RundeModus: nur bei type=runde - "mannschaft" (Mannschaftsergebnis)
	// oder "paarung" (Punkte je Paarung, siehe rwk_paarung.go)
	RundeModus string `json:"runde_modus"`
	// TimeMode: Umgang mit der Schiesszeit - "uhrzeit" (nur Uhrzeit),
	// "soft" (Countdown ohne Wirkung), "hard" (nach Ablauf kein Schuss mehr)
	TimeMode string `json:"time_mode"`
	// SwitchMode: Umschalten Probe -> Wertung - "individuell", "zentral"
	// (Standsteuerung) oder "automatisch" (nach Ablauf der Probezeit)
	SwitchMode string `json:"switch_mode"`
	// BestOf: Rundenwettkampf (Mannschaftswertung) - die besten N Schuetzen
	// je Mannschaft zaehlen, 0 = alle. nil beim Update = unveraendert.
	BestOf           *int `json:"best_of"`
	// Training: Trainingswettkampf mit virtuellen Gegnern (training.go),
	// TrainingZeitS: Wertungszeit der Gegner, wenn die Disziplin keine hat
	Training         bool `json:"training"`
	TrainingZeitS    *int `json:"training_zeit_s"`
	StarterCount     int  `json:"starter_count"`
	ParticipantCount int  `json:"participant_count"`
}

// CompetitionParticipant ist eine antretende Einheit (Mannschaft, Verein oder Gau).
type CompetitionParticipant struct {
	ID         string `json:"id"`
	EventID    string `json:"event_id"`
	TeamID     string `json:"team_id"`
	ClubID     string `json:"club_id"`
	GauID      string `json:"gau_id"`
	Label      string `json:"label"`       // aufgelöster Name
	EntityType string `json:"entity_type"` // team | club | gau
	SortOrder  int    `json:"sort_order"`
	Virtual    bool   `json:"virtual,omitempty"` // virtuelle Mannschaft (Trainingswettkampf)
}

// CompetitionStarter ist ein Schütze, der an einem Wettkampf teilnimmt.
type CompetitionStarter struct {
	ID           string `json:"id"`
	EventID      string `json:"event_id"`
	ShooterID    string `json:"shooter_id"`
	LastName     string `json:"last_name"`
	FirstName    string `json:"first_name"`
	PassNo       string `json:"pass_no"`
	ClubName     string `json:"club_name"`
	TeamID       string `json:"team_id"`
	TeamName     string `json:"team_name"`
	DisciplineID string `json:"discipline_id"`
	StartNo      string `json:"start_no"`
	Role         string `json:"role"`    // S=Stammschütze, E=Ersatz, AK=Außer Konkurrenz
	PairNo       *int   `json:"pair_no"` // Paarungswettkampf: Paarung 1..5, nil = keine
	Virtual      bool   `json:"virtual,omitempty"` // virtueller Gegner (Trainingswettkampf)
}

// rundeModus: gueltiger Wert fuer events.runde_modus (Default mannschaft).
func rundeModus(m string) string {
	if m == "paarung" {
		return "paarung"
	}
	return "mannschaft"
}

// timeMode: gueltiger events.time_mode, "" = Default bzw. unveraendert.
func timeMode(m string) string {
	switch m {
	case "uhrzeit", "soft", "hard":
		return m
	}
	return ""
}

// switchMode: gueltiger events.switch_mode, "" = Default bzw. unveraendert.
func switchMode(m string) string {
	switch m {
	case "individuell", "zentral", "automatisch":
		return m
	}
	return ""
}

// rundeModusOrKeep: leer = bisherigen Wert behalten (Update ohne Feld).
func rundeModusOrKeep(m string) string {
	if m == "" {
		return ""
	}
	return rundeModus(m)
}

func (s *Store) ListCompetitions(ctx context.Context, compType, status string, activeOnly, includeArchived bool) ([]Competition, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT e.id, e.name, COALESCE(e.type,''), COALESCE(e.starts_on::text,''),
		       COALESCE(e.ends_on::text,''), e.status::text,
		       COALESCE(e.discipline_id::text,''), COALESCE(d.name,''),
		       COALESCE(e.location,''), COALESCE(e.liga,''), COALESCE(e.notes,''),
		       COALESCE(e.active,TRUE), e.runde_modus, e.time_mode, e.switch_mode, e.best_of,
		       e.training, e.training_zeit_s,
		       (SELECT COUNT(*) FROM starters st WHERE st.event_id = e.id),
		       (SELECT COUNT(*) FROM competition_participants cp WHERE cp.event_id = e.id)
		FROM events e
		LEFT JOIN disciplines d ON d.id = e.discipline_id
		WHERE (($1 = '' AND e.type <> 'meister') OR e.type = $1)
		  AND ($2 = '' OR e.status::text = $2)
		  AND (NOT $3 OR COALESCE(e.active,TRUE))
		  AND ($4 OR e.status::text != 'archived')
		ORDER BY e.starts_on DESC NULLS LAST, e.name`,
		compType, status, activeOnly, includeArchived)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Competition
	for rows.Next() {
		var c Competition
		if err := rows.Scan(
			&c.ID, &c.Name, &c.Type, &c.StartsOn, &c.EndsOn, &c.Status,
			&c.DisciplineID, &c.DisciplineName,
			&c.Location, &c.Liga, &c.Notes, &c.Active, &c.RundeModus, &c.TimeMode, &c.SwitchMode, &c.BestOf,
			&c.Training, &c.TrainingZeitS,
			&c.StarterCount, &c.ParticipantCount,
		); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) GetCompetition(ctx context.Context, id string) (Competition, error) {
	var c Competition
	err := s.pool.QueryRow(ctx, `
		SELECT e.id, e.name, COALESCE(e.type,''), COALESCE(e.starts_on::text,''),
		       COALESCE(e.ends_on::text,''), e.status::text,
		       COALESCE(e.discipline_id::text,''), COALESCE(d.name,''),
		       COALESCE(e.location,''), COALESCE(e.liga,''), COALESCE(e.notes,''),
		       COALESCE(e.active,TRUE), e.runde_modus, e.time_mode, e.switch_mode, e.best_of,
		       e.training, e.training_zeit_s,
		       (SELECT COUNT(*) FROM starters st WHERE st.event_id = e.id),
		       (SELECT COUNT(*) FROM competition_participants cp WHERE cp.event_id = e.id)
		FROM events e
		LEFT JOIN disciplines d ON d.id = e.discipline_id
		WHERE e.id = $1::uuid`, id,
	).Scan(
		&c.ID, &c.Name, &c.Type, &c.StartsOn, &c.EndsOn, &c.Status,
		&c.DisciplineID, &c.DisciplineName,
		&c.Location, &c.Liga, &c.Notes, &c.Active, &c.RundeModus, &c.TimeMode, &c.SwitchMode, &c.BestOf,
		&c.Training, &c.TrainingZeitS,
		&c.StarterCount, &c.ParticipantCount,
	)
	return c, err
}

func (s *Store) CreateCompetition(ctx context.Context, c Competition) (string, error) {
	sd, _ := time.Parse("2006-01-02", c.StartsOn)
	ed, _ := time.Parse("2006-01-02", c.EndsOn)
	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO events (name, type, starts_on, ends_on, discipline_id, location, liga, notes, active, runde_modus,
		                    time_mode, switch_mode, best_of, status, training, training_zeit_s)
		VALUES ($1, $2, $3, $4, NULLIF($5,'')::uuid, NULLIF($6,''), NULLIF($7,''), NULLIF($8,''), $9, $10,
		        COALESCE(NULLIF($11,''), (SELECT default_time_mode FROM app_settings WHERE id=1), 'soft'),
		        COALESCE(NULLIF($12,''), (SELECT default_switch_mode FROM app_settings WHERE id=1), 'individuell'),
		        COALESCE($13::smallint, 5),
		        COALESCE(NULLIF($14,''), 'planned')::event_status, $15, $16)
		RETURNING id`,
		c.Name, c.Type, nullTime(sd), nullTime(ed),
		c.DisciplineID, c.Location, c.Liga, c.Notes, c.Active, rundeModus(c.RundeModus), timeMode(c.TimeMode), switchMode(c.SwitchMode), c.BestOf,
		createStatus(c.Status), c.Training, c.TrainingZeitS,
	).Scan(&id)
	return id, err
}

// createStatus: Status beim Anlegen (Formular "Status"); nur planned/running,
// unbekannt -> planned.
func createStatus(st string) string {
	if st == "running" {
		return st
	}
	return "planned"
}

func (s *Store) UpdateCompetition(ctx context.Context, c Competition) error {
	sd, _ := time.Parse("2006-01-02", c.StartsOn)
	ed, _ := time.Parse("2006-01-02", c.EndsOn)
	_, err := s.pool.Exec(ctx, `
		UPDATE events SET
		  name          = $1, type          = $2,
		  starts_on     = $3, ends_on       = $4,
		  discipline_id = NULLIF($5,'')::uuid,
		  location      = NULLIF($6,''),  liga = NULLIF($7,''), notes = NULLIF($8,''),
		  status        = $9::event_status,
		  active        = $10, runde_modus = COALESCE(NULLIF($12,''), runde_modus),
		  time_mode = COALESCE(NULLIF($13,''), time_mode),
		  switch_mode = COALESCE(NULLIF($14,''), switch_mode),
		  best_of = COALESCE($15::smallint, best_of),
		  training = $16, training_zeit_s = $17, updated_at    = now()
		WHERE id = $11`,
		c.Name, c.Type, nullTime(sd), nullTime(ed),
		c.DisciplineID, c.Location, c.Liga, c.Notes, c.Status,
		c.Active, c.ID, rundeModusOrKeep(c.RundeModus), timeMode(c.TimeMode), switchMode(c.SwitchMode), c.BestOf,
		c.Training, c.TrainingZeitS,
	)
	return err
}

func (s *Store) DeleteCompetition(ctx context.Context, id string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Trainingswettkampf: virtuelle Gegner (Schützen, Starter, Sessions) und
	// die virtuelle Mannschaft gehören nur zu diesem Wettkampf - in derselben
	// Transaktion, damit sie bleiben, wenn das Löschen scheitert (z. B. noch
	// echte Starter eingetragen)
	if err := s.deleteTrainingVirtuellTx(ctx, tx, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM events WHERE id = $1`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) SetCompetitionStatus(ctx context.Context, id, status string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE events SET status=$1::event_status, updated_at=now() WHERE id=$2`,
		status, id)
	return err
}

// ── Teilnehmer (Runde / Gruppe) ─────────────────────────────────────────────

func (s *Store) ListParticipants(ctx context.Context, eventID string) ([]CompetitionParticipant, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT cp.id, cp.event_id,
		       COALESCE(cp.team_id::text,''), COALESCE(cp.club_id::text,''), COALESCE(cp.gau_id::text,''),
		       COALESCE(t.name, c.name, g.name,''),
		       CASE WHEN cp.team_id IS NOT NULL THEN 'team'
		            WHEN cp.club_id IS NOT NULL THEN 'club'
		            ELSE 'gau' END,
		       COALESCE(cp.sort_order,0), COALESCE(t.virtual,false)
		FROM competition_participants cp
		LEFT JOIN teams  t ON t.id = cp.team_id
		LEFT JOIN clubs  c ON c.id = cp.club_id
		LEFT JOIN gaue   g ON g.id = cp.gau_id
		WHERE cp.event_id = $1
		ORDER BY cp.sort_order, cp.created_at`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CompetitionParticipant
	for rows.Next() {
		var p CompetitionParticipant
		if err := rows.Scan(
			&p.ID, &p.EventID,
			&p.TeamID, &p.ClubID, &p.GauID,
			&p.Label, &p.EntityType, &p.SortOrder, &p.Virtual,
		); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) AddParticipant(ctx context.Context, eventID string, p CompetitionParticipant) (string, error) {
	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO competition_participants (event_id, team_id, club_id, gau_id, sort_order)
		VALUES ($1, NULLIF($2,'')::uuid, NULLIF($3,'')::uuid, NULLIF($4,'')::uuid, $5)
		RETURNING id`,
		eventID, p.TeamID, p.ClubID, p.GauID, p.SortOrder,
	).Scan(&id)
	return id, err
}

func (s *Store) RemoveParticipant(ctx context.Context, participantID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM competition_participants WHERE id=$1`, participantID)
	return err
}

// ── Starter (Einzel + optional Runde/Gruppe) ─────────────────────────────────

func (s *Store) ListStarters(ctx context.Context, eventID string) ([]CompetitionStarter, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT st.id, st.event_id, st.shooter_id,
		       sh.last_name, sh.first_name,
		       COALESCE(sh.pass_no,''), COALESCE(c.name,''),
		       COALESCE(st.team_id::text,''), COALESCE(t.name,''),
		       COALESCE(st.discipline_id::text,''),
		       COALESCE(st.start_no,''),
		       COALESCE(st.role,'S'), st.pair_no, sh.virtual
		FROM starters st
		JOIN shooters sh ON sh.id = st.shooter_id
		LEFT JOIN clubs c ON c.id  = sh.club_id
		LEFT JOIN teams t ON t.id  = st.team_id
		WHERE st.event_id = $1
		ORDER BY st.team_id NULLS LAST, st.pair_no NULLS LAST, st.role, st.start_no NULLS LAST, sh.last_name`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CompetitionStarter
	for rows.Next() {
		var st CompetitionStarter
		if err := rows.Scan(
			&st.ID, &st.EventID, &st.ShooterID,
			&st.LastName, &st.FirstName,
			&st.PassNo, &st.ClubName,
			&st.TeamID, &st.TeamName,
			&st.DisciplineID, &st.StartNo, &st.Role, &st.PairNo, &st.Virtual,
		); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// AddStarter traegt einen Starter ein. Derselbe Schuetze in derselben
// Disziplin ist pro Wettkampf nur einmal erlaubt (ErrStarterExists, 409) -
// der Unique-Index (event_id, shooter_id, discipline_id, start_time) greift
// dafuer nicht, weil start_time hier NULL ist. Advisory-Lock: zwei
// gleichzeitige Aufrufe sehen sonst beide "noch nicht eingetragen".
func (s *Store) AddStarter(ctx context.Context, eventID, shooterID, disciplineID, teamID, startNo, role string) (string, error) {
	if role == "" {
		role = "S"
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('starter:' || $1 || ':' || $2))`, eventID, shooterID); err != nil {
		return "", err
	}
	var name string
	err = tx.QueryRow(ctx, `
		SELECT COALESCE(NULLIF(trim(sh.first_name || ' ' || sh.last_name), ''), 'Schütze')
		FROM starters st JOIN shooters sh ON sh.id = st.shooter_id
		WHERE st.event_id = $1::uuid AND st.shooter_id = $2::uuid
		  AND st.discipline_id IS NOT DISTINCT FROM NULLIF($3,'')::uuid
		LIMIT 1`, eventID, shooterID, disciplineID).Scan(&name)
	if err == nil {
		return "", &wrapErr{msg: name + " ist in dieser Disziplin bereits als Starter eingetragen", inner: ErrStarterExists}
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	var id string
	err = tx.QueryRow(ctx, `
		INSERT INTO starters (event_id, shooter_id, discipline_id, team_id, start_no, role)
		VALUES ($1, $2, NULLIF($3,'')::uuid, NULLIF($4,'')::uuid, NULLIF($5,''), $6)
		ON CONFLICT (event_id, shooter_id, discipline_id, start_time) DO NOTHING
		RETURNING id`,
		eventID, shooterID, disciplineID, teamID, startNo, role,
	).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", &wrapErr{msg: "Schütze ist bereits eingetragen", inner: ErrStarterExists}
	}
	if err != nil {
		return "", err
	}
	return id, tx.Commit(ctx)
}

// ErrStarterExists: Starter (Schuetze + Disziplin) im Wettkampf schon vorhanden.
var ErrStarterExists = errors.New("Schütze ist bereits als Starter eingetragen")

// SetStarterPair: Paarung eines Starters (nil = keine). Ist die Paarung in
// seiner Mannschaft schon vergeben, wird sie dort vorher geloest - so laesst
// sich eine Paarung einfach "umhaengen".
func (s *Store) SetStarterPair(ctx context.Context, eventID, starterID string, pairNo *int) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if pairNo != nil {
		if _, err := tx.Exec(ctx, `
			UPDATE starters SET pair_no = NULL
			WHERE event_id = $1::uuid AND pair_no = $2 AND id <> $3::uuid
			  AND team_id IS NOT DISTINCT FROM (SELECT team_id FROM starters WHERE id = $3::uuid)`,
			eventID, *pairNo, starterID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE starters SET pair_no = $1 WHERE id = $2::uuid AND event_id = $3::uuid`,
		pairNo, starterID, eventID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) SetStarterRole(ctx context.Context, starterID, role string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE starters SET role=$1 WHERE id=$2`, role, starterID)
	return err
}

// ImportTeamStarters fügt alle Mitglieder einer Mannschaft als Starter ein.
// Schützen, die bereits im Wettkampf eingetragen sind, werden übersprungen.
// Gibt die Anzahl neu hinzugefügter Starter zurück.
func (s *Store) ImportTeamStarters(ctx context.Context, eventID, teamID string) (int, error) {
	// Disziplin des Wettkampfs holen
	var disciplineID *string
	err := s.pool.QueryRow(ctx,
		`SELECT discipline_id::text FROM events WHERE id = $1`, eventID,
	).Scan(&disciplineID)
	if err != nil {
		return 0, err
	}
	if disciplineID == nil || *disciplineID == "" {
		return 0, errors.New("Dem Wettkampf ist keine Disziplin zugeordnet – bitte zuerst im Formular setzen")
	}

	tag, err := s.pool.Exec(ctx, `
		INSERT INTO starters (event_id, shooter_id, discipline_id, team_id, role)
		SELECT $1::uuid, tm.shooter_id, $2::uuid, $3::uuid, 'S'
		FROM team_members tm
		WHERE tm.team_id = $3::uuid
		  AND NOT EXISTS (
		      SELECT 1 FROM starters sx
		      WHERE sx.event_id = $1::uuid
		        AND sx.shooter_id = tm.shooter_id
		  )`,
		eventID, *disciplineID, teamID,
	)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

func (s *Store) RemoveStarter(ctx context.Context, starterID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM starters WHERE id=$1`, starterID)
	return err
}

// ── Auswertung ──────────────────────────────────────────────────────────────

// SavedAuswertung ist eine gespeicherte Auswertungskonfiguration.
type SavedAuswertung struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Type      string         `json:"type"`
	EventID   string         `json:"event_id"`
	EventName string         `json:"event_name"`
	Params    map[string]any `json:"params"`
	CreatedAt string         `json:"created_at"`
}

func (s *Store) ListSavedAuswertungen(ctx context.Context, eventID string) ([]SavedAuswertung, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT sa.id::text, sa.name, sa.type,
		       COALESCE(sa.event_id::text,''), COALESCE(e.name,''),
		       sa.params, sa.created_at::text
		FROM saved_auswertungen sa
		LEFT JOIN events e ON e.id = sa.event_id
		WHERE ($1 = '' OR sa.event_id = $1::uuid)
		ORDER BY sa.created_at DESC`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SavedAuswertung
	for rows.Next() {
		var a SavedAuswertung
		var paramsRaw []byte
		if err := rows.Scan(&a.ID, &a.Name, &a.Type,
			&a.EventID, &a.EventName, &paramsRaw, &a.CreatedAt); err != nil {
			return nil, err
		}
		json.Unmarshal(paramsRaw, &a.Params)
		if a.Params == nil {
			a.Params = map[string]any{}
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) CreateSavedAuswertung(ctx context.Context, name, typ, eventID string, params map[string]any) (string, error) {
	paramsJSON, err := json.Marshal(params)
	if err != nil {
		return "", err
	}
	var id string
	err = s.pool.QueryRow(ctx, `
		INSERT INTO saved_auswertungen (name, type, event_id, params)
		VALUES ($1, $2, NULLIF($3,'')::uuid, $4)
		RETURNING id::text`, name, typ, eventID, paramsJSON).Scan(&id)
	return id, err
}

func (s *Store) DeleteSavedAuswertung(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM saved_auswertungen WHERE id=$1::uuid`, id)
	return err
}

// GruppenwettkampfStarter ist ein Starter mit Ergebnis für die Gruppenwettkampf-Auswertung.
type GruppenwettkampfStarter struct {
	StarterID          string  `json:"starter_id"`
	ShooterID          string  `json:"shooter_id"`
	LastName           string  `json:"last_name"`
	FirstName          string  `json:"first_name"`
	ClubName           string  `json:"club_name"`
	ClubID             string  `json:"club_id"`
	GauID              string  `json:"gau_id"`
	TeamID             string  `json:"team_id"`
	TeamName           string  `json:"team_name"`
	DisciplineName     string  `json:"discipline_name"`
	DecimalScoring     bool    `json:"decimal_scoring"`
	ShotCount          int     `json:"shot_count"`
	TotalRings         int     `json:"total_rings"`
	TotalDecimal       float64 `json:"total_decimal"`
	// nil = kein Teiler erfasst (z.B. manuelles Serien-/Gesamtergebnis) -
	// darf in einer Teiler-Wertung nicht als 0 (= bester) zaehlen
	BestCenterDistance *float64 `json:"best_center_distance"`
	InnerTens          int     `json:"inner_tens"`
	SessionStatus      string  `json:"session_status"`
	SessionID          string  `json:"session_id"`
}

// GruppenwettkampfData enthält Gruppen (Participants) und Einzelergebnisse.
type GruppenwettkampfData struct {
	Participants []CompetitionParticipant  `json:"participants"`
	Starters     []GruppenwettkampfStarter `json:"starters"`
}

func (s *Store) ListGruppenwettkampfData(ctx context.Context, eventID string) (*GruppenwettkampfData, error) {
	parts, err := s.ListParticipants(ctx, eventID)
	if err != nil {
		return nil, err
	}
	if parts == nil {
		parts = []CompetitionParticipant{}
	}

	rows, err := s.pool.Query(ctx, `
		SELECT
			st.id::text,
			st.shooter_id::text,
			sh.last_name, sh.first_name,
			COALESCE(c.name, ''),
			COALESCE(c.id::text, ''),
			COALESCE(c.gau_id::text, ''),
			COALESCE(t.id::text, ''),
			COALESCE(t.name, ''),
			COALESCE(d.name, ''),
			COALESCE(d.decimal_scoring, FALSE),
			COALESCE(best.shot_count,    0),
			COALESCE(best.total_rings,   0),
			COALESCE(best.total_decimal, 0.0),
			best.best_center_distance::float8,
			COALESCE(best.inner_tens,    0),
			COALESCE(best.session_status,''),
			COALESCE(best.session_id,    '')
		FROM starters st
		JOIN  shooters sh ON sh.id = st.shooter_id
		LEFT JOIN clubs      c ON c.id = sh.club_id
		LEFT JOIN teams      t ON t.id = st.team_id
		LEFT JOIN disciplines d ON d.id = st.discipline_id
		LEFT JOIN LATERAL (
			SELECT
				se.id::text         AS session_id,
				se.status::text     AS session_status,
				COALESCE(vsr.shot_count,    0)   AS shot_count,
				COALESCE(vsr.total_rings,   0)   AS total_rings,
				COALESCE(vsr.total_decimal, 0.0) AS total_decimal,
				vsr.best_center_distance         AS best_center_distance,
				COALESCE(vsr.inner_tens,    0)   AS inner_tens
			FROM sessions se
			LEFT JOIN v_session_results vsr ON vsr.session_id = se.id
			WHERE (se.starter_id = st.id
			    OR (se.event_id = $1::uuid AND se.shooter_id = st.shooter_id
			        AND se.status::text <> 'aborted'))
			  AND se.stechen_no IS NULL
			ORDER BY COALESCE(vsr.shot_count,0) DESC, se.finished_at DESC NULLS LAST
			LIMIT 1
		) best ON TRUE
		WHERE st.event_id = $1::uuid
		ORDER BY sh.last_name, sh.first_name`,
		eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var starters []GruppenwettkampfStarter
	for rows.Next() {
		var e GruppenwettkampfStarter
		if err := rows.Scan(
			&e.StarterID, &e.ShooterID,
			&e.LastName, &e.FirstName,
			&e.ClubName, &e.ClubID, &e.GauID,
			&e.TeamID, &e.TeamName,
			&e.DisciplineName, &e.DecimalScoring,
			&e.ShotCount, &e.TotalRings, &e.TotalDecimal,
			&e.BestCenterDistance, &e.InnerTens,
			&e.SessionStatus, &e.SessionID,
		); err != nil {
			return nil, err
		}
		starters = append(starters, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if starters == nil {
		starters = []GruppenwettkampfStarter{}
	}
	return &GruppenwettkampfData{Participants: parts, Starters: starters}, nil
}

// RundenwettkampfEntry enthält das Ergebnis eines Starters für die Rundenwettkampf-Auswertung.
type RundenwettkampfEntry struct {
	StarterID      string        `json:"starter_id"`
	ShooterID      string        `json:"shooter_id"`
	LastName       string        `json:"last_name"`
	FirstName      string        `json:"first_name"`
	ClubName       string        `json:"club_name"`
	TeamID         string        `json:"team_id"`
	TeamName       string        `json:"team_name"`
	Role           string        `json:"role"` // S | E | AK
	StartNo        string        `json:"start_no"`
	DisciplineName string        `json:"discipline_name"`
	DecimalScoring bool          `json:"decimal_scoring"`
	ShotCount      int           `json:"shot_count"`
	TotalRings     int           `json:"total_rings"`
	TotalDecimal   float64       `json:"total_decimal"`
	InnerTens      int           `json:"inner_tens"`
	SessionStatus  string        `json:"session_status"`
	SessionID      string        `json:"session_id"`
	PairNo         int           `json:"pair_no"`           // Paarungswettkampf: Paarung, 0 = keine
	MatchShotCount int           `json:"match_shot_count"`  // Wertungsschuesse der Disziplin (Hochrechnung)
	TeamSide       int           `json:"team_side"`         // 0 = Heim, 1 = Gast (competition_participants.sort_order), -1 = sonst
	Stechen        []StechenShot `json:"stechen,omitempty"` // Stechschuesse nach Durchgang (rwk_stechen.go)
}

func (s *Store) ListRundenwettkampfResults(ctx context.Context, eventID string) ([]RundenwettkampfEntry, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT
			st.id::text,
			st.shooter_id::text,
			sh.last_name, sh.first_name,
			COALESCE(c.name, ''),
			COALESCE(t.id::text, ''),
			COALESCE(t.name, ''),
			COALESCE(st.role, 'S'),
			COALESCE(st.start_no, ''),
			COALESCE(d.name, ''),
			COALESCE(d.decimal_scoring, FALSE),
			COALESCE(best.shot_count,     0),
			COALESCE(best.total_rings,    0),
			COALESCE(best.total_decimal,  0.0),
			COALESCE(best.inner_tens,     0),
			COALESCE(best.session_status, ''),
			COALESCE(best.session_id,     ''),
			COALESCE(st.pair_no, 0),
			COALESCE(d.match_shot_count, 0),
			COALESCE(cp.sort_order, -1)::int
		FROM starters st
		LEFT JOIN competition_participants cp ON cp.event_id = st.event_id AND cp.team_id = st.team_id
		JOIN  shooters sh ON sh.id = st.shooter_id
		LEFT JOIN clubs      c ON c.id = sh.club_id
		LEFT JOIN teams      t ON t.id = st.team_id
		LEFT JOIN disciplines d ON d.id = st.discipline_id
		LEFT JOIN LATERAL (
			SELECT
				se.id::text         AS session_id,
				se.status::text     AS session_status,
				COALESCE(vsr.shot_count,    0)   AS shot_count,
				COALESCE(vsr.total_rings,   0)   AS total_rings,
				COALESCE(vsr.total_decimal, 0.0) AS total_decimal,
				COALESCE(vsr.inner_tens,    0)   AS inner_tens
			FROM sessions se
			LEFT JOIN v_session_results vsr ON vsr.session_id = se.id
			WHERE (se.starter_id = st.id
			    OR (se.event_id = $1::uuid AND se.shooter_id = st.shooter_id
			        AND se.status::text <> 'aborted'))
			  AND se.stechen_no IS NULL
			ORDER BY COALESCE(vsr.shot_count,0) DESC, se.finished_at DESC NULLS LAST
			LIMIT 1
		) best ON TRUE
		WHERE st.event_id = $1::uuid
		ORDER BY
			t.name NULLS LAST,
			CASE WHEN COALESCE(st.role,'S') = 'AK' THEN 1 ELSE 0 END,
			CASE WHEN COALESCE(d.decimal_scoring, FALSE)
			     THEN COALESCE(best.total_decimal, -1)
			     ELSE COALESCE(best.total_rings, -1)::numeric
			END DESC,
			COALESCE(best.inner_tens, -1) DESC`,
		eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RundenwettkampfEntry
	for rows.Next() {
		var e RundenwettkampfEntry
		if err := rows.Scan(
			&e.StarterID, &e.ShooterID,
			&e.LastName, &e.FirstName,
			&e.ClubName, &e.TeamID, &e.TeamName,
			&e.Role, &e.StartNo, &e.DisciplineName, &e.DecimalScoring,
			&e.ShotCount, &e.TotalRings, &e.TotalDecimal, &e.InnerTens,
			&e.SessionStatus, &e.SessionID, &e.PairNo, &e.MatchShotCount, &e.TeamSide,
		); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	return out, s.attachStechen(ctx, eventID, out)
}

// ----------------------------------------------------------------------------
// Simulator (Kalibrier-Neuberechnung aus gespeicherten air_ns-Rohdaten,
// siehe simulator.go)
// ----------------------------------------------------------------------------

// SimShotRaw: ein Schuss mit allen fuer die Neuberechnung noetigen Rohdaten.
// PiezoNs (gleiche Zeitbasis wie AirNs, "relativ zum insgesamt ersten
// erfassten Mikrofon") wird fuer die Piezo-Bestaetigung (SET PIEZO,
// PIEZOMIN/PIEZOMAX) gebraucht.
type SimShotRaw struct {
	ShotNo       int        `json:"shot_no"`
	Kind         string     `json:"kind"`
	PartNo       int        `json:"part_no,omitempty"` // mehrteilige Disziplin (discipline_parts.go)
	Status       string     `json:"status"`
	XMM          float64    `json:"x_mm"`
	YMM          float64    `json:"y_mm"`
	Ring         int        `json:"ring"`
	Decimal      float64    `json:"decimal"`
	AirNs        [6][]int64 `json:"air_ns"`
	PiezoNs      *int64     `json:"piezo_ns,omitempty"`
	HasRaw       bool       `json:"has_raw"`
	RejectReason string     `json:"reject_reason,omitempty"`

	// Firmware Rev 4.13-4.15 (migrations/078, nil/"" bei aelteren Schuessen):
	// Pulsbreiten der ersten Flanken (nur MCPWM), zum Schusszeitpunkt aktive
	// Schallgeschwindigkeit, Erfassungsmodus, eingestelltes WALKK und
	// Auswertepfad - siehe SimShotRaw.solveInput.
	AirWNs      [6]*int64 `json:"air_w_ns"`
	SoundActMps *float64  `json:"sound_act_mps,omitempty"`
	Capture     string    `json:"capture,omitempty"`
	WalkK       *float64  `json:"walk_k,omitempty"`
	Algo        string    `json:"algo,omitempty"`
	// Raw: Rohdaten-Telegramm (SET RAWLOG=1, Firmware 4.16.0, migrations/079)
	// - nil ohne RAWLOG. Siehe sim_raw.go.
	Raw *RawEdges `json:"raw,omitempty"`
}

// SessionShotsRaw laedt alle Schuesse einer Session inkl. air_ns-Rohdaten
// fuer den Simulator. reject-Telegramme haben kein air_ns (HasRaw=false) -
// die Firmware sendet dafuer keine Mikrofon-Flanken, sie koennen daher nicht
// neu berechnet werden.
func (s *Store) SessionShotsRaw(ctx context.Context, sessionID string) ([]SimShotRaw, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT shot_no, kind::text, status::text, x_mm, y_mm, ring, decimal_value,
		       air_ns, piezo_ns, COALESCE(reject_reason,''),
		       air_w_ns, sound_act_mps::float8, COALESCE(capture,''), walk_k::float8, COALESCE(algo,''),
		       raw_edges, COALESCE(part_no, 0)
		FROM shots WHERE session_id=$1 ORDER BY shot_no`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SimShotRaw
	for rows.Next() {
		var r SimShotRaw
		var airNsRaw, airWRaw, rawEdges []byte
		// manuell/per Wertmaschine erfasste Schuesse haben ggf. keine Lage
		// bzw. keinen Ring (NULL) - dann 0, sie haben ohnehin keine Rohdaten
		var x, y, dec *float64
		var ring *int
		if err := rows.Scan(&r.ShotNo, &r.Kind, &r.Status, &x, &y,
			&ring, &dec, &airNsRaw, &r.PiezoNs, &r.RejectReason,
			&airWRaw, &r.SoundActMps, &r.Capture, &r.WalkK, &r.Algo, &rawEdges, &r.PartNo); err != nil {
			return nil, err
		}
		if x != nil && y != nil {
			r.XMM, r.YMM = *x, *y
		}
		if ring != nil {
			r.Ring = *ring
		}
		if dec != nil {
			r.Decimal = *dec
		}
		r.Raw = parseRawEdges(rawEdges)
		if len(airWRaw) > 0 {
			var w []*int64
			if err := json.Unmarshal(airWRaw, &w); err == nil && len(w) == 6 {
				copy(r.AirWNs[:], w)
			}
		}
		if len(airNsRaw) > 0 {
			var nested [][]int64
			if err := json.Unmarshal(airNsRaw, &nested); err == nil && len(nested) == 6 {
				for i := 0; i < 6; i++ {
					r.AirNs[i] = nested[i]
				}
				r.HasRaw = true
			}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SessionTargets liefert die Ziel-IDs (Wertung/Probe, falls abweichend), die
// Serienlaenge und die StandPC-Scheibennummer (fuer die visuelle Referenz-
// scheibe im Simulator, siehe target_geometry.go) der Disziplin einer
// Session - fuer die Wertung im Simulator (analog zur Stand-PC-Logik: Probe
// nutzt sighting_target_id, falls gesetzt, sonst dieselbe Scheibe wie die
// Wertung).
func (s *Store) SessionTargets(ctx context.Context, sessionID string) (targetID, sightingTargetID string, shotsPerSeries, standpcTargetNo int, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT d.target_id::text, COALESCE(d.sighting_target_id::text,''),
		       d.shots_per_series, d.standpc_target_no
		FROM sessions se JOIN disciplines d ON d.id = se.discipline_id
		WHERE se.id = $1`, sessionID).Scan(&targetID, &sightingTargetID, &shotsPerSeries, &standpcTargetNo)
	return
}

// LoadTargetDef laedt die Scheibengeometrie (targets + target_rings) fuer
// die Wertung im Simulator (simulator.go: TargetDef/Scorer).
func (s *Store) LoadTargetDef(ctx context.Context, targetID string) (*TargetDef, error) {
	var t TargetDef
	var glueckNo *int
	if err := s.pool.QueryRow(ctx, `
		SELECT name, caliber_mm, edge_scoring, COALESCE(inner_ten_d_mm,0), glueck_no
		FROM targets WHERE id=$1::uuid`, targetID).Scan(
		&t.Name, &t.CaliberMM, &t.EdgeScoring, &t.InnerTenDMM, &glueckNo); err != nil {
		return nil, err
	}
	t.Glueck = glueckByNo(glueckNo)
	rows, err := s.pool.Query(ctx, `
		SELECT ring_value, diameter_mm FROM target_rings WHERE target_id=$1::uuid`, targetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var rd RingDef
		if err := rows.Scan(&rd.Value, &rd.DiameterMM); err != nil {
			return nil, err
		}
		t.Rings = append(t.Rings, rd)
	}
	return &t, rows.Err()
}

// SimulatorConfig: benannter, wiederverwendbarer Parametersatz. LaneNo (seit
// Migration 068) wird aus der beim Speichern gerade geladenen Session
// uebernommen (siehe api.go saveSimulatorConfig) - nil bei aelteren, davor
// gespeicherten Configs oder wenn beim Speichern keine Session geladen war.
// CreatedAt ist eigentlich "zuletzt gespeichert" (siehe SaveSimulatorConfig,
// wird bei ON CONFLICT ebenfalls aktualisiert), damit eine Config nach dem
// erneuten Ueberschreiben in einer nach Datum sortierten Liste vorne bleibt.
type SimulatorConfig struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Params    SimParams `json:"params"`
	LaneNo    *int      `json:"lane_no,omitempty"`
	CreatedAt string    `json:"created_at"`
}

func (s *Store) ListSimulatorConfigs(ctx context.Context) ([]SimulatorConfig, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, name, params, lane_no, created_at::text
		FROM simulator_configs ORDER BY lane_no NULLS LAST, created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SimulatorConfig
	for rows.Next() {
		var c SimulatorConfig
		var paramsRaw []byte
		if err := rows.Scan(&c.ID, &c.Name, &paramsRaw, &c.LaneNo, &c.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(paramsRaw, &c.Params)
		out = append(out, c)
	}
	return out, rows.Err()
}

// SaveSimulatorConfig legt einen Parametersatz an oder ueberschreibt ihn,
// falls der Name bereits existiert ("Speichern unter existierendem Namen") -
// lane_no/created_at werden dabei ebenfalls aktualisiert (siehe
// SimulatorConfig-Kommentar).
func (s *Store) SaveSimulatorConfig(ctx context.Context, name string, laneNo *int, params SimParams) (string, error) {
	paramsJSON, err := json.Marshal(params)
	if err != nil {
		return "", err
	}
	var id string
	err = s.pool.QueryRow(ctx, `
		INSERT INTO simulator_configs (name, params, lane_no) VALUES ($1, $2, $3)
		ON CONFLICT (name) DO UPDATE SET params = EXCLUDED.params, lane_no = EXCLUDED.lane_no, created_at = now()
		RETURNING id::text`, name, paramsJSON, laneNo).Scan(&id)
	return id, err
}

// GetSimulatorConfig: ein gespeicherter Parametersatz (nil = unbekannt).
func (s *Store) GetSimulatorConfig(ctx context.Context, id string) (*SimulatorConfig, error) {
	var c SimulatorConfig
	var paramsRaw []byte
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, name, params, lane_no, created_at::text
		FROM simulator_configs WHERE id=$1::uuid`, id).Scan(&c.ID, &c.Name, &paramsRaw, &c.LaneNo, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(paramsRaw, &c.Params)
	return &c, nil
}

func (s *Store) DeleteSimulatorConfig(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM simulator_configs WHERE id=$1::uuid`, id)
	return err
}
