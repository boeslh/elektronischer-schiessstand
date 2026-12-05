// ============================================================================
// ota.go – Firmware-Update der Messplatine (Firmware ab Rev 4.24.0, OTA-
// Befehle, protokoll-referenz.md 5.8), ausgeloest ueber die Update-Kachel
// des Servers (server/firmware.go).
//
// Ablauf: der Stand-PC fragt bei jedem Poll-Zyklus (3 s) beim Server nach
// einem Auftrag (GET /api/lanes/<n>/ota-job). Gibt es einen neuen, laedt er
// das Image vom Server, prueft Groesse/SHA-256/Kennung und uebertraegt es
// ueber die bestehende Verbindung (WLAN oder Adapter):
//
//	OTA STATUS -> OTA BEGIN <groesse> <sha256> -> OTA DATA <offset> <base64>
//	(WLAN 4 Bloecke ohne Quittung unterwegs, Adapter 1) -> OTA END
//
// Danach startet der ESP32 neu; der Stand-PC wartet, bis sich die neue
// Firmware meldet, prueft die Version und sendet OTA CONFIRM (sonst springt
// der ESP32 nach 3 Minuten selbst zurueck). Fortschritt und Ergebnis gehen per
// POST /api/lanes/<n>/ota-status an den Server.
//
// Referenz-Implementierung: firmware/ota_update.py (Firmware-Repository).
// ============================================================================
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	otaChunk          = 512
	otaAckTimeout     = 15 * time.Second
	otaConfirmTimeout = 150 * time.Second
)

var otaIDPrefix = []byte("~FWID:schiessstand:")

// otaJob: Auftrag vom Server.
type otaJob struct {
	ID      string `json:"id"`
	URL     string `json:"url"` // relativ zum Server, z.B. /api/firmware/bin/<name>
	SHA256  string `json:"sha256"`
	Size    int    `json:"size"`
	Version string `json:"version"`
}

type otaRunner struct {
	mu      sync.Mutex
	running bool
	done    map[string]bool // bereits bearbeitete Auftraege
}

// pollOTA: einmal je Poll-Zyklus (session.go pollCycle).
func (ws *WebServer) pollOTA(client *http.Client) {
	if ws == nil || ws.cfg.ServerURL == "" || ws.cmds == nil {
		return
	}
	resp, err := client.Get(fmt.Sprintf("%s/api/lanes/%d/ota-job", ws.cfg.ServerURL, ws.cfg.LaneNo))
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	var job otaJob
	if json.NewDecoder(resp.Body).Decode(&job) != nil || job.ID == "" {
		return
	}
	r := &ws.ota
	r.mu.Lock()
	if r.done == nil {
		r.done = map[string]bool{}
	}
	if r.running || r.done[job.ID] {
		r.mu.Unlock()
		return
	}
	r.running, r.done[job.ID] = true, true
	r.mu.Unlock()
	go func() {
		defer func() {
			r.mu.Lock()
			r.running = false
			r.mu.Unlock()
		}()
		ws.runOTA(job)
	}()
}

// otaReport: Fortschritt an den Server (best effort).
func (ws *WebServer) otaReport(job otaJob, state string, written int, msg string) {
	body, _ := json.Marshal(map[string]any{"id": job.ID, "state": state, "written": written, "size": job.Size, "message": msg})
	url := fmt.Sprintf("%s/api/lanes/%d/ota-status", ws.cfg.ServerURL, ws.cfg.LaneNo)
	c := &http.Client{Timeout: 5 * time.Second}
	if resp, err := c.Post(url, "application/json", bytes.NewReader(body)); err == nil {
		resp.Body.Close()
	}
}

func (ws *WebServer) runOTA(job otaJob) {
	log.Printf("Firmware-Update: Auftrag %s, Version %s", job.ID, job.Version)
	fail := func(err error) {
		log.Printf("Firmware-Update fehlgeschlagen: %v", err)
		ws.otaReport(job, "failed", 0, err.Error())
	}
	img, err := ws.otaDownload(job)
	if err != nil {
		fail(err)
		return
	}
	ws.otaReport(job, "uploading", 0, "Übertragung beginnt")
	fwNew, err := ws.otaUpload(job, img)
	if err != nil {
		fail(err)
		return
	}
	ws.otaReport(job, "confirming", len(img), "Gerät startet neu, warte auf Firmware "+fwNew)
	if err := ws.otaConfirm(fwNew); err != nil {
		fail(err)
		return
	}
	log.Printf("Firmware-Update: %s bestätigt", fwNew)
	ws.otaReport(job, "done", len(img), "Firmware "+fwNew+" läuft und ist bestätigt")
	go ws.requestConfigSnapshot()
}

func (ws *WebServer) otaDownload(job otaJob) ([]byte, error) {
	url := job.URL
	if strings.HasPrefix(url, "/") {
		url = ws.cfg.ServerURL + url
	}
	c := &http.Client{Timeout: 60 * time.Second}
	resp, err := c.Get(url)
	if err != nil {
		return nil, fmt.Errorf("Image nicht ladbar: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Image nicht ladbar: HTTP %d", resp.StatusCode)
	}
	img, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(img)
	if job.Size != len(img) || !strings.EqualFold(hex.EncodeToString(sum[:]), job.SHA256) {
		return nil, errors.New("Image beschädigt (Größe/SHA-256 passen nicht)")
	}
	if len(img) == 0 || img[0] != 0xE9 {
		return nil, errors.New("keine ESP32-App (erstes Byte nicht 0xE9)")
	}
	if v := otaImageVersion(img); v == "" || v != job.Version {
		return nil, fmt.Errorf("Kennung im Image (%q) passt nicht zur Version %s", v, job.Version)
	}
	return img, nil
}

// otaImageVersion: Version aus der Kennung ~FWID:schiessstand:<version>;
func otaImageVersion(img []byte) string {
	for i := bytes.Index(img, otaIDPrefix); i >= 0; {
		j := i + len(otaIDPrefix)
		end := j + 16
		if end > len(img) {
			end = len(img)
		}
		if k := bytes.IndexByte(img[j:end], ';'); k > 0 {
			v := string(img[j : j+k])
			if strings.Trim(v, "0123456789.") == "" && v[0] >= '0' && v[0] <= '9' {
				return v
			}
		}
		n := bytes.Index(img[i+1:], otaIDPrefix)
		if n < 0 {
			break
		}
		i += 1 + n
	}
	return ""
}

// otaMsg: relevante Felder der Antworten.
type otaMsg struct {
	Type     string `json:"type"`
	Msg      string `json:"msg"`
	Cmd      string `json:"cmd"`
	State    string `json:"state"`
	Reason   string `json:"reason"`
	Ack      *int   `json:"ack"`
	Expected *int   `json:"expected"`
	Fw       string `json:"fw"`
	FwNew    string `json:"fw_new"`
	MaxSize  int    `json:"max_size"`
	ChunkMax int    `json:"chunk_max"`
	Last     string `json:"last"`
}

// otaRequest: Befehl senden und erste passende Antwort abwarten.
func (ws *WebServer) otaRequest(cmd string, timeout time.Duration) (otaMsg, error) {
	ch, done, err := ws.cmds.Start(cmd)
	if err != nil {
		return otaMsg{}, err
	}
	defer done()
	t := time.NewTimer(timeout)
	defer t.Stop()
	for {
		select {
		case line := <-ch:
			var m otaMsg
			if json.Unmarshal(line, &m) == nil {
				return m, nil
			}
		case <-t.C:
			return otaMsg{}, fmt.Errorf("keine Antwort auf %s", strings.Fields(cmd)[0]+" "+strings.Fields(cmd)[1])
		}
	}
}

func (ws *WebServer) otaUpload(job otaJob, img []byte) (string, error) {
	st, err := ws.otaRequest("OTA STATUS", 5*time.Second)
	if err != nil {
		return "", fmt.Errorf("Gerät antwortet nicht (Firmware vor 4.24.0 kann nur per USB aktualisiert werden): %w", err)
	}
	if st.Type == "error" {
		return "", fmt.Errorf("OTA STATUS: %s (Firmware vor 4.24.0?)", st.Msg)
	}
	if st.MaxSize > 0 && len(img) > st.MaxSize {
		return "", fmt.Errorf("Image (%d Bytes) größer als die App-Partition (%d)", len(img), st.MaxSize)
	}
	sum := sha256.Sum256(img)
	r, err := ws.otaRequest(fmt.Sprintf("OTA BEGIN %d %s", len(img), hex.EncodeToString(sum[:])), 10*time.Second)
	if err != nil {
		return "", err
	}
	if r.Type == "error" {
		return "", fmt.Errorf("OTA BEGIN abgelehnt: %s", r.Msg)
	}
	chunk := otaChunk
	if r.ChunkMax > 0 && r.ChunkMax < chunk {
		chunk = r.ChunkMax
	}
	window := 4
	if ws.cmds.link.ActivePath() == PathAdapter {
		window = 1 // Empfangspuffer am Adapter-UART (protokoll-referenz.md 5.8)
	}

	type inflight struct {
		ch   <-chan []byte
		done func()
	}
	var queue []inflight
	cleanup := func() {
		for _, q := range queue {
			q.done()
		}
		queue = nil
	}
	defer cleanup()

	acked, sent := 0, 0
	lastReport := time.Now()
	for acked < len(img) {
		for sent < len(img) && len(queue) < window {
			end := sent + chunk
			if end > len(img) {
				end = len(img)
			}
			ch, done, err := ws.cmds.Start(fmt.Sprintf("OTA DATA %d %s", sent, base64.StdEncoding.EncodeToString(img[sent:end])))
			if err != nil {
				return "", fmt.Errorf("Verbindung zum Gerät verloren: %w", err)
			}
			queue = append(queue, inflight{ch, done})
			sent = end
		}
		q := queue[0]
		var m otaMsg
		select {
		case line := <-q.ch:
			json.Unmarshal(line, &m)
		case <-time.After(otaAckTimeout):
			// Quittung verloren: ab dem letzten bestaetigten Offset neu senden
			cleanup()
			sent = acked
			continue
		}
		q.done()
		queue = queue[1:]
		switch {
		case m.Type == "error" && m.Expected != nil:
			cleanup()
			acked, sent = *m.Expected, *m.Expected
		case m.Type == "error":
			return "", fmt.Errorf("Gerät meldet Fehler: %s", m.Msg)
		case m.State == "aborted":
			return "", fmt.Errorf("Update vom Gerät abgebrochen: %s", m.Reason)
		case m.Ack != nil:
			if *m.Ack > acked {
				acked = *m.Ack
			}
		}
		if time.Since(lastReport) > 2*time.Second {
			ws.otaReport(job, "uploading", acked, fmt.Sprintf("%d %%", 100*acked/len(img)))
			lastReport = time.Now()
		}
	}
	cleanup()
	r, err = ws.otaRequest("OTA END", 30*time.Second)
	if err != nil {
		return "", err
	}
	if r.Type == "error" || r.Cmd != "ota_end" {
		msg := r.Msg
		if r.Reason != "" {
			msg = r.Reason
		}
		return "", fmt.Errorf("OTA END fehlgeschlagen: %s", msg)
	}
	if r.FwNew == "" {
		r.FwNew = job.Version
	}
	return r.FwNew, nil
}

// otaConfirm: nach dem Neustart Version pruefen und bestaetigen.
func (ws *WebServer) otaConfirm(fwNew string) error {
	deadline := time.Now().Add(otaConfirmTimeout)
	time.Sleep(3 * time.Second) // Neustart abwarten
	for time.Now().Before(deadline) {
		st, err := ws.otaRequest("OTA STATUS", 3*time.Second)
		if err != nil || st.Type != "ota" {
			time.Sleep(2 * time.Second)
			continue
		}
		if st.Fw != fwNew {
			return fmt.Errorf("Gerät meldet Firmware %s statt %s (letztes Ergebnis: %s)", st.Fw, fwNew, st.Last)
		}
		if st.State != "confirm_pending" {
			return nil // laeuft bereits bestaetigt
		}
		r, err := ws.otaRequest("OTA CONFIRM", 5*time.Second)
		if err == nil && r.Type == "ok" {
			return nil
		}
		if err == nil {
			return fmt.Errorf("OTA CONFIRM fehlgeschlagen: %s", r.Msg)
		}
	}
	return errors.New("die neue Firmware hat sich nicht gemeldet - das Gerät springt nach 3 Minuten auf die bisherige zurück")
}
