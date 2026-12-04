package main

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

var testPSK = []byte("0123456789abcdef0123456789abcdef")

// fakeAdapter: TCP-Server wie ein Serial-to-Ethernet-Adapter, hinter dem ein
// ESP32 mit Firmware 4.23 (TRANSPORTMODE=SERIAL) haengt.
type fakeAdapter struct {
	ln   net.Listener
	got  chan string // vom Stand-PC empfangene (geprueften) Zeilen
	conn chan net.Conn
}

func newFakeAdapter(t *testing.T) *fakeAdapter {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	a := &fakeAdapter{ln: ln, got: make(chan string, 32), conn: make(chan net.Conn, 4)}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			a.conn <- c
			go func() {
				sc := bufio.NewScanner(c)
				for sc.Scan() {
					payload, ok := verifyAndStripLine(sc.Bytes(), testPSK)
					if !ok {
						a.got <- "UNSIGNIERT " + sc.Text()
						continue
					}
					a.got <- string(payload)
				}
			}()
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return a
}

func sendSigned(c net.Conn, line string) {
	fmt.Fprintf(c, "%s\n", signLine(line, testPSK))
}

func waitLine(t *testing.T, ch chan string, prefix string) string {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case l := <-ch:
			if strings.HasPrefix(l, prefix) {
				return l
			}
		case <-deadline:
			t.Fatalf("keine Zeile %q vom Stand-PC", prefix)
		}
	}
}

func waitShot(t *testing.T, ch chan RawShot) RawShot {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(2 * time.Second):
		t.Fatal("kein Schuss in der Pipeline")
	}
	return RawShot{}
}

func noShot(t *testing.T, ch chan RawShot) {
	t.Helper()
	select {
	case r := <-ch:
		t.Fatalf("unerwarteter Schuss #%d (doppelt?)", r.Seq)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestAdapter_AliveAckDedupeReboot(t *testing.T) {
	fa := newFakeAdapter(t)
	cfg := &Config{Transport: "adapter", AdapterAddr: fa.ln.Addr().String()}
	link := NewDeviceLink(testPSK)
	cmds := NewCommandManager(link)
	state := NewDeviceState()
	state.SetPathsFunc(link.Paths)
	out := make(chan RawShot, 16)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go runAdapterReader(ctx, cfg, out, link, cmds, state)

	c := <-fa.conn
	// nach dem Verbindungsaufbau fragt der Stand-PC den Zustand ab (signiert)
	if l := waitLine(t, fa.got, "STATUS"); !strings.HasPrefix(l, "STATUS #") {
		t.Fatalf("STATUS erwartet, %q", l)
	}

	// alive -> sofortige, signierte Quittung ueber den Adapter
	sendSigned(c, `{"type":"alive","n":7,"lane":1,"uptime_s":200,"host_ok":0}`)
	if l := waitLine(t, fa.got, "ALIVE"); l != "ALIVE 7" {
		t.Fatalf("Quittung %q, erwartet ALIVE 7", l)
	}
	time.Sleep(50 * time.Millisecond)
	if !state.AdapterAliveRecent() || !state.AdapterUsable() {
		t.Fatal("Adapter sollte nach alive als erreichbar gelten")
	}

	// unsignierte Fremdzeile (Heartbeat des Adapters) wird verworfen
	fmt.Fprintf(c, "www.usr.cn\n")
	sendSigned(c, `{"type":"shot","seq":1,"x_um":1000,"y_um":0,"pos_valid":1,"hits":6}`)
	if r := waitShot(t, out); r.Seq != 1 {
		t.Fatalf("Schuss %d", r.Seq)
	}
	// doppelt (HYBRID) -> nur einmal
	sendSigned(c, `{"type":"shot","seq":1,"x_um":1000,"y_um":0,"pos_valid":1,"hits":6}`)
	noShot(t, out)
	// Luecke: seq 2 fehlt
	sendSigned(c, `{"type":"shot","seq":3,"x_um":1000,"y_um":0,"pos_valid":1,"hits":6}`)
	waitShot(t, out)
	if li := state.Snapshot().Link; li == nil || li.Gaps != 1 || li.Duplicates != 1 {
		t.Fatalf("Link-Info %+v, erwartet 1 Luecke, 1 Doppel", li)
	}

	// Geraete-Neustart: alive mit kleiner Uptime, seq beginnt wieder bei 1
	sendSigned(c, `{"type":"alive","n":1,"lane":1,"uptime_s":3,"host_ok":0}`)
	waitLine(t, fa.got, "ALIVE 1")
	time.Sleep(50 * time.Millisecond)
	sendSigned(c, `{"type":"shot","seq":1,"x_um":2000,"y_um":0,"pos_valid":1,"hits":6}`)
	if r := waitShot(t, out); r.Seq != 1 || r.XUm != 2000 {
		t.Fatalf("Schuss nach Neustart verloren/falsch: %+v", r)
	}

	// Befehle gehen ueber den Adapter (einziger Weg)
	go cmds.SendCommand("SHOWNET", 200*time.Millisecond)
	waitLine(t, fa.got, "SHOWNET")

	// Verbindungsabbruch -> Stand-PC verbindet sich neu
	c.Close()
	select {
	case <-fa.conn:
	case <-time.After(5 * time.Second):
		t.Fatal("kein Wiederverbinden")
	}
}

func TestAdapter_Unsigned(t *testing.T) {
	fa := newFakeAdapter(t)
	off := false
	cfg := &Config{Transport: "adapter", AdapterAddr: fa.ln.Addr().String(), AdapterAuth: &off}
	link := NewDeviceLink(testPSK)
	state := NewDeviceState()
	out := make(chan RawShot, 4)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go runAdapterReader(ctx, cfg, out, link, NewCommandManager(link), state)
	c := <-fa.conn
	fmt.Fprintf(c, "%s\n", `{"type":"alive","n":2,"lane":1,"uptime_s":50,"host_ok":1}`)
	if l := waitLine(t, fa.got, "UNSIGNIERT ALIVE"); l != "UNSIGNIERT ALIVE 2" {
		t.Fatalf("unsignierte Quittung erwartet, %q", l)
	}
}

// Ohne jemals ein alive (Firmware vor 4.23 bzw. TRANSPORTMODE=WLAN) gilt der
// Adapter als erreichbar; nach einem alive und dessen Ausbleiben nicht mehr.
func TestAdapter_UsableWithoutAlive(t *testing.T) {
	s := NewDeviceState()
	s.SetAdapter("x:1", true, "")
	if !s.AdapterUsable() || s.AdapterAliveRecent() {
		t.Fatal("ohne alive: nutzbar, aber nicht 'alive kuerzlich'")
	}
	s.NoteAlive(1, 10)
	s.link.mu.Lock()
	s.link.lastAlive = time.Now().Add(-2 * aliveTimeout)
	s.link.mu.Unlock()
	if s.AdapterUsable() {
		t.Fatal("nach ausgebliebenem alive nicht mehr nutzbar")
	}
}

type bufWriter struct{ lines []string }

func (b *bufWriter) Write(p []byte) (int, error) { b.lines = append(b.lines, string(p)); return len(p), nil }

func TestDeviceLink_PathPreference(t *testing.T) {
	link := NewDeviceLink(nil)
	tcp, ad := &bufWriter{}, &bufWriter{}
	usable := true
	link.SetPath(PathAdapter, ad, true, func() bool { return usable })
	link.SetActive(tcp, true)
	link.Send("A")
	if len(tcp.lines) != 1 || len(ad.lines) != 0 {
		t.Fatal("bei HYBRID Befehle bevorzugt ueber WLAN")
	}
	link.Clear(tcp)
	link.Send("B")
	if len(ad.lines) != 1 {
		t.Fatal("ohne WLAN ueber den Adapter")
	}
	usable = false
	if err := link.Send("C"); err != ErrDeviceNotConnected {
		t.Fatalf("Adapter ohne Lebenszeichen: %v", err)
	}
	if err := link.SendVia(PathAdapter, "ALIVE 1"); err != nil || len(ad.lines) != 2 {
		t.Fatal("Quittung muss trotzdem ueber den Adapter gehen")
	}
}
