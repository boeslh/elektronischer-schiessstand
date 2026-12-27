// esp32_config_snapshots.go – manuelle Sicherungen der Messrahmen-
// Konfiguration (migrations/123_esp32_config_snapshots.sql).
//
// Einstellungen → Schießstände: "Konfig sichern" fragt den Stand-PC
// (GET {standpc_url}/api/device-config, signiert) und speichert die frisch
// ausgelesene Konfiguration komplett; "Gesichert" listet die Sicherungen eines
// Stands und zeigt sie an (mit Unterschieden zur vorherigen Sicherung).
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type ConfigSnapshot struct {
	ID        int64             `json:"id"`
	LaneNo    int               `json:"lane_no"`
	MAC       string            `json:"mac"`
	Firmware  string            `json:"firmware"`
	Board     string            `json:"board"`
	Note      string            `json:"note"`
	Settings  map[string]string `json:"settings,omitempty"`
	Raw       json.RawMessage   `json:"raw,omitempty"`
	CreatedAt time.Time         `json:"created_at"`
	// nur in der Liste: Anzahl geänderter Schlüssel gegenüber der
	// vorherigen Sicherung desselben Stands (nil = erste Sicherung)
	Changed *int `json:"changed,omitempty"`
}

func (s *Store) InsertConfigSnapshot(ctx context.Context, c *ConfigSnapshot) error {
	return s.pool.QueryRow(ctx, `
		INSERT INTO esp32_config_snapshots (lane_no, mac, firmware, board, note, settings, raw)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id, created_at`,
		c.LaneNo, c.MAC, c.Firmware, c.Board, c.Note, c.Settings, c.Raw).Scan(&c.ID, &c.CreatedAt)
}

// ListConfigSnapshots: Sicherungen eines Stands (laneNo<=0: alle), neueste
// zuerst, ohne raw.
func (s *Store) ListConfigSnapshots(ctx context.Context, laneNo int) ([]ConfigSnapshot, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, lane_no, mac, firmware, board, note, settings, created_at
		FROM esp32_config_snapshots WHERE ($1 <= 0 OR lane_no=$1) ORDER BY lane_no, id`, laneNo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []ConfigSnapshot
	for rows.Next() {
		var c ConfigSnapshot
		if err := rows.Scan(&c.ID, &c.LaneNo, &c.MAC, &c.Firmware, &c.Board, &c.Note, &c.Settings, &c.CreatedAt); err != nil {
			return nil, err
		}
		if n := len(all); n > 0 && all[n-1].LaneNo == c.LaneNo {
			d := len(diffSettings(all[n-1].Settings, c.Settings))
			c.Changed = &d
		}
		all = append(all, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]ConfigSnapshot, 0, len(all))
	for i := len(all) - 1; i >= 0; i-- {
		all[i].Settings = nil
		out = append(out, all[i])
	}
	return out, nil
}

func (s *Store) GetConfigSnapshot(ctx context.Context, id int64) (*ConfigSnapshot, error) {
	var c ConfigSnapshot
	err := s.pool.QueryRow(ctx, `
		SELECT id, lane_no, mac, firmware, board, note, settings, raw, created_at
		FROM esp32_config_snapshots WHERE id=$1`, id).
		Scan(&c.ID, &c.LaneNo, &c.MAC, &c.Firmware, &c.Board, &c.Note, &c.Settings, &c.Raw, &c.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// prevConfigSnapshot: die vorherige Sicherung desselben Stands (nil = keine).
func (s *Store) prevConfigSnapshot(ctx context.Context, c *ConfigSnapshot) (*ConfigSnapshot, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `SELECT id FROM esp32_config_snapshots WHERE lane_no=$1 AND id<$2 ORDER BY id DESC LIMIT 1`,
		c.LaneNo, c.ID).Scan(&id)
	if err != nil {
		if strings.Contains(err.Error(), "no rows") {
			return nil, nil
		}
		return nil, err
	}
	return s.GetConfigSnapshot(ctx, id)
}

func (s *Store) DeleteConfigSnapshot(ctx context.Context, id int64) (bool, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM esp32_config_snapshots WHERE id=$1`, id)
	return tag.RowsAffected() > 0, err
}

// diffSettings: Schlüssel, deren Wert sich von a nach b unterscheidet
// (einschließlich neu/entfallen).
func diffSettings(a, b map[string]string) []string {
	var out []string
	for k, v := range b {
		if av, ok := a[k]; !ok || av != v {
			out = append(out, k)
		}
	}
	for k := range a {
		if _, ok := b[k]; !ok {
			out = append(out, k)
		}
	}
	return out
}

// ── HTTP ────────────────────────────────────────────────────────────────

// postConfigSnapshot: POST /api/lanes/{no}/config-snapshots {note}
func (a *APIServer) postConfigSnapshot(w http.ResponseWriter, r *http.Request) (any, error) {
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungültige Stand-Nummer")
	}
	var body struct {
		Note string `json:"note"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			return nil, errBadRequest("ungültiger Body")
		}
	}
	lanes, err := a.store.ListLanes(r.Context())
	if err != nil {
		return nil, err
	}
	url := ""
	for _, l := range lanes {
		if l.LaneNo == no {
			url = l.StandPCURL
		}
	}
	if url == "" {
		return nil, &httpError{code: http.StatusConflict, msg: fmt.Sprintf("Stand %d hat keine Stand-PC-Adresse", no)}
	}
	resp, err := standpcHTTPClient(15 * time.Second).Get(url + "/api/device-config")
	if err != nil {
		return nil, &httpError{code: http.StatusBadGateway, msg: "Stand-PC nicht erreichbar: " + err.Error()}
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(data))
		if resp.StatusCode == http.StatusNotFound {
			msg = "Stand-PC kennt das Auslesen noch nicht (Stand-PC aktualisieren)"
		}
		return nil, &httpError{code: http.StatusBadGateway, msg: msg}
	}
	var dev struct {
		MAC      string            `json:"mac"`
		Firmware string            `json:"firmware"`
		Board    string            `json:"board"`
		Settings map[string]string `json:"settings"`
	}
	if err := json.Unmarshal(data, &dev); err != nil || len(dev.Settings) == 0 {
		return nil, &httpError{code: http.StatusBadGateway, msg: "ungültige Antwort vom Stand-PC"}
	}
	c := &ConfigSnapshot{LaneNo: no, MAC: dev.MAC, Firmware: dev.Firmware, Board: dev.Board,
		Note: strings.TrimSpace(body.Note), Settings: dev.Settings, Raw: data}
	if err := a.store.InsertConfigSnapshot(r.Context(), c); err != nil {
		return nil, err
	}
	c.Raw = nil
	return c, nil
}

// getConfigSnapshots: GET /api/config-snapshots?lane_no=N
func (a *APIServer) getConfigSnapshots(w http.ResponseWriter, r *http.Request) (any, error) {
	no, _ := strconv.Atoi(r.URL.Query().Get("lane_no"))
	list, err := a.store.ListConfigSnapshots(r.Context(), no)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []ConfigSnapshot{}
	}
	return list, nil
}

// getConfigSnapshot: GET /api/config-snapshots/{id} - mit der vorherigen
// Sicherung des Stands zum Vergleich.
func (a *APIServer) getConfigSnapshot(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return nil, errBadRequest("ungültige ID")
	}
	c, err := a.store.GetConfigSnapshot(r.Context(), id)
	if err != nil {
		if strings.Contains(err.Error(), "no rows") {
			return nil, &httpError{code: http.StatusNotFound, msg: "Sicherung nicht gefunden"}
		}
		return nil, err
	}
	resp := map[string]any{"snapshot": c}
	prev, err := a.store.prevConfigSnapshot(r.Context(), c)
	if err != nil {
		return nil, err
	}
	if prev != nil {
		resp["previous"] = map[string]any{"id": prev.ID, "created_at": prev.CreatedAt, "settings": prev.Settings}
	}
	return resp, nil
}

// deleteConfigSnapshot: DELETE /api/config-snapshots/{id}
func (a *APIServer) deleteConfigSnapshot(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return nil, errBadRequest("ungültige ID")
	}
	ok, err := a.store.DeleteConfigSnapshot(r.Context(), id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, &httpError{code: http.StatusNotFound, msg: "Sicherung nicht gefunden"}
	}
	return map[string]string{"status": "ok"}, nil
}
