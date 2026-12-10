// ============================================================================
// zone_hole.go – Lochradius der Vorsatzscheibe fuer die Zonen-Kalibrierung
// (SET ZHOLE, Firmware Rev 4.17.0) automatisch je Scheibentyp setzen.
//
// Zone A der Zonen-Kalibrierung ist das Loch der Vorsatzscheibe, durch das nur
// das Schussband getroffen wird. Dessen Groesse entspricht dem schwarzen
// Spiegel der Scheibe (LG Ø 30,5 mm, LP Ø 59,5 mm) und haengt damit von der
// Disziplin ab. Der Stand-PC gleicht ZHOLE deshalb laufend mit der aktuellen
// Disziplin ab - nur fuer LG- und LP-Scheiben (nur dort gibt es die
// Vorsatzscheibe mit Loch) und nur bei Firmware, die Zonen kennt.
//
// Ab Firmware Rev 4.25.0 (Scheibenwechsler LP/LG per Servo, erkennbar an
// "discipline" im status) sendet der Stand-PC stattdessen ACTION
// DISCIPLINE=LP|LG: das faehrt den Wechsler in die passende Stellung und setzt
// ZHOLE in der Firmware mit. Steht der Wechsler auf "manual" (ACTION SERVO zum
// Einstellen der Winkel), wartet der Abgleich servoManualHold lang.
// ============================================================================
package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
)

const zoneHoleSyncInterval = 3 * time.Second

// servoManualHold: so lange nach einem ACTION SERVO (Winkel ermitteln) faehrt
// der Stand-PC den Scheibenwechsler nicht selbst zurueck.
const servoManualHold = 10 * time.Minute

// servoRetryDelay: Wartezeit nach einem fehlgeschlagenen ACTION DISCIPLINE.
const servoRetryDelay = time.Minute

var servoSync struct {
	mu          sync.Mutex
	manualSince time.Time // erstes Mal "manual" gesehen bzw. ACTION SERVO aus der Admin-GUI
	failedAt    time.Time
}

// noteManualServo: ACTION SERVO aus der Admin-GUI - Haltezeit neu starten.
func (ws *WebServer) noteManualServo() {
	servoSync.mu.Lock()
	servoSync.manualSince = time.Now()
	servoSync.mu.Unlock()
}

// servoManualRemaining: verbleibende Haltezeit bei Stellung "manual"
// (0 = Abgleich darf zuruecksetzen).
func servoManualRemaining(discipline string, now time.Time) time.Duration {
	servoSync.mu.Lock()
	defer servoSync.mu.Unlock()
	if discipline != "manual" {
		servoSync.manualSince = time.Time{}
		return 0
	}
	if servoSync.manualSince.IsZero() {
		servoSync.manualSince = now // z.B. ACTION SERVO ueber die serielle Konsole
	}
	if left := servoManualHold - now.Sub(servoSync.manualSince); left > 0 {
		return left
	}
	return 0
}

// zoneHoleUm: Lochradius in 0.001 mm fuer die Scheibe (Durchmesser des
// schwarzen Spiegels / 2), ok=false fuer Scheiben ohne Vorsatzscheibe.
func zoneHoleUm(tg TargetGeometry) (int, bool) {
	if tg.Name != "LG" && tg.Name != "LP" {
		return 0, false
	}
	d := 0.0
	for _, r := range tg.Rings {
		if r.Filled && r.D > d {
			d = r.D
		}
	}
	if d <= 0 {
		return 0, false
	}
	return int(math.Round(d / 2 * 1000)), true
}

// syncZoneHole: ein Durchlauf des Abgleichs (siehe Dateikopf).
func (ws *WebServer) syncZoneHole() {
	if ws.sessions == nil || ws.deviceState == nil || ws.cmds == nil {
		return
	}
	def := ws.sessions.CurrentDiscipline()
	if def == nil {
		return
	}
	tg, ok := ws.targets[strconv.Itoa(def.TargetNo)]
	if !ok {
		return
	}
	want, ok := zoneHoleUm(tg)
	if !ok {
		return
	}
	if ws.syncDiscipline(tg.Name) {
		return
	}
	c := ws.deviceState.Snapshot().Config
	if c == nil || c.Zones == nil || c.ZHoleUm == nil {
		return // config noch unbekannt bzw. Firmware ohne Zonen (vor 4.17.0)
	}
	if *c.ZHoleUm == want {
		return
	}
	if err := ws.sendChecked(fmt.Sprintf("SET ZHOLE=%d", want)); err != nil {
		log.Printf("Zonen: ZHOLE=%d fuer %s setzen fehlgeschlagen: %v", want, tg.Name, err)
		return
	}
	log.Printf("Zonen: Lochradius fuer %s-Scheibe auf %.2f mm gesetzt (SET ZHOLE=%d)", tg.Name, float64(want)/1000, want)
	ws.requestConfigSnapshot()
}

// syncDiscipline: Scheibenwechsler (Firmware ab 4.25.0) auf die Disziplin
// der Scheibe ("LG"/"LP") stellen. true = Geraet hat einen Scheibenwechsler,
// ZHOLE folgt dann aus ACTION DISCIPLINE (kein eigenes SET ZHOLE).
func (ws *WebServer) syncDiscipline(target string) bool {
	cur := ws.deviceState.Discipline()
	if cur == "" {
		return false // Firmware vor 4.25.0
	}
	want := strings.ToLower(target)
	if cur == want || servoManualRemaining(cur, time.Now()) > 0 {
		return true
	}
	servoSync.mu.Lock()
	wait := !servoSync.failedAt.IsZero() && time.Since(servoSync.failedAt) < servoRetryDelay
	servoSync.mu.Unlock()
	if wait {
		return true
	}
	cmd := "ACTION DISCIPLINE=" + strings.ToUpper(want)
	err := ws.sendChecked(cmd)
	servoSync.mu.Lock()
	if err != nil {
		servoSync.failedAt = time.Now()
	} else {
		servoSync.failedAt = time.Time{}
	}
	servoSync.mu.Unlock()
	if err != nil {
		log.Printf("Scheibenwechsler: %s fehlgeschlagen: %v", cmd, err)
		return true
	}
	// Die ok-Antwort fuehrt Stellung und ZHOLE im DeviceState nach
	// (transport.go dispatchLine); falls sie nur ohne corr ankam, sicherheitshalber
	ws.deviceState.NoteServo(want, ws.servoDegFor(want), -1)
	log.Printf("Scheibenwechsler: auf %s umgestellt (%s)", target, cmd)
	ws.requestConfigSnapshot()
	return true
}

// servoDegFor: eingestellter Winkel der Stellung laut letztem config
// (Default der Firmware, falls unbekannt).
func (ws *WebServer) servoDegFor(disc string) int {
	c := ws.deviceState.Snapshot().Config
	if disc == "lg" {
		if c != nil && c.ServoLgDeg != nil {
			return *c.ServoLgDeg
		}
		return 150
	}
	if c != nil && c.ServoLpDeg != nil {
		return *c.ServoLpDeg
	}
	return 30
}

func (ws *WebServer) runZoneHoleSync(ctx context.Context) {
	t := time.NewTicker(zoneHoleSyncInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			ws.syncZoneHole()
		}
	}
}
