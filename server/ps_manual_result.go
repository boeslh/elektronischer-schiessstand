// ============================================================================
// ps_manual_result.go – manuelle Ergebniserfassung im Preisschießen
// (Teilnehmer-Liste bzw. Teilnehmer-Details, server/web/preisschiessen.html).
//
// Freigabe je Preisschießen (Verwaltung -> Grunddaten, migrations/098):
// Papier- und/oder elektronische Scheiben, vorgeschlagene Erfassungsart und
// ob dabei eine neue Scheibe angelegt (gekauft) werden darf. Erfasst wird nur
// auf Scheiben im Status "Gekauft" (noch kein Schuss) - geschrieben wird über
// denselben Weg wie bei der Wertmaschine (RecordPreisschiessenResult).
// ============================================================================
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"

	"github.com/jackc/pgx/v5"
)

// psManualUnit: Angaben zu einer Kauf-Scheibe fuer die Freigabepruefung.
type psManualUnit struct {
	preisschiessenID string
	scoringMode      string
	sessionID        *string
	sessionStatus    string
	laneVirtual      bool
	shots            int
}

func (s *Store) loadPSManualUnit(ctx context.Context, kaufScheibeID string) (psManualUnit, error) {
	var u psManualUnit
	err := s.pool.QueryRow(ctx, `
		SELECT ks.preisschiessen_id, d.scoring_mode, ks.session_id::text,
		       COALESCE(se.status::text,''), COALESCE(l.virtual, false),
		       (SELECT COUNT(*) FROM shots sh WHERE sh.session_id = ks.session_id AND sh.status <> 'rejected')
		FROM ps_kauf_scheiben ks
		JOIN ps_kaeufe k   ON k.id = ks.kauf_id AND k.returned_at IS NULL
		JOIN ps_scheiben sc ON sc.id = ks.scheibe_id
		JOIN disciplines d ON d.id = sc.discipline_id
		LEFT JOIN sessions se ON se.id = ks.session_id
		LEFT JOIN lanes l ON l.id = se.lane_id
		WHERE ks.id = $1`, kaufScheibeID,
	).Scan(&u.preisschiessenID, &u.scoringMode, &u.sessionID, &u.sessionStatus, &u.laneVirtual, &u.shots)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, &httpError{code: 404, msg: "Scheibe nicht gefunden"}
	}
	return u, err
}

// checkPSManualUnit: darf auf diese Kauf-Scheibe manuell erfasst werden?
func checkPSManualUnit(ps Preisschiessen, u psManualUnit) error {
	if u.preisschiessenID != ps.ID {
		return errBadRequest("Scheibe gehört nicht zu diesem Preisschießen")
	}
	m := ps.ManualEntry
	if m == nil || !m.allows(u.scoringMode) {
		switch u.scoringMode {
		case "papier":
			return errForbidden("Manuelle Erfassung für Papierscheiben ist in diesem Preisschießen nicht freigegeben (Verwaltung → Grunddaten).")
		case "elektronisch":
			return errForbidden("Manuelle Erfassung für elektronische Scheiben ist in diesem Preisschießen nicht freigegeben (Verwaltung → Grunddaten).")
		}
		return errBadRequest("Für diese Scheibe ist keine manuelle Erfassung möglich")
	}
	if u.shots > 0 || u.sessionStatus == "aborted" {
		return errBadRequest("Die Scheibe ist bereits beschossen – erfasst werden kann nur auf Scheiben im Status „Gekauft“.")
	}
	if u.sessionID != nil && u.sessionStatus == "active" && !u.laneVirtual {
		return errBadRequest("Die Scheibe ist gerade einem Stand zugewiesen – erst dort freigeben.")
	}
	return nil
}

type psManualResultBody struct {
	manualResultBody
	// nur POST .../teilnehmer/{tid}/manual-result: neue Scheibe anlegen
	ScheibeID      string `json:"scheibe_id"`
	PhysicalSerial string `json:"physical_serial"`
}

func psManualActor(a *APIServer, w http.ResponseWriter, r *http.Request) string {
	if role, ok, err := a.resolveRole(w, r); err == nil && ok && role.RoleKey != "" {
		return role.RoleKey
	}
	return "office"
}

// POST /api/preisschiessen/{id}/scheiben-einheiten/{unit}/manual-result
func (a *APIServer) manualResultScheibeEinheit(w http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	unitID := r.PathValue("unit")
	body, err := decodeBody[manualResultBody](r)
	if err != nil {
		return nil, errBadRequest("ungueltiger Body: " + err.Error())
	}
	if err := body.validate(); err != nil {
		return nil, err
	}
	ps, err := a.store.GetPreisschiessen(ctx, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	u, err := a.store.loadPSManualUnit(ctx, unitID)
	if err != nil {
		return nil, err
	}
	if err := checkPSManualUnit(ps, u); err != nil {
		return nil, err
	}
	sessionID, err := a.store.RecordPreisschiessenResult(ctx, unitID, body.Granularity,
		body.Shots, "manual", psManualActor(a, w, r), false)
	if err != nil {
		return nil, err
	}
	return map[string]string{"session_id": sessionID, "kauf_scheibe_id": unitID}, nil
}

// POST /api/preisschiessen/{id}/teilnehmer/{tid}/manual-result
// Neue Scheibe anlegen (zum normalen Preis, mit allen Kauf-Pruefungen wie an
// der Kasse) und das Ergebnis darauf erfassen - nur wenn im Preisschießen
// erlaubt (manual_neue_scheibe).
func (a *APIServer) manualResultNeueScheibe(w http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	teilnehmerID := r.PathValue("tid")
	body, err := decodeBody[psManualResultBody](r)
	if err != nil {
		return nil, errBadRequest("ungueltiger Body: " + err.Error())
	}
	if err := body.validate(); err != nil {
		return nil, err
	}
	if body.ScheibeID == "" {
		return nil, errBadRequest("scheibe_id erforderlich")
	}
	ps, err := a.store.GetPreisschiessen(ctx, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	if ps.ManualEntry == nil || !ps.ManualEntry.NeueScheibe {
		return nil, errForbidden("Neue Scheiben dürfen bei der Erfassung in diesem Preisschießen nicht angelegt werden – nur gekaufte Scheiben.")
	}
	var scoringMode, tnPS string
	if err := a.store.pool.QueryRow(ctx, `
		SELECT d.scoring_mode, sc.preisschiessen_id FROM ps_scheiben sc
		JOIN disciplines d ON d.id = sc.discipline_id WHERE sc.id=$1`, body.ScheibeID,
	).Scan(&scoringMode, &tnPS); err != nil {
		return nil, errBadRequest("Scheibe nicht gefunden")
	}
	if tnPS != ps.ID {
		return nil, errBadRequest("Scheibe gehört nicht zu diesem Preisschießen")
	}
	if !ps.ManualEntry.allows(scoringMode) {
		return nil, errForbidden("Für diese Scheibenart ist die manuelle Erfassung nicht freigegeben.")
	}

	kaufID, err := a.store.buyForManualEntry(ctx, teilnehmerID, ps.ID, CartItem{
		Typ: "scheibe", ScheibeID: body.ScheibeID, PhysicalSerial: body.PhysicalSerial})
	if err != nil {
		return nil, err
	}
	var unitID string
	if err := a.store.pool.QueryRow(ctx,
		`SELECT id FROM ps_kauf_scheiben WHERE kauf_id=$1 ORDER BY serial_no LIMIT 1`, kaufID,
	).Scan(&unitID); err != nil {
		return nil, err
	}
	sessionID, err := a.store.RecordPreisschiessenResult(ctx, unitID, body.Granularity,
		body.Shots, "manual", psManualActor(a, w, r), false)
	if err != nil {
		// Kauf wieder zurueckgeben - sonst bliebe eine bezahlte, leere Scheibe
		if rerr := a.store.Ruckgabe(ctx, kaufID); rerr != nil {
			log.Printf("manuelle Erfassung: Rückgabe von Kauf %s fehlgeschlagen: %v", kaufID, rerr)
		}
		return nil, err
	}
	return map[string]string{"session_id": sessionID, "kauf_scheibe_id": unitID, "kauf_id": kaufID}, nil
}

// buyForManualEntry kauft eine einzelne Scheibe wie an der Kasse (ohne
// Barzahlung): Preis wird vom Guthaben abgebucht, das erlaubte Minus gilt.
func (s *Store) buyForManualEntry(ctx context.Context, teilnehmerID, preisschiessenID string, item CartItem) (string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	var tnPS string
	var maxNegative float64
	if err := tx.QueryRow(ctx, `
		SELECT t.preisschiessen_id, p.max_negative_guthaben
		FROM ps_teilnehmer t JOIN preisschiessen p ON p.id = t.preisschiessen_id
		WHERE t.id = $1`, teilnehmerID,
	).Scan(&tnPS, &maxNegative); err != nil {
		return "", &httpError{code: 404, msg: "Teilnehmer nicht gefunden"}
	}
	if tnPS != preisschiessenID {
		return "", errBadRequest("Teilnehmer gehört nicht zu diesem Preisschießen")
	}
	kaufIDs, _, err := s.purchaseItems(ctx, tx, teilnehmerID, preisschiessenID, []CartItem{item})
	if err != nil {
		return "", err
	}
	if len(kaufIDs) != 1 {
		return "", fmt.Errorf("Kauf fehlgeschlagen")
	}
	var guthaben float64
	if err := tx.QueryRow(ctx,
		`SELECT COALESCE(guthaben,0) FROM v_ps_guthaben WHERE teilnehmer_id=$1`, teilnehmerID,
	).Scan(&guthaben); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if guthaben < -maxNegative {
		return "", &httpError{code: 400, msg: fmt.Sprintf(
			"Guthaben reicht für die neue Scheibe nicht aus (max. %.2f € Minus erlaubt) – erst an der Kasse aufladen.", maxNegative)}
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return kaufIDs[0], nil
}
