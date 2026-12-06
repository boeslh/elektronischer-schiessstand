// ============================================================================
// spiel.go – Anzeige-Slot Typ "spiel" (Kachel Spiele im Server, Schnell-
// belegung über POST /api/spiele/{id}/anzeige). Zeigt das Spielbrett mit
// spiel.js (unveränderte Kopie von server/web/spiel.js, die Gleichheit prüft
// server/spiel_kopie_test.go) und liest die Daten nur aus der Datenbank:
// Zustand und Zug-Ergebnisse berechnet allein der Server.
//
//	GET /anzeige/{id}            Seite (über anzeige.go)
//	GET /anzeige/{id}/spiel.json Daten im Format von server/spiele.go SpielAnzeige;
//	                             {"neu_laden":true}, wenn der Slot kein Spiel
//	                             mehr bzw. ein anderes zeigt
//
// ============================================================================
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed spiel.js
var spielJS string

type spielSlotParams struct {
	SpielID string `json:"spiel_id"`
}

func renderSpielAnzeige(w io.Writer, slot anzeigeSlot) {
	var p spielSlotParams
	_ = json.Unmarshal(slot.Params, &p)
	pj, _ := json.Marshal(p.SpielID)
	fmt.Fprintf(w, `<!DOCTYPE html><html lang="de"><head><meta charset="UTF-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Spiel – Anzeige %d</title><style>html,body{margin:0;background:#1d2b1a}</style></head><body>
<script>%s</script>
<script>
const SPIEL_ID = %s;
SpielAnzeige.starte(document.body, {url: location.pathname.replace(/\/$/, '') + '/spiel.json?spiel=' + encodeURIComponent(SPIEL_ID)});
</script></body></html>`, slot.ID, spielJS, pj)
}

type spielAnzeigeSpieler struct {
	Nr        int    `json:"nr"`
	ShooterID string `json:"shooter_id"`
	Name      string `json:"name"`
	LaneNo    int    `json:"lane_no"`
	Scheibe   string `json:"scheibe"`
	Farbe     string `json:"farbe"`
}

type spielAnzeigeZug struct {
	Seq       int             `json:"seq"`
	Art       string          `json:"art"`
	SpielerNr *int16          `json:"spieler_nr"`
	LaneNo    int             `json:"lane_no"`
	Ring      *int16          `json:"ring"`
	Decimal   *float64        `json:"decimal"`
	Wert      int             `json:"wert"`
	Rueck     int             `json:"wert_rueck,omitempty"`
	Gewertet  bool            `json:"gewertet"`
	Zurueck   bool            `json:"zurueckgenommen"`
	Ergebnis  json.RawMessage `json:"ergebnis"`
	Ts        time.Time       `json:"ts"`
}

type spielAnzeigeDaten struct {
	ID       string                `json:"id"`
	Typ      string                `json:"typ"`
	TypName  string                `json:"typ_name"`
	Name     string                `json:"name"`
	Optionen json.RawMessage       `json:"optionen"`
	Brett    json.RawMessage       `json:"brett"`
	Zustand  json.RawMessage       `json:"zustand"`
	Status   string                `json:"status"`
	Spieler  []spielAnzeigeSpieler `json:"spieler"`
	Zuege    []spielAnzeigeZug     `json:"zuege"`
}

// Spielnamen (der Katalog liegt im Server; hier nur für die Unterzeile)
var spielTypNamen = map[string]string{"schlammrennen": "Schlammrennen", "pferderennen": "Pferderennen", "fuchsjagd": "Fuchsjagd", "ringkampf": "Ringkampf", "tauziehen": "Mannschafts-Tauziehen", "turmbau": "Turmbau"}

func loadSpielAnzeige(ctx context.Context, pool *pgxpool.Pool, id string) (*spielAnzeigeDaten, error) {
	d := &spielAnzeigeDaten{Spieler: []spielAnzeigeSpieler{}, Zuege: []spielAnzeigeZug{}}
	err := pool.QueryRow(ctx, `
		SELECT id, typ, name, optionen, brett, zustand, status FROM spiele WHERE id = $1`, id,
	).Scan(&d.ID, &d.Typ, &d.Name, &d.Optionen, &d.Brett, &d.Zustand, &d.Status)
	if err != nil {
		return nil, err
	}
	d.TypName = spielTypNamen[d.Typ]
	if d.TypName == "" {
		d.TypName = d.Typ
	}
	rows, err := pool.Query(ctx, `
		SELECT p.nr, p.shooter_id, TRIM(COALESCE(sh.first_name,'') || ' ' || sh.last_name),
		       p.lane_no, p.scheibe, p.farbe
		FROM spiel_spieler p JOIN shooters sh ON sh.id = p.shooter_id
		WHERE p.spiel_id = $1 ORDER BY p.nr`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var p spielAnzeigeSpieler
		if err := rows.Scan(&p.Nr, &p.ShooterID, &p.Name, &p.LaneNo, &p.Scheibe, &p.Farbe); err != nil {
			rows.Close()
			return nil, err
		}
		d.Spieler = append(d.Spieler, p)
	}
	rows.Close()
	rows, err = pool.Query(ctx, `
		SELECT seq, art, spieler_nr, lane_no, ring, decimal_value::float8, wert, wert_rueck, gewertet,
		       zurueckgenommen, ergebnis, ts
		FROM spiel_zuege WHERE spiel_id = $1 ORDER BY seq`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var z spielAnzeigeZug
		if err := rows.Scan(&z.Seq, &z.Art, &z.SpielerNr, &z.LaneNo, &z.Ring, &z.Decimal, &z.Wert, &z.Rueck, &z.Gewertet,
			&z.Zurueck, &z.Ergebnis, &z.Ts); err != nil {
			return nil, err
		}
		d.Zuege = append(d.Zuege, z)
	}
	return d, rows.Err()
}

func (h *anzeigeHandler) handleSpielJSON(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	slot := loadAnzeigeSlot(ctx, h.pool, r.PathValue("id"))
	var p spielSlotParams
	_ = json.Unmarshal(slot.Params, &p)
	if slot.Type != "spiel" || p.SpielID != r.URL.Query().Get("spiel") {
		w.Write([]byte(`{"neu_laden":true}`))
		return
	}
	d, err := loadSpielAnzeige(ctx, h.pool, p.SpielID)
	if err != nil {
		w.Write([]byte(`{}`))
		return
	}
	json.NewEncoder(w).Encode(d)
}
