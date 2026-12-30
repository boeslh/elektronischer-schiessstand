// ============================================================================
// spiel.go – Spiele der Kachel "Spiele" (server/spiele.go): der Stand-PC
// fragt beim Server ab, ob an diesem Stand gerade ein Spiel läuft und wer
// dran ist (GET /api/lanes/{no}/spiel), und reicht die Antwort unverändert
// als SSE-Event "spiel" an die Schützenanzeige (web/index.html, App) weiter.
// Gewertet wird nur im Server – der Stand-PC schießt ganz normal in die
// Session des Spiels.
//
// Während eines Spiels jede Sekunde (damit "Du bist dran" schnell
// erscheint), sonst alle 3 s. Gesendet wird nur bei Änderung; neue Browser
// bekommen den letzten Stand beim Verbinden (handleSSE).
// ============================================================================
package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"
)

func (m *SessionManager) runSpielPoll(ctx context.Context) {
	if m.cfg.ServerURL == "" || m.cfg.Standalone {
		return
	}
	url := fmt.Sprintf("%s/api/lanes/%d/spiel", m.cfg.ServerURL, m.cfg.LaneNo)
	client := &http.Client{Timeout: 3 * time.Second}
	var last []byte
	for {
		aktiv := m.web.pollSpiel(client, url, &last)
		warte := 3 * time.Second
		if aktiv {
			warte = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(warte):
		}
	}
}

// pollSpiel holt den Spielstand; true = an diesem Stand läuft ein Spiel.
func (ws *WebServer) pollSpiel(client *http.Client, url string, last *[]byte) bool {
	resp, err := client.Get(url)
	if err != nil {
		return len(*last) > 0 && !bytes.Equal(*last, []byte("null"))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// älterer Server ohne Spiele
		return false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return false
	}
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		body = []byte("null")
	}
	aktiv := !bytes.Equal(body, []byte("null"))
	if bytes.Equal(body, *last) {
		return aktiv
	}
	*last = body
	ws.mu.Lock()
	ws.spielInfo = body
	ws.mu.Unlock()
	ws.broadcast("spiel", body)
	return aktiv
}

// ----------------------------------------------------------------------------
// Spielbrett verkleinert in der Anzeige (Option "stand_anzeige" beim Anlegen
// des Spiels): web/index.html blendet /spiel-brett als iframe rechts unten
// ein. Die Seite nutzt dieselbe Zeichnung wie die große Spiel-Anzeige
// (server/web/spiel.js); Skript und Brettdaten holt der Stand-PC beim
// Server, damit das Anzeigegerät (Tablet, Kiosk) nur den Stand-PC erreichen
// muss.
// ----------------------------------------------------------------------------

//go:embed web/spiel-brett.html
var spielBrettHTML []byte

var spielClient = &http.Client{Timeout: 5 * time.Second}

// spiel.js ändert sich nur mit einem Server-Update: kurz zwischenspeichern.
var spielJS struct {
	sync.Mutex
	data []byte
	at   time.Time
}

func (ws *WebServer) handleSpielBrett(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(spielBrettHTML)
}

func (ws *WebServer) handleSpielJS(w http.ResponseWriter, r *http.Request) {
	if ws.cfg.ServerURL == "" {
		http.Error(w, "kein Server", http.StatusServiceUnavailable)
		return
	}
	spielJS.Lock()
	data := spielJS.data
	if data == nil || time.Since(spielJS.at) > 5*time.Minute {
		if b, err := spielHolen(ws.cfg.ServerURL + "/spiel.js"); err == nil {
			spielJS.data, spielJS.at, data = b, time.Now(), b
		} else if data == nil {
			spielJS.Unlock()
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
	}
	spielJS.Unlock()
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(data)
}

// handleSpielBrettJSON: Brettdaten des Spiels, das gerade an diesem Stand
// läuft (aus der zuletzt abgefragten Spielinfo) - null, wenn keins läuft.
func (ws *WebServer) handleSpielBrettJSON(w http.ResponseWriter, r *http.Request) {
	ws.mu.Lock()
	info := ws.spielInfo
	ws.mu.Unlock()
	var si struct {
		SpielID string `json:"spiel_id"`
	}
	_ = json.Unmarshal(info, &si)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if si.SpielID == "" || ws.cfg.ServerURL == "" {
		http.Error(w, `{"error":"kein Spiel an diesem Stand"}`, http.StatusNotFound)
		return
	}
	b, err := spielHolen(ws.cfg.ServerURL + "/api/spiele/" + url.PathEscape(si.SpielID) + "/anzeige.json")
	if err != nil {
		http.Error(w, `{"error":"Server nicht erreichbar"}`, http.StatusBadGateway)
		return
	}
	w.Write(b)
}

func spielHolen(u string) ([]byte, error) {
	resp, err := spielClient.Get(u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Server: HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}
