package main

// wk_selfservice.go: Selbstbedienung bei Wettkaempfen.
//
// Die Aufsicht reserviert Staende fuer einen Wettkampf (Stand-Leiste in der
// Wettkampf-Bearbeitung). Am Stand-PC waehlt sich dann der Starter selbst aus
// der Starterliste aus; der Stand wird wie bei einer Zuweisung durch die
// Aufsicht belegt (Disziplin des Starters bzw. des Wettkampfs, Wettkampf als
// Veranstaltung). Nach der Scheibe wartet der Stand wieder auf den naechsten
// Starter - die Reservierung bleibt, bis die Aufsicht sie beendet.
//
// Zur Auswahl stehen nur Starter ohne Ergebnis: keine Session dieses
// Wettkampfs mit Wertungsschuessen und nicht gerade auf einem Stand.
// Die Reservierung liegt in ps_lane_selfservice (event_id, migrations/110),
// damit alle bestehenden "Stand reserviert"-Pruefungen mitgreifen.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// WKSelfServiceInfo: Zustand eines Stands fuer den Stand-PC (nil = keine
// Wettkampf-Selbstbedienung an diesem Stand).
type WKSelfServiceInfo struct {
	EventID   string `json:"event_id"`
	EventName string `json:"event_name"`
	EventType string `json:"event_type"`
	// NeedsStarter: Stand ist frei und wartet auf die Starterwahl
	NeedsStarter bool `json:"needs_starter"`
	// Offen: Anzahl Starter, die noch waehlen koennen
	Offen int `json:"offen"`
}

// WKSelfServiceStarter: Eintrag der Starterwahl am Stand-PC.
type WKSelfServiceStarter struct {
	StarterID string `json:"starter_id"`
	Name      string `json:"name"`
	ClubName  string `json:"club_name,omitempty"`
	TeamName  string `json:"team_name,omitempty"`
	StartNo   string `json:"start_no,omitempty"`
	Role      string `json:"role,omitempty"`
	PairNo    *int   `json:"pair_no,omitempty"`
}

// wkOffeneStarterSQL: Starter des Wettkampfs $1 ohne Ergebnis und ohne
// laufende Belegung. Ergebnis = Session dieses Wettkampfs mit mindestens
// einem Wertungsschuss (v_session_results), auch manuell erfasst.
const wkOffeneStarterSQL = `
	FROM starters st
	JOIN shooters sh ON sh.id = st.shooter_id
	LEFT JOIN clubs c ON c.id = sh.club_id
	LEFT JOIN teams t ON t.id = st.team_id
	WHERE st.event_id::text = $1 AND NOT sh.virtual
	  AND NOT EXISTS (
	      SELECT 1 FROM sessions se
	      LEFT JOIN v_session_results r ON r.session_id = se.id
	      WHERE se.event_id = st.event_id AND se.shooter_id = st.shooter_id
	        AND NOT se.maintenance
	        AND (se.status IN ('assigned','sighting','match','paused') OR COALESCE(r.shot_count,0) > 0))`

// AssignWettkampfSelfServiceToLane reserviert einen freien Stand fuer die
// Selbstbedienung eines Wettkampfs.
func (s *Store) AssignWettkampfSelfServiceToLane(ctx context.Context, eventID string, laneNo int) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var laneID string
	var virtual bool
	if err := tx.QueryRow(ctx,
		`SELECT id, virtual FROM lanes WHERE lane_no=$1 AND active FOR UPDATE`,
		laneNo).Scan(&laneID, &virtual); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound(fmt.Sprintf("Stand %d nicht gefunden", laneNo))
		}
		return err
	}
	if virtual {
		return &httpError{code: 400, msg: fmt.Sprintf("Stand %d ist ein virtueller Stand (manuelle Eingabe) – hier nicht belegbar", laneNo)}
	}
	var evType string
	if err := tx.QueryRow(ctx, `SELECT type::text FROM events WHERE id::text=$1`, eventID).Scan(&evType); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return &httpError{code: 404, msg: "Wettkampf nicht gefunden"}
		}
		return err
	}
	var busy bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM sessions WHERE lane_id=$1
		               AND status IN ('assigned','sighting','match','paused'))
		    OR EXISTS (SELECT 1 FROM ps_lane_pending WHERE lane_id=$1)`, laneID).Scan(&busy); err != nil {
		return err
	}
	if busy {
		return ErrLaneBusy
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO ps_lane_selfservice (lane_id, event_id) VALUES ($1, $2::uuid)
		ON CONFLICT (lane_id) DO UPDATE SET created_at = now()
		WHERE ps_lane_selfservice.event_id = EXCLUDED.event_id`, laneID, eventID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrLaneBusy // fuer ein Preisschiessen oder einen anderen Wettkampf reserviert
	}
	return tx.Commit(ctx)
}

// wkSelfServiceEventOfLane: Wettkampf, fuer den der Stand reserviert ist ("" = keiner).
func (s *Store) wkSelfServiceEventOfLane(ctx context.Context, laneNo int) (string, error) {
	var eventID string
	err := s.pool.QueryRow(ctx, `
		SELECT lsv.event_id::text FROM ps_lane_selfservice lsv
		JOIN lanes l ON l.id = lsv.lane_id
		WHERE l.lane_no=$1 AND lsv.event_id IS NOT NULL`, laneNo).Scan(&eventID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return eventID, err
}

// GetLaneWettkampfSelfService: Zustand fuer den Stand-PC (nil = keine
// Wettkampf-Selbstbedienung an diesem Stand).
func (s *Store) GetLaneWettkampfSelfService(ctx context.Context, laneNo int) (*WKSelfServiceInfo, error) {
	var info WKSelfServiceInfo
	var busy bool
	err := s.pool.QueryRow(ctx, `
		SELECT ev.id::text, ev.name, ev.type::text,
		       EXISTS (SELECT 1 FROM sessions x WHERE x.lane_id=l.id
		               AND x.status IN ('assigned','sighting','match','paused'))
		FROM ps_lane_selfservice lsv
		JOIN lanes l   ON l.id = lsv.lane_id
		JOIN events ev ON ev.id = lsv.event_id
		WHERE l.lane_no=$1`, laneNo).Scan(&info.EventID, &info.EventName, &info.EventType, &busy)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	info.NeedsStarter = !busy
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) `+wkOffeneStarterSQL, info.EventID).Scan(&info.Offen); err != nil {
		return nil, err
	}
	return &info, nil
}

// ListWettkampfSelfServiceStarters: waehlbare Starter am reservierten Stand,
// optional nach Name, Startnummer, Verein oder Mannschaft gefiltert.
func (s *Store) ListWettkampfSelfServiceStarters(ctx context.Context, laneNo int, q string) ([]WKSelfServiceStarter, error) {
	eventID, err := s.wkSelfServiceEventOfLane(ctx, laneNo)
	if err != nil {
		return nil, err
	}
	if eventID == "" {
		return nil, &httpError{code: 400, msg: "Stand ist nicht für einen Wettkampf in Selbstbedienung reserviert"}
	}
	q = strings.TrimSpace(q)
	rows, err := s.pool.Query(ctx, `
		SELECT st.id::text, sh.last_name || ', ' || sh.first_name, COALESCE(c.name,''),
		       COALESCE(t.name,''), COALESCE(st.start_no,''), COALESCE(st.role,'S'), st.pair_no `+
		wkOffeneStarterSQL+`
		  AND ($2 = '' OR sh.last_name || ' ' || sh.first_name || ' ' || sh.first_name || ' ' || sh.last_name
		                  || ' ' || COALESCE(st.start_no,'') || ' ' || COALESCE(c.name,'') || ' ' || COALESCE(t.name,'')
		                  ILIKE '%' || $2 || '%')
		ORDER BY sh.last_name, sh.first_name
		LIMIT 200`, eventID, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WKSelfServiceStarter{}
	for rows.Next() {
		var x WKSelfServiceStarter
		if err := rows.Scan(&x.StarterID, &x.Name, &x.ClubName, &x.TeamName, &x.StartNo, &x.Role, &x.PairNo); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// SelectStarterAtLane: der Starter waehlt sich am reservierten Stand selbst
// aus - der Stand wird belegt wie bei einer Zuweisung durch die Aufsicht.
func (s *Store) SelectStarterAtLane(ctx context.Context, laneNo int, starterID string) (string, error) {
	eventID, err := s.wkSelfServiceEventOfLane(ctx, laneNo)
	if err != nil {
		return "", err
	}
	if eventID == "" {
		return "", &httpError{code: 400, msg: "Stand ist nicht für einen Wettkampf in Selbstbedienung reserviert"}
	}
	var shooterID, disciplineID string
	err = s.pool.QueryRow(ctx, `
		SELECT st.shooter_id::text, COALESCE(st.discipline_id::text, ev.discipline_id::text, '') `+
		strings.Replace(wkOffeneStarterSQL, "FROM starters st", "FROM starters st JOIN events ev ON ev.id = st.event_id", 1)+`
		  AND st.id::text = $2`, eventID, starterID).Scan(&shooterID, &disciplineID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", &httpError{code: 409, msg: "Dieser Starter hat bereits ein Ergebnis oder schießt gerade auf einem anderen Stand"}
	}
	if err != nil {
		return "", err
	}
	if disciplineID == "" {
		return "", &httpError{code: 400, msg: "Für diesen Starter bzw. Wettkampf ist keine Disziplin festgelegt"}
	}
	sid, err := s.assignLane(ctx, laneNo, shooterID, disciplineID, eventID, true, false)
	if err == nil {
		// Start verknuepfen (Sportklasse im PDF, Meisterschaften)
		_, _ = s.pool.Exec(ctx, `UPDATE sessions SET starter_id = $2::uuid WHERE id = $1::uuid AND starter_id IS NULL`, sid, starterID)
	}
	return sid, err
}

// ----------------------------------------------------------------------------
// Handler
// ----------------------------------------------------------------------------

func laneNoOf(r *http.Request) (int, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return 0, errBadRequest("ungueltige Standnummer")
	}
	return no, nil
}

// POST /api/competitions/{id}/selbstbedienung {lane_no}
func (a *APIServer) postWKSelfService(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		LaneNo int `json:"lane_no"`
	}](r)
	if err != nil || body.LaneNo < 1 {
		return nil, errBadRequest("lane_no erforderlich")
	}
	if err := a.store.AssignWettkampfSelfServiceToLane(r.Context(), r.PathValue("id"), body.LaneNo); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

// POST /api/competitions/{id}/selbstbedienung-alle {aktiv, lanes}: wie beim
// Preisschiessen (postSelfServiceAll) - ein: angegebene freie Staende
// reservieren; aus: alle Reservierungen dieses Wettkampfs beenden (ein
// gerade schiessender Starter schiesst zu Ende, danach ist der Stand frei).
func (a *APIServer) postWKSelfServiceAll(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		Aktiv bool  `json:"aktiv"`
		Lanes []int `json:"lanes"`
	}](r)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	eventID := r.PathValue("id")
	ok, belegt, laufend, fehler := []int{}, []int{}, []int{}, []string{}
	if body.Aktiv {
		for _, no := range body.Lanes {
			err := a.store.AssignWettkampfSelfServiceToLane(ctx, eventID, no)
			switch {
			case err == nil:
				ok = append(ok, no)
			case errors.Is(err, ErrLaneBusy):
				belegt = append(belegt, no)
			default:
				fehler = append(fehler, fmt.Sprintf("Stand %d: %v", no, err))
			}
		}
		return map[string]any{"ok": ok, "belegt": belegt, "fehler": fehler}, nil
	}
	rows, err := a.store.pool.Query(ctx, `
		DELETE FROM ps_lane_selfservice v USING lanes l
		WHERE l.id = v.lane_id AND v.event_id::text = $1
		RETURNING l.lane_no,
		          EXISTS (SELECT 1 FROM sessions x WHERE x.lane_id=l.id
		                  AND x.status IN ('assigned','sighting','match','paused'))`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var no int
		var busy bool
		if err := rows.Scan(&no, &busy); err != nil {
			return nil, err
		}
		if busy {
			laufend = append(laufend, no)
		} else {
			ok = append(ok, no)
		}
	}
	return map[string]any{"ok": ok, "laufend": laufend, "fehler": fehler}, rows.Err()
}

// DELETE /api/competitions/{id}/selbstbedienung/{no}: Reservierung eines
// Stands beenden (ein gerade schiessender Starter schiesst zu Ende).
func (a *APIServer) deleteWKSelfService(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := laneNoOf(r)
	if err != nil {
		return nil, err
	}
	if _, err := a.store.pool.Exec(r.Context(), `
		DELETE FROM ps_lane_selfservice
		WHERE lane_id = (SELECT id FROM lanes WHERE lane_no=$1) AND event_id::text = $2`,
		no, r.PathValue("id")); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

// GET /api/lanes/{no}/wettkampf-selbstbedienung (Stand-PC, alle 3 s)
func (a *APIServer) getLaneWKSelfService(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := laneNoOf(r)
	if err != nil {
		return nil, err
	}
	return a.store.GetLaneWettkampfSelfService(r.Context(), no)
}

// GET /api/lanes/{no}/wettkampf-selbstbedienung/starter?q=
func (a *APIServer) getLaneWKSelfServiceStarters(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := laneNoOf(r)
	if err != nil {
		return nil, err
	}
	return a.store.ListWettkampfSelfServiceStarters(r.Context(), no, r.URL.Query().Get("q"))
}

// POST /api/lanes/{no}/wettkampf-selbstbedienung/starter {starter_id}
func (a *APIServer) postLaneWKSelfServiceStarter(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := laneNoOf(r)
	if err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		StarterID string `json:"starter_id"`
	}](r)
	if err != nil || body.StarterID == "" {
		return nil, errBadRequest("starter_id erforderlich")
	}
	id, err := a.store.SelectStarterAtLane(r.Context(), no, body.StarterID)
	if err != nil {
		return nil, err
	}
	return map[string]string{"session_id": id}, nil
}
