package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeOTAESP32: Messplatine mit Firmware 4.24 (OTA-Befehle, 5.8).
type fakeOTAESP32 struct {
	cmds    *CommandManager
	mu      sync.Mutex
	fw      string
	size    int
	sha     string
	buf     []byte
	state   string
	newFw   string
	dropOne bool // eine Quittung verlieren
}

func (f *fakeOTAESP32) reply(id string, v map[string]any) {
	if id != "" {
		v["corr"], _ = strconv.Atoi(id)
	}
	b, _ := json.Marshal(v)
	go dispatchLine(b, nil, f.cmds, nil)
}

func (f *fakeOTAESP32) Write(p []byte) (int, error) {
	line := strings.TrimSpace(string(p))
	cmd, id, _ := strings.Cut(line, " #")
	fs := strings.Fields(cmd)
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case cmd == "OTA STATUS":
		f.reply(id, map[string]any{"type": "ota", "state": f.state, "fw": f.fw, "max_size": 1310720, "last": "none"})
	case len(fs) == 4 && fs[1] == "BEGIN":
		f.size, _ = strconv.Atoi(fs[2])
		f.sha, f.buf, f.state = fs[3], nil, "receiving"
		f.reply(id, map[string]any{"type": "ok", "cmd": "ota_begin", "chunk_max": 768})
	case len(fs) == 4 && fs[1] == "DATA":
		off, _ := strconv.Atoi(fs[2])
		if off != len(f.buf) {
			f.reply(id, map[string]any{"type": "error", "msg": "ota offset", "expected": len(f.buf)})
			break
		}
		d, _ := base64.StdEncoding.DecodeString(fs[3])
		f.buf = append(f.buf, d...)
		if f.dropOne && len(f.buf) > 2000 {
			f.dropOne = false
			break // Quittung geht verloren
		}
		f.reply(id, map[string]any{"type": "ota", "ack": len(f.buf)})
	case cmd == "OTA END":
		sum := sha256.Sum256(f.buf)
		if len(f.buf) != f.size || hex.EncodeToString(sum[:]) != f.sha {
			f.reply(id, map[string]any{"type": "ota", "state": "aborted", "reason": "sha256 mismatch"})
			break
		}
		f.reply(id, map[string]any{"type": "ok", "cmd": "ota_end", "fw_old": f.fw, "fw_new": f.newFw, "reboot": true})
		f.fw, f.state = f.newFw, "confirm_pending"
	case cmd == "OTA CONFIRM":
		f.state = "idle"
		f.reply(id, map[string]any{"type": "ok", "cmd": "ota_confirm", "fw": f.fw})
	default:
		f.reply(id, map[string]any{"type": "ok"})
	}
	return len(p), nil
}

func TestOTA_UploadAndConfirm(t *testing.T) {
	img := make([]byte, 5000)
	img[0] = 0xE9
	copy(img[1234:], "~FWID:schiessstand:4.25.0;")
	for i := 2000; i < len(img); i++ {
		img[i] ^= byte(i)
	}
	copy(img[1234:], "~FWID:schiessstand:4.25.0;")
	sum := sha256.Sum256(img)
	job := otaJob{ID: "j1", URL: "/bin", SHA256: hex.EncodeToString(sum[:]), Size: len(img), Version: "4.25.0"}

	var mu sync.Mutex
	var states []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/ota-job"):
			json.NewEncoder(w).Encode(job)
		case r.URL.Path == "/bin":
			w.Write(img)
		case strings.HasSuffix(r.URL.Path, "/ota-status"):
			var b map[string]any
			json.NewDecoder(r.Body).Decode(&b)
			mu.Lock()
			states = append(states, fmt.Sprint(b["state"]))
			mu.Unlock()
		}
	}))
	defer srv.Close()

	link := NewDeviceLink(nil)
	ws := &WebServer{cfg: &Config{ServerURL: srv.URL, LaneNo: 3}, cmds: NewCommandManager(link), deviceState: NewDeviceState()}
	dev := &fakeOTAESP32{cmds: ws.cmds, fw: "4.24.0", state: "idle", newFw: "4.25.0", dropOne: true}
	link.SetActive(dev, true)

	ws.pollOTA(http.DefaultClient)
	ws.pollOTA(http.DefaultClient) // derselbe Auftrag laeuft nur einmal
	deadline := time.Now().Add(40 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		last := ""
		if len(states) > 0 {
			last = states[len(states)-1]
		}
		mu.Unlock()
		if last == "done" || last == "failed" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(states) == 0 || states[len(states)-1] != "done" {
		t.Fatalf("Zustaende %v, erwartet ... done", states)
	}
	dev.mu.Lock()
	defer dev.mu.Unlock()
	if dev.fw != "4.25.0" || dev.state != "idle" || string(dev.buf) != string(img) {
		t.Fatalf("Geraet: fw=%s state=%s, Image gleich=%v", dev.fw, dev.state, string(dev.buf) == string(img))
	}
}

func TestOTAImageVersion(t *testing.T) {
	img := []byte("xx~FWID:schiessstand:abc;yy~FWID:schiessstand:4.24.0;zz")
	if v := otaImageVersion(img); v != "4.24.0" {
		t.Fatalf("Version %q", v)
	}
}
