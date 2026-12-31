// ============================================================================
// preisschiessen.go – Preisschießen: Anmeldung + Kasse
//
// Eigenständiges Modul (siehe migrations/021_preisschiessen.sql). Verkauf von
// "Scheiben" (Produkte, nicht zu verwechseln mit targets/sessions aus
// store.go) und Sets gegen ein Guthabenkonto je Teilnehmer. Der Saldo wird
// nie redundant gespeichert, sondern aus ps_guthaben_buchungen berechnet
// (view v_ps_guthaben) – gleiches Prinzip wie v_session_results.
// ============================================================================
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// isUniqueViolation erkennt eine Postgres UNIQUE-Verletzung (Fehlercode 23505).
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// ----------------------------------------------------------------------------
// Typen
// ----------------------------------------------------------------------------

type Preisschiessen struct {
	ID                  string  `json:"id"`
	Name                string  `json:"name"`
	StartsOn            string  `json:"starts_on"`
	EndsOn              string  `json:"ends_on"`
	ShootingType        int     `json:"shooting_type"`
	MaxNegativeGuthaben float64 `json:"max_negative_guthaben"`
	Active              bool    `json:"active"`
	// SetsAtStandpc: sollen Sets am Stand-PC zum Nachbuchen angeboten werden?
	// Default false (sonst wird die Auswahl dort unübersichtlich) - an der
	// Kasse im Büro sind Sets davon unabhängig immer erwerbbar (siehe
	// Store.GetLanePreisschiessenInfo, das dies filtert; Store.ListAngebot
	// selbst bleibt für die Kasse unverändert).
	SetsAtStandpc   bool `json:"sets_at_standpc"`
	TeilnehmerCount int  `json:"teilnehmer_count"`
	// Aktuell: höchstens ein Preisschießen kann dies gesetzt haben (siehe
	// migrations/046_preisschiessen_aktuell.sql) - der Display-Server löst
	// /ps/aktuell/... darauf auf, siehe preisanzeige/site.go.
	Aktuell bool `json:"aktuell"`
	// Kind: "preisschiessen" (Standard) oder "vereinsabend_saison" - siehe
	// migrations/059 und Konzept .claude/plans/wise-scribbling-abelson.md.
	// Eine Saison ist bewusst eine preisschiessen-Zeile (kein eigenes
	// Datenmodell), um Scheiben/Käufe/Wertungen/Anzeige/Export komplett
	// wiederzuverwenden.
	Kind                 string `json:"kind"`
	SaisonWochentage     []int  `json:"saison_wochentage"` // ISO 1=Mo..7=So
	VorschiessenErlaubt  bool   `json:"vorschiessen_erlaubt"`
	NachschiessenErlaubt bool   `json:"nachschiessen_erlaubt"`
	BesteXAbende         *int   `json:"beste_x_abende"` // nil = alle zaehlenden Tage
	// ManualEntry: manuelle Ergebniserfassung (migrations/098). Beim
	// Speichern optional - fehlt der Block (andere Seiten, die die
	// Grunddaten speichern), bleiben die Einstellungen unveraendert.
	ManualEntry *PSManualEntry `json:"manual_entry,omitempty"`
	// MeytonStarterliste: vorgeschlagene Starterliste im Meyton-Import
	// (migrations/104, nur lesen - gesetzt über PUT …/meyton/starterliste).
	MeytonStarterliste string `json:"meyton_starterliste"`
}

// PSManualEntry: Einstellungen der manuellen Ergebniserfassung.
type PSManualEntry struct {
	Papier      bool   `json:"papier"`       // Papierscheiben
	Elektronik  bool   `json:"elektronik"`   // elektronische Scheiben
	Granularity string `json:"granularity"`  // Vorschlag: shot | series | total
	NeueScheibe bool   `json:"neue_scheibe"` // bei der Erfassung neue Scheibe anlegen erlaubt
}

// allows: darf fuer eine Scheibe mit diesem scoring_mode manuell erfasst werden?
func (m PSManualEntry) allows(scoringMode string) bool {
	switch scoringMode {
	case "papier":
		return m.Papier
	case "elektronisch":
		return m.Elektronik
	}
	return false
}

type PSScheibe struct {
	ID                   string   `json:"id"`
	PreisschiessenID     string   `json:"preisschiessen_id"`
	Name                 string   `json:"name"`
	DisciplineID         string   `json:"discipline_id"`
	DisciplineName       string   `json:"discipline_name"`
	Price                float64  `json:"price"`
	TargetColor          string   `json:"target_color"`
	StandaloneErlaubt    bool     `json:"standalone_erlaubt"`
	Active               bool     `json:"active"`
	SortOrder            int      `json:"sort_order"`
	MaxProTeilnehmer     *int     `json:"max_pro_teilnehmer"`
	MaxProTag            *int     `json:"max_pro_tag"`
	AuswertungUnsichtbar bool     `json:"auswertung_unsichtbar"`
	ClassIDs             []string `json:"class_ids"`
	RequiredSetIDs       []string `json:"required_set_ids"`
	ClubIDs              []string `json:"club_ids"` // Nur fuer diese Vereine (leer = alle), migrations/076
	// ScoringMode der zugehoerigen Disziplin ("elektronisch"/"papier") -
	// bei "papier" verlangt der Kauf-Dialog eine physische Seriennummer
	// (ps_kauf_scheiben.physical_serial_no, siehe migrations/056).
	ScoringMode string `json:"scoring_mode"`
	// MeytonMuster: Meyton-Scheibenname(n) als regulärer Ausdruck für den
	// Meyton-Import (migrations/104), leer = keine Zuordnung.
	MeytonMuster string `json:"meyton_muster"`
}

type PSSetItem struct {
	ScheibeID   string `json:"scheibe_id"`
	ScheibeName string `json:"scheibe_name"`
	Quantity    int    `json:"quantity"`
}

type PSSet struct {
	ID               string      `json:"id"`
	PreisschiessenID string      `json:"preisschiessen_id"`
	Name             string      `json:"name"`
	Price            float64     `json:"price"`
	Active           bool        `json:"active"`
	SortOrder        int         `json:"sort_order"`
	MaxProTeilnehmer *int        `json:"max_pro_teilnehmer"`
	Items            []PSSetItem `json:"items"`
	ClassIDs         []string    `json:"class_ids"`
}

type PSTeilnehmer struct {
	ID               string  `json:"id"`
	PreisschiessenID string  `json:"preisschiessen_id"`
	ShooterID        string  `json:"shooter_id"`
	ShooterName      string  `json:"shooter_name"`
	TeilnehmerNr     int     `json:"teilnehmer_nr"`
	ClassID          *string `json:"class_id"`
	ClassName        string  `json:"class_name"`
	Guthaben         float64 `json:"guthaben"`
	ScheibenCount    int     `json:"scheiben_count"`
	CreatedAt        string  `json:"created_at"`
}

// PSKaufScheibeEinheit ist eine einzelne gekaufte Scheibe (mit Seriennummer).
// Status wird aus der verknüpften Session/den Schüssen berechnet, nicht
// gespeichert (vgl. Kommentar in migrations/024_...).
type PSKaufScheibeEinheit struct {
	ID          string `json:"id"`
	KaufID      string `json:"kauf_id"`
	ScheibeID   string `json:"scheibe_id"`
	ScheibeName string `json:"scheibe_name"`
	TargetColor string `json:"target_color"`
	SerialNo    int    `json:"serial_no"`
	// PhysicalSerialNo: die beim Verkauf einer Papierscheibe eingetippte
	// Seriennummer der physischen Scheibe (migrations/056) - unterscheidet
	// sich von SerialNo (rein intern, automatisch fortlaufend). Leer bei
	// elektronischen Scheiben.
	PhysicalSerialNo string  `json:"physical_serial_no"`
	SessionID        *string `json:"session_id"`
	LaneNo           *int    `json:"lane_no"`
	ShotCount        int     `json:"shot_count"`
	RequiredShots    int     `json:"required_shots"`
	Status           string  `json:"status"` // gekauft | begonnen | beendet
	// Effektiver Schiesstag (COALESCE(schiesstag_override, sessions.finished_at::date),
	// siehe vereinsabend_wertungen.go) und Vor-/Nachschuss-Flag (Migration 061) -
	// fuer die Admin-Aktionen "Datum korrigieren"/"Als Vor-/Nachschuss markieren",
	// die fuer Preisschiessen wie Vereinsabend gleichermassen gelten.
	Schiesstag *string `json:"schiesstag"`
	// SchiesstagTime: Uhrzeit (HH:MM) des tatsaechlichen Schusszeitpunkts
	// (sessions.finished_at) - nur gesetzt, wenn KEINE manuelle Datums-
	// korrektur (schiesstag_override) vorliegt, da ein von Hand gesetztes
	// Datum keine sinnvolle Uhrzeit hat. Rein fuer die Anzeige (siehe
	// preisschiessen.html Teilnehmer-Detail) - der Schiesstag-WERT bleibt
	// weiterhin ein reines Datum (fuer den Wochentag-Abgleich).
	SchiesstagTime   *string `json:"schiesstag_time"`
	IstVorNachschuss bool    `json:"ist_vor_nachschuss"`
	// ScoringMode der zugehoerigen Disziplin ("elektronisch"/"papier"/
	// "teilnahme") - siehe PSScheibe.ScoringMode. Wird u.a. in
	// GetLanePreisschiessenInfo genutzt, um am Stand-PC nur elektronisch
	// gewertete Einheiten zur Auswahl anzubieten.
	ScoringMode string `json:"scoring_mode"`
}

type PSKauf struct {
	ID           string  `json:"id"`
	TeilnehmerID string  `json:"teilnehmer_id"`
	Typ          string  `json:"typ"`
	ScheibeID    *string `json:"scheibe_id"`
	SetID        *string `json:"set_id"`
	Name         string  `json:"name"`
	Preis        float64 `json:"preis"`
	PurchasedAt  string  `json:"purchased_at"`
	ReturnedAt   *string `json:"returned_at"`
	// Papierscheiben des Kaufs: Seriennummer(n) und Etikettendruck (gedruckt
	// = alle Etiketten mindestens einmal gedruckt; LabelPrintCount = wie oft
	// mindestens).
	PaperSerials    string  `json:"paper_serials"`
	LabelPrintedAt  *string `json:"label_printed_at"`
	LabelPrintCount int     `json:"label_print_count"`
}

// CartItem referenziert eine Scheibe oder ein Set im (rein clientseitigen)
// Warenkorb - wird erst beim Buchen/Bezahlen an den Server geschickt und
// dort neu validiert (Preis/Verfügbarkeit werden nie vom Client übernommen).
type CartItem struct {
	Typ       string `json:"typ"` // scheibe | set
	ScheibeID string `json:"scheibe_id"`
	SetID     string `json:"set_id"`
	// PhysicalSerial: Seriennummer der physischen Papierscheibe (nur bei
	// Papier-Disziplinen, siehe migrations/056) - vom Verkaeufer beim Kauf
	// eingetippt, da vorgedruckte Scheiben aus einem Vorrat mit nicht-
	// fortlaufenden Nummern verwendet werden. Bei "set" gilt sie fuer die
	// (einzige) darin enthaltene Papierscheibe, falls vorhanden.
	PhysicalSerial string `json:"physical_serial"`
	// ohnePruefung: Kauf ohne Klassen-/Vereins-/Set-Voraussetzung und
	// Höchstmengen (nur serverseitig, z.B. Meyton-Import - Nutzervorgabe
	// 2026-12-07); nie aus einem Request-Body.
	ohnePruefung bool
}

// PSScheibeTyp ist eine wählbare Scheiben-ART (nicht die einzelne
// nummerierte Einheit) - für das Stand-PC-Menü, in dem der Schütze nur den
// Namen wählt.
type PSScheibeTyp struct {
	ScheibeID string `json:"scheibe_id"`
	Name      string `json:"name"`
	// Gekauft/Beendet zaehlen ALLE Einheiten dieses Scheiben-TYPS des
	// Teilnehmers (nicht nur die noch waehlbaren) - fuers Stand-PC-Menue,
	// damit der Schuetze auf einen Blick sieht, wie viele er schon hat.
	// "begonnen" zaehlt zu Gekauft dazu (noch nicht abgeschlossen).
	Gekauft int `json:"gekauft"`
	Beendet int `json:"beendet"`
}

// PSLaneInfo ist die Preisschießen-Sicht eines Stands, wie sie der Stand-PC
// pollt (GET /api/lanes/{no}/preisschiessen): welcher Teilnehmer wartet
// bzw. schießt dort gerade, und was er wählen/nachkaufen kann.
type PSLaneInfo struct {
	PreisschiessenID   string  `json:"preisschiessen_id,omitempty"`
	PreisschiessenName string  `json:"preisschiessen_name"`
	TeilnehmerID       string  `json:"teilnehmer_id"`
	TeilnehmerNr       int     `json:"teilnehmer_nr"`
	ShooterName        string  `json:"shooter_name"`
	Guthaben           float64 `json:"guthaben"`
	Pending            bool    `json:"pending"`
	// NeedsTeilnehmer: Stand ist für Preisschießen-Selbstbedienung reserviert
	// (ps_lane_selfservice) und wartet darauf, dass sich ein Teilnehmer am
	// Stand-PC selbst auswählt (siehe SearchTeilnehmerForSelfServiceLane/
	// SelectTeilnehmerAtLane) - alle Teilnehmer-Felder oben sind dann leer.
	NeedsTeilnehmer      bool           `json:"needs_teilnehmer,omitempty"`
	CurrentScheibeName   string         `json:"current_scheibe_name,omitempty"`
	CurrentTargetColor   string         `json:"current_target_color,omitempty"`
	CurrentShotCount     int            `json:"current_shot_count,omitempty"`
	CurrentRequiredShots int            `json:"current_required_shots,omitempty"`
	ScheibenTypen        []PSScheibeTyp `json:"scheiben_typen"`
	Angebot              struct {
		Scheiben []PSScheibe `json:"scheiben"`
		Sets     []PSSet     `json:"sets"`
	} `json:"angebot"`
}

// PSPendingLane ist eine Zeile aus ps_lane_pending, angereichert für die
// Büro-Übersicht (welcher Stand wartet auf welchen Teilnehmer).
type PSPendingLane struct {
	LaneNo       int    `json:"lane_no"`
	TeilnehmerID string `json:"teilnehmer_id"`
	TeilnehmerNr int    `json:"teilnehmer_nr"`
	ShooterName  string `json:"shooter_name"`
}

type PSAuswertungTag struct {
	Datum       string  `json:"datum"`
	Aufladung   float64 `json:"aufladung"`
	Auszahlung  float64 `json:"auszahlung"`
	Bareinnahme float64 `json:"bareinnahme"`
}

type PSAuswertungPosition struct {
	Datum string  `json:"datum"`
	Typ   string  `json:"typ"`
	Name  string  `json:"name"`
	Menge int     `json:"menge"`
	Summe float64 `json:"summe"`
}

type PSAuswertung struct {
	Bareinnahmen []PSAuswertungTag      `json:"bareinnahmen"`
	Verkaeufe    []PSAuswertungPosition `json:"verkaeufe"`
}

// ----------------------------------------------------------------------------
// Store – Preisschießen (Stammdaten)
// ----------------------------------------------------------------------------

func (s *Store) ListPreisschiessen(ctx context.Context) ([]Preisschiessen, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT p.id, p.name, COALESCE(p.starts_on::text,''), COALESCE(p.ends_on::text,''),
		       p.shooting_type, p.max_negative_guthaben, p.active, p.sets_at_standpc, p.aktuell,
		       (SELECT COUNT(*) FROM ps_teilnehmer t WHERE t.preisschiessen_id = p.id),
		       p.kind, p.saison_wochentage, p.vorschiessen_erlaubt, p.nachschiessen_erlaubt, p.beste_x_abende,
		       p.manual_papier, p.manual_elektronik, p.manual_granularity, p.manual_neue_scheibe
		FROM preisschiessen p
		ORDER BY p.starts_on DESC NULLS LAST, p.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Preisschiessen
	for rows.Next() {
		var p Preisschiessen
		m := &PSManualEntry{}
		if err := rows.Scan(&p.ID, &p.Name, &p.StartsOn, &p.EndsOn,
			&p.ShootingType, &p.MaxNegativeGuthaben, &p.Active, &p.SetsAtStandpc, &p.Aktuell, &p.TeilnehmerCount,
			&p.Kind, &p.SaisonWochentage, &p.VorschiessenErlaubt, &p.NachschiessenErlaubt, &p.BesteXAbende,
			&m.Papier, &m.Elektronik, &m.Granularity, &m.NeueScheibe); err != nil {
			return nil, err
		}
		p.ManualEntry = m
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) GetPreisschiessen(ctx context.Context, id string) (Preisschiessen, error) {
	var p Preisschiessen
	m := &PSManualEntry{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, COALESCE(starts_on::text,''), COALESCE(ends_on::text,''),
		       shooting_type, max_negative_guthaben, active, sets_at_standpc, aktuell,
		       kind, saison_wochentage, vorschiessen_erlaubt, nachschiessen_erlaubt, beste_x_abende,
		       manual_papier, manual_elektronik, manual_granularity, manual_neue_scheibe, meyton_starterliste
		FROM preisschiessen WHERE id=$1`, id,
	).Scan(&p.ID, &p.Name, &p.StartsOn, &p.EndsOn, &p.ShootingType, &p.MaxNegativeGuthaben, &p.Active, &p.SetsAtStandpc, &p.Aktuell,
		&p.Kind, &p.SaisonWochentage, &p.VorschiessenErlaubt, &p.NachschiessenErlaubt, &p.BesteXAbende,
		&m.Papier, &m.Elektronik, &m.Granularity, &m.NeueScheibe, &p.MeytonStarterliste)
	p.ManualEntry = m
	if errors.Is(err, pgx.ErrNoRows) {
		return p, &httpError{code: 404, msg: "Preisschießen nicht gefunden"}
	}
	return p, err
}

func (s *Store) CreatePreisschiessen(ctx context.Context, p Preisschiessen) (string, error) {
	startsOn, _ := time.Parse("2006-01-02", p.StartsOn)
	endsOn, _ := time.Parse("2006-01-02", p.EndsOn)
	kind := p.Kind
	if kind == "" {
		kind = "preisschiessen"
	}
	wochentage := p.SaisonWochentage
	if wochentage == nil {
		wochentage = []int{}
	}
	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO preisschiessen (name, starts_on, ends_on, shooting_type, max_negative_guthaben, sets_at_standpc,
		  kind, saison_wochentage, vorschiessen_erlaubt, nachschiessen_erlaubt, beste_x_abende)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
		p.Name, nullTime(startsOn), nullTime(endsOn), p.ShootingType, p.MaxNegativeGuthaben, p.SetsAtStandpc,
		kind, wochentage, p.VorschiessenErlaubt, p.NachschiessenErlaubt, p.BesteXAbende,
	).Scan(&id)
	return id, err
}

// UpdatePreisschiessen speichert die Grunddaten. Wird Aktuell gesetzt, wird
// zuerst atomar (in derselben Transaktion) bei allen anderen Preisschießen
// aktuell=false gesetzt - so bleibt der partielle Unique-Index aus
// migrations/046_preisschiessen_aktuell.sql immer erfüllt, ohne dass der
// Aufrufer sich darum kümmern muss.
func (s *Store) UpdatePreisschiessen(ctx context.Context, p Preisschiessen) error {
	startsOn, _ := time.Parse("2006-01-02", p.StartsOn)
	endsOn, _ := time.Parse("2006-01-02", p.EndsOn)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if p.Aktuell {
		if _, err := tx.Exec(ctx, `UPDATE preisschiessen SET aktuell=false WHERE aktuell AND id<>$1`, p.ID); err != nil {
			return err
		}
	}
	wochentage := p.SaisonWochentage
	if wochentage == nil {
		wochentage = []int{}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE preisschiessen SET
		  name = $1, starts_on = $2, ends_on = $3, shooting_type = $4,
		  max_negative_guthaben = $5, active = $6, sets_at_standpc = $7, aktuell = $8,
		  saison_wochentage = $9, vorschiessen_erlaubt = $10, nachschiessen_erlaubt = $11,
		  beste_x_abende = $12, updated_at = now()
		WHERE id = $13`,
		p.Name, nullTime(startsOn), nullTime(endsOn), p.ShootingType,
		p.MaxNegativeGuthaben, p.Active, p.SetsAtStandpc, p.Aktuell,
		wochentage, p.VorschiessenErlaubt, p.NachschiessenErlaubt, p.BesteXAbende, p.ID,
	); err != nil {
		return err
	}
	if m := p.ManualEntry; m != nil {
		gran := m.Granularity
		if gran != "shot" && gran != "series" {
			gran = "total"
		}
		if _, err := tx.Exec(ctx, `
			UPDATE preisschiessen SET manual_papier=$2, manual_elektronik=$3,
			  manual_granularity=$4, manual_neue_scheibe=$5
			WHERE id=$1`, p.ID, m.Papier, m.Elektronik, gran, m.NeueScheibe); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// SetPreisschiessenKind stellt ein Preisschiessen nachtraeglich auf
// Vereinsabend-Saison um (oder zurueck). Teilnehmer, Kaeufe, Ergebnisse und
// Wertungen bleiben unveraendert - der Typ entscheidet nur, in welcher
// Oberflaeche es erscheint (Vereinsabend-Liste/-Seite) und welche
// Auswertungen angeboten werden. Mit Audit-Log-Eintrag.
func (s *Store) SetPreisschiessenKind(ctx context.Context, id, kind, actor string) error {
	if kind != "preisschiessen" && kind != "vereinsabend_saison" {
		return errBadRequest("ungültige Art (preisschiessen | vereinsabend_saison)")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var alt string
	if err := tx.QueryRow(ctx, `SELECT kind FROM preisschiessen WHERE id=$1 FOR UPDATE`, id).Scan(&alt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return &httpError{code: 404, msg: "Preisschießen nicht gefunden"}
		}
		return err
	}
	if alt == kind {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE preisschiessen SET kind=$2, updated_at=now() WHERE id=$1`, id, kind); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO audit_log (action, actor, details, ip)
		VALUES ('ps_kind_changed', $1, jsonb_build_object('preisschiessen_id', $2::text, 'von', $3::text, 'nach', $4::text), $5)`,
		actor, id, alt, kind, auditIP(ctx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// DeletePreisschiessen entfernt ein Preisschießen mit allem Zubehör. Die
// Teilnehmer (und damit deren Käufe/Buchungen, per ON DELETE CASCADE über
// teilnehmer_id) werden VOR den Scheiben/Sets gelöscht: ps_kaeufe verweist
// zusätzlich per RESTRICT auf scheibe_id/set_id (damit ein einzelnes
// DeleteScheibe/DeleteSet bei bestehenden Käufen fehlschlägt) – bei
// automatischem Kaskadieren aus preisschiessen in einer einzigen Anweisung
// wäre die Reihenfolge nicht garantiert und könnte genau daran scheitern.
func (s *Store) DeletePreisschiessen(ctx context.Context, id string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM ps_teilnehmer WHERE preisschiessen_id=$1`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM preisschiessen WHERE id=$1`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ----------------------------------------------------------------------------
// Store – Scheiben
// ----------------------------------------------------------------------------

func (s *Store) ListScheiben(ctx context.Context, preisschiessenID string) ([]PSScheibe, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT sc.id, sc.preisschiessen_id, sc.name, sc.discipline_id, d.name,
		       sc.price, COALESCE(sc.target_color,''), sc.standalone_erlaubt,
		       sc.active, sc.sort_order, sc.max_pro_teilnehmer, sc.max_pro_tag, sc.auswertung_unsichtbar,
		       COALESCE((SELECT array_agg(class_id::text) FROM ps_scheibe_classes WHERE scheibe_id = sc.id), '{}'),
		       COALESCE((SELECT array_agg(required_set_id::text) FROM ps_scheibe_requires_set WHERE scheibe_id = sc.id), '{}'),
		       d.scoring_mode,
		       COALESCE((SELECT array_agg(club_id::text) FROM ps_scheibe_clubs WHERE scheibe_id = sc.id), '{}'),
		       sc.meyton_muster
		FROM ps_scheiben sc
		JOIN disciplines d ON d.id = sc.discipline_id
		WHERE sc.preisschiessen_id = $1
		ORDER BY sc.sort_order, sc.name`, preisschiessenID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PSScheibe
	for rows.Next() {
		var x PSScheibe
		if err := rows.Scan(&x.ID, &x.PreisschiessenID, &x.Name, &x.DisciplineID, &x.DisciplineName,
			&x.Price, &x.TargetColor, &x.StandaloneErlaubt, &x.Active, &x.SortOrder, &x.MaxProTeilnehmer,
			&x.MaxProTag, &x.AuswertungUnsichtbar, &x.ClassIDs, &x.RequiredSetIDs, &x.ScoringMode, &x.ClubIDs, &x.MeytonMuster); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Store) CreateScheibe(ctx context.Context, x PSScheibe) (string, error) {
	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO ps_scheiben
		  (preisschiessen_id, name, discipline_id, price, target_color, standalone_erlaubt, active, sort_order,
		   max_pro_teilnehmer, max_pro_tag, auswertung_unsichtbar, meyton_muster)
		VALUES ($1,$2,$3,$4,NULLIF($5,''),$6,$7,$8,$9,$10,$11,$12)
		RETURNING id`,
		x.PreisschiessenID, x.Name, x.DisciplineID, x.Price, x.TargetColor,
		x.StandaloneErlaubt, x.Active, x.SortOrder, x.MaxProTeilnehmer, x.MaxProTag, x.AuswertungUnsichtbar,
		strings.TrimSpace(x.MeytonMuster),
	).Scan(&id)
	return id, err
}

func (s *Store) UpdateScheibe(ctx context.Context, x PSScheibe) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE ps_scheiben SET
		  name = $1, discipline_id = $2, price = $3, target_color = NULLIF($4,''),
		  standalone_erlaubt = $5, active = $6, sort_order = $7, max_pro_teilnehmer = $8,
		  max_pro_tag = $9, auswertung_unsichtbar = $10, meyton_muster = $12
		WHERE id = $11`,
		x.Name, x.DisciplineID, x.Price, x.TargetColor,
		x.StandaloneErlaubt, x.Active, x.SortOrder, x.MaxProTeilnehmer,
		x.MaxProTag, x.AuswertungUnsichtbar, x.ID, strings.TrimSpace(x.MeytonMuster),
	)
	return err
}

func (s *Store) DeleteScheibe(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM ps_scheiben WHERE id=$1`, id)
	return err
}

func (s *Store) SetScheibeClasses(ctx context.Context, scheibeID string, classIDs []string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM ps_scheibe_classes WHERE scheibe_id=$1`, scheibeID); err != nil {
		return err
	}
	for _, cid := range classIDs {
		if cid == "" {
			continue
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO ps_scheibe_classes (scheibe_id, class_id) VALUES ($1,$2)`, scheibeID, cid); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// SetScheibeClubs ersetzt die Vereins-Restriktion einer Scheibe (leer = alle
// Vereine), analog SetScheibeClasses.
func (s *Store) SetScheibeClubs(ctx context.Context, scheibeID string, clubIDs []string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM ps_scheibe_clubs WHERE scheibe_id=$1`, scheibeID); err != nil {
		return err
	}
	for _, cid := range clubIDs {
		if cid == "" {
			continue
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO ps_scheibe_clubs (scheibe_id, club_id) VALUES ($1,$2)`, scheibeID, cid); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) SetScheibeRequiredSets(ctx context.Context, scheibeID string, setIDs []string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM ps_scheibe_requires_set WHERE scheibe_id=$1`, scheibeID); err != nil {
		return err
	}
	for _, sid := range setIDs {
		if sid == "" {
			continue
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO ps_scheibe_requires_set (scheibe_id, required_set_id) VALUES ($1,$2)`, scheibeID, sid); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ----------------------------------------------------------------------------
// Store – Sets
// ----------------------------------------------------------------------------

func (s *Store) ListSets(ctx context.Context, preisschiessenID string) ([]PSSet, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, preisschiessen_id, name, price, active, sort_order, max_pro_teilnehmer
		FROM ps_sets WHERE preisschiessen_id=$1 ORDER BY sort_order, name`, preisschiessenID)
	if err != nil {
		return nil, err
	}
	var out []PSSet
	var ids []string
	for rows.Next() {
		var x PSSet
		if err := rows.Scan(&x.ID, &x.PreisschiessenID, &x.Name, &x.Price, &x.Active, &x.SortOrder, &x.MaxProTeilnehmer); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, x)
		ids = append(ids, x.ID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(out) == 0 {
		return out, nil
	}

	itemsBySet, err := s.loadSetItems(ctx, ids)
	if err != nil {
		return nil, err
	}
	classesBySet, err := s.loadSetClasses(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Items = itemsBySet[out[i].ID]
		out[i].ClassIDs = classesBySet[out[i].ID]
	}
	return out, nil
}

func (s *Store) loadSetItems(ctx context.Context, setIDs []string) (map[string][]PSSetItem, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT si.set_id, si.scheibe_id, sc.name, si.quantity
		FROM ps_set_items si
		JOIN ps_scheiben sc ON sc.id = si.scheibe_id
		WHERE si.set_id = ANY($1::uuid[])
		ORDER BY sc.sort_order, sc.name`, setIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]PSSetItem{}
	for rows.Next() {
		var setID string
		var it PSSetItem
		if err := rows.Scan(&setID, &it.ScheibeID, &it.ScheibeName, &it.Quantity); err != nil {
			return nil, err
		}
		out[setID] = append(out[setID], it)
	}
	return out, rows.Err()
}

func (s *Store) loadSetClasses(ctx context.Context, setIDs []string) (map[string][]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT set_id, class_id::text FROM ps_set_classes WHERE set_id = ANY($1::uuid[])`, setIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var setID, classID string
		if err := rows.Scan(&setID, &classID); err != nil {
			return nil, err
		}
		out[setID] = append(out[setID], classID)
	}
	return out, rows.Err()
}

func (s *Store) CreateSet(ctx context.Context, x PSSet) (string, error) {
	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO ps_sets (preisschiessen_id, name, price, active, sort_order, max_pro_teilnehmer)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
		x.PreisschiessenID, x.Name, x.Price, x.Active, x.SortOrder, x.MaxProTeilnehmer,
	).Scan(&id)
	return id, err
}

func (s *Store) UpdateSet(ctx context.Context, x PSSet) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE ps_sets SET name=$1, price=$2, active=$3, sort_order=$4, max_pro_teilnehmer=$5 WHERE id=$6`,
		x.Name, x.Price, x.Active, x.SortOrder, x.MaxProTeilnehmer, x.ID)
	return err
}

func (s *Store) DeleteSet(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM ps_sets WHERE id=$1`, id)
	return err
}

func (s *Store) SetSetItems(ctx context.Context, setID string, items []PSSetItem) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM ps_set_items WHERE set_id=$1`, setID); err != nil {
		return err
	}
	for _, it := range items {
		if it.ScheibeID == "" {
			continue
		}
		qty := it.Quantity
		if qty < 1 {
			qty = 1
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO ps_set_items (set_id, scheibe_id, quantity) VALUES ($1,$2,$3)`,
			setID, it.ScheibeID, qty); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) SetSetClasses(ctx context.Context, setID string, classIDs []string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM ps_set_classes WHERE set_id=$1`, setID); err != nil {
		return err
	}
	for _, cid := range classIDs {
		if cid == "" {
			continue
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO ps_set_classes (set_id, class_id) VALUES ($1,$2)`, setID, cid); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ----------------------------------------------------------------------------
// Store – Teilnehmer
// ----------------------------------------------------------------------------

// computeShooterClass ordnet einen Schützen anhand Geburtsjahr + Referenzjahr
// + Schießart einer Sportklasse zu (engster Altersbereich gewinnt). Gleiche
// Logik wie Store.RecalculateSportsClasses (store.go), hier parametrisiert
// über ein beliebiges Referenzjahr (Preisschießen-Ende) statt fest über das
// aktuelle Kalenderjahr, und über shooting_type statt fest type=0.
func (s *Store) computeShooterClass(ctx context.Context, tx pgx.Tx, shooterID string, referenceYear, shootingType int) (*string, error) {
	var gender string
	var byear *int
	if err := tx.QueryRow(ctx,
		`SELECT COALESCE(gender,''), EXTRACT(YEAR FROM birth_date)::int FROM shooters WHERE id=$1`,
		shooterID,
	).Scan(&gender, &byear); err != nil {
		return nil, err
	}
	if byear == nil {
		return nil, nil
	}
	var sexCode int
	switch gender {
	case "M":
		sexCode = 1
	case "W":
		sexCode = 0
	default:
		return nil, nil
	}
	age := referenceYear - *byear

	rows, err := tx.Query(ctx,
		`SELECT id, min_age, max_age, sex FROM shooter_classes WHERE type=$1`, shootingType)
	if err != nil {
		return nil, err
	}
	type classRow struct {
		id             string
		minAge, maxAge *int
		sex            *int
	}
	var classes []classRow
	for rows.Next() {
		var c classRow
		if err := rows.Scan(&c.id, &c.minAge, &c.maxAge, &c.sex); err != nil {
			rows.Close()
			return nil, err
		}
		classes = append(classes, c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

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
		return nil, nil
	}
	return &best.id, nil
}

func (s *Store) ListTeilnehmer(ctx context.Context, preisschiessenID, search string) ([]PSTeilnehmer, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT t.id, t.preisschiessen_id, t.shooter_id,
		       sh.last_name || ', ' || sh.first_name,
		       t.teilnehmer_nr, t.class_id::text, COALESCE(sc.name,''),
		       COALESCE(g.guthaben,0),
		       (SELECT COUNT(*) FROM ps_kauf_scheiben ks
		          JOIN ps_kaeufe k2 ON k2.id = ks.kauf_id
		         WHERE k2.teilnehmer_id = t.id AND k2.returned_at IS NULL),
		       t.created_at::text
		FROM ps_teilnehmer t
		JOIN shooters sh ON sh.id = t.shooter_id
		LEFT JOIN shooter_classes sc ON sc.id = t.class_id
		LEFT JOIN v_ps_guthaben g ON g.teilnehmer_id = t.id
		WHERE t.preisschiessen_id = $1
		  AND ($2 = '' OR name_beginnt(sh.last_name, sh.first_name, $2)
		               OR t.teilnehmer_nr::text = btrim($2))
		ORDER BY t.teilnehmer_nr`, preisschiessenID, search)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PSTeilnehmer
	for rows.Next() {
		var t PSTeilnehmer
		if err := rows.Scan(&t.ID, &t.PreisschiessenID, &t.ShooterID, &t.ShooterName,
			&t.TeilnehmerNr, &t.ClassID, &t.ClassName, &t.Guthaben, &t.ScheibenCount, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) GetTeilnehmer(ctx context.Context, id string) (PSTeilnehmer, error) {
	var t PSTeilnehmer
	err := s.pool.QueryRow(ctx, `
		SELECT t.id, t.preisschiessen_id, t.shooter_id,
		       sh.last_name || ', ' || sh.first_name,
		       t.teilnehmer_nr, t.class_id::text, COALESCE(sc.name,''),
		       COALESCE(g.guthaben,0),
		       (SELECT COUNT(*) FROM ps_kauf_scheiben ks
		          JOIN ps_kaeufe k2 ON k2.id = ks.kauf_id
		         WHERE k2.teilnehmer_id = t.id AND k2.returned_at IS NULL),
		       t.created_at::text
		FROM ps_teilnehmer t
		JOIN shooters sh ON sh.id = t.shooter_id
		LEFT JOIN shooter_classes sc ON sc.id = t.class_id
		LEFT JOIN v_ps_guthaben g ON g.teilnehmer_id = t.id
		WHERE t.id = $1`, id,
	).Scan(&t.ID, &t.PreisschiessenID, &t.ShooterID, &t.ShooterName,
		&t.TeilnehmerNr, &t.ClassID, &t.ClassName, &t.Guthaben, &t.ScheibenCount, &t.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, &httpError{code: 404, msg: "Teilnehmer nicht gefunden"}
	}
	return t, err
}

// ListKaufScheibenEinheiten liefert alle einzelnen gekauften Scheiben eines
// Teilnehmers (aus nicht zurückgegebenen Käufen) mit berechnetem Status.
func (s *Store) ListKaufScheibenEinheiten(ctx context.Context, teilnehmerID string) ([]PSKaufScheibeEinheit, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT ks.id, ks.kauf_id, ks.scheibe_id, sc.name, COALESCE(sc.target_color,''),
		       ks.serial_no, COALESCE(ks.physical_serial_no,''), ks.session_id::text,
		       l.lane_no, COALESCE(se.status::text, ''),
		       (SELECT COUNT(*) FROM shots sh WHERE sh.session_id = ks.session_id AND sh.status <> 'rejected'),
		       COALESCE(sr.shot_count, 0), d.match_shot_count,
		       COALESCE(ks.schiesstag_override, se.finished_at::date)::text, ks.ist_vor_nachschuss,
		       CASE WHEN ks.schiesstag_override IS NULL THEN to_char(se.finished_at, 'HH24:MI') END,
		       d.scoring_mode
		FROM ps_kauf_scheiben ks
		JOIN ps_kaeufe k ON k.id = ks.kauf_id
		JOIN ps_scheiben sc ON sc.id = ks.scheibe_id
		JOIN disciplines d ON d.id = sc.discipline_id
		LEFT JOIN sessions se ON se.id = ks.session_id
		LEFT JOIN lanes l ON l.id = se.lane_id
		LEFT JOIN v_session_results sr ON sr.session_id = ks.session_id
		WHERE k.teilnehmer_id = $1 AND k.returned_at IS NULL
		ORDER BY ks.serial_no`, teilnehmerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PSKaufScheibeEinheit
	for rows.Next() {
		var x PSKaufScheibeEinheit
		var anyShots, matchShots, required int
		var sessionStatus string
		if err := rows.Scan(&x.ID, &x.KaufID, &x.ScheibeID, &x.ScheibeName, &x.TargetColor, &x.SerialNo, &x.PhysicalSerialNo, &x.SessionID,
			&x.LaneNo, &sessionStatus, &anyShots, &matchShots, &required,
			&x.Schiesstag, &x.IstVorNachschuss, &x.SchiesstagTime, &x.ScoringMode); err != nil {
			return nil, err
		}
		x.ShotCount = matchShots
		x.RequiredShots = required
		x.Status = "gekauft"
		if anyShots > 0 {
			x.Status = "begonnen"
		}
		if required > 0 && matchShots >= required {
			x.Status = "beendet"
		}
		// "Scheibe abschließen" (Store.ScheibeAbschliessenAtLane) markiert die
		// Session als 'aborted' - zaehlt unabhaengig von der Schusszahl als
		// beendet (bewusster vorzeitiger Abschluss durch Schütze/Aufsicht).
		if sessionStatus == "aborted" {
			x.Status = "beendet"
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// PSAbweichenderWochentag ist eine Zeile der Pruefliste "abweichender
// Wochentag" (ListScheibenAbweichenderWochentag): eine bereits geschossene
// Kauf-Scheibe einer Vereinsabend-Saison, deren effektiver Schiesstag NICHT
// auf einen der konfigurierten Saison-Wochentage faellt und die noch nicht
// als Vor-/Nachschuss markiert wurde - der Admin soll sie per
// MarkVorNachschuss (oder SetSchiesstagOverride) einem korrekten Datum
// zuordnen, damit sie in die Jahreswertung einfliesst (oder sie bewusst so
// belassen, dann zaehlt sie einfach nicht).
type PSAbweichenderWochentag struct {
	KaufScheibeID string `json:"kauf_scheibe_id"`
	ScheibeName   string `json:"scheibe_name"`
	TeilnehmerID  string `json:"teilnehmer_id"`
	TeilnehmerNr  int    `json:"teilnehmer_nr"`
	Nachname      string `json:"nachname"`
	Vorname       string `json:"vorname"`
	Schiesstag    string `json:"schiesstag"` // effektiver Tag, YYYY-MM-DD
	// SchiesstagTime: Uhrzeit (HH:MM) des tatsaechlichen Schusszeitpunkts -
	// wie PSKaufScheibeEinheit.SchiesstagTime, nur bei manueller Datums-
	// korrektur (schiesstag_override) leer, da dann keine echte Uhrzeit
	// existiert.
	SchiesstagTime string `json:"schiesstag_time,omitempty"`
	Wochentag      int    `json:"wochentag"` // ISO 1=Mo..7=So
}

// ListScheibenAbweichenderWochentag liefert die Pruefliste fuer eine
// Vereinsabend-Saison (preisschiessen.kind='vereinsabend_saison') - leer bei
// jedem anderen Preisschiessen, da das Konzept "Saison-Wochentag" dort nicht
// existiert (saison_wochentage ist dann '{}', worueber sonst faelschlich
// JEDE Scheibe als "abweichend" erschiene).
func (s *Store) ListScheibenAbweichenderWochentag(ctx context.Context, preisschiessenID string) ([]PSAbweichenderWochentag, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT ks.id, sc.name, pt.id, pt.teilnehmer_nr, sh.last_name, sh.first_name,
		       COALESCE(ks.schiesstag_override, se.finished_at::date) AS tag,
		       ks.schiesstag_override IS NULL AS has_time, se.finished_at
		FROM ps_kauf_scheiben ks
		JOIN preisschiessen p ON p.id = ks.preisschiessen_id
		JOIN ps_kaeufe k      ON k.id = ks.kauf_id
		JOIN ps_teilnehmer pt ON pt.id = k.teilnehmer_id
		JOIN shooters sh      ON sh.id = pt.shooter_id
		JOIN ps_scheiben sc   ON sc.id = ks.scheibe_id
		JOIN sessions se      ON se.id = ks.session_id
		WHERE ks.preisschiessen_id = $1
		  AND p.kind = 'vereinsabend_saison'
		  AND NOT ks.ist_vor_nachschuss
		  AND NOT sc.auswertung_unsichtbar
		  AND (ks.schiesstag_override IS NOT NULL OR se.finished_at IS NOT NULL)
		  AND NOT (EXTRACT(ISODOW FROM COALESCE(ks.schiesstag_override, se.finished_at::date))::int = ANY(p.saison_wochentage))
		ORDER BY tag, pt.teilnehmer_nr`, preisschiessenID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PSAbweichenderWochentag{}
	for rows.Next() {
		var x PSAbweichenderWochentag
		var tag time.Time
		var hasTime bool
		var finishedAt *time.Time
		if err := rows.Scan(&x.KaufScheibeID, &x.ScheibeName, &x.TeilnehmerID, &x.TeilnehmerNr,
			&x.Nachname, &x.Vorname, &tag, &hasTime, &finishedAt); err != nil {
			return nil, err
		}
		x.Schiesstag = tag.Format("2006-01-02")
		x.Wochentag = isoWeekday(tag)
		if hasTime && finishedAt != nil {
			x.SchiesstagTime = finishedAt.Format("15:04")
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// pgExecer wird sowohl von *pgxpool.Pool als auch von pgx.Tx erfuellt -
// auditKaufScheibeChange kann so wahlweise direkt (autocommit) oder als Teil
// einer bereits offenen Transaktion aufgerufen werden.
type pgExecer interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
}

// kaufScheibeVorher: bisheriger effektiver Schiesstag (Korrektur oder Datum
// des Ergebnisses) und Vor-/Nachschuss-Markierung einer Kauf-Scheibe.
func kaufScheibeVorher(ctx context.Context, tx pgx.Tx, kaufScheibeID string) map[string]any {
	var override, sessionTag *string
	var vn bool
	if err := tx.QueryRow(ctx, `
		SELECT ks.schiesstag_override::text, ks.ist_vor_nachschuss,
		       (SELECT COALESCE(se.finished_at, se.started_at)::date::text FROM sessions se WHERE se.id = ks.session_id)
		FROM ps_kauf_scheiben ks WHERE ks.id = $1 FOR UPDATE`, kaufScheibeID,
	).Scan(&override, &vn, &sessionTag); err != nil {
		return map[string]any{}
	}
	m := map[string]any{"alt_vor_nachschuss": vn}
	switch {
	case override != nil:
		m["alter_schiesstag"] = *override
	case sessionTag != nil:
		m["alter_schiesstag"] = *sessionTag
	}
	return m
}

// auditKaufScheibeChange schreibt einen Audit-Log-Eintrag fuer eine der
// Admin-/Revisor-Aktionen an ps_kauf_scheiben (Migration 064) - session_id
// wird dabei mitgeschrieben, wenn die Kauf-Scheibe bereits eine Session hat
// (kann bei einer frisch gekauften, noch nicht geschossenen Scheibe fehlen).
func auditKaufScheibeChange(ctx context.Context, ex pgExecer, action, kaufScheibeID, actor string, sessionID *string, extra map[string]any) error {
	details := map[string]any{"kauf_scheibe_id": kaufScheibeID}
	if q := auditQuelle(ctx); q != "" {
		details["quelle"] = q
	}
	for k, v := range extra {
		details[k] = v
	}
	_, err := ex.Exec(ctx, `
		INSERT INTO audit_log (action, session_id, actor, details, ip)
		VALUES ($1::action_type, $2::uuid, $3, $4::jsonb, $5)`,
		action, sessionID, actor, details, auditIP(ctx))
	return err
}

// MarkVorNachschuss markiert eine Kauf-Scheibe als Vor-/Nachschuss fuer
// einen anderen Vereinsabend: setzt den effektiven Schiesstag auf
// neuerSchiesstag und deaktiviert damit fuer diesen Tag den
// Anwesenheitsbonus (siehe vereinsabend_wertungen.go computePunkteSaison) -
// unabhaengig davon, ob zusaetzlich ein Ring-/Teiler-Ergebnis vorliegt. Eine
// reine Datumskorrektur ohne diese Bedeutung ist SetSchiesstagOverride.
// UPDATE und Audit-Log-Eintrag laufen in einer Transaktion, damit kein
// unaufgezeichneter Zustandswechsel entstehen kann.
func (s *Store) MarkVorNachschuss(ctx context.Context, kaufScheibeID, neuerSchiesstag, actor string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	vorher := kaufScheibeVorher(ctx, tx, kaufScheibeID)
	var sessionID *string
	if err := tx.QueryRow(ctx, `
		UPDATE ps_kauf_scheiben SET schiesstag_override=$2::date, ist_vor_nachschuss=true
		WHERE id=$1 RETURNING session_id::text`, kaufScheibeID, neuerSchiesstag,
	).Scan(&sessionID); err != nil {
		return err
	}
	vorher["neuer_schiesstag"] = neuerSchiesstag
	if err := auditKaufScheibeChange(ctx, tx, "ps_kauf_scheibe_vor_nachschuss_marked", kaufScheibeID, actor,
		sessionID, vorher); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SetSchiesstagOverride korrigiert (fuer einen Admin/Revisor) den
// effektiven Schiesstag einer Kauf-Scheibe OHNE Vor-/Nachschuss-Bedeutung
// (z.B. ein falsch erfasstes Session-Datum) - der Anwesenheitsbonus bleibt
// dadurch unangetastet. neuerSchiesstag=nil setzt den Override zurueck (der
// echte Session-Zeitpunkt gilt dann wieder).
func (s *Store) SetSchiesstagOverride(ctx context.Context, kaufScheibeID string, neuerSchiesstag *string, actor string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	vorher := kaufScheibeVorher(ctx, tx, kaufScheibeID)
	var sessionID *string
	if err := tx.QueryRow(ctx, `
		UPDATE ps_kauf_scheiben SET schiesstag_override=$2::date
		WHERE id=$1 RETURNING session_id::text`, kaufScheibeID, neuerSchiesstag,
	).Scan(&sessionID); err != nil {
		return err
	}
	tag := "(zurueckgesetzt)"
	if neuerSchiesstag != nil {
		tag = *neuerSchiesstag
	}
	vorher["neuer_schiesstag"] = tag
	if err := auditKaufScheibeChange(ctx, tx, "ps_kauf_scheibe_schiesstag_corrected", kaufScheibeID, actor,
		sessionID, vorher); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ReassignKaufScheibeType aendert (fuer einen Admin/Revisor) die
// Scheiben-Zuordnung einer bereits gekauften/geschossenen Kauf-Scheibe -
// z.B. eine faelschlich der Jahreswertung zugeordnete Scheibe einer
// Trainings-Scheibe zuordnen oder umgekehrt. Kauf/Preis/Zahlungshistorie
// bleiben unveraendert, nur die fachliche Zuordnung aendert sich. Gilt
// gleichermassen fuer Preisschiessen wie Vereinsabend-Saison.
func (s *Store) ReassignKaufScheibeType(ctx context.Context, kaufScheibeID, newScheibeID, actor string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var oldScheibeID string
	var sessionID *string
	if err := tx.QueryRow(ctx, `
		SELECT scheibe_id, session_id::text FROM ps_kauf_scheiben WHERE id=$1 FOR UPDATE`,
		kaufScheibeID).Scan(&oldScheibeID, &sessionID); err != nil {
		return err
	}
	ct, err := tx.Exec(ctx, `
		UPDATE ps_kauf_scheiben ks SET scheibe_id=$2
		WHERE ks.id=$1 AND EXISTS (
			SELECT 1 FROM ps_scheiben sc WHERE sc.id=$2 AND sc.preisschiessen_id = ks.preisschiessen_id
		)`, kaufScheibeID, newScheibeID)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return errBadRequest("Ziel-Scheibe gehoert nicht zu diesem Preisschiessen")
	}
	var altName, neuName string
	_ = tx.QueryRow(ctx, `SELECT COALESCE((SELECT name FROM ps_scheiben WHERE id=$1),''),
	                             COALESCE((SELECT name FROM ps_scheiben WHERE id=$2),'')`,
		oldScheibeID, newScheibeID).Scan(&altName, &neuName)
	if err := auditKaufScheibeChange(ctx, tx, "ps_kauf_scheibe_reassigned", kaufScheibeID, actor,
		sessionID, map[string]any{"alte_scheibe_id": oldScheibeID, "neue_scheibe_id": newScheibeID,
			"alte_scheibe": altName, "neue_scheibe": neuName}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// createKaufEinheiten legt für einen Kauf die einzelnen Scheiben-Einheiten
// (mit fortlaufender Seriennummer je Preisschießen) an - eine Zeile je
// gekaufter Scheibe, bei Sets entsprechend der Stückzahl je enthaltener
// Scheibe. Muss innerhalb derselben Transaktion wie der ps_kaeufe-Insert
// laufen (atomarer Seriennummern-Zähler auf preisschiessen).
// createKaufEinheiten legt je gekaufter Scheibe eine ps_kauf_scheiben-Zeile
// an. physicalSerial (siehe migrations/056, CartItem.PhysicalSerial) wird
// nur gesetzt, wenn genau EINE Scheibe gekauft wird - bei einem Set mit
// mehreren Scheiben waere nicht eindeutig, welche der physischen Karte
// entspricht (Papier-Disziplinen sollten daher einzeln, nicht als Teil
// eines Mehrfach-Sets verkauft werden).
func (s *Store) createKaufEinheiten(ctx context.Context, tx pgx.Tx, preisschiessenID, kaufID string, scheibeIDs []string, physicalSerial string) error {
	n := len(scheibeIDs)
	if n == 0 {
		return nil
	}
	// Fortlaufende Vergabe (Einstellungen -> Papierscheiben): jede
	// Papierscheibe - auch innerhalb eines Sets - bekommt eine neue, noch
	// nicht verwendete Nummer; eine mitgeschickte Nummer wird ignoriert.
	mode, err := s.paperSerialMode(ctx, tx)
	if err != nil {
		return err
	}
	var autoSerial map[string]bool
	if mode == "fortlaufend" {
		physicalSerial = ""
		if autoSerial, err = paperScheibenIDs(ctx, tx, scheibeIDs); err != nil {
			return err
		}
	}
	if physicalSerial != "" && n != 1 {
		return errBadRequest("physische Seriennummer nur bei Einzelkauf einer Scheibe möglich (nicht bei Sets mit mehreren Scheiben)")
	}
	var startSerial int
	if err := tx.QueryRow(ctx, `
		UPDATE preisschiessen SET next_scheibe_serial = next_scheibe_serial + $2
		WHERE id = $1 RETURNING next_scheibe_serial - $2`,
		preisschiessenID, n,
	).Scan(&startSerial); err != nil {
		return err
	}
	for i, scheibeID := range scheibeIDs {
		var physSerialArg any
		if physicalSerial != "" {
			physSerialArg = physicalSerial
		} else if autoSerial[scheibeID] {
			if physSerialArg, err = nextPaperSerial(ctx, tx); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO ps_kauf_scheiben (preisschiessen_id, kauf_id, scheibe_id, serial_no, physical_serial_no)
			VALUES ($1,$2,$3,$4,$5)`,
			preisschiessenID, kaufID, scheibeID, startSerial+i, physSerialArg); err != nil {
			if isUniqueViolation(err) {
				return errBadRequest(fmt.Sprintf("Seriennummer %v wurde bereits vergeben", physSerialArg))
			}
			return err
		}
	}
	return nil
}

// CreateTeilnehmer meldet einen Schützen für ein Preisschießen an: berechnet
// die Sportklasse anhand des Preisschießen-Endes und vergibt atomar die
// nächste Teilnehmernummer (Zähler auf der preisschiessen-Zeile).
func (s *Store) CreateTeilnehmer(ctx context.Context, preisschiessenID, shooterID string) (PSTeilnehmer, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return PSTeilnehmer{}, err
	}
	defer tx.Rollback(ctx)

	var endsOn *time.Time
	var shootingType int
	if err := tx.QueryRow(ctx,
		`SELECT ends_on, shooting_type FROM preisschiessen WHERE id=$1`, preisschiessenID,
	).Scan(&endsOn, &shootingType); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PSTeilnehmer{}, &httpError{code: 404, msg: "Preisschießen nicht gefunden"}
		}
		return PSTeilnehmer{}, err
	}
	refYear := time.Now().Year()
	if endsOn != nil {
		refYear = endsOn.Year()
	}

	classIDPtr, err := s.computeShooterClass(ctx, tx, shooterID, refYear, shootingType)
	if err != nil {
		return PSTeilnehmer{}, err
	}
	classID := ""
	if classIDPtr != nil {
		classID = *classIDPtr
	}

	var nr int
	if err := tx.QueryRow(ctx, `
		UPDATE preisschiessen SET next_teilnehmer_nr = next_teilnehmer_nr + 1
		WHERE id=$1 RETURNING next_teilnehmer_nr - 1`, preisschiessenID,
	).Scan(&nr); err != nil {
		return PSTeilnehmer{}, err
	}

	var id string
	if err := tx.QueryRow(ctx, `
		INSERT INTO ps_teilnehmer (preisschiessen_id, shooter_id, teilnehmer_nr, class_id)
		VALUES ($1,$2,$3,NULLIF($4,'')::uuid) RETURNING id`,
		preisschiessenID, shooterID, nr, classID,
	).Scan(&id); err != nil {
		if isUniqueViolation(err) {
			return PSTeilnehmer{}, &httpError{code: 409, msg: "Schütze ist für dieses Preisschießen bereits angemeldet"}
		}
		return PSTeilnehmer{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return PSTeilnehmer{}, err
	}
	return s.GetTeilnehmer(ctx, id)
}

// RecalcTeilnehmerClasses berechnet für alle Teilnehmer eines Preisschießens
// die Klasse neu - z.B. nachdem bei einem Schützen nachträglich das
// Geburtsdatum gepflegt wurde, das bei der Anmeldung (CreateTeilnehmer) noch
// fehlte und die Klasse deshalb leer blieb. Referenzjahr und Schießart wie
// bei CreateTeilnehmer (Ende des Preisschießens, sonst aktuelles Jahr).
// Analog zu Store.RecalculateSportsClasses (Stammdaten/Mitglieder), aber je
// Preisschießen anhand von ps_teilnehmer.class_id statt shooters.sports_class.
func (s *Store) RecalcTeilnehmerClasses(ctx context.Context, preisschiessenID string) (RecalculateResult, error) {
	var res RecalculateResult

	var endsOn *time.Time
	var shootingType int
	if err := s.pool.QueryRow(ctx,
		`SELECT ends_on, shooting_type FROM preisschiessen WHERE id=$1`, preisschiessenID,
	).Scan(&endsOn, &shootingType); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return res, &httpError{code: 404, msg: "Preisschießen nicht gefunden"}
		}
		return res, err
	}
	refYear := time.Now().Year()
	if endsOn != nil {
		refYear = endsOn.Year()
	}

	type teilnehmerRow struct {
		id, shooterID string
	}
	rows, err := s.pool.Query(ctx,
		`SELECT id, shooter_id::text FROM ps_teilnehmer WHERE preisschiessen_id=$1`, preisschiessenID)
	if err != nil {
		return res, err
	}
	var list []teilnehmerRow
	for rows.Next() {
		var t teilnehmerRow
		if err := rows.Scan(&t.id, &t.shooterID); err != nil {
			rows.Close()
			return res, err
		}
		list = append(list, t)
	}
	if err := rows.Err(); err != nil {
		return res, err
	}
	rows.Close()

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return res, err
	}
	defer tx.Rollback(ctx)

	for _, t := range list {
		var gender string
		var byear *int
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(gender,''), EXTRACT(YEAR FROM birth_date)::int FROM shooters WHERE id=$1`,
			t.shooterID,
		).Scan(&gender, &byear); err != nil {
			return res, err
		}
		if (gender != "M" && gender != "W") || byear == nil {
			res.SkippedNoData++
			continue
		}
		classIDPtr, err := s.computeShooterClass(ctx, tx, t.shooterID, refYear, shootingType)
		if err != nil {
			return res, err
		}
		if classIDPtr == nil {
			res.SkippedNoMatch++
			continue
		}
		if _, err := tx.Exec(ctx,
			`UPDATE ps_teilnehmer SET class_id=$1 WHERE id=$2`, *classIDPtr, t.id,
		); err != nil {
			return res, err
		}
		res.Updated++
	}

	if err := tx.Commit(ctx); err != nil {
		return res, err
	}
	return res, nil
}

// ListAngebot liefert die für einen Teilnehmer aktuell kaufbaren Scheiben
// und Sets: aktiv, Klassen-Restriktion beachtet (keine Zeile = offen für
// alle), bei Scheiben zusätzlich standalone_erlaubt und Set-Gating
// (ps_scheibe_requires_set – mindestens eines der Sets muss aktuell,
// also nicht zurückgegeben, gekauft sein).
func (s *Store) ListAngebot(ctx context.Context, teilnehmerID string) ([]PSScheibe, []PSSet, error) {
	var preisschiessenID string
	var classID *string
	if err := s.pool.QueryRow(ctx,
		`SELECT preisschiessen_id, class_id::text FROM ps_teilnehmer WHERE id=$1`, teilnehmerID,
	).Scan(&preisschiessenID, &classID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, &httpError{code: 404, msg: "Teilnehmer nicht gefunden"}
		}
		return nil, nil, err
	}

	// Set-Voraussetzung (ps_scheibe_requires_set) wird hier bewusst NICHT
	// mehr rausgefiltert: seit dem 2-stufigen Warenkorb kann das
	// vorausgesetzte Set noch unbezahlt im Warenkorb liegen (also noch kein
	// ps_kaeufe-Eintrag existieren) - das Frontend entscheidet anhand von
	// required_set_ids zusammen mit dem eigenen Warenkorb, ob die Scheibe
	// gerade auswählbar ist. Serverseitig hart durchgesetzt wird die
	// Voraussetzung weiterhin beim tatsächlichen Buchen (Store.purchaseItem),
	// dort innerhalb derselben Transaktion wie ein evtl. mitgekauftes Set.
	scheibenRows, err := s.pool.Query(ctx, `
		SELECT sc.id, sc.preisschiessen_id, sc.name, sc.discipline_id, d.name, sc.price,
		       COALESCE(sc.target_color,''), sc.standalone_erlaubt, sc.active, sc.sort_order,
		       sc.max_pro_teilnehmer,
		       COALESCE((SELECT array_agg(required_set_id::text) FROM ps_scheibe_requires_set WHERE scheibe_id = sc.id), '{}'),
		       d.scoring_mode
		FROM ps_scheiben sc
		JOIN disciplines d ON d.id = sc.discipline_id
		WHERE sc.preisschiessen_id = $1
		  AND sc.active AND sc.standalone_erlaubt
		  AND (
		        NOT EXISTS (SELECT 1 FROM ps_scheibe_classes psc WHERE psc.scheibe_id = sc.id)
		        OR EXISTS (SELECT 1 FROM ps_scheibe_classes psc WHERE psc.scheibe_id = sc.id AND psc.class_id = $2)
		      )
		  AND (
		        NOT EXISTS (SELECT 1 FROM ps_scheibe_clubs pcl WHERE pcl.scheibe_id = sc.id)
		        OR EXISTS (SELECT 1 FROM ps_scheibe_clubs pcl WHERE pcl.scheibe_id = sc.id
		                     AND pcl.club_id = (SELECT sh.club_id FROM ps_teilnehmer t JOIN shooters sh ON sh.id = t.shooter_id WHERE t.id = $3))
		      )
		  AND (
		        sc.max_pro_teilnehmer IS NULL
		        OR (SELECT COUNT(*) FROM ps_kaeufe k WHERE k.teilnehmer_id = $3
		              AND k.typ = 'scheibe' AND k.scheibe_id = sc.id AND k.returned_at IS NULL)
		            < sc.max_pro_teilnehmer
		      )
		ORDER BY sc.sort_order, sc.name`, preisschiessenID, classID, teilnehmerID)
	if err != nil {
		return nil, nil, err
	}
	var scheiben []PSScheibe
	for scheibenRows.Next() {
		var x PSScheibe
		if err := scheibenRows.Scan(&x.ID, &x.PreisschiessenID, &x.Name, &x.DisciplineID, &x.DisciplineName,
			&x.Price, &x.TargetColor, &x.StandaloneErlaubt, &x.Active, &x.SortOrder, &x.MaxProTeilnehmer,
			&x.RequiredSetIDs, &x.ScoringMode); err != nil {
			scheibenRows.Close()
			return nil, nil, err
		}
		scheiben = append(scheiben, x)
	}
	if err := scheibenRows.Err(); err != nil {
		scheibenRows.Close()
		return nil, nil, err
	}
	scheibenRows.Close()

	setRows, err := s.pool.Query(ctx, `
		SELECT st.id, st.preisschiessen_id, st.name, st.price, st.active, st.sort_order,
		       st.max_pro_teilnehmer
		FROM ps_sets st
		WHERE st.preisschiessen_id = $1 AND st.active
		  AND (
		        NOT EXISTS (SELECT 1 FROM ps_set_classes psc WHERE psc.set_id = st.id)
		        OR EXISTS (SELECT 1 FROM ps_set_classes psc WHERE psc.set_id = st.id AND psc.class_id = $2)
		      )
		  -- vereinsbeschraenkte Scheiben im Set: alle muessen den Verein zulassen
		  AND NOT EXISTS (
		        SELECT 1 FROM ps_set_items si
		        WHERE si.set_id = st.id
		          AND EXISTS (SELECT 1 FROM ps_scheibe_clubs pcl WHERE pcl.scheibe_id = si.scheibe_id)
		          AND NOT EXISTS (SELECT 1 FROM ps_scheibe_clubs pcl WHERE pcl.scheibe_id = si.scheibe_id
		                            AND pcl.club_id = (SELECT sh.club_id FROM ps_teilnehmer t JOIN shooters sh ON sh.id = t.shooter_id WHERE t.id = $3))
		      )
		  AND (
		        st.max_pro_teilnehmer IS NULL
		        OR (SELECT COUNT(*) FROM ps_kaeufe k WHERE k.teilnehmer_id = $3
		              AND k.typ = 'set' AND k.set_id = st.id AND k.returned_at IS NULL)
		            < st.max_pro_teilnehmer
		      )
		ORDER BY st.sort_order, st.name`, preisschiessenID, classID, teilnehmerID)
	if err != nil {
		return nil, nil, err
	}
	var sets []PSSet
	var setIDs []string
	for setRows.Next() {
		var x PSSet
		if err := setRows.Scan(&x.ID, &x.PreisschiessenID, &x.Name, &x.Price, &x.Active, &x.SortOrder, &x.MaxProTeilnehmer); err != nil {
			setRows.Close()
			return nil, nil, err
		}
		sets = append(sets, x)
		setIDs = append(setIDs, x.ID)
	}
	if err := setRows.Err(); err != nil {
		setRows.Close()
		return nil, nil, err
	}
	setRows.Close()

	if len(setIDs) > 0 {
		itemsBySet, err := s.loadSetItems(ctx, setIDs)
		if err != nil {
			return nil, nil, err
		}
		for i := range sets {
			sets[i].Items = itemsBySet[sets[i].ID]
		}
	}

	return scheiben, sets, nil
}

func (s *Store) ListKonto(ctx context.Context, teilnehmerID string) ([]PSKauf, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT k.id, k.teilnehmer_id, k.typ, k.scheibe_id::text, k.set_id::text,
		       COALESCE(sc.name, st.name), k.preis,
		       k.purchased_at::text, k.returned_at::text,
		       COALESCE(ps.serials, ''), ps.printed_at::text, COALESCE(ps.print_count, 0)
		FROM ps_kaeufe k
		LEFT JOIN ps_scheiben sc ON sc.id = k.scheibe_id
		LEFT JOIN ps_sets st ON st.id = k.set_id
		LEFT JOIN LATERAL (
			SELECT string_agg(ks.physical_serial_no, ', ' ORDER BY ks.serial_no) AS serials,
			       max(ks.label_printed_at) AS printed_at,
			       min(ks.label_print_count) AS print_count
			FROM ps_kauf_scheiben ks
			WHERE ks.kauf_id = k.id AND ks.physical_serial_no IS NOT NULL
		) ps ON true
		WHERE k.teilnehmer_id = $1
		ORDER BY k.purchased_at DESC`, teilnehmerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PSKauf
	for rows.Next() {
		var k PSKauf
		if err := rows.Scan(&k.ID, &k.TeilnehmerID, &k.Typ, &k.ScheibeID, &k.SetID,
			&k.Name, &k.Preis, &k.PurchasedAt, &k.ReturnedAt,
			&k.PaperSerials, &k.LabelPrintedAt, &k.LabelPrintCount); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) BuchAufladung(ctx context.Context, teilnehmerID string, betrag float64, notiz string) error {
	if betrag <= 0 {
		return &httpError{code: 400, msg: "Betrag muss positiv sein"}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `
		INSERT INTO ps_guthaben_buchungen (teilnehmer_id, typ, betrag, notiz)
		VALUES ($1,'aufladung',$2,NULLIF($3,''))`, teilnehmerID, betrag, notiz); err != nil {
		return err
	}
	if err := auditKasse(ctx, tx, "aufladung", teilnehmerID, betrag, nil, notiz); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// purchaseItem prüft Verfügbarkeit (aktiv, Klasse, standalone/Gating,
// Kauflimit je Teilnehmer; das Tageslimit max_pro_tag gilt nur fürs
// Schießen, siehe checkTageslimitSchiessen) einer einzelnen Warenkorb-Position, legt den ps_kaeufe-Eintrag
// samt Scheiben-Einheiten an und gibt dessen Preis zurück - bucht aber NOCH
// KEINE Guthaben-Belastung (das übernimmt der Aufrufer für den ganzen
// Warenkorb auf einmal, siehe purchaseItems). Muss innerhalb einer
// Transaktion laufen, da Preis, Verfügbarkeit und Limit-Zählung sich sonst
// zwischen mehreren Positionen desselben Warenkorbs widersprechen könnten.
func (s *Store) purchaseItem(ctx context.Context, tx pgx.Tx, teilnehmerID, preisschiessenID string, item CartItem) (string, float64, error) {
	var preis float64
	var err error
	if item.ohnePruefung && item.Typ == "scheibe" {
		err = tx.QueryRow(ctx, `SELECT price FROM ps_scheiben WHERE id = $1 AND preisschiessen_id = $2`,
			item.ScheibeID, preisschiessenID).Scan(&preis)
	} else if item.Typ == "scheibe" {
		err = tx.QueryRow(ctx, `
			SELECT sc.price FROM ps_scheiben sc
			WHERE sc.id = $1 AND sc.active AND sc.standalone_erlaubt
			  AND (
			        NOT EXISTS (SELECT 1 FROM ps_scheibe_classes psc WHERE psc.scheibe_id = sc.id)
			        OR EXISTS (
			             SELECT 1 FROM ps_scheibe_classes psc
			             JOIN ps_teilnehmer t ON t.id = $2
			             WHERE psc.scheibe_id = sc.id AND psc.class_id = t.class_id
			           )
			      )
			  AND (
			        NOT EXISTS (SELECT 1 FROM ps_scheibe_clubs pcl WHERE pcl.scheibe_id = sc.id)
			        OR EXISTS (SELECT 1 FROM ps_scheibe_clubs pcl WHERE pcl.scheibe_id = sc.id
			                     AND pcl.club_id = (SELECT sh.club_id FROM ps_teilnehmer t JOIN shooters sh ON sh.id = t.shooter_id WHERE t.id = $2))
			      )
			  AND (
			        NOT EXISTS (SELECT 1 FROM ps_scheibe_requires_set r WHERE r.scheibe_id = sc.id)
			        OR EXISTS (
			             SELECT 1 FROM ps_scheibe_requires_set r
			             JOIN ps_kaeufe k ON k.set_id = r.required_set_id
			                              AND k.teilnehmer_id = $2 AND k.returned_at IS NULL
			             WHERE r.scheibe_id = sc.id
			           )
			      )
			  AND (
			        sc.max_pro_teilnehmer IS NULL
			        OR (SELECT COUNT(*) FROM ps_kaeufe k WHERE k.teilnehmer_id = $2
			              AND k.typ = 'scheibe' AND k.scheibe_id = sc.id AND k.returned_at IS NULL)
			            < sc.max_pro_teilnehmer
			      )
`, item.ScheibeID, teilnehmerID).Scan(&preis)
	} else {
		err = tx.QueryRow(ctx, `
			SELECT st.price FROM ps_sets st
			WHERE st.id = $1 AND st.active
			  AND (
			        NOT EXISTS (SELECT 1 FROM ps_set_classes psc WHERE psc.set_id = st.id)
			        OR EXISTS (
			             SELECT 1 FROM ps_set_classes psc
			             JOIN ps_teilnehmer t ON t.id = $2
			             WHERE psc.set_id = st.id AND psc.class_id = t.class_id
			           )
			      )
			  -- vereinsbeschraenkte Scheiben im Set: alle muessen den Verein zulassen
			  AND NOT EXISTS (
			        SELECT 1 FROM ps_set_items si
			        WHERE si.set_id = st.id
			          AND EXISTS (SELECT 1 FROM ps_scheibe_clubs pcl WHERE pcl.scheibe_id = si.scheibe_id)
			          AND NOT EXISTS (SELECT 1 FROM ps_scheibe_clubs pcl WHERE pcl.scheibe_id = si.scheibe_id
			                            AND pcl.club_id = (SELECT sh.club_id FROM ps_teilnehmer t JOIN shooters sh ON sh.id = t.shooter_id WHERE t.id = $2))
			      )
			  AND (
			        st.max_pro_teilnehmer IS NULL
			        OR (SELECT COUNT(*) FROM ps_kaeufe k WHERE k.teilnehmer_id = $2
			              AND k.typ = 'set' AND k.set_id = st.id AND k.returned_at IS NULL)
			            < st.max_pro_teilnehmer
			      )`, item.SetID, teilnehmerID).Scan(&preis)
	}
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", 0, &httpError{code: 400, msg: "Nicht verfügbar (Klasse, Verein, Set-Voraussetzung, Kauflimit erreicht oder inaktiv)"}
		}
		return "", 0, err
	}

	var kaufID string
	var scheibeIDs []string
	if item.Typ == "scheibe" {
		err = tx.QueryRow(ctx, `
			INSERT INTO ps_kaeufe (teilnehmer_id, typ, scheibe_id, preis)
			VALUES ($1,'scheibe',$2,$3) RETURNING id`, teilnehmerID, item.ScheibeID, preis).Scan(&kaufID)
		scheibeIDs = []string{item.ScheibeID}
	} else {
		err = tx.QueryRow(ctx, `
			INSERT INTO ps_kaeufe (teilnehmer_id, typ, set_id, preis)
			VALUES ($1,'set',$2,$3) RETURNING id`, teilnehmerID, item.SetID, preis).Scan(&kaufID)
		if err == nil {
			itemRows, iErr := tx.Query(ctx,
				`SELECT scheibe_id, quantity FROM ps_set_items WHERE set_id=$1`, item.SetID)
			if iErr != nil {
				return "", 0, iErr
			}
			for itemRows.Next() {
				var scID string
				var qty int
				if sErr := itemRows.Scan(&scID, &qty); sErr != nil {
					itemRows.Close()
					return "", 0, sErr
				}
				for i := 0; i < qty; i++ {
					scheibeIDs = append(scheibeIDs, scID)
				}
			}
			if iErr := itemRows.Err(); iErr != nil {
				itemRows.Close()
				return "", 0, iErr
			}
			itemRows.Close()
		}
	}
	if err != nil {
		return "", 0, err
	}

	// Papier-Disziplin verlangt zwingend die physische Seriennummer -
	// serverseitig durchgesetzt, nicht nur als UI-Hinweis (siehe
	// migrations/055/056, Konzept .claude/plans/wise-scribbling-abelson.md).
	if item.Typ == "scheibe" && item.PhysicalSerial == "" {
		var scoringMode string
		if err := tx.QueryRow(ctx, `
			SELECT d.scoring_mode FROM ps_scheiben sc JOIN disciplines d ON d.id = sc.discipline_id
			WHERE sc.id = $1`, item.ScheibeID).Scan(&scoringMode); err != nil {
			return "", 0, err
		}
		mode, err := s.paperSerialMode(ctx, tx)
		if err != nil {
			return "", 0, err
		}
		if scoringMode == "papier" && mode != "fortlaufend" {
			return "", 0, errBadRequest("Seriennummer der Papierscheibe erforderlich")
		}
	}

	if err := s.createKaufEinheiten(ctx, tx, preisschiessenID, kaufID, scheibeIDs, item.PhysicalSerial); err != nil {
		return "", 0, err
	}
	return kaufID, preis, nil
}

// purchaseItems bucht mehrere Warenkorb-Positionen nacheinander (jede prüft
// Verfügbarkeit/Limit erneut gegen den zwischenzeitlichen Stand innerhalb
// derselben Transaktion) und schreibt je Position eine 'kauf'-Buchung ins
// Guthaben-Ledger. Gibt die entstandenen Kauf-IDs und die Gesamtsumme
// zurück; der Guthaben-Check (reicht es, darf es ins Minus) obliegt dem
// Aufrufer (Store.Bezahlen).
func (s *Store) purchaseItems(ctx context.Context, tx pgx.Tx, teilnehmerID, preisschiessenID string, items []CartItem) ([]string, float64, error) {
	// Sets zuerst buchen, dann Scheiben (stabil, sonst bleibt jeweils die
	// Reihenfolge erhalten): eine Scheibe, deren Set-Voraussetzung im selben
	// Warenkorb liegt, aber (weil zuerst in den Warenkorb gelegt) vor dem
	// Set im items-Array steht, würde sonst faelschlich als nicht verfügbar
	// abgelehnt - purchaseItem prüft die Voraussetzung per Datenbankabfrage
	// innerhalb dieser Transaktion, sieht also nur bereits zuvor in
	// DERSELBEN Schleife gebuchte Sets.
	ordered := make([]CartItem, 0, len(items))
	for _, item := range items {
		if item.Typ == "set" {
			ordered = append(ordered, item)
		}
	}
	for _, item := range items {
		if item.Typ != "set" {
			ordered = append(ordered, item)
		}
	}

	var kaufIDs []string
	var total float64
	for _, item := range ordered {
		kaufID, preis, err := s.purchaseItem(ctx, tx, teilnehmerID, preisschiessenID, item)
		if err != nil {
			return nil, 0, err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO ps_guthaben_buchungen (teilnehmer_id, typ, betrag, kauf_id)
			VALUES ($1,'kauf',$2,$3)`, teilnehmerID, -preis, kaufID); err != nil {
			return nil, 0, err
		}
		if err := auditKasse(ctx, tx, "kauf", teilnehmerID, -preis, &kaufID, ""); err != nil {
			return nil, 0, err
		}
		kaufIDs = append(kaufIDs, kaufID)
		total += preis
	}
	return kaufIDs, total, nil
}

// Ruckgabe storniert einen Kauf vollständig (nur ganze Sets bzw. einzeln
// gekaufte Scheiben – keine Teilrückgabe aus einem Set) und erstattet den
// Kaufpreis dem Guthaben.
func (s *Store) Ruckgabe(ctx context.Context, kaufID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var teilnehmerID string
	var preis float64
	var returnedAt *time.Time
	if err := tx.QueryRow(ctx,
		`SELECT teilnehmer_id, preis, returned_at FROM ps_kaeufe WHERE id=$1`, kaufID,
	).Scan(&teilnehmerID, &preis, &returnedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return &httpError{code: 404, msg: "Kauf nicht gefunden"}
		}
		return err
	}
	if returnedAt != nil {
		return &httpError{code: 400, msg: "Bereits zurückgegeben"}
	}

	var angeschossen bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
		  SELECT 1 FROM ps_kauf_scheiben ks
		  WHERE ks.kauf_id = $1 AND ks.session_id IS NOT NULL
		    AND EXISTS (SELECT 1 FROM shots sh WHERE sh.session_id = ks.session_id AND sh.status <> 'rejected')
		)`, kaufID).Scan(&angeschossen); err != nil {
		return err
	}
	if angeschossen {
		return &httpError{code: 400, msg: "Bereits beschossen – keine Rückgabe mehr möglich"}
	}

	if _, err := tx.Exec(ctx, `UPDATE ps_kaeufe SET returned_at = now() WHERE id=$1`, kaufID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM ps_kauf_scheiben WHERE kauf_id=$1`, kaufID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO ps_guthaben_buchungen (teilnehmer_id, typ, betrag, kauf_id)
		VALUES ($1,'rueckgabe',$2,$3)`, teilnehmerID, preis, kaufID); err != nil {
		return err
	}
	if err := auditKasse(ctx, tx, "rueckgabe", teilnehmerID, preis, &kaufID, ""); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// findAssignableEinheit wählt für einen Teilnehmer + Scheiben-Typ die
// konkrete Scheiben-Einheit, die einem Stand zugewiesen werden soll: eine
// bereits begonnene Einheit (Session mit Schüssen, aber noch nicht
// abgeschlossen) hat immer Vorrang, damit ein Schütze eine unterbrochene
// Scheibe fortsetzt statt eine neue zu beginnen. Gibt es keine begonnene,
// wird die erste noch nicht begonnene gekaufte Einheit gewählt (aufsteigend
// nach Seriennummer, siehe ListKaufScheibenEinheiten).
func (s *Store) findAssignableEinheit(ctx context.Context, teilnehmerID, scheibeID string) (PSKaufScheibeEinheit, error) {
	alle, err := s.ListKaufScheibenEinheiten(ctx, teilnehmerID)
	if err != nil {
		return PSKaufScheibeEinheit{}, err
	}
	var begonnen, gekauft *PSKaufScheibeEinheit
	for i := range alle {
		if alle[i].ScheibeID != scheibeID {
			continue
		}
		switch alle[i].Status {
		case "begonnen":
			if begonnen == nil {
				begonnen = &alle[i]
			}
		case "gekauft":
			if gekauft == nil {
				gekauft = &alle[i]
			}
		}
	}
	if begonnen != nil {
		return *begonnen, nil
	}
	if gekauft != nil {
		return *gekauft, nil
	}
	return PSKaufScheibeEinheit{}, &httpError{code: 400,
		msg: "Keine passende Scheibe verfügbar (alle bereits abgeschlossen oder keine gekauft)"}
}

// checkTageslimitSchiessen setzt ps_scheiben.max_pro_tag durch: je Teilnehmer
// und Scheibe dürfen an einem Schießtag höchstens so viele Einheiten
// beschossen werden. Das Limit gilt nur fürs Schießen, nicht fürs Kaufen
// (Sets mit vielen Einheiten, mehrere Einzelscheiben im Warenkorb). Gezählt
// werden Einheiten mit echten Schüssen (Session begonnen), Schießtag wie
// überall COALESCE(schiesstag_override, Abschluss- bzw. Beginn-Datum);
// ausgenommen die gerade zugewiesene Einheit selbst. Eine bereits begonnene
// Einheit darf immer weitergeschossen werden (Aufrufer prüft nur neue).
func (s *Store) checkTageslimitSchiessen(ctx context.Context, teilnehmerID, scheibeID, ownKaufScheibeID string) error {
	var name string
	var limit *int
	var heute int
	err := s.pool.QueryRow(ctx, `
		SELECT sc.name, sc.max_pro_tag,
		       (SELECT COUNT(*) FROM ps_kauf_scheiben ks
		          JOIN ps_kaeufe k ON k.id = ks.kauf_id
		          JOIN sessions se ON se.id = ks.session_id
		         WHERE k.teilnehmer_id = $1 AND ks.scheibe_id = sc.id AND k.returned_at IS NULL
		           AND ks.id <> $3::uuid AND se.started_at IS NOT NULL
		           AND COALESCE(ks.schiesstag_override,
		                        (COALESCE(se.finished_at, se.started_at) AT TIME ZONE 'Europe/Berlin')::date)
		               = (now() AT TIME ZONE 'Europe/Berlin')::date)
		FROM ps_scheiben sc WHERE sc.id = $2`, teilnehmerID, scheibeID, ownKaufScheibeID).Scan(&name, &limit, &heute)
	if err != nil {
		return err
	}
	if limit != nil && heute >= *limit {
		return &httpError{code: 400, msg: fmt.Sprintf(
			"%s: höchstens %d pro Tag schießen – heute bereits %d beschossen", name, *limit, heute)}
	}
	return nil
}

// AssignTeilnehmerLane weist einen Teilnehmer einem Stand zu: die Aufsicht
// wählt nur den Scheiben-TYP, nicht die einzelne (nummerierte) Einheit -
// diese wird über findAssignableEinheit automatisch bestimmt. Hat die
// gewählte Einheit bereits eine Session (weil begonnen, oder zuvor einem
// Stand zugewiesen aber noch nicht beschossen), wird diese Session an den
// neuen Stand umgehängt (wie ein Standwechsel); sonst wird ganz normal über
// Store.AssignLane eine neue Session angelegt.
func (s *Store) AssignTeilnehmerLane(ctx context.Context, teilnehmerID, scheibeID string, laneNo int) (string, error) {
	einheit, err := s.findAssignableEinheit(ctx, teilnehmerID, scheibeID)
	if err != nil {
		return "", err
	}
	if einheit.Status != "begonnen" {
		if err := s.checkTageslimitSchiessen(ctx, teilnehmerID, scheibeID, einheit.ID); err != nil {
			return "", err
		}
	}

	if einheit.SessionID != nil {
		var status string
		err := s.pool.QueryRow(ctx,
			`SELECT status::text FROM sessions WHERE id=$1`, *einheit.SessionID,
		).Scan(&status)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", err
		}
		active := err == nil &&
			(status == "assigned" || status == "sighting" || status == "match" || status == "paused")
		// "begonnen" heisst: es wurden bereits echte Schuesse abgegeben (siehe
		// ListKaufScheibenEinheiten) - auch wenn die Session zwischenzeitlich
		// per "Stand freigeben" auf 'finished' gesetzt wurde. Beim erneuten
		// Waehlen derselben Scheibe muss diese Session reaktiviert statt
		// verworfen werden, sonst gehen die bisherigen Schuesse aus Sicht des
		// Schuetzen "verloren" (neue leere Session, alte Einheit faellt auf
		// "gekauft" zurueck).
		resumable := !active && einheit.Status == "begonnen"

		if active || resumable {
			if resumable {
				if _, err := s.pool.Exec(ctx,
					`UPDATE sessions SET status='assigned', finished_at=NULL WHERE id=$1`,
					*einheit.SessionID,
				); err != nil {
					return "", err
				}
			}
			var laneID string
			if err := s.pool.QueryRow(ctx,
				`SELECT id FROM lanes WHERE lane_no=$1 AND active`, laneNo,
			).Scan(&laneID); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return "", errNotFound(fmt.Sprintf("Stand %d nicht gefunden", laneNo))
				}
				return "", err
			}
			var busy int
			if err := s.pool.QueryRow(ctx, `
				SELECT COUNT(*) FROM sessions
				WHERE lane_id=$1 AND status IN ('assigned','sighting','match','paused') AND id <> $2`,
				laneID, *einheit.SessionID,
			).Scan(&busy); err != nil {
				return "", err
			}
			if busy > 0 {
				return "", ErrLaneBusy
			}
			if err := s.TransferSession(ctx, *einheit.SessionID, laneNo); err != nil {
				return "", err
			}
			return *einheit.SessionID, nil
		}

		// Verknuepfte Session existiert nicht mehr oder ist nicht mehr aktiv
		// und hat keine echten Schuesse (z.B. annulliert/beendet, ohne dass
		// ein Schuss fiel - die Scheibe zeigt dann weiterhin Status
		// "gekauft"): veraltete Verknuepfung loesen und wie eine noch nie
		// zugewiesene Scheibe behandeln (unten wird eine frische Session
		// angelegt).
		if _, err := s.pool.Exec(ctx,
			`UPDATE ps_kauf_scheiben SET session_id=NULL WHERE id=$1`, einheit.ID,
		); err != nil {
			return "", err
		}
	}

	var shooterID string
	if err := s.pool.QueryRow(ctx, `
		SELECT sh.id FROM ps_teilnehmer t JOIN shooters sh ON sh.id = t.shooter_id WHERE t.id=$1`,
		teilnehmerID,
	).Scan(&shooterID); err != nil {
		return "", err
	}

	var disciplineID string
	if err := s.pool.QueryRow(ctx,
		`SELECT discipline_id FROM ps_scheiben WHERE id=$1`, scheibeID,
	).Scan(&disciplineID); err != nil {
		return "", err
	}

	sessionID, err := s.AssignLaneSelfService(ctx, laneNo, shooterID, disciplineID, "")
	if err != nil {
		return "", err
	}

	if _, err := s.pool.Exec(ctx,
		`UPDATE ps_kauf_scheiben SET session_id=$1 WHERE id=$2`, sessionID, einheit.ID,
	); err != nil {
		return "", err
	}
	// Starterlisten-Name fuer den gs26-Export (siehe gs26/backend/copy_*_pg.py) -
	// grenzt Sessions dieses Preisschiessens von anderen Veranstaltungen ab,
	// analog zu Meytons Starterliste/STARTERLISTEN.
	if _, err := s.pool.Exec(ctx, `
		UPDATE sessions SET list_name = (
			SELECT p.name FROM ps_teilnehmer t
			JOIN preisschiessen p ON p.id = t.preisschiessen_id
			WHERE t.id = $2
		) WHERE id = $1`, sessionID, teilnehmerID,
	); err != nil {
		return "", err
	}
	return sessionID, nil
}

// ----------------------------------------------------------------------------
// Standzuweisung ohne Scheibenauswahl (ps_lane_pending): die Aufsicht weist
// nur den Stand zu, die Scheibenauswahl trifft der Schütze selbst am
// Stand-PC (siehe ChooseScheibeAtLane weiter unten).
// ----------------------------------------------------------------------------

// AssignTeilnehmerLanePending weist einen Teilnehmer einem Stand zu, ohne
// eine Scheibe festzulegen - das übernimmt der Schütze am Stand-PC.
func (s *Store) AssignTeilnehmerLanePending(ctx context.Context, teilnehmerID string, laneNo int) error {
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

	var busy int
	if err := tx.QueryRow(ctx, `
		SELECT COUNT(*) FROM sessions
		WHERE lane_id=$1 AND status IN ('assigned','sighting','match','paused')`,
		laneID).Scan(&busy); err != nil {
		return err
	}
	if busy > 0 {
		return ErrLaneBusy
	}

	var existingTid *string
	if err := tx.QueryRow(ctx,
		`SELECT teilnehmer_id::text FROM ps_lane_pending WHERE lane_id=$1 FOR UPDATE`,
		laneID).Scan(&existingTid); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if existingTid != nil && *existingTid != teilnehmerID {
		return ErrLaneBusy
	}

	if _, err := tx.Exec(ctx,
		`DELETE FROM ps_lane_pending WHERE teilnehmer_id=$1 AND lane_id<>$2`,
		teilnehmerID, laneID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO ps_lane_pending (lane_id, teilnehmer_id) VALUES ($1,$2)
		ON CONFLICT (lane_id) DO UPDATE SET teilnehmer_id = EXCLUDED.teilnehmer_id, created_at = now()`,
		laneID, teilnehmerID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ----------------------------------------------------------------------------
// Standzuweisung ohne Teilnehmer (ps_lane_selfservice): die Aufsicht
// reserviert nur den Stand für ein Preisschießen, der Teilnehmer sucht und
// wählt sich selbst am Stand-PC aus (siehe SearchTeilnehmerForSelfServiceLane/
// SelectTeilnehmerAtLane). Bleibt über mehrere Teilnehmer-Durchgänge hinweg
// bestehen - "Stand freigeben" (FreeLane) räumt nur den jeweils aktuellen
// Teilnehmer ab, siehe Kommentar bei ps_lane_selfservice (migrations/047).
// ----------------------------------------------------------------------------

// AssignPreisschiessenSelfServiceToLane reserviert einen Stand für
// Selbstbedienung in einem Preisschießen, ohne einen Teilnehmer festzulegen.
func (s *Store) AssignPreisschiessenSelfServiceToLane(ctx context.Context, preisschiessenID string, laneNo int) error {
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

	var busy int
	if err := tx.QueryRow(ctx, `
		SELECT COUNT(*) FROM sessions
		WHERE lane_id=$1 AND status IN ('assigned','sighting','match','paused')`,
		laneID).Scan(&busy); err != nil {
		return err
	}
	if busy > 0 {
		return ErrLaneBusy
	}
	var pendingBusy int
	if err := tx.QueryRow(ctx,
		`SELECT COUNT(*) FROM ps_lane_pending WHERE lane_id=$1`, laneID,
	).Scan(&pendingBusy); err != nil {
		return err
	}
	if pendingBusy > 0 {
		return ErrLaneBusy
	}

	// Schon fuer ein anderes Preisschiessen oder einen Wettkampf reserviert?
	// Dann nicht stillschweigend umhaengen (frueher ON CONFLICT DO UPDATE).
	tag, err := tx.Exec(ctx, `
		INSERT INTO ps_lane_selfservice (lane_id, preisschiessen_id) VALUES ($1,$2)
		ON CONFLICT (lane_id) DO UPDATE SET created_at = now()
		WHERE ps_lane_selfservice.preisschiessen_id = EXCLUDED.preisschiessen_id`,
		laneID, preisschiessenID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrLaneBusy
	}
	return tx.Commit(ctx)
}

// SelectTeilnehmerAtLane: der Teilnehmer wählt sich selbst an einem für
// Selbstbedienung reservierten Stand aus (siehe
// SearchTeilnehmerForSelfServiceLane) - ab hier läuft alles wie bei einer
// Büro-Zuweisung weiter (AssignTeilnehmerLanePending, Scheibenwahl usw.).
func (s *Store) SelectTeilnehmerAtLane(ctx context.Context, laneNo int, teilnehmerID string) error {
	var selfServicePSID string
	if err := s.pool.QueryRow(ctx, `
		SELECT lsv.preisschiessen_id::text FROM ps_lane_selfservice lsv
		JOIN lanes l ON l.id = lsv.lane_id
		WHERE l.lane_no=$1 AND lsv.preisschiessen_id IS NOT NULL`, laneNo,
	).Scan(&selfServicePSID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return &httpError{code: 400, msg: "Stand ist nicht für Selbstbedienung reserviert"}
		}
		return err
	}

	t, err := s.GetTeilnehmer(ctx, teilnehmerID)
	if err != nil {
		return err
	}
	if t.PreisschiessenID != selfServicePSID {
		return &httpError{code: 400, msg: "Teilnehmer gehört nicht zu diesem Preisschießen"}
	}
	return s.AssignTeilnehmerLanePending(ctx, teilnehmerID, laneNo)
}

// LeaveSelfServiceMode beendet den Selbstbedienungsmodus eines Stands
// komplett (räumt zunächst einen evtl. gerade laufenden Teilnehmer/Session
// wie FreeLane ab, danach die ps_lane_selfservice-Reservierung selbst).
func (s *Store) LeaveSelfServiceMode(ctx context.Context, laneNo int) error {
	if err := s.FreeLane(ctx, laneNo); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `
		DELETE FROM ps_lane_selfservice
		WHERE lane_id = (SELECT id FROM lanes WHERE lane_no=$1)`, laneNo)
	return err
}

// PSSelfServiceTeilnehmer ist die schlanke Projektion für die
// Stand-PC-Selbstauswahl - bewusst ohne Finanzdaten (Guthaben etc.), da dies
// auf einem öffentlich zugänglichen Touchscreen läuft.
type PSSelfServiceTeilnehmer struct {
	TeilnehmerID string `json:"teilnehmer_id"`
	TeilnehmerNr int    `json:"teilnehmer_nr"`
	ShooterName  string `json:"shooter_name"`
}

// SearchTeilnehmerForSelfServiceLane sucht Teilnehmer innerhalb des für
// diesen Stand reservierten Preisschießens (siehe ps_lane_selfservice) -
// nach Teilnehmernummer, Passnummer oder Name, analog preisanzeige/site.go handleSuche.
func (s *Store) SearchTeilnehmerForSelfServiceLane(ctx context.Context, laneNo int, q string) ([]PSSelfServiceTeilnehmer, error) {
	var preisschiessenID string
	if err := s.pool.QueryRow(ctx, `
		SELECT lsv.preisschiessen_id::text FROM ps_lane_selfservice lsv
		JOIN lanes l ON l.id = lsv.lane_id
		WHERE l.lane_no=$1 AND lsv.preisschiessen_id IS NOT NULL`, laneNo,
	).Scan(&preisschiessenID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, &httpError{code: 400, msg: "Stand ist nicht für Selbstbedienung reserviert"}
		}
		return nil, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT t.id, t.teilnehmer_nr, sh.last_name || ', ' || sh.first_name
		FROM ps_teilnehmer t JOIN shooters sh ON sh.id = t.shooter_id
		WHERE t.preisschiessen_id = $1
		  AND (name_beginnt(sh.last_name, sh.first_name, $2)
		               OR t.teilnehmer_nr::text = btrim($2)
		               OR sh.pass_no = btrim($2))
		ORDER BY t.teilnehmer_nr LIMIT 20`, preisschiessenID, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PSSelfServiceTeilnehmer{}
	for rows.Next() {
		var x PSSelfServiceTeilnehmer
		if err := rows.Scan(&x.TeilnehmerID, &x.TeilnehmerNr, &x.ShooterName); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// ClearTeilnehmerLanePending hebt eine Standzuweisung wieder auf (bevor der
// Schütze eine Scheibe gewählt hat).
func (s *Store) ClearTeilnehmerLanePending(ctx context.Context, teilnehmerID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM ps_lane_pending WHERE teilnehmer_id=$1`, teilnehmerID)
	return err
}

// ListPendingLanes liefert alle wartenden Standzuweisungen (für die
// Büro-Übersicht, damit belegte Stände nicht doppelt vergeben werden).
func (s *Store) ListPendingLanes(ctx context.Context) ([]PSPendingLane, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT l.lane_no, lp.teilnehmer_id, t.teilnehmer_nr,
		       sh.last_name || ', ' || sh.first_name
		FROM ps_lane_pending lp
		JOIN lanes l ON l.id = lp.lane_id
		JOIN ps_teilnehmer t ON t.id = lp.teilnehmer_id
		JOIN shooters sh ON sh.id = t.shooter_id
		ORDER BY l.lane_no`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PSPendingLane
	for rows.Next() {
		var p PSPendingLane
		if err := rows.Scan(&p.LaneNo, &p.TeilnehmerID, &p.TeilnehmerNr, &p.ShooterName); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// psLaneState beschreibt, was an einem Stand aus Preisschießen-Sicht gerade
// passiert: wartend (ps_lane_pending, noch nie eine Scheibe gewählt) oder
// aktiv schießend - und im aktiven Fall, ob die gerade geschossene Scheibe
// bereits abgeschlossen ("beendet") ist, also eine neue Auswahl ansteht.
type psLaneState struct {
	TeilnehmerID    string
	PendingRow      bool   // ps_lane_pending-Zeile vorhanden
	ActiveSessionID string // "" wenn keine aktive Session
	CurrentBeendet  bool   // aktive Session vorhanden UND ihre Scheibe ist "beendet"
	// SelfServicePreisschiessenID: gesetzt, wenn TeilnehmerID=="" ist, WEIL
	// der Stand für Preisschießen-Selbstbedienung reserviert ist (siehe
	// ps_lane_selfservice) und gerade noch kein Teilnehmer gewählt hat -
	// nicht dasselbe wie "kein Preisschießen-Kontext" (leer bei beidem).
	SelfServicePreisschiessenID string
}

// ownedSetIDs liefert die Set-IDs, die ein Teilnehmer aktuell besitzt
// (gekauft, nicht zurückgegeben).
func (s *Store) ownedSetIDs(ctx context.Context, teilnehmerID string) (map[string]bool, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT set_id::text FROM ps_kaeufe
		WHERE teilnehmer_id=$1 AND typ='set' AND returned_at IS NULL`, teilnehmerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	owned := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		owned[id] = true
	}
	return owned, rows.Err()
}

// laneState ermittelt, welcher Preisschießen-Teilnehmer aktuell mit einem
// Stand verbunden ist und ob eine (erneute) Scheibenauswahl ansteht.
// TeilnehmerID=="" heißt: kein Preisschießen-Kontext an diesem Stand
// (z.B. normaler Wettkampf-Stand).
func (s *Store) laneState(ctx context.Context, laneNo int) (psLaneState, error) {
	var st psLaneState

	err := s.pool.QueryRow(ctx, `
		SELECT lp.teilnehmer_id::text FROM ps_lane_pending lp
		JOIN lanes l ON l.id = lp.lane_id
		WHERE l.lane_no = $1`, laneNo).Scan(&st.TeilnehmerID)
	if err == nil {
		st.PendingRow = true
		return st, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return st, err
	}

	var sessionID string
	err = s.pool.QueryRow(ctx, `
		SELECT k.teilnehmer_id::text, se.id::text
		FROM sessions se
		JOIN lanes l ON l.id = se.lane_id
		JOIN ps_kauf_scheiben ks ON ks.session_id = se.id
		JOIN ps_kaeufe k ON k.id = ks.kauf_id
		WHERE l.lane_no = $1 AND se.status IN ('assigned','sighting','match','paused')
		ORDER BY se.started_at DESC NULLS LAST LIMIT 1`, laneNo).Scan(&st.TeilnehmerID, &sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		// Weder ps_lane_pending noch aktive Session - evtl. ist der Stand
		// trotzdem für Preisschießen-Selbstbedienung reserviert (siehe
		// ps_lane_selfservice), nur eben noch ohne gewählten Teilnehmer.
		err = s.pool.QueryRow(ctx, `
			SELECT lsv.preisschiessen_id::text FROM ps_lane_selfservice lsv
			JOIN lanes l ON l.id = lsv.lane_id
			WHERE l.lane_no = $1 AND lsv.preisschiessen_id IS NOT NULL`, laneNo).Scan(&st.SelfServicePreisschiessenID)
		if errors.Is(err, pgx.ErrNoRows) {
			return st, nil
		}
		return st, err
	}
	if err != nil {
		return st, err
	}
	st.ActiveSessionID = sessionID

	einheiten, err := s.ListKaufScheibenEinheiten(ctx, st.TeilnehmerID)
	if err != nil {
		return st, err
	}
	for _, e := range einheiten {
		if e.SessionID != nil && *e.SessionID == sessionID {
			st.CurrentBeendet = e.Status == "beendet"
			break
		}
	}
	return st, nil
}

// GetLanePreisschiessenInfo liefert die für den Stand-PC relevante
// Preisschießen-Sicht eines Stands (nil wenn kein Preisschießen-Kontext).
// "Pending" (Auswahl-Menü zeigen) gilt sowohl für die initiale Zuweisung
// als auch, wenn die aktuell geschossene Scheibe bereits abgeschlossen ist.
func (s *Store) GetLanePreisschiessenInfo(ctx context.Context, laneNo int) (*PSLaneInfo, error) {
	st, err := s.laneState(ctx, laneNo)
	if err != nil {
		return nil, err
	}
	if st.TeilnehmerID == "" {
		if st.SelfServicePreisschiessenID == "" {
			return nil, nil
		}
		ps, err := s.GetPreisschiessen(ctx, st.SelfServicePreisschiessenID)
		if err != nil {
			return nil, err
		}
		return &PSLaneInfo{
			PreisschiessenID:   ps.ID,
			PreisschiessenName: ps.Name,
			NeedsTeilnehmer:    true,
		}, nil
	}

	t, err := s.GetTeilnehmer(ctx, st.TeilnehmerID)
	if err != nil {
		return nil, err
	}
	ps, err := s.GetPreisschiessen(ctx, t.PreisschiessenID)
	if err != nil {
		return nil, err
	}
	einheiten, err := s.ListKaufScheibenEinheiten(ctx, st.TeilnehmerID)
	if err != nil {
		return nil, err
	}
	scheiben, sets, err := s.ListAngebot(ctx, st.TeilnehmerID)
	if err != nil {
		return nil, err
	}
	// Sets sind am Stand-PC nur anzubieten, wenn das Preisschießen das
	// erlaubt (Default aus, siehe Migration 030) - sonst nur an der Kasse
	// im Büro (dort bleibt Store.ListAngebot ungefiltert nutzbar).
	if !ps.SetsAtStandpc {
		sets = nil
	}
	// Nur elektronisch gewertete Scheiben sind am Stand-PC sinnvoll
	// auswählbar/nachkaufbar - eine Papierscheibe wird nicht am Stand
	// erfasst (Auswertung über die Wertmaschine im Büro), und eine
	// Teilnahme-Scheibe wird beim Kauf sofort automatisch abgeschlossen
	// (siehe autoFinishTeilnahmeScheiben), braucht also gar keine Bahn.
	// An der Kasse im Büro bleibt Store.ListAngebot ungefiltert nutzbar.
	if len(scheiben) > 0 {
		elektronisch := scheiben[:0]
		for _, sc := range scheiben {
			if sc.ScoringMode == "elektronisch" {
				elektronisch = append(elektronisch, sc)
			}
		}
		scheiben = elektronisch
	}
	// Am Stand-PC gibt es (anders als im Büro-Warenkorb) keine Möglichkeit,
	// ein vorausgesetztes Set im selben Vorgang mitzubuchen - jede Buchung
	// hier ist ein isolierter, sofortiger Kauf. Scheiben mit Set-Voraussetzung
	// dürfen deshalb nur angeboten werden, wenn das Set bereits tatsächlich
	// gekauft (und nicht zurückgegeben) ist - ListAngebot filtert das bewusst
	// nicht (siehe Kommentar dort), das holt der Stand-PC hier nach.
	if len(scheiben) > 0 {
		owned, err := s.ownedSetIDs(ctx, st.TeilnehmerID)
		if err != nil {
			return nil, err
		}
		bookable := scheiben[:0]
		for _, sc := range scheiben {
			if len(sc.RequiredSetIDs) == 0 {
				bookable = append(bookable, sc)
				continue
			}
			for _, reqID := range sc.RequiredSetIDs {
				if owned[reqID] {
					bookable = append(bookable, sc)
					break
				}
			}
		}
		scheiben = bookable
	}

	needsChoice := st.PendingRow || st.CurrentBeendet
	info := &PSLaneInfo{
		PreisschiessenID:   t.PreisschiessenID,
		PreisschiessenName: ps.Name,
		TeilnehmerID:       t.ID,
		TeilnehmerNr:       t.TeilnehmerNr,
		ShooterName:        t.ShooterName,
		Guthaben:           t.Guthaben,
		Pending:            needsChoice,
	}
	info.Angebot.Scheiben = scheiben
	info.Angebot.Sets = sets

	if needsChoice {
		// Nur elektronisch gewertete Einheiten stehen am Stand-PC zur Auswahl
		// (siehe Kommentar bei der Angebot-Filterung oben) - eine bereits
		// gekaufte Papier-/Teilnahme-Scheibe soll hier gar nicht erst
		// auftauchen, auch wenn sie noch nicht "beendet" ist.
		type counts struct{ gekauft, beendet int }
		byScheibe := map[string]*counts{}
		for _, e := range einheiten {
			if e.ScoringMode != "elektronisch" {
				continue
			}
			c := byScheibe[e.ScheibeID]
			if c == nil {
				c = &counts{}
				byScheibe[e.ScheibeID] = c
			}
			if e.Status == "beendet" {
				c.beendet++
			} else {
				c.gekauft++ // "begonnen" zaehlt zu "gekauft" dazu
			}
		}
		seen := map[string]bool{}
		for _, e := range einheiten {
			if e.ScoringMode != "elektronisch" || e.Status == "beendet" || seen[e.ScheibeID] {
				continue
			}
			seen[e.ScheibeID] = true
			c := byScheibe[e.ScheibeID]
			info.ScheibenTypen = append(info.ScheibenTypen, PSScheibeTyp{
				ScheibeID: e.ScheibeID, Name: e.ScheibeName,
				Gekauft: c.gekauft, Beendet: c.beendet,
			})
		}
	} else {
		// Ueber die tatsaechlich AKTIVE Session matchen (st.ActiveSessionID),
		// NICHT ueber "irgendeine Einheit, deren (ggf. laengst beendete)
		// Session zufaellig mal an diesem Stand lief": ein Teilnehmer schiesst
		// typischerweise immer am selben Stand, daher haben oft MEHRERE seiner
		// bereits abgeschlossenen Einheiten session.lane_id == dieser Stand -
		// ein reiner Lane-Abgleich haette hier faelschlich die aelteste
		// (kleinste serial_no) davon statt der aktuell geschossenen geliefert.
		for _, e := range einheiten {
			if e.SessionID != nil && *e.SessionID == st.ActiveSessionID {
				info.CurrentScheibeName = e.ScheibeName
				info.CurrentTargetColor = e.TargetColor
				info.CurrentShotCount = e.ShotCount
				info.CurrentRequiredShots = e.RequiredShots
				break
			}
		}
	}
	return info, nil
}

// PSLaneOverviewRow ist eine Zeile der kompakten Standübersicht im Büro
// (Preisschießen -> Stand, siehe ListPSLaneOverview): welcher Teilnehmer
// gerade an diesem Stand ist, welche Scheibe er schießt und wie viele
// Schüsse bereits abgegeben sind - leer, wenn der Stand frei ist oder von
// einem Teilnehmer eines ANDEREN Preisschießens belegt ist.
type PSLaneOverviewRow struct {
	LaneNo          int    `json:"lane_no"`
	TeilnehmerID    string `json:"teilnehmer_id,omitempty"`
	TeilnehmerNr    int    `json:"teilnehmer_nr,omitempty"`
	ShooterName     string `json:"shooter_name,omitempty"`
	Pending         bool   `json:"pending"`
	ScheibeName     string `json:"scheibe_name,omitempty"`
	ShotCount       int    `json:"shot_count,omitempty"`
	RequiredShots   int    `json:"required_shots,omitempty"`
	NeedsTeilnehmer bool   `json:"needs_teilnehmer,omitempty"`
	// BelegtSonst: Stand ist durch etwas außerhalb dieses Preisschießens
	// belegt (normale Session, anderes Preisschießen) - für die Stand-Leiste,
	// damit er dort nicht als frei erscheint.
	BelegtSonst bool `json:"belegt_sonst,omitempty"`
	// SelfService: Stand ist fuer dieses Preisschiessen auf Selbstbedienung
	// reserviert (auch waehrend dort gerade ein Teilnehmer schiesst)
	SelfService bool `json:"self_service,omitempty"`
	// Live-Zustand vom Stand-PC (siehe Lane.LiveLastSeen / Lane.Frame)
	LiveLastSeen int64  `json:"live_last_seen,omitempty"`
	LiveAgeMs    *int64 `json:"live_age_ms,omitempty"` // siehe Lane.LiveAgeMs
	Frame        string `json:"frame,omitempty"`
}

// ListPSLaneOverview liefert für alle aktiven Stände eine kompakte
// Preisschießen-Sicht (Name/Scheibe/Schüsse) - fürs Büro, um auf einen Blick
// zu sehen, wer wo steht, ohne jeden Teilnehmer einzeln aufzurufen.
func (s *Store) ListPSLaneOverview(ctx context.Context, preisschiessenID string) ([]PSLaneOverviewRow, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT l.lane_no,
		       EXISTS (SELECT 1 FROM sessions x WHERE x.lane_id=l.id
		               AND x.status IN ('assigned','sighting','match','paused'))
		       OR EXISTS (SELECT 1 FROM ps_lane_pending p WHERE p.lane_id=l.id)
		       OR EXISTS (SELECT 1 FROM ps_lane_selfservice v WHERE v.lane_id=l.id),
		       EXISTS (SELECT 1 FROM ps_lane_selfservice v WHERE v.lane_id=l.id AND v.preisschiessen_id::text=$1)
		FROM lanes l WHERE l.active AND NOT l.virtual ORDER BY l.lane_no`, preisschiessenID)
	if err != nil {
		return nil, err
	}
	var laneNos []int
	busy := map[int]bool{}
	self := map[int]bool{}
	for rows.Next() {
		var no int
		var b, sv bool
		if err := rows.Scan(&no, &b, &sv); err != nil {
			rows.Close()
			return nil, err
		}
		laneNos = append(laneNos, no)
		busy[no] = b
		self[no] = sv
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()

	out := make([]PSLaneOverviewRow, 0, len(laneNos))
	for _, no := range laneNos {
		info, err := s.GetLanePreisschiessenInfo(ctx, no)
		if err != nil {
			return nil, err
		}
		row := PSLaneOverviewRow{LaneNo: no, SelfService: self[no]}
		if info != nil && info.PreisschiessenID == preisschiessenID {
			row.TeilnehmerID = info.TeilnehmerID
			row.TeilnehmerNr = info.TeilnehmerNr
			row.ShooterName = info.ShooterName
			row.Pending = info.Pending
			row.ScheibeName = info.CurrentScheibeName
			row.ShotCount = info.CurrentShotCount
			row.RequiredShots = info.CurrentRequiredShots
			row.NeedsTeilnehmer = info.NeedsTeilnehmer
		} else {
			row.BelegtSonst = busy[no]
		}
		out = append(out, row)
	}
	return out, nil
}

// ChooseScheibeAtLane: der Schütze wählt am Stand-PC den Scheibennamen -
// möglich im wartenden Zustand (initiale Zuweisung) und erneut, sobald die
// zuletzt gewählte Scheibe abgeschlossen ("beendet") ist. Im zweiten Fall
// wird die alte (fertig geschossene) Session zuerst abgeschlossen, damit
// der Stand für die neue Session nicht als belegt gilt. Wiederverwendet die
// bestehende Instanz-Auswahl/Sessionanlage aus AssignTeilnehmerLane.
func (s *Store) ChooseScheibeAtLane(ctx context.Context, laneNo int, scheibeID string) (string, error) {
	st, err := s.laneState(ctx, laneNo)
	if err != nil {
		return "", err
	}
	if st.TeilnehmerID == "" {
		return "", &httpError{code: 400, msg: "Kein Teilnehmer an diesem Stand zugewiesen"}
	}
	if !st.PendingRow && !st.CurrentBeendet {
		return "", &httpError{code: 409, msg: "Die laufende Scheibe ist noch nicht fertig – erst zu Ende schießen oder abschließen"}
	}

	// Tageslimit vorab prüfen, damit bei Ablehnung die alte Session nicht
	// schon abgeschlossen ist (AssignTeilnehmerLane prüft erneut).
	if einheit, err := s.findAssignableEinheit(ctx, st.TeilnehmerID, scheibeID); err != nil {
		return "", err
	} else if einheit.Status != "begonnen" {
		if err := s.checkTageslimitSchiessen(ctx, st.TeilnehmerID, scheibeID, einheit.ID); err != nil {
			return "", err
		}
	}

	if st.ActiveSessionID != "" {
		if err := s.SetSessionStatus(ctx, st.ActiveSessionID, "finished"); err != nil {
			return "", err
		}
	}

	sessionID, err := s.AssignTeilnehmerLane(ctx, st.TeilnehmerID, scheibeID, laneNo)
	if err != nil {
		return "", err
	}
	if _, err := s.pool.Exec(ctx,
		`DELETE FROM ps_lane_pending WHERE teilnehmer_id=$1`, st.TeilnehmerID); err != nil {
		return "", err
	}
	return sessionID, nil
}

// BuchenAtLane: der Schütze bucht am Stand-PC weitere Scheiben/Sets gegen
// sein Guthaben (kein Bargeld - Bezahlen bleibt der Büro-Kasse vorbehalten).
// Funktioniert im wartenden wie im aktiv schießenden Zustand.
func (s *Store) BuchenAtLane(ctx context.Context, laneNo int, items []CartItem) ([]string, error) {
	st, err := s.laneState(ctx, laneNo)
	if err != nil {
		return nil, err
	}
	if st.TeilnehmerID == "" {
		return nil, &httpError{code: 400, msg: "Kein Teilnehmer an diesem Stand"}
	}
	for _, it := range items {
		if it.Typ != "set" {
			continue
		}
		t, err := s.GetTeilnehmer(ctx, st.TeilnehmerID)
		if err != nil {
			return nil, err
		}
		ps, err := s.GetPreisschiessen(ctx, t.PreisschiessenID)
		if err != nil {
			return nil, err
		}
		if !ps.SetsAtStandpc {
			return nil, &httpError{code: 400, msg: "Sets können an diesem Stand nicht gebucht werden - bitte an der Kasse erwerben"}
		}
		break
	}
	kaufIDs, _, err := s.Bezahlen(ctx, st.TeilnehmerID, items, 0, false)
	return kaufIDs, err
}

// FreeLane gibt einen Stand wieder frei: hebt eine wartende Zuweisung auf
// bzw. schließt (falls die aktuelle Scheibe bereits abgeschlossen ist) die
// zugehörige Session ab. Wird vom Schützen selbst am Stand-PC ausgelöst,
// wenn keine weitere Scheibe mehr zur Verfügung steht.
func (s *Store) FreeLane(ctx context.Context, laneNo int) error {
	st, err := s.laneState(ctx, laneNo)
	if err != nil {
		return err
	}
	if st.TeilnehmerID == "" {
		return nil
	}
	if st.ActiveSessionID != "" {
		if err := s.SetSessionStatus(ctx, st.ActiveSessionID, "finished"); err != nil {
			return err
		}
	}
	_, err = s.pool.Exec(ctx, `DELETE FROM ps_lane_pending WHERE teilnehmer_id=$1`, st.TeilnehmerID)
	return err
}

// ScheibeAbschliessenAtLane markiert die gerade geschossene Scheibe bewusst
// als "beendet" ("Scheibe abschließen") - unabhängig von der tatsächlichen
// Schusszahl, genau so, als wären alle Schüsse abgegeben worden. Die Session
// bleibt (wie jede Session) mit allen bereits gespeicherten Schüssen
// erhalten, nur ihr Status wechselt auf 'aborted' - ListKaufScheibenEinheiten
// wertet das als "beendet". Der Stand ist danach frei für die Wahl der
// nächsten Scheibe (siehe laneState/GetLanePreisschiessenInfo).
func (s *Store) ScheibeAbschliessenAtLane(ctx context.Context, laneNo int) error {
	st, err := s.laneState(ctx, laneNo)
	if err != nil {
		return err
	}
	if st.ActiveSessionID == "" {
		return &httpError{code: 400, msg: "Keine aktive Scheibe an diesem Stand"}
	}
	if err := s.SetSessionStatus(ctx, st.ActiveSessionID, "aborted"); err != nil {
		return err
	}
	// Die Session ist jetzt 'aborted' (nicht mehr "aktiv") und würde damit
	// aus laneState/resolveLaneTeilnehmer herausfallen - der Teilnehmer muss
	// aber am Stand bleiben, um die nächste Scheibe zu wählen. Dafür genau
	// wie bei der Erstzuweisung wieder in den wartenden Zustand versetzen
	// (Busy-Check dort greift nicht mehr, da die Session gerade beendet wurde).
	return s.AssignTeilnehmerLanePending(ctx, st.TeilnehmerID, laneNo)
}

func (s *Store) Auszahlung(ctx context.Context, teilnehmerID string, betrag float64) error {
	if betrag <= 0 {
		return &httpError{code: 400, msg: "Betrag muss positiv sein"}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var guthaben float64
	if err := tx.QueryRow(ctx,
		`SELECT COALESCE(guthaben,0) FROM v_ps_guthaben WHERE teilnehmer_id=$1`, teilnehmerID,
	).Scan(&guthaben); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if betrag > guthaben {
		return &httpError{code: 400, msg: "Betrag übersteigt Guthaben"}
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO ps_guthaben_buchungen (teilnehmer_id, typ, betrag)
		VALUES ($1,'auszahlung',$2)`, teilnehmerID, -betrag); err != nil {
		return err
	}
	if err := auditKasse(ctx, tx, "auszahlung", teilnehmerID, -betrag, nil, ""); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Bezahlen ist der bewusste, vom Kaufvorgang getrennte Bezahlschritt an der
// Kasse: der erhaltene Betrag (z.B. bar) wird als Aufladung gebucht, danach
// wird der übergebene Warenkorb gebucht (leer = reine Ein-/Auszahlung ohne
// neuen Kauf, z.B. um nur ein zuvor entstandenes Minus auszugleichen oder
// Restguthaben auszuzahlen). Das Ergebnis darf bis zum je Preisschießen
// konfigurierten Limit ins Minus rutschen. Bleibt danach ein positiver Rest
// (mehr bezahlt als geschuldet), entscheidet restAuszahlen, ob dieser Rest
// als Guthaben stehen bleibt oder sofort als Rückgeld ausgezahlt wird.
// Gibt die entstandenen Kauf-IDs und das ausgezahlte Rückgeld zurück (0,
// wenn nichts auszuzahlen war).
func (s *Store) Bezahlen(ctx context.Context, teilnehmerID string, items []CartItem, erhalten float64, restAuszahlen bool) ([]string, float64, error) {
	if erhalten < 0 {
		return nil, 0, &httpError{code: 400, msg: "Betrag darf nicht negativ sein"}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback(ctx)

	var preisschiessenID string
	var maxNegative float64
	if err := tx.QueryRow(ctx, `
		SELECT t.preisschiessen_id, p.max_negative_guthaben
		FROM ps_teilnehmer t
		JOIN preisschiessen p ON p.id = t.preisschiessen_id
		WHERE t.id = $1`, teilnehmerID,
	).Scan(&preisschiessenID, &maxNegative); err != nil {
		return nil, 0, err
	}

	if erhalten > 0 {
		if _, err := tx.Exec(ctx, `
			INSERT INTO ps_guthaben_buchungen (teilnehmer_id, typ, betrag, notiz)
			VALUES ($1,'aufladung',$2,'Bezahlung an der Kasse')`, teilnehmerID, erhalten); err != nil {
			return nil, 0, err
		}
		if err := auditKasse(ctx, tx, "aufladung", teilnehmerID, erhalten, nil, "Bezahlung an der Kasse"); err != nil {
			return nil, 0, err
		}
	}

	kaufIDs, _, err := s.purchaseItems(ctx, tx, teilnehmerID, preisschiessenID, items)
	if err != nil {
		return nil, 0, err
	}

	var guthaben float64
	if err := tx.QueryRow(ctx,
		`SELECT COALESCE(guthaben,0) FROM v_ps_guthaben WHERE teilnehmer_id=$1`, teilnehmerID,
	).Scan(&guthaben); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, err
	}
	if guthaben < -maxNegative {
		return nil, 0, &httpError{code: 400, msg: fmt.Sprintf(
			"Guthaben reicht auch nach der Zahlung nicht aus (max. %.2f € Minus erlaubt)", maxNegative)}
	}

	var rueckgeld float64
	if restAuszahlen && guthaben > 0 {
		if _, err := tx.Exec(ctx, `
			INSERT INTO ps_guthaben_buchungen (teilnehmer_id, typ, betrag, notiz)
			VALUES ($1,'auszahlung',$2,'Rückgeld')`, teilnehmerID, -guthaben); err != nil {
			return nil, 0, err
		}
		if err := auditKasse(ctx, tx, "auszahlung", teilnehmerID, -guthaben, nil, "Rückgeld"); err != nil {
			return nil, 0, err
		}
		rueckgeld = guthaben
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, 0, err
	}
	// Teilnahme-Scheiben (scoring_mode='teilnahme', Vereinsabend-Anwesenheit
	// ohne echtes Ergebnis) erst NACH dem Commit automatisch abschliessen -
	// bewusst ausserhalb der Kauf-Transaktion (eigene, spaeter erfolgende
	// Transaktionen ueber AssignVirtualLane/RecordExternalResult), da ein
	// Rollback der Kauf-Transaktion sonst eine bereits angelegte Session auf
	// eine nie tatsaechlich existierende ps_kauf_scheiben-Zeile verwaisen
	// liesse (gleiche Ueberlegung wie abortOnFailure in manual_result.go).
	s.autoFinishTeilnahmeScheiben(ctx, kaufIDs)
	return kaufIDs, rueckgeld, nil
}

// autoFinishTeilnahmeScheiben schliesst frisch gekaufte Scheiben mit
// scoring_mode='teilnahme' sofort ab (virtuelle Bahn + ein Ergebnis-Schuss
// mit Ring=0 als Platzhalter) - fuer reine Vereinsabend-Anwesenheit ohne
// echtes Schiessergebnis (siehe Konzept .claude/plans/wise-scribbling-abelson.md).
// Ein spaeter abweichender Ringwert wird ueber die bestehende
// Einzelschuss-Korrektur (POST /api/sessions/{id}/shots/{no}/correct)
// editiert - keine eigene Korrektur-Route noetig, da so eine Scheibe genau
// einen Schuss hat. Best-effort: Fehler werden nur geloggt, der Kauf selbst
// ist zu diesem Zeitpunkt bereits erfolgreich abgeschlossen.
func (s *Store) autoFinishTeilnahmeScheiben(ctx context.Context, kaufIDs []string) {
	if len(kaufIDs) == 0 {
		return
	}
	rows, err := s.pool.Query(ctx, `
		SELECT ks.id, sc.discipline_id, k.teilnehmer_id, d.match_shot_count
		FROM ps_kauf_scheiben ks
		JOIN ps_kaeufe k    ON k.id = ks.kauf_id
		JOIN ps_scheiben sc ON sc.id = ks.scheibe_id
		JOIN disciplines d  ON d.id = sc.discipline_id
		WHERE ks.kauf_id = ANY($1) AND d.scoring_mode = 'teilnahme' AND ks.session_id IS NULL`,
		kaufIDs)
	if err != nil {
		log.Printf("autoFinishTeilnahmeScheiben: Abfrage fehlgeschlagen: %v", err)
		return
	}
	type unit struct {
		kaufScheibeID, disciplineID, teilnehmerID string
		matchShotCount                            int
	}
	var units []unit
	for rows.Next() {
		var u unit
		if err := rows.Scan(&u.kaufScheibeID, &u.disciplineID, &u.teilnehmerID, &u.matchShotCount); err != nil {
			rows.Close()
			log.Printf("autoFinishTeilnahmeScheiben: Scan fehlgeschlagen: %v", err)
			return
		}
		units = append(units, u)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		log.Printf("autoFinishTeilnahmeScheiben: %v", err)
		return
	}

	for _, u := range units {
		if err := s.finishTeilnahmeUnit(ctx, u.kaufScheibeID, u.disciplineID, u.teilnehmerID, u.matchShotCount); err != nil {
			log.Printf("autoFinishTeilnahmeScheiben: Kauf-Scheibe %s: %v", u.kaufScheibeID, err)
		}
	}
}

// finishTeilnahmeUnit schliesst EINE gekaufte Teilnahme-Scheibe ab (virtuelle
// Bahn + Ergebnis-Schuss mit Ring 0, siehe autoFinishTeilnahmeScheiben) -
// auch einzeln genutzt vom Testdaten-Generator (testdata_bestand.go), der
// Teilnahme-Scheiben eines Sets erst beim jeweiligen Schiesstag abschliesst.
func (s *Store) finishTeilnahmeUnit(ctx context.Context, kaufScheibeID, disciplineID, teilnehmerID string, matchShotCount int) error {
	var shooterID string
	if err := s.pool.QueryRow(ctx,
		`SELECT shooter_id FROM ps_teilnehmer WHERE id=$1`, teilnehmerID,
	).Scan(&shooterID); err != nil {
		return fmt.Errorf("Teilnehmer %s: %w", teilnehmerID, err)
	}
	sessionID, err := s.AssignVirtualLane(ctx, disciplineID, "", shooterID)
	if err != nil {
		return fmt.Errorf("AssignVirtualLane: %w", err)
	}
	ring := 0
	decimal := 0.0
	count := matchShotCount
	if count < 1 {
		count = 1
	}
	shot := ManualShotInput{Ring: &ring, Decimal: &decimal, Count: count}
	if err := s.RecordExternalResult(ctx, sessionID, "total", []ManualShotInput{shot}, "manual", "system"); err != nil {
		s.abortOnFailure(ctx, sessionID)
		return fmt.Errorf("RecordExternalResult: %w", err)
	}
	if _, err := s.pool.Exec(ctx,
		`UPDATE ps_kauf_scheiben SET session_id=$1 WHERE id=$2`, sessionID, kaufScheibeID,
	); err != nil {
		return fmt.Errorf("session_id verknuepfen: %w", err)
	}
	return nil
}

// KasseAuswertung liefert zwei getrennte Kennzahlen: Bareinnahmen
// (Aufladung./. Auszahlung, echter Bargeldfluss) und Verkäufe nach
// Scheiben-/Set-Typ (verkaufte Ware, ohne zurückgegebene Käufe) – jeweils
// pro Tag, optional gefiltert auf einen bestimmten Tag.
func (s *Store) KasseAuswertung(ctx context.Context, preisschiessenID, datum string) (PSAuswertung, error) {
	var out PSAuswertung

	bRows, err := s.pool.Query(ctx, `
		SELECT b.created_at::date::text,
		       COALESCE(SUM(b.betrag) FILTER (WHERE b.typ='aufladung'), 0),
		       COALESCE(SUM(-b.betrag) FILTER (WHERE b.typ='auszahlung'), 0)
		FROM ps_guthaben_buchungen b
		JOIN ps_teilnehmer t ON t.id = b.teilnehmer_id
		WHERE t.preisschiessen_id = $1
		  AND b.typ IN ('aufladung','auszahlung')
		  AND ($2 = '' OR b.created_at::date::text = $2)
		GROUP BY b.created_at::date
		ORDER BY b.created_at::date`, preisschiessenID, datum)
	if err != nil {
		return out, err
	}
	for bRows.Next() {
		var row PSAuswertungTag
		if err := bRows.Scan(&row.Datum, &row.Aufladung, &row.Auszahlung); err != nil {
			bRows.Close()
			return out, err
		}
		row.Bareinnahme = row.Aufladung - row.Auszahlung
		out.Bareinnahmen = append(out.Bareinnahmen, row)
	}
	if err := bRows.Err(); err != nil {
		bRows.Close()
		return out, err
	}
	bRows.Close()

	kRows, err := s.pool.Query(ctx, `
		SELECT k.purchased_at::date::text, k.typ, COALESCE(sc.name, st.name), COUNT(*), SUM(k.preis)
		FROM ps_kaeufe k
		JOIN ps_teilnehmer t ON t.id = k.teilnehmer_id
		LEFT JOIN ps_scheiben sc ON sc.id = k.scheibe_id
		LEFT JOIN ps_sets st ON st.id = k.set_id
		WHERE t.preisschiessen_id = $1
		  AND k.returned_at IS NULL
		  AND ($2 = '' OR k.purchased_at::date::text = $2)
		GROUP BY k.purchased_at::date, k.typ, COALESCE(sc.name, st.name)
		ORDER BY k.purchased_at::date, COALESCE(sc.name, st.name)`, preisschiessenID, datum)
	if err != nil {
		return out, err
	}
	defer kRows.Close()
	for kRows.Next() {
		var row PSAuswertungPosition
		if err := kRows.Scan(&row.Datum, &row.Typ, &row.Name, &row.Menge, &row.Summe); err != nil {
			return out, err
		}
		out.Verkaeufe = append(out.Verkaeufe, row)
	}
	return out, kRows.Err()
}

// ----------------------------------------------------------------------------
// API-Handler
// ----------------------------------------------------------------------------

func (a *APIServer) listPreisschiessen(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.ListPreisschiessen(r.Context())
}

func (a *APIServer) getPreisschiessen(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.GetPreisschiessen(r.Context(), r.PathValue("id"))
}

func (a *APIServer) createPreisschiessen(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireManagePreisschiessen(w, r); err != nil {
		return nil, err
	}
	body, err := decodeBody[Preisschiessen](r)
	if err != nil || body.Name == "" {
		return nil, errBadRequest("name erforderlich")
	}
	id, err := a.store.CreatePreisschiessen(r.Context(), body)
	if err != nil {
		return nil, err
	}
	w.WriteHeader(http.StatusCreated)
	return map[string]string{"id": id}, nil
}

func (a *APIServer) updatePreisschiessen(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireManagePreisschiessen(w, r); err != nil {
		return nil, err
	}
	body, err := decodeBody[Preisschiessen](r)
	if err != nil || body.Name == "" {
		return nil, errBadRequest("name erforderlich")
	}
	body.ID = r.PathValue("id")
	if err := a.store.UpdatePreisschiessen(r.Context(), body); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

// putPreisschiessenKind: PUT /api/preisschiessen/{id}/kind {kind} - nur Admin.
func (a *APIServer) putPreisschiessenKind(w http.ResponseWriter, r *http.Request) (any, error) {
	role, err := a.requireAdmin(w, r)
	if err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		Kind string `json:"kind"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungültiger Body")
	}
	if err := a.store.SetPreisschiessenKind(r.Context(), r.PathValue("id"), body.Kind, role.RoleKey); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "kind": body.Kind}, nil
}

func (a *APIServer) deletePreisschiessen(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireManagePreisschiessen(w, r); err != nil {
		return nil, err
	}
	snap := a.auditSnapshot(r.Context(), sqlSnapshotPreisschiessen, r.PathValue("id"))
	if err := a.store.DeletePreisschiessen(r.Context(), r.PathValue("id")); err != nil {
		return nil, err
	}
	a.auditAfterDelete(r.Context(), "preisschiessen_deleted", snap)
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) listScheiben(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.ListScheiben(r.Context(), r.PathValue("id"))
}

func (a *APIServer) createScheibe(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireManagePreisschiessen(w, r); err != nil {
		return nil, err
	}
	body, err := decodeBody[PSScheibe](r)
	if err != nil || body.Name == "" || body.DisciplineID == "" {
		return nil, errBadRequest("name und discipline_id erforderlich")
	}
	if _, err := meytonMusterRegexp(body.MeytonMuster); err != nil {
		return nil, errBadRequest("Meyton-Name: ungültiger regulärer Ausdruck (" + err.Error() + ")")
	}
	body.PreisschiessenID = r.PathValue("id")
	body.Active = true
	id, err := a.store.CreateScheibe(r.Context(), body)
	if err != nil {
		return nil, err
	}
	w.WriteHeader(http.StatusCreated)
	return map[string]string{"id": id}, nil
}

func (a *APIServer) updateScheibe(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireManagePreisschiessen(w, r); err != nil {
		return nil, err
	}
	body, err := decodeBody[PSScheibe](r)
	if err != nil || body.Name == "" || body.DisciplineID == "" {
		return nil, errBadRequest("name und discipline_id erforderlich")
	}
	if _, err := meytonMusterRegexp(body.MeytonMuster); err != nil {
		return nil, errBadRequest("Meyton-Name: ungültiger regulärer Ausdruck (" + err.Error() + ")")
	}
	body.ID = r.PathValue("sid")
	if err := a.store.UpdateScheibe(r.Context(), body); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) deleteScheibe(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireManagePreisschiessen(w, r); err != nil {
		return nil, err
	}
	if err := a.store.DeleteScheibe(r.Context(), r.PathValue("sid")); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) setScheibeClasses(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireManagePreisschiessen(w, r); err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		ClassIDs []string `json:"class_ids"`
	}](r)
	if err != nil {
		return nil, err
	}
	if err := a.store.SetScheibeClasses(r.Context(), r.PathValue("sid"), body.ClassIDs); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) setScheibeClubs(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireManagePreisschiessen(w, r); err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		ClubIDs []string `json:"club_ids"`
	}](r)
	if err != nil {
		return nil, err
	}
	if err := a.store.SetScheibeClubs(r.Context(), r.PathValue("sid"), body.ClubIDs); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) setScheibeRequiredSets(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireManagePreisschiessen(w, r); err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		SetIDs []string `json:"set_ids"`
	}](r)
	if err != nil {
		return nil, err
	}
	if err := a.store.SetScheibeRequiredSets(r.Context(), r.PathValue("sid"), body.SetIDs); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) listSets(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.ListSets(r.Context(), r.PathValue("id"))
}

func (a *APIServer) createSet(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireManagePreisschiessen(w, r); err != nil {
		return nil, err
	}
	body, err := decodeBody[PSSet](r)
	if err != nil || body.Name == "" {
		return nil, errBadRequest("name erforderlich")
	}
	body.PreisschiessenID = r.PathValue("id")
	body.Active = true
	id, err := a.store.CreateSet(r.Context(), body)
	if err != nil {
		return nil, err
	}
	w.WriteHeader(http.StatusCreated)
	return map[string]string{"id": id}, nil
}

func (a *APIServer) updateSet(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireManagePreisschiessen(w, r); err != nil {
		return nil, err
	}
	body, err := decodeBody[PSSet](r)
	if err != nil || body.Name == "" {
		return nil, errBadRequest("name erforderlich")
	}
	body.ID = r.PathValue("setid")
	if err := a.store.UpdateSet(r.Context(), body); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) deleteSet(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireManagePreisschiessen(w, r); err != nil {
		return nil, err
	}
	if err := a.store.DeleteSet(r.Context(), r.PathValue("setid")); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) setSetItems(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireManagePreisschiessen(w, r); err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		Items []PSSetItem `json:"items"`
	}](r)
	if err != nil {
		return nil, err
	}
	if err := a.store.SetSetItems(r.Context(), r.PathValue("setid"), body.Items); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) setSetClasses(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireManagePreisschiessen(w, r); err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		ClassIDs []string `json:"class_ids"`
	}](r)
	if err != nil {
		return nil, err
	}
	if err := a.store.SetSetClasses(r.Context(), r.PathValue("setid"), body.ClassIDs); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) listPSTeilnehmer(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.ListTeilnehmer(r.Context(), r.PathValue("id"), r.URL.Query().Get("q"))
}

func (a *APIServer) createPSTeilnehmer(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		ShooterID string `json:"shooter_id"`
	}](r)
	if err != nil || body.ShooterID == "" {
		return nil, errBadRequest("shooter_id erforderlich")
	}
	t, err := a.store.CreateTeilnehmer(r.Context(), r.PathValue("id"), body.ShooterID)
	if err != nil {
		return nil, err
	}
	w.WriteHeader(http.StatusCreated)
	return t, nil
}

func (a *APIServer) getPSTeilnehmer(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.GetTeilnehmer(r.Context(), r.PathValue("tid"))
}

func (a *APIServer) recalcPSTeilnehmerClasses(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.RecalcTeilnehmerClasses(r.Context(), r.PathValue("id"))
}

func (a *APIServer) listPSLaneOverview(w http.ResponseWriter, r *http.Request) (any, error) {
	rows, err := a.store.ListPSLaneOverview(r.Context(), r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].LiveLastSeen, rows[i].LiveAgeMs, rows[i].Frame = a.laneLive(rows[i].LaneNo)
	}
	return rows, nil
}

func (a *APIServer) listAngebot(w http.ResponseWriter, r *http.Request) (any, error) {
	scheiben, sets, err := a.store.ListAngebot(r.Context(), r.PathValue("tid"))
	if err != nil {
		return nil, err
	}
	return map[string]any{"scheiben": scheiben, "sets": sets}, nil
}

func (a *APIServer) listKonto(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.ListKonto(r.Context(), r.PathValue("tid"))
}

func (a *APIServer) listKaufScheibenEinheiten(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.ListKaufScheibenEinheiten(r.Context(), r.PathValue("tid"))
}

func (a *APIServer) postAssignTeilnehmerLanePending(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		LaneNo int `json:"lane_no"`
	}](r)
	if err != nil || body.LaneNo < 1 {
		return nil, errBadRequest("lane_no erforderlich")
	}
	if err := a.store.AssignTeilnehmerLanePending(r.Context(), r.PathValue("tid"), body.LaneNo); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) deleteTeilnehmerLanePending(w http.ResponseWriter, r *http.Request) (any, error) {
	if err := a.store.ClearTeilnehmerLanePending(r.Context(), r.PathValue("tid")); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) postAssignLaneSelfService(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		LaneNo int `json:"lane_no"`
	}](r)
	if err != nil || body.LaneNo < 1 {
		return nil, errBadRequest("lane_no erforderlich")
	}
	if err := a.store.AssignPreisschiessenSelfServiceToLane(r.Context(), r.PathValue("id"), body.LaneNo); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) listPendingLanes(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.ListPendingLanes(r.Context())
}

func (a *APIServer) getLanePreisschiessenInfo(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungueltige Standnummer")
	}
	return a.store.GetLanePreisschiessenInfo(r.Context(), no)
}

func (a *APIServer) postChooseScheibeAtLane(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungueltige Standnummer")
	}
	body, err := decodeBody[struct {
		ScheibeID string `json:"scheibe_id"`
	}](r)
	if err != nil || body.ScheibeID == "" {
		return nil, errBadRequest("scheibe_id erforderlich")
	}
	sessionID, err := a.store.ChooseScheibeAtLane(r.Context(), no, body.ScheibeID)
	if err != nil {
		return nil, err
	}
	return map[string]string{"session_id": sessionID}, nil
}

func (a *APIServer) postBuchenAtLane(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungueltige Standnummer")
	}
	body, err := decodeBody[struct {
		Items []CartItem `json:"items"`
	}](r)
	if err != nil {
		return nil, err
	}
	if err := validateCartItems(body.Items); err != nil {
		return nil, err
	}
	kaufIDs, err := a.store.BuchenAtLane(r.Context(), no, body.Items)
	if err != nil {
		return nil, err
	}
	return map[string]any{"kauf_ids": kaufIDs}, nil
}

func (a *APIServer) postFreeLane(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungueltige Standnummer")
	}
	if err := a.store.FreeLane(r.Context(), no); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) postScheibeAbschliessenAtLane(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungueltige Standnummer")
	}
	if err := a.store.ScheibeAbschliessenAtLane(r.Context(), no); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) getSearchTeilnehmerForSelfServiceLane(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungueltige Standnummer")
	}
	return a.store.SearchTeilnehmerForSelfServiceLane(r.Context(), no, r.URL.Query().Get("q"))
}

func (a *APIServer) postSelectTeilnehmerAtLane(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungueltige Standnummer")
	}
	body, err := decodeBody[struct {
		TeilnehmerID string `json:"teilnehmer_id"`
	}](r)
	if err != nil || body.TeilnehmerID == "" {
		return nil, errBadRequest("teilnehmer_id erforderlich")
	}
	if err := a.store.SelectTeilnehmerAtLane(r.Context(), no, body.TeilnehmerID); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

// POST /api/preisschiessen/{id}/selbstbedienung-alle {aktiv, lanes}
//
//	aktiv=true:  die angegebenen Staende (die in der Stand-Leiste sichtbaren
//	             freien) auf Selbstbedienung schalten; belegte werden
//	             uebersprungen.
//	aktiv=false: Selbstbedienung an allen Staenden dieses Preisschiessens
//	             beenden. Wartende Staende werden frei; wo gerade ein
//	             Teilnehmer schiesst, endet nur die Reservierung - die
//	             laufende Scheibe bleibt, danach ist der Stand frei.
func (a *APIServer) postSelfServiceAll(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		Aktiv bool  `json:"aktiv"`
		Lanes []int `json:"lanes"`
	}](r)
	if err != nil {
		return nil, err
	}
	psID := r.PathValue("id")
	ctx := r.Context()
	ok, belegt, laufend, fehler := []int{}, []int{}, []int{}, []string{}
	if body.Aktiv {
		for _, no := range body.Lanes {
			err := a.store.AssignPreisschiessenSelfServiceToLane(ctx, psID, no)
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
		SELECT l.lane_no,
		       EXISTS (SELECT 1 FROM sessions x WHERE x.lane_id=l.id
		               AND x.status IN ('assigned','sighting','match','paused'))
		       OR EXISTS (SELECT 1 FROM ps_lane_pending p WHERE p.lane_id=l.id)
		FROM ps_lane_selfservice v JOIN lanes l ON l.id=v.lane_id
		WHERE v.preisschiessen_id::text=$1 ORDER BY l.lane_no`, psID)
	if err != nil {
		return nil, err
	}
	type laneBusy struct {
		no   int
		busy bool
	}
	var list []laneBusy
	for rows.Next() {
		var x laneBusy
		if err := rows.Scan(&x.no, &x.busy); err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, x := range list {
		if x.busy {
			// laufende Scheibe nicht abbrechen - nur die Reservierung loesen
			if _, err := a.store.pool.Exec(ctx, `
				DELETE FROM ps_lane_selfservice
				WHERE lane_id=(SELECT id FROM lanes WHERE lane_no=$1) AND preisschiessen_id::text=$2`, x.no, psID); err != nil {
				fehler = append(fehler, fmt.Sprintf("Stand %d: %v", x.no, err))
				continue
			}
			laufend = append(laufend, x.no)
			continue
		}
		if err := a.store.LeaveSelfServiceMode(ctx, x.no); err != nil {
			fehler = append(fehler, fmt.Sprintf("Stand %d: %v", x.no, err))
			continue
		}
		ok = append(ok, x.no)
	}
	return map[string]any{"ok": ok, "laufend": laufend, "fehler": fehler}, nil
}

func (a *APIServer) postLeaveSelfServiceMode(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungueltige Standnummer")
	}
	if err := a.store.LeaveSelfServiceMode(r.Context(), no); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) buchAufladung(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		Betrag float64 `json:"betrag"`
		Notiz  string  `json:"notiz"`
	}](r)
	if err != nil {
		return nil, err
	}
	if err := a.store.BuchAufladung(r.Context(), r.PathValue("tid"), body.Betrag, body.Notiz); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

// validateCartItems prüft nur die Formalien (typ gesetzt, passende ID
// vorhanden) - Preis/Verfügbarkeit/Limit werden serverseitig beim
// tatsächlichen Buchen neu geprüft (siehe Store.purchaseItem).
func validateCartItems(items []CartItem) error {
	for _, it := range items {
		switch it.Typ {
		case "scheibe":
			if it.ScheibeID == "" {
				return errBadRequest("scheibe_id erforderlich")
			}
		case "set":
			if it.SetID == "" {
				return errBadRequest("set_id erforderlich")
			}
		default:
			return errBadRequest("typ muss 'scheibe' oder 'set' sein")
		}
	}
	return nil
}

func (a *APIServer) postAuszahlung(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		Betrag float64 `json:"betrag"`
	}](r)
	if err != nil {
		return nil, err
	}
	if err := a.store.Auszahlung(r.Context(), r.PathValue("tid"), body.Betrag); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) postBezahlen(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		Items          []CartItem `json:"items"`
		BetragErhalten float64    `json:"betrag_erhalten"`
		RestAuszahlen  bool       `json:"rest_auszahlen"`
	}](r)
	if err != nil {
		return nil, err
	}
	if err := validateCartItems(body.Items); err != nil {
		return nil, err
	}
	kaufIDs, rueckgeld, err := a.store.Bezahlen(r.Context(), r.PathValue("tid"), body.Items, body.BetragErhalten, body.RestAuszahlen)
	if err != nil {
		return nil, err
	}
	res := map[string]any{"kauf_ids": kaufIDs, "rueckgeld": rueckgeld}
	// Labels der Papierscheiben gleich drucken (Einstellungen ->
	// Papierscheiben). Ein Druckfehler macht die bereits gebuchte Zahlung
	// nicht rueckgaengig - die Kasse zeigt ihn an, Nachdruck ueber
	// "Label drucken".
	if st, err := a.store.GetPapierSettings(r.Context()); err == nil && st.LabelAutoPrint && st.LabelPrinter != "" {
		n, err := a.printKaufLabels(r.Context(), st, r.PathValue("id"), kaufIDs)
		if err != nil {
			res["label_error"] = err.Error()
		} else {
			res["labels_printed"] = n
		}
	}
	return res, nil
}

func (a *APIServer) postRuckgabe(w http.ResponseWriter, r *http.Request) (any, error) {
	if err := a.store.Ruckgabe(r.Context(), r.PathValue("kid")); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) psAuswertung(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.KasseAuswertung(r.Context(), r.PathValue("id"), r.URL.Query().Get("date"))
}

// putVorNachschuss/putSchiesstagOverride/putReassignKaufScheibeType/
// getAbweichenderWochentag: Admin-/Revisor-Funktionen an ps_kauf_scheiben
// (siehe .claude/plans/wise-scribbling-abelson.md Abschnitt 3/4) - gelten
// fuer Preisschiessen wie Vereinsabend-Saison gleichermassen, deshalb wie
// die uebrigen Konfigurations-Endpunkte nur fuer Admins (requireManagePreisschiessen),
// anders als die alltaeglichen Kasse-Vorgaenge oben (Bezahlen/Auszahlung/Ruckgabe).

func (a *APIServer) putVorNachschuss(w http.ResponseWriter, r *http.Request) (any, error) {
	role, err := a.requireManagePreisschiessen(w, r)
	if err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		Schiesstag string `json:"schiesstag"`
	}](r)
	if err != nil || body.Schiesstag == "" {
		return nil, errBadRequest("schiesstag erforderlich")
	}
	if err := a.store.MarkVorNachschuss(r.Context(), r.PathValue("ksid"), body.Schiesstag, role.RoleKey); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) putSchiesstagOverride(w http.ResponseWriter, r *http.Request) (any, error) {
	role, err := a.requireManagePreisschiessen(w, r)
	if err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		Schiesstag *string `json:"schiesstag"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungueltiger Body")
	}
	if err := a.store.SetSchiesstagOverride(r.Context(), r.PathValue("ksid"), body.Schiesstag, role.RoleKey); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) putReassignKaufScheibeType(w http.ResponseWriter, r *http.Request) (any, error) {
	role, err := a.requireManagePreisschiessen(w, r)
	if err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		ScheibeID string `json:"scheibe_id"`
	}](r)
	if err != nil || body.ScheibeID == "" {
		return nil, errBadRequest("scheibe_id erforderlich")
	}
	if err := a.store.ReassignKaufScheibeType(r.Context(), r.PathValue("ksid"), body.ScheibeID, role.RoleKey); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (a *APIServer) getAbweichenderWochentag(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireManagePreisschiessen(w, r); err != nil {
		return nil, err
	}
	return a.store.ListScheibenAbweichenderWochentag(r.Context(), r.PathValue("id"))
}
