package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Das Feld synthetic aus dem shot-Telegramm landet im Shot.
func TestSyntheticFieldParsed(t *testing.T) {
	out := make(chan RawShot, 2)
	dispatchLine([]byte(`{"type":"shot","seq":3,"x_um":1000,"y_um":-2000,"pos_valid":1,"clean":1,"hits":6,"synthetic":1}`), out, nil, nil)
	dispatchLine([]byte(`{"type":"shot","seq":4,"x_um":1000,"y_um":-2000,"pos_valid":1,"clean":1,"hits":6}`), out, nil, nil)
	sc := lgScorer()
	if s := processShot(<-out, sc); !s.Synthetic {
		t.Fatal("synthetic:1 nicht uebernommen")
	}
	if s := processShot(<-out, sc); s.Synthetic {
		t.Fatal("echter Schuss als Testschuss markiert")
	}
}

// Testschuesse zaehlen nur im Entwicklermodus.
func TestSyntheticRejectMsg(t *testing.T) {
	cases := []struct {
		shot Shot
		dev  bool
		want bool
	}{
		{Shot{Synthetic: true}, false, true},
		{Shot{Synthetic: true}, true, false},
		{Shot{}, false, false},
		{Shot{Synthetic: true, Rejected: true, RejectMsg: "only 2 mic(s)"}, false, false}, // eigener Grund bleibt
	}
	for i, c := range cases {
		if got := syntheticRejectMsg(&c.shot, c.dev) != ""; got != c.want {
			t.Errorf("Fall %d: verworfen=%v, erwartet %v", i, got, c.want)
		}
	}
}

// fakeTestshootESP32 beantwortet TESTSHOOT wie die Firmware: ok mit Lage,
// danach ein shot-Telegramm mit synthetic:1 (ohne corr).
type fakeTestshootESP32 struct {
	cmds *CommandManager
	out  chan RawShot
	fail string
}

func (f *fakeTestshootESP32) Write(p []byte) (int, error) {
	line := strings.TrimSpace(string(p))
	cmd, id, _ := strings.Cut(line, " #")
	go func() {
		if !strings.HasPrefix(cmd, "TESTSHOOT") {
			return
		}
		if f.fail != "" {
			dispatchLine([]byte(`{"type":"error","msg":"`+f.fail+`","corr":`+id+`}`), f.out, f.cmds, nil)
			return
		}
		dispatchLine([]byte(`{"type":"ok","cmd":"testshoot","z_mm":5.00,"target_x_um":1200,"target_y_um":-800,"corr":`+id+`}`), f.out, f.cmds, nil)
		dispatchLine([]byte(`{"type":"shot","seq":9,"x_um":1200,"y_um":-800,"pos_valid":1,"clean":1,"hits":6,"synthetic":1}`), f.out, f.cmds, nil)
	}()
	return len(p), nil
}

func newTestshootServer(t *testing.T, dev bool, fail string) (*WebServer, chan RawShot) {
	t.Helper()
	cfg := &Config{DevMode: dev}
	link := NewDeviceLink(nil)
	ws := &WebServer{cfg: cfg, cmds: NewCommandManager(link)}
	ws.sessions = NewSessionManager(cfg, ws, nil)
	out := make(chan RawShot, 4)
	link.SetActive(&fakeTestshootESP32{cmds: ws.cmds, out: out, fail: fail}, true)
	// verkuerzte Pipeline aus main(): auswerten, Regel anwenden, melden
	go func() {
		for raw := range out {
			shot := processShot(raw, lgScorer())
			if msg := syntheticRejectMsg(&shot, ws.sessions.DevMode()); msg != "" {
				shot.Rejected, shot.RejectMsg = true, msg
			}
			if shot.Synthetic {
				ws.noteSyntheticShot(shot)
			}
		}
	}()
	t.Cleanup(func() { close(out) })
	return ws, out
}

func TestDevTestShootEndpoint(t *testing.T) {
	ws, _ := newTestshootServer(t, true, "")
	rec := httptest.NewRecorder()
	ws.handleDevTestShoot(rec, httptest.NewRequest("POST", "/dev/testshoot", strings.NewReader(`{"z_mm":5}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("Status %d: %s", rec.Code, rec.Body)
	}
	var res struct {
		TargetX int64 `json:"target_x_um"`
		Shot    *Shot `json:"shot"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.TargetX != 1200 || res.Shot == nil || !res.Shot.Synthetic || res.Shot.Rejected || res.Shot.Ring == 0 {
		t.Fatalf("unerwartete Antwort: %s", rec.Body)
	}
	if ws.synthWait != nil {
		t.Fatal("Wartestelle nicht freigegeben")
	}
}

func TestDevTestShootRequiresDevMode(t *testing.T) {
	ws, _ := newTestshootServer(t, false, "")
	rec := httptest.NewRecorder()
	ws.handleDevTestShoot(rec, httptest.NewRequest("POST", "/dev/testshoot", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("Status %d, erwartet 403", rec.Code)
	}
}

func TestDevTestShootFirmwareError(t *testing.T) {
	ws, _ := newTestshootServer(t, true, "debounce active")
	rec := httptest.NewRecorder()
	ws.handleDevTestShoot(rec, httptest.NewRequest("POST", "/dev/testshoot", nil))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "debounce active") {
		t.Fatalf("Status %d: %s", rec.Code, rec.Body)
	}
	if ws.synthWait != nil {
		t.Fatal("Wartestelle nach Fehler nicht freigegeben")
	}
}

func lgScorer() *Scorer {
	td := TargetGeomToTargetDef(builtinTargets["1"], 4.5, true)
	return NewScorer(&td)
}
