package main

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLanePushHubWake(t *testing.T) {
	h := NewLanePushHub()
	c4, ab4 := h.subscribe(4)
	c5, _ := h.subscribe(5)
	h.wake(4)
	h.wake(4) // verschmilzt (Puffer 1)
	if len(c4) != 1 || len(c5) != 0 {
		t.Fatalf("wake(4): c4=%d c5=%d", len(c4), len(c5))
	}
	<-c4
	h.wake(0)
	if len(c4) != 1 || len(c5) != 1 {
		t.Fatalf("wake(0): c4=%d c5=%d", len(c4), len(c5))
	}
	ab4()
	if _, ok := h.connected()[4]; ok {
		t.Fatal("Stand 4 nach Abmelden noch verbunden")
	}
}

func TestLaneEventsSSE(t *testing.T) {
	a := &APIServer{lanePush: NewLanePushHub()}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/lanes/{no}/events", a.laneEvents)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/lanes/7/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("Content-Type %q", resp.Header.Get("Content-Type"))
	}
	sc := bufio.NewScanner(resp.Body)
	got := []string{}
	for sc.Scan() {
		if l := sc.Text(); strings.HasPrefix(l, "event: ") {
			got = append(got, l)
			if l == "event: hello" {
				a.lanePush.wake(7)
			}
			if l == "event: wake" {
				break
			}
		}
	}
	if strings.Join(got, ",") != "event: hello,event: wake" {
		t.Fatalf("Ereignisse: %v", got)
	}
}
