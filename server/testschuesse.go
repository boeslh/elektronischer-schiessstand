package main

// testschuesse.go: Entwicklung → „Testschüsse über den Messrahmen“. Der
// Server laesst auf einem oder mehreren Staenden gleichzeitig synthetische
// Schuesse der Firmware ausloesen (TESTSHOOT, standpc/testshoot.go). Jeder
// Stand laeuft in einer eigenen Goroutine, Schuss fuer Schuss mit festem
// Abstand. Die Schuesse gehen den normalen Weg Rahmen → Stand-PC → Server →
// Anzeige; ohne Entwicklermodus speichert der Stand-PC sie als verworfen.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

type tsSchuss struct {
	Nr        int     `json:"nr"`
	Zeit      string  `json:"zeit"`
	Ring      int     `json:"ring"`
	Decimal   float64 `json:"decimal"`
	Mode      string  `json:"mode,omitempty"`
	Rejected  bool    `json:"rejected,omitempty"`
	RejectMsg string  `json:"reject_msg,omitempty"`
	Fehler    string  `json:"fehler,omitempty"`
}

type tsStand struct {
	Stand    int        `json:"stand"`
	Anzahl   int        `json:"anzahl"`
	Gesendet int        `json:"gesendet"`
	OK       int        `json:"ok"`
	Fehler   int        `json:"fehler"`
	Status   string     `json:"status"` // laeuft | fertig | abgebrochen | fehler
	Meldung  string     `json:"meldung,omitempty"`
	Schuesse []tsSchuss `json:"schuesse"`
}

type tsAuftrag struct {
	mu      sync.Mutex
	laeuft  bool
	start   time.Time
	ende    time.Time
	abstand float64
	zmm     float64
	staende []*tsStand
	cancel  context.CancelFunc
}

var testschuesse tsAuftrag

// tsMaxFehlerFolge: so viele Fehler hintereinander beenden einen Stand.
const tsMaxFehlerFolge = 3

func (t *tsAuftrag) snapshotLocked() map[string]any {
	st := make([]tsStand, len(t.staende))
	for i, s := range t.staende {
		st[i] = *s
		st[i].Schuesse = append([]tsSchuss(nil), s.Schuesse...)
	}
	out := map[string]any{"laeuft": t.laeuft, "staende": st, "abstand_s": t.abstand, "z_mm": t.zmm}
	if !t.start.IsZero() {
		out["start"] = t.start.Format(time.RFC3339)
	}
	if !t.ende.IsZero() {
		out["ende"] = t.ende.Format(time.RFC3339)
	}
	return out
}

func (a *APIServer) getTestschuesse(w http.ResponseWriter, r *http.Request) (any, error) {
	testschuesse.mu.Lock()
	out := testschuesse.snapshotLocked()
	testschuesse.mu.Unlock()
	dev, err := a.store.GetStandpcDevMode(r.Context())
	if err != nil {
		return nil, err
	}
	out["dev_mode"] = dev
	return out, nil
}

func (a *APIServer) postTestschuesseStop(w http.ResponseWriter, r *http.Request) (any, error) {
	testschuesse.mu.Lock()
	if testschuesse.cancel != nil {
		testschuesse.cancel()
	}
	testschuesse.mu.Unlock()
	return map[string]bool{"ok": true}, nil
}

func (a *APIServer) postTestschuesse(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := decodeBody[struct {
		Staende  []int   `json:"staende"`
		Anzahl   int     `json:"anzahl"`
		AbstandS float64 `json:"abstand_s"`
		ZMM      float64 `json:"z_mm"`
	}](r)
	if err != nil {
		return nil, err
	}
	if len(body.Staende) == 0 {
		return nil, errBadRequest("mindestens einen Stand wählen")
	}
	if body.Anzahl < 1 || body.Anzahl > 500 {
		return nil, errBadRequest("Anzahl Schüsse 1–500")
	}
	if body.AbstandS == 0 {
		body.AbstandS = 3
	}
	if body.AbstandS < 1 || body.AbstandS > 600 {
		return nil, errBadRequest("Abstand 1–600 s")
	}
	if body.ZMM == 0 {
		body.ZMM = 25
	}
	if body.ZMM < 1 || body.ZMM > 500 {
		return nil, errBadRequest("Streuung 1–500 mm")
	}

	lanes, err := a.store.ListLanes(r.Context())
	if err != nil {
		return nil, err
	}
	urls := map[int]string{}
	for _, l := range lanes {
		urls[l.LaneNo] = strings.TrimRight(l.StandPCURL, "/")
	}
	seen := map[int]bool{}
	var nos []int
	for _, no := range body.Staende {
		if seen[no] {
			continue
		}
		seen[no] = true
		u, ok := urls[no]
		if !ok {
			return nil, errNotFound(fmt.Sprintf("Stand %d gibt es nicht", no))
		}
		if u == "" {
			return nil, &httpError{code: http.StatusConflict, msg: fmt.Sprintf("Stand %d hat keine Stand-PC-Adresse", no)}
		}
		nos = append(nos, no)
	}
	sort.Ints(nos)

	t := &testschuesse
	t.mu.Lock()
	if t.laeuft {
		t.mu.Unlock()
		return nil, &httpError{code: http.StatusConflict, msg: "Es laufen bereits Testschüsse – zuerst stoppen"}
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.laeuft, t.start, t.ende, t.cancel = true, time.Now(), time.Time{}, cancel
	t.abstand, t.zmm = body.AbstandS, body.ZMM
	t.staende = nil
	for _, no := range nos {
		t.staende = append(t.staende, &tsStand{Stand: no, Anzahl: body.Anzahl, Status: "laeuft"})
	}
	staende := t.staende
	out := t.snapshotLocked()
	t.mu.Unlock()

	var wg sync.WaitGroup
	for _, s := range staende {
		wg.Add(1)
		go func(s *tsStand) {
			defer wg.Done()
			tsStandLauf(ctx, s, urls[s.Stand], body.Anzahl, time.Duration(body.AbstandS*float64(time.Second)), body.ZMM)
		}(s)
	}
	go func() {
		wg.Wait()
		cancel()
		t.mu.Lock()
		t.laeuft, t.ende = false, time.Now()
		t.mu.Unlock()
	}()
	return out, nil
}

// tsStandLauf feuert auf einem Stand anzahl Testschuesse im Abstand abstand.
func tsStandLauf(ctx context.Context, s *tsStand, url string, anzahl int, abstand time.Duration, zmm float64) {
	t := &testschuesse
	setze := func(f func()) {
		t.mu.Lock()
		f()
		t.mu.Unlock()
	}
	folge := 0
	next := time.Now()
	for i := 1; i <= anzahl; i++ {
		if i > 1 {
			select {
			case <-ctx.Done():
			case <-time.After(time.Until(next)):
			}
		}
		if ctx.Err() != nil {
			setze(func() { s.Status, s.Meldung = "abgebrochen", "gestoppt" })
			return
		}
		next = time.Now().Add(abstand)
		sch := tsEinSchuss(ctx, url, zmm)
		sch.Nr, sch.Zeit = i, time.Now().Format("15:04:05")
		setze(func() {
			s.Gesendet++
			if sch.Fehler != "" {
				s.Fehler++
				s.Meldung = sch.Fehler
			} else {
				s.OK++
			}
			s.Schuesse = append(s.Schuesse, sch)
		})
		if ctx.Err() != nil {
			setze(func() { s.Status, s.Meldung = "abgebrochen", "gestoppt" })
			return
		}
		if sch.Fehler != "" {
			folge++
			if folge >= tsMaxFehlerFolge {
				setze(func() {
					s.Status = "fehler"
					s.Meldung = fmt.Sprintf("%d Fehler in Folge: %s", folge, sch.Fehler)
				})
				return
			}
		} else {
			folge = 0
		}
	}
	setze(func() {
		s.Status = "fertig"
		if s.Fehler == 0 {
			s.Meldung = ""
		}
	})
}

// tsEinSchuss: ein Testschuss ueber POST /api/testshoot am Stand-PC.
func tsEinSchuss(ctx context.Context, url string, zmm float64) tsSchuss {
	b, _ := json.Marshal(map[string]float64{"z_mm": zmm})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url+"/api/testshoot", bytes.NewReader(b))
	if err != nil {
		return tsSchuss{Fehler: err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := standpcHTTPClient(15 * time.Second).Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return tsSchuss{Fehler: "gestoppt"}
		}
		return tsSchuss{Fehler: "Stand-PC nicht erreichbar: " + err.Error()}
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out struct {
		Error string `json:"error"`
		Shot  *struct {
			Ring      int     `json:"ring"`
			Decimal   float64 `json:"decimal"`
			Mode      string  `json:"mode"`
			Rejected  bool    `json:"rejected"`
			RejectMsg string  `json:"reject_msg"`
		} `json:"shot"`
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return tsSchuss{Fehler: "Stand-PC kennt Testschüsse noch nicht (Stand-PC aktualisieren)"}
	case resp.StatusCode == http.StatusGatewayTimeout:
		_ = json.Unmarshal(data, &out)
		if out.Error == "" {
			out.Error = "kein Schuss vom Messrahmen"
		}
		return tsSchuss{Fehler: out.Error}
	case resp.StatusCode != http.StatusOK:
		return tsSchuss{Fehler: strings.TrimSpace(string(data))}
	}
	if err := json.Unmarshal(data, &out); err != nil || out.Shot == nil {
		return tsSchuss{Fehler: "Antwort des Stand-PC unlesbar"}
	}
	return tsSchuss{Ring: out.Shot.Ring, Decimal: out.Shot.Decimal, Mode: out.Shot.Mode,
		Rejected: out.Shot.Rejected, RejectMsg: out.Shot.RejectMsg}
}
