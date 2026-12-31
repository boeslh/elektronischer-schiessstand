package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestTestschuesseStandLauf(t *testing.T) {
	var n atomic.Int32
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/testshoot" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		n.Add(1)
		w.Write([]byte(`{"z_mm":25,"shot":{"ring":9,"decimal":9.7,"mode":"wertung","rejected":false}}`))
	}))
	defer ok.Close()

	s := &tsStand{Stand: 1, Anzahl: 4, Status: "laeuft"}
	start := time.Now()
	tsStandLauf(context.Background(), s, ok.URL, 4, 50*time.Millisecond, 25)
	if s.Status != "fertig" || s.OK != 4 || s.Fehler != 0 || n.Load() != 4 {
		t.Fatalf("Stand: %+v, Aufrufe %d", s, n.Load())
	}
	if d := time.Since(start); d < 150*time.Millisecond {
		t.Fatalf("Abstand nicht eingehalten: %v", d)
	}
	if s.Schuesse[3].Nr != 4 || s.Schuesse[3].Decimal != 9.7 {
		t.Fatalf("Schuss: %+v", s.Schuesse[3])
	}

	// Fehler: nach tsMaxFehlerFolge Fehlern in Folge abbrechen
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Messrahmen: kein Geraet verbunden", http.StatusBadGateway)
	}))
	defer bad.Close()
	s = &tsStand{Stand: 2, Anzahl: 10, Status: "laeuft"}
	tsStandLauf(context.Background(), s, bad.URL, 10, time.Millisecond, 25)
	if s.Status != "fehler" || s.Gesendet != tsMaxFehlerFolge {
		t.Fatalf("Fehlerabbruch: %+v", s)
	}

	// Stopp
	ctx, cancel := context.WithCancel(context.Background())
	s = &tsStand{Stand: 3, Anzahl: 100, Status: "laeuft"}
	go func() { time.Sleep(120 * time.Millisecond); cancel() }()
	tsStandLauf(ctx, s, ok.URL, 100, 50*time.Millisecond, 25)
	if s.Status != "abgebrochen" || s.Gesendet >= 100 {
		t.Fatalf("Stopp: %+v", s)
	}
}
