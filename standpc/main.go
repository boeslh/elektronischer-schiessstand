// ============================================================================
// Stand-PC Software – Elektronischer Schießstand
// main.go: Konfiguration laden, Komponenten verdrahten, Lebenszyklus
//
// Datenfluss:
//
//	ESP32 --USB-Serial--> serialReader --> Shot-Pipeline:
//	  1. TDOA-Solver  (tdoa.go)   Rohzeiten -> Position auf Blech
//	  2. Geometrie    (tdoa.go)   Blech -> Scheibenkoordinaten
//	  3. Wertung      (score.go)  x/y -> Ring, Zehntel, Teiler
//	  4. Schussprotokoll (shotlog.go)  lokales append-only Log  [IMMER]
//	  5. Datenbank    (db.go)     zentrale PostgreSQL          [optional]
//	  6. Live-Anzeige (web.go)    Browser via SSE
//
// Build:   go build -o standpc .
// Start:   ./standpc -config config.json
// ============================================================================
package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// ----------------------------------------------------------------------------
// Konfiguration (config.json)
// ----------------------------------------------------------------------------

type SensorPos struct {
	X float64 `json:"x_mm"`
	Y float64 `json:"y_mm"`
}

type Config struct {
	LaneNo int `json:"lane_no"`

	// Transport: "serial", "tcp", "both", "adapter" oder "tcp+adapter"
	//   serial:      ESP32 per USB-Kabel an diesem PC
	//   tcp:         ESP32 verbindet sich per WLAN/LAN zu diesem PC
	//   both:        serial + tcp parallel (z.B. Umruestphase)
	//   adapter:     Stand-PC verbindet sich zum Serial-to-Ethernet-Adapter
	//                (Firmware ab 4.23.0, TRANSPORTMODE=SERIAL), adapter.go
	//   tcp+adapter: WLAN und Adapter parallel (TRANSPORTMODE=HYBRID)
	Transport  string `json:"transport"`
	SerialPort string `json:"serial_port"` // z.B. "/dev/ttyUSB0"
	BaudRate   int    `json:"baud_rate"`   // 115200
	TCPListen  string `json:"tcp_listen"`  // z.B. ":9000"
	// TCPDial: Messrahmen im WLAN-Server-Modus (Firmware ab 4.30.0, SET
	// TCPMODE=SERVER), z.B. "192.168.9.26:1000" - der Stand-PC verbindet
	// sich dann selbst dorthin (zusaetzlich zum Listener tcp_listen, ueber
	// den ein Geraet im CLIENT-Modus weiterhin ankommt). Leer = nur
	// Listener wie bisher. Gilt fuer tcp, both und tcp+adapter.
	TCPDial string `json:"tcp_dial,omitempty"`
	// AdapterAddr: Serial-to-Ethernet-Adapter im TCP-Server-Modus, z.B.
	// "192.168.9.71:1000" (Transport adapter bzw. tcp+adapter)
	AdapterAddr string `json:"adapter_addr"`
	// AdapterAuth: Signatur auf dem Adapter-Weg (Firmware SET LINKAUTH,
	// Default an). false nur zusammen mit LINKAUTH=0 am Geraet.
	AdapterAuth *bool `json:"adapter_auth,omitempty"`

	// Anlagenweiter Pre-Shared Key (64 Hex-Zeichen = 32 Byte) fuer die
	// HMAC-Authentifizierung der TCP-Verbindung zum ESP32 (identisch zu
	// AUTH_PSK_DEFAULT_HEX/SET PSK= in der Firmware) - leer lassen, um das
	// Feature auszuschalten (Rueckwaertskompatibel, siehe standpc/devicelink.go).
	ESP32PSKHex string `json:"esp32_psk_hex"`

	// Anlagenweiter Schluessel (64 Hex-Zeichen) fuer die Kommunikation mit
	// dem Server = SCHIESSSTAND_STANDPC_PSK in /etc/schiessstand/server.env.
	// Damit signiert der Stand-PC seine Aufrufe an den Server und nimmt
	// Aufrufe des Servers (Admin-Passwort, Schriftgroessen, Disziplinen,
	// Import) nur signiert an (standpc_sig.go). Leer = unsigniert.
	ServerPSKHex string `json:"server_psk_hex"`

	// Kalibrierung: Positionen der Sensoren auf dem Blech (Blech-Koordinaten,
	// mm). Reihenfolge = Sensorindex im ESP32-Telegramm!
	Sensors []SensorPos `json:"sensors"`

	// Schallgeschwindigkeit IM BLECH (Körperschall, nicht Luft!).
	// Stahl: ~5000 m/s fuer Longitudinalwellen, effektiv (Biegewellen,
	// frequenzabhaengig) meist 2000-3200 m/s -> per Kalibrierung ermitteln.
	SoundSpeedMPS float64 `json:"sound_speed_mps"`

	// Geometrie schraeges Abprallblech -> senkrechte Papierscheibe
	PlateAngleDeg float64 `json:"plate_angle_deg"` // Neigung des Blechs
	PlateOffsetX  float64 `json:"plate_offset_x_mm"`
	PlateOffsetY  float64 `json:"plate_offset_y_mm"`

	// Waffen-/Kalibereigenschaften – gelten fuer alle Disziplinen an diesem Stand
	CaliberMM   float64 `json:"caliber_mm"`   // Geschossdurchmesser mm (Standard: 4.5)
	EdgeScoring bool    `json:"edge_scoring"` // Rand zaehlt zum naechsten Ring

	// Lokales Schussprotokoll
	ShotLogDir string `json:"shot_log_dir"` // z.B. "./shotlog"

	// Zentrale Datenbank (leer lassen = nur lokal arbeiten)
	PostgresDSN string `json:"postgres_dsn"`
	// Zentraler Server: Stand-PC holt Session + Kalibrierung automatisch.
	// Leer lassen -> statische session_id aus dieser Datei (Altverhalten).
	ServerURL string `json:"server_url"`
	SessionID string `json:"session_id"`

	// Standalone: Betrieb ganz ohne Server (z.B. eingebaut in die Android-
	// App). Jeder Durchgang (Start bzw. jede Disziplinwahl) bekommt eine
	// eigene lokale Session-ID, die Schuesse werden mit Disziplin und
	// Zeitpunkt im Schussprotokoll gespeichert und koennen spaeter vom
	// Server importiert werden (Standaktion -> Import). server_url und
	// session_id werden dann ignoriert.
	Standalone bool `json:"standalone"`
	// DevMode: Entwicklermodus (Schuesse per Mausklick) lokal einschalten -
	// sonst schaltet ihn der Server global; fuer Tests ohne ESP32.
	DevMode bool `json:"dev_mode"`

	// Webserver fuer die Schuetzenanzeige
	HTTPListen string `json:"http_listen"` // z.B. ":8080"
	// Eigene URL fuer Server-Discovery (leer = automatisch aus ServerURL und HTTPListen ableiten)
	AnnounceURL string `json:"announce_url"` // z.B. "http://192.168.9.2:9001"

	// Disziplinen-Konfiguration (leer = disciplines.json im Arbeitsverzeichnis)
	DisciplinesFile string `json:"disciplines_file"`
	// Scheiben-Geometrie (leer = targets.json im Arbeitsverzeichnis)
	TargetsFile string `json:"targets_file"`
	// Schriftgroessen der Anzeige, vom Server gepusht (leer = font_sizes.json im Arbeitsverzeichnis)
	FontSizesFile string `json:"font_sizes_file"`
	// Admin-GUI-Passwort-Hash, vom Server gepusht (leer = admin_password_hash.json im Arbeitsverzeichnis)
	AdminPasswordFile string `json:"admin_password_file"`

	// Hybrid: Luft-TOA-Feinmessung (Firmware: SET HYBRID=1)
	Hybrid HybridConfig `json:"hybrid"`

	// Darstellung der Schuesse in der Anzeige
	ShotDisplay ShotDisplayConfig `json:"shot_display"`
}

// ShotDisplayConfig: visuelle Darstellung der Schussloecher im Browser.
type ShotDisplayConfig struct {
	ColorRing10     string  `json:"color_ring10"`     // Farbe letzter Schuss Ring 10
	ColorRing9      string  `json:"color_ring9"`      // Farbe letzter Schuss Ring 9
	ColorOther      string  `json:"color_other"`      // Farbe letzter Schuss Ringe 0-8
	ColorPrevious   string  `json:"color_previous"`   // Farbe vorherige Schuesse
	OpacityPrevious float64 `json:"opacity_previous"` // Deckkraft vorherige Schuesse (0..1)
	FillColor       string  `json:"fill_color"`       // Hintergrundfarbe (Lochmitte)
}

// DisciplineDef beschreibt eine Schiessdisziplin.
type DisciplineDef struct {
	Name           string `json:"name"`
	TargetNo       int    `json:"target_no"`
	TrialShots     int    `json:"trial_shots"`      // Probeschuesse max.
	ScoringShots   int    `json:"scoring_shots"`    // Wertungsschuesse
	ShotsPerSeries int    `json:"shots_per_series"` // Schuesse je Serie
	DecimalScoring bool   `json:"decimal_scoring"`  // Zehntelwertung aktiv
	// GlueckWertung: Wertungsmethode bei Glücksscheiben (target_no >= 101,
	// siehe glueck.go) - "" = Vorschlag der Scheibe.
	GlueckWertung string `json:"glueck_wertung,omitempty"`
	// Anzeige: ""/"voll" (Standard) | "teilverdeckt" | "verdeckt" - siehe
	// web.go maskShot. Leer wird wie "voll" behandelt (aeltere/lokale
	// Disziplindefinitionen ohne dieses Feld).
	Anzeige string `json:"anzeige,omitempty"`
	// Mehrteilige Disziplin (series.go): Parts = alle Teile (nur in der
	// ganzen Disziplin), PartNo/PartCount/PartName/SeriesMode = der Teil, aus
	// dem diese (abgeleitete) Disziplin stammt.
	Parts      []PartDef `json:"parts,omitempty"`
	PartNo     int       `json:"part_no,omitempty"`
	PartCount  int       `json:"part_count,omitempty"`
	PartName   string    `json:"part_name,omitempty"`
	SeriesMode string    `json:"series_mode,omitempty"`
}

// FontSizes: konfigurierbare Schriftgroessen der Anzeige (px), vom Server
// unter Einstellungen gepflegt und per Push verteilt (siehe web.go
// handlePutFontSizes). Persistiert in font_sizes.json, damit die zuletzt
// gepushten Werte einen Neustart ohne Serververbindung ueberleben.
type FontSizes struct {
	Name       int `json:"name"`
	Scheibe    int `json:"scheibe"`
	Status     int `json:"status"`
	Menu       int `json:"menu"`
	MenuPS     int `json:"menu_ps"`
	Ergebnisse int `json:"ergebnisse"`
}

// defaultFontSizes: heutige, bisher hart codierte Werte aus web/index.html -
// Fallback wenn font_sizes.json fehlt (erster Start, nie gepusht).
var defaultFontSizes = FontSizes{
	Name: 16, Scheibe: 13, Status: 11, Menu: 14, MenuPS: 14, Ergebnisse: 13,
}

func loadFontSizes(path string) (*FontSizes, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f FontSizes
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("font_sizes.json parsen: %w", err)
	}
	return &f, nil
}

// AdminPasswordHash: Persistenzformat fuer admin_password_hash.json (siehe
// FontSizes/loadFontSizes oben - identisches Muster fuer einen vom Server
// gepushten, offline-robust gecachten Wert).
type AdminPasswordHash struct {
	Hash string `json:"hash"`
}

func loadAdminPasswordHash(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var h AdminPasswordHash
	if err := json.Unmarshal(data, &h); err != nil {
		return "", fmt.Errorf("admin_password_hash.json parsen: %w", err)
	}
	return h.Hash, nil
}

// DisciplinesConfig: Inhalt der disciplines.json
type DisciplinesConfig struct {
	Default     string          `json:"default"`
	Disciplines []DisciplineDef `json:"disciplines"`
}

// builtinDisciplines: eingebettete Standardwerte, falls keine Datei vorhanden.
var builtinDisciplines = DisciplinesConfig{
	Default: "LG-40",
	Disciplines: []DisciplineDef{
		{Name: "LG-40", TargetNo: 1, TrialShots: 100, ScoringShots: 40, ShotsPerSeries: 10, DecimalScoring: false},
		{Name: "LGA-30", TargetNo: 1, TrialShots: 100, ScoringShots: 30, ShotsPerSeries: 10, DecimalScoring: true},
		{Name: "LP-40", TargetNo: 7, TrialShots: 100, ScoringShots: 40, ShotsPerSeries: 10, DecimalScoring: false},
		{Name: "LPA-30", TargetNo: 7, TrialShots: 100, ScoringShots: 30, ShotsPerSeries: 10, DecimalScoring: true},
	},
}

// mergeBuiltinDisciplines ergaenzt defs um die eingebauten Disziplinen, die
// darin (nach Name) fehlen.
func mergeBuiltinDisciplines(defs []DisciplineDef) []DisciplineDef {
	have := map[string]bool{}
	for _, d := range defs {
		have[d.Name] = true
	}
	for _, d := range builtinDisciplines.Disciplines {
		if !have[d.Name] {
			defs = append(defs, d)
		}
	}
	return defs
}

func loadDisciplines(path string) (*DisciplinesConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var dc DisciplinesConfig
	if err := json.Unmarshal(data, &dc); err != nil {
		return nil, fmt.Errorf("disciplines.json parsen: %w", err)
	}
	if len(dc.Disciplines) == 0 {
		return nil, fmt.Errorf("disciplines.json enthaelt keine Disziplinen")
	}
	return &dc, nil
}

// TargetDef: interne Scorer-Konfiguration, zusammengesetzt aus TargetGeometry
// (targets.json) und den Waffen-Parametern (config.json: caliber_mm, edge_scoring).
type TargetDef struct {
	Name        string
	CaliberMM   float64
	EdgeScoring bool
	InnerTenDMM float64
	Rings       []RingDef
}

type RingDef struct {
	Value      int
	DiameterMM float64
}

func loadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config lesen: %w", err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("config parsen: %w", err)
	}
	if len(cfg.Sensors) < 3 {
		return nil, fmt.Errorf("mindestens 3 Sensoren noetig, %d konfiguriert",
			len(cfg.Sensors))
	}
	if cfg.BaudRate == 0 {
		cfg.BaudRate = 115200
	}
	switch cfg.Transport {
	case "":
		cfg.Transport = "serial" // rueckwaertskompatibel
	case "serial", "tcp", "both", "adapter", "tcp+adapter":
	default:
		return nil, fmt.Errorf("transport muss serial, tcp, both, adapter oder tcp+adapter sein, "+
			"nicht %q", cfg.Transport)
	}
	if cfg.usesAdapter() {
		if _, _, err := net.SplitHostPort(cfg.AdapterAddr); err != nil {
			return nil, fmt.Errorf("transport %q braucht adapter_addr (host:port), nicht %q", cfg.Transport, cfg.AdapterAddr)
		}
	}
	if (cfg.Transport == "tcp" || cfg.Transport == "both" || cfg.Transport == "tcp+adapter") && cfg.TCPListen == "" {
		cfg.TCPListen = ":9000"
	}
	cfg.TCPDial = strings.TrimSpace(cfg.TCPDial)
	if cfg.TCPDial != "" {
		if err := validateDialAddr(cfg.TCPDial); err != nil {
			return nil, err
		}
	}
	if (cfg.Transport == "serial" || cfg.Transport == "both") &&
		cfg.SerialPort == "" {
		return nil, fmt.Errorf("transport %q braucht serial_port", cfg.Transport)
	}
	if cfg.HTTPListen == "" {
		cfg.HTTPListen = ":8080"
	}
	if cfg.ShotLogDir == "" {
		cfg.ShotLogDir = "./shotlog"
	}
	if cfg.CaliberMM == 0 {
		cfg.CaliberMM = 4.5 // Luftgewehr / Luftpistole ISSF
	}
	// Standardwerte Schussdarstellung
	if cfg.ShotDisplay.ColorRing10 == "" {
		cfg.ShotDisplay.ColorRing10 = "#FF0000"
	}
	if cfg.ShotDisplay.ColorRing9 == "" {
		cfg.ShotDisplay.ColorRing9 = "#F3FB06"
	}
	if cfg.ShotDisplay.ColorOther == "" {
		cfg.ShotDisplay.ColorOther = "#0209F9"
	}
	if cfg.ShotDisplay.ColorPrevious == "" {
		cfg.ShotDisplay.ColorPrevious = "#AAAAAA"
	}
	if cfg.ShotDisplay.OpacityPrevious == 0 {
		cfg.ShotDisplay.OpacityPrevious = 0.85
	}
	if cfg.ShotDisplay.FillColor == "" {
		cfg.ShotDisplay.FillColor = "#000000"
	}
	return &cfg, nil
}

// ----------------------------------------------------------------------------
// Zentrale Datentypen
// ----------------------------------------------------------------------------

// RawShot: dekodiertes ESP32-Telegramm (Firmware ab Rev 4.6.1). Die
// Positionsberechnung (inkl. Kalibrierung) findet nicht mehr auf dem
// Stand-PC statt, sondern direkt auf dem ESP32 - das Telegramm liefert
// x_um/y_um bereits als fertige Scheibenkoordinaten. air_ns bleibt als
// Rohdaten fuer spaetere Analysen/Simulationen erhalten.
//
//	{"type":"shot","seq":8,"air_ns":[[...],...],"x_um":-61627,"y_um":32685,
//	 "pos_res_um":4021,"precision_um":1691,"cluster_hits":2,"pos_valid":1,
//	 "piezo_ns":671125,"piezo_ok":1,"clean":1,"hits":4,"ts":1004046}
//	{"type":"reject","seq":9,"reason":"only 2 mic(s)","hits":2,"piezo_ns":null}
type RawShot struct {
	Type        string    `json:"type"` // "shot" | "reject"
	Seq         int       `json:"seq"`
	AirNs       [][]int64 `json:"air_ns"` // alle erfassten Flanken je Mikrofon, ns
	XUm         int64     `json:"x_um"`
	YUm         int64     `json:"y_um"`
	PosResUm    int64     `json:"pos_res_um"`
	PrecisionUm int64     `json:"precision_um"`
	ClusterHits int       `json:"cluster_hits"`
	PosValid    int       `json:"pos_valid"` // 0/1
	PiezoNs     *int64    `json:"piezo_ns"`  // null wenn Piezo nicht ausgeloest
	PiezoOk     *int      `json:"piezo_ok"`  // 0/1, nur wenn SET PIEZO=1
	Clean       int       `json:"clean"`     // 0/1, nur bei type=shot
	Hits        int       `json:"hits"`
	TsMs        uint64    `json:"ts"`
	Reason      string    `json:"reason"` // nur bei type=reject
	// Seit Firmware Rev 4.11.0 ("classic" | "rim") bzw. 4.14.0: Pulsbreite der
	// ersten Flanke je Mic in ns (nur bei aktivem MCPWM-Capture, null = keine
	// plausible fallende Flanke) - Grundlage der WALKK-Korrektur.
	Algo   string   `json:"algo"`
	AirWNs []*int64 `json:"air_w_ns"`
	// Seit Rev 4.16.0: fuer diesen Schuss verwendete Schallgeschwindigkeit
	// (vorrangig vor dem Wert aus dem letzten status, siehe processShot).
	SoundActMps *float64 `json:"sound_act_mps"`
	// RawFollows (Rev 4.16.0): 1 = die unmittelbar naechste Zeile ist das
	// zugehoerige raw-Telegramm, 0 = es kommt keins (RAWLOG=0 oder shot aus
	// dem Offline-Puffer). nil = Firmware ohne dieses Feld (siehe rawpair.go).
	RawFollows *int `json:"raw_follows"`
	// Zone (Rev 4.17.0): bei aktiver Zonen-Kalibrierung die Zone mit dem
	// groessten Anteil an der Lage ("A"|"B"|"C").
	Zone string `json:"zone"`
	// Synthetic (Rev 4.9.1): 1 = synthetischer Testschuss (TESTSHOOT), bei
	// echten Schuessen fehlt das Feld. Klick-Schuesse (POST /dev/shot) setzen
	// es ebenfalls. Zaehlt nur im Entwicklermodus, siehe testshoot.go.
	Synthetic int `json:"synthetic"`

	// RawEdges: vollstaendiges "raw"-Telegramm (SET RAWLOG=1, Rev 4.16.0) -
	// bei Type=="raw" die Zeile selbst, bei Type=="shot" das von
	// pairRawTelegrams angehaengte Telegramm mit derselben seq.
	RawEdges json.RawMessage `json:"-"`

	// Geraetezustand beim Empfang (nicht im Telegramm, siehe
	// DeviceState.ShotContext) - fuer das Nachrechnen im Simulator.
	Ctx ShotContext `json:"-"`
}

// Shot: vollstaendig ausgewerteter Schuss (geht an Log, DB und Anzeige).
// Enthaelt sowohl die kompletten Rohwerte aus dem ESP32-Telegramm (fuer
// spaetere Analysen/Simulationen) als auch die daraus abgeleiteten
// Anzeige-/Wertungswerte (nur gueltig, wenn !Rejected).
type Shot struct {
	SessionID string `json:"session_id,omitempty"` // fuer Wiederherstellung nach Neustart
	Seq       int    `json:"seq"`
	FiredAt   string `json:"fired_at"` // RFC3339

	// ---- Rohdaten aus dem ESP32-Telegramm, vollstaendig ----
	AirNs       [][]int64 `json:"air_ns,omitempty"`
	Hits        int       `json:"hits"`
	XUm         int64     `json:"x_um,omitempty"`
	YUm         int64     `json:"y_um,omitempty"`
	PosResUm    int64     `json:"pos_res_um,omitempty"`
	PrecisionUm int64     `json:"precision_um,omitempty"`
	ClusterHits int       `json:"cluster_hits,omitempty"`
	PosValid    bool      `json:"pos_valid"`
	PiezoNs     *int64    `json:"piezo_ns,omitempty"`
	PiezoOk     *bool     `json:"piezo_ok,omitempty"`
	Clean       bool      `json:"clean"`
	DeviceTsMs  uint64    `json:"device_ts_ms"`
	// Firmware Rev 4.13-4.15: Pulsbreiten (air_w_ns), Auswertepfad und der
	// Geraetezustand zum Schusszeitpunkt (Schallgeschwindigkeit, Erfassung,
	// WALKK) - siehe migrations/078_firmware_4_15.sql.
	AirWNs      []*int64 `json:"air_w_ns,omitempty"`
	Algo        string   `json:"algo,omitempty"`
	SoundActMps *float64 `json:"sound_act_mps,omitempty"`
	Capture     string   `json:"capture,omitempty"`
	WalkK       *float64 `json:"walk_k,omitempty"`
	// Rohdaten-Telegramm (SET RAWLOG=1, Firmware Rev 4.16.0): alle steigenden
	// und fallenden Flanken plus Parameter zum Schusszeitpunkt - Grundlage
	// fuer das exakte Nachrechnen im Simulator (protokoll-referenz.md 4.5c).
	RawEdges json.RawMessage `json:"raw_edges,omitempty"`
	// Zone der Zonen-Kalibrierung (Firmware Rev 4.17.0), "" = ohne Zonen
	Zone string `json:"zone,omitempty"`
	// Synthetic: Testschuss (TESTSHOOT der Firmware oder Klick-Schuss im
	// Entwicklermodus), kein echter Treffer
	Synthetic bool `json:"synthetic,omitempty"`

	// ---- Fuer die Anzeige/Wertung (nur x_um/y_um sind dafuer relevant) ----
	XMM            float64 `json:"x_mm"` // Scheibenkoordinaten, 0/0 = Mitte
	YMM            float64 `json:"y_mm"`
	Ring           int     `json:"ring"`
	Decimal        float64 `json:"decimal"`
	InnerTen       bool    `json:"inner_ten"`
	CenterDistance float64 `json:"center_distance"` // Abstand Mitte in 1/100 mm
	// GlueckZiel: getroffenes Ziel bei Glücksscheiben (z.B. "Stern", "T20"),
	// nur für die Anzeige, nicht in der DB.
	GlueckZiel string `json:"glueck_ziel,omitempty"`

	Mode string `json:"mode"` // "probe" | "wertung"
	// Disziplin der Session zum Schusszeitpunkt - fuer den spaeteren Import
	// lokal geschossener Durchgaenge (Standalone-Betrieb).
	Discipline string `json:"discipline,omitempty"`
	Rejected   bool   `json:"rejected"`
	RejectMsg  string `json:"reject_msg,omitempty"`
	Overcount  bool   `json:"overcount,omitempty"` // Schuss nach Disziplinabschluss
	// PaperFeedsBefore: Leervorschuebe (ACTION TARGETCHANGE bei neuer Scheibe
	// bzw. Probe->Wertung) seit dem vorigen Schuss, siehe targetchange.go.
	PaperFeedsBefore int  `json:"paper_feeds_before,omitempty"`
	SeriesNo         *int `json:"series_no,omitempty"` // nil bei nicht zaehlenden Schuessen (Reject/pos_invalid)
	// PartNo: Teil einer mehrteiligen Disziplin (series.go), 0 = einteilig
	PartNo int `json:"part_no,omitempty"`
	// Missed: Fehlschuss 0 fuer ein verpasstes Schnellfeuer-Fenster (kein
	// Treffer, keine Lage - series.go fillMissed)
	Missed bool `json:"missed,omitempty"`
}

// ----------------------------------------------------------------------------
// main
// ----------------------------------------------------------------------------

func main() {
	cfgPath := flag.String("config", "config.json", "Pfad zur Konfiguration")
	flag.Parse()

	cfg, err := loadConfig(*cfgPath)
	if err != nil {
		log.Fatalf("FATAL: %v", err)
	}
	log.Printf("Stand %d | Transport %s | Kaliber %.1fmm | %d Sensoren",
		cfg.LaneNo, cfg.Transport, cfg.CaliberMM, len(cfg.Sensors))

	ctx, stop := signal.NotifyContext(context.Background(),
		syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	// selbstBeenden: geordnetes Beenden wie bei SIGTERM, auch unter Windows
	// (dort gibt es kein syscall.Kill) - genutzt von restartForLinkLocked.
	ctx, selbst := context.WithCancel(ctx)
	defer selbst()
	selbstBeenden = selbst

	shotLog, err := NewShotLog(cfg.ShotLogDir, cfg.LaneNo)
	if err != nil {
		log.Fatalf("FATAL Schussprotokoll: %v", err)
	}
	defer shotLog.Close()

	var db *DBWriter
	if cfg.PostgresDSN != "" {
		db = NewDBWriter(ctx, cfg.PostgresDSN, cfg.ShotLogDir, cfg.LaneNo)
		defer db.Close()
	} else {
		log.Printf("Keine Datenbank konfiguriert – nur lokales Protokoll")
	}

	// --- Disziplinen laden ---
	discFile := cfg.DisciplinesFile
	if discFile == "" {
		discFile = "disciplines.json"
	}
	dc, err := loadDisciplines(discFile)
	if err != nil {
		log.Printf("Disziplinen: %v – verwende eingebettete Standardwerte", err)
		dc = &builtinDisciplines
	} else {
		log.Printf("Disziplinen: %d aus %s geladen (Standard: %s)",
			len(dc.Disciplines), discFile, dc.Default)
	}

	// --- Scheibengeometrie laden ---
	tgtFile := cfg.TargetsFile
	if tgtFile == "" {
		tgtFile = "targets.json"
	}
	targets, err := loadTargets(tgtFile)
	if err != nil {
		log.Printf("Scheiben: %v – verwende eingebettete Standardwerte", err)
		targets = builtinTargets
	}

	// --- Schriftgroessen laden (zuletzt vom Server gepushter Stand) ---
	fontFile := cfg.FontSizesFile
	if fontFile == "" {
		fontFile = "font_sizes.json"
	}
	fontSizes, err := loadFontSizes(fontFile)
	if err != nil {
		log.Printf("Schriftgroessen: %v – verwende Standardwerte", err)
		fs := defaultFontSizes
		fontSizes = &fs
	}

	// --- Admin-GUI-Passwort-Hash laden (zuletzt vom Server gepushter Stand) ---
	// Kein Hash vorhanden (erster Start, nie gepusht) -> Login bleibt gesperrt,
	// bis der Server einmal SetStandpcAdminPassword ausgefuehrt hat - bewusst
	// kein Default-Passwort ("leerer Hash" scheitert an bcrypt.CompareHashAndPassword).
	adminPasswordFile := cfg.AdminPasswordFile
	if adminPasswordFile == "" {
		adminPasswordFile = "admin_password_hash.json"
	}
	adminPasswordHash, err := loadAdminPasswordHash(adminPasswordFile)
	if err != nil {
		log.Printf("Admin-Passwort: %v – Admin-GUI gesperrt bis Server-Push", err)
	}

	// --- Kommando-Infrastruktur zum ESP32 (Firmware Rev 4.9.0) ---
	// PSK fuer die TCP-Authentifizierung laden (siehe devicelink.go
	// Dateikopf) - leer = Feature aus, klarer Fatal-Fehler bei ungueltigem
	// Hex statt stillem Fehlverhalten beim Signieren/Pruefen zur Laufzeit.
	var esp32PSK []byte
	if cfg.ESP32PSKHex == "" {
		log.Printf("WARNUNG: esp32_psk_hex nicht konfiguriert – TCP-Verbindung zum ESP32 ungesichert!")
	} else {
		esp32PSK, err = hex.DecodeString(cfg.ESP32PSKHex)
		if err != nil {
			log.Fatalf("FATAL: esp32_psk_hex ungueltig (muss Hex sein): %v", err)
		}
	}
	// Schluessel fuer die Kommunikation mit dem Server (standpc_sig.go):
	// alle Aufrufe an server_url werden signiert.
	var serverPSK []byte
	if cfg.ServerPSKHex != "" {
		serverPSK, err = hex.DecodeString(strings.TrimSpace(cfg.ServerPSKHex))
		if err != nil || len(serverPSK) < 16 {
			log.Fatalf("FATAL: server_psk_hex ungueltig (mind. 32 Hex-Zeichen)")
		}
		if u, perr := url.Parse(cfg.ServerURL); perr == nil && u.Host != "" {
			http.DefaultTransport = &sigTransport{psk: serverPSK, host: u.Host, base: http.DefaultTransport}
		}
	} else if cfg.ServerURL != "" && !cfg.Standalone {
		log.Printf("WARNUNG: server_psk_hex nicht konfiguriert - Kommunikation mit dem Server unsigniert")
	}

	link := NewDeviceLink(esp32PSK)
	cmds := NewCommandManager(link)
	deviceState := NewDeviceState()
	deviceState.SetPathsFunc(link.Paths)
	wireStaleTCP(deviceState, link)

	// Scorer-Map: je Scheibe einen eigenen Scorer
	scorers := make(map[int]*Scorer)
	for key, tg := range targets {
		no, err := strconv.Atoi(key)
		if err != nil {
			continue
		}
		td := TargetGeomToTargetDef(tg, cfg.CaliberMM, cfg.EdgeScoring)
		scorers[no] = NewScorer(&td)
		log.Printf("Scorer Scheibe %d (%s): Nenner %.0f", no, tg.Name,
			(td.Rings[0].DiameterMM/2+td.CaliberMM/2)*100)
	}

	// Fallback-Scorer: Scheibe 1 (LG) oder erste verfuegbare.
	// Greift nur wenn Disziplin noch nicht gesetzt (Startup-Moment).
	var fallbackScorer *Scorer
	if s, ok := scorers[1]; ok {
		fallbackScorer = s
	} else {
		for _, s := range scorers {
			fallbackScorer = s
			break
		}
	}
	if fallbackScorer == nil {
		log.Fatalf("FATAL: Keine Scheibendefinition verfuegbar")
	}

	// Glücksscheiben (glueck.go): für Anzeige (/targets) in die Scheibenliste,
	// Scorer je Scheibe und Wertungsmethode bei Bedarf (scorerFor).
	for no, g := range GlueckCatalog() {
		targets[strconv.Itoa(no)] = TargetGeometry{Name: g.Name, Glueck: g}
	}
	glueckScorers := map[string]*Scorer{}
	scorerFor := func(disc *DisciplineDef) *Scorer {
		if disc == nil {
			return fallbackScorer
		}
		if g := GlueckCatalog()[disc.TargetNo]; g != nil {
			key := fmt.Sprintf("%d/%s", disc.TargetNo, disc.GlueckWertung)
			if s, ok := glueckScorers[key]; ok {
				return s
			}
			s := NewGlueckScorer(g, cfg.CaliberMM, disc.GlueckWertung)
			glueckScorers[key] = s
			return s
		}
		if s, ok := scorers[disc.TargetNo]; ok {
			return s
		}
		return fallbackScorer
	}

	web := NewWebServer(cfg, dc.Disciplines, targets, *fontSizes, fontFile,
		cmds, deviceState, adminPasswordHash, adminPasswordFile)
	web.serverPSK = serverPSK
	if p, err := filepath.Abs(*cfgPath); err == nil {
		web.link.cfgPath = p // Anbindung aenderbar (linkconfig.go)
	}
	deviceState.SetCalDoneHandler(func(c CalTelegram) {
		web.uploadCalibrationBackup(c)
		web.requestConfigSnapshot() // neue Offsets auch im Konfigurationsverlauf festhalten
	})
	deviceState.SetConfigHandler(web.onDeviceConfig)
	go web.runConfigBackupLoop(ctx)
	go runStatusPoll(ctx, cmds, deviceState)
	go web.runMaintenanceRawLog(ctx)
	go web.runZoneHoleSync(ctx)
	web.loadSwitchJob() // offene Umschaltung des Uebertragungswegs fortsetzen

	// Session + Kalibrierung vom zentralen Server (oder statisch/lokal)
	sessions := NewSessionManager(cfg, web, dc.Disciplines)
	if db != nil {
		db.SetOnWritten(sessions.ShotsStored) // push.go
	}
	web.sessions = sessions // Rueckreferenz fuer /status und /mode

	// Startdisziplin setzen
	if def := sessions.LookupDiscipline(dc.Default); def != nil {
		sessions.SetDiscipline(def)
		log.Printf("Startdisziplin: %s", def.Name)
	}

	// --- Shot-Pipeline: verarbeitet RawShots zu Shots ---
	// rawCh wird VOR web.Run() gesetzt, damit POST /dev/shot (Entwicklermodus)
	// von Anfang an sicher hineinsenden kann (kein Nil-Channel-Race).
	rawCh := make(chan RawShot, 32)
	// raw-Telegramme (SET RAWLOG=1) an den zugehoerigen Schuss haengen, siehe rawpair.go
	pairedCh := make(chan RawShot, 32)
	go pairRawTelegrams(rawCh, pairedCh, deviceState.RawLogActive)
	web.devShotCh = rawCh

	go web.Run(ctx)
	go sessions.Run(ctx)

	// Fehlschuesse 0 fuer verpasste Schnellfeuer-Fenster (series.go): wie ein
	// gewerteter Schuss gespeichert, protokolliert und angezeigt, ohne Lage
	sessions.emitMissed = func() {
		partNo := sessions.CurrentPartNo()
		histGen := web.HistoryGen()
		sid, no, mode, overcount, seriesNo := sessions.nextShot(true, false)
		shot := Shot{FiredAt: nowRFC3339(), Missed: true, PartNo: partNo, Mode: mode, SessionID: sid,
			Overcount: overcount, SeriesNo: seriesNo, RejectMsg: ""}
		if sid != "" {
			shot.Discipline = sessions.CurrentDisciplineName()
		}
		if db != nil && sid != "" {
			db.Enqueue(&shot, sid, no)
		}
		if err := shotLog.Append(&shot); err != nil {
			log.Printf("FEHLER Schussprotokoll: %v", err)
		}
		sessions.SaveState()
		web.Broadcast(&shot, histGen)
		log.Printf("Fehlschuss 0 (Schnellfeuer-Fenster verpasst), Schuss %d", no)
	}

	go func() {
		for raw := range pairedCh {
			// Scorer zur aktuellen Disziplin waehlen; Fallback = config.json-Target
			// (mehrteilige Disziplin: Scheibe des laufenden Teils, series.go)
			sc := scorerFor(sessions.CurrentDiscipline())
			partNo := sessions.CurrentPartNo()
			shot := processShot(raw, sc)
			shot.PartNo = partNo
			// Testschuesse zaehlen nur im Entwicklermodus (testshoot.go)
			if msg := syntheticRejectMsg(&shot, sessions.DevMode()); msg != "" {
				shot.Rejected = true
				shot.RejectMsg = msg
			}
			shot.PaperFeedsBefore = web.ConsumeTargetChange()

			// histGen VOR NextShot merken: NextShot kann ResetHistory ausloesen
			// (Auto-Switch Probe->Wertung). Stimmt gen nicht mehr ueberein,
			// landet der ausloesende Probe-Schuss nicht in der Wertungs-History.
			histGen := web.HistoryGen()

			// 1. Mode + SessionID setzen (benoetigt fuer Log und Wiederherstellung).
			// Reject-Telegramme (und shot-Telegramme mit pos_valid=0) zaehlen NICHT
			// als Probe-/Wertungsschuss, bekommen aber trotzdem eine shot_no und
			// werden mit status='rejected' in Log/DB gespeichert.
			//
			// Preisschiessen-Sonderfall: waehrend das Auswahlmenue offen ist (noch
			// keine Scheibe gewaehlt, siehe PreisschiessenAwaitingChoice) kann ein
			// Schuss keiner Scheibe zugeordnet werden - er wird NICHT gezaehlt und
			// NICHT in die DB geschrieben (nur lokal als ungueltig protokolliert),
			// der Schuetze bekommt eine Warnmeldung. Bei anderen Wettkaempfen gibt
			// es keine Scheibenauswahl (immer eine fest zugewiesene Session), der
			// Fall tritt dort nicht auf.
			var sid string
			var no int
			var mode string
			var overcount bool
			var seriesNo *int
			if !shot.Rejected && sessions.PreisschiessenAwaitingChoice() {
				shot.Rejected = true
				shot.RejectMsg = "Preisschießen: keine Scheibe gewählt - Schuss ungültig"
				mode = sessions.CurrentMode()
				sessions.WarnPreisschiessenNoScheibe()
			} else {
				// Zeit- und Umschaltregeln (timing.go): nicht zulaessige
				// Schuesse werden wie verworfene nur protokolliert.
				if !shot.Rejected {
					if msg := sessions.CheckTime(); msg != "" {
						shot.Rejected = true
						shot.RejectMsg = msg
					}
				}
				sid, no, mode, overcount, seriesNo = sessions.NextShot(!shot.Rejected)
			}
			shot.Mode = mode
			shot.SessionID = sid
			if sid != "" {
				shot.Discipline = sessions.CurrentDisciplineName()
			}
			shot.Overcount = overcount
			shot.SeriesNo = seriesNo
			if overcount {
				shot.Ring = 0
				shot.Decimal = 0.0
				shot.CenterDistance = 99999.0
			}
			if db != nil && sid != "" {
				db.Enqueue(&shot, sid, no)
			}

			// 2. Lokal protokollieren – NACH Mode-Zuweisung, VOR DB-Commit
			if err := shotLog.Append(&shot); err != nil {
				log.Printf("FEHLER Schussprotokoll: %v", err)
			}
			sessions.SaveState()

			// 3. Live-Anzeige (Anzeige/index.html filtert rejected selbst heraus)
			web.Broadcast(&shot, histGen)
			if shot.Synthetic {
				web.noteSyntheticShot(shot)
			}

			if shot.Rejected {
				log.Printf("Schuss #%d VERWORFEN: %s", shot.Seq, shot.RejectMsg)
			} else {
				log.Printf("Schuss #%d  x=%+.2f y=%+.2f  Ring %d (%.1f)  Teiler %.1f  clean=%v",
					shot.Seq, shot.XMM, shot.YMM, shot.Ring, shot.Decimal,
					shot.CenterDistance, shot.Clean)
			}
		}
	}()

	// --- Transport(e) starten: liefern RawShots in rawCh ---
	switch cfg.Transport {
	case "serial":
		runSerialReader(ctx, cfg, rawCh, link, cmds, deviceState) // blockiert bis ctx-Ende
	case "tcp":
		runTCPReader(ctx, cfg, rawCh, link, cmds, deviceState) // blockiert bis ctx-Ende
	case "both":
		go runTCPReader(ctx, cfg, rawCh, link, cmds, deviceState)
		runSerialReader(ctx, cfg, rawCh, link, cmds, deviceState)
	case "adapter":
		runAdapterReader(ctx, cfg, rawCh, link, cmds, deviceState)
	case "tcp+adapter":
		go runAdapterReader(ctx, cfg, rawCh, link, cmds, deviceState)
		runTCPReader(ctx, cfg, rawCh, link, cmds, deviceState)
	}

	close(rawCh)
	if restartRequested.Load() {
		// neue Anbindung (linkconfig.go): Exit-Code != 0, systemd startet
		// den Dienst wegen Restart=on-failure neu
		log.Printf("Beendet fuer Neustart (Exit-Code %d).", restartExitCode)
		os.Exit(restartExitCode)
	}
	log.Printf("Beendet.")
}

func (c *Config) usesAdapter() bool {
	return c.Transport == "adapter" || c.Transport == "tcp+adapter"
}

// adapterSigned: Signatur auf dem Adapter-Weg (Default an).
func (c *Config) adapterSigned() bool {
	return c.AdapterAuth == nil || *c.AdapterAuth
}

// processShot: dekodiertes ESP32-Telegramm -> vollstaendiger Shot.
// Die Positionsberechnung findet nicht mehr hier statt (siehe RawShot) -
// x_um/y_um kommen bereits fertig kalibriert vom ESP32. reject-Telegramme
// sowie shot-Telegramme mit pos_valid=0 werden fuer Log/DB durchgereicht,
// aber als Rejected markiert (siehe Aufrufer: Anzeige/Wertung ignoriert sie).
func processShot(raw RawShot, scorer *Scorer) Shot {
	shot := Shot{
		Seq:         raw.Seq,
		FiredAt:     nowRFC3339(),
		AirNs:       raw.AirNs,
		Hits:        raw.Hits,
		XUm:         raw.XUm,
		YUm:         raw.YUm,
		PosResUm:    raw.PosResUm,
		PrecisionUm: raw.PrecisionUm,
		ClusterHits: raw.ClusterHits,
		PosValid:    raw.PosValid != 0,
		Clean:       raw.Clean != 0,
		DeviceTsMs:  raw.TsMs,
		RejectMsg:   raw.Reason,
		AirWNs:      raw.AirWNs,
		Algo:        raw.Algo,
		SoundActMps: raw.Ctx.SoundActMps,
		Capture:     raw.Ctx.Capture,
		WalkK:       raw.Ctx.WalkK,
		RawEdges:    raw.RawEdges,
		Zone:        raw.Zone,
		Synthetic:   raw.Synthetic != 0,
	}
	if raw.SoundActMps != nil { // Firmware >= 4.16.0: Wert genau dieses Schusses
		shot.SoundActMps = raw.SoundActMps
	}
	if raw.PiezoNs != nil {
		ns := *raw.PiezoNs
		shot.PiezoNs = &ns
	}
	if raw.PiezoOk != nil {
		ok := *raw.PiezoOk != 0
		shot.PiezoOk = &ok
	}

	if raw.Type == "reject" {
		shot.Rejected = true
		return shot
	}
	if !shot.PosValid {
		shot.Rejected = true
		shot.RejectMsg = "keine gueltige Position (pos_valid=0)"
		return shot
	}

	// Fuer die Anzeige/Wertung sind ausschliesslich x_um/y_um relevant.
	shot.XMM = float64(raw.XUm) / 1000.0
	shot.YMM = float64(raw.YUm) / 1000.0

	res := scorer.Score(shot.XMM, shot.YMM)
	shot.Ring = res.Ring
	shot.Decimal = res.Decimal
	shot.InnerTen = res.InnerTen
	shot.CenterDistance = res.CenterDistance
	shot.GlueckZiel = res.GlueckZiel
	return shot
}
