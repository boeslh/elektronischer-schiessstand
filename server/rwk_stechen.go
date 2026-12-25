// ============================================================================
// rwk_stechen.go – Stechschuesse im Paarungswettkampf.
//
// Endet eine Paarung unentschieden, wird sie durch einzelne Stechschuesse
// entschieden. Ablauf (Standsteuerung, Bereich "Stechen erforderlich"):
//
//   - Stand raeumen: alle Schuetzen verlassen den Stand (nur Hinweis - die
//     Sessions der anderen Schuetzen bleiben, ihr Ergebnis bleibt am Stand
//     stehen).
//   - Der Bediener waehlt die Paarung und die beiden Staende (frei oder die
//     eigenen der beiden Schuetzen), an die die Schuetzen aufgerufen werden. Mehrere Stechen von hinten nach vorne
//     (Paarung 5 vor Paarung 4), die Liste ist so sortiert.
//   - 2 Minuten Vorbereitungszeit vor dem ersten Stechschuss (nur
//     Trockenschuesse, ein Schuss wird nicht gewertet), danach 50 Sekunden
//     je Stechschuss.
//   - Stechschuss 1 bis 3 in vollen Ringen, ab dem 4. in Zehntel; die
//     Paarung ist entschieden, sobald in einem Durchgang ein Schuetze besser
//     ist. Kein Schuss (Zeit abgelaufen bei harter Schiesszeit oder Stand
//     ohne Schuss freigegeben) zaehlt 0.
//
// Jeder Stechschuss ist eine eigene Session (sessions.stechen_no/stechen_of,
// migrations/083) mit genau einem Wertungsschuss ohne Probe: der Stand-PC
// beginnt dadurch mit leerer Scheibe, das Ergebnis der Wertungs-Session
// bleibt unveraendert (siehe ActiveSessionForLane).
// ============================================================================
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"

	"github.com/jackc/pgx/v5"
)

const (
	// stechenRingRounds: so viele Stechschuesse zaehlen in vollen Ringen,
	// danach Zehntel.
	stechenRingRounds = 3
	// stechenPrepS: Vorbereitungszeit vor dem ersten Stechschuss einer
	// Paarung (nur Trockenschuesse).
	stechenPrepS = 120
	// stechenShotS: Schiesszeit je Stechschuss.
	stechenShotS = 50
)

// StechenShot: ein Stechschuss (Durchgang No) - Shot=false, solange der
// Stechschuss-Durchgang laeuft und noch kein Schuss gefallen ist. Missed:
// kein Schuss abgegeben (zaehlt 0).
type StechenShot struct {
	No      int     `json:"no"`
	Shot    bool    `json:"shot"`
	Missed  bool    `json:"missed,omitempty"`
	Ring    int     `json:"ring"`
	Decimal float64 `json:"decimal"`
	LaneNo  int     `json:"lane_no"`
}

// stechenValue: Wert eines Stechschusses fuer den Vergleich.
func stechenValue(s StechenShot) float64 {
	switch {
	case s.Missed || !s.Shot:
		return 0
	case s.No > stechenRingRounds:
		return s.Decimal
	}
	return float64(s.Ring)
}

// stechenDone: Stechschuss abgeschlossen (Schuss oder keine Abgabe).
func stechenDone(s StechenShot) bool { return s.Shot || s.Missed }

// decideStechen: Sieger nach Stechschuessen (0 Heim, 1 Gast, -1 offen) und
// die Zahl der abgeschlossenen Durchgaenge.
func decideStechen(heim, gast []StechenShot) (winner, done int) {
	byNo := func(list []StechenShot) map[int]StechenShot {
		m := map[int]StechenShot{}
		for _, s := range list {
			m[s.No] = s
		}
		return m
	}
	h, g := byNo(heim), byNo(gast)
	for n := 1; ; n++ {
		hs, ok1 := h[n]
		gs, ok2 := g[n]
		if !ok1 || !ok2 || !stechenDone(hs) || !stechenDone(gs) {
			return -1, n - 1
		}
		hv, gv := stechenValue(hs), stechenValue(gs)
		switch {
		case hv > gv:
			return 0, n
		case gv > hv:
			return 1, n
		}
	}
}

// stechenMissedSQL: Stechschuss-Session (Alias se, Schuss sh, Wettkampf ev)
// ohne Schuss, die nicht mehr laeuft: beendet, oder bei harter Schiesszeit
// Vorbereitungs- plus Schusszeit (mit Gutschrift und 5 s Kulanz) abgelaufen.
// Gleiche Regel in preisanzeige/rwk_paarung.go.
const stechenMissedSQL = `(sh.ring IS NULL AND (se.status::text = 'finished' OR (
	COALESCE(ev.time_mode, (SELECT default_time_mode FROM app_settings WHERE id=1), 'soft') = 'hard'
	AND now() > COALESCE(se.time_started_at, se.started_at) + make_interval(secs =>
		CASE WHEN se.stechen_no = 1 THEN 120 ELSE 0 END + 50 + COALESCE(se.time_bonus_s, 0) + 5))))`

// attachStechen: Stechschuesse je Starter an die Eintraege haengen.
func (s *Store) attachStechen(ctx context.Context, eventID string, entries []RundenwettkampfEntry) error {
	rows, err := s.pool.Query(ctx, `
		SELECT se.starter_id::text, se.stechen_no, l.lane_no,
		       sh.ring IS NOT NULL, `+stechenMissedSQL+`,
		       COALESCE(sh.ring, 0), COALESCE(sh.decimal_value, 0)::float8
		FROM sessions se
		JOIN lanes l ON l.id = se.lane_id
		JOIN events ev ON ev.id = se.event_id
		LEFT JOIN LATERAL (
			SELECT COALESCE(corrected_ring, ring) AS ring,
			       COALESCE(corrected_decimal_value, decimal_value) AS decimal_value
			FROM shots
			WHERE session_id = se.id AND kind = 'match' AND status = 'valid'
			ORDER BY shot_no LIMIT 1
		) sh ON TRUE
		WHERE se.event_id = $1::uuid AND se.stechen_no IS NOT NULL
		  AND se.starter_id IS NOT NULL AND se.status::text <> 'aborted'
		ORDER BY se.stechen_no`, eventID)
	if err != nil {
		return err
	}
	defer rows.Close()
	byStarter := map[string][]StechenShot{}
	for rows.Next() {
		var sid string
		var st StechenShot
		if err := rows.Scan(&sid, &st.No, &st.LaneNo, &st.Shot, &st.Missed, &st.Ring, &st.Decimal); err != nil {
			return err
		}
		byStarter[sid] = append(byStarter[sid], st)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range entries {
		entries[i].Stechen = byStarter[entries[i].StarterID]
	}
	return nil
}

// ── Stechschuss starten ──────────────────────────────────────────────────

// entryComplete: alle Wertungsschuesse abgegeben.
func entryComplete(e *RundenwettkampfEntry) bool {
	return e.MatchShotCount == 0 || e.ShotCount >= e.MatchShotCount
}

// findStechenPair: Paarung pairNo eines Paarungswettkampfs, die ein Stechen
// braucht.
func (s *Store) findStechenPair(ctx context.Context, eventID string, pairNo int) (*paarungPair, error) {
	comp, err := s.GetCompetition(ctx, eventID)
	if err != nil {
		return nil, err
	}
	if comp.Type != "runde" || comp.RundeModus != "paarung" {
		return nil, errors.New("Stechschüsse gibt es nur im Paarungswettkampf")
	}
	entries, err := s.ListRundenwettkampfResults(ctx, comp.ID)
	if err != nil {
		return nil, err
	}
	pr := computePaarung(entries, false)
	for i := range pr.Pairs {
		p := &pr.Pairs[i]
		if p.No != pairNo {
			continue
		}
		if p.Heim == nil || p.Gast == nil {
			return nil, fmt.Errorf("Paarung %d ist nicht vollständig", pairNo)
		}
		if !p.Stechen {
			return nil, fmt.Errorf("Paarung %d ist nicht unentschieden – kein Stechschuss nötig", pairNo)
		}
		if !entryComplete(p.Heim) || !entryComplete(p.Gast) {
			return nil, fmt.Errorf("Paarung %d: noch nicht alle Wertungsschüsse abgegeben", pairNo)
		}
		return p, nil
	}
	return nil, fmt.Errorf("Paarung %d nicht gefunden", pairNo)
}

// stechenRunning: laufender, noch nicht von beiden abgeschlossener Durchgang (0 = keiner).
func stechenRunning(p *paarungPair) int {
	maxNo := 0
	for _, e := range []*RundenwettkampfEntry{p.Heim, p.Gast} {
		for _, st := range e.Stechen {
			if st.No > maxNo {
				maxNo = st.No
			}
		}
	}
	if maxNo > p.StechenDone {
		return maxNo
	}
	return 0
}

// StartStechenPair: naechsten Stechschuss-Durchgang der Paarung pairNo auf
// den Staenden heimLane/gastLane starten. Die Staende muessen frei sein
// oder den jeweiligen Schuetzen noch belegt haben; noch laufende Sessions
// der beiden Schuetzen werden beendet. Liefert die Durchgangsnummer.
func (s *Store) StartStechenPair(ctx context.Context, eventID string, pairNo, heimLane, gastLane int) (int, error) {
	if heimLane <= 0 || gastLane <= 0 || heimLane == gastLane {
		return 0, errors.New("Für die Paarung zwei verschiedene Stände wählen")
	}
	pair, err := s.findStechenPair(ctx, eventID, pairNo)
	if err != nil {
		return 0, err
	}
	if r := stechenRunning(pair); r > 0 {
		return 0, fmt.Errorf("Stechschuss %d der Paarung %d ist noch nicht von beiden Schützen abgegeben", r, pair.No)
	}
	round := pair.StechenDone + 1

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	type side struct {
		entry  *RundenwettkampfEntry
		laneNo int
	}
	for _, sd := range []side{{pair.Heim, heimLane}, {pair.Gast, gastLane}} {
		e := sd.entry
		name := e.LastName + ", " + e.FirstName
		var laneID string
		var virtual, reserved bool
		err := tx.QueryRow(ctx, `
			SELECT l.id::text, l.virtual,
			       EXISTS(SELECT 1 FROM ps_lane_selfservice r WHERE r.lane_id = l.id)
			FROM lanes l WHERE l.lane_no = $1 AND l.active FOR UPDATE`, sd.laneNo).Scan(&laneID, &virtual, &reserved)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, fmt.Errorf("Stand %d gibt es nicht", sd.laneNo)
		}
		if err != nil {
			return 0, err
		}
		if virtual {
			return 0, fmt.Errorf("Stand %d ist ein virtueller Stand", sd.laneNo)
		}
		if reserved {
			return 0, fmt.Errorf("Stand %d ist für Selbstbedienung reserviert", sd.laneNo)
		}
		// fremde Belegung?
		var other string
		err = tx.QueryRow(ctx, `
			SELECT COALESCE(sh.last_name || ', ' || sh.first_name, 'anderer Schütze')
			FROM sessions se LEFT JOIN shooters sh ON sh.id = se.shooter_id
			WHERE se.lane_id = $1::uuid AND se.status IN ('assigned','sighting','match','paused')
			  AND NOT COALESCE(se.event_id = $2::uuid AND (se.starter_id = $3::uuid
			       OR (se.starter_id IS NULL AND se.shooter_id = $4::uuid)), FALSE)
			LIMIT 1`, laneID, eventID, e.StarterID, e.ShooterID).Scan(&other)
		if err == nil {
			return 0, fmt.Errorf("Stand %d ist belegt (%s) – zuerst freigeben", sd.laneNo, other)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return 0, err
		}
		// Wertungs-Session des Schuetzen (Disziplin, Bezug fuer das Gesamtergebnis)
		var parentID, disciplineID, shooterID string
		err = tx.QueryRow(ctx, `
			SELECT se.id::text, se.discipline_id::text, COALESCE(se.shooter_id::text, '')
			FROM sessions se
			WHERE se.event_id = $1::uuid AND se.stechen_no IS NULL AND se.status::text <> 'aborted'
			  AND (se.starter_id = $2::uuid OR (se.starter_id IS NULL AND se.shooter_id = $3::uuid))
			ORDER BY se.started_at DESC NULLS LAST LIMIT 1`, eventID, e.StarterID, e.ShooterID).Scan(
			&parentID, &disciplineID, &shooterID)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, fmt.Errorf("%s: kein Ergebnis im Wettkampf gefunden", name)
		}
		if err != nil {
			return 0, err
		}
		// noch laufende Sessions des Schuetzen beenden (sitzt noch am Stand)
		rows, err := tx.Query(ctx, `
			UPDATE sessions se SET status = 'finished', finished_at = now()
			WHERE se.event_id = $1::uuid AND se.status IN ('assigned','sighting','match','paused')
			  AND (se.starter_id = $2::uuid OR (se.starter_id IS NULL AND se.shooter_id = $3::uuid))
			RETURNING se.id::text`, eventID, e.StarterID, e.ShooterID)
		if err != nil {
			return 0, err
		}
		var finished []string
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				finished = append(finished, id)
			}
		}
		rows.Close()
		for _, id := range finished {
			sid := id
			if err := writeAudit(ctx, tx, auditEntry{Action: "session_finished", SessionID: &sid,
				Details: map[string]any{"status": "finished", "grund": "Stechen"}}); err != nil {
				return 0, err
			}
		}
		var calID string
		err = tx.QueryRow(ctx, `
			SELECT id::text FROM calibrations
			WHERE lane_id = $1::uuid AND valid_to IS NULL
			ORDER BY valid_from DESC LIMIT 1`, laneID).Scan(&calID)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, fmt.Errorf("Stand %d hat keine Kalibrierung", sd.laneNo)
		}
		if err != nil {
			return 0, err
		}
		var id string
		if err := tx.QueryRow(ctx, `
			INSERT INTO sessions (lane_id, calibration_id, discipline_id, shooter_id, starter_id, event_id,
			                      status, started_at, stechen_no, stechen_of)
			VALUES ($1::uuid, $2::uuid, $3::uuid, NULLIF($4,'')::uuid, $5::uuid, $6::uuid,
			        'match', now(), $7, $8::uuid)
			RETURNING id::text`,
			laneID, calID, disciplineID, shooterID, e.StarterID, eventID, round, parentID).Scan(&id); err != nil {
			return 0, err
		}
		if err := writeAudit(ctx, tx, auditEntry{
			Action: "session_started", SessionID: &id, LaneID: &laneID,
			Details: map[string]any{"stechen_no": round, "pair_no": pair.No, "lane_no": sd.laneNo},
		}); err != nil {
			return 0, err
		}
	}
	return round, tx.Commit(ctx)
}

// StartStechen: naechsten Stechschuss-Durchgang fuer die Paarung auf den
// beiden markierten Staenden starten (Schuetzen sitzen noch dort).
func (s *Store) StartStechen(ctx context.Context, laneNos []int) (int, error) {
	if len(laneNos) != 2 || laneNos[0] == laneNos[1] {
		return 0, errors.New("Für einen Stechschuss genau die zwei Stände einer Paarung markieren")
	}
	var starter, event [2]string
	for i, no := range laneNos {
		err := s.pool.QueryRow(ctx, `
			SELECT COALESCE(se.starter_id::text, (SELECT st.id::text FROM starters st
			           WHERE st.event_id = se.event_id AND st.shooter_id = se.shooter_id LIMIT 1), ''),
			       COALESCE(se.event_id::text,'')
			FROM sessions se JOIN lanes l ON l.id = se.lane_id
			WHERE l.lane_no = $1 AND se.status IN ('assigned','sighting','match','paused')
			ORDER BY se.started_at DESC NULLS LAST LIMIT 1`, no).Scan(&starter[i], &event[i])
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, fmt.Errorf("Stand %d ist nicht belegt – Paarung im Bereich „Stechen erforderlich“ mit Ständen wählen", no)
		}
		if err != nil {
			return 0, err
		}
		if event[i] == "" || starter[i] == "" {
			return 0, fmt.Errorf("Stand %d: Schütze gehört zu keinem Wettkampf", no)
		}
	}
	if event[0] != event[1] {
		return 0, errors.New("Die Schützen gehören zu verschiedenen Wettkämpfen")
	}
	entries, err := s.ListRundenwettkampfResults(ctx, event[0])
	if err != nil {
		return 0, err
	}
	for _, p := range computePaarung(entries, false).Pairs {
		if p.Heim == nil || p.Gast == nil {
			continue
		}
		switch {
		case p.Heim.StarterID == starter[0] && p.Gast.StarterID == starter[1]:
			return s.StartStechenPair(ctx, event[0], p.No, laneNos[0], laneNos[1])
		case p.Heim.StarterID == starter[1] && p.Gast.StarterID == starter[0]:
			return s.StartStechenPair(ctx, event[0], p.No, laneNos[1], laneNos[0])
		}
	}
	return 0, errors.New("Die beiden Schützen bilden keine Paarung")
}

// POST /api/lanes/stechen {lane_nos:[a,b]} oder
// {event_id, pair_no, heim_lane, gast_lane}
func (a *APIServer) startStechen(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		LaneNos  []int  `json:"lane_nos"`
		EventID  string `json:"event_id"`
		PairNo   int    `json:"pair_no"`
		HeimLane int    `json:"heim_lane"`
		GastLane int    `json:"gast_lane"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungueltiger Body")
	}
	var round int
	if body.EventID != "" {
		round, err = a.store.StartStechenPair(r.Context(), body.EventID, body.PairNo, body.HeimLane, body.GastLane)
	} else {
		round, err = a.store.StartStechen(r.Context(), body.LaneNos)
	}
	if err != nil {
		return nil, errBadRequest(err.Error())
	}
	return map[string]any{"ok": true, "stechen_no": round}, nil
}

// ── offene Stechen (Hinweis in der Standsteuerung) ───────────────────────

type openStechen struct {
	EventID   string `json:"event_id"`
	EventName string `json:"event_name"`
	PairNo    int    `json:"pair_no"`
	Heim      string `json:"heim"`
	Gast      string `json:"gast"`
	HeimLane  int    `json:"heim_lane"` // Stand, an dem der Schuetze gerade ist (0 = keiner)
	GastLane  int    `json:"gast_lane"`
	Done      int    `json:"done"`    // abgeschlossene Durchgaenge
	Running   int    `json:"running"` // laufender Durchgang (0 = keiner)
	NextRound int    `json:"next_round"`
	Decimal   bool   `json:"decimal"` // naechster Durchgang in Zehntel
}

// GET /api/stechen/offen: unentschiedene Paarungen geplanter/laufender
// Paarungswettkaempfe, deren Schuetzen beide alle Wertungsschuesse haben.
func (a *APIServer) listOpenStechen(w http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	rows, err := a.store.pool.Query(ctx, `
		SELECT id::text FROM events
		WHERE type = 'runde' AND runde_modus = 'paarung' AND status IN ('planned','running') AND active`)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	out := []openStechen{}
	for _, id := range ids {
		comp, err := a.store.GetCompetition(ctx, id)
		if err != nil {
			continue
		}
		entries, err := a.store.ListRundenwettkampfResults(ctx, id)
		if err != nil {
			return nil, err
		}
		lanes := a.store.activeLaneByStarter(ctx, id)
		pr := computePaarung(entries, false)
		for _, p := range pr.Pairs {
			if !p.Stechen || p.Heim == nil || p.Gast == nil {
				continue
			}
			if !entryComplete(p.Heim) || !entryComplete(p.Gast) {
				continue
			}
			o := openStechen{EventID: id, EventName: comp.Name, PairNo: p.No,
				Heim: p.Heim.LastName + ", " + p.Heim.FirstName, Gast: p.Gast.LastName + ", " + p.Gast.FirstName,
				HeimLane: lanes[p.Heim.StarterID], GastLane: lanes[p.Gast.StarterID],
				Done: p.StechenDone, NextRound: p.StechenDone + 1, Running: stechenRunning(&p)}
			o.Decimal = o.NextRound > stechenRingRounds
			out = append(out, o)
		}
	}
	// mehrere Stechen von hinten nach vorne (Paarung 5 vor Paarung 4)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].EventName != out[j].EventName {
			return out[i].EventName < out[j].EventName
		}
		return out[i].PairNo > out[j].PairNo
	})
	return out, nil
}

// activeLaneByStarter: Stand der aktiven Session je Starter eines Wettkampfs.
func (s *Store) activeLaneByStarter(ctx context.Context, eventID string) map[string]int {
	out := map[string]int{}
	rows, err := s.pool.Query(ctx, `
		SELECT st.id::text, l.lane_no
		FROM sessions se
		JOIN lanes l ON l.id = se.lane_id
		JOIN starters st ON st.event_id = se.event_id
		     AND (st.id = se.starter_id OR (se.starter_id IS NULL AND st.shooter_id = se.shooter_id))
		WHERE se.event_id = $1::uuid AND se.status IN ('assigned','sighting','match','paused')`, eventID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var sid string
		var no int
		if rows.Scan(&sid, &no) == nil {
			out[sid] = no
		}
	}
	return out
}
