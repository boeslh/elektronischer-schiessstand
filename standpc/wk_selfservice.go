package main

// wk_selfservice.go: Selbstbedienung bei Wettkaempfen am Stand-PC (Server:
// server/wk_selfservice.go). Ist der Stand fuer einen Wettkampf reserviert und
// frei, waehlt sich der Starter an der Anzeige selbst aus der Starterliste
// aus; danach laeuft alles wie bei einer Zuweisung durch die Aufsicht.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// WKSelfServiceLocal: Spiegel von server WKSelfServiceInfo (nil = keine
// Wettkampf-Selbstbedienung an diesem Stand).
type WKSelfServiceLocal struct {
	EventID      string `json:"event_id"`
	EventName    string `json:"event_name"`
	EventType    string `json:"event_type"`
	NeedsStarter bool   `json:"needs_starter"`
	Offen        int    `json:"offen"`
}

// pollWKSelfService: alle 3 s mit dem uebrigen Poll-Zyklus. Ein Server ohne
// diese Funktion (404) gilt als "keine Selbstbedienung".
func (m *SessionManager) pollWKSelfService(client *http.Client) {
	url := fmt.Sprintf("%s/api/lanes/%d/wettkampf-selbstbedienung", m.cfg.ServerURL, m.cfg.LaneNo)
	resp, err := client.Get(url)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	var info *WKSelfServiceLocal
	switch resp.StatusCode {
	case http.StatusOK:
		if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
			return
		}
	case http.StatusNotFound:
		info = nil
	default:
		return
	}
	m.mu.Lock()
	m.wkInfo = info
	m.mu.Unlock()
	m.web.BroadcastWKSelfService(info)
}

// WKInfo: zuletzt gepollter Zustand (nil = keine Wettkampf-Selbstbedienung).
func (m *SessionManager) WKInfo() *WKSelfServiceLocal {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.wkInfo
}

func (ws *WebServer) BroadcastWKSelfService(info *WKSelfServiceLocal) {
	data, err := json.Marshal(info)
	if err != nil {
		return
	}
	ws.broadcast("wettkampf_sb", data)
}

// GET /wettkampf-sb
func (ws *WebServer) handleWKSelfService(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if ws.sessions == nil {
		w.Write([]byte("null"))
		return
	}
	json.NewEncoder(w).Encode(ws.sessions.WKInfo())
}

// GET /wettkampf-sb/starter?q= und POST /wettkampf-sb/starter {starter_id}:
// an den Server durchreichen; nach erfolgreicher Wahl sofort nachpollen,
// damit die Session da ist, bevor der erste Schuss faellt.
func (ws *WebServer) handleWKSelfServiceStarter(w http.ResponseWriter, r *http.Request) {
	if ws.cfg.ServerURL == "" {
		http.Error(w, "kein server_url konfiguriert", http.StatusServiceUnavailable)
		return
	}
	url := fmt.Sprintf("%s/api/lanes/%d/wettkampf-selbstbedienung/starter", ws.cfg.ServerURL, ws.cfg.LaneNo)
	var body io.Reader
	if r.Method == http.MethodGet {
		if r.URL.RawQuery != "" {
			url += "?" + r.URL.RawQuery
		}
	} else {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "ungueltige Anfrage", http.StatusBadRequest)
			return
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(r.Method, url, body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		http.Error(w, "Server nicht erreichbar: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if r.Method == http.MethodPost && resp.StatusCode == http.StatusOK && ws.sessions != nil {
		ws.sessions.PollNow()
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	w.Write(respBody)
}
