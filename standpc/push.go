// ============================================================================
// push.go – Weckruf vom Server (stehende Verbindung)
//
// Der Stand-PC haelt GET /api/lanes/{n}/events (SSE) zum Server offen
// (server/lane_push.go). Aendert sich serverseitig etwas fuer diesen Stand
// (Belegung, Zeitstart, Wertungsfreigabe, Serienstart, Stechen, Sperre,
// Preisschiessen, Einstellungen), kommt "event: wake" und der Stand-PC macht
// sofort einen Abfragezyklus (pollCycle) - der Weckruf traegt keine Daten.
//
// Rueckfallebene: Steht die Verbindung, wird nur noch alle pushFallback
// regelmaessig abgefragt, sonst wie bisher alle 3 s. Bricht sie ab, verbindet
// sich der Stand-PC mit wachsendem Abstand neu. Nach jedem (Neu-)Verbinden
// wird einmal abgefragt (Aenderungen waehrend der Unterbrechung).
// ============================================================================
package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
)

const (
	pushFallback = 10 * time.Second // Abfrage-Takt bei stehender Verbindung
	pushIdleMax  = 50 * time.Second // ohne Lebenszeichen (Server: alle 20 s) gilt sie als tot
)

// wake: Abfrage anstossen (nicht blockierend, mehrere verschmelzen).
func (m *SessionManager) wake() {
	select {
	case m.wakeCh <- struct{}{}:
	default:
	}
}

// PushConnected: stehende Verbindung zum Server aktiv.
func (m *SessionManager) PushConnected() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.pushConnected
}

func (m *SessionManager) setPushConnected(v bool) {
	m.mu.Lock()
	changed := m.pushConnected != v
	m.pushConnected = v
	m.mu.Unlock()
	if changed {
		if v {
			log.Printf("Push: Verbindung zum Server steht (Abfrage alle %s als Rückfall)", pushFallback)
		} else {
			log.Printf("Push: Verbindung getrennt – Abfrage alle 3 s")
		}
	}
}

// runPush haelt die Verbindung (Goroutine, endet mit ctx).
func (m *SessionManager) runPush(ctx context.Context) {
	url := fmt.Sprintf("%s/api/lanes/%d/events", m.cfg.ServerURL, m.cfg.LaneNo)
	client := &http.Client{} // kein Timeout: stehende Verbindung (Wachhund in pushOnce)
	backoff := time.Second
	for ctx.Err() == nil {
		ok := m.pushOnce(ctx, client, url)
		m.setPushConnected(false)
		if ok {
			backoff = time.Second
		} else if backoff < 30*time.Second {
			backoff *= 2
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
	}
}

// pushOnce: eine Verbindung bis zum Abbruch; true = sie stand.
func (m *SessionManager) pushOnce(parent context.Context, client *http.Client, url string) bool {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		// aelterer Server ohne Push: selten neu versuchen
		if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
			select {
			case <-parent.Done():
			case <-time.After(5 * time.Minute):
			}
		}
		return false
	}
	m.setPushConnected(true)
	m.wake() // Aenderungen waehrend der Unterbrechung nachholen

	// Wachhund: ohne Zeile (Server sendet alle 20 s ein Lebenszeichen) abbrechen
	alive := make(chan struct{}, 1)
	go func() {
		t := time.NewTimer(pushIdleMax)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-alive:
				if !t.Stop() {
					<-t.C
				}
				t.Reset(pushIdleMax)
			case <-t.C:
				log.Printf("Push: kein Lebenszeichen seit %s – neu verbinden", pushIdleMax)
				cancel()
				return
			}
		}
	}()
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		select {
		case alive <- struct{}{}:
		default:
		}
		if line := sc.Text(); line == "event: wake" {
			m.wake()
		}
	}
	return true
}

// ShotsStored: Schuesse sind in der Datenbank (db.go). Ob eine
// Preisschiessen-Scheibe fertig ist bzw. ein Selbstbedienungs-Starter
// geschossen hat, berechnet der Server aus den gespeicherten Schuessen - und
// Schuesse loesen bewusst keinen Weckruf aus. Darum hier selbst abfragen,
// aber nur, wenn am Stand Preisschiessen oder Selbstbedienung laeuft.
func (m *SessionManager) ShotsStored() {
	m.mu.RLock()
	need := m.psInfo != nil || m.wkInfo != nil
	m.mu.RUnlock()
	if need && m.wakeCh != nil {
		m.wake()
	}
}
