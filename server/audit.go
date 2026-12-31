package main

// audit.go: Schreiben ins Protokoll (audit_log) mit Rolle und IP-Adresse.
//
// Die HTTP-Middleware withAuditInfo legt IP, Rollen-Cookie und
// "Stand-PC-signiert" in den Request-Kontext. writeAudit liest das wieder aus
// - Store-Funktionen brauchen dafuer keinen eigenen Parameter. Die Rolle wird
// erst beim Schreiben (per SQL) aus der Sitzung ermittelt, es wird dabei keine
// neue Sitzung angelegt.
//
// Schutz: Trigger trg_audit_log_protect (Migration 106) - Eintraege lassen
// sich nicht aendern und erst nach 365 Tagen loeschen.

import (
	"context"
	"log"
	"math"
	"net"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

type auditReqInfo struct {
	ip     string
	token  string
	signed bool
}

type auditCtxKey struct{}

// withAuditInfo: Middleware um den gesamten Mux.
func withAuditInfo(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := auditReqInfo{ip: remoteIP(r), signed: r.Header.Get(sigHeader) != ""}
		if c, err := r.Cookie(roleCookieName); err == nil {
			info.token = c.Value
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), auditCtxKey{}, info)))
	})
}

// remoteIP: Adresse des Aufrufers. Kommt die Anfrage lokal (nginx als
// https-Zugang, nginx-einrichten.sh), steht der eigentliche Aufrufer in
// X-Real-IP - nur dann wird der Kopf ausgewertet, von außen ließe er sich
// sonst fälschen. Dient nur dem Audit-Log, keiner Zugriffsentscheidung.
func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	host = strings.TrimPrefix(host, "::ffff:")
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		if real := strings.TrimSpace(r.Header.Get("X-Real-IP")); net.ParseIP(real) != nil {
			return strings.TrimPrefix(real, "::ffff:")
		}
	}
	return host
}

func auditInfoOf(ctx context.Context) (auditReqInfo, bool) {
	info, ok := ctx.Value(auditCtxKey{}).(auditReqInfo)
	return info, ok
}

// auditIP: IP-Adresse des Aufrufers (nil ohne HTTP-Kontext, z. B. Hintergrundjobs).
func auditIP(ctx context.Context) *string {
	if info, ok := auditInfoOf(ctx); ok && info.ip != "" {
		return &info.ip
	}
	return nil
}

type auditEntry struct {
	Action    string
	SessionID *string
	ShotID    *string
	LaneID    *string
	Actor     string // leer = Rolle der Sitzung ermitteln
	Details   map[string]any
}

// writeAudit schreibt einen Protokolleintrag. ex: Pool oder laufende
// Transaktion (dann gehoert der Eintrag zur selben Transaktion).
func writeAudit(ctx context.Context, ex pgExecer, e auditEntry) error {
	info, hasReq := auditInfoOf(ctx)
	fallback := "system"
	switch {
	case hasReq && info.signed:
		fallback = "standpc"
	case hasReq:
		fallback = "ohne Anmeldung"
	}
	var details any
	if e.Details != nil {
		details = e.Details
	}
	_, err := ex.Exec(ctx, `
		INSERT INTO audit_log (action, session_id, shot_id, lane_id, actor, ip, details)
		VALUES ($1::action_type, $2::uuid, $3::uuid, $4::uuid,
		        COALESCE(NULLIF($5,''),
		                 (SELECT role_key FROM ui_role_sessions WHERE token = NULLIF($6,'')),
		                 $7),
		        NULLIF($8,''), $9::jsonb)`,
		e.Action, e.SessionID, e.ShotID, e.LaneID, e.Actor, info.token, fallback, info.ip, details)
	return err
}

// auditKasse protokolliert eine Kassenbuchung (typ: aufladung, auszahlung,
// kauf, rueckgabe) mit Teilnehmer, Preisschiessen und Artikel im Klartext.
func auditKasse(ctx context.Context, ex pgExecer, typ, teilnehmerID string, betrag float64, kaufID *string, notiz string) error {
	info, hasReq := auditInfoOf(ctx)
	fallback := "system"
	if hasReq {
		fallback = "ohne Anmeldung"
		if info.signed {
			fallback = "standpc"
		}
	}
	_, err := ex.Exec(ctx, `
		INSERT INTO audit_log (action, actor, ip, details)
		SELECT ('kasse_' || $1)::action_type,
		       COALESCE((SELECT role_key FROM ui_role_sessions WHERE token = NULLIF($2,'')), $3),
		       NULLIF($4,''),
		       jsonb_strip_nulls(jsonb_build_object(
		         'teilnehmer_id', t.id, 'teilnehmer_nr', t.teilnehmer_nr,
		         'schuetze', NULLIF(trim(COALESCE(sh.first_name,'') || ' ' || COALESCE(sh.last_name,'')), ''),
		         'preisschiessen_id', p.id, 'preisschiessen', p.name,
		         'betrag', $6::numeric, 'notiz', NULLIF($7,''),
		         'kauf_id', $8::uuid,
		         'artikel', (SELECT COALESCE(sc.name, se.name) FROM ps_kaeufe k
		                     LEFT JOIN ps_scheiben sc ON sc.id = k.scheibe_id
		                     LEFT JOIN ps_sets se ON se.id = k.set_id
		                     WHERE k.id = $8::uuid)))
		FROM ps_teilnehmer t
		JOIN preisschiessen p ON p.id = t.preisschiessen_id
		LEFT JOIN shooters sh ON sh.id = t.shooter_id
		WHERE t.id = $5::uuid`,
		typ, info.token, fallback, info.ip, teilnehmerID, betrag, notiz, kaufID)
	return err
}

// auditSnapshot liefert per SQL einen Klartext-Schnappschuss (jsonb) des
// Datensatzes, der gleich geloescht wird - der Protokolleintrag bleibt so
// auch ohne die geloeschten Daten verstaendlich.
func (a *APIServer) auditSnapshot(ctx context.Context, query string, args ...any) map[string]any {
	var m map[string]any
	if err := a.store.pool.QueryRow(ctx, query, args...).Scan(&m); err != nil {
		return map[string]any{"snapshot_fehler": err.Error()}
	}
	return m
}

// auditAfterDelete schreibt den Protokolleintrag nach erfolgreichem Loeschen
// (Fehler beim Protokollieren nur ins Server-Log, das Loeschen ist erfolgt).
func (a *APIServer) auditAfterDelete(ctx context.Context, action string, details map[string]any) {
	if err := writeAudit(ctx, a.store.pool, auditEntry{Action: action, Details: details}); err != nil {
		log.Printf("Protokoll %s: %v", action, err)
	}
}

const sqlSnapshotCompetition = `
	SELECT jsonb_strip_nulls(jsonb_build_object(
	  'wettkampf_id', e.id, 'wettkampf', e.name, 'datum', e.starts_on, 'art', e.type,
	  'starter', (SELECT count(*) FROM starters WHERE event_id = e.id),
	  'sessions', (SELECT count(*) FROM sessions WHERE event_id = e.id)))
	FROM events e WHERE e.id = $1::uuid`

const sqlSnapshotStarter = `
	SELECT jsonb_strip_nulls(jsonb_build_object(
	  'starter_id', st.id, 'schuetze', trim(sh.first_name || ' ' || sh.last_name),
	  'wettkampf_id', e.id, 'wettkampf', e.name, 'start_nr', st.start_no))
	FROM starters st
	JOIN shooters sh ON sh.id = st.shooter_id
	JOIN events e ON e.id = st.event_id
	WHERE st.id = $1::uuid`

const sqlSnapshotShooter = `
	SELECT jsonb_strip_nulls(jsonb_build_object(
	  'shooter_id', sh.id, 'schuetze', trim(sh.first_name || ' ' || sh.last_name),
	  'geburtsdatum', sh.birth_date, 'verein', c.name))
	FROM shooters sh LEFT JOIN clubs c ON c.id = sh.club_id
	WHERE sh.id = $1::uuid`

// Preisschiessen: inkl. aller Kassenbuchungen (gehen per CASCADE verloren).
const sqlSnapshotPreisschiessen = `
	SELECT jsonb_strip_nulls(jsonb_build_object(
	  'preisschiessen_id', p.id, 'preisschiessen', p.name, 'art', p.kind,
	  'von', p.starts_on, 'bis', p.ends_on,
	  'teilnehmer', (SELECT count(*) FROM ps_teilnehmer WHERE preisschiessen_id = p.id),
	  'kassensaldo', (SELECT COALESCE(sum(b.betrag),0) FROM ps_guthaben_buchungen b
	                  JOIN ps_teilnehmer t ON t.id = b.teilnehmer_id WHERE t.preisschiessen_id = p.id),
	  'buchungen', (SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
	                  'zeit', b.created_at, 'typ', b.typ, 'betrag', b.betrag, 'notiz', b.notiz,
	                  'teilnehmer_nr', t.teilnehmer_nr,
	                  'schuetze', trim(COALESCE(sh.first_name,'') || ' ' || COALESCE(sh.last_name,''))))
	                  ORDER BY b.created_at)
	                FROM ps_guthaben_buchungen b
	                JOIN ps_teilnehmer t ON t.id = b.teilnehmer_id
	                LEFT JOIN shooters sh ON sh.id = t.shooter_id
	                WHERE t.preisschiessen_id = p.id)))
	FROM preisschiessen p WHERE p.id = $1::uuid`

const sqlSnapshotEvents = `
	SELECT jsonb_build_object(
	  'wettkaempfe', (SELECT jsonb_agg(jsonb_build_object('id', e.id, 'name', e.name, 'datum', e.starts_on))
	                  FROM events e WHERE e.id = ANY($1::uuid[])),
	  'sessions', (SELECT count(*) FROM sessions WHERE event_id = ANY($1::uuid[])),
	  'schuesse', (SELECT count(*) FROM shots WHERE session_id IN
	                (SELECT id FROM sessions WHERE event_id = ANY($1::uuid[]))))`

type auditQuelleKey struct{}

// withAuditQuelle markiert alle Protokolleintraege dieses Vorgangs mit einer
// Quelle (z. B. "meyton" beim Import) - Bereich "Import" im Protokoll.
func withAuditQuelle(ctx context.Context, quelle string) context.Context {
	return context.WithValue(ctx, auditQuelleKey{}, quelle)
}

func auditQuelle(ctx context.Context) string {
	q, _ := ctx.Value(auditQuelleKey{}).(string)
	return q
}

// ----------------------------------------------------------------------------
// Vorher/Nachher-Werte fuer Schuss- und Ergebnis-Eintraege
// ----------------------------------------------------------------------------

type pgQueryRower interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// sessionErgebnis: Gesamtergebnis einer Session (gueltige Wertungsschuesse,
// effektive = ggf. korrigierte Werte, siehe v_session_results).
func sessionErgebnis(ctx context.Context, q pgQueryRower, sessionID string) map[string]any {
	var n, ringe int64
	var zehntel *float64
	if err := q.QueryRow(ctx, `
		SELECT COALESCE(shot_count,0), COALESCE(total_rings,0), total_decimal::float8
		FROM v_session_results WHERE session_id = $1`, sessionID).Scan(&n, &ringe, &zehntel); err != nil {
		return map[string]any{"schuesse": 0, "ringe": 0}
	}
	m := map[string]any{"schuesse": n, "ringe": ringe}
	if zehntel != nil {
		m["zehntel"] = math.Round(*zehntel*10) / 10
	}
	return m
}

// schussWert: aktueller (effektiver) Wert eines Schusses.
func schussWert(ctx context.Context, q pgQueryRower, sessionID string, shotNo int) map[string]any {
	var kind, status string
	var ring *int
	var dec *float64
	var korrigiert bool
	if err := q.QueryRow(ctx, `
		SELECT kind::text, status::text, COALESCE(corrected_ring, ring),
		       COALESCE(corrected_decimal_value, decimal_value)::float8, corrected_ring IS NOT NULL
		FROM shots WHERE session_id = $1 AND shot_no = $2`, sessionID, shotNo,
	).Scan(&kind, &status, &ring, &dec, &korrigiert); err != nil {
		return nil
	}
	return schussMap(kind, status, ring, dec, korrigiert)
}

func schussMap(kind, status string, ring *int, dec *float64, korrigiert bool) map[string]any {
	m := map[string]any{"art": kind, "status": status}
	if ring != nil {
		m["ring"] = *ring
	}
	if dec != nil {
		m["zehntel"] = math.Round(*dec*10) / 10
	}
	if korrigiert {
		m["korrigiert"] = true
	}
	return m
}

// auditVorher traegt das abgeloeste Ergebnis (Ueberschreiben einer
// vorhandenen Erfassung, checkOverwrite) bis zum Protokolleintrag in
// RecordExternalResult.
type auditVorher struct{ ergebnis map[string]any }
type auditVorherKey struct{}

func withAuditVorher(ctx context.Context) (context.Context, *auditVorher) {
	h := &auditVorher{}
	return context.WithValue(ctx, auditVorherKey{}, h), h
}

func auditVorherOf(ctx context.Context) *auditVorher {
	h, _ := ctx.Value(auditVorherKey{}).(*auditVorher)
	return h
}
