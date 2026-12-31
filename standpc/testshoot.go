// ============================================================================
// testshoot.go – synthetische Testschuesse der Firmware (TESTSHOOT, Rev 4.9.1)
//
// TESTSHOOT erzeugt im ESP32 plausible Rohdaten fuer eine zufaellige Lage und
// schickt danach ein normales shot-Telegramm mit "synthetic":1 (siehe
// firmware/protokoll-referenz.md 5.7/7.7). Damit laesst sich die ganze
// Strecke Rahmen -> Stand-PC -> Server -> Anzeige ohne Munition pruefen.
//
// Regel: Testschuesse (auch die Klick-Schuesse von POST /dev/shot) zaehlen
// nur, solange der Entwicklermodus aktiv ist. Sonst werden sie als verworfen
// gespeichert (Status rejected, Spalte synthetic) und gehen in keine Wertung.
// ============================================================================
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

const syntheticRejectText = "Testschuss (synthetisch) - zählt nur im Entwicklermodus"

// syntheticRejectMsg: Grund, einen Testschuss zu verwerfen, "" = zaehlt.
func syntheticRejectMsg(shot *Shot, devMode bool) string {
	if shot.Synthetic && !shot.Rejected && !devMode {
		return syntheticRejectText
	}
	return ""
}

// testShotWait: so lange wartet POST /dev/testshoot auf den ausgewerteten
// Schuss (Sammelfenster + Auswertung im ESP32 dauern nur Millisekunden).
const testShotWait = 3 * time.Second

// noteSyntheticShot reicht einen ausgewerteten Testschuss an einen
// wartenden POST /dev/testshoot weiter (nicht blockierend).
func (ws *WebServer) noteSyntheticShot(shot Shot) {
	ws.synthMu.Lock()
	ch := ws.synthWait
	ws.synthWait = nil
	ws.synthMu.Unlock()
	if ch != nil {
		ch <- shot // Puffer 1, genau ein Empfaenger
	}
}

// handleDevTestShoot: POST /dev/testshoot {"z_mm": 25} - loest TESTSHOOT im
// ESP32 aus und liefert die von der Firmware gewaehlte Lage und den daraus
// ausgewerteten Schuss (Ring, Zehntel, Probe/Wertung). Nur im Entwicklermodus,
// wie POST /dev/shot. z_mm (1-500, Default 25) = halbe Kantenlaenge des
// Quadrats, in dem die Firmware die Lage zufaellig waehlt.
func (ws *WebServer) handleDevTestShoot(w http.ResponseWriter, r *http.Request) {
	if ws.sessions == nil || !ws.sessions.DevMode() {
		http.Error(w, "Entwicklermodus nicht aktiv", http.StatusForbidden)
		return
	}
	ws.serveTestShoot(w, r)
}

// serveTestShoot: gemeinsamer Teil von POST /dev/testshoot und POST
// /api/testshoot (vom Server, Entwicklung → Testschüsse, ohne
// Entwicklermodus-Pflicht: ohne ihn wird der Schuss wie jeder Testschuss
// als verworfen gespeichert, siehe syntheticRejectMsg).
func (ws *WebServer) serveTestShoot(w http.ResponseWriter, r *http.Request) {
	if ws.cmds == nil {
		http.Error(w, "keine Verbindung zum Messrahmen", http.StatusServiceUnavailable)
		return
	}
	if geraetetestAktiv.Load() {
		http.Error(w, "Gerätetest läuft", http.StatusConflict)
		return
	}
	var body struct {
		ZMM float64 `json:"z_mm"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "ungueltige Anfrage", http.StatusBadRequest)
			return
		}
	}
	if body.ZMM == 0 {
		body.ZMM = 25
	}
	if body.ZMM < 1 || body.ZMM > 500 {
		http.Error(w, "z_mm 1-500", http.StatusBadRequest)
		return
	}

	// Wartestelle VOR dem Senden anlegen: der Schuss kann noch vor dem Ende
	// der Antwort-Sammelzeit von SendCommand ankommen.
	ch := make(chan Shot, 1)
	ws.synthMu.Lock()
	if ws.synthWait != nil {
		ws.synthMu.Unlock()
		http.Error(w, "Testschuss laeuft bereits", http.StatusConflict)
		return
	}
	ws.synthWait = ch
	ws.synthMu.Unlock()
	release := func() {
		ws.synthMu.Lock()
		if ws.synthWait == ch {
			ws.synthWait = nil
		}
		ws.synthMu.Unlock()
	}

	lines, err := ws.cmds.SendCommand(fmt.Sprintf("TESTSHOOT %.2f", body.ZMM), 0)
	if err != nil {
		release()
		http.Error(w, "Messrahmen: "+err.Error(), http.StatusBadGateway)
		return
	}
	var ack struct {
		Type    string  `json:"type"`
		Cmd     string  `json:"cmd"`
		Msg     string  `json:"msg"`
		ZMM     float64 `json:"z_mm"`
		TargetX int64   `json:"target_x_um"`
		TargetY int64   `json:"target_y_um"`
	}
	found := false
	for _, l := range lines {
		var a = ack
		if json.Unmarshal(l, &a) != nil {
			continue
		}
		if a.Type == "error" {
			release()
			http.Error(w, "Messrahmen: "+a.Msg, http.StatusConflict)
			return
		}
		if a.Type == "ok" && a.Cmd == "testshoot" {
			ack, found = a, true
			break
		}
	}
	if !found {
		release()
		http.Error(w, "Messrahmen: keine Bestaetigung fuer TESTSHOOT (Firmware ab 4.9.1 noetig)", http.StatusBadGateway)
		return
	}

	out := map[string]any{
		"z_mm":        ack.ZMM,
		"target_x_um": ack.TargetX,
		"target_y_um": ack.TargetY,
	}
	select {
	case shot := <-ch:
		out["shot"] = shot
	case <-time.After(testShotWait):
		release()
		out["error"] = "kein Schuss vom Messrahmen innerhalb von 3 s"
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusGatewayTimeout)
		json.NewEncoder(w).Encode(out)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}
