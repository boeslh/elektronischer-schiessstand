// ============================================================================
// training.go – Trainingswettkampf mit virtuellen Gegnern (server/training.go):
// der Stand-PC fragt alle 3 s beim Server, ob die Session dieses Stands zu
// einem Trainingswettkampf gehört (GET /api/lanes/{no}/training), und meldet
// das als SSE-Event "training" an die Anzeige (web/index.html). Die blendet
// dann rechts /training-brett als iframe ein: Rangliste und Scheiben der
// Gegner, gezeichnet von server/web/training.js. Skript und Daten holt der
// Stand-PC beim Server, das Anzeigegerät braucht nur den Stand-PC.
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

func (m *SessionManager) runTrainingPoll(ctx context.Context) {
	if m.cfg.ServerURL == "" || m.cfg.Standalone {
		return
	}
	u := fmt.Sprintf("%s/api/lanes/%d/training", m.cfg.ServerURL, m.cfg.LaneNo)
	client := &http.Client{Timeout: 3 * time.Second}
	var last []byte
	for {
		m.web.pollTraining(client, u, &last)
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

func (ws *WebServer) pollTraining(client *http.Client, u string, last *[]byte) {
	resp, err := client.Get(u)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	body := []byte("null")
	if resp.StatusCode == http.StatusOK { // älterer Server ohne Training: 404 -> null
		b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if err != nil {
			return
		}
		if b = bytes.TrimSpace(b); len(b) > 0 {
			body = b
		}
	}
	if bytes.Equal(body, *last) {
		return
	}
	*last = body
	ws.mu.Lock()
	ws.trainingInfo = body
	ws.mu.Unlock()
	ws.broadcast("training", body)
}

//go:embed web/training-brett.html
var trainingBrettHTML []byte

var trainingJS struct {
	sync.Mutex
	data []byte
	at   time.Time
}

func (ws *WebServer) handleTrainingBrett(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(trainingBrettHTML)
}

func (ws *WebServer) handleTrainingJS(w http.ResponseWriter, r *http.Request) {
	if ws.cfg.ServerURL == "" {
		http.Error(w, "kein Server", http.StatusServiceUnavailable)
		return
	}
	trainingJS.Lock()
	data := trainingJS.data
	if data == nil || time.Since(trainingJS.at) > 5*time.Minute {
		if b, err := spielHolen(ws.cfg.ServerURL + "/training.js"); err == nil {
			trainingJS.data, trainingJS.at, data = b, time.Now(), b
		} else if data == nil {
			trainingJS.Unlock()
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
	}
	trainingJS.Unlock()
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(data)
}

// handleTrainingJSON: Live-Daten des Trainingswettkampfs an diesem Stand.
func (ws *WebServer) handleTrainingJSON(w http.ResponseWriter, r *http.Request) {
	ws.mu.Lock()
	info := ws.trainingInfo
	ws.mu.Unlock()
	var ti struct {
		EventID string `json:"event_id"`
	}
	_ = json.Unmarshal(info, &ti)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if ti.EventID == "" || ws.cfg.ServerURL == "" {
		http.Error(w, `{"error":"kein Trainingswettkampf an diesem Stand"}`, http.StatusNotFound)
		return
	}
	b, err := spielHolen(fmt.Sprintf("%s/api/trainings/%s/live?lane=%d", ws.cfg.ServerURL, url.PathEscape(ti.EventID), ws.cfg.LaneNo))
	if err != nil {
		http.Error(w, `{"error":"Server nicht erreichbar"}`, http.StatusBadGateway)
		return
	}
	w.Write(b)
}
