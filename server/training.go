// ============================================================================
// training.go – Trainingswettkampf mit virtuellen Gegnern (migrations/126).
//
// Ein Trainingswettkampf ist ein normaler Einzel- oder Rundenwettkampf mit
// events.training = true. Virtuelle Gegner sind echte Starter mit einem
// virtuellen Schützen (shooters.virtual) - ihre Schüsse schreibt der Server
// zur geplanten Zeit in eine eigene Session auf der virtuellen Bahn
// (migrations/057, entry_source 'virtuell'). Dadurch rechnen Ergebnisliste,
// Rundenwettkampf-Auswertung, PDF, grafische Ansicht und die Anzeigen ohne
// Sonderfall mit.
//
// Gegner-Arten:
//   - stufe:    Leistungsstufe (Schnitt je 10 Schuss in Zehntel ± Bereich je
//     Serie) und Tempo (Anteil der Wertungszeit). Die Treffer
//     liegen normalverteilt um die Mitte, Ring/Zehntel/Teiler
//     rechnet der Scorer der Scheibe - Ganzring ergibt sich daraus
//     (rund 5 Ringe je 10 Schuss weniger).
//   - ergebnis: vorhandenes Ergebnis derselben Disziplin, zeitlich wie
//     ursprünglich geschossen (fired_at ab Wertungsbeginn).
//
// Start: sobald der erste echte Starter des Wettkampfs in die Wertung geht
// (sessions.match_started_at bzw. erster Wertungsschuss), beginnen alle
// Gegner mit diesem Zeitpunkt. Wertungszeit: events.training_zeit_s, sonst
// die Wertungszeit der Disziplin, sonst 75 s je Schuss.
//
// Rundenwettkampf: Heim = echte Mannschaft, Gast = virtuelle Mannschaft mit
// so vielen Gegnern wie die Heim-Mannschaft Starter hat (Paarungen gleich
// nummeriert).
// ============================================================================
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"math/rand"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// ── Stufen und Tempi ────────────────────────────────────────────────────────

type trainingStufe struct {
	Key     string  `json:"key"`
	Name    string  `json:"name"`
	Schnitt float64 `json:"schnitt"` // Zehntel je 10 Schuss
	Bereich float64 `json:"bereich"` // ± je Serie (auf 10 Schuss)
}

var trainingStufen = []trainingStufe{
	{"neuling", "Neuling", 60, 15},
	{"anfaenger", "Anfänger", 70, 10},
	{"ungeuebt", "Ungeübt", 80, 9},
	{"erfahren", "Erfahren", 90, 7},
	{"gut", "Gut", 95, 6},
	{"sehr_gut", "Sehr gut", 99, 4},
	{"profi", "Profi", 102, 3},
	{"olympia", "Olympia", 104, 2},
}

type trainingTempo struct {
	Key    string  `json:"key"`
	Name   string  `json:"name"`
	Anteil float64 `json:"anteil"` // fertig nach diesem Anteil der Wertungszeit
	// Bummler: die erste Hälfte der Schüsse braucht 70 % der Zeit, der Rest
	// muss sich bis 99 % beeilen
	Bummler bool `json:"bummler,omitempty"`
}

var trainingTempi = []trainingTempo{
	{"sehr_schnell", "sehr schnell", 0.50, false},
	{"schnell", "schnell", 0.70, false},
	{"mittel", "mittel", 0.80, false},
	{"langsam", "langsam", 0.90, false},
	{"sehr_langsam", "sehr langsam", 0.99, false},
	{"zu_langsam", "zu langsam", 0.99, true},
}

func stufeByKey(k string) (trainingStufe, bool) {
	for _, s := range trainingStufen {
		if s.Key == k {
			return s, true
		}
	}
	return trainingStufe{}, false
}

func tempoByKey(k string) (trainingTempo, bool) {
	for _, t := range trainingTempi {
		if t.Key == k {
			return t, true
		}
	}
	return trainingTempo{}, false
}

// Vornamen für Gegner ohne eigenen Namen ("Anna Neuling").
var trainingVornamen = []string{"Anna", "Ben", "Clara", "David", "Emma", "Felix", "Greta", "Hannes",
	"Ida", "Jonas", "Klara", "Lukas", "Mia", "Noah", "Olga", "Paul", "Rosa", "Simon", "Tilda", "Vito"}

// ── Plan ────────────────────────────────────────────────────────────────────

// planSchuss: ein Schuss des Gegners, T in ms ab Wertungsbeginn.
type planSchuss struct {
	T      int64    `json:"t"`
	X      *float64 `json:"x,omitempty"` // mm, nil = ohne Trefferlage
	Y      *float64 `json:"y,omitempty"`
	Ring   int      `json:"ring"`
	Dec    float64  `json:"dec"`
	Teiler *float64 `json:"teiler,omitempty"` // 1/100 mm
	Innen  bool     `json:"innen,omitempty"`
	Serie  int      `json:"serie"`
	Teil   *int     `json:"teil,omitempty"` // mehrteilige Disziplin (nur Wiedergabe)
}

// trainingZeiten verteilt n Schüsse auf die Wertungszeit T (s) nach Tempo:
// Abstände streuen ±40 %, der letzte Schuss fällt genau auf das Ende.
func trainingZeiten(n int, T float64, tempo trainingTempo, rng *rand.Rand) []int64 {
	if n <= 0 {
		return nil
	}
	abschnitt := func(k int, von, bis float64) []float64 {
		if k <= 0 {
			return nil
		}
		iv := make([]float64, k)
		sum := 0.0
		for i := range iv {
			iv[i] = 0.6 + 0.8*rng.Float64()
			sum += iv[i]
		}
		out := make([]float64, k)
		t := von
		for i := range iv {
			t += iv[i] / sum * (bis - von)
			out[i] = t
		}
		return out
	}
	var ts []float64
	if tempo.Bummler {
		h := (n + 1) / 2
		ts = append(abschnitt(h, 0, 0.70*T), abschnitt(n-h, 0.70*T, 0.99*T)...)
	} else {
		ts = abschnitt(n, 0, tempo.Anteil*T)
	}
	out := make([]int64, n)
	for i, t := range ts {
		out[i] = int64(math.Round(t * 1000))
	}
	return out
}

// trainingSigma: Streuung (mm, je Achse) für einen mittleren Zehntelwert m
// je Schuss auf dieser Scheibe - numerisch über die Rayleigh-Verteilung des
// Abstands, damit Kappung bei 10,9 und Ringgrenzen mitgerechnet sind.
func trainingSigma(sc *Scorer, m float64) float64 {
	erwartung := func(sigma float64) float64 {
		const steps = 600
		rMax := 6 * sigma
		dr := rMax / steps
		sum, w := 0.0, 0.0
		for i := 0; i < steps; i++ {
			r := (float64(i) + 0.5) * dr
			p := r / (sigma * sigma) * math.Exp(-r*r/(2*sigma*sigma)) * dr
			sum += p * sc.Score(r, 0).Decimal
			w += p
		}
		return sum / w
	}
	lo, hi := 0.01, 200.0
	if erwartung(lo) <= m {
		return lo
	}
	for i := 0; i < 60; i++ {
		mid := math.Sqrt(lo * hi)
		if erwartung(mid) > m {
			lo = mid
		} else {
			hi = mid
		}
	}
	return math.Sqrt(lo * hi)
}

// trainingStufenPlan erzeugt die Schüsse eines Stufen-Gegners: je Serie ein
// Ziel im Bereich Schnitt ± Bereich (auf die Serienlänge umgerechnet), die
// Serie wird so oft gewürfelt, bis ihre Summe nahe am Ziel liegt.
func trainingStufenPlan(sc *Scorer, n, proSerie int, T float64, stufe trainingStufe, tempo trainingTempo, rng *rand.Rand) []planSchuss {
	if proSerie <= 0 {
		proSerie = 10
	}
	zeiten := trainingZeiten(n, T, tempo, rng)
	sigmaCache := map[int]float64{}
	sigmaFuer := func(m float64) float64 {
		k := int(math.Round(m * 100))
		if s, ok := sigmaCache[k]; ok {
			return s
		}
		s := trainingSigma(sc, m)
		sigmaCache[k] = s
		return s
	}
	out := make([]planSchuss, 0, n)
	for start, serie := 0, 1; start < n; start, serie = start+proSerie, serie+1 {
		k := min(proSerie, n-start)
		faktor := float64(k) / 10
		ziel := (stufe.Schnitt + (2*rng.Float64()-1)*stufe.Bereich) * faktor
		ziel = math.Min(ziel, 10.9*float64(k))
		toleranz := math.Max(1.0, 0.3*stufe.Bereich*faktor)
		sigma := sigmaFuer(ziel / float64(k))
		var best []planSchuss
		bestAbw := math.Inf(1)
		for versuch := 0; versuch < 300 && bestAbw > toleranz; versuch++ {
			ser := make([]planSchuss, k)
			sum := 0.0
			for i := range ser {
				x := math.Round(rng.NormFloat64()*sigma*100) / 100
				y := math.Round(rng.NormFloat64()*sigma*100) / 100
				res := sc.Score(x, y)
				t := res.CenterDistance
				ser[i] = planSchuss{X: &x, Y: &y, Ring: res.Ring, Dec: res.Decimal, Teiler: &t, Innen: res.InnerTen, Serie: serie}
				sum += res.Decimal
			}
			if abw := math.Abs(sum - ziel); abw < bestAbw {
				best, bestAbw = ser, abw
			}
		}
		out = append(out, best...)
	}
	for i := range out {
		out[i].T = zeiten[i]
	}
	return out
}

// ── Datenbank ───────────────────────────────────────────────────────────────

// TrainingGegner: Einstellung und Zustand eines virtuellen Gegners.
type TrainingGegner struct {
	ID              string `json:"id"`
	ShooterID       string `json:"shooter_id"`
	StarterID       string `json:"starter_id"`
	Name            string `json:"name"`
	Art             string `json:"art"` // stufe | ergebnis
	Stufe           string `json:"stufe"`
	Tempo           string `json:"tempo"`
	QuelleSessionID string `json:"quelle_session_id,omitempty"`
	QuelleText      string `json:"quelle_text,omitempty"`
	SessionID       string `json:"session_id,omitempty"`
	PairNo          *int   `json:"pair_no,omitempty"`
	// Zustand: wartet | laeuft | fertig
	Status    string   `json:"status"`
	Schuesse  int      `json:"schuesse"`
	Ergebnis  *float64 `json:"ergebnis,omitempty"`
	SortOrder int      `json:"sort_order"`
}

type trainingDisziplin struct {
	ID, TargetID   string
	Schuesse       int
	ProSerie       int
	Zehntel        bool
	MatchTimeS     *int
	Mehrteilig     bool
	Glueck         bool
	TrainingZeitS  *int
	EventTyp       string
	EventTraining  bool
	EventStatus    string
	EventName      string
	EventModus     string
	EventBestOf    int
	DisziplinName  string
	TrainingFehler string // Stufen-Gegner nicht möglich (Grund)
}

// trainingEventDisziplin lädt Wettkampf und Disziplin für die Gegner.
func (s *Store) trainingEventDisziplin(ctx context.Context, eventID string) (*trainingDisziplin, error) {
	var d trainingDisziplin
	var parts []byte
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(d.id::text,''), COALESCE(d.target_id::text,''), COALESCE(d.match_shot_count,0),
		       COALESCE(d.shots_per_series,10), COALESCE(d.decimal_scoring,true), d.match_time_s,
		       COALESCE(d.parts::text,''), COALESCE(d.name,''),
		       e.training_zeit_s, COALESCE(e.type,''), e.training, e.status::text, e.name,
		       COALESCE(e.runde_modus,'mannschaft'), COALESCE(e.best_of,0)
		FROM events e LEFT JOIN disciplines d ON d.id = e.discipline_id
		WHERE e.id::text = $1`, eventID).Scan(&d.ID, &d.TargetID, &d.Schuesse, &d.ProSerie, &d.Zehntel, &d.MatchTimeS,
		&parts, &d.DisziplinName, &d.TrainingZeitS, &d.EventTyp, &d.EventTraining, &d.EventStatus, &d.EventName,
		&d.EventModus, &d.EventBestOf)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound("Wettkampf nicht gefunden")
	}
	if err != nil {
		return nil, err
	}
	p := strings.TrimSpace(string(parts))
	d.Mehrteilig = p != "" && p != "null" && p != "[]"
	switch {
	case d.ID == "":
		d.TrainingFehler = "Für virtuelle Gegner braucht der Wettkampf eine Disziplin."
	case d.Mehrteilig:
		d.TrainingFehler = "Mehrteilige Disziplin: nur vorhandene Ergebnisse als Gegner möglich."
	}
	if d.TargetID != "" && d.TrainingFehler == "" {
		if td, err := s.LoadTargetDef(ctx, d.TargetID); err == nil && td.Glueck != nil {
			d.Glueck = true
			d.TrainingFehler = "Glücksscheibe: nur vorhandene Ergebnisse als Gegner möglich."
		}
	}
	return &d, nil
}

// wertungszeit (s) für die Gegner.
func (d *trainingDisziplin) wertungszeit() float64 {
	switch {
	case d.TrainingZeitS != nil && *d.TrainingZeitS > 0:
		return float64(*d.TrainingZeitS)
	case d.MatchTimeS != nil && *d.MatchTimeS > 0:
		return float64(*d.MatchTimeS)
	}
	return 75 * float64(max(d.Schuesse, 1))
}

// splitTrainingName: "Anna Neuling" -> Vorname "Anna", Nachname "Neuling".
func splitTrainingName(name string) (first, last string) {
	name = strings.Join(strings.Fields(name), " ")
	if i := strings.LastIndex(name, " "); i > 0 {
		return name[:i], name[i+1:]
	}
	return "", name
}

func (s *Store) ListTrainingGegner(ctx context.Context, eventID string) ([]TrainingGegner, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT g.id, g.shooter_id, COALESCE(g.starter_id::text,''), g.name, g.art, g.stufe, g.tempo,
		       COALESCE(g.quelle_session_id::text,''),
		       COALESCE(to_char(q.started_at AT TIME ZONE 'Europe/Berlin','DD.MM.YYYY') || ' · ' ||
		                NULLIF(trim(COALESCE(qs.first_name,'') || ' ' || qs.last_name),'') || ' · ' ||
		                CASE WHEN qd.decimal_scoring THEN to_char(qr.total_decimal,'FM9990.0') ELSE qr.total_rings::text END, ''),
		       COALESCE(g.session_id::text,''), st.pair_no,
		       COALESCE(se.status::text,''), COALESCE(r.shot_count,0),
		       CASE WHEN d.decimal_scoring THEN r.total_decimal::float8 ELSE r.total_rings::float8 END,
		       g.sort_order
		FROM training_gegner g
		JOIN events e ON e.id = g.event_id
		LEFT JOIN disciplines d ON d.id = e.discipline_id
		LEFT JOIN starters st ON st.id = g.starter_id
		LEFT JOIN sessions se ON se.id = g.session_id
		LEFT JOIN v_session_results r ON r.session_id = g.session_id
		LEFT JOIN sessions q ON q.id = g.quelle_session_id
		LEFT JOIN shooters qs ON qs.id = q.shooter_id
		LEFT JOIN disciplines qd ON qd.id = q.discipline_id
		LEFT JOIN v_session_results qr ON qr.session_id = q.id
		WHERE g.event_id::text = $1
		ORDER BY g.sort_order, g.created_at`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TrainingGegner{}
	for rows.Next() {
		var g TrainingGegner
		var status string
		if err := rows.Scan(&g.ID, &g.ShooterID, &g.StarterID, &g.Name, &g.Art, &g.Stufe, &g.Tempo,
			&g.QuelleSessionID, &g.QuelleText, &g.SessionID, &g.PairNo, &status, &g.Schuesse, &g.Ergebnis,
			&g.SortOrder); err != nil {
			return nil, err
		}
		switch {
		case g.SessionID == "":
			g.Status = "wartet"
		case status == "match":
			g.Status = "laeuft"
		default:
			g.Status = "fertig"
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

type trainingGegnerInput struct {
	Name            string `json:"name"`
	Art             string `json:"art"`
	Stufe           string `json:"stufe"`
	Tempo           string `json:"tempo"`
	QuelleSessionID string `json:"quelle_session_id"`
}

func (s *Store) checkTrainingGegner(ctx context.Context, d *trainingDisziplin, in *trainingGegnerInput) error {
	if in.Art == "" {
		in.Art = "stufe"
	}
	switch in.Art {
	case "stufe":
		if d.TrainingFehler != "" {
			return errBadRequest(d.TrainingFehler)
		}
		if _, ok := stufeByKey(in.Stufe); !ok {
			return errBadRequest("unbekannte Stufe")
		}
		if _, ok := tempoByKey(in.Tempo); !ok {
			return errBadRequest("unbekanntes Tempo")
		}
		in.QuelleSessionID = ""
	case "ergebnis":
		if d.ID == "" {
			return errBadRequest("Für virtuelle Gegner braucht der Wettkampf eine Disziplin.")
		}
		if in.QuelleSessionID == "" {
			return errBadRequest("Ergebnis auswählen")
		}
		var ok bool
		if err := s.pool.QueryRow(ctx, trainingQuelleOK, in.QuelleSessionID, d.ID, d.Schuesse).Scan(&ok); err != nil || !ok {
			return errBadRequest("Das Ergebnis passt nicht zur Disziplin (gleiche Disziplin und Schusszahl nötig).")
		}
		if in.Stufe == "" {
			in.Stufe = "erfahren"
		}
		if in.Tempo == "" {
			in.Tempo = "mittel"
		}
	default:
		return errBadRequest("unbekannte Art")
	}
	if len([]rune(strings.TrimSpace(in.Name))) > 60 {
		return errBadRequest("Name zu lang")
	}
	return nil
}

// trainingQuelleOK: Session $1 ist ein vollständiges Einzelschuss-Ergebnis
// der Disziplin $2 mit $3 Wertungsschüssen.
const trainingQuelleOK = `
	SELECT EXISTS (
		SELECT 1 FROM sessions se
		JOIN v_session_results r ON r.session_id = se.id
		WHERE se.id::text = $1 AND se.discipline_id::text = $2 AND r.shot_count = $3
		  AND se.status = 'finished'
		  AND NOT EXISTS (SELECT 1 FROM shots s WHERE s.session_id = se.id AND s.kind = 'match' AND s.aggregate_count > 1))`

// AddTrainingGegner legt virtuellen Schützen, Starter und Gegner an.
// teamID/pairNo nur beim Rundenwettkampf (virtuelle Mannschaft).
func (s *Store) AddTrainingGegner(ctx context.Context, eventID string, in trainingGegnerInput, teamID string, pairNo *int) (string, error) {
	d, err := s.trainingEventDisziplin(ctx, eventID)
	if err != nil {
		return "", err
	}
	if !d.EventTraining {
		return "", errBadRequest("Kein Trainingswettkampf")
	}
	if err := s.checkTrainingGegner(ctx, d, &in); err != nil {
		return "", err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('training:' || $1))`, eventID); err != nil {
		return "", err
	}
	var anzahl int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM training_gegner WHERE event_id::text = $1`, eventID).Scan(&anzahl); err != nil {
		return "", err
	}
	if anzahl >= 30 {
		return "", errBadRequest("Höchstens 30 virtuelle Gegner je Wettkampf")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		if in.Art == "ergebnis" {
			var datum string
			_ = tx.QueryRow(ctx, `SELECT to_char(started_at AT TIME ZONE 'Europe/Berlin','DD.MM.') FROM sessions WHERE id::text=$1`,
				in.QuelleSessionID).Scan(&datum)
			name = fmt.Sprintf("Gegner %c (%s)", 'A'+rune(anzahl%26), datum)
		} else {
			st, _ := stufeByKey(in.Stufe)
			name = trainingVornamen[anzahl%len(trainingVornamen)] + " " + st.Name
		}
	}
	first, last := splitTrainingName(name)
	var shooterID, starterID, id string
	if err := tx.QueryRow(ctx, `INSERT INTO shooters (first_name, last_name, virtual, notes)
		VALUES ($1, $2, true, 'Virtueller Gegner (Trainingswettkampf)') RETURNING id`,
		first, last).Scan(&shooterID); err != nil {
		return "", err
	}
	if err := tx.QueryRow(ctx, `INSERT INTO starters (event_id, shooter_id, discipline_id, team_id, role, pair_no)
		VALUES ($1::uuid, $2::uuid, $3::uuid, NULLIF($4,'')::uuid, 'S', $5) RETURNING id`,
		eventID, shooterID, d.ID, teamID, pairNo).Scan(&starterID); err != nil {
		return "", err
	}
	if err := tx.QueryRow(ctx, `INSERT INTO training_gegner
		(event_id, shooter_id, starter_id, name, art, stufe, tempo, quelle_session_id, sort_order)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6, $7, NULLIF($8,'')::uuid, $9) RETURNING id`,
		eventID, shooterID, starterID, name, in.Art, in.Stufe, in.Tempo, in.QuelleSessionID, anzahl).Scan(&id); err != nil {
		return "", err
	}
	return id, tx.Commit(ctx)
}

// UpdateTrainingGegner ändert Name/Art/Stufe/Tempo/Ergebnis - nur solange der
// Gegner noch nicht gestartet ist.
func (s *Store) UpdateTrainingGegner(ctx context.Context, eventID, id string, in trainingGegnerInput) error {
	d, err := s.trainingEventDisziplin(ctx, eventID)
	if err != nil {
		return err
	}
	if err := s.checkTrainingGegner(ctx, d, &in); err != nil {
		return err
	}
	var shooterID, sessionID, alterName string
	err = s.pool.QueryRow(ctx, `SELECT shooter_id, COALESCE(session_id::text,''), name FROM training_gegner
		WHERE id::text = $1 AND event_id::text = $2`, id, eventID).Scan(&shooterID, &sessionID, &alterName)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound("Gegner nicht gefunden")
	}
	if err != nil {
		return err
	}
	if sessionID != "" {
		return &httpError{code: http.StatusConflict, msg: "Der Gegner hat schon geschossen – zuerst „Gegner zurücksetzen“."}
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = alterName
	}
	// automatisch vergebener Name ("Anna Erfahren") folgt der Stufe
	if in.Art == "stufe" && name == alterName {
		for _, st := range trainingStufen {
			if strings.HasSuffix(name, " "+st.Name) {
				neu, _ := stufeByKey(in.Stufe)
				name = strings.TrimSuffix(name, st.Name) + neu.Name
				break
			}
		}
	}
	first, last := splitTrainingName(name)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE training_gegner SET name=$2, art=$3, stufe=$4, tempo=$5,
		quelle_session_id=NULLIF($6,'')::uuid, plan=NULL WHERE id::text=$1`,
		id, name, in.Art, in.Stufe, in.Tempo, in.QuelleSessionID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE shooters SET first_name=$2, last_name=$3 WHERE id=$1::uuid AND virtual`,
		shooterID, first, last); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// loescheTrainingSessions löscht Sessions (samt Schüssen) virtueller
// Schützen - Schüsse sind sonst gegen Löschen geschützt (trg_shots_no_delete).
func loescheTrainingSessions(ctx context.Context, tx pgx.Tx, where string, args ...any) error {
	if _, err := tx.Exec(ctx, `ALTER TABLE shots DISABLE TRIGGER trg_shots_no_delete`); err != nil {
		return err
	}
	ids := `SELECT se.id FROM sessions se JOIN shooters sh ON sh.id = se.shooter_id AND sh.virtual WHERE ` + where
	if _, err := tx.Exec(ctx, `UPDATE training_gegner SET session_id = NULL, plan = NULL WHERE session_id IN (`+ids+`)`, args...); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM shots WHERE session_id IN (`+ids+`) OR scored_for_session IN (`+ids+`)`, args...); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE id IN (`+ids+`)`, args...); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `ALTER TABLE shots ENABLE TRIGGER trg_shots_no_delete`)
	return err
}

// DeleteTrainingGegner entfernt Gegner, Starter, Sessions und Schützen.
func (s *Store) DeleteTrainingGegner(ctx context.Context, eventID, id string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := s.loescheTrainingGegnerTx(ctx, tx, `g.event_id::text = $1 AND g.id::text = $2`, eventID, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) loescheTrainingGegnerTx(ctx context.Context, tx pgx.Tx, where string, args ...any) error {
	rows, err := tx.Query(ctx, `SELECT g.id::text, g.shooter_id::text FROM training_gegner g WHERE `+where, args...)
	if err != nil {
		return err
	}
	var ids, shooters []string
	for rows.Next() {
		var i, sh string
		if err := rows.Scan(&i, &sh); err != nil {
			rows.Close()
			return err
		}
		ids, shooters = append(ids, i), append(shooters, sh)
	}
	rows.Close()
	if len(ids) == 0 {
		return nil
	}
	if err := loescheTrainingSessions(ctx, tx, `se.shooter_id::text = ANY($1)`, shooters); err != nil {
		return err
	}
	for _, q := range []string{
		`DELETE FROM training_gegner WHERE id::text = ANY($1)`,
	} {
		if _, err := tx.Exec(ctx, q, ids); err != nil {
			return err
		}
	}
	for _, q := range []string{
		`DELETE FROM starters WHERE shooter_id::text = ANY($1)`,
		`DELETE FROM team_members WHERE shooter_id::text = ANY($1)`,
		`DELETE FROM shooters WHERE virtual AND id::text = ANY($1)`,
	} {
		if _, err := tx.Exec(ctx, q, shooters); err != nil {
			return err
		}
	}
	return nil
}

// ResetTraining: Sessions der Gegner löschen - sie starten beim nächsten
// Wertungsbeginn neu (Stufen-Gegner mit neu gewürfelten Schüssen).
func (s *Store) ResetTraining(ctx context.Context, eventID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := loescheTrainingSessions(ctx, tx, `se.event_id::text = $1`, eventID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// deleteTrainingVirtuellTx: beim Löschen eines Trainingswettkampfs (in
// derselben Transaktion, store.go DeleteCompetition) alle virtuellen Gegner
// und die virtuelle Mannschaft entfernen.
func (s *Store) deleteTrainingVirtuellTx(ctx context.Context, tx pgx.Tx, eventID string) error {
	if err := s.loescheTrainingGegnerTx(ctx, tx, `g.event_id::text = $1`, eventID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM competition_participants WHERE event_id::text = $1
		AND team_id IN (SELECT id FROM teams WHERE virtual)`, eventID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM teams WHERE virtual AND event_id::text = $1`, eventID)
	return err
}

// TrainingMannschaftAbgleichen (Rundenwettkampf): virtuelle Gast-Mannschaft
// anlegen und auf so viele Gegner bringen, wie die Heim-Mannschaft Starter
// hat; die Paarungen folgen der Heim-Mannschaft. Neue Gegner bekommen
// vorlage als Einstellung.
func (s *Store) TrainingMannschaftAbgleichen(ctx context.Context, eventID string, vorlage trainingGegnerInput) error {
	d, err := s.trainingEventDisziplin(ctx, eventID)
	if err != nil {
		return err
	}
	if d.EventTyp != "runde" || !d.EventTraining {
		return errBadRequest("Nur bei einem Trainings-Rundenwettkampf")
	}
	// Heim = erste echte Mannschaft
	var heimID string
	err = s.pool.QueryRow(ctx, `SELECT cp.team_id::text FROM competition_participants cp
		JOIN teams t ON t.id = cp.team_id AND NOT t.virtual
		WHERE cp.event_id::text = $1 ORDER BY cp.sort_order, cp.created_at LIMIT 1`, eventID).Scan(&heimID)
	if errors.Is(err, pgx.ErrNoRows) {
		return errBadRequest("Zuerst die Heim-Mannschaft wählen und übernehmen")
	}
	if err != nil {
		return err
	}
	// echte Mannschaft auf Heim reduzieren (Gast = virtuell)
	if _, err := s.pool.Exec(ctx, `DELETE FROM competition_participants WHERE event_id::text = $1
		AND team_id IS DISTINCT FROM $2::uuid AND team_id NOT IN (SELECT id FROM teams WHERE virtual)`, eventID, heimID); err != nil {
		return err
	}
	var gastID string
	err = s.pool.QueryRow(ctx, `SELECT id::text FROM teams WHERE virtual AND event_id::text = $1 LIMIT 1`, eventID).Scan(&gastID)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := s.pool.QueryRow(ctx, `INSERT INTO teams (name, event_id, virtual, notes)
			VALUES ('Virtuelle Mannschaft', $1::uuid, true, 'Trainingswettkampf') RETURNING id::text`, eventID).Scan(&gastID); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO competition_participants (event_id, team_id, sort_order)
		SELECT $1::uuid, $2::uuid, 1 WHERE NOT EXISTS (SELECT 1 FROM competition_participants WHERE event_id = $1::uuid AND team_id = $2::uuid)`,
		eventID, gastID); err != nil {
		return err
	}
	// Heim-Starter (ohne außer Konkurrenz) mit Paarung
	rows, err := s.pool.Query(ctx, `SELECT pair_no FROM starters WHERE event_id::text = $1 AND team_id = $2::uuid
		AND COALESCE(role,'S') <> 'AK' ORDER BY pair_no NULLS LAST, start_no NULLS LAST, id`, eventID, heimID)
	if err != nil {
		return err
	}
	var paare []*int
	for rows.Next() {
		var p *int
		if err := rows.Scan(&p); err != nil {
			rows.Close()
			return err
		}
		paare = append(paare, p)
	}
	rows.Close()
	gegner, err := s.ListTrainingGegner(ctx, eventID)
	if err != nil {
		return err
	}
	for len(gegner) > len(paare) {
		if err := s.DeleteTrainingGegner(ctx, eventID, gegner[len(gegner)-1].ID); err != nil {
			return err
		}
		gegner = gegner[:len(gegner)-1]
	}
	for i := range gegner {
		if _, err := s.pool.Exec(ctx, `UPDATE starters SET pair_no = NULL WHERE id::text = $1`, gegner[i].StarterID); err != nil {
			return err
		}
	}
	for i, g := range gegner {
		if _, err := s.pool.Exec(ctx, `UPDATE starters SET pair_no = $2, team_id = $3::uuid WHERE id::text = $1`,
			g.StarterID, paare[i], gastID); err != nil {
			return err
		}
	}
	for i := len(gegner); i < len(paare); i++ {
		if _, err := s.AddTrainingGegner(ctx, eventID, vorlage, gastID, paare[i]); err != nil {
			return err
		}
	}
	return nil
}

// TrainingQuellen: vorhandene Ergebnisse als Gegner (gleiche Disziplin und
// Schusszahl, Einzelschüsse, abgeschlossen), Suche nach Name.
type TrainingQuelle struct {
	SessionID string   `json:"session_id"`
	Datum     string   `json:"datum"`
	Name      string   `json:"name"`
	Ergebnis  float64  `json:"ergebnis"`
	Dauer     *float64 `json:"dauer_min,omitempty"`
}

func (s *Store) TrainingQuellen(ctx context.Context, eventID, suche string) ([]TrainingQuelle, error) {
	d, err := s.trainingEventDisziplin(ctx, eventID)
	if err != nil {
		return nil, err
	}
	if d.ID == "" {
		return []TrainingQuelle{}, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT se.id::text, to_char(se.started_at AT TIME ZONE 'Europe/Berlin','DD.MM.YYYY HH24:MI'),
		       COALESCE(NULLIF(trim(COALESCE(sh.first_name,'') || ' ' || sh.last_name),''), 'anonym'),
		       CASE WHEN $3 THEN r.total_decimal::float8 ELSE r.total_rings::float8 END,
		       EXTRACT(EPOCH FROM (MAX(s.fired_at) - COALESCE(se.match_started_at, MIN(s.fired_at)))) / 60
		FROM sessions se
		JOIN v_session_results r ON r.session_id = se.id AND r.shot_count = $2
		JOIN shots s ON s.session_id = se.id AND s.kind = 'match'
		LEFT JOIN shooters sh ON sh.id = se.shooter_id
		WHERE se.discipline_id::text = $1 AND se.status = 'finished' AND NOT se.maintenance
		  AND ($4 = '' OR name_beginnt(COALESCE(sh.last_name,''), COALESCE(sh.first_name,''), $4))
		GROUP BY se.id, sh.first_name, sh.last_name, r.total_decimal, r.total_rings
		HAVING MAX(s.aggregate_count) = 1
		ORDER BY se.started_at DESC LIMIT 50`, d.ID, d.Schuesse, d.Zehntel, strings.TrimSpace(suche))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TrainingQuelle{}
	for rows.Next() {
		var q TrainingQuelle
		if err := rows.Scan(&q.SessionID, &q.Datum, &q.Name, &q.Ergebnis, &q.Dauer); err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

// ── Engine ──────────────────────────────────────────────────────────────────

// RunTrainingEngine startet die Gegner und schreibt fällige Schüsse.
func RunTrainingEngine(ctx context.Context, s *Store) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		func() {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("Training: Absturz abgefangen: %v", r)
				}
			}()
			if err := s.trainingTick(ctx); err != nil && ctx.Err() == nil {
				log.Printf("Training: %v", err)
			}
		}()
	}
}

type trainingLauf struct {
	id, eventID, shooterID, sessionID, art, stufe, tempo, quelle string
	plan                                                         []byte
	status                                                       string
	ref                                                          *time.Time
}

func (s *Store) trainingTick(ctx context.Context) error {
	rows, err := s.pool.Query(ctx, `
		SELECT g.id::text, g.event_id::text, g.shooter_id::text, COALESCE(g.session_id::text,''), g.art, g.stufe, g.tempo,
		       COALESCE(g.quelle_session_id::text,''), g.plan, COALESCE(se.status::text,''), se.match_started_at
		FROM training_gegner g
		JOIN events e ON e.id = g.event_id AND e.training AND e.status NOT IN ('finished','archived')
		LEFT JOIN sessions se ON se.id = g.session_id
		WHERE g.session_id IS NULL OR se.status = 'match'`)
	if err != nil {
		return err
	}
	var laeufe []trainingLauf
	for rows.Next() {
		var l trainingLauf
		if err := rows.Scan(&l.id, &l.eventID, &l.shooterID, &l.sessionID, &l.art, &l.stufe, &l.tempo, &l.quelle,
			&l.plan, &l.status, &l.ref); err != nil {
			rows.Close()
			return err
		}
		laeufe = append(laeufe, l)
	}
	rows.Close()
	refs := map[string]*time.Time{}
	for _, l := range laeufe {
		if l.sessionID == "" {
			ref, ok := refs[l.eventID]
			if !ok {
				ref, err = s.trainingWertungsbeginn(ctx, l.eventID)
				if err != nil {
					return err
				}
				refs[l.eventID] = ref
			}
			if ref == nil {
				continue
			}
			if err := s.trainingStarten(ctx, l, *ref); err != nil {
				log.Printf("Training: Gegner %s starten: %v", l.id, err)
			}
			continue
		}
		if err := s.trainingSchiessen(ctx, l); err != nil {
			log.Printf("Training: Gegner %s: %v", l.id, err)
		}
	}
	return nil
}

// trainingWertungsbeginn: frühester Wertungsbeginn eines echten Starters des
// Wettkampfs in den letzten 12 Stunden (nil = noch keiner in der Wertung).
func (s *Store) trainingWertungsbeginn(ctx context.Context, eventID string) (*time.Time, error) {
	var ref *time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT MIN(COALESCE(se.match_started_at,
		       (SELECT MIN(s.fired_at) FROM shots s WHERE s.session_id = se.id AND s.kind = 'match')))
		FROM sessions se
		JOIN lanes l ON l.id = se.lane_id AND NOT l.virtual
		LEFT JOIN shooters sh ON sh.id = se.shooter_id
		WHERE se.event_id::text = $1 AND NOT se.maintenance AND se.status <> 'aborted'
		  AND NOT COALESCE(sh.virtual, false)
		  AND COALESCE(se.started_at, now()) > now() - interval '12 hours'`, eventID).Scan(&ref)
	return ref, err
}

func (s *Store) trainingPlan(ctx context.Context, l trainingLauf) ([]planSchuss, error) {
	d, err := s.trainingEventDisziplin(ctx, l.eventID)
	if err != nil {
		return nil, err
	}
	if l.art == "ergebnis" {
		return s.trainingWiedergabePlan(ctx, l.quelle)
	}
	if d.TrainingFehler != "" {
		return nil, errors.New(d.TrainingFehler)
	}
	td, err := s.LoadTargetDef(ctx, d.TargetID)
	if err != nil {
		return nil, err
	}
	stufe, _ := stufeByKey(l.stufe)
	tempo, _ := tempoByKey(l.tempo)
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	return trainingStufenPlan(NewScorer(td), d.Schuesse, d.ProSerie, d.wertungszeit(), stufe, tempo, rng), nil
}

// trainingWiedergabePlan: Schüsse eines vorhandenen Ergebnisses mit ihrem
// Abstand zum damaligen Wertungsbeginn.
func (s *Store) trainingWiedergabePlan(ctx context.Context, sessionID string) ([]planSchuss, error) {
	if sessionID == "" {
		return nil, errors.New("kein Ergebnis gewählt")
	}
	rows, err := s.pool.Query(ctx, `
		SELECT EXTRACT(EPOCH FROM (s.fired_at - COALESCE(se.match_started_at,
		           (SELECT MIN(f.fired_at) FROM shots f WHERE f.session_id = se.id AND f.kind='match') - interval '30 seconds'))) * 1000,
		       COALESCE(s.corrected_x_mm, s.x_mm)::float8, COALESCE(s.corrected_y_mm, s.y_mm)::float8,
		       COALESCE(s.eff_ring, 0), COALESCE(s.eff_decimal_value, 0)::float8,
		       s.eff_center_distance::float8,
		       COALESCE(s.eff_is_inner_ten, false), COALESCE(s.series_no, 0), raw.part_no
		FROM v_scoring_shots s JOIN shots raw ON raw.id = s.id JOIN sessions se ON se.id = s.effective_session_id
		WHERE s.effective_session_id::text = $1
		ORDER BY s.fired_at, s.shot_no`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []planSchuss
	var letzt int64
	for rows.Next() {
		var p planSchuss
		var t float64
		if err := rows.Scan(&t, &p.X, &p.Y, &p.Ring, &p.Dec, &p.Teiler, &p.Innen, &p.Serie, &p.Teil); err != nil {
			return nil, err
		}
		p.T = max(int64(t), letzt)
		letzt = p.T
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, errors.New("Ergebnis ohne Schüsse")
	}
	return out, rows.Err()
}

func (s *Store) trainingStarten(ctx context.Context, l trainingLauf, ref time.Time) error {
	var discID string
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE(discipline_id::text,'') FROM events WHERE id::text=$1`, l.eventID).Scan(&discID); err != nil || discID == "" {
		return fmt.Errorf("Disziplin fehlt")
	}
	plan, err := s.trainingPlan(ctx, l)
	if err != nil {
		return err
	}
	planJSON, _ := json.Marshal(plan)
	var laneNo int
	if err := s.pool.QueryRow(ctx, `SELECT lane_no FROM lanes WHERE virtual AND active ORDER BY lane_no LIMIT 1`).Scan(&laneNo); err != nil {
		return fmt.Errorf("keine virtuelle Bahn: %w", err)
	}
	sid, err := s.AssignLane(ctx, laneNo, l.shooterID, discID, l.eventID)
	if err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `UPDATE training_gegner SET session_id = $2::uuid, plan = $3 WHERE id::text = $1 AND session_id IS NULL`,
		l.id, sid, planJSON)
	if err != nil || tag.RowsAffected() == 0 {
		_, _ = s.pool.Exec(ctx, `UPDATE sessions SET status='aborted', finished_at=now() WHERE id=$1::uuid`, sid)
		return err
	}
	_, err = s.pool.Exec(ctx, `UPDATE sessions SET status='match', started_at=$2, match_started_at=$2, time_started_at=$2,
		notes='Virtueller Gegner (Trainingswettkampf)' WHERE id=$1::uuid`, sid, ref)
	return err
}

func (s *Store) trainingSchiessen(ctx context.Context, l trainingLauf) error {
	if l.ref == nil {
		return nil
	}
	var plan []planSchuss
	if err := json.Unmarshal(l.plan, &plan); err != nil {
		return err
	}
	var vorhanden int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM shots WHERE session_id::text = $1 AND kind = 'match'`, l.sessionID).Scan(&vorhanden); err != nil {
		return err
	}
	jetzt := time.Since(*l.ref).Milliseconds()
	for i := vorhanden; i < len(plan) && plan[i].T <= jetzt; i++ {
		p := plan[i]
		var serie *int
		if p.Serie > 0 {
			serie = &p.Serie
		}
		if _, err := s.pool.Exec(ctx, `
			INSERT INTO shots (session_id, shot_no, kind, status, series_no, fired_at, sensor_hits, entry_source,
			                   x_mm, y_mm, ring, decimal_value, is_inner_ten, center_distance, part_no)
			VALUES ($1::uuid, $2, 'match', 'valid', $3, $4, 0, 'virtuell', $5, $6, $7, $8, $9, $10, $11)
			ON CONFLICT DO NOTHING`,
			l.sessionID, i+1, serie, l.ref.Add(time.Duration(p.T)*time.Millisecond), p.X, p.Y, p.Ring, p.Dec, p.Innen, p.Teiler, p.Teil); err != nil {
			return err
		}
		vorhanden = i + 1
	}
	if vorhanden >= len(plan) {
		return s.SetSessionStatus(ctx, l.sessionID, "finished")
	}
	return nil
}

// ── Live-Daten ──────────────────────────────────────────────────────────────

type trainingTeilnehmer struct {
	Name      string       `json:"name"`
	Virtuell  bool         `json:"virtuell"`
	Hier      bool         `json:"hier,omitempty"`
	LaneNo    int          `json:"lane_no,omitempty"`
	Team      string       `json:"team,omitempty"` // heim | gast
	PairNo    *int         `json:"pair_no,omitempty"`
	Role      string       `json:"role,omitempty"`
	Status    string       `json:"status"` // offen | laeuft | fertig
	Schuesse  int          `json:"schuesse"`
	Ringe     int          `json:"ringe"`
	Zehntel   float64      `json:"zehntel"`
	Innen     int          `json:"innen"`
	Letzter   *float64     `json:"letzter,omitempty"`
	Treffer   [][2]float64 `json:"treffer"`
	Platz     int          `json:"platz,omitempty"`
	SessionID string       `json:"session_id,omitempty"`
}

type trainingMannschaft struct {
	Name     string  `json:"name"`
	Virtuell bool    `json:"virtuell"`
	Wert     float64 `json:"wert"`
	Punkte   int     `json:"punkte,omitempty"`
}

type trainingLive struct {
	ID           string               `json:"id"`
	Name         string               `json:"name"`
	Typ          string               `json:"typ"`
	Modus        string               `json:"modus,omitempty"`
	Disziplin    string               `json:"disziplin"`
	Zehntel      bool                 `json:"zehntel"`
	Soll         int                  `json:"soll"`
	BestOf       int                  `json:"best_of,omitempty"`
	Scheibe      *TargetGeometry      `json:"scheibe,omitempty"`
	Teilnehmer   []trainingTeilnehmer `json:"teilnehmer"`
	Mannschaften []trainingMannschaft `json:"mannschaften,omitempty"`
	Stand        time.Time            `json:"stand"`
}

func (s *Store) TrainingLive(ctx context.Context, eventID string, laneNo int) (*trainingLive, error) {
	d, err := s.trainingEventDisziplin(ctx, eventID)
	if err != nil {
		return nil, err
	}
	if !d.EventTraining {
		return nil, errNotFound("Kein Trainingswettkampf")
	}
	out := &trainingLive{ID: eventID, Name: d.EventName, Typ: d.EventTyp, Disziplin: d.DisziplinName,
		Zehntel: d.Zehntel, Soll: d.Schuesse, Teilnehmer: []trainingTeilnehmer{}, Stand: time.Now()}
	if d.EventTyp == "runde" {
		out.Modus, out.BestOf = d.EventModus, d.EventBestOf
	}
	if d.TargetID != "" && !d.Mehrteilig {
		if g, err := s.targetGeometryByID(ctx, d.TargetID); err == nil && g.Glueck == nil {
			out.Scheibe = &g
		}
	}
	heim := ""
	_ = s.pool.QueryRow(ctx, `SELECT COALESCE(cp.team_id::text,'') FROM competition_participants cp
		LEFT JOIN teams t ON t.id = cp.team_id WHERE cp.event_id::text = $1 AND NOT COALESCE(t.virtual,false)
		ORDER BY cp.sort_order, cp.created_at LIMIT 1`, eventID).Scan(&heim)
	rows, err := s.pool.Query(ctx, `
		SELECT trim(COALESCE(sh.first_name,'') || ' ' || sh.last_name), sh.virtual, COALESCE(st.team_id::text,''),
		       st.pair_no, COALESCE(st.role,'S'),
		       COALESCE(se.id::text,''), COALESCE(se.status::text,''), COALESCE(l.lane_no,0), COALESCE(l.virtual,false)
		FROM starters st
		JOIN shooters sh ON sh.id = st.shooter_id
		LEFT JOIN LATERAL (
			SELECT s2.* FROM sessions s2 WHERE s2.event_id = st.event_id AND s2.shooter_id = st.shooter_id
			  AND s2.status <> 'aborted' AND NOT s2.maintenance
			ORDER BY s2.started_at DESC NULLS LAST LIMIT 1) se ON true
		LEFT JOIN lanes l ON l.id = se.lane_id
		WHERE st.event_id::text = $1
		ORDER BY sh.virtual, st.pair_no NULLS LAST, sh.last_name`, eventID)
	if err != nil {
		return nil, err
	}
	var sessIDs []string
	for rows.Next() {
		var t trainingTeilnehmer
		var team, status string
		var lane int
		var laneVirtual bool
		if err := rows.Scan(&t.Name, &t.Virtuell, &team, &t.PairNo, &t.Role, &t.SessionID, &status, &lane, &laneVirtual); err != nil {
			rows.Close()
			return nil, err
		}
		if team != "" {
			t.Team = "gast"
			if team == heim {
				t.Team = "heim"
			}
		}
		if !laneVirtual {
			t.LaneNo = lane
		}
		t.Hier = laneNo > 0 && lane == laneNo && !t.Virtuell && (status == "assigned" || status == "sighting" || status == "match" || status == "paused" || status == "finished")
		switch status {
		case "":
			t.Status = "offen"
		case "finished":
			t.Status = "fertig"
		default:
			t.Status = "laeuft"
		}
		t.Treffer = [][2]float64{}
		out.Teilnehmer = append(out.Teilnehmer, t)
		if t.SessionID != "" {
			sessIDs = append(sessIDs, t.SessionID)
		}
	}
	rows.Close()
	if len(sessIDs) > 0 {
		idx := map[string]int{}
		for i, t := range out.Teilnehmer {
			if t.SessionID != "" {
				idx[t.SessionID] = i
			}
		}
		srows, err := s.pool.Query(ctx, `
			SELECT s.effective_session_id::text, COALESCE(s.corrected_x_mm, s.x_mm)::float8, COALESCE(s.corrected_y_mm, s.y_mm)::float8,
			       COALESCE(s.eff_ring, 0) - s.penalty_rings, COALESCE(s.eff_decimal_value, 0)::float8 - s.penalty_rings,
			       COALESCE(s.eff_is_inner_ten, false), s.aggregate_count
			FROM v_scoring_shots s WHERE s.effective_session_id::text = ANY($1)
			ORDER BY s.effective_session_id, s.fired_at, s.shot_no`, sessIDs)
		if err != nil {
			return nil, err
		}
		for srows.Next() {
			var sid string
			var x, y *float64
			var ring, anz int
			var dec float64
			var innen bool
			if err := srows.Scan(&sid, &x, &y, &ring, &dec, &innen, &anz); err != nil {
				srows.Close()
				return nil, err
			}
			t := &out.Teilnehmer[idx[sid]]
			t.Schuesse += anz
			t.Ringe += ring
			t.Zehntel = math.Round((t.Zehntel+dec)*10) / 10
			if innen {
				t.Innen++
			}
			wert := dec
			if !d.Zehntel {
				wert = float64(ring)
			}
			t.Letzter = &wert
			if x != nil && y != nil {
				t.Treffer = append(t.Treffer, [2]float64{math.Round(*x*100) / 100, math.Round(*y*100) / 100})
			}
		}
		srows.Close()
	}
	wert := func(t trainingTeilnehmer) float64 {
		if d.Zehntel {
			return t.Zehntel
		}
		return float64(t.Ringe)
	}
	rang := make([]int, len(out.Teilnehmer))
	for i := range rang {
		rang[i] = i
	}
	sort.SliceStable(rang, func(a, b int) bool {
		ta, tb := out.Teilnehmer[rang[a]], out.Teilnehmer[rang[b]]
		if wert(ta) != wert(tb) {
			return wert(ta) > wert(tb)
		}
		return ta.Innen > tb.Innen
	})
	for p, i := range rang {
		if out.Teilnehmer[i].Role != "AK" {
			out.Teilnehmer[i].Platz = p + 1
		}
	}
	if d.EventTyp == "runde" {
		for _, seite := range []string{"heim", "gast"} {
			var werte []float64
			name, virt := "", seite == "gast"
			for _, t := range out.Teilnehmer {
				if t.Team == seite && t.Role != "AK" && t.Role != "E" {
					werte = append(werte, wert(t))
				}
			}
			sort.Sort(sort.Reverse(sort.Float64Slice(werte)))
			if d.EventBestOf > 0 && len(werte) > d.EventBestOf {
				werte = werte[:d.EventBestOf]
			}
			sum := 0.0
			for _, w := range werte {
				sum += w
			}
			_ = s.pool.QueryRow(ctx, `SELECT t.name FROM competition_participants cp JOIN teams t ON t.id = cp.team_id
				WHERE cp.event_id::text = $1 AND t.virtual = $2 ORDER BY cp.sort_order LIMIT 1`, eventID, virt).Scan(&name)
			out.Mannschaften = append(out.Mannschaften, trainingMannschaft{Name: name, Virtuell: virt, Wert: math.Round(sum*10) / 10})
		}
		if d.EventModus == "paarung" && len(out.Mannschaften) == 2 {
			paar := map[int][2]*trainingTeilnehmer{}
			for i := range out.Teilnehmer {
				t := &out.Teilnehmer[i]
				if t.PairNo == nil || t.Team == "" {
					continue
				}
				p := paar[*t.PairNo]
				if t.Team == "heim" {
					p[0] = t
				} else {
					p[1] = t
				}
				paar[*t.PairNo] = p
			}
			for _, p := range paar {
				if p[0] == nil || p[1] == nil || p[0].Schuesse == 0 && p[1].Schuesse == 0 {
					continue
				}
				switch a, b := wert(*p[0]), wert(*p[1]); {
				case a > b:
					out.Mannschaften[0].Punkte++
				case b > a:
					out.Mannschaften[1].Punkte++
				}
			}
		}
	}
	return out, nil
}

// trainingAnLane: Trainingswettkampf der laufenden (oder vor höchstens
// 3 Minuten beendeten) Session eines Stands.
func (s *Store) trainingAnLane(ctx context.Context, laneNo int) (string, string, error) {
	var id, name string
	err := s.pool.QueryRow(ctx, `
		SELECT e.id::text, e.name FROM sessions se
		JOIN lanes l ON l.id = se.lane_id AND l.lane_no = $1
		JOIN events e ON e.id = se.event_id AND e.training
		WHERE se.status IN ('assigned','sighting','match','paused')
		   OR (se.status = 'finished' AND se.finished_at > now() - interval '3 minutes'
		       AND NOT EXISTS (SELECT 1 FROM sessions s2 WHERE s2.lane_id = l.id AND s2.status IN ('assigned','sighting','match','paused')))
		ORDER BY se.status = 'finished', se.started_at DESC NULLS LAST LIMIT 1`, laneNo).Scan(&id, &name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", nil
	}
	return id, name, err
}

// trainingWertungMerken: Wertungsbeginn der laufenden Session eines Stands
// setzen, wenn sie zu einem Trainingswettkampf gehört und noch keinen hat.
func (s *Store) trainingWertungMerken(ctx context.Context, laneNo int) {
	_, _ = s.pool.Exec(ctx, `
		UPDATE sessions se SET match_started_at = now()
		FROM lanes l, events e
		WHERE l.id = se.lane_id AND l.lane_no = $1 AND e.id = se.event_id AND e.training
		  AND se.status IN ('assigned','sighting','match','paused') AND se.match_started_at IS NULL`, laneNo)
}

// ── HTTP ────────────────────────────────────────────────────────────────────

// checkTrainingFlag: Trainingswettkampf nur als Einzel- oder Rundenwettkampf.
func checkTrainingFlag(c *Competition) error {
	if !c.Training {
		c.TrainingZeitS = nil
		return nil
	}
	if c.Type != "einzel" && c.Type != "runde" {
		return errBadRequest("Trainingswettkampf gibt es nur als Einzel- oder Rundenwettkampf")
	}
	if c.TrainingZeitS != nil && (*c.TrainingZeitS < 10 || *c.TrainingZeitS > 36000) {
		return errBadRequest("Wertungszeit der Gegner: 10 s bis 10 h")
	}
	return nil
}

func (a *APIServer) trainingEvent(r *http.Request) (string, error) {
	id := r.PathValue("id")
	var training bool
	err := a.store.pool.QueryRow(r.Context(), `SELECT training FROM events WHERE id::text = $1`, id).Scan(&training)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errNotFound("Wettkampf nicht gefunden")
	}
	if err != nil {
		return "", err
	}
	if !training {
		return "", errBadRequest("Kein Trainingswettkampf")
	}
	return id, nil
}

// GET /api/competitions/{id}/training
func (a *APIServer) getTraining(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := a.trainingEvent(r)
	if err != nil {
		return nil, err
	}
	d, err := a.store.trainingEventDisziplin(r.Context(), id)
	if err != nil {
		return nil, err
	}
	g, err := a.store.ListTrainingGegner(r.Context(), id)
	if err != nil {
		return nil, err
	}
	return map[string]any{"gegner": g, "stufen": trainingStufen, "tempi": trainingTempi,
		"stufen_fehler": d.TrainingFehler, "wertungszeit_s": d.wertungszeit(), "schuesse": d.Schuesse,
		"typ": d.EventTyp}, nil
}

func (a *APIServer) postTrainingGegner(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := a.trainingEvent(r)
	if err != nil {
		return nil, err
	}
	in, err := decodeBody[trainingGegnerInput](r)
	if err != nil {
		return nil, err
	}
	var typ string
	_ = a.store.pool.QueryRow(r.Context(), `SELECT type FROM events WHERE id::text=$1`, id).Scan(&typ)
	if typ == "runde" {
		return nil, errBadRequest("Beim Rundenwettkampf die virtuelle Mannschaft über „Mannschaft abgleichen“ anlegen")
	}
	gid, err := a.store.AddTrainingGegner(r.Context(), id, in, "", nil)
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": gid}, nil
}

func (a *APIServer) putTrainingGegner(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := a.trainingEvent(r)
	if err != nil {
		return nil, err
	}
	in, err := decodeBody[trainingGegnerInput](r)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, a.store.UpdateTrainingGegner(r.Context(), id, r.PathValue("gid"), in)
}

func (a *APIServer) deleteTrainingGegner(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := a.trainingEvent(r)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, a.store.DeleteTrainingGegner(r.Context(), id, r.PathValue("gid"))
}

func (a *APIServer) postTrainingReset(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := a.trainingEvent(r)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, a.store.ResetTraining(r.Context(), id)
}

func (a *APIServer) postTrainingMannschaft(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := a.trainingEvent(r)
	if err != nil {
		return nil, err
	}
	in, err := decodeBody[trainingGegnerInput](r)
	if err != nil {
		return nil, err
	}
	if in.Stufe == "" {
		in.Stufe = "erfahren"
	}
	if in.Tempo == "" {
		in.Tempo = "mittel"
	}
	in.Art, in.Name = "stufe", ""
	return map[string]any{"ok": true}, a.store.TrainingMannschaftAbgleichen(r.Context(), id, in)
}

func (a *APIServer) getTrainingQuellen(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := a.trainingEvent(r)
	if err != nil {
		return nil, err
	}
	return a.store.TrainingQuellen(r.Context(), id, r.URL.Query().Get("q"))
}

// GET /api/trainings/{id}/live?lane=N - Live-Daten (Anzeige am Stand und
// Live-Ansicht), ohne Anmeldung wie die Spiel-Anzeige.
func (a *APIServer) getTrainingLive(w http.ResponseWriter, r *http.Request) (any, error) {
	lane, _ := strconv.Atoi(r.URL.Query().Get("lane"))
	return a.store.TrainingLive(r.Context(), r.PathValue("id"), lane)
}

// GET /api/lanes/{no}/training - Trainingswettkampf am Stand (null = keiner).
func (a *APIServer) getLaneTraining(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil || no < 1 {
		return nil, errBadRequest("ungültige Standnummer")
	}
	id, name, err := a.store.trainingAnLane(r.Context(), no)
	if err != nil || id == "" {
		return nil, err
	}
	return map[string]any{"event_id": id, "name": name}, nil
}
