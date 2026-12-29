// ============================================================================
// tcp.go – Netzwerk-Transport: WLAN-Verbindung zum ESP32
//
// Zwei Richtungen, beide ueber denselben Weg PathTCP:
//   - Listener (tcp_listen): der ESP32 verbindet sich als TCP-CLIENT
//     hierher (Firmware TCPMODE=CLIENT, Standard). Richtung so gewaehlt,
//     weil der Stand-PC eine feste Adresse hat.
//   - Anwahl (tcp_dial, Firmware ab 4.30.0 TCPMODE=SERVER): der ESP32
//     wartet auf LISTENPORT, der Stand-PC verbindet sich selbst dorthin und
//     baut die Verbindung bei Abbruch neu auf - wie beim Serial-to-Ethernet-
//     Adapter. Vorteil z.B. fuer die Standanzeige-App: der Messrahmen muss
//     die (wechselnde) Adresse des Tablets nicht kennen.
//     Ist tcp_dial gesetzt, laufen beide - so ist das Geraet in jedem
//     TCPMODE erreichbar (wichtig fuer die Umschaltung, transport_switch.go).
//     Angewaehlt wird nur, solange keine WLAN-Verbindung besteht.
//
// Eigenschaften:
//   - Immer nur EINE aktive Geraeteverbindung (ein Blech pro Stand). Eine
//     neue ersetzt die alte (z.B. nach ESP32-Reboot, wenn der alte Socket
//     noch halboffen ist).
//   - Gleiches zeilenbasiertes JSON-Protokoll wie Serial -> identischer
//     Dispatch ueber dispatchLine() (transport.go), Signatur mit PSK.
//   - Der ESP32 meldet sich bei jeder neuen Verbindung mit STATUS (beide
//     Modi). Tote Verbindungen erkennt TCP-Keepalive (alle 5 s).
//
// ============================================================================
package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"net"
	"strconv"
	"sync"
	"time"
)

// tcpKeepAlive: Abstand der Keepalive-Proben. Nach einem Neustart des
// Geraets beantwortet es die erste Probe mit RST (Verbindung nach ~5 s
// erkannt); ist es aus, dauert es mit der Standard-Probenzahl laenger.
const tcpKeepAlive = 5 * time.Second

// tcpDialBackoffMax: laengste Pause zwischen zwei Anwahlversuchen.
var tcpDialBackoffMax = 10 * time.Second

// tcpConns: aktuelle WLAN-Verbindung (Listener und Anwahl teilen sie sich).
type tcpConns struct {
	mu      sync.Mutex
	current net.Conn
	// ended wird geschlossen und neu angelegt, sobald eine Verbindung endet
	// (weckt die Anwahl auf)
	ended chan struct{}
}

func newTCPConns() *tcpConns { return &tcpConns{ended: make(chan struct{})} }

func (t *tcpConns) connected() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.current != nil
}

// endedCh: Kanal, der beim Ende der naechsten Verbindung geschlossen wird.
func (t *tcpConns) endedCh() <-chan struct{} {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.ended
}

// serve: Verbindung uebernehmen und lesen, bis sie endet (blockiert).
func (t *tcpConns) serve(ctx context.Context, conn net.Conn, how string, out chan<- RawShot, link *DeviceLink, cmds *CommandManager, state *DeviceState) {
	t.mu.Lock()
	if t.current != nil {
		log.Printf("TCP: neue Verbindung %s %s ersetzt alte", how, conn.RemoteAddr())
		t.current.Close()
	}
	t.current = conn
	t.mu.Unlock()
	if tc, ok := conn.(*net.TCPConn); ok {
		tc.SetKeepAlive(true)
		tc.SetKeepAlivePeriod(tcpKeepAlive)
		tc.SetNoDelay(true)
	}
	if link != nil {
		if state != nil {
			state.PathConnected(link.HasOtherPath(PathTCP))
			state.NoteTCPConnected()
		}
		link.SetActive(conn, true)
	}
	log.Printf("TCP: ESP32 verbunden (%s %s)", how, conn.RemoteAddr())
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer func() {
		stop()
		conn.Close()
		t.mu.Lock()
		if t.current == conn {
			t.current = nil
		}
		close(t.ended)
		t.ended = make(chan struct{})
		t.mu.Unlock()
		if link != nil {
			link.Clear(conn)
		}
		log.Printf("TCP: Verbindung %s beendet", conn.RemoteAddr())
	}()

	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 4096), 1<<16) // shot-Zeilen mit air_ns + air_w_ns (Rev 4.14) koennen lang werden
	for scanner.Scan() {
		line := scanner.Bytes()
		// Signaturpruefung nur, wenn ein PSK konfiguriert ist (siehe
		// devicelink.go Dateikopf) - sonst unveraendertes Verhalten.
		if link != nil && len(link.psk) > 0 {
			payload, ok := verifyAndStripLine(line, link.psk)
			if !ok {
				log.Printf("TCP: Signatur ungueltig, Zeile verworfen: %.80s", line)
				continue
			}
			line = payload
		}
		dispatchLine(line, out, cmds, state)
	}
}

func runTCPReader(ctx context.Context, cfg *Config, out chan<- RawShot, link *DeviceLink, cmds *CommandManager, state *DeviceState) {
	conns := newTCPConns()
	if cfg.TCPDial != "" {
		go runTCPDialer(ctx, cfg.TCPDial, conns, out, link, cmds, state)
	}

	lc := net.ListenConfig{}
	ln, err := lc.Listen(ctx, "tcp", cfg.TCPListen)
	if err != nil {
		log.Fatalf("FATAL TCP-Listener %s: %v", cfg.TCPListen, err)
	}
	defer ln.Close()
	log.Printf("TCP: warte auf ESP32 auf %s", cfg.TCPListen)

	go func() {
		<-ctx.Done()
		ln.Close() // entsperrt Accept()
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-ctx.Done():
				return
			default:
				log.Printf("TCP Accept: %v", err)
				continue
			}
		}
		go conns.serve(ctx, conn, "von", out, link, cmds, state)
	}
}

// runTCPDialer: Messrahmen im WLAN-Server-Modus anwaehlen, solange keine
// WLAN-Verbindung besteht (siehe Dateikopf).
func runTCPDialer(ctx context.Context, addr string, conns *tcpConns, out chan<- RawShot, link *DeviceLink, cmds *CommandManager, state *DeviceState) {
	backoff := time.Second
	logged := ""
	if state != nil {
		state.SetTCPDial(addr, false, "")
	}
	for ctx.Err() == nil {
		if conns.connected() {
			// Geraet ist ueber den Listener da (TCPMODE=CLIENT) - warten,
			// bis diese Verbindung endet
			select {
			case <-ctx.Done():
				return
			case <-conns.endedCh():
			}
			backoff = time.Second
			continue
		}
		d := net.Dialer{Timeout: 3 * time.Second, KeepAlive: tcpKeepAlive}
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if msg := err.Error(); msg != logged {
				log.Printf("TCP: Messrahmen %s nicht erreichbar (%v) - neuer Versuch laufend", addr, err)
				logged = msg
				if state != nil {
					state.SetTCPDial(addr, false, msg)
				}
			}
			if !sleepCtx(ctx, backoff) {
				return
			}
			if backoff *= 2; backoff > tcpDialBackoffMax {
				backoff = tcpDialBackoffMax
			}
			continue
		}
		backoff, logged = time.Second, ""
		if state != nil {
			state.SetTCPDial(addr, true, "")
		}
		conns.serve(ctx, conn, "zu", out, link, cmds, state)
		if state != nil {
			state.SetTCPDial(addr, false, "Verbindung beendet")
		}
		if !sleepCtx(ctx, time.Second) {
			return
		}
	}
}

// validateDialAddr: IP/Name:Port des Messrahmens (tcp_dial).
func validateDialAddr(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		return fmt.Errorf("Adresse des Messrahmens muss IP:Port sein (z.B. 192.168.9.26:1000), nicht %q", addr)
	}
	if p, err := strconv.Atoi(port); err != nil || p < 1 || p > 65535 {
		return fmt.Errorf("ungueltiger Port %q", port)
	}
	return nil
}
