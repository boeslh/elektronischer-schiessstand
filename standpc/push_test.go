package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// Weckruf kommt an, nach Abbruch verbindet der Stand-PC neu und holt nach.
func TestPushWakeAndReconnect(t *testing.T) {
	var conns int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&conns, 1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: hello\ndata: {}\n\n")
		w.(http.Flusher).Flush()
		if n == 1 {
			time.Sleep(100 * time.Millisecond)
			fmt.Fprint(w, "event: wake\ndata: {}\n\n")
			w.(http.Flusher).Flush()
			time.Sleep(100 * time.Millisecond)
			return // Verbindung bricht ab
		}
		<-r.Context().Done()
	}))
	defer srv.Close()
	cfg := &Config{LaneNo: 7, ServerURL: srv.URL}
	m := &SessionManager{cfg: cfg, web: &WebServer{cfg: cfg}, wakeCh: make(chan struct{}, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.runPush(ctx)
	wakes := 0
	deadline := time.After(5 * time.Second)
	for atomic.LoadInt32(&conns) < 2 || wakes < 3 {
		select {
		case <-m.wakeCh:
			wakes++ // Verbinden, wake, Neu-Verbinden
		case <-deadline:
			t.Fatalf("Verbindungen %d, Weckrufe %d", atomic.LoadInt32(&conns), wakes)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if !m.PushConnected() {
		t.Fatal("nach Neu-Verbinden nicht verbunden")
	}
}
