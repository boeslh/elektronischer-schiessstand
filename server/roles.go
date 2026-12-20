// ============================================================================
// roles.go – rollenbasierte Benutzer-/Rechteverwaltung.
//
// Kein individuelles Login: 4 feste Rollen (admin/developer/anwender/revisor)
// mit je einem optionalen gemeinsamen Passwort. Ohne Cookie ist man
// automatisch "anwender" (sofern dafür kein Passwort gesetzt ist). Ein
// Rollenwechsel verlangt das Passwort der Zielrolle, falls eines gesetzt ist.
//
// Rechte werden serverseitig durchgesetzt: serveHTMLGated prüft pro Seite
// die Kachel-Zugehörigkeit (ui_role_tiles), requireCorrection prüft das
// Revisor-Sonderrecht "Ergebnisse korrigieren" (Annullieren, Trefferwert-
// Korrektur, Session-Neuberechnung übernehmen). "benutzerverwaltung" ist
// bewusst nicht Teil der Kachel-Matrix, sondern hart auf role_key='admin'
// verdrahtet (requireAdmin), siehe migrations/016_ui_roles.sql.
// ============================================================================
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

const roleCookieName = "ss_role"

var ErrWrongPassword = errors.New("falsches Passwort")
var ErrUnknownRole = errors.New("unbekannte Rolle")

var knownTileKeys = []string{
	"lanes", "stammdaten", "disciplines", "wettkampf", "standaktion",
	"ergebnisse", "simulator", "auswertung", "settings", "archiv",
	"preisschiessen", "anzeigen", "spiele", "protokoll",
}

func isKnownTile(t string) bool { return containsStr(knownTileKeys, t) }

func containsStr(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// ----------------------------------------------------------------------------
// Store: Rollen, Kacheln, Sessions
// ----------------------------------------------------------------------------

type RoleInfo struct {
	RoleKey                 string   `json:"role_key"`
	DisplayName             string   `json:"display_name"`
	Tiles                   []string `json:"tiles"`
	CanCorrectResults       bool     `json:"can_correct_results"`
	CanManagePreisschiessen bool     `json:"can_manage_preisschiessen"`
	// NewSession: diese Anfrage hat eine neue (automatische Anwender-)
	// Sitzung angelegt - role.js bietet dann die zuletzt benutzte Rolle zur
	// Anmeldung an (Passwort bzw. andere Rolle waehlen).
	NewSession bool `json:"new_session,omitempty"`
}

type RoleAdmin struct {
	RoleKey                 string   `json:"role_key"`
	DisplayName             string   `json:"display_name"`
	HasPassword             bool     `json:"has_password"`
	CanCorrectResults       bool     `json:"can_correct_results"`
	CanManagePreisschiessen bool     `json:"can_manage_preisschiessen"`
	Tiles                   []string `json:"tiles"`
	SortOrder               int      `json:"-"`
}

func (s *Store) roleTiles(ctx context.Context, roleKey string) ([]string, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT tile_key FROM ui_role_tiles WHERE role_key=$1 ORDER BY tile_key`, roleKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	// Bewusst als leeres statt nil-Slice initialisiert: eine Rolle ganz ohne
	// Kacheln (z.B. eine frisch angelegte, noch unkonfigurierte Rolle) muss
	// als JSON "[]" ankommen, nicht "null" - sonst wirft r.tiles.indexOf(...)
	// im Frontend (role.js/benutzerverwaltung.html).
	tiles := []string{}
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		tiles = append(tiles, t)
	}
	return tiles, rows.Err()
}

func (s *Store) RoleInfo(ctx context.Context, roleKey string) (RoleInfo, error) {
	var displayName string
	var canCorrect, canManagePreisschiessen bool
	if err := s.pool.QueryRow(ctx,
		`SELECT display_name, can_correct_results, can_manage_preisschiessen FROM ui_roles WHERE role_key=$1`,
		roleKey).Scan(&displayName, &canCorrect, &canManagePreisschiessen); err != nil {
		return RoleInfo{}, err
	}
	tiles, err := s.roleTiles(ctx, roleKey)
	if err != nil {
		return RoleInfo{}, err
	}
	return RoleInfo{
		RoleKey: roleKey, DisplayName: displayName, Tiles: tiles,
		CanCorrectResults: canCorrect, CanManagePreisschiessen: canManagePreisschiessen,
	}, nil
}

func (s *Store) ListRoles(ctx context.Context) ([]RoleAdmin, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT role_key, display_name, password_hash IS NOT NULL,
		       can_correct_results, can_manage_preisschiessen, sort_order
		FROM ui_roles ORDER BY sort_order`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RoleAdmin
	for rows.Next() {
		var ra RoleAdmin
		if err := rows.Scan(&ra.RoleKey, &ra.DisplayName, &ra.HasPassword,
			&ra.CanCorrectResults, &ra.CanManagePreisschiessen, &ra.SortOrder); err != nil {
			return nil, err
		}
		out = append(out, ra)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		tiles, err := s.roleTiles(ctx, out[i].RoleKey)
		if err != nil {
			return nil, err
		}
		out[i].Tiles = tiles
	}
	return out, nil
}

func (s *Store) SetRoleTiles(ctx context.Context, roleKey string, tiles []string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM ui_role_tiles WHERE role_key=$1`, roleKey); err != nil {
		return err
	}
	for _, t := range tiles {
		if _, err := tx.Exec(ctx,
			`INSERT INTO ui_role_tiles (role_key, tile_key) VALUES ($1,$2)`, roleKey, t); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) SetRolePassword(ctx context.Context, roleKey, password string) error {
	var hash *string
	if password != "" {
		h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		hs := string(h)
		hash = &hs
	}
	ct, err := s.pool.Exec(ctx, `UPDATE ui_roles SET password_hash=$2 WHERE role_key=$1`, roleKey, hash)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrUnknownRole
	}
	return nil
}

func (s *Store) SetRoleCorrectionRight(ctx context.Context, roleKey string, can bool) error {
	ct, err := s.pool.Exec(ctx,
		`UPDATE ui_roles SET can_correct_results=$2 WHERE role_key=$1`, roleKey, can)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrUnknownRole
	}
	return nil
}

func (s *Store) SetRoleManagePreisschiessenRight(ctx context.Context, roleKey string, can bool) error {
	ct, err := s.pool.Exec(ctx,
		`UPDATE ui_roles SET can_manage_preisschiessen=$2 WHERE role_key=$1`, roleKey, can)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrUnknownRole
	}
	return nil
}

// protectedRoleKeys sind die 4 fest eingebauten Rollen (siehe
// migrations/016_ui_roles.sql) - "admin" und "anwender" sind zusaetzlich
// hart im Code verdrahtet (requireAdmin bzw. ResolveOrCreateSession-Fallback),
// "developer"/"revisor" bewusst mitgeschuetzt, da "zusaetzliche Rollen
// loeschen" sich nur auf selbst angelegte Rollen bezieht.
var protectedRoleKeys = map[string]bool{
	"admin": true, "developer": true, "anwender": true, "revisor": true,
}

// slugifyRoleKey erzeugt aus einem Anzeigenamen einen technischen role_key
// (Kleinbuchstaben, Umlaute transliteriert, alles andere durch "_" ersetzt).
func slugifyRoleKey(displayName string) string {
	replacer := strings.NewReplacer(
		"ä", "ae", "ö", "oe", "ü", "ue", "Ä", "Ae", "Ö", "Oe", "Ü", "Ue", "ß", "ss")
	s := strings.ToLower(replacer.Replace(displayName))
	var b strings.Builder
	lastUnderscore := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastUnderscore = false
		} else if !lastUnderscore {
			b.WriteByte('_')
			lastUnderscore = true
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		out = "rolle"
	}
	return out
}

// CreateRole legt eine neue, zusaetzliche Rolle an (ohne Passwort, ohne
// Kacheln, ohne Sonderrechte - alles ueber die bestehenden Setter danach
// konfigurierbar, genau wie bei den 4 fest eingebauten Rollen). Der
// role_key wird aus dem Anzeigenamen abgeleitet, bei Kollision mit einer
// Zahl eindeutig gemacht.
func (s *Store) CreateRole(ctx context.Context, displayName string) (RoleAdmin, error) {
	base := slugifyRoleKey(displayName)
	roleKey := base
	for i := 2; ; i++ {
		var exists bool
		if err := s.pool.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM ui_roles WHERE role_key=$1)`, roleKey,
		).Scan(&exists); err != nil {
			return RoleAdmin{}, err
		}
		if !exists {
			break
		}
		roleKey = fmt.Sprintf("%s_%d", base, i)
	}
	var sortOrder int
	if err := s.pool.QueryRow(ctx,
		`SELECT COALESCE(MAX(sort_order),0)+1 FROM ui_roles`,
	).Scan(&sortOrder); err != nil {
		return RoleAdmin{}, err
	}
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO ui_roles (role_key, display_name, sort_order) VALUES ($1,$2,$3)`,
		roleKey, displayName, sortOrder); err != nil {
		return RoleAdmin{}, err
	}
	return RoleAdmin{RoleKey: roleKey, DisplayName: displayName, SortOrder: sortOrder, Tiles: []string{}}, nil
}

// DeleteRole entfernt eine selbst angelegte Rolle (nicht eine der 4 fest
// eingebauten, siehe protectedRoleKeys) - ui_role_tiles/ui_role_sessions
// werden per ON DELETE CASCADE mit entfernt, wer gerade in dieser Rolle
// eingeloggt ist, faellt beim naechsten Aufruf automatisch auf den
// Anwender-Fallback zurueck (siehe ResolveOrCreateSession).
func (s *Store) DeleteRole(ctx context.Context, roleKey string) error {
	if protectedRoleKeys[roleKey] {
		return errBadRequest("diese Rolle ist fest eingebaut und kann nicht gelöscht werden")
	}
	ct, err := s.pool.Exec(ctx, `DELETE FROM ui_roles WHERE role_key=$1`, roleKey)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrUnknownRole
	}
	return nil
}

// PublicRoleInfo ist die oeffentliche (unauthentifizierte) Rollenliste fuers
// Rollenwechsel-Widget (role.js) - bewusst nur role_key/display_name, keine
// Rechte/Passwort-Status.
type PublicRoleInfo struct {
	RoleKey     string `json:"role_key"`
	DisplayName string `json:"display_name"`
	HasPassword bool   `json:"has_password"` // Anmeldedialog: Passwortfeld nur wenn noetig
}

func (s *Store) PublicRoleList(ctx context.Context) ([]PublicRoleInfo, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT role_key, display_name, password_hash IS NOT NULL FROM ui_roles ORDER BY sort_order`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PublicRoleInfo
	for rows.Next() {
		var p PublicRoleInfo
		if err := rows.Scan(&p.RoleKey, &p.DisplayName, &p.HasPassword); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) createSession(ctx context.Context, roleKey string) (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token := hex.EncodeToString(buf)
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO ui_role_sessions (token, role_key, browser_session) VALUES ($1,$2,true)`, token, roleKey); err != nil {
		return "", err
	}
	return token, nil
}

// roleSessionIdleTimeout: Sitzungen von Rollen MIT Passwort enden nach so
// langer Untaetigkeit (kein Seitenaufruf/keine API-Anfrage) - zusaetzlich zum
// Browser-Sitzungs-Cookie, da manche Browser Sitzungs-Cookies beim Neustart
// wiederherstellen. Rollen ohne Passwort (z.B. Anwender) laufen nicht ab.
const roleSessionIdleTimeout = "1 hour"

// ResolveOrCreateSession liest den Cookie-Token. Ohne (gültigen) Token wird
// automatisch eine Anwender-Session angelegt, SOFERN für 'anwender' kein
// Passwort gesetzt ist - newToken ist dann != "" (Aufrufer muss den Cookie
// setzen). ok=false bedeutet: Login noetig (Anwender-Passwort gesetzt, aber
// kein/kein gültiger Cookie vorhanden).
func (s *Store) ResolveOrCreateSession(ctx context.Context, token string) (roleKey, newToken string, ok bool, err error) {
	if token != "" {
		var rk string
		var abgelaufen bool
		scanErr := s.pool.QueryRow(ctx, `
			SELECT s.role_key,
			       r.password_hash IS NOT NULL
			       AND (NOT s.browser_session OR s.last_seen_at < now() - $2::interval)
			FROM ui_role_sessions s JOIN ui_roles r ON r.role_key = s.role_key
			WHERE s.token=$1`, token, roleSessionIdleTimeout).Scan(&rk, &abgelaufen)
		if scanErr == nil && abgelaufen {
			// Rolle mit Passwort: altes Jahres-Cookie bzw. zu lange untaetig -
			// Sitzung verwerfen, neu anmelden (siehe Kommentar roleSessionIdleTimeout).
			_, _ = s.pool.Exec(ctx, `DELETE FROM ui_role_sessions WHERE token=$1`, token)
			scanErr = pgx.ErrNoRows
		}
		if scanErr == nil {
			_, _ = s.pool.Exec(ctx,
				`UPDATE ui_role_sessions SET last_seen_at=now() WHERE token=$1`, token)
			return rk, "", true, nil
		}
		if !errors.Is(scanErr, pgx.ErrNoRows) {
			return "", "", false, scanErr
		}
	}

	var anwenderHasPassword bool
	if err := s.pool.QueryRow(ctx,
		`SELECT password_hash IS NOT NULL FROM ui_roles WHERE role_key='anwender'`,
	).Scan(&anwenderHasPassword); err != nil {
		return "", "", false, err
	}
	if anwenderHasPassword {
		return "", "", false, nil
	}
	newTok, err := s.createSession(ctx, "anwender")
	if err != nil {
		return "", "", false, err
	}
	return "anwender", newTok, true, nil
}

// SwitchRole prueft das Passwort der Zielrolle (kein Passwort gesetzt = immer
// erlaubt) und legt bei Erfolg eine neue Session an.
func (s *Store) SwitchRole(ctx context.Context, targetRoleKey, password string) (string, error) {
	var hash *string
	if err := s.pool.QueryRow(ctx,
		`SELECT password_hash FROM ui_roles WHERE role_key=$1`, targetRoleKey,
	).Scan(&hash); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrUnknownRole
		}
		return "", err
	}
	if hash != nil {
		if err := bcrypt.CompareHashAndPassword([]byte(*hash), []byte(password)); err != nil {
			return "", ErrWrongPassword
		}
	}
	token, err := s.createSession(ctx, targetRoleKey)
	if err != nil {
		return "", err
	}
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO audit_log (action, actor, details, ip)
		 VALUES ('role_switched', $1, jsonb_build_object('role',$1::text), $2)`,
		targetRoleKey, auditIP(ctx)); err != nil {
		log.Printf("audit_log role_switched: %v", err)
	}
	return token, nil
}

// CorrectShotValue: Revisor-Korrektur eines Trefferwerts (x/y manuell neu
// gesetzt, Ring/Zehntel/Innenzehner/Teiler ueber denselben Scorer wie beim
// Simulator neu berechnet). Schreibt in die corrected_*-Spalten - die
// Originalmessung (x_mm/y_mm/ring/...) bleibt unveraendert erhalten, alle
// Auswertungen verwenden ab jetzt automatisch den korrigierten Wert (siehe
// v_scoring_shots). Analog zu AnnulShot mit Audit-Log.
func (s *Store) CorrectShotValue(ctx context.Context, sessionID string, shotNo int,
	xmm, ymm float64, actor string) (map[string]any, error) {

	var kind string
	// Original kann ohne Lage/Ring sein (manuell bzw. per Wertmaschine
	// erfasst, Teilnahme-Scheibe) - daher NULL-faehig
	var oldX, oldY, oldDecimal *float64
	var oldRing *int
	var prevCX, prevCY, prevCDecimal *float64
	var prevCRing *int
	if err := s.pool.QueryRow(ctx,
		`SELECT kind::text, x_mm, y_mm, ring, decimal_value,
		        corrected_x_mm, corrected_y_mm, corrected_ring, corrected_decimal_value
		 FROM shots WHERE session_id=$1 AND shot_no=$2`, sessionID, shotNo,
	).Scan(&kind, &oldX, &oldY, &oldRing, &oldDecimal,
		&prevCX, &prevCY, &prevCRing, &prevCDecimal); err != nil {
		return nil, fmt.Errorf("Schuss %d: %w", shotNo, err)
	}
	// Vorheriger EFFEKTIVER Wert fuers Audit-Log (bereits korrigiert, falls vorhanden).
	effX, effY, effDecimal, effRing := oldX, oldY, oldDecimal, oldRing
	if prevCRing != nil {
		effX, effY, effDecimal, effRing = prevCX, prevCY, prevCDecimal, prevCRing
	}

	targetID, sightingTargetID, _, _, err := s.SessionTargets(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	useTargetID := targetID
	if kind == "sighting" && sightingTargetID != "" {
		useTargetID = sightingTargetID
	}
	target, err := s.LoadSessionTargetDef(ctx, sessionID, useTargetID)
	if err != nil {
		return nil, err
	}
	res := NewScorer(target).Score(xmm, ymm)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	summeAlt := sessionErgebnis(ctx, tx, sessionID)
	var shotID string
	if err := tx.QueryRow(ctx, `
		UPDATE shots SET corrected_x_mm=$3, corrected_y_mm=$4, corrected_ring=$5,
		  corrected_decimal_value=$6, corrected_is_inner_ten=$7, corrected_center_distance=$8,
		  corrected_at=now(), corrected_by=$9
		WHERE session_id=$1 AND shot_no=$2 RETURNING id`,
		sessionID, shotNo, xmm, ymm, res.Ring, res.Decimal, res.InnerTen, res.CenterDistance, actor,
	).Scan(&shotID); err != nil {
		return nil, fmt.Errorf("Schuss %d: %w", shotNo, err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO audit_log (action, session_id, shot_id, actor, details, ip)
		VALUES ('shot_value_corrected', $1::uuid, $2::uuid, $3, jsonb_build_object(
			'old_x_mm',$4::float8,'old_y_mm',$5::float8,'old_ring',$6::int,'old_decimal',$7::float8,
			'new_x_mm',$8::float8,'new_y_mm',$9::float8,'new_ring',$10::int,'new_decimal',$11::float8,
			'shot_no',$12::int, 'summe_alt',$14::jsonb, 'summe_neu',$15::jsonb), $13)`,
		sessionID, shotID, actor, effX, effY, effRing, effDecimal,
		xmm, ymm, res.Ring, res.Decimal, shotNo, auditIP(ctx),
		summeAlt, sessionErgebnis(ctx, tx, sessionID),
	); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return map[string]any{
		"shot_no": shotNo, "x_mm": oldX, "y_mm": oldY, "ring": oldRing, "decimal": oldDecimal,
		"corrected_x_mm": xmm, "corrected_y_mm": ymm, "corrected_ring": res.Ring,
		"corrected_decimal": res.Decimal, "corrected_inner_ten": res.InnerTen,
		"corrected_center_distance": res.CenterDistance,
	}, nil
}

// RevertShotCorrection: entfernt eine Korrektur wieder, der Originalwert
// (x_mm/y_mm/ring/...) greift danach wieder ueberall.
func (s *Store) RevertShotCorrection(ctx context.Context, sessionID string, shotNo int, actor string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var shotID, kind, status string
	var hadCorrection bool
	var kRing, oRing *int
	var kDec, oDec *float64
	if err := tx.QueryRow(ctx,
		`SELECT id, corrected_ring IS NOT NULL, kind::text, status::text,
		        corrected_ring, corrected_decimal_value::float8, ring, decimal_value::float8
		 FROM shots WHERE session_id=$1 AND shot_no=$2`,
		sessionID, shotNo,
	).Scan(&shotID, &hadCorrection, &kind, &status, &kRing, &kDec, &oRing, &oDec); err != nil {
		return fmt.Errorf("Schuss %d: %w", shotNo, err)
	}
	if !hadCorrection {
		return nil
	}
	summeAlt := sessionErgebnis(ctx, tx, sessionID)

	if _, err := tx.Exec(ctx, `
		UPDATE shots SET corrected_x_mm=NULL, corrected_y_mm=NULL, corrected_ring=NULL,
		  corrected_decimal_value=NULL, corrected_is_inner_ten=NULL, corrected_center_distance=NULL,
		  corrected_at=NULL, corrected_by=NULL
		WHERE id=$1`, shotID); err != nil {
		return err
	}
	if err := writeAudit(ctx, tx, auditEntry{Action: "shot_correction_reverted", SessionID: &sessionID,
		ShotID: &shotID, Actor: actor, Details: map[string]any{"shot_no": shotNo,
			"alt": schussMap(kind, status, kRing, kDec, true), "neu": schussMap(kind, status, oRing, oDec, false),
			"summe_alt": summeAlt, "summe_neu": sessionErgebnis(ctx, tx, sessionID)}}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ApplySessionRecalibration: wendet dieselbe Neuberechnung wie simulateSession
// (aus den gespeicherten air_ns-Rohdaten) auf die Session an und schreibt die
// Ergebnisse als Korrektur (corrected_*-Spalten) zurueck - die Original-
// messung bleibt erhalten. Betrifft NUR die gespeicherten Ergebnisse dieser
// Session, nicht die laufende Stand-Kalibrierung/ESP32.
func (s *Store) ApplySessionRecalibration(ctx context.Context, sessionID string,
	params SimParams, actor string) (int, error) {

	targetID, sightingTargetID, _, _, err := s.SessionTargets(ctx, sessionID)
	if err != nil {
		return 0, err
	}
	matchTarget, err := s.LoadSessionTargetDef(ctx, sessionID, targetID)
	if err != nil {
		return 0, err
	}
	scorerMatch := NewScorer(matchTarget)
	scorerSighting := scorerMatch
	if sightingTargetID != "" {
		sightingTarget, err := s.LoadSessionTargetDef(ctx, sessionID, sightingTargetID)
		if err != nil {
			return 0, err
		}
		scorerSighting = NewScorer(sightingTarget)
	}

	shots, err := s.SessionShotsRaw(ctx, sessionID)
	if err != nil {
		return 0, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	// Vorher-Werte (effektiv, ggf. bereits korrigiert) fuers Protokoll
	type altWert struct {
		ring *int
		dec  *float64
	}
	alt := map[int]altWert{}
	if rows, err := tx.Query(ctx, `
		SELECT shot_no, COALESCE(corrected_ring, ring), COALESCE(corrected_decimal_value, decimal_value)::float8
		FROM shots WHERE session_id=$1`, sessionID); err == nil {
		for rows.Next() {
			var no int
			var w altWert
			if rows.Scan(&no, &w.ring, &w.dec) == nil {
				alt[no] = w
			}
		}
		rows.Close()
	}
	summeAlt := sessionErgebnis(ctx, tx, sessionID)
	aenderungen := []map[string]any{}

	updated := 0
	for _, sh := range shots {
		if !sh.HasRaw {
			continue
		}
		sim := SolveSimShot(sh, params)
		if !sim.PosValid {
			continue
		}
		xmm := float64(sim.XUm) / 1000.0
		ymm := float64(sim.YUm) / 1000.0
		sc := scorerMatch
		if sh.Kind == "sighting" {
			sc = scorerSighting
		}
		res := sc.Score(xmm, ymm)
		if _, err := tx.Exec(ctx, `
			UPDATE shots SET corrected_x_mm=$3, corrected_y_mm=$4, corrected_ring=$5,
			  corrected_decimal_value=$6, corrected_is_inner_ten=$7, corrected_center_distance=$8,
			  corrected_at=now(), corrected_by=$9
			WHERE session_id=$1 AND shot_no=$2`,
			sessionID, sh.ShotNo, xmm, ymm, res.Ring, res.Decimal, res.InnerTen, res.CenterDistance, actor,
		); err != nil {
			return 0, fmt.Errorf("Schuss %d: %w", sh.ShotNo, err)
		}
		updated++
		a := alt[sh.ShotNo]
		neuDec := math.Round(res.Decimal*10) / 10
		if a.ring == nil || *a.ring != res.Ring || a.dec == nil || math.Abs(*a.dec-neuDec) >= 0.05 {
			ae := map[string]any{"nr": sh.ShotNo, "art": sh.Kind, "neu_ring": res.Ring, "neu_zehntel": neuDec}
			if a.ring != nil {
				ae["alt_ring"] = *a.ring
			}
			if a.dec != nil {
				ae["alt_zehntel"] = math.Round(*a.dec*10) / 10
			}
			aenderungen = append(aenderungen, ae)
		}
	}

	if updated > 0 {
		paramsJSON, _ := json.Marshal(params)
		if err := writeAudit(ctx, tx, auditEntry{Action: "session_recalibrated", SessionID: &sessionID,
			Actor: actor, Details: map[string]any{"params": json.RawMessage(paramsJSON),
				"updated_count": updated, "aenderungen": aenderungen,
				"summe_alt": summeAlt, "summe_neu": sessionErgebnis(ctx, tx, sessionID)}}); err != nil {
			return 0, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return updated, nil
}

// ----------------------------------------------------------------------------
// HTTP-Ebene: Rollenaufloesung + Zugriffsprüfungen
// ----------------------------------------------------------------------------

// resolveRole liest/erzeugt den Rollen-Cookie und liefert die aktuelle Rolle.
// ok=false bedeutet: Login noetig (kein Zugriff moeglich, bis eine gueltige
// Rolle per /api/role/switch gesetzt wird).
func (a *APIServer) resolveRole(w http.ResponseWriter, r *http.Request) (RoleInfo, bool, error) {
	token := ""
	if c, err := r.Cookie(roleCookieName); err == nil {
		token = c.Value
	}
	roleKey, newToken, ok, err := a.store.ResolveOrCreateSession(r.Context(), token)
	if err != nil {
		return RoleInfo{}, false, err
	}
	if !ok {
		return RoleInfo{}, false, nil
	}
	if newToken != "" {
		http.SetCookie(w, &http.Cookie{
			Name: roleCookieName, Value: newToken, Path: "/",
			HttpOnly: true, SameSite: http.SameSiteLaxMode, // Browser-Sitzungs-Cookie (kein MaxAge)
		})
	}
	info, err := a.store.RoleInfo(r.Context(), roleKey)
	if err != nil {
		return RoleInfo{}, false, err
	}
	info.NewSession = newToken != ""
	return info, true, nil
}

func (a *APIServer) requireTile(w http.ResponseWriter, r *http.Request, tileKey string) (RoleInfo, error) {
	role, ok, err := a.resolveRole(w, r)
	if err != nil {
		return RoleInfo{}, err
	}
	if !ok || !containsStr(role.Tiles, tileKey) {
		return RoleInfo{}, errForbidden("Diese Seite ist fuer deine aktuelle Rolle nicht freigegeben.")
	}
	return role, nil
}

func (a *APIServer) requireCorrection(w http.ResponseWriter, r *http.Request) (RoleInfo, error) {
	role, ok, err := a.resolveRole(w, r)
	if err != nil {
		return RoleInfo{}, err
	}
	if !ok || !role.CanCorrectResults {
		return RoleInfo{}, errForbidden("Keine Berechtigung fuer Ergebniskorrekturen.")
	}
	return role, nil
}

// requireManagePreisschiessen prueft das Sonderrecht zum Anlegen/Bearbeiten/
// Loeschen von Preisschiessen (inkl. Scheiben/Sets) - unabhaengig von der
// "preisschiessen"-Kachel, die nur Anmeldung/Kasse/Uebersicht freischaltet.
func (a *APIServer) requireManagePreisschiessen(w http.ResponseWriter, r *http.Request) (RoleInfo, error) {
	role, ok, err := a.resolveRole(w, r)
	if err != nil {
		return RoleInfo{}, err
	}
	if !ok || !role.CanManagePreisschiessen {
		return RoleInfo{}, errForbidden("Keine Berechtigung, Preisschiessen zu bearbeiten oder zu loeschen.")
	}
	return role, nil
}

func (a *APIServer) requireAdmin(w http.ResponseWriter, r *http.Request) (RoleInfo, error) {
	role, ok, err := a.resolveRole(w, r)
	if err != nil {
		return RoleInfo{}, err
	}
	if !ok || role.RoleKey != "admin" {
		return RoleInfo{}, errForbidden("Nur fuer Admin.")
	}
	return role, nil
}

// serveHTMLGated wie serveHTML, liefert bei fehlendem Kachel-Recht eine
// minimale Hinweisseite statt des eigentlichen Inhalts.
func (a *APIServer) serveHTMLGated(fsys fs.FS, name, tileKey string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, err := a.requireTile(w, r, tileKey); err != nil {
			writeAccessDeniedPage(w, err)
			return
		}
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(data)
	}
}

// writeAccessDeniedPage rendert eine minimale Hinweisseite fuer gesperrte
// Routen (verwendet von serveHTMLGated und der /benutzerverwaltung-Route).
func writeAccessDeniedPage(w http.ResponseWriter, err error) {
	code := http.StatusForbidden
	msg := "Kein Zugriff."
	var he *httpError
	if errors.As(err, &he) {
		code, msg = he.code, he.msg
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	fmt.Fprintf(w, `<!DOCTYPE html><html lang="de"><head><meta charset="UTF-8">
<title>Kein Zugriff</title><style>body{background:#12161b;color:#dce4ec;font-family:system-ui,sans-serif;
display:flex;align-items:center;justify-content:center;height:100vh;margin:0}
.box{text-align:center}.box a{color:#4ab8a0}</style></head><body>
<div class="box"><h1>🔒 Kein Zugriff</h1><p>%s</p><p><a href="/">← Zur Startseite</a></p></div>
</body></html>`, html.EscapeString(msg))
}

// ----------------------------------------------------------------------------
// HTTP-Handler
// ----------------------------------------------------------------------------

func (a *APIServer) getRole(w http.ResponseWriter, r *http.Request) (any, error) {
	role, ok, err := a.resolveRole(w, r)
	if err != nil {
		return nil, err
	}
	if !ok {
		return map[string]any{
			"role_key": nil, "display_name": nil,
			"tiles": []string{}, "can_correct_results": false,
			"can_manage_preisschiessen": false,
		}, nil
	}
	return role, nil
}

func (a *APIServer) switchRole(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		RoleKey  string `json:"role_key"`
		Password string `json:"password"`
	}](r)
	if err != nil || body.RoleKey == "" {
		return nil, errBadRequest("role_key erforderlich")
	}
	token, err := a.store.SwitchRole(r.Context(), body.RoleKey, body.Password)
	if err != nil {
		return nil, err
	}
	http.SetCookie(w, &http.Cookie{
		Name: roleCookieName, Value: token, Path: "/",
		HttpOnly: true, SameSite: http.SameSiteLaxMode, // Browser-Sitzungs-Cookie (kein MaxAge)
	})
	return a.store.RoleInfo(r.Context(), body.RoleKey)
}

func (a *APIServer) listRoles(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	roles, err := a.store.ListRoles(r.Context())
	if err != nil {
		return nil, err
	}
	return map[string]any{"roles": roles, "known_tiles": knownTileKeys}, nil
}

// listRolesPublic: unauthentifizierte Rollenliste fürs Rollenwechsel-Widget
// (role.js) - nur role_key/display_name, siehe PublicRoleInfo.
func (a *APIServer) listRolesPublic(w http.ResponseWriter, r *http.Request) (any, error) {
	roles, err := a.store.PublicRoleList(r.Context())
	if err != nil {
		return nil, err
	}
	return roles, nil
}

func (a *APIServer) createRole(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		DisplayName string `json:"display_name"`
	}](r)
	if err != nil || body.DisplayName == "" {
		return nil, errBadRequest("display_name erforderlich")
	}
	return a.store.CreateRole(r.Context(), body.DisplayName)
}

func (a *APIServer) deleteRole(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	if err := a.store.DeleteRole(r.Context(), r.PathValue("key")); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) setRoleTiles(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		TileKeys []string `json:"tile_keys"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungueltiger Body")
	}
	for _, t := range body.TileKeys {
		if !isKnownTile(t) {
			return nil, errBadRequest("unbekannte Kachel: " + t)
		}
	}
	if err := a.store.SetRoleTiles(r.Context(), r.PathValue("key"), body.TileKeys); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) setRolePassword(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		Password string `json:"password"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungueltiger Body")
	}
	if err := a.store.SetRolePassword(r.Context(), r.PathValue("key"), body.Password); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) setRoleCorrection(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		CanCorrectResults bool `json:"can_correct_results"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungueltiger Body")
	}
	if err := a.store.SetRoleCorrectionRight(r.Context(), r.PathValue("key"), body.CanCorrectResults); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) setRoleManagePreisschiessen(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		CanManagePreisschiessen bool `json:"can_manage_preisschiessen"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungueltiger Body")
	}
	if err := a.store.SetRoleManagePreisschiessenRight(r.Context(), r.PathValue("key"), body.CanManagePreisschiessen); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) correctShot(w http.ResponseWriter, r *http.Request) (any, error) {
	role, err := a.requireCorrection(w, r)
	if err != nil {
		return nil, err
	}
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungueltige Schussnummer")
	}
	body, err := decodeBody[struct {
		XMM float64 `json:"x_mm"`
		YMM float64 `json:"y_mm"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungueltiger Body: " + err.Error())
	}
	return a.store.CorrectShotValue(r.Context(), r.PathValue("id"), no, body.XMM, body.YMM, role.RoleKey)
}

func (a *APIServer) revertShotCorrection(w http.ResponseWriter, r *http.Request) (any, error) {
	role, err := a.requireCorrection(w, r)
	if err != nil {
		return nil, err
	}
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungueltige Schussnummer")
	}
	if err := a.store.RevertShotCorrection(r.Context(), r.PathValue("id"), no, role.RoleKey); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) applySessionSimulation(w http.ResponseWriter, r *http.Request) (any, error) {
	role, err := a.requireCorrection(w, r)
	if err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		Params SimParams `json:"params"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungueltiger Body: " + err.Error())
	}
	updated, err := a.store.ApplySessionRecalibration(r.Context(), r.PathValue("id"), body.Params, role.RoleKey)
	if err != nil {
		return nil, err
	}
	return map[string]any{"updated": updated}, nil
}

func errForbidden(msg string) error {
	return &httpError{code: http.StatusForbidden, msg: msg}
}
