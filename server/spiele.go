// ============================================================================
// spiele.go – Kachel "Spiele": Verwaltung, Ablauf und Anzeige-Daten.
//
// Ablauf:
//   - Anlegen (Status "vorbereitet"): Spieltyp, Optionen, bis zu 8 Schützen
//     aus den Mitgliedern in Zugreihenfolge, je Stand + Scheibe (LG/LP).
//     Mehrere Spieler dürfen sich einen Stand teilen.
//   - Starten: je benutztem Stand eine Session (Systemdisziplin "Spiel LG"/
//     "Spiel LP", ohne Probe, Wertung sofort) -> Status "laeuft".
//   - Die SpielEngine (Goroutine) liest neue gültige Schüsse dieser Sessions
//     (geweckt über LISTEN shot_fired, zusätzlich jede Sekunde) und wertet
//     sie: nur ein Schuss vom Stand des Spielers, der dran ist, ist ein Zug;
//     alle anderen werden als "nicht gewertet" protokolliert und am Stand
//     gemeldet. Ist das Spiel entschieden, werden die Sessions beendet.
//   - Unterbrechen (Status "unterbrochen"): alle Stände frei, der Spielstand
//     bleibt; Fortsetzen belegt die Stände neu (Stand/Scheibe je Spieler
//     änderbar, falls ein Stand belegt oder nicht nutzbar ist).
//   - Stand-PC: GET /api/lanes/{no}/spiel (wer ist dran, Hinweise).
//   - Anzeige: /spiele/anzeige/{id} (Server) bzw. Anzeige-Slot Typ "spiel"
//     in der preisanzeige (Schnellbelegung: POST /api/spiele/{id}/anzeige,
//     die vorherige Belegung wird in params.prev gemerkt und beim Freigeben
//     wiederhergestellt). Beide nutzen dieselben Daten (SpielAnzeige) und
//     dieselbe Zeichnung (web/spiel.js).
//
// ============================================================================
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const spielMaxSpieler = 8

// Figurenfarben in Zugreihenfolge
var spielFarben = []string{"#e53935", "#1e88e5", "#fdd835", "#43a047", "#8e24aa", "#fb8c00", "#00acc1", "#ec407a"}

type SpielSpieler struct {
	Nr        int    `json:"nr"`
	ShooterID string `json:"shooter_id"`
	Name      string `json:"name"`
	LaneNo    int    `json:"lane_no"`
	Scheibe   string `json:"scheibe"`
	Farbe     string `json:"farbe"`
}

type Spiel struct {
	ID         string          `json:"id"`
	Typ        string          `json:"typ"`
	TypName    string          `json:"typ_name"`
	Name       string          `json:"name"`
	Optionen   SpielOptionen   `json:"optionen"`
	Brett      json.RawMessage `json:"brett"`
	Zustand    json.RawMessage `json:"zustand"`
	Status     string          `json:"status"`
	AnzeigeID  *int            `json:"anzeige_id"`
	CreatedAt  time.Time       `json:"created_at"`
	StartedAt  *time.Time      `json:"started_at"`
	FinishedAt *time.Time      `json:"finished_at"`
	Spieler    []SpielSpieler  `json:"spieler"`
	// Stände, an denen gerade eine Session des Spiels läuft (laufende Spiele)
	AktiveStaende []int `json:"aktive_staende"`
}

type SpielZug struct {
	Seq       int             `json:"seq"`
	Art       string          `json:"art"` // schuss | pause | weiter | stand | freigabe | ende | unterbrechen | fortsetzen
	SpielerNr *int            `json:"spieler_nr"`
	LaneNo    int             `json:"lane_no"`
	Ring      *int            `json:"ring"`
	Decimal   *float64        `json:"decimal"`
	Wert      int             `json:"wert"`
	Rueck     int             `json:"wert_rueck,omitempty"`
	Gewertet  bool            `json:"gewertet"`
	Zurueck   bool            `json:"zurueckgenommen"`
	Ergebnis  json.RawMessage `json:"ergebnis"`
	Ts        time.Time       `json:"ts"`
}

// SpielAnzeige: alles für die Anzeige/Wiedergabe (Server und preisanzeige
// liefern dieselbe Struktur, siehe preisanzeige/spiel.go).
type SpielAnzeige struct {
	Spiel
	Zuege []SpielZug `json:"zuege"`
}

func spielTypName(typ string) string {
	if m := spielModule[typ]; m != nil {
		return m.Info().Name
	}
	return typ
}

// ----------------------------------------------------------------------------
// Store
// ----------------------------------------------------------------------------

const spielSelect = `
	SELECT id, typ, name, optionen, brett, zustand, status, anzeige_id,
	       created_at, started_at, finished_at
	FROM spiele`

func scanSpiel(row pgx.Row) (Spiel, error) {
	var s Spiel
	var opt []byte
	var anz *int16
	err := row.Scan(&s.ID, &s.Typ, &s.Name, &opt, &s.Brett, &s.Zustand, &s.Status, &anz,
		&s.CreatedAt, &s.StartedAt, &s.FinishedAt)
	if err != nil {
		return s, err
	}
	_ = json.Unmarshal(opt, &s.Optionen)
	if anz != nil {
		v := int(*anz)
		s.AnzeigeID = &v
	}
	s.TypName = spielTypName(s.Typ)
	s.Spieler = []SpielSpieler{}
	s.AktiveStaende = []int{}
	return s, nil
}

func (s *Store) spielSpielerLaden(ctx context.Context, sp *Spiel) error {
	rows, err := s.pool.Query(ctx, `
		SELECT p.nr, p.shooter_id, TRIM(COALESCE(sh.first_name,'') || ' ' || sh.last_name),
		       p.lane_no, p.scheibe, p.farbe
		FROM spiel_spieler p JOIN shooters sh ON sh.id = p.shooter_id
		WHERE p.spiel_id = $1 ORDER BY p.nr`, sp.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p SpielSpieler
		if err := rows.Scan(&p.Nr, &p.ShooterID, &p.Name, &p.LaneNo, &p.Scheibe, &p.Farbe); err != nil {
			return err
		}
		sp.Spieler = append(sp.Spieler, p)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	if sp.Status != "laeuft" {
		return nil
	}
	rows, err = s.pool.Query(ctx, `
		SELECT DISTINCT st.lane_no FROM spiel_staende st JOIN sessions se ON se.id = st.session_id
		WHERE st.spiel_id = $1 AND se.status IN ('assigned','sighting','match','paused')
		ORDER BY 1`, sp.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var l int
		if err := rows.Scan(&l); err != nil {
			return err
		}
		sp.AktiveStaende = append(sp.AktiveStaende, l)
	}
	return rows.Err()
}

func (s *Store) GetSpiel(ctx context.Context, id string) (Spiel, error) {
	sp, err := scanSpiel(s.pool.QueryRow(ctx, spielSelect+` WHERE id = $1`, id))
	if err != nil {
		return sp, err
	}
	return sp, s.spielSpielerLaden(ctx, &sp)
}

func (s *Store) ListSpiele(ctx context.Context) ([]Spiel, error) {
	rows, err := s.pool.Query(ctx, spielSelect+`
		ORDER BY CASE status WHEN 'laeuft' THEN 0 WHEN 'unterbrochen' THEN 1 ELSE 2 END,
		         COALESCE(finished_at, started_at, created_at) DESC
		LIMIT 200`)
	if err != nil {
		return nil, err
	}
	var out []Spiel
	for rows.Next() {
		sp, err := scanSpiel(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, sp)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if err := s.spielSpielerLaden(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	if out == nil {
		out = []Spiel{}
	}
	return out, nil
}

func (s *Store) spielZuegeLaden(ctx context.Context, id string) ([]SpielZug, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT seq, art, spieler_nr, lane_no, ring, decimal_value::float8, wert, wert_rueck, gewertet,
		       zurueckgenommen, ergebnis, ts
		FROM spiel_zuege WHERE spiel_id = $1 ORDER BY seq`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SpielZug{}
	for rows.Next() {
		var z SpielZug
		var nr, ring *int16
		if err := rows.Scan(&z.Seq, &z.Art, &nr, &z.LaneNo, &ring, &z.Decimal, &z.Wert, &z.Rueck, &z.Gewertet,
			&z.Zurueck, &z.Ergebnis, &z.Ts); err != nil {
			return nil, err
		}
		if nr != nil {
			v := int(*nr)
			z.SpielerNr = &v
		}
		if ring != nil {
			v := int(*ring)
			z.Ring = &v
		}
		out = append(out, z)
	}
	return out, rows.Err()
}

// spielEingabe: Anlegen/Bearbeiten über die API.
type spielEingabe struct {
	Typ      string                `json:"typ"`
	Name     string                `json:"name"`
	Optionen SpielOptionen         `json:"optionen"`
	Spieler  []spielEingabeSpieler `json:"spieler"`
}

type spielEingabeSpieler struct {
	ShooterID string `json:"shooter_id"`
	LaneNo    int    `json:"lane_no"`
	Scheibe   string `json:"scheibe"`
	Team      int    `json:"team"` // Mannschaftsspiele: 0 Rot, 1 Blau
}

func (e *spielEingabe) pruefen() (spielModul, error) {
	m := spielModule[e.Typ]
	if m == nil {
		return nil, errBadRequest("unbekannter Spieltyp")
	}
	e.Name = strings.TrimSpace(e.Name)
	if e.Name == "" {
		e.Name = m.Info().Name
	}
	if len(e.Spieler) == 0 {
		return nil, errBadRequest("mindestens ein Spieler erforderlich")
	}
	if mm, ok := m.(spielMinSpieler); ok && len(e.Spieler) < mm.MinSpieler() {
		return nil, errBadRequest(fmt.Sprintf("%s braucht mindestens %d Spieler", m.Info().Name, mm.MinSpieler()))
	}
	if len(e.Spieler) > spielMaxSpieler {
		return nil, errBadRequest(fmt.Sprintf("höchstens %d Spieler", spielMaxSpieler))
	}
	scheibeJeStand := map[int]string{}
	schuetzen := map[string]bool{}
	for i, p := range e.Spieler {
		if p.ShooterID == "" {
			return nil, errBadRequest(fmt.Sprintf("Spieler %d: kein Schütze gewählt", i+1))
		}
		if schuetzen[p.ShooterID] {
			return nil, errBadRequest(fmt.Sprintf("Spieler %d ist doppelt eingetragen", i+1))
		}
		schuetzen[p.ShooterID] = true
		if p.LaneNo <= 0 {
			return nil, errBadRequest(fmt.Sprintf("Spieler %d: kein Stand gewählt", i+1))
		}
		if p.Scheibe != "LG" && p.Scheibe != "LP" {
			return nil, errBadRequest(fmt.Sprintf("Spieler %d: Scheibe LG oder LP wählen", i+1))
		}
		if v, ok := scheibeJeStand[p.LaneNo]; ok && v != p.Scheibe {
			return nil, errBadRequest(fmt.Sprintf("Stand %d: alle Spieler eines Stands brauchen dieselbe Scheibe", p.LaneNo))
		}
		scheibeJeStand[p.LaneNo] = p.Scheibe
	}
	standAnzeige := e.Optionen.StandAnzeige // allgemein, nicht Teil der Typ-Optionen
	e.Optionen = normalisiereOptionen(m, e.Optionen)
	e.Optionen.StandAnzeige = standAnzeige
	if mm, ok := m.(spielMannschaften); ok {
		namen := mm.Mannschaften()
		e.Optionen.Teams = make([]int, len(e.Spieler))
		anz := make([]int, len(namen))
		for i, p := range e.Spieler {
			if p.Team < 0 || p.Team >= len(namen) {
				return nil, errBadRequest(fmt.Sprintf("Spieler %d: keine Mannschaft gewählt", i+1))
			}
			e.Optionen.Teams[i] = p.Team
			anz[p.Team]++
		}
		for t, n := range anz {
			if n == 0 {
				return nil, errBadRequest(fmt.Sprintf("Mannschaft %s hat keinen Schützen", namen[t]))
			}
		}
	}
	return m, nil
}

// Mannschaftsspiele: Farben je Mannschaft (Rot-, Blautöne)
var spielTeamFarben = [][]string{
	{"#e53935", "#ff8a65", "#ad1457", "#f4511e", "#c62828", "#ec407a", "#ff7043", "#b71c1c"},
	{"#1e88e5", "#4dd0e1", "#3949ab", "#00897b", "#0d47a1", "#26c6da", "#5c6bc0", "#01579b"},
}

func (s *Store) spielSpielerSchreiben(ctx context.Context, tx pgx.Tx, id string, e spielEingabe) error {
	if _, err := tx.Exec(ctx, `DELETE FROM spiel_spieler WHERE spiel_id = $1`, id); err != nil {
		return err
	}
	jeTeam := map[int]int{}
	for i, p := range e.Spieler {
		farbe := spielFarben[i%len(spielFarben)]
		if i < len(e.Optionen.Teams) && e.Optionen.Teams[i] < len(spielTeamFarben) {
			t := e.Optionen.Teams[i]
			farbe = spielTeamFarben[t][jeTeam[t]%len(spielTeamFarben[t])]
			jeTeam[t]++
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO spiel_spieler (spiel_id, nr, shooter_id, lane_no, scheibe, farbe)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			id, i, p.ShooterID, p.LaneNo, p.Scheibe, farbe); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) CreateSpiel(ctx context.Context, e spielEingabe) (string, error) {
	m, err := e.pruefen()
	if err != nil {
		return "", err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	opt, _ := json.Marshal(e.Optionen)
	var id string
	if err := tx.QueryRow(ctx, `
		INSERT INTO spiele (typ, name, optionen, brett) VALUES ($1, $2, $3, $4) RETURNING id`,
		e.Typ, e.Name, opt, m.Brett(e.Optionen)).Scan(&id); err != nil {
		return "", err
	}
	if err := s.spielSpielerSchreiben(ctx, tx, id, e); err != nil {
		return "", err
	}
	return id, tx.Commit(ctx)
}

func (s *Store) UpdateSpiel(ctx context.Context, id string, e spielEingabe) error {
	m, err := e.pruefen()
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	opt, _ := json.Marshal(e.Optionen)
	tag, err := tx.Exec(ctx, `
		UPDATE spiele SET typ = $2, name = $3, optionen = $4, brett = $5
		WHERE id = $1 AND status = 'vorbereitet'`, id, e.Typ, e.Name, opt, m.Brett(e.Optionen))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errBadRequest("nur ein noch nicht gestartetes Spiel kann bearbeitet werden")
	}
	if err := s.spielSpielerSchreiben(ctx, tx, id, e); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// spielDisziplin: Systemdisziplin "Spiel LG"/"Spiel LP" (ggf. "… Zehntel")
// suchen oder anlegen – ohne Probe, 999 Wertungsschüsse, inaktiv (taucht
// in der normalen Disziplinauswahl nicht auf).
func (s *Store) spielDisziplin(ctx context.Context, scheibe string, o SpielOptionen) (string, error) {
	if o.spielscheibe() {
		return s.spielDisziplinSpielscheibe(ctx, scheibe)
	}
	zehntel := o.mitZehntel()
	name := "Spiel " + scheibe
	if zehntel {
		name += " Zehntel"
	}
	var id string
	err := s.pool.QueryRow(ctx, `SELECT id FROM disciplines WHERE name = $1 ORDER BY id LIMIT 1`, name).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	want := map[string]int{"LG": 1, "LP": 7}[scheibe]
	rows, err := s.pool.Query(ctx, `SELECT id, name FROM targets WHERE glueck_no IS NULL ORDER BY name`)
	if err != nil {
		return "", err
	}
	targetID := ""
	for rows.Next() {
		var tid, tname string
		if err := rows.Scan(&tid, &tname); err != nil {
			rows.Close()
			return "", err
		}
		if no, ok := matchTargetNoByName(tname); ok && no == want && targetID == "" {
			targetID = tid
		}
	}
	rows.Close()
	if targetID == "" {
		return "", fmt.Errorf("keine %s-Scheibe in den Scheiben gefunden", scheibe)
	}
	err = s.pool.QueryRow(ctx, `
		INSERT INTO disciplines (name, distance_m, target_id, match_shot_count, max_sighting_shots,
		                         shots_per_series, decimal_scoring, active, notes, anzeige, scoring_mode)
		VALUES ($1, 10, $2, 999, 0, 10, $3, FALSE,
		        'Automatisch angelegt für die Kachel Spiele', 'voll', 'elektronisch')
		RETURNING id`, name, targetID, zehntel).Scan(&id)
	return id, err
}

// spielDisziplinSpielscheibe: Systemdisziplin "Spiel LG 1–6"/"Spiel LP 1–6"
// auf der Spielscheibe 401/402 (glueck.go, Sechstel stehen in der
// Nachkommastelle des Schusses).
func (s *Store) spielDisziplinSpielscheibe(ctx context.Context, scheibe string) (string, error) {
	name := "Spiel " + scheibe + " 1–6"
	var id string
	err := s.pool.QueryRow(ctx, `SELECT id FROM disciplines WHERE name = $1 ORDER BY id LIMIT 1`, name).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	no := map[string]int{"LG": GlueckSpielBase + 1, "LP": GlueckSpielBase + 2}[scheibe]
	var targetID string
	if err := s.pool.QueryRow(ctx, `SELECT id FROM targets WHERE glueck_no = $1`, no).Scan(&targetID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", fmt.Errorf("Spielscheibe %s (Nr. %d) nicht in den Scheiben", scheibe, no)
		}
		return "", err
	}
	err = s.pool.QueryRow(ctx, `
		INSERT INTO disciplines (name, distance_m, target_id, match_shot_count, max_sighting_shots,
		                         shots_per_series, decimal_scoring, active, notes, anzeige, scoring_mode)
		VALUES ($1, 10, $2, 999, 0, 10, FALSE, FALSE,
		        'Automatisch angelegt für die Kachel Spiele (Spielscheibe Ringe 1–6, Sechstel)', 'voll', 'elektronisch')
		RETURNING id`, name, targetID).Scan(&id)
	return id, err
}

// ----------------------------------------------------------------------------
// Engine
// ----------------------------------------------------------------------------

type SpielEngine struct {
	store *Store
	mu    sync.Mutex // serialisiert Auswertung und Aktionen (Start, Zurücknehmen …)
}

func NewSpielEngine(store *Store) *SpielEngine { return &SpielEngine{store: store} }

func (e *SpielEngine) Run(ctx context.Context, hub *LiveHub) {
	ch, abmelden := hub.Subscribe()
	defer abmelden()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ch:
			// kurz sammeln, falls mehrere Schüsse gleichzeitig kommen
			time.Sleep(50 * time.Millisecond)
			for len(ch) > 0 {
				<-ch
			}
		case <-tick.C:
		}
		e.verarbeiteAlle(ctx)
	}
}

func (e *SpielEngine) verarbeiteAlle(ctx context.Context) {
	rows, err := e.store.pool.Query(ctx, `SELECT id FROM spiele WHERE status = 'laeuft'`)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		if err := e.verarbeite(ctx, id); err != nil {
			log.Printf("Spiel %s: %v", id, err)
		}
	}
}

// spielStand: geladener Spielstand für Auswertung/Anzeige am Stand.
type spielStand struct {
	Spiel   Spiel
	Modul   spielModul
	Zustand SpielZustand
	Zuege   []SpielZug
}

func (e *SpielEngine) laden(ctx context.Context, id string) (*spielStand, error) {
	sp, err := e.store.GetSpiel(ctx, id)
	if err != nil {
		return nil, err
	}
	m := spielModule[sp.Typ]
	if m == nil {
		return nil, errBadRequest(fmt.Sprintf("unbekannter Spieltyp %q", sp.Typ))
	}
	zuege, err := e.store.spielZuegeLaden(ctx, id)
	if err != nil {
		return nil, err
	}
	zust, _ := spielNachspielen(m, sp.Brett, sp.Optionen, len(sp.Spieler), spielEreignisse(zuege))
	return &spielStand{Spiel: sp, Modul: m, Zustand: zust, Zuege: zuege}, nil
}

// spielEreignisse: die für den Zustand maßgebliche Folge aus den
// gespeicherten Zügen (gewertete Schüsse, Pausen, vorzeitiges Ende).
func spielEreignisse(zuege []SpielZug) []spielEreignis {
	var ev []spielEreignis
	for _, z := range zuege {
		if z.Zurueck {
			continue
		}
		sp := -1
		if z.SpielerNr != nil {
			sp = *z.SpielerNr
		}
		switch z.Art {
		case "schuss", "":
			if z.Gewertet {
				ev = append(ev, spielEreignis{Art: "schuss", Spieler: sp, Wert: z.Wert, Rueck: z.Rueck})
			}
		case "pause", "weiter", "ende":
			ev = append(ev, spielEreignis{Art: z.Art, Spieler: sp})
		}
	}
	return ev
}

func (e *SpielEngine) verarbeite(ctx context.Context, id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	st, err := e.laden(ctx, id)
	if err != nil {
		return err
	}
	if st.Spiel.Status != "laeuft" {
		return nil
	}
	rows, err := e.store.pool.Query(ctx, `
		SELECT s.id, st.lane_no, s.ring, s.decimal_value::float8
		FROM shots s
		JOIN spiel_staende st ON st.session_id = s.session_id AND st.spiel_id = $1
		WHERE s.status = 'valid'
		  AND NOT EXISTS (SELECT 1 FROM spiel_zuege z WHERE z.spiel_id = $1 AND z.shot_id = s.id)
		ORDER BY s.fired_at, s.shot_no`, id)
	if err != nil {
		return err
	}
	type neuSchuss struct {
		id   string
		lane int
		ring *int16
		dec  *float64
	}
	var neu []neuSchuss
	for rows.Next() {
		var n neuSchuss
		if err := rows.Scan(&n.id, &n.lane, &n.ring, &n.dec); err != nil {
			rows.Close()
			return err
		}
		neu = append(neu, n)
	}
	rows.Close()
	if len(neu) == 0 {
		return nil
	}
	seq := 0
	if len(st.Zuege) > 0 {
		seq = st.Zuege[len(st.Zuege)-1].Seq
	}
	z := &st.Zustand
	for _, n := range neu {
		seq++
		ring, dec := 0, 0.0
		if n.ring != nil {
			ring = int(*n.ring)
		}
		if n.dec != nil {
			dec = *n.dec
		}
		if z.Ende {
			// nach Spielende: nur protokollieren
			e.zugSpeichern(ctx, id, seq, nil, n.lane, n.id, n.ring, n.dec, 0, 0, false,
				map[string]any{"text": "Spiel bereits beendet"})
			continue
		}
		if z.Dran < 0 {
			e.zugSpeichern(ctx, id, seq, nil, n.lane, n.id, n.ring, n.dec, 0, 0, false,
				map[string]any{"text": "nicht gewertet – niemand am Zug (alle übrigen Spieler pausiert)"})
			continue
		}
		dran := st.Spiel.Spieler[z.Dran]
		if dran.LaneNo != n.lane {
			e.zugSpeichern(ctx, id, seq, nil, n.lane, n.id, n.ring, n.dec, 0, 0, false,
				map[string]any{"text": fmt.Sprintf("nicht gewertet – %s (Stand %d) ist dran", dran.Name, dran.LaneNo)})
			continue
		}
		wert := SchussWert(st.Spiel.Optionen.Wert, ring, dec)
		rueck := RueckWert(st.Spiel.Optionen, ring, dec)
		erg := spielZug(st.Modul, st.Spiel.Brett, st.Spiel.Optionen, z, wert, rueck)
		nr := erg.Spieler
		e.zugSpeichern(ctx, id, seq, &nr, n.lane, n.id, n.ring, n.dec, wert, rueck, true, erg)
	}
	return e.zustandSpeichern(ctx, st)
}

func (e *SpielEngine) zugSpeichern(ctx context.Context, spielID string, seq int, nr *int, lane int,
	shotID string, ring *int16, dec *float64, wert, rueck int, gewertet bool, ergebnis any) {
	raw, _ := json.Marshal(ergebnis)
	if _, err := e.store.pool.Exec(ctx, `
		INSERT INTO spiel_zuege (spiel_id, seq, spieler_nr, lane_no, shot_id, ring, decimal_value,
		                         wert, wert_rueck, gewertet, ergebnis)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		spielID, seq, nr, lane, shotID, ring, dec, wert, rueck, gewertet, raw); err != nil {
		log.Printf("Spiel %s: Zug %d nicht gespeichert: %v", spielID, seq, err)
	}
}

// zustandSpeichern schreibt den Zustand; ist das Spiel entschieden, wird es
// beendet und die Stände werden freigegeben.
func (e *SpielEngine) zustandSpeichern(ctx context.Context, st *spielStand) error {
	raw, _ := json.Marshal(st.Zustand)
	if _, err := e.store.pool.Exec(ctx, `UPDATE spiele SET zustand = $2 WHERE id = $1`, st.Spiel.ID, raw); err != nil {
		return err
	}
	if st.Zustand.Ende && (st.Spiel.Status == "laeuft" || st.Spiel.Status == "unterbrochen") {
		if _, err := e.store.pool.Exec(ctx, `
			UPDATE spiele SET status = 'beendet', finished_at = now() WHERE id = $1`, st.Spiel.ID); err != nil {
			return err
		}
		e.sessionsBeenden(ctx, st.Spiel.ID, "finished")
		log.Printf("Spiel %s (%s) beendet", st.Spiel.Name, st.Spiel.ID)
	}
	return nil
}

func (e *SpielEngine) sessionsBeenden(ctx context.Context, spielID, status string) {
	rows, err := e.store.pool.Query(ctx, `
		SELECT st.session_id FROM spiel_staende st JOIN sessions se ON se.id = st.session_id
		WHERE st.spiel_id = $1 AND se.status IN ('assigned','sighting','match','paused')`, spielID)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var sid string
		if rows.Scan(&sid) == nil {
			ids = append(ids, sid)
		}
	}
	rows.Close()
	for _, sid := range ids {
		if err := e.store.SetSessionStatus(ctx, sid, status); err != nil {
			log.Printf("Spiel %s: Session %s nicht beendet: %v", spielID, sid, err)
		}
	}
}

// Starten: Sessions anlegen, Status "laeuft".
func (e *SpielEngine) Starten(ctx context.Context, id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	sp, err := e.store.GetSpiel(ctx, id)
	if err != nil {
		return err
	}
	if sp.Status != "vorbereitet" {
		return errBadRequest("Spiel ist bereits gestartet")
	}
	if len(sp.Spieler) == 0 {
		return errBadRequest("keine Spieler")
	}
	type standInfo struct {
		scheibe string
		spieler []SpielSpieler
	}
	staende := map[int]*standInfo{}
	var reihenfolge []int
	for _, p := range sp.Spieler {
		si := staende[p.LaneNo]
		if si == nil {
			si = &standInfo{scheibe: p.Scheibe}
			staende[p.LaneNo] = si
			reihenfolge = append(reihenfolge, p.LaneNo)
		}
		si.spieler = append(si.spieler, p)
	}
	angelegt := map[int]string{}
	abbrechen := func() {
		for _, sid := range angelegt {
			_ = e.store.SetSessionStatus(ctx, sid, "aborted")
		}
	}
	for _, lane := range reihenfolge {
		si := staende[lane]
		discID, err := e.store.spielDisziplin(ctx, si.scheibe, sp.Optionen)
		if err != nil {
			abbrechen()
			return err
		}
		shooter := ""
		if len(si.spieler) == 1 {
			shooter = si.spieler[0].ShooterID
		}
		sid, err := e.store.AssignLane(ctx, lane, shooter, discID, "")
		if err != nil {
			abbrechen()
			if errors.Is(err, ErrLaneBusy) {
				return errBadRequest(fmt.Sprintf("Stand %d ist belegt – bitte zuerst freigeben", lane))
			}
			if errors.Is(err, ErrLanePSPending) {
				return errBadRequest(fmt.Sprintf("Stand %d %s", lane, psPendingMsg))
			}
			if errors.Is(err, ErrLaneInSelfService) {
				return errBadRequest(fmt.Sprintf("Stand %d ist für die Preisschießen-Selbstbedienung reserviert – "+
					"am Stand „Preisschießmodus verlassen“", lane))
			}
			return fmt.Errorf("Stand %d: %w", lane, err)
		}
		angelegt[lane] = sid
		if err := e.store.SetSessionStatus(ctx, sid, "match"); err != nil {
			abbrechen()
			return err
		}
	}
	tx, err := e.store.pool.Begin(ctx)
	if err != nil {
		abbrechen()
		return err
	}
	defer tx.Rollback(ctx)
	for lane, sid := range angelegt {
		if _, err := tx.Exec(ctx, `
			INSERT INTO spiel_staende (spiel_id, lane_no, session_id) VALUES ($1, $2, $3)
			ON CONFLICT DO NOTHING`,
			id, lane, sid); err != nil {
			abbrechen()
			return err
		}
	}
	zust, _ := json.Marshal(startZustand(spielModule[sp.Typ], sp.Brett, sp.Optionen, len(sp.Spieler)))
	if _, err := tx.Exec(ctx, `
		UPDATE spiele SET status = 'laeuft', started_at = now(), zustand = $2 WHERE id = $1`, id, zust); err != nil {
		abbrechen()
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		abbrechen()
		return err
	}
	return nil
}

func (e *SpielEngine) Abbrechen(ctx context.Context, id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	tag, err := e.store.pool.Exec(ctx, `
		UPDATE spiele SET status = 'abgebrochen', finished_at = now()
		WHERE id = $1 AND status IN ('laeuft','unterbrochen')`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errBadRequest("Spiel läuft nicht")
	}
	e.sessionsBeenden(ctx, id, "aborted")
	return nil
}

// Zuruecknehmen: letzten gewerteten Zug zurücknehmen (z.B. Fehlauslösung).
func (e *SpielEngine) Zuruecknehmen(ctx context.Context, id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	st, err := e.laden(ctx, id)
	if err != nil {
		return err
	}
	if st.Spiel.Status != "laeuft" {
		return errBadRequest("nur in einem laufenden Spiel möglich")
	}
	seq := -1
	for _, z := range st.Zuege {
		if z.Art == "schuss" && z.Gewertet && !z.Zurueck {
			seq = z.Seq
		}
	}
	if seq < 0 {
		return errBadRequest("noch kein Zug")
	}
	if _, err := e.store.pool.Exec(ctx, `
		UPDATE spiel_zuege SET zurueckgenommen = TRUE WHERE spiel_id = $1 AND seq = $2`, id, seq); err != nil {
		return err
	}
	st2, err := e.laden(ctx, id)
	if err != nil {
		return err
	}
	return e.zustandSpeichern(ctx, st2)
}

// ----------------------------------------------------------------------------
// Spielleitung: Spieler pausieren/fortsetzen, Stand freigeben/wechseln,
// Spiel vorzeitig werten. Jede Aktion wird als Ereignis in spiel_zuege
// protokolliert (Wiedergabe, Anzeige "Letzte Schüsse").
// ----------------------------------------------------------------------------

func (e *SpielEngine) ereignisSpeichern(ctx context.Context, spielID, art string, nr *int, lane int, text string) error {
	raw, _ := json.Marshal(map[string]any{"text": text})
	_, err := e.store.pool.Exec(ctx, `
		INSERT INTO spiel_zuege (spiel_id, seq, art, spieler_nr, lane_no, gewertet, ergebnis)
		VALUES ($1, (SELECT COALESCE(MAX(seq), 0) + 1 FROM spiel_zuege WHERE spiel_id = $1),
		        $2, $3, $4, FALSE, $5)`, spielID, art, nr, lane, raw)
	return err
}

// laufendesSpielSpieler lädt ein laufendes Spiel und prüft die Spielernummer.
func (e *SpielEngine) laufendesSpielSpieler(ctx context.Context, id string, nr int) (*spielStand, *SpielSpieler, error) {
	st, err := e.laden(ctx, id)
	if err != nil {
		return nil, nil, errBadRequest("Spiel nicht gefunden")
	}
	if st.Spiel.Status != "laeuft" {
		return nil, nil, errBadRequest("nur in einem laufenden Spiel möglich")
	}
	if nr < 0 || nr >= len(st.Spiel.Spieler) {
		return nil, nil, errBadRequest("Spieler nicht gefunden")
	}
	return st, &st.Spiel.Spieler[nr], nil
}

// standSession: laufende Session des Spiels an einem Stand ("" = keine).
func (e *SpielEngine) standSession(ctx context.Context, spielID string, lane int) string {
	var sid string
	err := e.store.pool.QueryRow(ctx, `
		SELECT st.session_id FROM spiel_staende st JOIN sessions se ON se.id = st.session_id
		WHERE st.spiel_id = $1 AND st.lane_no = $2 AND se.status IN ('assigned','sighting','match','paused')
		ORDER BY se.started_at DESC NULLS LAST LIMIT 1`, spielID, lane).Scan(&sid)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		log.Printf("Spiel %s: Session für Stand %d: %v", spielID, lane, err)
	}
	return sid
}

// standSpieler: Spieler (ohne ausgenommenen), die noch im Spiel sind und
// diesem Stand zugeordnet sind.
func standSpieler(st *spielStand, lane, ausser int) []int {
	var out []int
	for i, p := range st.Spiel.Spieler {
		if i != ausser && p.LaneNo == lane && (i >= len(st.Zustand.Platz) || st.Zustand.Platz[i] == 0) {
			out = append(out, i)
		}
	}
	return out
}

// standBelegen sorgt dafür, dass am Stand eine Session des Spiels läuft
// (für Spieler nr mit Scheibe scheibe). Andere Spieler am selben Stand
// brauchen dieselbe Scheibe.
func (e *SpielEngine) standBelegen(ctx context.Context, st *spielStand, nr, lane int, scheibe string) error {
	for _, i := range standSpieler(st, lane, nr) {
		if st.Spiel.Spieler[i].Scheibe != scheibe {
			return errBadRequest(fmt.Sprintf("an Stand %d schießt %s mit %s – alle Spieler eines Stands brauchen dieselbe Scheibe",
				lane, st.Spiel.Spieler[i].Name, st.Spiel.Spieler[i].Scheibe))
		}
	}
	if sid := e.standSession(ctx, st.Spiel.ID, lane); sid != "" {
		// Stand wird geteilt: Session gehört keinem einzelnen Schützen mehr
		_, err := e.store.pool.Exec(ctx, `UPDATE sessions SET shooter_id = NULL WHERE id = $1`, sid)
		return err
	}
	discID, err := e.store.spielDisziplin(ctx, scheibe, st.Spiel.Optionen)
	if err != nil {
		return err
	}
	shooter := ""
	if len(standSpieler(st, lane, nr)) == 0 {
		shooter = st.Spiel.Spieler[nr].ShooterID
	}
	sid, err := e.store.AssignLane(ctx, lane, shooter, discID, "")
	if err != nil {
		if errors.Is(err, ErrLaneBusy) {
			return errBadRequest(fmt.Sprintf("Stand %d ist belegt – bitte zuerst freigeben", lane))
		}
		if errors.Is(err, ErrLanePSPending) {
			return errBadRequest(fmt.Sprintf("Stand %d %s", lane, psPendingMsg))
		}
		if errors.Is(err, ErrLaneInSelfService) {
			return errBadRequest(fmt.Sprintf("Stand %d ist für die Preisschießen-Selbstbedienung reserviert", lane))
		}
		return fmt.Errorf("Stand %d: %w", lane, err)
	}
	if err := e.store.SetSessionStatus(ctx, sid, "match"); err != nil {
		_ = e.store.SetSessionStatus(ctx, sid, "aborted")
		return err
	}
	_, err = e.store.pool.Exec(ctx, `
		INSERT INTO spiel_staende (spiel_id, lane_no, session_id) VALUES ($1, $2, $3)
		ON CONFLICT DO NOTHING`, st.Spiel.ID, lane, sid)
	return err
}

// standFreigeben beendet die Session des Spiels am Stand, wenn dort kein
// Spieler mehr aktiv schießt (nur pausierte oder fertige bzw. keine).
func (e *SpielEngine) standFreigeben(ctx context.Context, st *spielStand, lane, ausser int) (bool, error) {
	for _, i := range standSpieler(st, lane, ausser) {
		if !st.Zustand.Pausiert[i] {
			return false, nil
		}
	}
	sid := e.standSession(ctx, st.Spiel.ID, lane)
	if sid == "" {
		return false, nil
	}
	return true, e.store.SetSessionStatus(ctx, sid, "finished")
}

// SpielerPausieren: Spieler setzt auf unbestimmte Zeit aus; mit freigeben
// wird sein Stand frei, sofern dort sonst niemand mehr aktiv schießt.
func (e *SpielEngine) SpielerPausieren(ctx context.Context, id string, nr int, freigeben bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	st, p, err := e.laufendesSpielSpieler(ctx, id, nr)
	if err != nil {
		return err
	}
	if st.Zustand.Platz[nr] > 0 {
		return errBadRequest(p.Name + " ist bereits im Ziel")
	}
	if st.Zustand.Pausiert[nr] {
		return errBadRequest(p.Name + " ist bereits pausiert")
	}
	if err := e.ereignisSpeichern(ctx, id, "pause", &nr, p.LaneNo, p.Name+" pausiert"); err != nil {
		return err
	}
	if st, err = e.laden(ctx, id); err != nil {
		return err
	}
	if freigeben {
		frei, err := e.standFreigeben(ctx, st, p.LaneNo, -1)
		if err != nil {
			return err
		}
		if frei {
			_ = e.ereignisSpeichern(ctx, id, "freigabe", &nr, p.LaneNo, fmt.Sprintf("Stand %d freigegeben", p.LaneNo))
		}
	}
	return e.zustandSpeichern(ctx, st)
}

// StandFreigeben: Stand eines pausierten Spielers nachträglich freigeben.
func (e *SpielEngine) StandFreigeben(ctx context.Context, id string, nr int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	st, p, err := e.laufendesSpielSpieler(ctx, id, nr)
	if err != nil {
		return err
	}
	if !st.Zustand.Pausiert[nr] {
		return errBadRequest("nur der Stand eines pausierten Spielers kann freigegeben werden")
	}
	frei, err := e.standFreigeben(ctx, st, p.LaneNo, -1)
	if err != nil {
		return err
	}
	if !frei {
		if e.standSession(ctx, id, p.LaneNo) == "" {
			return errBadRequest(fmt.Sprintf("Stand %d ist bereits frei", p.LaneNo))
		}
		return errBadRequest(fmt.Sprintf("an Stand %d schießt noch ein anderer Spieler – zuerst pausieren oder umsetzen", p.LaneNo))
	}
	return e.ereignisSpeichern(ctx, id, "freigabe", &nr, p.LaneNo, fmt.Sprintf("Stand %d freigegeben", p.LaneNo))
}

// standAendern legt Spieler nr auf einen anderen Stand (neue Session, wenn
// dort noch keine des Spiels läuft) und gibt den alten Stand frei, wenn
// dort niemand mehr aktiv spielt. lane == aktueller Stand: nur sicherstellen,
// dass er belegt ist.
func (e *SpielEngine) standAendern(ctx context.Context, st *spielStand, nr, lane int, scheibe string) error {
	p := st.Spiel.Spieler[nr]
	if scheibe != "LG" && scheibe != "LP" {
		scheibe = p.Scheibe
	}
	if lane <= 0 {
		lane = p.LaneNo
	}
	if lane == p.LaneNo && scheibe == p.Scheibe {
		if e.standSession(ctx, st.Spiel.ID, lane) != "" {
			return nil
		}
		return e.standBelegen(ctx, st, nr, lane, scheibe)
	}
	if lane == p.LaneNo {
		// nur Scheibe wechseln geht nur allein am Stand (Disziplin der Session)
		if len(standSpieler(st, lane, nr)) > 0 || e.standSession(ctx, st.Spiel.ID, lane) != "" {
			return errBadRequest("die Scheibe kann nur beim Wechsel auf einen freien Stand geändert werden")
		}
	}
	if err := e.standBelegen(ctx, st, nr, lane, scheibe); err != nil {
		return err
	}
	if _, err := e.store.pool.Exec(ctx, `
		UPDATE spiel_spieler SET lane_no = $3, scheibe = $4 WHERE spiel_id = $1 AND nr = $2`,
		st.Spiel.ID, nr, lane, scheibe); err != nil {
		return err
	}
	alt := p.LaneNo
	st.Spiel.Spieler[nr].LaneNo, st.Spiel.Spieler[nr].Scheibe = lane, scheibe
	if alt != lane {
		if len(standSpieler(st, alt, -1)) == 0 {
			if sid := e.standSession(ctx, st.Spiel.ID, alt); sid != "" {
				if err := e.store.SetSessionStatus(ctx, sid, "finished"); err != nil {
					return err
				}
			}
		}
		_ = e.ereignisSpeichern(ctx, st.Spiel.ID, "stand", &nr, lane,
			fmt.Sprintf("%s wechselt von Stand %d auf Stand %d", p.Name, alt, lane))
	}
	return nil
}

// SpielerStand: Spieler auf einen anderen Stand legen (z.B. Stand defekt).
func (e *SpielEngine) SpielerStand(ctx context.Context, id string, nr, lane int, scheibe string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	st, p, err := e.laufendesSpielSpieler(ctx, id, nr)
	if err != nil {
		return err
	}
	if st.Zustand.Platz[nr] > 0 {
		return errBadRequest(p.Name + " ist bereits im Ziel")
	}
	if lane <= 0 {
		return errBadRequest("Stand wählen")
	}
	if lane == p.LaneNo && (scheibe == "" || scheibe == p.Scheibe) {
		return errBadRequest(fmt.Sprintf("%s schießt bereits an Stand %d", p.Name, lane))
	}
	if st.Zustand.Pausiert[nr] {
		// pausiert: nur umtragen, belegt wird beim Fortsetzen
		if scheibe != "LG" && scheibe != "LP" {
			scheibe = p.Scheibe
		}
		for _, i := range standSpieler(st, lane, nr) {
			if st.Spiel.Spieler[i].Scheibe != scheibe {
				return errBadRequest(fmt.Sprintf("an Stand %d schießt %s mit %s – alle Spieler eines Stands brauchen dieselbe Scheibe",
					lane, st.Spiel.Spieler[i].Name, st.Spiel.Spieler[i].Scheibe))
			}
		}
		if _, err := e.store.pool.Exec(ctx, `
			UPDATE spiel_spieler SET lane_no = $3, scheibe = $4 WHERE spiel_id = $1 AND nr = $2`,
			id, nr, lane, scheibe); err != nil {
			return err
		}
		alt := p.LaneNo
		st.Spiel.Spieler[nr].LaneNo = lane
		if frei, err := e.standFreigeben(ctx, st, alt, -1); err == nil && frei {
			_ = e.ereignisSpeichern(ctx, id, "freigabe", &nr, alt, fmt.Sprintf("Stand %d freigegeben", alt))
		}
		return e.ereignisSpeichern(ctx, id, "stand", &nr, lane,
			fmt.Sprintf("%s wechselt von Stand %d auf Stand %d", p.Name, alt, lane))
	}
	return e.standAendern(ctx, st, nr, lane, scheibe)
}

// TransferSession: Standaktion "Transfer" (Store.TransferSession) unter der
// Sperre der Engine, damit keine Auswertung mit dem alten Stand dazwischen
// läuft. Noch nicht ausgewertete Schüsse werden vorher gewertet.
func (e *SpielEngine) TransferSession(ctx context.Context, sessionID string, toLaneNo int) error {
	e.verarbeiteAlle(ctx)
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.store.TransferSession(ctx, sessionID, toLaneNo)
}

// SpielerFortsetzen: pausierten Spieler wieder mitspielen lassen; sein Stand
// (oder der angegebene) wird bei Bedarf wieder belegt.
func (e *SpielEngine) SpielerFortsetzen(ctx context.Context, id string, nr, lane int, scheibe string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	st, p, err := e.laufendesSpielSpieler(ctx, id, nr)
	if err != nil {
		return err
	}
	if !st.Zustand.Pausiert[nr] {
		return errBadRequest(p.Name + " ist nicht pausiert")
	}
	if err := e.standAendern(ctx, st, nr, lane, scheibe); err != nil {
		return err
	}
	if err := e.ereignisSpeichern(ctx, id, "weiter", &nr, st.Spiel.Spieler[nr].LaneNo, p.Name+" spielt wieder mit"); err != nil {
		return err
	}
	st, err = e.laden(ctx, id)
	if err != nil {
		return err
	}
	return e.zustandSpeichern(ctx, st)
}

// ----------------------------------------------------------------------------
// Unterbrechen und (auch an einem anderen Tag) fortsetzen
// ----------------------------------------------------------------------------

// Unterbrechen: alle Stände freigeben, Spielstand bleibt erhalten.
func (e *SpielEngine) Unterbrechen(ctx context.Context, id string) error {
	// noch nicht verarbeitete Schüsse vorher werten (sperrt selbst)
	_ = e.verarbeite(ctx, id)
	e.mu.Lock()
	defer e.mu.Unlock()
	tag, err := e.store.pool.Exec(ctx, `
		UPDATE spiele SET status = 'unterbrochen' WHERE id = $1 AND status = 'laeuft'`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errBadRequest("Spiel läuft nicht")
	}
	e.sessionsBeenden(ctx, id, "finished")
	return e.ereignisSpeichern(ctx, id, "unterbrechen", nil, 0, "Spiel unterbrochen – alle Stände freigegeben")
}

// SpielStandZuordnung: Stand und Scheibe eines Spielers beim Fortsetzen.
type SpielStandZuordnung struct {
	Nr      int    `json:"nr"`
	LaneNo  int    `json:"lane_no"`
	Scheibe string `json:"scheibe"`
}

// Fortsetzen: unterbrochenes Spiel wieder aufnehmen. Die Stände werden neu
// belegt - je Spieler der angegebene (sonst der bisherige) Stand. Belegt
// werden nur Stände mit Spielern, die noch aktiv mitspielen (pausierte
// bekommen ihren Stand beim Fortsetzen des Spielers). Ist ein Stand belegt
// oder nicht nutzbar, wird nichts belegt und alle Problemstände gemeldet.
func (e *SpielEngine) Fortsetzen(ctx context.Context, id string, zu []SpielStandZuordnung) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	st, err := e.laden(ctx, id)
	if err != nil {
		return errBadRequest("Spiel nicht gefunden")
	}
	if st.Spiel.Status != "unterbrochen" {
		return errBadRequest("Spiel ist nicht unterbrochen")
	}
	sp, z := &st.Spiel, &st.Zustand
	z.vervollstaendigen()
	neu := make([]SpielSpieler, len(sp.Spieler))
	copy(neu, sp.Spieler)
	for _, a := range zu {
		if a.Nr < 0 || a.Nr >= len(neu) {
			return errBadRequest("Spieler nicht gefunden")
		}
		if a.LaneNo > 0 {
			neu[a.Nr].LaneNo = a.LaneNo
		}
		if a.Scheibe == "LG" || a.Scheibe == "LP" {
			neu[a.Nr].Scheibe = a.Scheibe
		}
	}
	imSpiel := func(i int) bool { return i >= len(z.Platz) || z.Platz[i] == 0 }
	scheibe := map[int]int{} // Stand -> erster Spieler (Scheibe muss gleich sein)
	aktiv := map[int][]int{} // Stand -> aktive Spieler
	var reihenfolge []int
	for i, p := range neu {
		if !imSpiel(i) {
			continue
		}
		if j, ok := scheibe[p.LaneNo]; ok && neu[j].Scheibe != p.Scheibe {
			return errBadRequest(fmt.Sprintf("Stand %d: %s (%s) und %s (%s) – alle Spieler eines Stands brauchen dieselbe Scheibe",
				p.LaneNo, neu[j].Name, neu[j].Scheibe, p.Name, p.Scheibe))
		} else if !ok {
			scheibe[p.LaneNo] = i
		}
		if !z.Pausiert[i] {
			if aktiv[p.LaneNo] == nil {
				reihenfolge = append(reihenfolge, p.LaneNo)
			}
			aktiv[p.LaneNo] = append(aktiv[p.LaneNo], i)
		}
	}
	sort.Ints(reihenfolge)
	angelegt := map[int]string{}
	abbrechen := func() {
		for _, sid := range angelegt {
			_ = e.store.SetSessionStatus(ctx, sid, "aborted")
		}
	}
	var probleme []string
	for _, lane := range reihenfolge {
		ps := aktiv[lane]
		discID, err := e.store.spielDisziplin(ctx, neu[ps[0]].Scheibe, sp.Optionen)
		if err != nil {
			abbrechen()
			return err
		}
		shooter := ""
		if len(ps) == 1 {
			shooter = neu[ps[0]].ShooterID
		}
		sid, err := e.store.AssignLane(ctx, lane, shooter, discID, "")
		switch {
		case errors.Is(err, ErrLaneBusy):
			probleme = append(probleme, fmt.Sprintf("Stand %d ist belegt", lane))
			continue
		case errors.Is(err, ErrLanePSPending):
			probleme = append(probleme, fmt.Sprintf("Stand %d %s", lane, psPendingMsg))
			continue
		case errors.Is(err, ErrLaneInSelfService):
			probleme = append(probleme, fmt.Sprintf("Stand %d ist für die Preisschießen-Selbstbedienung reserviert", lane))
			continue
		case err != nil:
			probleme = append(probleme, fmt.Sprintf("Stand %d: %v", lane, err))
			continue
		}
		angelegt[lane] = sid
		if err := e.store.SetSessionStatus(ctx, sid, "match"); err != nil {
			probleme = append(probleme, fmt.Sprintf("Stand %d: %v", lane, err))
		}
	}
	if len(probleme) > 0 {
		abbrechen()
		return errBadRequest(strings.Join(probleme, "; ") + " – bitte anderen Stand wählen oder den Stand freigeben")
	}
	tx, err := e.store.pool.Begin(ctx)
	if err != nil {
		abbrechen()
		return err
	}
	defer tx.Rollback(ctx)
	for i, p := range neu {
		if p.LaneNo != sp.Spieler[i].LaneNo || p.Scheibe != sp.Spieler[i].Scheibe {
			if _, err := tx.Exec(ctx, `UPDATE spiel_spieler SET lane_no = $3, scheibe = $4 WHERE spiel_id = $1 AND nr = $2`,
				id, i, p.LaneNo, p.Scheibe); err != nil {
				abbrechen()
				return err
			}
		}
	}
	for lane, sid := range angelegt {
		if _, err := tx.Exec(ctx, `
			INSERT INTO spiel_staende (spiel_id, lane_no, session_id) VALUES ($1, $2, $3)
			ON CONFLICT DO NOTHING`, id, lane, sid); err != nil {
			abbrechen()
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE spiele SET status = 'laeuft' WHERE id = $1 AND status = 'unterbrochen'`, id); err != nil {
		abbrechen()
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		abbrechen()
		return err
	}
	_ = e.ereignisSpeichern(ctx, id, "fortsetzen", nil, 0, "Spiel fortgesetzt")
	for i, p := range neu {
		alt := sp.Spieler[i]
		if p.LaneNo != alt.LaneNo {
			nr := i
			_ = e.ereignisSpeichern(ctx, id, "stand", &nr, p.LaneNo,
				fmt.Sprintf("%s wechselt von Stand %d auf Stand %d", p.Name, alt.LaneNo, p.LaneNo))
		}
	}
	return nil
}

// Werten: Spiel vorzeitig beenden, Plätze nach erreichter Position.
func (e *SpielEngine) Werten(ctx context.Context, id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	st, err := e.laden(ctx, id)
	if err != nil {
		return errBadRequest("Spiel nicht gefunden")
	}
	if st.Spiel.Status != "laeuft" && st.Spiel.Status != "unterbrochen" {
		return errBadRequest("nur in einem laufenden oder unterbrochenen Spiel möglich")
	}
	if err := e.ereignisSpeichern(ctx, id, "ende", nil, 0, "Spiel von der Spielleitung beendet – Wertung nach Position"); err != nil {
		return err
	}
	if st, err = e.laden(ctx, id); err != nil {
		return err
	}
	return e.zustandSpeichern(ctx, st)
}

// ----------------------------------------------------------------------------
// Anzeige-Schnellbelegung
// ----------------------------------------------------------------------------

type spielSlotParams struct {
	SpielID string          `json:"spiel_id"`
	Prev    json.RawMessage `json:"prev,omitempty"` // {"type","params"} der vorherigen Belegung
}

func (s *Store) SpielAnzeigeBelegen(ctx context.Context, spielID string, slotID int) error {
	slot, err := s.GetAnzeigeSlot(ctx, slotID)
	if err != nil {
		return errBadRequest("Anzeige nicht gefunden")
	}
	p := spielSlotParams{SpielID: spielID}
	if slot.Type == "spiel" {
		var alt spielSlotParams
		_ = json.Unmarshal(slot.Params, &alt)
		p.Prev = alt.Prev
		if alt.SpielID != "" && alt.SpielID != spielID {
			_, _ = s.pool.Exec(ctx, `UPDATE spiele SET anzeige_id = NULL WHERE id = $1`, alt.SpielID)
		}
	} else {
		p.Prev, _ = json.Marshal(map[string]any{"type": slot.Type, "params": slot.Params})
	}
	// das Spiel belegt höchstens eine Anzeige: eine bisherige zurückgeben
	var bisher *int16
	_ = s.pool.QueryRow(ctx, `SELECT anzeige_id FROM spiele WHERE id = $1`, spielID).Scan(&bisher)
	if bisher != nil && int(*bisher) != slotID {
		if err := s.SpielAnzeigeFreigeben(ctx, spielID); err != nil {
			return err
		}
	}
	slot.Type = "spiel"
	slot.Params, _ = json.Marshal(p)
	if err := s.UpdateAnzeigeSlot(ctx, slot); err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `UPDATE spiele SET anzeige_id = $2 WHERE id = $1`, spielID, slotID)
	return err
}

// SpielAnzeigeFreigeben stellt die vorherige Belegung der Anzeige wieder her.
func (s *Store) SpielAnzeigeFreigeben(ctx context.Context, spielID string) error {
	var anz *int16
	if err := s.pool.QueryRow(ctx, `SELECT anzeige_id FROM spiele WHERE id = $1`, spielID).Scan(&anz); err != nil {
		return err
	}
	if anz == nil {
		return nil
	}
	slot, err := s.GetAnzeigeSlot(ctx, int(*anz))
	if err == nil && slot.Type == "spiel" {
		var p spielSlotParams
		_ = json.Unmarshal(slot.Params, &p)
		if p.SpielID == spielID {
			var prev struct {
				Type   string          `json:"type"`
				Params json.RawMessage `json:"params"`
			}
			_ = json.Unmarshal(p.Prev, &prev)
			if prev.Type == "" || prev.Type == "spiel" {
				prev.Type, prev.Params = defaultAnzeigeSlot1.Type, defaultAnzeigeSlot1.Params
			}
			slot.Type, slot.Params = prev.Type, prev.Params
			if err := s.UpdateAnzeigeSlot(ctx, slot); err != nil {
				return err
			}
		}
	}
	_, err = s.pool.Exec(ctx, `UPDATE spiele SET anzeige_id = NULL WHERE id = $1`, spielID)
	return err
}

// ----------------------------------------------------------------------------
// Stand-PC: Spielinformation je Stand
// ----------------------------------------------------------------------------

type spielStandFigur struct {
	Name  string `json:"name"`
	Farbe string `json:"farbe"`
	Pos   int    `json:"pos"`
	Platz int    `json:"platz,omitempty"`
	// von der Spielleitung pausiert (setzt aus)
	Pausiert bool `json:"pausiert,omitempty"`
}

type SpielLaneInfo struct {
	SpielID  string `json:"spiel_id"`
	Name     string `json:"name"`
	TypName  string `json:"typ_name"`
	WertArt  string `json:"wert_art"`            // Vorwärtszug: ring | zehntel
	RueckArt string `json:"rueck_art,omitempty"` // Rückwärtszug: ring | zehntel (leer = ohne)
	// Spielscheibe (Ringe 1–6): "Zehntel" sind Sechstel
	Spielscheibe bool              `json:"spielscheibe,omitempty"`
	Ende         bool              `json:"ende"`
	Dran         bool              `json:"dran"`             // dieser Stand ist am Zug
	AmZug        *spielStandFigur  `json:"am_zug"`           // wer gerade dran ist
	AmZugLane    int               `json:"am_zug_lane"`      // an welchem Stand
	Hier         []spielStandFigur `json:"hier"`             // Spieler dieses Stands
	Hinweis      string            `json:"hinweis"`          // z.B. Schuss nicht gewertet
	Letzter      string            `json:"letzter"`          // letzter Zug (alle Stände)
	Rangliste    []spielStandFigur `json:"rangliste"`        // bei Spielende
	Ziel         int               `json:"ziel,omitempty"`   // Zielfeld (Schlammrennen 100)
	Runde        int               `json:"runde,omitempty"`  // Runde nach dem ersten Zieleinlauf
	Runden       int               `json:"runden,omitempty"` // höchstens so viele Runden
	// Ringkampf: Position = Punkte, Runden zählen alle Schüsse, übriger
	// Vorrat als Text ("10×3 · 9×– · 8×4")
	Punkte       bool   `json:"punkte,omitempty"`
	RundenGesamt bool   `json:"runden_gesamt,omitempty"`
	Vorrat       string `json:"vorrat,omitempty"`
	// weitere Spielinfo für den Stand ("Seil 5 zu Rot · Markierung 15")
	Zusatz string `json:"zusatz,omitempty"`
	// StandAnzeige: Spielbrett verkleinert in der Anzeige am Stand-PC
	// einblenden (Option beim Anlegen); der Stand-PC holt die Brettdaten
	// über GET /spiel-brett.json (standpc/spiel.go).
	StandAnzeige bool `json:"stand_anzeige,omitempty"`
	// Einheit der Position statt "Feld" (z.B. "Steine"; leer = Feld/Punkte)
	Einheit string `json:"einheit,omitempty"`
}

func (e *SpielEngine) LaneInfo(ctx context.Context, laneNo int) (*SpielLaneInfo, error) {
	var id string
	err := e.store.pool.QueryRow(ctx, `
		SELECT sp.id FROM spiele sp
		JOIN spiel_staende st ON st.spiel_id = sp.id
		JOIN sessions se ON se.id = st.session_id
		WHERE st.lane_no = $1
		  AND ((sp.status = 'laeuft' AND se.status IN ('assigned','sighting','match','paused'))
		       OR (sp.status = 'beendet' AND sp.finished_at > now() - interval '3 minutes'
		           AND EXISTS (SELECT 1 FROM spiel_spieler p WHERE p.spiel_id = sp.id AND p.lane_no = $1)
		           AND NOT EXISTS (SELECT 1 FROM sessions s2 JOIN lanes l ON l.id = s2.lane_id
		                           WHERE l.lane_no = $1 AND s2.status IN ('assigned','sighting','match','paused'))))
		ORDER BY sp.status = 'laeuft' DESC, sp.started_at DESC LIMIT 1`, laneNo).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	st, err := e.laden(ctx, id)
	if err != nil {
		return nil, err
	}
	sp, z := st.Spiel, st.Zustand
	info := &SpielLaneInfo{SpielID: sp.ID, Name: sp.Name, TypName: sp.TypName, WertArt: sp.Optionen.Wert,
		RueckArt:     map[string]string{"ring": "ring", "zehntel": "zehntel"}[sp.Optionen.Rueck],
		Spielscheibe: sp.Optionen.spielscheibe(),
		StandAnzeige: sp.Optionen.StandAnzeige,
		Ende:         z.Ende, Hier: []spielStandFigur{}, Rangliste: []spielStandFigur{}}
	var b struct {
		Felder int `json:"felder"`
	}
	_ = json.Unmarshal(sp.Brett, &b)
	info.Ziel = b.Felder
	info.Runde, info.Runden = z.Runde, sp.Optionen.Runden
	if sp.Typ == "ringkampf" {
		info.Punkte, info.RundenGesamt, info.Ziel = true, true, 0
		info.Vorrat = ringkampfVorratText(sp.Brett, z.Vorrat)
	}
	if sp.Typ == "tauziehen" {
		info.Punkte, info.RundenGesamt, info.Ziel = true, true, 0
		info.Zusatz = fmt.Sprintf("%s · Markierung %d", tauziehenSeilText(z.Seil), tauziehenBrettLesen(sp.Brett).Markierung)
		info.Einheit = "gezogen"
	}
	if sp.Typ == "turmbau" {
		info.Punkte, info.RundenGesamt, info.Ziel = true, true, 0
		info.Zusatz, info.Einheit = turmZusatz(sp.Brett, &z), "Steine"
	}
	figur := func(i int) spielStandFigur {
		p := sp.Spieler[i]
		f := spielStandFigur{Name: p.Name, Farbe: p.Farbe}
		if i < len(z.Pos) {
			f.Pos, f.Platz = z.Pos[i], z.Platz[i]
		}
		if i < len(z.Pausiert) {
			f.Pausiert = z.Pausiert[i] && !z.Ende
		}
		return f
	}
	for i, p := range sp.Spieler {
		if p.LaneNo == laneNo {
			info.Hier = append(info.Hier, figur(i))
		}
	}
	if !z.Ende && z.Dran >= 0 && z.Dran < len(sp.Spieler) {
		f := figur(z.Dran)
		info.AmZug = &f
		info.AmZugLane = sp.Spieler[z.Dran].LaneNo
		info.Dran = info.AmZugLane == laneNo
	}
	if z.Ende {
		for platz := 1; platz <= len(sp.Spieler); platz++ {
			for i := range sp.Spieler {
				if z.Platz[i] == platz {
					info.Rangliste = append(info.Rangliste, figur(i))
				}
			}
		}
	}
	for i := len(st.Zuege) - 1; i >= 0; i-- {
		zg := st.Zuege[i]
		if zg.Art == "schuss" && zg.Gewertet && !zg.Zurueck && zg.SpielerNr != nil && *zg.SpielerNr < len(sp.Spieler) {
			var erg ZugErgebnis
			_ = json.Unmarshal(zg.Ergebnis, &erg)
			info.Letzter = sp.Spieler[*zg.SpielerNr].Name + ": " + erg.Text
			break
		}
	}
	// Hinweis nur, wenn der jüngste Schuss dieses Stands (< 10 s) nicht zählte
	for i := len(st.Zuege) - 1; i >= 0; i-- {
		zg := st.Zuege[i]
		if zg.LaneNo != laneNo || zg.Art != "schuss" {
			continue
		}
		if !zg.Gewertet && time.Since(zg.Ts) < 10*time.Second {
			var h struct {
				Text string `json:"text"`
			}
			_ = json.Unmarshal(zg.Ergebnis, &h)
			info.Hinweis = "Schuss " + h.Text
		}
		break
	}
	return info, nil
}

// ----------------------------------------------------------------------------
// HTTP
// ----------------------------------------------------------------------------

func (a *APIServer) spielTypen(w http.ResponseWriter, r *http.Request) (any, error) {
	return SpielTypen(), nil
}

func (a *APIServer) listSpiele(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.ListSpiele(r.Context())
}

func (a *APIServer) getSpiel(w http.ResponseWriter, r *http.Request) (any, error) {
	return a.store.GetSpiel(r.Context(), r.PathValue("id"))
}

func (a *APIServer) createSpiel(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireTile(w, r, "spiele"); err != nil {
		return nil, err
	}
	body, err := decodeBody[spielEingabe](r)
	if err != nil {
		return nil, errBadRequest("ungültige Eingabe")
	}
	id, err := a.store.CreateSpiel(r.Context(), body)
	if err != nil {
		return nil, err
	}
	w.WriteHeader(http.StatusCreated)
	return map[string]string{"id": id}, nil
}

func (a *APIServer) updateSpiel(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireTile(w, r, "spiele"); err != nil {
		return nil, err
	}
	body, err := decodeBody[spielEingabe](r)
	if err != nil {
		return nil, errBadRequest("ungültige Eingabe")
	}
	return map[string]bool{"ok": true}, a.store.UpdateSpiel(r.Context(), r.PathValue("id"), body)
}

func (a *APIServer) deleteSpiel(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireTile(w, r, "spiele"); err != nil {
		return nil, err
	}
	ctx, id := r.Context(), r.PathValue("id")
	var status string
	if err := a.store.pool.QueryRow(ctx, `SELECT status FROM spiele WHERE id = $1`, id).Scan(&status); err != nil {
		return nil, errBadRequest("Spiel nicht gefunden")
	}
	if status == "laeuft" {
		return nil, errBadRequest("laufendes Spiel zuerst abbrechen")
	}
	if err := a.store.SpielAnzeigeFreigeben(ctx, id); err != nil {
		return nil, err
	}
	_, err := a.store.pool.Exec(ctx, `DELETE FROM spiele WHERE id = $1`, id)
	return map[string]bool{"ok": true}, err
}

func (a *APIServer) spielAktion(fn func(ctx context.Context, id string) error) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		if _, err := a.requireTile(w, r, "spiele"); err != nil {
			return nil, err
		}
		if err := fn(r.Context(), r.PathValue("id")); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, nil
	}
}

// spielStandAnzeige: POST /api/spiele/{id}/stand-anzeige {an} - Spielbrett
// in der Anzeige am Stand-PC ein-/ausblenden, auch während das Spiel läuft
// (die Stand-PCs übernehmen es mit der nächsten Spielinfo-Abfrage, ~1 s).
func (a *APIServer) spielStandAnzeige(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireTile(w, r, "spiele"); err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		An bool `json:"an"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungültige Eingabe")
	}
	tag, err := a.store.pool.Exec(r.Context(), `
		UPDATE spiele SET optionen = CASE WHEN $2 THEN optionen || '{"stand_anzeige": true}'::jsonb
		                                  ELSE optionen - 'stand_anzeige' END
		WHERE id = $1 AND status IN ('vorbereitet', 'laeuft', 'unterbrochen')`, r.PathValue("id"), body.An)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, errBadRequest("nur bei einem vorbereiteten, laufenden oder unterbrochenen Spiel möglich")
	}
	return map[string]bool{"ok": true}, nil
}

// spielFortsetzen: POST /api/spiele/{id}/fortsetzen {zuordnung: [{nr, lane_no, scheibe}]}
func (a *APIServer) spielFortsetzen(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireTile(w, r, "spiele"); err != nil {
		return nil, err
	}
	type eingabe struct {
		Zuordnung []SpielStandZuordnung `json:"zuordnung"`
	}
	var body eingabe
	var err error
	if r.ContentLength != 0 {
		if body, err = decodeBody[eingabe](r); err != nil {
			return nil, errBadRequest("ungültige Eingabe")
		}
	}
	if err := a.spiele.Fortsetzen(r.Context(), r.PathValue("id"), body.Zuordnung); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, nil
}

// spielSpielerAktion: POST /api/spiele/{id}/spieler/{nr}/{aktion}
//
//	pause    {freigeben}       Spieler setzt aus (optional Stand frei)
//	weiter   {lane_no,scheibe} wieder mitspielen (optional anderer Stand)
//	stand    {lane_no,scheibe} auf anderen Stand legen
//	freigabe                   Stand des pausierten Spielers freigeben
func (a *APIServer) spielSpielerAktion(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireTile(w, r, "spiele"); err != nil {
		return nil, err
	}
	nr, err := strconv.Atoi(r.PathValue("nr"))
	if err != nil {
		return nil, errBadRequest("ungültige Spielernummer")
	}
	type eingabe struct {
		Freigeben bool   `json:"freigeben"`
		LaneNo    int    `json:"lane_no"`
		Scheibe   string `json:"scheibe"`
	}
	var body eingabe
	if r.ContentLength != 0 {
		if body, err = decodeBody[eingabe](r); err != nil {
			return nil, errBadRequest("ungültige Eingabe")
		}
	}
	ctx, id := r.Context(), r.PathValue("id")
	switch r.PathValue("aktion") {
	case "pause":
		err = a.spiele.SpielerPausieren(ctx, id, nr, body.Freigeben)
	case "weiter":
		err = a.spiele.SpielerFortsetzen(ctx, id, nr, body.LaneNo, body.Scheibe)
	case "stand":
		err = a.spiele.SpielerStand(ctx, id, nr, body.LaneNo, body.Scheibe)
	case "freigabe":
		err = a.spiele.StandFreigeben(ctx, id, nr)
	default:
		return nil, errBadRequest("unbekannte Aktion")
	}
	if err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, nil
}

func (a *APIServer) spielAnzeigeBelegen(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireTile(w, r, "spiele"); err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		AnzeigeID int `json:"anzeige_id"`
	}](r)
	if err != nil || body.AnzeigeID <= 0 {
		return nil, errBadRequest("Anzeige wählen")
	}
	return map[string]bool{"ok": true}, a.store.SpielAnzeigeBelegen(r.Context(), r.PathValue("id"), body.AnzeigeID)
}

func (a *APIServer) spielAnzeigeDaten(w http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	sp, err := a.store.GetSpiel(ctx, r.PathValue("id"))
	if err != nil {
		return nil, errBadRequest("Spiel nicht gefunden")
	}
	zuege, err := a.store.spielZuegeLaden(ctx, sp.ID)
	if err != nil {
		return nil, err
	}
	return SpielAnzeige{Spiel: sp, Zuege: zuege}, nil
}

func (a *APIServer) laneSpiel(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungültige Standnummer")
	}
	info, err := a.spiele.LaneInfo(r.Context(), no)
	if err != nil {
		return nil, err
	}
	if info == nil {
		return nil, nil
	}
	return info, nil
}
