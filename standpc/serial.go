// ============================================================================
// serial.go – Liest JSON-Zeilen vom ESP32 (USB-Serial) und dekodiert sie.
//
// Robustheit:
//   - Automatischer Reconnect, wenn das USB-Geraet getrennt/neu gesteckt wird
//   - Unbekannte Telegrammtypen (status, pong, reject...) werden geloggt,
//     aber nicht als Schuss verarbeitet
//   - Zeilenpuffer-Limit gegen Muellzeilen
//
// ============================================================================
package main

import (
	"bufio"
	"context"
	"log"
	"time"

	"go.bug.st/serial"
)

func runSerialReader(ctx context.Context, cfg *Config, out chan<- RawShot, link *DeviceLink, cmds *CommandManager, state *DeviceState) {
	mode := &serial.Mode{BaudRate: cfg.BaudRate}

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		port, err := serial.Open(cfg.SerialPort, mode)
		if err != nil {
			log.Printf("Serial: %s nicht verfuegbar (%v) – neuer Versuch in 3s",
				cfg.SerialPort, err)
			if !sleepCtx(ctx, 3*time.Second) {
				return
			}
			continue
		}
		log.Printf("Serial: verbunden mit %s @ %d Baud",
			cfg.SerialPort, cfg.BaudRate)
		if link != nil {
			if state != nil {
				state.PathConnected(link.HasOtherPath(PathSerial))
			}
			link.SetActive(port, false)
		}

		// Lesetimeout, damit ctx-Abbruch regelmaessig geprueft werden kann
		_ = port.SetReadTimeout(500 * time.Millisecond)

		readLoop(ctx, port, out, cmds, state)
		if link != nil {
			link.Clear(port)
		}
		port.Close()

		select {
		case <-ctx.Done():
			return
		default:
			log.Printf("Serial: Verbindung verloren – Reconnect...")
		}
	}
}

func readLoop(ctx context.Context, port serial.Port, out chan<- RawShot, cmds *CommandManager, state *DeviceState) {
	scanner := bufio.NewScanner(port)
	scanner.Buffer(make([]byte, 4096), 1<<16) // shot-Zeilen mit air_ns + air_w_ns (Rev 4.14) koennen lang werden

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return
		default:
		}
		dispatchLine(scanner.Bytes(), out, cmds, state)
	}
	// scanner.Err() == nil bei Timeout; Schleife endet bei echtem Fehler/EOF
	if err := scanner.Err(); err != nil {
		log.Printf("Serial Lesefehler: %v", err)
	}
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func nowRFC3339() string {
	return time.Now().Format(time.RFC3339Nano)
}
