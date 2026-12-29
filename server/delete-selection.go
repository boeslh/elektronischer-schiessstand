// ============================================================================
// delete-selection.go – Kategorie-basierte Löschung von Daten aus der
// Live-Datenbank (Import/Export-Kachel, admin-only).
//
// Nutzt dieselbe Kategorie-Auswahl wie der selektive Export/Import
// (CategorySelection aus staged-transfer.go), aber OHNE Konfigurationen
// (Stände/Kalibrierungen sind Betriebsvoraussetzung, kein Datenbestand zum
// Löschen) und OHNE die Aufteilung von Stammdaten/Wettkämpfe in Teil-
// Tabellen - jede Kategorie wird komplett geleert (kein Zeitraum-Filter
// ausser bei Ergebnisse).
//
// Anders als Export/Import läuft das direkt gegen die Live-DB, in EINER
// Transaktion (alles oder nichts): fehlt eine abhängige Kategorie in der
// Auswahl (z.B. Wettkämpfe löschen, aber Ergebnisse, die noch auf die
// Starter verweisen, nicht), bricht die Fremdschlüssel-Prüfung die ganze
// Transaktion ab - es wird dann NICHTS gelöscht, mit einer verständlichen
// Fehlermeldung statt der rohen Postgres-Meldung. Vor dem Löschen wird wie
// beim Restore automatisch ein Sicherheits-Backup angelegt.
//
// meisterschaften loescht alle Meisterschaften (events.type='meister') mit
// Angaben, Disziplinen, Durchgaengen, Starts, Mannschaften und Ergebnissen;
// Wettkaempfe/Ergebnisse/Stammdaten-Mannschaften lassen Meisterschaften
// unangetastet. Urkunden-Vorlagen und Schriften bleiben (gelten allgemein).
//
// preisschiessen loescht alle Preisschiessen und Vereinsabend-Saisons mit
// Teilnehmern, Kasse, Scheiben, Wertungen und Stand-Zuweisungen (CASCADE)
// sowie die Durchgaenge ihrer Scheiben - vor Stammdaten und Disziplinen,
// damit beides zusammen gewaehlt werden kann.
//
// disziplinen loescht NUR die disciplines-Zeilen selbst (Kaskade auf
// discipline_positions) - targets/target_rings/shooter_classes sind
// geteilte Referenzdaten (Scheiben-Typen, DSB-Klassen), keine Disziplin-
// eigenen Daten, und bleiben von dieser Funktion unangetastet.
// ============================================================================
package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

func (a *APIServer) deleteSelection(ctx context.Context, sel CategorySelection) (TransferSummary, error) {
	var summary TransferSummary
	if sel.Konfigurationen {
		return summary, errBadRequest("Konfigurationen können hier nicht gelöscht werden")
	}
	if sel.empty() {
		return summary, errBadRequest("keine Kategorie ausgewählt")
	}

	// Sicherheits-Backup vor jeder Löschung - wie beim Restore.
	if _, err := a.createBackup(ctx); err != nil {
		return summary, fmt.Errorf("Sicherheits-Backup vor Löschung fehlgeschlagen, Löschung abgebrochen: %w", err)
	}

	tx, err := a.store.pool.Begin(ctx)
	if err != nil {
		return summary, err
	}
	defer tx.Rollback(ctx)

	var psIDs []string
	withSessions := sel.Ergebnisse || sel.Meisterschaften || sel.Preisschiessen
	if withSessions {
		if _, err := tx.Exec(ctx, `ALTER TABLE shots DISABLE TRIGGER trg_shots_no_delete`); err != nil {
			return summary, err
		}
		if psIDs, err = detachResults(ctx, tx, sel, &summary); err != nil {
			return summary, err
		}
		if sel.Preisschiessen {
			summary.PSScheiben = nil // die Preisschiessen werden ohnehin geloescht
		}
	}

	// delCat: Zeilen (Spalte = Event-ID) der gewaehlten Kategorien
	// Wettkaempfe (ohne Meisterschaften) bzw. Meisterschaften
	delCat := func(col string) string {
		ms := col + " IN (SELECT id FROM events WHERE type = 'meister')"
		return fmt.Sprintf("((%s AND %t) OR (NOT %s AND %t))", ms, sel.Meisterschaften, ms, sel.Wettkaempfe)
	}

	type step struct {
		label string
		run   bool
		sql   string
		args  []any
		set   func(n int)
	}
	steps := []step{
		// Sessions ohne started_at (noch keine Schuesse erfasst, z.B. gerade
		// erst zugewiesener Stand) faellt in KEINEN Datumsbereich - werden
		// aber trotzdem immer mitgeloescht, sobald Ergebnisse ausgewaehlt
		// ist: sonst blieben sie dauerhaft uebrig (mit keinem Zeitraum
		// erreichbar) und wuerden spaeter das Loeschen von Stammdaten/
		// Wettkaempfen an genau dieser Session blockieren. Ausnahme: eine
		// gerade an einem Stand wartende Session bleibt. Auswahl: del_sessions
		// (detachResults).
		{"shots", withSessions, `DELETE FROM shots WHERE session_id IN (SELECT id FROM del_sessions)`,
			nil, func(n int) { summary.Shots = &n }},
		{"sessions", withSessions, `DELETE FROM sessions WHERE id IN (SELECT id FROM del_sessions)`,
			nil, func(n int) { summary.Sessions = &n }},
		// Teilnehmer, Kasse, Scheiben, Wertungen, Stand-Zuweisungen per CASCADE
		// erst die Teilnehmer (Kaeufe/Buchungen per CASCADE) - Kaeufe verweisen
		// ohne CASCADE auf Scheiben/Sets (wie DeletePreisschiessen)
		{"Preisschießen-Teilnehmer", sel.Preisschiessen, `DELETE FROM ps_teilnehmer`, nil, nil},
		{"Preisschießen", sel.Preisschiessen, `DELETE FROM preisschiessen`, nil, func(n int) { summary.Preisschiessen = &n }},
		{"starters", sel.Wettkaempfe || sel.Meisterschaften, `DELETE FROM starters WHERE ` + delCat("event_id"), nil, nil},
		{"teams", sel.Stammdaten, `DELETE FROM teams WHERE ms_disziplin_id IS NULL`, nil, func(n int) { summary.Teams = &n }},
		// Meisterschafts-Mannschaften verweisen auch direkt auf das Event
		{"Meisterschafts-Mannschaften", sel.Meisterschaften, `DELETE FROM teams
			WHERE event_id IN (SELECT id FROM events WHERE type = 'meister')`, nil, nil},
		// Meisterschafts-Angaben/-Disziplinen/-Durchgaenge/-Mannschaften per CASCADE
		{"events", sel.Wettkaempfe || sel.Meisterschaften, `DELETE FROM events WHERE ` + delCat("id"), nil, func(n int) { summary.Events = &n }},
		{"shooters", sel.Stammdaten, `DELETE FROM shooters`, nil, func(n int) { summary.Shooters = &n }},
		{"clubs", sel.Stammdaten, `DELETE FROM clubs`, nil, func(n int) { summary.Clubs = &n }},
		{"gaue", sel.Stammdaten, `DELETE FROM gaue`, nil, nil},
		{"disciplines", sel.Disziplinen, `DELETE FROM disciplines`, nil, func(n int) { summary.Disciplines = &n }},
	}
	for _, s := range steps {
		if !s.run {
			continue
		}
		tag, err := tx.Exec(ctx, s.sql, s.args...)
		if err != nil {
			return summary, deleteLiveError(s.label, err)
		}
		if s.set != nil {
			n := int(tag.RowsAffected())
			s.set(n)
		}
	}

	if withSessions {
		if _, err := tx.Exec(ctx, `ALTER TABLE shots ENABLE TRIGGER trg_shots_no_delete`); err != nil {
			return summary, err
		}
	}

	// Protokoll (bleibt selbst erhalten, Migration 106)
	details := map[string]any{"stammdaten": sel.Stammdaten, "disziplinen": sel.Disziplinen,
		"wettkaempfe": sel.Wettkaempfe, "ergebnisse": sel.Ergebnisse, "meisterschaften": sel.Meisterschaften,
		"preisschiessen": sel.Preisschiessen, "anzahl": summary}
	if sel.Ergebnisse {
		details["von"] = sel.DateFrom.Format("2006-01-02")
		details["bis"] = sel.DateTo.AddDate(0, 0, -1).Format("2006-01-02")
	}
	if err := writeAudit(ctx, tx, auditEntry{Action: "selection_deleted", Details: details}); err != nil {
		return summary, err
	}

	if err := tx.Commit(ctx); err != nil {
		return summary, deleteLiveError("commit", err)
	}
	// Auswertungen der betroffenen Preisschiessen neu berechnen (entfaellt,
	// wenn alle Preisschiessen geloescht wurden)
	if sel.Preisschiessen {
		psIDs = nil
	}
	for _, id := range psIDs {
		if ok, err := a.store.claimAuswertungJobNow(ctx, id); err == nil && ok {
			go runAuswertungJob(context.Background(), a.store, a.store.pool, id)
		}
	}
	return summary, nil
}

// detachResults loest vor dem Loeschen der Ergebnisse (Sessions im Zeitraum
// bzw. ohne started_at) alle Verweise anderer Daten darauf, damit nichts
// verwaist zurueckbleibt - Stammdaten und Disziplinen bleiben unangetastet:
//
//   - laufende Durchgaenge/Spiele im Zeitraum: Abbruch mit Meldung
//   - Spiele, zu denen eine der Sessions gehoert, werden komplett geloescht
//     (Spieler, Staende, Zuege per CASCADE)
//   - Preisschiessen-/Vereinsabend-Scheiben bleiben gekauft, gelten aber
//     wieder als nicht geschossen (Ergebnis, Meyton-Kennung, Schiesstag-
//     Korrektur und Vor-/Nachschuss-Markierung werden entfernt); Kauf und
//     Kassenbuchung bleiben unveraendert. Liefert die betroffenen
//     Preisschiessen (Auswertung neu berechnen).
//   - Verweise von Sessions/Schuessen ausserhalb des Zeitraums (Fortsetzung,
//     Stechen, "gewertet fuer") werden geleert
//   - Fotos/Bandfotos: ON DELETE CASCADE; Protokoll bleibt (Migration 106)
func detachResults(ctx context.Context, tx pgx.Tx, sel CategorySelection, summary *TransferSummary) ([]string, error) {
	// Ergebnisse: ohne Meisterschaften; Meisterschaften: alle ihre Sessions;
	// Preisschiessen: alle Durchgaenge ihrer Scheiben (laufende brechen in
	// detachSessions mit Meldung ab)
	if _, err := tx.Exec(ctx, `
		CREATE TEMP TABLE del_sessions ON COMMIT DROP AS
		WITH ms AS (SELECT id FROM events WHERE type = 'meister')
		SELECT id FROM sessions
		WHERE ($3 AND COALESCE(event_id NOT IN (SELECT id FROM ms), TRUE) AND (
		       (started_at >= $1 AND started_at < $2)
		       -- ohne Startzeit (nie beschossen): immer mit weg, ausser sie
		       -- wartet gerade an einem Stand
		       OR (started_at IS NULL AND status NOT IN ('assigned','sighting','match','paused'))))
		   OR ($4 AND event_id IN (SELECT id FROM ms))
		   OR ($5 AND id IN (SELECT session_id FROM ps_kauf_scheiben WHERE session_id IS NOT NULL))`,
		sel.DateFrom, sel.DateTo, sel.Ergebnisse, sel.Meisterschaften, sel.Preisschiessen); err != nil {
		return nil, deleteLiveError("Auswahl", err)
	}
	return detachSessions(ctx, tx, summary)
}

// detachSessions: wie detachResults, aber fuer eine bereits angelegte
// Temp-Tabelle del_sessions(id) (auch vom Archiv benutzt, archive.go).
func detachSessions(ctx context.Context, tx pgx.Tx, summary *TransferSummary) ([]string, error) {
	if _, err := tx.Exec(ctx, `CREATE UNIQUE INDEX ON del_sessions (id)`); err != nil {
		return nil, err
	}

	var laufend []string
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT 'Stand ' || l.lane_no
		FROM sessions s JOIN del_sessions d ON d.id = s.id
		JOIN lanes l ON l.id = s.lane_id
		WHERE s.status IN ('assigned','sighting','match','paused')
		UNION
		SELECT DISTINCT 'Spiel „' || sp.name || '“'
		FROM spiel_staende st JOIN del_sessions d ON d.id = st.session_id
		JOIN spiele sp ON sp.id = st.spiel_id
		WHERE sp.status IN ('laeuft','unterbrochen')`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			rows.Close()
			return nil, err
		}
		laufend = append(laufend, s)
	}
	rows.Close()
	if len(laufend) > 0 {
		return nil, errBadRequest("Löschen abgebrochen: Es läuft noch etwas (" +
			strings.Join(laufend, ", ") + "). Erst beenden bzw. Stand freigeben, dann erneut löschen. Es wurde NICHTS gelöscht.")
	}

	tag, err := tx.Exec(ctx, `
		DELETE FROM spiele WHERE id IN (
			SELECT st.spiel_id FROM spiel_staende st JOIN del_sessions d ON d.id = st.session_id)`)
	if err != nil {
		return nil, deleteLiveError("Spiele", err)
	}
	n := int(tag.RowsAffected())
	summary.Spiele = &n
	// Reste anderer Spiele, die auf diese Sessions/Schuesse zeigen (sollte es nicht geben)
	if _, err := tx.Exec(ctx, `DELETE FROM spiel_zuege WHERE shot_id IN (
		SELECT sh.id FROM shots sh JOIN del_sessions d ON d.id = sh.session_id)`); err != nil {
		return nil, deleteLiveError("Spielzüge", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM spiel_staende WHERE session_id IN (SELECT id FROM del_sessions)`); err != nil {
		return nil, deleteLiveError("Spielstände", err)
	}

	var psIDs []string
	rows, err = tx.Query(ctx, `
		UPDATE ps_kauf_scheiben ks
		SET session_id = NULL, meyton_scheiben_id = NULL,
		    schiesstag_override = NULL, ist_vor_nachschuss = false
		FROM del_sessions d WHERE ks.session_id = d.id
		RETURNING ks.preisschiessen_id::text`)
	if err != nil {
		return nil, deleteLiveError("Preisschießen-Scheiben", err)
	}
	seen := map[string]bool{}
	reset := 0
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		reset++
		if !seen[id] {
			seen[id] = true
			psIDs = append(psIDs, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, deleteLiveError("Preisschießen-Scheiben", err)
	}
	summary.PSScheiben = &reset

	for _, q := range []struct{ label, sql string }{
		{"Fortsetzung", `UPDATE sessions SET continued_from = NULL
			WHERE continued_from IN (SELECT id FROM del_sessions) AND id NOT IN (SELECT id FROM del_sessions)`},
		{"Stechen", `UPDATE sessions SET stechen_of = NULL
			WHERE stechen_of IN (SELECT id FROM del_sessions) AND id NOT IN (SELECT id FROM del_sessions)`},
		{"gewertet für", `UPDATE shots SET scored_for_session = NULL
			WHERE scored_for_session IN (SELECT id FROM del_sessions)
			  AND session_id NOT IN (SELECT id FROM del_sessions)`},
	} {
		if _, err := tx.Exec(ctx, q.sql); err != nil {
			return nil, deleteLiveError(q.label, err)
		}
	}
	return psIDs, nil
}

// deleteLiveError liefert bei einer Fremdschlüssel-Verletzung (abhängige
// Daten aus einer nicht mit ausgewählten Kategorie existieren noch) eine
// verständliche Meldung statt der rohen Postgres-Ausgabe. Die Transaktion
// wird in jedem Fall komplett zurückgerollt (alles oder nichts) - es wurde
// dann garantiert NICHTS gelöscht.
func deleteLiveError(label string, err error) error {
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "fremdschlüssel") || strings.Contains(lower, "foreign key") {
		return fmt.Errorf("Löschen abgebrochen (%s): Es existieren noch abhängige Daten aus einer nicht "+
			"mit ausgewählten Kategorie (z.B. Ergebnisse/Wettkämpfe, die noch auf zu löschende Stammdaten "+
			"verweisen). Es wurde NICHTS gelöscht. Zusätzliche Kategorie mit auswählen oder abhängige Daten "+
			"zuerst entfernen: %w", label, err)
	}
	return fmt.Errorf("Löschen (%s) fehlgeschlagen: %w", label, err)
}

func (a *APIServer) deleteSelectionHandler(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		Categories []string `json:"categories"`
		DateFrom   string   `json:"date_from"`
		DateTo     string   `json:"date_to"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungueltiger Body: " + err.Error())
	}
	sel, err := parseCategorySelection(body.Categories, body.DateFrom, body.DateTo)
	if err != nil {
		return nil, err
	}
	summary, err := a.deleteSelection(r.Context(), sel)
	if err != nil {
		return nil, err
	}
	return map[string]any{"summary": summary}, nil
}
