// ============================================================================
// devicelink.go – Kommando-Versand an den ESP32 (Gegenstück zum reinen
// Empfangspfad in tcp.go/serial.go/transport.go).
//
// DeviceLink kapselt die jeweils AKTUELL aktive Verbindung (TCP oder
// Serial - beide sind io.Writer) threadsicher, damit ein Admin-Handler
// Befehle senden kann, ohne selbst zu wissen, welcher Transport gerade
// verbunden ist. CommandManager baut darauf die Korrelations-ID-Logik
// (Firmware Rev 4.9.0, siehe protokoll-referenz.md Abschnitt 2) auf: ein
// Befehl bekommt ein Suffix " #<id>", passende Antwortzeilen tragen
// "corr":<id> und werden hier gesammelt statt nur geloggt zu werden.
//
// Authentifizierung (TCP-only, siehe verifyAndStripLine): die TCP-Strecke
// zum ESP32 ist das einzige NETZWERK-erreichbare Glied dieser Verbindung
// (Serial braucht physischen Kabelzugriff, der bereits die Absicherung
// ist - und die Firmware hat einen dokumentierten manuellen
// Diagnose-Workflow ueber ein Serial-Terminal, der bei Signaturpflicht
// kaputt ginge). Ist ein PSK konfiguriert, wird deshalb NUR beim
// TCP-Schreiben signiert (isTCP-Flag bei SetActive) bzw. beim TCP-Lesen
// geprueft (tcp.go). Ohne PSK bleibt das Verhalten unveraendert
// (Rueckwaertskompatibel fuer einen risikofreien Rollout, siehe Plan).
// ============================================================================
package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

var ErrDeviceNotConnected = errors.New("kein Geraet verbunden")

// Verbindungswege zum ESP32. Bei mehreren gleichzeitig verbundenen Wegen
// (Firmware TRANSPORTMODE=HYBRID: WLAN + Adapter) gehen Befehle ueber den
// ersten verfuegbaren in linkPathOrder - die Antwort kommt laut Protokoll
// ueber denselben Weg zurueck (protokoll-referenz.md 2.1).
const (
	PathTCP     = "tcp"     // ESP32 verbindet sich per WLAN (tcp.go)
	PathAdapter = "adapter" // Stand-PC verbindet sich zum Serial-to-Ethernet-Adapter (adapter.go)
	PathSerial  = "serial"  // USB-Kabel (serial.go)
)

var linkPathOrder = []string{PathTCP, PathAdapter, PathSerial}

type linkPath struct {
	w    io.Writer
	sign bool // mit PSK signieren (TCP, Adapter mit LINKAUTH=1)
	// usable: optionale Pruefung, ob ueber den Weg gerade ein Geraet
	// erreichbar ist (Adapter: TCP-Verbindung steht auch ohne ESP32, siehe
	// adapter.go) - nil = immer.
	usable func() bool
}

// DeviceLink haelt die aktuell aktiven Schreibverbindungen zum ESP32 (je Weg
// hoechstens eine). SetPath/ClearPath werden von tcp.go/adapter.go/serial.go
// bei Verbindungsauf-/-abbau aufgerufen; ClearPath loescht nur, wenn w noch
// der aktive Writer des Wegs ist (verhindert ein Race, falls eine neue
// Verbindung eine alte beim Schliessen ueberholt).
type DeviceLink struct {
	psk []byte // anlagenweiter Pre-Shared Key, leer = Signieren aus (siehe Dateikopf)

	mu    sync.Mutex
	paths map[string]linkPath
}

// NewDeviceLink: psk darf leer sein (Feature dann inaktiv, siehe Dateikopf).
func NewDeviceLink(psk []byte) *DeviceLink { return &DeviceLink{psk: psk} }

func (d *DeviceLink) SetPath(name string, w io.Writer, sign bool, usable func() bool) {
	d.mu.Lock()
	if d.paths == nil {
		d.paths = map[string]linkPath{}
	}
	d.paths[name] = linkPath{w: w, sign: sign, usable: usable}
	d.mu.Unlock()
}

func (d *DeviceLink) ClearPath(name string, w io.Writer) {
	d.mu.Lock()
	if p, ok := d.paths[name]; ok && p.w == w {
		delete(d.paths, name)
	}
	d.mu.Unlock()
}

// SetActive/Clear: bisherige Schnittstelle (TCP bzw. Serial).
func (d *DeviceLink) SetActive(w io.Writer, isTCP bool) {
	if isTCP {
		d.SetPath(PathTCP, w, true, nil)
	} else {
		d.SetPath(PathSerial, w, false, nil)
	}
}

func (d *DeviceLink) Clear(w io.Writer) {
	d.ClearPath(PathTCP, w)
	d.ClearPath(PathSerial, w)
}

// Paths: Namen der aktuell verbundenen Wege (fuer die Admin-GUI).
func (d *DeviceLink) Paths() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []string
	for _, n := range linkPathOrder {
		if _, ok := d.paths[n]; ok {
			out = append(out, n)
		}
	}
	return out
}

// HasOtherPath: ob ausser name noch ein anderer Weg verbunden ist.
func (d *DeviceLink) HasOtherPath(name string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for n := range d.paths {
		if n != name {
			return true
		}
	}
	return false
}

// Send schreibt eine Befehlszeile (ohne "\n" - wird hier angehaengt) ueber
// den ersten verfuegbaren Weg - signiert, wenn der Weg das verlangt und ein
// PSK konfiguriert ist (siehe Dateikopf).
func (d *DeviceLink) Send(line string) error {
	d.mu.Lock()
	var p linkPath
	found := false
	for _, n := range linkPathOrder {
		if c, ok := d.paths[n]; ok && (c.usable == nil || c.usable()) {
			p, found = c, true
			break
		}
	}
	d.mu.Unlock()
	if !found {
		return ErrDeviceNotConnected
	}
	return d.write(p, line)
}

// ActivePath: Weg, ueber den Send gerade schreiben wuerde ("" = keiner).
func (d *DeviceLink) ActivePath() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, n := range linkPathOrder {
		if c, ok := d.paths[n]; ok && (c.usable == nil || c.usable()) {
			return n
		}
	}
	return ""
}

// DropPath schliesst die Verbindung eines Wegs (z.B. eine nach einem
// Neustart des Geraets tote WLAN-Verbindung); der Leser raeumt dann auf.
func (d *DeviceLink) DropPath(name string) bool {
	d.mu.Lock()
	p, ok := d.paths[name]
	if ok {
		delete(d.paths, name)
	}
	d.mu.Unlock()
	if c, isCloser := p.w.(io.Closer); ok && isCloser {
		c.Close()
		return true
	}
	return ok
}

// SendVia schreibt gezielt ueber einen Weg (z.B. ALIVE-Quittung ueber den
// Adapter, auf dem das alive kam).
func (d *DeviceLink) SendVia(name, line string) error {
	d.mu.Lock()
	p, ok := d.paths[name]
	d.mu.Unlock()
	if !ok {
		return ErrDeviceNotConnected
	}
	return d.write(p, line)
}

func (d *DeviceLink) write(p linkPath, line string) error {
	if p.sign && len(d.psk) > 0 {
		line = signLine(line, d.psk)
	}
	_, err := io.WriteString(p.w, line+"\n")
	return err
}

// authTagHexLen: 8 Byte (64 Bit) HMAC-SHA256-Tag, hex-kodiert - siehe Plan
// "Wire-Format" fuer die Begruendung der verkuerzten Taglaenge.
const authTagHexLen = 16

// signLine stellt der Zeile "<16-hex-tag> " voran (Tag ueber die
// Original-Bytes von line, siehe Wire-Format im Plan).
func signLine(line string, psk []byte) string {
	return authTagHex(psk, []byte(line)) + " " + line
}

// verifyAndStripLine prueft eine eingehende Zeile gegen den erwarteten
// HMAC-Tag und liefert bei Erfolg die reine Nutzlast (ohne Tag-Praefix)
// zurueck. Konstant-zeit-Vergleich via hmac.Equal (Timing-Seitenkanal).
func verifyAndStripLine(line []byte, psk []byte) ([]byte, bool) {
	sp := bytes.IndexByte(line, ' ')
	if sp != authTagHexLen {
		return nil, false
	}
	tagHex, payload := line[:sp], line[sp+1:]
	want := authTagHex(psk, payload)
	if !hmac.Equal([]byte(want), tagHex) {
		return nil, false
	}
	return payload, true
}

func authTagHex(psk, payload []byte) string {
	mac := hmac.New(sha256.New, psk)
	mac.Write(payload)
	sum := mac.Sum(nil)
	return hex.EncodeToString(sum[:authTagHexLen/2])
}

// telegramHeader: minimaler Peek auf jede eingehende Zeile, um "type" und
// (seit Rev 4.9.0) "corr" zu bestimmen, bevor in den eigentlichen,
// typspezifischen Struct dekodiert wird (siehe transport.go dispatchLine).
type telegramHeader struct {
	Type string `json:"type"`
	Corr *int   `json:"corr"`
}

// CommandManager verwaltet die Korrelations-IDs fuer per SendCommand
// gesendete Befehle und liefert die dazugehoerigen Antwortzeilen zurueck.
type CommandManager struct {
	link *DeviceLink

	mu      sync.Mutex
	nextID  int
	pending map[int]chan []byte

	plainTap  func(string) // Klartextzeilen (SetPlainTap)
	plainLast string       // zuletzt weitergereichte Zeile (Doppelte bei HYBRID)
	plainAt   time.Time
}

const plainDupWindow = 500 * time.Millisecond

// SetPlainTap: Empfaenger fuer Klartextzeilen der Firmware (keine JSON-
// Telegramme, z.B. Sensor-Testmodus) - nil schaltet ab (geraetetest.go).
func (c *CommandManager) SetPlainTap(f func(string)) {
	c.mu.Lock()
	c.plainTap = f
	c.mu.Unlock()
}

// Plain reicht eine Klartextzeile an den Tap weiter (falls gesetzt).
//
// Bei HYBRID (WLAN + Adapter) kommt eine Testmodus-Zeile zweimal: als
// Klartext ueber WLAN und als {"type":"test"} ueber den Adapter (Firmware
// 4.31.0) - dieselbe Zeile innerhalb von plainDupWindow nur einmal.
func (c *CommandManager) Plain(line []byte) {
	txt := strings.TrimSpace(string(line))
	c.mu.Lock()
	f := c.plainTap
	dup := txt == c.plainLast && time.Since(c.plainAt) < plainDupWindow
	c.plainLast, c.plainAt = txt, time.Now()
	c.mu.Unlock()
	if dup || txt == "" {
		return
	}
	if f != nil {
		f(txt)
	}
}

func NewCommandManager(link *DeviceLink) *CommandManager {
	return &CommandManager{link: link, pending: map[int]chan []byte{}}
}

// Deliver wird von dispatchLine() fuer JEDE eingehende Zeile mit gesetztem
// "corr" aufgerufen - liefert die Zeile an den wartenden SendCommand-Aufruf
// aus, falls einer mit dieser ID existiert (sonst wird die Zeile ignoriert,
// z.B. bei verspaeteten/verwaisten Antworten nach Timeout).
func (c *CommandManager) Deliver(corr int, line []byte) {
	c.mu.Lock()
	ch, ok := c.pending[corr]
	c.mu.Unlock()
	if !ok {
		return
	}
	cp := append([]byte(nil), line...)
	select {
	case ch <- cp:
	default:
		// Kanal voll (sehr viele Zeilen fuer einen Befehl) - collectResponses
		// liest kontinuierlich mit,
		// das sollte praktisch nie blockieren; im Zweifel Zeile verwerfen
		// statt den ESP32-Lesepfad aufzuhalten.
	}
}

const defaultCommandTimeout = 2 * time.Second
const commandQuietPeriod = 250 * time.Millisecond

// SendCommand sendet cmd mit angehaengter Korrelations-ID an den ESP32 und
// sammelt alle Antwortzeilen mit passendem "corr", bis entweder timeout
// erreicht ist oder commandQuietPeriod lang keine neue Zeile mehr ankam
// (robust fuer Ein- wie Mehrzeilen-Antworten, ohne Sonderfaelle je Befehl).
func (c *CommandManager) SendCommand(cmd string, timeout time.Duration) ([]json.RawMessage, error) {
	return c.sendCommand(c.link.Send, cmd, timeout)
}

// SendCommandVia: wie SendCommand, aber gezielt ueber einen Weg (z.B. NET
// CONFIRM ueber den Adapter nach dem Wechsel auf TRANSPORTMODE=SERIAL,
// transport_switch.go).
func (c *CommandManager) SendCommandVia(path, cmd string, timeout time.Duration) ([]json.RawMessage, error) {
	return c.sendCommand(func(line string) error { return c.link.SendVia(path, line) }, cmd, timeout)
}

func (c *CommandManager) sendCommand(send func(string) error, cmd string, timeout time.Duration) ([]json.RawMessage, error) {
	if timeout <= 0 {
		timeout = defaultCommandTimeout
	}
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	ch := make(chan []byte, 32)
	c.pending[id] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()

	if err := send(fmt.Sprintf("%s #%d", cmd, id)); err != nil {
		return nil, err
	}

	var out []json.RawMessage
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	quiet := time.NewTimer(timeout) // erst nach der ersten Zeile auf die kurze Ruhephase umstellen
	defer quiet.Stop()
	gotAny := false
	for {
		select {
		case line := <-ch:
			out = append(out, json.RawMessage(line))
			gotAny = true
			if !quiet.Stop() {
				select {
				case <-quiet.C:
				default:
				}
			}
			quiet.Reset(commandQuietPeriod)
		case <-quiet.C:
			if gotAny {
				return out, nil
			}
			// noch keine Zeile: weiter auf deadline warten
		case <-deadline.C:
			if gotAny {
				return out, nil
			}
			return nil, fmt.Errorf("keine Antwort innerhalb von %s", timeout)
		}
	}
}

// Start sendet cmd mit Korrelations-ID und liefert die Antwortzeilen ueber
// einen Kanal, ohne auf eine Ruhephase zu warten (SendCommand wartet nach
// jeder Antwort commandQuietPeriod nach - fuer viele kurze Befehle wie
// OTA DATA zu langsam). done() gibt die ID wieder frei.
func (c *CommandManager) Start(cmd string) (<-chan []byte, func(), error) {
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	ch := make(chan []byte, 8)
	c.pending[id] = ch
	c.mu.Unlock()
	done := func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}
	if err := c.link.Send(fmt.Sprintf("%s #%d", cmd, id)); err != nil {
		done()
		return nil, nil, err
	}
	return ch, done, nil
}
