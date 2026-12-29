// ============================================================================
// linkstate.go – Zustand der Verbindung(en) zum ESP32 jenseits der reinen
// Telegramm-Inhalte (devicestate.go):
//
//   - Lebenszeichen "alive" (Firmware Rev 4.23.0, nur Adapter-UART bei
//     TRANSPORTMODE=HYBRID|SERIAL): die TCP-Verbindung zum Serial-to-
//     Ethernet-Adapter steht auch dann, wenn der ESP32 aus ist oder haengt.
//     Ob ueber den Adapter wirklich ein Geraet erreichbar ist, zeigt erst
//     das alive (alle 30 s). Bevor je ein alive kam (aeltere Firmware,
//     TRANSPORTMODE=WLAN), gilt der Weg als erreichbar.
//   - Aussortieren doppelter Telegramme: bei HYBRID kommt jedes Telegramm
//     ueber WLAN UND Adapter. shot/reject (gemeinsamer Zaehler) und raw
//     werden ueber "seq" nur einmal verarbeitet.
//   - Luecken in "seq": der Adapter hat keinen Offline-Puffer - fehlende
//     Telegramme werden gezaehlt und in der Admin-GUI angezeigt.
//   - Zeitpunkt des letzten Schusses und ob Schuesse ihre Schallgeschwindig-
//     keit selbst mitbringen (fuer die Reduzierung regelmaessiger Abfragen,
//     siehe runStatusPoll / runConfigBackupLoop).
//
// ============================================================================
package main

import (
	"log"
	"sync"
	"time"
)

// aliveTimeout: zwei ausgebliebene alive (alle 30 s) plus Reserve.
const aliveTimeout = 75 * time.Second

// LinkInfo: Anzeige in der Admin-GUI (Snapshot.Link).
type LinkInfo struct {
	Paths            []string `json:"paths"`                     // verbundene Wege (tcp/adapter/serial)
	AdapterAddr      string   `json:"adapter_addr,omitempty"`    // konfigurierter Adapter (host:port)
	AdapterConnected bool     `json:"adapter_connected"`         // TCP-Verbindung zum Adapter steht
	AdapterError     string   `json:"adapter_error,omitempty"`   // letzter Verbindungsfehler
	AliveSeen        bool     `json:"alive_seen"`                // seit Verbindungsaufbau ein alive empfangen
	AliveAgeS        *int     `json:"alive_age_s,omitempty"`     // Sekunden seit dem letzten alive
	AliveN           int      `json:"alive_n,omitempty"`         // Nummer des letzten alive
	DeviceReachable  bool     `json:"device_reachable"`          // ueber den Adapter antwortet ein Geraet
	Gaps             int      `json:"gaps"`                      // fehlende Telegramme laut seq
	Duplicates       int      `json:"duplicates"`                // aussortierte Doppel (HYBRID)
	LastShotAgeS     *int     `json:"last_shot_age_s,omitempty"` // Sekunden seit dem letzten Schuss
	// Anwahl des Messrahmens im WLAN-Server-Modus (tcp_dial, tcp.go)
	TCPDial          string `json:"tcp_dial,omitempty"`
	TCPDialConnected bool   `json:"tcp_dial_connected,omitempty"`
	TCPDialError     string `json:"tcp_dial_error,omitempty"`
}

type linkState struct {
	mu sync.Mutex

	adapterAddr      string
	adapterConnected bool
	adapterSince     time.Time // Zeitpunkt des (neuen) Verbindungsaufbaus zum Adapter
	adapterErr       string
	aliveSeen        bool
	lastAlive        time.Time
	aliveN           int
	lastUptime       int

	// seq-Filter: zuletzt verarbeitete shot/reject- bzw. raw-Nummern
	maxSeq   int
	seenShot map[int]bool
	seenRaw  map[int]bool
	gaps     int
	dups     int

	lastShot     time.Time
	shotHasSound bool

	tcpSince time.Time // letzter Verbindungsaufbau des ESP32 per WLAN (tcp.go)
	dialAddr string    // tcp_dial: Messrahmen im WLAN-Server-Modus
	dialOK   bool
	dialErr  string
	onReboot func() // siehe SetStaleTCPHandler
}

// NoteTCPConnected: der ESP32 hat sich per WLAN (neu) verbunden.
func (d *DeviceState) NoteTCPConnected() {
	d.link.mu.Lock()
	d.link.tcpSince = time.Now()
	d.link.mu.Unlock()
}

// SetTCPDial: Zustand der Anwahl des Messrahmens (tcp.go runTCPDialer).
func (d *DeviceState) SetTCPDial(addr string, connected bool, err string) {
	d.link.mu.Lock()
	d.link.dialAddr, d.link.dialOK, d.link.dialErr = addr, connected, err
	d.link.mu.Unlock()
}

// AliveSince: ueber den Adapter kam nach t ein alive (Geraet nach einem
// Neustart ueber den Adapter erreichbar, transport_switch.go).
func (d *DeviceState) AliveSince(t time.Time) bool {
	l := &d.link
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.adapterConnected && l.aliveSeen && l.lastAlive.After(t)
}

// TCPSince: der ESP32 hat sich nach t per WLAN verbunden.
func (d *DeviceState) TCPSince(t time.Time) bool {
	d.link.mu.Lock()
	defer d.link.mu.Unlock()
	return d.link.tcpSince.After(t)
}

// AdapterConnected: TCP-Verbindung zum Serial-to-Ethernet-Adapter steht.
func (d *DeviceState) AdapterConnected() bool {
	d.link.mu.Lock()
	defer d.link.mu.Unlock()
	return d.link.adapterConnected
}

// SetAdapter: Verbindungszustand des Adapters (adapter.go).
func (d *DeviceState) SetAdapter(addr string, connected bool, err string) {
	l := &d.link
	l.mu.Lock()
	defer l.mu.Unlock()
	l.adapterAddr = addr
	if connected && !l.adapterConnected {
		// neue Verbindung: alive-Erkennung neu beginnen
		l.aliveSeen = false
		l.adapterSince = time.Now()
	}
	l.adapterConnected = connected
	l.adapterErr = err
}

// NoteAlive: alive-Telegramm empfangen. uptime < letzter Wert = Neustart
// des Geraets (seq beginnt neu).
func (d *DeviceState) NoteAlive(n, uptimeS int) {
	l := &d.link
	l.mu.Lock()
	defer l.mu.Unlock()
	l.noteUptimeLocked(uptimeS)
	l.aliveSeen, l.lastAlive, l.aliveN = true, time.Now(), n
}

// NoteUptime: uptime_s aus status/alive - kleiner als zuletzt gesehen =
// Geraet neu gestartet, seq beginnt wieder bei 1.
func (d *DeviceState) NoteUptime(uptimeS int) {
	l := &d.link
	l.mu.Lock()
	l.noteUptimeLocked(uptimeS)
	l.mu.Unlock()
}

func (l *linkState) noteUptimeLocked(uptimeS int) {
	if l.lastUptime > 0 && uptimeS < l.lastUptime {
		l.resetSeqLocked("Geraet neu gestartet")
		boot := time.Now().Add(-time.Duration(uptimeS+1) * time.Second) // uptime ist abgerundet
		if l.onReboot != nil && !l.tcpSince.IsZero() && l.tcpSince.Before(boot) {
			// WLAN-Verbindung von vor dem Neustart: der ESP32 kennt sie nicht
			// mehr (bei SERIAL kommt auch keine neue) - Befehle gingen sonst
			// ins Leere, weil TCP bevorzugt wird
			go l.onReboot()
		}
	}
	l.lastUptime = uptimeS
}

// wireStaleTCP: WLAN-Verbindung von vor einem Neustart des Geraets schliessen.
func wireStaleTCP(state *DeviceState, link *DeviceLink) {
	state.SetStaleTCPHandler(func() {
		if link.DropPath(PathTCP) {
			log.Printf("TCP: Verbindung stammt von vor dem Neustart des Geraets - geschlossen")
		}
	})
}

// SetStaleTCPHandler: wird aufgerufen, wenn das Geraet neu gestartet ist und
// die WLAN-Verbindung noch von vorher stammt (main.go: TCP-Weg schliessen).
func (d *DeviceState) SetStaleTCPHandler(f func()) {
	d.link.mu.Lock()
	d.link.onReboot = f
	d.link.mu.Unlock()
}

// PathConnected: ein Weg wurde (neu) verbunden. Ist kein anderer Weg
// verbunden, kann es keine Doppel geben - der seq-Filter beginnt neu (ein
// Neustart des Geraets fuehrt bei WLAN immer zu einer neuen Verbindung).
func (d *DeviceState) PathConnected(otherPaths bool) {
	if otherPaths {
		return
	}
	l := &d.link
	l.mu.Lock()
	l.maxSeq = 0
	l.seenShot, l.seenRaw = nil, nil
	l.mu.Unlock()
}

// AdapterUsable: ob Befehle ueber den Adapter ein Geraet erreichen - false
// erst, wenn nach einem alive keins mehr kam (aeltere Firmware/WLAN-Modus
// ohne alive: true).
func (d *DeviceState) AdapterUsable() bool {
	l := &d.link
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.adapterConnected && (!l.aliveSeen || time.Since(l.lastAlive) < aliveTimeout)
}

// FrameConnected: ob ein Messrahmen (ESP32) erreichbar ist - fuer die
// Anzeige am Server (Belegung von Staenden, ausblenden ohne Messrahmen).
//   - WLAN (tcp): der ESP32 baut die Verbindung selbst auf -> verbunden
//   - USB (serial): Port offen -> verbunden
//   - Adapter: die TCP-Verbindung zum Adapter steht auch ohne ESP32; erst
//     ein alive (alle 30 s) zeigt das Geraet. Bis aliveTimeout nach dem
//     Verbindungsaufbau gilt der Adapter noch als verbunden (kein Flackern
//     beim Start), danach nur mit aktuellem alive.
func (d *DeviceState) FrameConnected() bool {
	d.mu.RLock()
	pf := d.paths
	d.mu.RUnlock()
	if pf == nil {
		return false
	}
	adapter := false
	for _, p := range pf() {
		switch p {
		case PathTCP, PathSerial:
			return true
		case PathAdapter:
			adapter = true
		}
	}
	if !adapter {
		return false
	}
	l := &d.link
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.adapterConnected {
		return false
	}
	if l.aliveSeen {
		return time.Since(l.lastAlive) < aliveTimeout
	}
	return time.Since(l.adapterSince) < aliveTimeout
}

// AdapterAliveRecent: ueber den Adapter kam in den letzten aliveTimeout ein
// alive - Voraussetzung fuer den Wechsel auf TRANSPORTMODE=SERIAL.
func (d *DeviceState) AdapterAliveRecent() bool {
	l := &d.link
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.adapterConnected && l.aliveSeen && time.Since(l.lastAlive) < aliveTimeout
}

func (l *linkState) resetSeqLocked(why string) {
	if l.maxSeq > 0 {
		log.Printf("Telegramm-Zaehler zurueckgesetzt (%s)", why)
	}
	l.maxSeq = 0
	l.seenShot, l.seenRaw = nil, nil
}

// acceptSeq: false, wenn shot/reject (raw=false) bzw. raw (raw=true) mit
// dieser seq schon verarbeitet wurde. Zaehlt Luecken bei shot/reject.
func (d *DeviceState) acceptSeq(seq int, raw bool) bool {
	if seq <= 0 {
		return true
	}
	l := &d.link
	l.mu.Lock()
	defer l.mu.Unlock()
	// deutlich kleinere seq ohne alive-Hinweis: Geraet neu gestartet
	if l.maxSeq > 0 && seq < l.maxSeq-50 {
		l.resetSeqLocked("seq deutlich kleiner")
	}
	if l.seenShot == nil {
		l.seenShot, l.seenRaw = map[int]bool{}, map[int]bool{}
	}
	seen := l.seenShot
	if raw {
		seen = l.seenRaw
	}
	if seen[seq] {
		l.dups++
		return false
	}
	seen[seq] = true
	if !raw {
		if l.maxSeq > 0 && seq > l.maxSeq+1 {
			n := seq - l.maxSeq - 1
			l.gaps += n
			log.Printf("WARNUNG: %d Telegramm(e) fehlen (seq %d..%d) - Verbindung unterbrochen?", n, l.maxSeq+1, seq-1)
		}
		if seq > l.maxSeq {
			l.maxSeq = seq
		}
	}
	// alte Eintraege begrenzen
	if len(seen) > 512 {
		for k := range seen {
			if k < l.maxSeq-256 {
				delete(seen, k)
			}
		}
	}
	return true
}

// NoteShot: Schuss empfangen (fuer die Reduzierung regelmaessiger Abfragen).
func (d *DeviceState) NoteShot(hasSound bool) {
	l := &d.link
	l.mu.Lock()
	l.lastShot = time.Now()
	if hasSound {
		l.shotHasSound = true
	}
	l.mu.Unlock()
}

// ShotsCarrySound: Schuesse bringen ihre Schallgeschwindigkeit selbst mit
// (Firmware ab 4.16.0) - dann ist die regelmaessige STATUS-Abfrage unnoetig.
func (d *DeviceState) ShotsCarrySound() bool {
	l := &d.link
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.shotHasSound
}

// ShotWithin: seit d gab es einen Schuss (es wird geschossen).
func (d *DeviceState) ShotWithin(dur time.Duration) bool {
	l := &d.link
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.lastShot.IsZero() && time.Since(l.lastShot) < dur
}

func (d *DeviceState) linkInfo(paths []string) LinkInfo {
	l := &d.link
	l.mu.Lock()
	defer l.mu.Unlock()
	li := LinkInfo{Paths: paths, AdapterAddr: l.adapterAddr, AdapterConnected: l.adapterConnected,
		AdapterError: l.adapterErr, AliveSeen: l.aliveSeen, AliveN: l.aliveN, Gaps: l.gaps, Duplicates: l.dups,
		TCPDial: l.dialAddr, TCPDialConnected: l.dialOK, TCPDialError: l.dialErr}
	if l.aliveSeen {
		a := int(time.Since(l.lastAlive).Seconds())
		li.AliveAgeS = &a
	}
	li.DeviceReachable = l.adapterConnected && l.aliveSeen && time.Since(l.lastAlive) < aliveTimeout
	if !l.lastShot.IsZero() {
		a := int(time.Since(l.lastShot).Seconds())
		li.LastShotAgeS = &a
	}
	return li
}
