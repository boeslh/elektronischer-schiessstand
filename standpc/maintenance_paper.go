// ============================================================================
// maintenance_paper.go – Papiervorschub fuer die Fotokalibrierung abschalten
//
// Bei der Wartungsbelegung kann die Standsteuerung (nur Admin) den
// Papiervorschub abschalten (sessions.paper_feed_off, server migrations/121):
// mehrere Schuesse landen dann auf demselben Papier und werden gemeinsam
// fotografiert. Der Stand-PC setzt dafuer am Messrahmen SET PAPERAUTO=0 und
// nach dem Ende der Wartung (oder beim Wiedereinschalten) SET PAPERAUTO=1 -
// aber nur, wenn er den Vorschub selbst abgeschaltet hat. Das wird wie bei
// RAWLOG (maintenance_rawlog.go) in einer Datei vermerkt, damit der Vorschub
// auch nach einem Neustart des Stand-PC wieder eingeschaltet wird.
//
// Der Vorschub auf frisches Papier beim Belegen (targetchange.go) laeuft
// vorher noch durch: abgeschaltet wird erst, wenn er gesendet ist.
// ============================================================================
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"
)

func (ws *WebServer) paperOffFile() string {
	dir := ws.cfg.ShotLogDir
	if dir == "" {
		dir = "."
	}
	return filepath.Join(dir, fmt.Sprintf("paperauto_off_lane%d.flag", ws.cfg.LaneNo))
}

// paperAutoConfigured: PAPERAUTO laut letztem config (ok=false: unbekannt).
func (ws *WebServer) paperAutoConfigured() (on, ok bool) {
	c := ws.deviceState.Snapshot().Config
	if c == nil {
		return false, false
	}
	return c.PaperAuto == 1, true
}

// waitTargetChangeIdle wartet, bis ein angeforderter Scheibenwechsel-Vorschub
// gesendet ist (hoechstens targetChangeTimeout).
func (ws *WebServer) waitTargetChangeIdle() {
	deadline := time.Now().Add(targetChangeTimeout)
	for time.Now().Before(deadline) {
		ws.targetChange.mu.Lock()
		running := ws.targetChange.running
		ws.targetChange.mu.Unlock()
		if !running {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// syncMaintenancePaper: ein Durchlauf des Abgleichs (siehe Dateikopf).
func (ws *WebServer) syncMaintenancePaper() {
	if ws.sessions == nil || ws.deviceState == nil || ws.cmds == nil {
		return
	}
	ws.paperMu.Lock()
	defer ws.paperMu.Unlock()

	want := ws.sessions.MaintenancePaperOff()
	_, statErr := os.Stat(ws.paperOffFile())
	autoOff := statErr == nil
	if !want && !autoOff {
		return
	}
	on, known := ws.paperAutoConfigured()
	if !known {
		var cfg ConfigTelegram
		if err := ws.queryTelegram("SHOW", "config", &cfg); err != nil {
			return // Geraet nicht erreichbar - naechster Versuch
		}
		on = cfg.PaperAuto == 1
	}

	switch {
	case want && on:
		ws.waitTargetChangeIdle()
		if !ws.sessions.MaintenancePaperOff() {
			return // inzwischen wieder eingeschaltet bzw. freigegeben
		}
		if err := ws.sendChecked("SET PAPERAUTO=0"); err != nil {
			log.Printf("Wartung: Papiervorschub abschalten fehlgeschlagen: %v", err)
			return
		}
		os.WriteFile(ws.paperOffFile(), []byte(time.Now().Format(time.RFC3339)+"\n"), 0o644)
		log.Printf("Wartung: Papiervorschub abgeschaltet (Fotokalibrierung)")
		ws.requestConfigSnapshot()
	case want && !on && !autoOff:
		// war schon von Hand aus - nicht vermerken, bleibt danach aus
	case !want && autoOff:
		if !on {
			if err := ws.sendChecked("SET PAPERAUTO=1"); err != nil {
				log.Printf("Wartung: Papiervorschub einschalten fehlgeschlagen: %v", err)
				return
			}
			log.Printf("Wartung: Papiervorschub wieder eingeschaltet")
			ws.requestConfigSnapshot()
		}
		os.Remove(ws.paperOffFile())
	}
}

// syncMaintenance gleicht alle Wartungs-Einstellungen am Geraet ab
// (Rohdaten, Papiervorschub).
func (ws *WebServer) syncMaintenance() {
	ws.syncMaintenanceRawLog()
	ws.syncMaintenancePaper()
}
