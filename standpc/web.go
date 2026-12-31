// ============================================================================
// web.go – Schuetzenanzeige im Browser
//
// Bewusste Designentscheidung: Server-Sent Events (SSE) statt WebSocket.
//   - Datenfluss ist rein unidirektional (Server -> Browser)
//   - SSE ist Standard-HTTP: keine Zusatzbibliothek, kein Upgrade-Handshake
//   - Browser reconnectet automatisch (EventSource)
//
// Endpunkte:
//
//	GET /          eingebettete Anzeige-Seite (HTML/JS, kein Build noetig)
//	GET /events    SSE-Stream: named events "shot" und "status"
//	GET /shots     bisherige Schuesse der Sitzung (JSON-Array, fuer Reload)
//	GET /status    aktueller Modus + Disziplin (JSON)
//	POST /mode     Modus umschalten {"mode":"wertung"|"probe"}
//
// ============================================================================
package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed web/index.html
var indexHTML []byte

// sseMsg kapselt ein benanntes SSE-Event.
type sseMsg struct {
	event string
	data  []byte
}

type WebServer struct {
	cfg           *Config
	sessions      *SessionManager           // gesetzt nach Konstruktion
	disciplines   []DisciplineDef           // unveraenderlich nach Start
	targets       map[string]TargetGeometry // unveraenderlich nach Start
	targetsOnce   sync.Once                 // targets_resp.go: GET /targets einmal vorbereitet
	targetsResp   staticJSON
	announceURL   string         // eigene HTTP-URL fuer Server-Discovery
	devShotCh     chan<- RawShot // gesetzt in main(), fuer POST /dev/shot (Entwicklermodus)
	devSeq        int32          // fortlaufende Seq-Nummer fuer Klick-Schuesse (atomic)
	synthMu       sync.Mutex     // testshoot.go: Warten auf den naechsten Testschuss
	synthWait     chan Shot
	paperMu       sync.Mutex   // maintenance_paper.go: ein Abgleich zur Zeit
	fontSizesFile string       // Zieldatei fuer Persistenz eines Pushs (offline-robust)
	serverPSK     []byte       // server_psk_hex: Aufrufe des Servers pruefen (standpc_sig.go)
	link          linkCfgState // Anbindung der Messplatine aendern (linkconfig.go)
	sw            switchState  // automatische Umschaltung des Uebertragungswegs (transport_switch.go)

	cmds              *CommandManager // Befehlsversand an den ESP32 (siehe devicelink.go)
	targetChange      targetChanger   // automatischer Leervorschub (targetchange.go)
	ota               otaRunner       // Firmware-Update per OTA (ota.go)
	deviceState       *DeviceState    // zuletzt bekannter status/config/confignet/cal (siehe devicestate.go)
	adminPasswordFile string          // Zieldatei fuer Persistenz des vom Server gepushten Passwort-Hash

	// Konfigurationssicherung (config_backup.go): zuletzt erfolgreich an den
	// Server gemeldeter Stand (mac + Einstellungen), zur lokalen Entprellung.
	configBackupMu   sync.Mutex
	lastConfigBackup []byte

	mu                sync.Mutex
	clients           map[chan sseMsg]struct{}
	history           []*Shot // Sitzungsverlauf fuer neu verbundene Clients (UNVERAENDERTE Werte, siehe maskShot)
	historyGen        int     // wird bei ResetHistory inkrementiert
	decimalScoring    bool    // gecacht aus letztem BroadcastStatus; unter mu
	anzeige           string  // gecacht aus letztem BroadcastStatus; unter mu - siehe maskShot
	fontSizes         FontSizes
	adminPasswordHash string               // bcrypt-Hash, leer = Admin-GUI noch nie vom Server initialisiert
	adminSessions     map[string]time.Time // Cookie-Wert -> Ablaufzeit (siehe admin.go)
	spielInfo         []byte               // letzter Spielstand vom Server (spiel.go), JSON oder "null"
	trainingInfo      []byte               // Trainingswettkampf an diesem Stand (training.go), JSON oder "null"
}

func NewWebServer(cfg *Config, disciplines []DisciplineDef, targets map[string]TargetGeometry,
	fontSizes FontSizes, fontSizesFile string,
	cmds *CommandManager, deviceState *DeviceState, adminPasswordHash string, adminPasswordFile string) *WebServer {
	ws := &WebServer{
		cfg:               cfg,
		disciplines:       disciplines,
		targets:           targets,
		clients:           make(map[chan sseMsg]struct{}),
		fontSizes:         fontSizes,
		fontSizesFile:     fontSizesFile,
		cmds:              cmds,
		deviceState:       deviceState,
		adminPasswordHash: adminPasswordHash,
		adminPasswordFile: adminPasswordFile,
		adminSessions:     make(map[string]time.Time),
	}
	ws.announceURL = resolveAnnounceURL(cfg)
	if ws.announceURL != "" {
		log.Printf("Discovery: meldet sich als %s", ws.announceURL)
	}
	return ws
}

// resolveAnnounceURL ermittelt die eigene HTTP-URL für die Server-Discovery.
// Priorität: 1. announce_url aus Config  2. Auto-Detect via UDP-Route zum Server
func resolveAnnounceURL(cfg *Config) string {
	if cfg.AnnounceURL != "" {
		return cfg.AnnounceURL
	}
	if cfg.ServerURL == "" || cfg.HTTPListen == "" {
		return ""
	}
	// Port aus HTTPListen extrahieren (z.B. ":8080" oder "0.0.0.0:8080")
	_, port, err := net.SplitHostPort(cfg.HTTPListen)
	if err != nil || port == "" {
		return ""
	}
	// Eigene IP anhand der Route zum Server bestimmen
	u, err := url.Parse(cfg.ServerURL)
	if err != nil {
		return ""
	}
	serverHost := u.Hostname()
	serverPort := u.Port()
	if serverPort == "" {
		serverPort = "80"
	}
	// UDP-Verbindung (sendet keine Pakete) zeigt die ausgehende lokale IP
	conn, err := net.DialTimeout("udp4", net.JoinHostPort(serverHost, serverPort), 2*time.Second)
	if err != nil {
		return ""
	}
	defer conn.Close()
	localIP := conn.LocalAddr().(*net.UDPAddr).IP.String()
	return "http://" + net.JoinHostPort(localIP, port)
}

func (ws *WebServer) Run(ctx context.Context) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", ws.handleIndex)
	mux.HandleFunc("GET /events", ws.handleSSE)
	mux.HandleFunc("GET /spiel-brett", ws.handleSpielBrett)
	mux.HandleFunc("GET /spiel-brett.json", ws.handleSpielBrettJSON)
	mux.HandleFunc("GET /spiel.js", ws.handleSpielJS)
	mux.HandleFunc("GET /training-brett", ws.handleTrainingBrett)
	mux.HandleFunc("GET /training.js", ws.handleTrainingJS)
	mux.HandleFunc("GET /training.json", ws.handleTrainingJSON)
	mux.HandleFunc("GET /shots", ws.handleShots)
	mux.HandleFunc("GET /status", ws.handleStatus)
	mux.HandleFunc("GET /device", ws.handleDevice) // Firmware-Abgleich der Update-Kachel (server/update.go)
	mux.HandleFunc("POST /mode", ws.lockable(ws.handleSetMode))
	mux.HandleFunc("POST /series/start", ws.lockable(ws.handleStartSeries))
	mux.HandleFunc("POST /dev/shot", ws.handleDevShot)
	mux.HandleFunc("POST /dev/testshoot", ws.handleDevTestShoot)
	mux.HandleFunc("GET /disciplines", ws.handleDisciplines)
	mux.HandleFunc("POST /discipline", ws.lockable(ws.handleSetDiscipline))
	mux.HandleFunc("GET /targets", ws.handleTargets)
	mux.HandleFunc("GET /display", ws.handleDisplay)
	mux.HandleFunc("GET /preisschiessen", ws.handlePreisschiessen)
	mux.HandleFunc("POST /preisschiessen/scheibe", ws.lockable(ws.handleChoosePreisschiessenScheibe))
	mux.HandleFunc("POST /preisschiessen/buchen", ws.lockable(ws.handleBuchenPreisschiessen))
	mux.HandleFunc("POST /preisschiessen/freigeben", ws.lockable(ws.handleFreeLanePreisschiessen))
	mux.HandleFunc("POST /preisschiessen/scheibe-abschliessen", ws.lockable(ws.handleScheibeAbschliessenPreisschiessen))
	mux.HandleFunc("GET /preisschiessen/teilnehmer-suche", ws.handleSearchTeilnehmerPreisschiessen)
	mux.HandleFunc("POST /preisschiessen/teilnehmer", ws.lockable(ws.handleSelectTeilnehmerPreisschiessen))
	mux.HandleFunc("POST /preisschiessen/verlassen", ws.lockable(ws.handleLeaveSelfServicePreisschiessen))
	mux.HandleFunc("GET /wettkampf-sb", ws.handleWKSelfService)
	mux.HandleFunc("GET /wettkampf-sb/starter", ws.handleWKSelfServiceStarter)
	mux.HandleFunc("POST /wettkampf-sb/starter", ws.lockable(ws.handleWKSelfServiceStarter))
	mux.HandleFunc("POST /freigeben", ws.lockable(ws.handleReleaseLane))
	mux.HandleFunc("GET /ergebnis", ws.lockable(ws.handleErgebnisAusgabe))
	mux.HandleFunc("POST /ergebnis/mail", ws.lockable(ws.handleErgebnisAusgabe))
	mux.HandleFunc("POST /ergebnis/print", ws.lockable(ws.handleErgebnisAusgabe))
	mux.HandleFunc("GET /ergebnis/qr.svg", ws.lockable(ws.handleErgebnisAusgabe))
	mux.HandleFunc("GET /api/local-sessions", ws.fromServer(ws.handleLocalSessions))
	mux.HandleFunc("GET /api/local-sessions/{id}/shots", ws.fromServer(ws.handleLocalSessionShots))
	mux.HandleFunc("PUT /api/disciplines/config", ws.fromServer(ws.handlePutDisciplinesConfig))
	mux.HandleFunc("GET /font-sizes", ws.handleFontSizes)
	mux.HandleFunc("PUT /api/font-sizes", ws.fromServer(ws.handlePutFontSizes))
	mux.HandleFunc("PUT /api/admin-password-hash", ws.fromServer(ws.handlePutAdminPasswordHash))
	mux.HandleFunc("GET /api/device-config", ws.fromServer(ws.handleDeviceConfigSnapshot))
	mux.HandleFunc("POST /api/geraetetest", ws.fromServer(ws.handleGeraetetestStart))
	mux.HandleFunc("GET /api/geraetetest", ws.fromServer(ws.handleGeraetetestGet))
	mux.HandleFunc("POST /api/geraetetest/stop", ws.fromServer(ws.handleGeraetetestStop))
	mux.HandleFunc("POST /api/testshoot", ws.fromServer(ws.serveTestShoot))
	ws.registerAdminRoutes(mux)

	srv := &http.Server{Addr: ws.cfg.HTTPListen, Handler: withPanicGuard(mux)}
	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()

	// Heartbeat: alle 3 s den Live-Zustand an den Server senden,
	// auch wenn kein Schuss faellt und kein Modus gewechselt wird.
	if ws.cfg.ServerURL != "" {
		go func() {
			ticker := time.NewTicker(3 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					// CurrentMode ausserhalb ws.mu lesen (vermeidet Lock-Inversion).
					mode := ""
					if ws.sessions != nil {
						mode = ws.sessions.CurrentMode()
					}
					ws.mu.Lock()
					ws.pushLiveState(mode)
					ws.mu.Unlock()
				}
			}
		}()
	}

	log.Printf("Anzeige: http://localhost%s", ws.cfg.HTTPListen)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		log.Printf("Webserver: %v", err)
	}
}

// broadcast sendet ein benanntes SSE-Event an alle verbundenen Browser.
func (ws *WebServer) broadcast(event string, data []byte) {
	msg := sseMsg{event: event, data: data}
	for ch := range ws.clients {
		select {
		case ch <- msg:
		default:
		}
	}
}

// maskShot blendet Ring/Zehntel/Teiler (und bei "verdeckt" zusaetzlich die
// Trefferposition, also das grafische Trefferbild) in der fuer den Browser
// bestimmten KOPIE eines Schusses aus - je nach Anzeige-Modus der aktuellen
// Disziplin (disciplines.anzeige, siehe server/store.go ActiveSessionForLane).
// Persistierung (DB-Speicherung in db.go, lokales Schussprotokoll in
// shotlog.go) und die serverseitige Summenbildung (pushLiveState, ws.history)
// bleiben bewusst unberuehrt - sie arbeiten weiterhin mit dem unveraenderten
// Original; nur diese Browser-Kopie wird redigiert.
func maskShot(s Shot, anzeige string) Shot {
	if anzeige != "teilverdeckt" && anzeige != "verdeckt" {
		return s
	}
	s.Ring = 0
	s.Decimal = 0
	s.CenterDistance = 0
	s.InnerTen = false
	s.GlueckZiel = ""
	if anzeige == "verdeckt" {
		s.XMM, s.YMM = 0, 0
	}
	return s
}

// Broadcast sendet einen Schuss an alle verbundenen Browser.
// gen muss vor dem letzten ResetHistory-Aufruf abgefragt worden sein;
// stimmt es nicht ueberein, wird der Schuss nicht in die History aufgenommen
// (verhindert dass der Probe-Ausloeser eines Auto-Switch in die Wertungs-History gelangt).
func (ws *WebServer) Broadcast(shot *Shot, gen int) {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	display := maskShot(*shot, ws.anzeige)
	data, err := json.Marshal(&display)
	if err != nil {
		return
	}
	if !shot.Rejected && ws.historyGen == gen {
		ws.history = append(ws.history, shot)
	}
	ws.broadcast("shot", data)
	ws.pushLiveState(shot.Mode)
}

// BroadcastStatus sendet eine Statusaenderung (Modus/Disziplin) an alle Clients.
func (ws *WebServer) BroadcastStatus(si StatusInfo) {
	data, err := json.Marshal(si)
	if err != nil {
		return
	}
	ws.mu.Lock()
	defer ws.mu.Unlock()
	// Zehntelwertung/Anzeige-Modus cachen, damit pushLiveState/Broadcast
	// keinen SessionManager-Lock brauchen.
	if si.Discipline != nil {
		ws.decimalScoring = si.Discipline.DecimalScoring
		ws.anzeige = si.Discipline.Anzeige
	} else {
		ws.decimalScoring = false
		ws.anzeige = ""
	}
	ws.broadcast("status", data)
	ws.pushLiveState(si.Mode)
}

// BroadcastPreisschiessen sendet den Preisschiessen-Zustand des Stands
// (welcher Teilnehmer wartet/schiesst, was er waehlen/buchen kann) an alle
// verbundenen Browser. info==nil bedeutet: kein Preisschiessen an diesem
// Stand - wird als SSE-Event mit JSON "null" gesendet.
func (ws *WebServer) BroadcastPreisschiessen(info *PSLaneInfoLocal) {
	data, err := json.Marshal(info)
	if err != nil {
		return
	}
	ws.broadcast("preisschiessen", data)
}

// pushLiveState schickt den aktuellen Zustand an den zentralen Server.
// Muss unter ws.mu aufgerufen werden. Startet HTTP-Aufruf als Goroutine.
func (ws *WebServer) pushLiveState(mode string) {
	if ws.cfg.ServerURL == "" {
		return
	}
	// Zehntelwertung nur senden wenn die aktuelle Disziplin sie verwendet.
	// ws.decimalScoring wird in BroadcastStatus gesetzt (unter ws.mu) –
	// kein externer Lock noetig, da pushLiveState immer unter ws.mu laeuft.
	var rings int
	var decimal float64
	var wertungCount int
	for _, s := range ws.history {
		if s.Mode == ModeWertung && !s.Overcount && !s.Rejected {
			wertungCount++
			rings += s.Ring
			if ws.decimalScoring {
				decimal += s.Decimal
			}
		}
	}
	type payload struct {
		Mode         string      `json:"mode"`
		WertungCount int         `json:"wertung_count"`
		TotalRings   int         `json:"total_rings"`
		TotalDecimal float64     `json:"total_decimal"`
		StandPCURL   string      `json:"standpc_url,omitempty"`
		Link         *LinkReport `json:"link,omitempty"`
	}
	p := payload{mode, wertungCount, rings, decimal, ws.announceURL, nil}
	url := fmt.Sprintf("%s/api/lanes/%d/livestate",
		ws.cfg.ServerURL, ws.cfg.LaneNo)
	go func() {
		// Anbindung (linkconfig.go) ausserhalb von ws.mu ermitteln
		rep := ws.linkReport()
		p.Link = &rep
		data, _ := json.Marshal(p)
		client := &http.Client{Timeout: 2 * time.Second}
		req, err := http.NewRequest(http.MethodPut, url, bytes.NewReader(data))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		var out struct {
			LinkRequest *LinkRequest `json:"link_request"`
		}
		if resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(&out) == nil && out.LinkRequest != nil {
			ws.handleServerLinkRequest(out.LinkRequest)
		}
	}()
}

func (ws *WebServer) handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(indexHTML)
}

func (ws *WebServer) handleShots(w http.ResponseWriter, r *http.Request) {
	ws.mu.Lock()
	display := make([]Shot, len(ws.history))
	for i, s := range ws.history {
		display[i] = maskShot(*s, ws.anzeige)
	}
	data, _ := json.Marshal(display)
	ws.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.Write(data)
}

// sseKeepAlive: Abstand der ping-Events; der Browser-Watchdog
// (web/index.html) gilt nach 3 verpassten pings (45 s) als getrennt.
const (
	sseKeepAlive    = 15 * time.Second
	sseWriteTimeout = 10 * time.Second
)

func (ws *WebServer) handleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "SSE nicht unterstuetzt", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan sseMsg, 16)
	ws.mu.Lock()
	ws.clients[ch] = struct{}{}
	ws.mu.Unlock()
	defer func() {
		ws.mu.Lock()
		delete(ws.clients, ch)
		ws.mu.Unlock()
	}()

	// Initialen Status sofort senden, damit der Browser nach (Re-)Connect den
	// aktuellen Modus kennt, ohne auf das naechste Event warten zu muessen.
	if ws.sessions != nil {
		if data, err := json.Marshal(ws.sessions.Status()); err == nil {
			fmt.Fprintf(w, "event: status\ndata: %s\n\n", data)
			flusher.Flush()
		}
	}
	ws.mu.Lock()
	spiel := ws.spielInfo
	ws.mu.Unlock()
	if len(spiel) > 0 {
		fmt.Fprintf(w, "event: spiel\ndata: %s\n\n", spiel)
		flusher.Flush()
	}
	ws.mu.Lock()
	training := ws.trainingInfo
	ws.mu.Unlock()
	if len(training) > 0 {
		fmt.Fprintf(w, "event: training\ndata: %s\n\n", training)
		flusher.Flush()
	}

	// Keepalive als sichtbares "ping"-Event (nicht nur als SSE-Kommentar):
	// Kommentare sieht das JavaScript im Browser nicht, das ping-Event
	// dagegen schon - die Anzeige (web/index.html) erkennt daran eine
	// "haengende" Verbindung (Tablet im Standby, WLAN-Wechsel, halb-offene
	// TCP-Verbindung), die der Browser selbst nie als Fehler meldet, und
	// baut sie neu auf. Die Standanzeige-App ignoriert unbekannte Events.
	keepAlive := time.NewTicker(sseKeepAlive)
	defer keepAlive.Stop()

	// Schreib-Timeout je Event: bei einem Client, der nichts mehr abnimmt,
	// wuerde Write sonst unbegrenzt blockieren, sobald der Socket-Puffer
	// voll ist - die Verbindung bliebe als Leiche in ws.clients haengen.
	rc := http.NewResponseController(w)
	send := func(event string, data []byte) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(sseWriteTimeout))
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data); err != nil {
			return false
		}
		return rc.Flush() == nil
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case t := <-keepAlive.C:
			if !send("ping", []byte(strconv.FormatInt(t.Unix(), 10))) {
				return
			}
		case msg := <-ch:
			if !send(msg.event, msg.data) {
				return
			}
		}
	}
}

func (ws *WebServer) handleStatus(w http.ResponseWriter, r *http.Request) {
	if ws.sessions == nil {
		http.Error(w, "nicht bereit", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(ws.sessions.Status())
}

// handleDevShot loest einen synthetischen Schuss an einer per Mausklick
// gewaehlten Scheibenposition aus - nur wenn der globale Entwicklermodus
// aktiv ist (server-seitig durchgesetzt, unabhaengig vom Browser-Zustand).
// Der Schuss laeuft ab hier durch exakt dieselbe Pipeline wie ein echter
// Hardware-Schuss (Scoring, Probe/Wertung-Zaehlung, DB, Broadcast) - siehe
// die Verarbeitungsschleife in main().
func (ws *WebServer) handleDevShot(w http.ResponseWriter, r *http.Request) {
	if ws.sessions == nil || !ws.sessions.DevMode() {
		http.Error(w, "Entwicklermodus nicht aktiv", http.StatusForbidden)
		return
	}
	if ws.devShotCh == nil {
		http.Error(w, "nicht verfuegbar", http.StatusServiceUnavailable)
		return
	}
	var body struct {
		XMM float64 `json:"x_mm"`
		YMM float64 `json:"y_mm"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "ungueltige Anfrage", http.StatusBadRequest)
		return
	}
	// Gegen Missbrauch (gute Ergebnisse "anklicken"): der Testschuss landet
	// nicht am Klickpunkt, sondern zufaellig bis zu devShotMaxRings Ringbreiten
	// daneben, in beliebiger Richtung.
	x, y := devShotScatter(body.XMM, body.YMM, ws.currentRingWidthMm(), rand.Float64(), rand.Float64())
	seq := int(atomic.AddInt32(&ws.devSeq, 1))
	ws.devShotCh <- RawShot{
		Type:      "shot",
		Seq:       seq,
		XUm:       int64(math.Round(x * 1000)),
		YUm:       int64(math.Round(y * 1000)),
		PosValid:  1,
		Hits:      4,
		Clean:     1,
		Synthetic: 1,
	}
	w.WriteHeader(http.StatusOK)
}

// devShotMaxRings: groesste Abweichung des Testschusses vom Klickpunkt in
// Ringbreiten der aktuellen Scheibe.
const devShotMaxRings = 3.0

// devShotScatter verschiebt den Klickpunkt um bis zu devShotMaxRings
// Ringbreiten in eine zufaellige Richtung. u1/u2 sind gleichverteilt in
// [0,1). Die Abweichung ist gleichmaessig ueber die Kreisflaeche verteilt -
// kleine Abweichungen sind also selten, ein gezielter Zehner gelingt kaum.
func devShotScatter(xMm, yMm, ringWidthMm, u1, u2 float64) (float64, float64) {
	r := devShotMaxRings * ringWidthMm * math.Sqrt(u1)
	a := 2 * math.Pi * u2
	return xMm + r*math.Cos(a), yMm + r*math.Sin(a)
}

// currentRingWidthMm: Ringbreite der Scheibe der aktuellen Disziplin (LG
// 2,5 mm, LP 8 mm), 2,5 mm wenn unbekannt.
func (ws *WebServer) currentRingWidthMm() float64 {
	if ws.sessions != nil {
		if def := ws.sessions.CurrentDiscipline(); def != nil {
			if tg, ok := ws.targets[strconv.Itoa(def.TargetNo)]; ok {
				if w := ringWidthMm(tg); w > 0 {
					return w
				}
			}
		}
	}
	return 2.5
}

// ringWidthMm: Ringbreite aus den Ringdurchmessern (Ring 9 bis 1, der
// Zehner ist bei manchen Scheiben anders), 0 wenn nicht bestimmbar.
func ringWidthMm(tg TargetGeometry) float64 {
	d := map[int]float64{}
	for _, r := range tg.Rings {
		d[r.V] = r.D
	}
	if d[9] > 0 && d[1] > d[9] {
		return (d[1] - d[9]) / 2 / 8
	}
	return 0
}

func (ws *WebServer) handleSetMode(w http.ResponseWriter, r *http.Request) {
	if ws.sessions == nil {
		http.Error(w, "nicht bereit", http.StatusServiceUnavailable)
		return
	}
	var body struct {
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "ungueltige Anfrage", http.StatusBadRequest)
		return
	}
	if body.Mode != ModeProbe && body.Mode != ModeWertung {
		http.Error(w, "mode muss 'probe' oder 'wertung' sein", http.StatusBadRequest)
		return
	}
	if ok, reason := ws.sessions.SetMode(body.Mode); !ok {
		http.Error(w, "Umschalten nicht moeglich: "+reason, http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(ws.sessions.Status())
}

// handleStartSeries: "Serie starten" durch den Schuetzen (series.go).
func (ws *WebServer) handleStartSeries(w http.ResponseWriter, r *http.Request) {
	if ws.sessions == nil {
		http.Error(w, "nicht bereit", http.StatusServiceUnavailable)
		return
	}
	if ok, reason := ws.sessions.StartSeries(); !ok {
		http.Error(w, reason, http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(ws.sessions.Status())
}

// RestoreHistory setzt den Sitzungsverlauf nach einem Neustart wieder ein.
// Muss OHNE ws.mu aufgerufen werden.
func (ws *WebServer) RestoreHistory(shots []*Shot) {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	ws.history = shots
	ws.historyGen++ // neuer gen-Wert, damit kein "alter" Broadcast die History überschreibt
}

// ResetHistory leert den Sitzungsverlauf (Sessionwechsel oder Moduswechsel).
// Inkrementiert historyGen damit nachfolgende Broadcast-Aufrufe den Schuss
// der den Reset ausgeloest hat nicht mehr in die neue History schreiben.
func (ws *WebServer) ResetHistory() {
	ws.mu.Lock()
	ws.history = nil
	ws.historyGen++
	ws.mu.Unlock()
}

// HistoryGen liefert die aktuelle History-Generation (vor dem naechsten ResetHistory-Aufruf).
func (ws *WebServer) HistoryGen() int {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	return ws.historyGen
}

func (ws *WebServer) handleDisciplines(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(ws.disciplines)
}

func (ws *WebServer) handleTargets(w http.ResponseWriter, r *http.Request) {
	ws.targetsOnce.Do(func() { ws.targetsResp = buildTargetsResponse(ws.targets) })
	serveStaticJSON(w, r, ws.targetsResp)
}

func (ws *WebServer) handleDisplay(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(ws.cfg.ShotDisplay)
}

func (ws *WebServer) handleSetDiscipline(w http.ResponseWriter, r *http.Request) {
	if ws.sessions == nil {
		http.Error(w, "nicht bereit", http.StatusServiceUnavailable)
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "ungueltige Anfrage", http.StatusBadRequest)
		return
	}
	def := ws.sessions.LookupDiscipline(body.Name)
	if def == nil {
		http.Error(w, "Disziplin nicht gefunden", http.StatusNotFound)
		return
	}
	ws.sessions.SetDiscipline(def)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(ws.sessions.Status())
}

func (ws *WebServer) handlePreisschiessen(w http.ResponseWriter, r *http.Request) {
	if ws.sessions == nil {
		http.Error(w, "nicht bereit", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(ws.sessions.PSInfo())
}

// forwardPreisschiessen reicht eine Preisschiessen-Aktion des Schuetzen
// (Scheibe waehlen / buchen) unveraendert an den zentralen Server weiter -
// dort liegen alle Daten (Guthaben, Kaeufe, Sessions), der Stand-PC ist nur
// die Anzeige/Eingabe davor. Bei Erfolg wird sofort nachgepollt, damit die
// Anzeige nicht auf den naechsten 3s-Tick warten muss.
func (ws *WebServer) forwardPreisschiessen(w http.ResponseWriter, r *http.Request, subpath string) {
	if ws.cfg.ServerURL == "" {
		http.Error(w, "kein server_url konfiguriert", http.StatusServiceUnavailable)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "ungueltige Anfrage", http.StatusBadRequest)
		return
	}
	url := fmt.Sprintf("%s/api/lanes/%d/preisschiessen/%s", ws.cfg.ServerURL, ws.cfg.LaneNo, subpath)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, "Server nicht erreichbar: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	// PollNow() MUSS abgeschlossen sein, BEVOR die Antwort an den Browser geht:
	// sonst kann (z.B. bei "Scheibe waehlen") ein Schuss eintreffen, waehrend
	// dieser Stand-PC-Prozess lokal noch die alte Session/Scheibe/Anzeige kennt
	// (der Browser hat "Erfolg" gesehen und das Menue geschlossen, glaubt also
	// schon an die neue Scheibe) - PreisschiessenAwaitingChoice() schuetzt zwar
	// die DB davor, aber Anzeige (Scheibenname/-farbe/-geometrie) waere in
	// diesem Fenster trotzdem noch veraltet.
	if resp.StatusCode == http.StatusOK && ws.sessions != nil {
		ws.sessions.PollNow()
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	w.Write(respBody)
}

func (ws *WebServer) handleChoosePreisschiessenScheibe(w http.ResponseWriter, r *http.Request) {
	ws.forwardPreisschiessen(w, r, "scheibe")
}

func (ws *WebServer) handleBuchenPreisschiessen(w http.ResponseWriter, r *http.Request) {
	ws.forwardPreisschiessen(w, r, "buchen")
}

func (ws *WebServer) handleFreeLanePreisschiessen(w http.ResponseWriter, r *http.Request) {
	ws.forwardPreisschiessen(w, r, "freigeben")
}

// handleReleaseLane beendet die AKTUELLE Session normal (Status "finished"),
// unabhaengig davon ob Preisschiessen aktiv ist. Bugfix: bisher gab es "Stand
// freigeben" am Stand-PC selbst nur innerhalb des Preisschiessen-Menues
// (handleFreeLanePreisschiessen/Store.FreeLane) - fuer eine normale, nicht
// ueber Preisschiessen laufende Session war das dort ein Nop (kein
// Preisschiessen-Teilnehmer vorhanden). Nutzt denselben Server-Endpunkt wie
// die Buero-Standsteuerung (server/web/lanes.html setStatus('finished')).
func (ws *WebServer) handleReleaseLane(w http.ResponseWriter, r *http.Request) {
	if ws.cfg.ServerURL == "" {
		http.Error(w, "kein server_url konfiguriert", http.StatusServiceUnavailable)
		return
	}
	sessionID := ws.sessions.CurrentSessionID()
	if sessionID == "" {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true}`))
		return
	}
	body, _ := json.Marshal(map[string]string{"status": "finished"})
	url := fmt.Sprintf("%s/api/sessions/%s/status", ws.cfg.ServerURL, sessionID)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, "Server nicht erreichbar: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusOK {
		ws.sessions.PollNow()
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	w.Write(respBody)
}

// handleErgebnisAusgabe reicht die Ergebnis-Ausgabe ("📤 Ergebnis": Info,
// Mail, Druck, QR-Code) an den Server weiter - /ergebnis/<x> ->
// /api/lanes/{no}/ergebnis-ausgabe/<x>. Der Server waehlt selbst die juengste
// Session dieses Stands mit Wertungsschuessen (auch nach "Stand freigeben").
func (ws *WebServer) handleErgebnisAusgabe(w http.ResponseWriter, r *http.Request) {
	if ws.cfg.ServerURL == "" {
		http.Error(w, "kein server_url konfiguriert", http.StatusServiceUnavailable)
		return
	}
	url := fmt.Sprintf("%s/api/lanes/%d/ergebnis-ausgabe%s", ws.cfg.ServerURL, ws.cfg.LaneNo,
		strings.TrimPrefix(r.URL.Path, "/ergebnis"))
	if r.URL.RawQuery != "" {
		url += "?" + r.URL.RawQuery
	}
	req, err := http.NewRequest(r.Method, url, r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	// Mailversand kann je nach Mailserver etwas dauern (Server-Timeout 60s)
	client := &http.Client{Timeout: 75 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, "Server nicht erreichbar: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
}

func (ws *WebServer) handleScheibeAbschliessenPreisschiessen(w http.ResponseWriter, r *http.Request) {
	ws.forwardPreisschiessen(w, r, "scheibe-abschliessen")
}

func (ws *WebServer) handleSelectTeilnehmerPreisschiessen(w http.ResponseWriter, r *http.Request) {
	ws.forwardPreisschiessen(w, r, "teilnehmer")
}

func (ws *WebServer) handleLeaveSelfServicePreisschiessen(w http.ResponseWriter, r *http.Request) {
	ws.forwardPreisschiessen(w, r, "verlassen")
}

// handleSearchTeilnehmerPreisschiessen: Teilnehmer-Selbstauswahl-Suche fuer
// einen fuer Selbstbedienung reservierten Stand - GET-Pendant zu
// forwardPreisschiessen (das nur POST mit Body kann), reicht stattdessen die
// Query-String durch.
func (ws *WebServer) handleSearchTeilnehmerPreisschiessen(w http.ResponseWriter, r *http.Request) {
	if ws.cfg.ServerURL == "" {
		http.Error(w, "kein server_url konfiguriert", http.StatusServiceUnavailable)
		return
	}
	url := fmt.Sprintf("%s/api/lanes/%d/preisschiessen/teilnehmer-suche?%s",
		ws.cfg.ServerURL, ws.cfg.LaneNo, r.URL.RawQuery)
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		http.Error(w, "Server nicht erreichbar: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	w.Write(respBody)
}

func (ws *WebServer) handleLocalSessions(w http.ResponseWriter, r *http.Request) {
	sessions, err := ListLocalSessions(ws.cfg.ShotLogDir, ws.cfg.LaneNo)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if sessions == nil {
		sessions = []LocalSession{}
	}
	json.NewEncoder(w).Encode(sessions)
}

func (ws *WebServer) handleLocalSessionShots(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	shots := LoadAllShotsForSession(ws.cfg.ShotLogDir, ws.cfg.LaneNo, id)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if shots == nil {
		shots = []*Shot{}
	}
	json.NewEncoder(w).Encode(shots)
}

func (ws *WebServer) handlePutDisciplinesConfig(w http.ResponseWriter, r *http.Request) {
	var cfg DisciplinesConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		http.Error(w, "ungültiger Body: "+err.Error(), http.StatusBadRequest)
		return
	}
	if len(cfg.Disciplines) == 0 {
		http.Error(w, "mindestens eine Disziplin erforderlich", http.StatusBadRequest)
		return
	}

	// Standalone: die eingebaute Grundauswahl (LG-40, LGA-30, LP-40, LPA-30)
	// bleibt immer verfuegbar - vom Server uebertragene Disziplinen kommen
	// hinzu bzw. ersetzen gleichnamige.
	if ws.cfg.Standalone {
		cfg.Disciplines = mergeBuiltinDisciplines(cfg.Disciplines)
	}

	// Datei schreiben (wenn konfiguriert)
	if ws.cfg.DisciplinesFile != "" {
		data, _ := json.MarshalIndent(cfg, "", "  ")
		if err := os.WriteFile(ws.cfg.DisciplinesFile, data, 0o644); err != nil {
			http.Error(w, "Datei schreiben: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}

	// Laufende Disziplinliste neu laden
	if ws.sessions != nil {
		ws.sessions.ReloadDisciplines(cfg.Disciplines)
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	json.NewEncoder(w).Encode(map[string]any{
		"written":  ws.cfg.DisciplinesFile != "",
		"reloaded": ws.sessions != nil,
		"count":    len(cfg.Disciplines),
		"default":  cfg.Default,
	})
}

func (ws *WebServer) handleFontSizes(w http.ResponseWriter, r *http.Request) {
	ws.mu.Lock()
	fs := ws.fontSizes
	ws.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(fs)
}

// handlePutFontSizes empfaengt einen Schriftgroessen-Push vom Server
// (Einstellungen), persistiert ihn lokal (font_sizes.json - bleibt auch nach
// einem Neustart ohne Serververbindung erhalten) und benachrichtigt bereits
// verbundene Browser sofort per SSE.
func (ws *WebServer) handlePutFontSizes(w http.ResponseWriter, r *http.Request) {
	var fs FontSizes
	if err := json.NewDecoder(r.Body).Decode(&fs); err != nil {
		http.Error(w, "ungueltiger Body: "+err.Error(), http.StatusBadRequest)
		return
	}

	if ws.fontSizesFile != "" {
		data, _ := json.MarshalIndent(fs, "", "  ")
		if err := os.WriteFile(ws.fontSizesFile, data, 0o644); err != nil {
			http.Error(w, "Datei schreiben: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}

	ws.mu.Lock()
	ws.fontSizes = fs
	ws.mu.Unlock()

	data, _ := json.Marshal(fs)
	ws.broadcast("fontsizes", data)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"written": ws.fontSizesFile != ""})
}

// handlePutAdminPasswordHash empfaengt einen Admin-Passwort-Hash-Push vom
// Server (Einstellungen) und persistiert ihn lokal (admin_password_hash.json
// - bleibt auch nach einem Neustart ohne Serververbindung erhalten, siehe
// Plan Phase C). Es wird ausschliesslich der bcrypt-Hash entgegengenommen,
// nie ein Klartext-Passwort.
func (ws *WebServer) handlePutAdminPasswordHash(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Hash string `json:"hash"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "ungueltiger Body: "+err.Error(), http.StatusBadRequest)
		return
	}
	if body.Hash == "" {
		http.Error(w, "hash darf nicht leer sein", http.StatusBadRequest)
		return
	}

	if ws.adminPasswordFile != "" {
		data, _ := json.MarshalIndent(AdminPasswordHash{Hash: body.Hash}, "", "  ")
		if err := os.WriteFile(ws.adminPasswordFile, data, 0o644); err != nil {
			http.Error(w, "Datei schreiben: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}

	ws.mu.Lock()
	ws.adminPasswordHash = body.Hash
	ws.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"written": ws.adminPasswordFile != ""})
}

// handleDevice: Kennung und Firmware des verbundenen Geraets (ohne Anmeldung,
// nur lesend) - fuer den Firmware-Abgleich der Update-Kachel am Server.
func (ws *WebServer) handleDevice(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"lane": ws.cfg.LaneNo, "transport": ws.cfg.Transport}
	if ws.deviceState != nil {
		snap := ws.deviceState.Snapshot()
		if snap.Status != nil {
			out["firmware"] = snap.Status.Version
			out["mac"] = snap.Status.MAC
			out["board"] = snap.Status.Board
		}
		if snap.Config != nil {
			out["mic_layout"] = snap.Config.MicLayout
		}
		if snap.Link != nil {
			out["connected"] = len(snap.Link.Paths) > 0
		}
		if snap.Confignet != nil && snap.Confignet.TransportActive != "" {
			out["transport_active"] = snap.Confignet.TransportActive
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}
