// ============================================================================
// lane_push.go – Weckruf an die Stand-PCs (stehende Verbindung)
//
// Die Datenbank meldet Aenderungen, die ein Stand-PC beim Abfragen holt, per
// pg_notify('lane_changed', '<Standnummer>') ('0' = alle; Trigger aus
// migrations/118_lane_notify.sql). Jeder Stand-PC haelt
//   GET /api/lanes/{no}/events   (SSE, signiert wie die anderen Aufrufe)
// offen und bekommt dann "event: wake". Er fragt daraufhin sofort ab - die
// Daten selbst kommen weiter ueber die bekannten Abfragen, der Weckruf traegt
// keinen Zustand. Bricht die Verbindung ab, fragt der Stand-PC wie bisher
// regelmaessig ab (Rueckfallebene).
// ============================================================================
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

type LanePushHub struct {
	mu   sync.Mutex
	subs map[int]map[chan struct{}]struct{}
}

func NewLanePushHub() *LanePushHub {
	return &LanePushHub{subs: map[int]map[chan struct{}]struct{}{}}
}

// subscribe: Weckkanal eines Stands (Puffer 1 = mehrere Meldungen
// verschmelzen zu einem Weckruf).
func (h *LanePushHub) subscribe(lane int) (chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	h.mu.Lock()
	if h.subs[lane] == nil {
		h.subs[lane] = map[chan struct{}]struct{}{}
	}
	h.subs[lane][ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs[lane], ch)
		if len(h.subs[lane]) == 0 {
			delete(h.subs, lane)
		}
		h.mu.Unlock()
	}
}

// wake: Stand lane wecken (0 = alle).
func (h *LanePushHub) wake(lane int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	send := func(m map[chan struct{}]struct{}) {
		for ch := range m {
			select {
			case ch <- struct{}{}:
			default: // Weckruf steht schon aus
			}
		}
	}
	if lane == 0 {
		for _, m := range h.subs {
			send(m)
		}
		return
	}
	send(h.subs[lane])
}

// connected: Staende mit stehender Verbindung (Anzeige/Diagnose).
func (h *LanePushHub) connected() map[int]int {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := map[int]int{}
	for l, m := range h.subs {
		out[l] = len(m)
	}
	return out
}

// RunListener: eigene LISTEN-Verbindung mit Reconnect. Nach einem
// Reconnect werden alle Staende geweckt (Meldungen dazwischen fehlen).
func (h *LanePushHub) RunListener(ctx context.Context, dsn string) {
	first := true
	for {
		err := h.listenOnce(ctx, dsn, first)
		if ctx.Err() != nil {
			return
		}
		first = false
		log.Printf("LISTEN lane_changed: %v – Reconnect in 3s", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

func (h *LanePushHub) listenOnce(ctx context.Context, dsn string, first bool) error {
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())
	if _, err := conn.Exec(ctx, "LISTEN lane_changed"); err != nil {
		return err
	}
	if !first {
		h.wake(0)
	}
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		if lane, err := strconv.Atoi(n.Payload); err == nil {
			h.wake(lane)
		}
	}
}

// GET /api/lanes/{no}/events – SSE fuer den Stand-PC.
func (a *APIServer) laneEvents(w http.ResponseWriter, r *http.Request) {
	lane, err := strconv.Atoi(r.PathValue("no"))
	if err != nil || lane < 1 || lane > 999 {
		http.Error(w, `{"error":"ungueltige Standnummer"}`, http.StatusBadRequest)
		return
	}
	if len(a.standpcPSK) > 0 {
		err := sigVerify(a.standpcPSK, r)
		switch {
		case err == nil:
			a.noteStandpcAuth(lane, true, "")
		case errors.Is(err, errSigMissing) && a.standpcAuthOptional:
			a.noteStandpcAuth(lane, false, "")
		default:
			a.noteStandpcAuth(lane, false, err.Error())
			log.Printf("Stand-PC-Push abgelehnt (Stand %d von %s): %v", lane, r.RemoteAddr, err)
			http.Error(w, fmt.Sprintf(`{"error":%q}`, "Stand-PC: "+err.Error()), http.StatusUnauthorized)
			return
		}
	}
	flusher, ok := w.(http.Flusher)
	if !ok || a.lanePush == nil {
		http.Error(w, `{"error":"Push nicht verfuegbar"}`, http.StatusNotImplemented)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	ch, abmelden := a.lanePush.subscribe(lane)
	defer abmelden()
	fmt.Fprint(w, "event: hello\ndata: {}\n\n")
	flusher.Flush()
	keepAlive := time.NewTicker(20 * time.Second)
	defer keepAlive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ch:
			if _, err := fmt.Fprint(w, "event: wake\ndata: {}\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case <-keepAlive.C:
			if _, err := fmt.Fprint(w, ": ka\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
