// ============================================================================
// firmware.go – Firmware der Messplatinen in der Update-Kachel: neuesten Stand
// des Firmware-Repositorys (Branch main) auf dem Server bauen und per OTA
// (Firmware ab Rev 4.24.0) ueber den jeweiligen Stand-PC einspielen.
//
// Bauen: PlatformIO in <Programmverzeichnis>/firmware-build (venv + eigene
// PlatformIO-Ablage, beim ersten Mal mehrere GB Toolchain-Download). Je
// Kombination aus Platinenlayout (status.board, z.B. "1.0") und Mikrofon-
// Anordnung (config.mic_layout, z.B. "angled") ein eigenes Image - beides
// sind Compile-Zeit-Optionen (include/board_layout.h), die Kennung im Image
// prueft nur die Version.
//
// Einspielen: der Server legt je Stand einen Auftrag an, der Stand-PC holt ihn
// beim naechsten Poll ab (GET /api/lanes/<n>/ota-job), laedt das Image
// (GET /api/firmware/bin/<name>), uebertraegt es und meldet den Fortschritt
// (POST /api/lanes/<n>/ota-status) - siehe standpc/ota.go.
// ============================================================================
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const firmwareRepoDefault = "boeslh/schiessstand-firmware"

// firmwareMinOTA: erste Firmware mit OTA-Befehlen.
const firmwareMinOTA = "4.24.0"

func firmwareBuildRoot() string {
	if d := installDir(); d != "" {
		return filepath.Join(d, "firmware-build")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "firmware-build")
}

// ── neuester Stand auf GitHub ───────────────────────────────────────────────

type fwMainInfo struct {
	Repo    string    `json:"repo"`
	SHA     string    `json:"sha"`
	Version string    `json:"version"`
	Date    string    `json:"date"`
	Message string    `json:"message"`
	Error   string    `json:"error,omitempty"`
	Checked time.Time `json:"checked"`
}

var (
	fwMainMu    sync.Mutex
	fwMainCache *fwMainInfo
	fwVersionRe = regexp.MustCompile(`(?m)^#define\s+FW_VERSION\s+"([0-9.]+)"`)
)

func httpGetText(ctx context.Context, url string, max int64) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, updateHTTPTimeout)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	req.Header.Set("User-Agent", "schiessstand-update")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, max))
	return string(b), err
}

func fetchFirmwareMain(ctx context.Context, repo string, force bool) *fwMainInfo {
	fwMainMu.Lock()
	defer fwMainMu.Unlock()
	if !force && fwMainCache != nil && fwMainCache.Repo == repo && time.Since(fwMainCache.Checked) < updateCacheTTL {
		return fwMainCache
	}
	info := &fwMainInfo{Repo: repo, Checked: time.Now()}
	defer func() { fwMainCache = info }()
	var c struct {
		SHA    string `json:"sha"`
		Commit struct {
			Message   string `json:"message"`
			Committer struct {
				Date string `json:"date"`
			} `json:"committer"`
		} `json:"commit"`
	}
	if err := httpGetJSON(ctx, "https://api.github.com/repos/"+repo+"/commits/main", &c); err != nil {
		info.Error = "Firmware-Repository nicht erreichbar: " + err.Error()
		return info
	}
	info.SHA, info.Date = c.SHA, c.Commit.Committer.Date
	info.Message, _, _ = strings.Cut(c.Commit.Message, "\n")
	src, err := httpGetText(ctx, "https://raw.githubusercontent.com/"+repo+"/"+c.SHA+"/src/schiessstand_firmware.ino", 8<<20)
	if err != nil {
		info.Error = "Firmware-Quelltext nicht lesbar: " + err.Error()
		return info
	}
	if m := fwVersionRe.FindStringSubmatch(src); m != nil {
		info.Version = m[1]
	} else {
		info.Error = "FW_VERSION im Quelltext nicht gefunden"
	}
	return info
}

// ── Images ──────────────────────────────────────────────────────────────────

type fwImage struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	SHA       string `json:"commit"`
	Board     string `json:"board"`
	MicLayout string `json:"mic_layout"`
	Size      int    `json:"size"`
	SHA256    string `json:"sha256"`
	Built     string `json:"built"`
}

var fwImageNameRe = regexp.MustCompile(`^fw-[0-9.]+-[0-9a-f]{7}-b[0-9_]+-[a-z]+\.bin$`)

func fwImageName(version, sha, board, mic string) string {
	return fmt.Sprintf("fw-%s-%s-b%s-%s.bin", version, sha[:7], strings.ReplaceAll(board, ".", "_"), mic)
}

func listFirmwareImages() []fwImage {
	dir := filepath.Join(firmwareBuildRoot(), "bin")
	entries, _ := os.ReadDir(dir)
	out := []fwImage{}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		var im fwImage
		if b, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil && json.Unmarshal(b, &im) == nil {
			if _, err := os.Stat(filepath.Join(dir, im.Name)); err == nil {
				out = append(out, im)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Built > out[j].Built })
	return out
}

// imagesFor: alle gebauten Images fuer Platine/Mikrofon-Anordnung, neueste
// Version zuerst (bei gleicher Version der juengste Build) - fuer Up- und
// Downgrades kann jede davon uebertragen werden.
func imagesFor(board, mic string) []fwImage {
	out := []fwImage{}
	for _, im := range listFirmwareImages() {
		if im.Board == board && im.MicLayout == mic {
			out = append(out, im)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if c := cmpSemver(out[i].Version, out[j].Version); c != 0 {
			return c > 0
		}
		return out[i].Built > out[j].Built
	})
	return out
}

// imageFor: neuestes Image (hoechste Version, dann juengster Build) fuer
// Platine/Mikrofon-Anordnung.
func imageFor(board, mic string) *fwImage {
	var best *fwImage
	for _, im := range listFirmwareImages() {
		if im.Board != board || im.MicLayout != mic {
			continue
		}
		if best == nil || cmpSemver(im.Version, best.Version) > 0 ||
			(cmpSemver(im.Version, best.Version) == 0 && im.Built > best.Built) {
			c := im
			best = &c
		}
	}
	return best
}

// ── Bauen ───────────────────────────────────────────────────────────────────

type fwBuildState struct {
	mu       sync.Mutex
	Running  bool      `json:"running"`
	Step     string    `json:"step"`
	Error    string    `json:"error,omitempty"`
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished"`
	Version  string    `json:"version"`
	SHA      string    `json:"commit"`
}

var fwBuild fwBuildState

type fwVariant struct {
	Board string `json:"board"`
	Mic   string `json:"mic_layout"`
}

var fwVariantRe = regexp.MustCompile(`^[0-9]+\.[0-9]+$`)
var fwMicRe = regexp.MustCompile(`^[a-z]+$`)

func (b *fwBuildState) set(step string) {
	b.mu.Lock()
	b.Step = step
	b.mu.Unlock()
	appendBuildLog("== " + step)
}

func appendBuildLog(line string) {
	f, err := os.OpenFile(filepath.Join(firmwareBuildRoot(), "build.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err == nil {
		fmt.Fprintf(f, "[%s] %s\n", time.Now().Format("15:04:05"), line)
		f.Close()
	}
}

// runCmd: Befehl ausfuehren, Ausgabe ins Build-Protokoll.
func runBuildCmd(ctx context.Context, dir string, env []string, name string, args ...string) error {
	f, err := os.OpenFile(filepath.Join(firmwareBuildRoot(), "build.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, f, f
	cmd.Env = append(os.Environ(), env...)
	return cmd.Run()
}

func startFirmwareBuild(main *fwMainInfo, variants []fwVariant) error {
	fwBuild.mu.Lock()
	if fwBuild.Running {
		fwBuild.mu.Unlock()
		return errBadRequest("Es wird bereits gebaut.")
	}
	fwBuild.Running, fwBuild.Error, fwBuild.Started, fwBuild.Finished = true, "", time.Now(), time.Time{}
	fwBuild.Version, fwBuild.SHA = main.Version, main.SHA
	fwBuild.mu.Unlock()
	root := firmwareBuildRoot()
	os.MkdirAll(filepath.Join(root, "bin"), 0o755)
	os.WriteFile(filepath.Join(root, "build.log"), nil, 0o644)
	go func() {
		err := buildFirmware(main, variants)
		fwBuild.mu.Lock()
		fwBuild.Running, fwBuild.Finished = false, time.Now()
		if err != nil {
			fwBuild.Error = err.Error()
			fwBuild.Step = "fehlgeschlagen"
		} else {
			fwBuild.Step = "fertig"
		}
		fwBuild.mu.Unlock()
		if err != nil {
			appendBuildLog("FEHLER: " + err.Error())
		}
	}()
	return nil
}

func buildFirmware(main *fwMainInfo, variants []fwVariant) error {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Minute)
	defer cancel()
	root := firmwareBuildRoot()
	venv := filepath.Join(root, "venv")
	pio := filepath.Join(venv, "bin", "pio")
	if _, err := os.Stat(pio); err != nil {
		fwBuild.set("PlatformIO einrichten (einmalig)")
		if err := runBuildCmd(ctx, root, nil, "python3", "-m", "venv", venv); err != nil {
			return errors.New("python3 -m venv fehlgeschlagen - Paket python3-venv fehlt? (install.sh richtet es ein)")
		}
		if err := runBuildCmd(ctx, root, nil, filepath.Join(venv, "bin", "pip"), "install", "-q", "platformio"); err != nil {
			return fmt.Errorf("PlatformIO-Installation fehlgeschlagen: %w", err)
		}
	}

	fwBuild.set("Quelltext " + main.SHA[:7] + " laden")
	src := filepath.Join(root, "src", main.SHA)
	if _, err := os.Stat(filepath.Join(src, "platformio.ini")); err != nil {
		os.RemoveAll(src)
		if err := os.MkdirAll(src, 0o755); err != nil {
			return err
		}
		tgz := filepath.Join(root, "src", main.SHA+".tar.gz")
		if err := runBuildCmd(ctx, root, nil, "curl", "-fsSL", "--retry", "3", "-o", tgz,
			"https://codeload.github.com/"+main.Repo+"/tar.gz/"+main.SHA); err != nil {
			return fmt.Errorf("Download des Quelltexts fehlgeschlagen: %w", err)
		}
		if err := runBuildCmd(ctx, root, nil, "tar", "-xzf", tgz, "-C", src, "--strip-components=1"); err != nil {
			return fmt.Errorf("Quelltext-Archiv defekt: %w", err)
		}
		os.Remove(tgz)
	}
	// alte Quelltext-Staende aufraeumen
	if es, err := os.ReadDir(filepath.Join(root, "src")); err == nil {
		for _, e := range es {
			if e.IsDir() && e.Name() != main.SHA {
				os.RemoveAll(filepath.Join(root, "src", e.Name()))
			}
		}
	}

	for _, v := range variants {
		fwBuild.set(fmt.Sprintf("Firmware %s bauen (Platine %s, Mikrofone %s) - beim ersten Mal lange Downloads", main.Version, v.Board, v.Mic))
		work := filepath.Join(root, "work", strings.ReplaceAll(v.Board, ".", "_")+"-"+v.Mic)
		env := []string{
			"PLATFORMIO_CORE_DIR=" + filepath.Join(root, "pio-core"),
			"PLATFORMIO_BUILD_DIR=" + work,
			"PLATFORMIO_BUILD_FLAGS=-DBOARD_LAYOUT=BOARD_LAYOUT_" + strings.ReplaceAll(v.Board, ".", "_") +
				" -DMIC_LAYOUT=MIC_LAYOUT_" + strings.ToUpper(v.Mic),
		}
		args := []string{"run", "-e", "esp32dev"}
		if ini, err := os.ReadFile(filepath.Join(src, "platformio.ini")); err == nil {
			if m := regexp.MustCompile(`(?m)^platform\s*=\s*(.*)$`).FindSubmatch(ini); m != nil {
				appendBuildLog("Plattform laut platformio.ini: " + strings.TrimSpace(string(m[1])))
				if strings.Contains(string(m[1]), "/stable/") {
					appendBuildLog("WARNUNG: Plattform nicht festgeschrieben (\"stable\") - der Build kann sich ohne Änderung an der Firmware ändern")
				}
			}
		}
		if _, platform := fwReleaseSettings(); platform != "" {
			// Kopie der platformio.ini mit festgelegter Plattform
			ini, err := os.ReadFile(filepath.Join(src, "platformio.ini"))
			if err != nil {
				return err
			}
			re := regexp.MustCompile(`(?m)^platform\s*=.*$`)
			if !re.Match(ini) {
				return errors.New("platformio.ini enthält keine platform-Zeile")
			}
			conf := filepath.Join(root, "platformio-server.ini")
			if err := os.WriteFile(conf, re.ReplaceAll(ini, []byte("platform = "+platform)), 0o644); err != nil {
				return err
			}
			args = append(args, "--project-conf", conf)
			appendBuildLog("Plattform festgelegt: " + platform)
		}
		if err := runBuildCmd(ctx, src, env, pio, args...); err != nil {
			return fmt.Errorf("Bauen fehlgeschlagen (Platine %s, %s) - siehe Protokoll: %w", v.Board, v.Mic, err)
		}
		img, err := os.ReadFile(filepath.Join(work, "esp32dev", "firmware.bin"))
		if err != nil {
			return fmt.Errorf("firmware.bin fehlt: %w", err)
		}
		if !strings.Contains(string(img), "~FWID:schiessstand:"+main.Version+";") {
			return fmt.Errorf("Image enthält nicht die Kennung der Version %s", main.Version)
		}
		sum := sha256.Sum256(img)
		im := fwImage{Name: fwImageName(main.Version, main.SHA, v.Board, v.Mic), Version: main.Version, SHA: main.SHA,
			Board: v.Board, MicLayout: v.Mic, Size: len(img), SHA256: hex.EncodeToString(sum[:]),
			Built: time.Now().Format(time.RFC3339)}
		bin := filepath.Join(root, "bin", im.Name)
		if err := os.WriteFile(bin, img, 0o644); err != nil {
			return err
		}
		meta, _ := json.MarshalIndent(im, "", "  ")
		if err := os.WriteFile(strings.TrimSuffix(bin, ".bin")+".json", meta, 0o644); err != nil {
			return err
		}
		appendBuildLog(fmt.Sprintf("Image %s (%d Bytes)", im.Name, im.Size))
	}
	return nil
}

// ── OTA-Auftraege je Stand ──────────────────────────────────────────────────

type fwOTA struct {
	Job     otaJobInfo `json:"job"`
	LaneNo  int        `json:"lane_no"`
	State   string     `json:"state"` // pending | uploading | confirming | done | failed
	Message string     `json:"message"`
	Written int        `json:"written"`
	Created time.Time  `json:"created"`
	Updated time.Time  `json:"updated"`
	From    string     `json:"from"`
}

type otaJobInfo struct {
	ID      string `json:"id"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	Size    int    `json:"size"`
	Version string `json:"version"`
}

var (
	otaMu   sync.Mutex
	otaJobs = map[int]*fwOTA{}
)

func otaActive(o *fwOTA) bool {
	return o != nil && o.State != "done" && o.State != "failed"
}

// otaExpire: Auftrag, den der Stand-PC nicht abholt bzw. zu dem keine
// Rueckmeldung mehr kommt, als fehlgeschlagen markieren.
func otaExpire(o *fwOTA) {
	if !otaActive(o) {
		return
	}
	limit := 6 * time.Minute
	if o.State == "pending" {
		limit = 90 * time.Second
	}
	if time.Since(o.Updated) > limit {
		if o.State == "pending" {
			o.Message = "Stand-PC hat den Auftrag nicht abgeholt (Stand-PC zu alt oder nicht erreichbar?)"
		} else {
			o.Message = "keine Rückmeldung mehr vom Stand-PC – das Gerät springt ohne Bestätigung nach 3 Minuten auf die bisherige Firmware zurück. Letzter Stand: " + o.Message
		}
		o.State = "failed"
	}
}

func randomID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (a *APIServer) laneBusy(ctx context.Context, laneNo int) bool {
	var busy bool
	a.store.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM sessions s JOIN lanes l ON l.id = s.lane_id
		               WHERE l.lane_no=$1 AND s.status IN ('assigned','sighting','match','paused'))`, laneNo).Scan(&busy)
	return busy
}

// ── HTTP ────────────────────────────────────────────────────────────────────

// fwReleaseSettings: Firmware-Angaben aus der installierten release.json.
// Normalerweise legt die platformio.ini des Firmware-Repositorys die
// Plattform fest (seit Commit 352bcc2: pioarduino 55.03.311). Nur als
// Notbehelf kann firmware_platform in release.json sie ueberschreiben.
func fwReleaseSettings() (repo, platform string) {
	repo = firmwareRepoDefault
	if d := installDir(); d != "" {
		var r struct {
			FirmwareRepo     string `json:"firmware_repo"`
			FirmwarePlatform string `json:"firmware_platform"`
		}
		if b, err := os.ReadFile(filepath.Join(d, "release.json")); err == nil && json.Unmarshal(b, &r) == nil {
			if r.FirmwareRepo != "" {
				repo = r.FirmwareRepo
			}
			platform = r.FirmwarePlatform
		}
	}
	return repo, platform
}

func firmwareRepo() string {
	r, _ := fwReleaseSettings()
	return r
}

// GET /api/firmware/status[?refresh=1]
func (a *APIServer) getFirmwareStatus(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	ctx := r.Context()
	main := fetchFirmwareMain(ctx, firmwareRepo(), r.URL.Query().Get("refresh") == "1")
	fwBuild.mu.Lock()
	build := map[string]any{"running": fwBuild.Running, "step": fwBuild.Step, "error": fwBuild.Error,
		"started": fwBuild.Started, "finished": fwBuild.Finished, "version": fwBuild.Version, "commit": fwBuild.SHA}
	fwBuild.mu.Unlock()
	var logTail []string
	if b, err := os.ReadFile(filepath.Join(firmwareBuildRoot(), "build.log")); err == nil {
		lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
		if len(lines) > 300 {
			lines = lines[len(lines)-300:]
		}
		logTail = lines
	}

	type devRow struct {
		updateDevice
		OTACapable bool      `json:"ota_capable"`
		Image      *fwImage  `json:"image,omitempty"`  // neuestes passendes Image
		Images     []fwImage `json:"images,omitempty"` // alle passenden (Up-/Downgrade)
		Current    bool      `json:"current"`          // Geraet hat bereits die Version des Images
		Busy       bool      `json:"busy"`             // Stand belegt
		OTA        *fwOTA    `json:"ota,omitempty"`
		Hint       string    `json:"hint,omitempty"`
	}
	devs := a.updateDevices(ctx, nil)
	rows := make([]devRow, 0, len(devs))
	otaMu.Lock()
	for _, d := range devs {
		row := devRow{updateDevice: d}
		row.OTACapable = d.Firmware != "" && cmpSemver(d.Firmware, firmwareMinOTA) >= 0
		if d.Board != "" && d.MicLayout != "" {
			row.Image = imageFor(d.Board, d.MicLayout)
			row.Images = imagesFor(d.Board, d.MicLayout)
		}
		row.Current = row.Image != nil && row.Image.Version == d.Firmware
		row.Busy = a.laneBusy(ctx, d.LaneNo)
		if o := otaJobs[d.LaneNo]; o != nil {
			otaExpire(o)
			c := *o
			row.OTA = &c
		}
		switch {
		case d.Firmware == "":
		case !row.OTACapable:
			row.Hint = "Firmware vor " + firmwareMinOTA + " – einmalig per USB aktualisieren, danach per Update-Kachel"
		case d.Board == "" || d.MicLayout == "":
			row.Hint = "Platine/Mikrofon-Anordnung noch nicht gemeldet (Stand-PC aktualisieren bzw. Gerät neu verbinden)"
		case row.Image == nil:
			row.Hint = "noch kein Image für Platine " + d.Board + " / " + d.MicLayout + " gebaut"
		}
		rows = append(rows, row)
	}
	otaMu.Unlock()
	return map[string]any{"main": main, "build": build, "build_log": logTail, "images": listFirmwareImages(),
		"devices": rows, "min_ota": firmwareMinOTA}, nil
}

// POST /api/firmware/build - neuesten Stand von main bauen, fuer alle
// gemeldeten Platinen/Mikrofon-Anordnungen (ohne Geraete: Platine 1.0, angled).
func (a *APIServer) postFirmwareBuild(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	main := fetchFirmwareMain(r.Context(), firmwareRepo(), true)
	if main.Error != "" || main.SHA == "" || main.Version == "" {
		return nil, errBadRequest("Firmware-Stand nicht ermittelbar: " + main.Error)
	}
	seen := map[fwVariant]bool{}
	var variants []fwVariant
	for _, d := range a.updateDevices(r.Context(), nil) {
		v := fwVariant{d.Board, d.MicLayout}
		if fwVariantRe.MatchString(v.Board) && fwMicRe.MatchString(v.Mic) && !seen[v] {
			seen[v] = true
			variants = append(variants, v)
		}
	}
	if len(variants) == 0 {
		variants = []fwVariant{{"1.0", "angled"}}
	}
	if err := startFirmwareBuild(main, variants); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "variants": variants}, nil
}

// POST /api/firmware/ota {lane_no}
func (a *APIServer) postFirmwareOTA(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		LaneNo int    `json:"lane_no"`
		Image  string `json:"image"` // gewaehltes Image (leer = neuestes)
	}](r)
	if err != nil || body.LaneNo <= 0 {
		return nil, errBadRequest("ungültiger Stand")
	}
	ctx := r.Context()
	if a.laneBusy(ctx, body.LaneNo) {
		return nil, errBadRequest("Der Stand ist belegt - erst freigeben (während eines Firmware-Updates kann nicht geschossen werden).")
	}
	var dev *updateDevice
	for _, d := range a.updateDevices(ctx, nil) {
		if d.LaneNo == body.LaneNo {
			c := d
			dev = &c
		}
	}
	switch {
	case dev == nil || !dev.Reachable:
		return nil, errBadRequest("Stand-PC nicht erreichbar.")
	case dev.Firmware == "":
		return nil, errBadRequest("Kein Gerät verbunden.")
	case cmpSemver(dev.Firmware, firmwareMinOTA) < 0:
		return nil, errBadRequest("Firmware " + dev.Firmware + " kann noch kein OTA - einmalig per USB auf mindestens " + firmwareMinOTA + " bringen.")
	case dev.Board == "" || dev.MicLayout == "":
		return nil, errBadRequest("Platine/Mikrofon-Anordnung des Geräts unbekannt.")
	}
	im := imageFor(dev.Board, dev.MicLayout)
	if body.Image != "" {
		im = nil
		for _, c := range imagesFor(dev.Board, dev.MicLayout) {
			if c.Name == body.Image {
				c := c
				im = &c
			}
		}
		if im == nil {
			return nil, errBadRequest("Das gewählte Image passt nicht zu Platine " + dev.Board + " / " + dev.MicLayout + " dieses Geräts.")
		}
	}
	if im == nil {
		return nil, errBadRequest("Für Platine " + dev.Board + " / " + dev.MicLayout + " ist noch kein Image gebaut.")
	}
	otaMu.Lock()
	defer otaMu.Unlock()
	if o := otaJobs[body.LaneNo]; o != nil {
		otaExpire(o)
		if otaActive(o) {
			return nil, errBadRequest("Für diesen Stand läuft bereits ein Firmware-Update.")
		}
	}
	now := time.Now()
	otaJobs[body.LaneNo] = &fwOTA{
		Job:    otaJobInfo{ID: randomID(), URL: "/api/firmware/bin/" + im.Name, SHA256: im.SHA256, Size: im.Size, Version: im.Version},
		LaneNo: body.LaneNo, State: "pending", Message: "wartet auf den Stand-PC", Created: now, Updated: now, From: dev.Firmware,
	}
	return map[string]any{"ok": true, "version": im.Version}, nil
}

// GET /api/lanes/{no}/ota-job (Stand-PC)
func (a *APIServer) getLaneOTAJob(w http.ResponseWriter, r *http.Request) (any, error) {
	no, _ := strconv.Atoi(r.PathValue("no"))
	otaMu.Lock()
	defer otaMu.Unlock()
	if o := otaJobs[no]; o != nil {
		otaExpire(o)
		if o.State == "pending" {
			return o.Job, nil
		}
	}
	return map[string]any{}, nil
}

// POST /api/lanes/{no}/ota-status (Stand-PC)
func (a *APIServer) postLaneOTAStatus(w http.ResponseWriter, r *http.Request) (any, error) {
	no, _ := strconv.Atoi(r.PathValue("no"))
	body, err := decodeBody[struct {
		ID      string `json:"id"`
		State   string `json:"state"`
		Written int    `json:"written"`
		Message string `json:"message"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungültiger Body")
	}
	otaMu.Lock()
	defer otaMu.Unlock()
	o := otaJobs[no]
	if o == nil || o.Job.ID != body.ID {
		return nil, errBadRequest("unbekannter Auftrag")
	}
	switch body.State {
	case "uploading", "confirming", "done", "failed":
		o.State = body.State
	}
	o.Written, o.Message, o.Updated = body.Written, body.Message, time.Now()
	return map[string]any{"ok": true}, nil
}

// GET /api/firmware/bin/{name} (Stand-PC)
func (a *APIServer) getFirmwareBin(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !fwImageNameRe.MatchString(name) {
		http.Error(w, "ungültiger Name", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeFile(w, r, filepath.Join(firmwareBuildRoot(), "bin", name))
}
