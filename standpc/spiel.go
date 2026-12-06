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
	"fmt"
	"io"
	"net/http"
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
