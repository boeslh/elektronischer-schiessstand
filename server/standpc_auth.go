package main

// standpc_auth.go: Absicherung der Kommunikation Server <-> Stand-PC mit dem
// statischen Schluessel SCHIESSSTAND_STANDPC_PSK (Signatur: standpc_sig.go).
//
//   - Endpunkte, die nur Stand-PCs aufrufen (Live-Status/Anmeldung, Sicherung
//     von Platinen-Konfiguration und Kalibrierung, Kalibrier-Uebernahme,
//     Firmware-Auftraege), nehmen nur signierte Anfragen an
//     (SCHIESSSTAND_STANDPC_AUTH=optional schaltet auf "unsigniert erlaubt").
//   - Aufrufe des Servers an Stand-PCs (Admin-Passwort, Schriftgroessen,
//     Disziplinen, Import lokaler Durchgaenge, Firmware-Abgleich) werden
//     signiert; ein Stand-PC mit Schluessel nimmt nur diese an.
//
// Der Schluessel kommt nur aus der Umgebung (server.env) und ist ueber die
// Oberflaeche nicht aenderbar - der Server kann sich nicht aussperren.

import (
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

type standpcAuthState struct {
	mu    sync.Mutex
	lanes map[int]standpcAuthLane
}

// standpcAuthLane: zuletzt beobachteter Zustand je Stand (Einstellungen).
type standpcAuthLane struct {
	Signed   bool      `json:"signed"`
	Rejected string    `json:"rejected,omitempty"` // letzter Ablehnungsgrund
	At       time.Time `json:"at"`
}

// loadStandpcPSK liest SCHIESSSTAND_STANDPC_PSK / SCHIESSSTAND_STANDPC_AUTH.
func (a *APIServer) loadStandpcPSK() {
	a.standpcAuth.lanes = map[int]standpcAuthLane{}
	hx := strings.TrimSpace(os.Getenv("SCHIESSSTAND_STANDPC_PSK"))
	if hx == "" {
		log.Printf("WARNUNG: SCHIESSSTAND_STANDPC_PSK nicht gesetzt - Stand-PC-Kommunikation unsigniert (install.sh erzeugt den Schluessel)")
		return
	}
	psk, err := hex.DecodeString(hx)
	if err != nil || len(psk) < 16 {
		log.Printf("WARNUNG: SCHIESSSTAND_STANDPC_PSK ungueltig (mind. 32 Hex-Zeichen) - Stand-PC-Kommunikation unsigniert")
		return
	}
	a.standpcPSK = psk
	standpcSigPSK = psk
	a.standpcAuthOptional = strings.EqualFold(strings.TrimSpace(os.Getenv("SCHIESSSTAND_STANDPC_AUTH")), "optional")
	mode := "Pflicht"
	if a.standpcAuthOptional {
		mode = "optional"
	}
	log.Printf("Stand-PC-Signatur aktiv (%s)", mode)
}

// standpcSigPSK: Schluessel fuer ausgehende Aufrufe (auch aus Funktionen ohne APIServer).
var standpcSigPSK []byte

// standpcHTTPClient: HTTP-Client fuer Aufrufe an Stand-PCs, signiert alle Anfragen.
func standpcHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &sigTransport{psk: standpcSigPSK}}
}

// standpcOnly: Endpunkt nur fuer Stand-PCs.
func (a *APIServer) standpcOnly(fn handlerFunc) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		if len(a.standpcPSK) == 0 {
			return fn(w, r)
		}
		err := sigVerify(a.standpcPSK, r)
		lane, _ := strconv.Atoi(r.PathValue("no"))
		switch {
		case err == nil:
			a.noteStandpcAuth(lane, true, "")
		case errors.Is(err, errSigMissing) && a.standpcAuthOptional:
			a.noteStandpcAuth(lane, false, "")
		default:
			a.noteStandpcAuth(lane, false, err.Error())
			log.Printf("Stand-PC-Anfrage abgelehnt (%s %s von %s): %v", r.Method, r.URL.Path, r.RemoteAddr, err)
			return nil, &httpError{code: http.StatusUnauthorized, msg: "Stand-PC: " + err.Error()}
		}
		return fn(w, r)
	}
}

// GET /api/standpc-auth (Admin): Schluessel eingerichtet, Modus.
func (a *APIServer) getStandpcAuth(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	return map[string]any{"configured": len(a.standpcPSK) > 0, "optional": a.standpcAuthOptional}, nil
}

func (a *APIServer) noteStandpcAuth(lane int, signed bool, rejected string) {
	if lane <= 0 {
		return
	}
	a.standpcAuth.mu.Lock()
	a.standpcAuth.lanes[lane] = standpcAuthLane{Signed: signed, Rejected: rejected, At: time.Now()}
	a.standpcAuth.mu.Unlock()
}

func (a *APIServer) standpcAuthOf(lane int) *standpcAuthLane {
	a.standpcAuth.mu.Lock()
	defer a.standpcAuth.mu.Unlock()
	if s, ok := a.standpcAuth.lanes[lane]; ok {
		return &s
	}
	return nil
}
