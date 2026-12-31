package main

// lanelink.go: Anbindung der Messplatinen (Stand-PC-Konfiguration
// "transport"/"adapter_addr") aus der Server-Oberflaeche aendern
// (Einstellungen -> Schießstände, Zeile Messrahmen).
//
// Der Server greift dafuer NICHT auf den Stand-PC zu: Er merkt sich einen
// Auftrag je Stand, der Stand-PC holt ihn mit der Antwort auf seinen
// Live-Status ab (PUT /api/lanes/{n}/livestate, alle 3 s), schreibt seine
// Konfigurationsdatei und startet ueber systemd neu (standpc/linkconfig.go).
// Erledigt ist der Auftrag, sobald der Stand-PC die neue Anbindung meldet.
// Auftraege liegen nur im Speicher - nach einem Server-Neustart sind offene
// Auftraege weg (kurzlebig, die Oberflaeche zeigt das).

import (
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// LaneLinkReport meldet der Stand-PC mit dem Live-Status.
type LaneLinkReport struct {
	Transport   string `json:"transport"`
	AdapterAddr string `json:"adapter_addr,omitempty"`
	// TCPDial: Stand-PC waehlt den Messrahmen im WLAN-Server-Modus an
	// (Firmware ab 4.30.0, TCPMODE=SERVER)
	TCPDial  string `json:"tcp_dial,omitempty"`
	Editable bool   `json:"editable"`
	Restart     bool   `json:"restart"`
	Reason      string `json:"reason,omitempty"`
	ConfigFile  string `json:"config_file,omitempty"`
	ErrorID     int64  `json:"error_id,omitempty"`
	Error       string `json:"error,omitempty"`
	// Frame: Messrahmen (ESP32) erreichbar - nil bei Stand-PCs vor 1.2.2
	Frame *bool `json:"frame,omitempty"`
	// Switch: automatische Umschaltung des Uebertragungswegs am Stand-PC
	// (standpc/transport_switch.go) - Geraet und Stand-PC gemeinsam
	Switch *LaneLinkSwitch `json:"switch,omitempty"`
}

type LaneLinkSwitch struct {
	Target  string `json:"target"`
	Running bool   `json:"running"`
	OK      bool   `json:"ok"`
	Msg     string `json:"msg,omitempty"`
	Error   string `json:"error,omitempty"`
}

type laneLinkRequest struct {
	ID          int64     `json:"id"`
	Transport   string    `json:"transport"`
	AdapterAddr string    `json:"adapter_addr"`
	// TCPDial: "" = Geraet verbindet sich selbst (TCPMODE=CLIENT), sonst
	// IP:Port des Messrahmens (SERVER); nil = unveraendert
	TCPDial *string   `json:"tcp_dial,omitempty"`
	At      time.Time `json:"at"`
}

func (q *laneLinkRequest) dialMatches(rep *LaneLinkReport) bool {
	return q.TCPDial == nil || *q.TCPDial == rep.TCPDial
}

// linkResultOKShow: so lange zeigt die Stand-Tabelle "✓ übernommen".
const linkResultOKShow = 8 * time.Second

type laneLinkResult struct {
	OK  bool      `json:"ok"`
	Msg string    `json:"msg"`
	At  time.Time `json:"at"`
}

type laneLinks struct {
	mu   sync.Mutex
	req  map[int]*laneLinkRequest
	res  map[int]laneLinkResult
	last int64
}

var linkTransports = map[string]bool{"serial": true, "tcp": true, "both": true, "adapter": true, "tcp+adapter": true}

func validateLaneLink(transport, addr string) error {
	if !linkTransports[transport] {
		return errBadRequest(fmt.Sprintf("Transport muss serial, tcp, both, adapter oder tcp+adapter sein, nicht %q", transport))
	}
	if transport == "adapter" || transport == "tcp+adapter" || addr != "" {
		if !validHostPort(addr) {
			return errBadRequest(fmt.Sprintf("Adapter-Adresse muss IP:Port sein (z.B. 192.168.9.71:1000), nicht %q", addr))
		}
	}
	return nil
}

func validHostPort(addr string) bool {
	host, port, err := net.SplitHostPort(addr)
	p, perr := strconv.Atoi(port)
	return err == nil && host != "" && perr == nil && p >= 1 && p <= 65535
}

// validateLaneDial: Adresse des Messrahmens im WLAN-Server-Modus.
func validateLaneDial(transport, dial string) error {
	if dial == "" {
		return nil
	}
	if transport != "tcp" && transport != "both" && transport != "tcp+adapter" {
		return errBadRequest("Die Adresse des Messrahmens (WLAN-Server-Modus) gilt nur mit WLAN")
	}
	if !validHostPort(dial) {
		return errBadRequest(fmt.Sprintf("Adresse des Messrahmens muss IP:Port sein (z.B. 192.168.9.26:1000), nicht %q", dial))
	}
	return nil
}

// linkOnLiveState: beim Live-Status aufgerufen; liefert ggf. den offenen
// Auftrag fuer die Antwort an den Stand-PC.
func (a *APIServer) linkOnLiveState(no int, rep *LaneLinkReport) *laneLinkRequest {
	if rep == nil {
		return nil
	}
	l := &a.links
	l.mu.Lock()
	defer l.mu.Unlock()
	req := l.req[no]
	if req == nil {
		return nil
	}
	now := time.Now()
	switch {
	case rep.Switch != nil && rep.Switch.Running:
		return nil // Umschaltung laeuft (mit Neustarts) - Auftrag erst danach abschliessen
	case rep.Transport == req.Transport && rep.AdapterAddr == req.AdapterAddr && req.dialMatches(rep):
		l.res[no] = laneLinkResult{OK: true, Msg: "übernommen", At: now}
		delete(l.req, no)
		return nil
	case rep.ErrorID == req.ID:
		l.res[no] = laneLinkResult{Msg: rep.Error, At: now}
		delete(l.req, no)
		return nil
	case !rep.Editable:
		l.res[no] = laneLinkResult{Msg: "am Stand-PC nicht änderbar: " + rep.Reason, At: now}
		delete(l.req, no)
		return nil
	}
	return req
}

func (a *APIServer) linkInit() {
	a.links.req = map[int]*laneLinkRequest{}
	a.links.res = map[int]laneLinkResult{}
}

// GET /api/lane-links (Admin): je Stand gemeldete Anbindung, offener Auftrag, letztes Ergebnis.
func (a *APIServer) listLaneLinks(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	lanes, err := a.store.ListLanes(r.Context())
	if err != nil {
		return nil, err
	}
	type row struct {
		LaneNo   int              `json:"lane_no"`
		Name     string           `json:"name,omitempty"`
		Online   bool             `json:"online"`
		LastSeen int64            `json:"last_seen,omitempty"`
		Report   *LaneLinkReport  `json:"report,omitempty"`
		Request  *laneLinkRequest `json:"request,omitempty"`
		Result   *laneLinkResult  `json:"result,omitempty"`
		Auth     *standpcAuthLane `json:"auth,omitempty"` // Signatur (standpc_auth.go)
	}
	out := []row{}
	a.links.mu.Lock()
	defer a.links.mu.Unlock()
	for _, ln := range lanes {
		if ln.Virtual {
			continue
		}
		rw := row{LaneNo: ln.LaneNo, Name: ln.Name}
		if v, ok := a.liveStates.Load(ln.LaneNo); ok {
			st := v.(LaneLiveState)
			rw.Report = st.Link
			rw.LastSeen = st.LastSeenAt.Unix()
			rw.Online = time.Since(st.LastSeenAt) < 10*time.Second
		}
		if q := a.links.req[ln.LaneNo]; q != nil {
			c := *q
			rw.Request = &c
		}
		// Erfolg nur kurz anzeigen, Fehler bleiben bis zum naechsten Auftrag stehen
		if s, ok := a.links.res[ln.LaneNo]; ok && (!s.OK || time.Since(s.At) < linkResultOKShow) {
			c := s
			rw.Result = &c
		}
		rw.Auth = a.standpcAuthOf(ln.LaneNo)
		out = append(out, rw)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LaneNo < out[j].LaneNo })
	return out, nil
}

// PUT /api/lane-links/{no} (Admin) {transport, adapter_addr}: Auftrag anlegen.
func (a *APIServer) putLaneLink(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungueltige Standnummer")
	}
	body, err := decodeBody[struct {
		Transport   string  `json:"transport"`
		AdapterAddr string  `json:"adapter_addr"`
		TCPDial     *string `json:"tcp_dial"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungueltiger Body")
	}
	t, addr := strings.TrimSpace(body.Transport), strings.TrimSpace(body.AdapterAddr)
	if err := validateLaneLink(t, addr); err != nil {
		return nil, err
	}
	var dial *string
	if body.TCPDial != nil {
		d := strings.TrimSpace(*body.TCPDial)
		if t != "tcp" && t != "both" && t != "tcp+adapter" {
			d = ""
		}
		if err := validateLaneDial(t, d); err != nil {
			return nil, err
		}
		dial = &d
	}
	if v, ok := a.liveStates.Load(no); ok {
		if rep := v.(LaneLiveState).Link; rep != nil {
			if !rep.Editable {
				return nil, errBadRequest("Stand " + strconv.Itoa(no) + ": am Stand-PC nicht änderbar – " + rep.Reason)
			}
			if rep.Transport == t && rep.AdapterAddr == addr && (dial == nil || *dial == rep.TCPDial) {
				return nil, errBadRequest("Stand " + strconv.Itoa(no) + " ist bereits so eingestellt")
			}
		}
	}
	a.links.mu.Lock()
	id := time.Now().UnixMilli()
	if id <= a.links.last {
		id = a.links.last + 1
	}
	a.links.last = id
	a.links.req[no] = &laneLinkRequest{ID: id, Transport: t, AdapterAddr: addr, TCPDial: dial, At: time.Now()}
	delete(a.links.res, no)
	a.links.mu.Unlock()
	return map[string]any{"ok": true, "id": id}, nil
}

// DELETE /api/lane-links/{no} (Admin): offenen Auftrag verwerfen.
func (a *APIServer) deleteLaneLink(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	no, err := strconv.Atoi(r.PathValue("no"))
	if err != nil {
		return nil, errBadRequest("ungueltige Standnummer")
	}
	a.links.mu.Lock()
	delete(a.links.req, no)
	a.links.mu.Unlock()
	return map[string]any{"ok": true}, nil
}
