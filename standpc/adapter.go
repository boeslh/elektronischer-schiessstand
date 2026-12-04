// ============================================================================
// adapter.go – Transport ueber einen Serial-to-Ethernet-Adapter
//
// Gegenstueck zur Firmware Rev 4.23.0 (protokoll-referenz.md 2.1): der ESP32
// gibt die Telegramme zusaetzlich (TRANSPORTMODE=HYBRID) oder ausschliesslich
// (SERIAL) auf einem eigenen UART aus, an dem ein Serial-to-Ethernet-Adapter
// haengt. Der Adapter laeuft als TCP-SERVER mit fester IP, der Stand-PC
// verbindet sich als Client dorthin (config.json "adapter_addr") und baut die
// Verbindung bei Abbruch selbst wieder auf.
//
// Eigenschaften:
//   - gleiches zeilenbasiertes JSON-Protokoll, Signatur wie TCP (PSK, Firmware
//     SET LINKAUTH=1 = Default); mit "adapter_auth": false (LINKAUTH=0)
//     unsigniert in beide Richtungen.
//   - "alive" (alle 30 s) wird sofort ueber den Adapter mit "ALIVE <n>"
//     quittiert - davon haengt bei SERIAL das Licht ab. Bleibt alive aus,
//     gilt der Adapter-Weg fuer Befehle als nicht erreichbar (linkstate.go).
//   - Von sich aus sendet der Stand-PC ueber den Adapter nur die Quittung und
//     nach dem Verbindungsaufbau einmal STATUS/SHOW/SHOWNET - der ESP32
//     meldet sich beim UART nicht wie bei TCP von selbst.
//   - Kein Offline-Puffer auf dem Adapter-Weg: Luecken in seq werden
//     gezaehlt (linkstate.go).
//
// ============================================================================
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"time"
)

func runAdapterReader(ctx context.Context, cfg *Config, out chan<- RawShot, link *DeviceLink, cmds *CommandManager, state *DeviceState) {
	addr := cfg.AdapterAddr
	sign := cfg.adapterSigned()
	backoff := 2 * time.Second
	logged := ""
	state.SetAdapter(addr, false, "")
	for {
		d := net.Dialer{Timeout: 5 * time.Second, KeepAlive: 10 * time.Second}
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			msg := err.Error()
			if msg != logged { // nicht alle paar Sekunden dieselbe Meldung
				log.Printf("Adapter %s: nicht erreichbar (%v) - neuer Versuch laufend", addr, err)
				logged = msg
			}
			state.SetAdapter(addr, false, msg)
			if !sleepCtx(ctx, backoff) {
				return
			}
			if backoff < 30*time.Second {
				backoff *= 2
			}
			continue
		}
		backoff, logged = 2*time.Second, ""
		if tc, ok := conn.(*net.TCPConn); ok {
			tc.SetNoDelay(true)
		}
		log.Printf("Adapter: verbunden mit %s (Signatur %s)", addr, map[bool]string{true: "an", false: "aus"}[sign && len(link.psk) > 0])
		state.PathConnected(link.HasOtherPath(PathAdapter))
		state.SetAdapter(addr, true, "")
		link.SetPath(PathAdapter, conn, sign, state.AdapterUsable)

		// Der ESP32 meldet sich auf dem UART nicht von selbst - Zustand
		// einmal abfragen (Antwort kommt ueber den Weg, auf dem gefragt wurde).
		go func() {
			if !sleepCtx(ctx, time.Second) {
				return
			}
			for _, c := range []string{"STATUS", "SHOW", "SHOWNET"} {
				cmds.SendCommand(c, 0)
			}
		}()

		readAdapter(ctx, conn, out, link, cmds, state, sign)

		conn.Close()
		link.ClearPath(PathAdapter, conn)
		state.SetAdapter(addr, false, "Verbindung beendet")
		if ctx.Err() != nil {
			return
		}
		log.Printf("Adapter %s: Verbindung beendet - neuer Versuch", addr)
		if !sleepCtx(ctx, 2*time.Second) {
			return
		}
	}
}

func readAdapter(ctx context.Context, conn net.Conn, out chan<- RawShot, link *DeviceLink, cmds *CommandManager, state *DeviceState, sign bool) {
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 4096), 1<<16)
	junk := 0
	for scanner.Scan() {
		line := bytes.TrimRight(scanner.Bytes(), "\r")
		if len(line) == 0 {
			continue
		}
		if sign && len(link.psk) > 0 {
			payload, ok := verifyAndStripLine(line, link.psk)
			if !ok {
				// z.B. Registrier-/Heartbeat-Pakete des Adapters selbst -
				// im Adapter abschalten (siehe Doku); nur die ersten melden
				if junk++; junk <= 5 || junk%100 == 0 {
					log.Printf("Adapter: Zeile ohne gueltige Signatur verworfen (%d): %.80q", junk, line)
				}
				continue
			}
			line = payload
		}
		if bytes.HasPrefix(line, []byte(`{"type":"alive"`)) {
			var a aliveTelegram
			if json.Unmarshal(line, &a) == nil {
				// sofort quittieren, ueber genau diesen Weg
				if err := link.SendVia(PathAdapter, fmt.Sprintf("ALIVE %d", a.N)); err != nil {
					log.Printf("Adapter: ALIVE-Quittung fehlgeschlagen: %v", err)
				}
			}
		}
		dispatchLine(line, out, cmds, state)
	}
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		log.Printf("Adapter: Lesefehler: %v", err)
	}
}
