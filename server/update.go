// ============================================================================
// update.go – Update-Kachel: neuere Version auf GitHub suchen, Changelog und
// Firmware-Anforderungen anzeigen, Update bzw. Rueckkehr anstossen.
//
// Versionen: release.json im Repository (Versionsnummer, Changelog, Firmware-
// Anforderungen je Release) und Git-Tags v<major>.<minor>.<patch> auf GitHub
// (oeffentliches Repository, ohne Token). Installiert ist die release.json im
// Programmverzeichnis (neben server/, von install.sh kopiert).
//
// Ausgefuehrt wird ein Update NICHT vom Server selbst (der laeuft ohne
// root-Rechte und wird dabei neu gestartet), sondern vom Dienst
// schiessstand-update (update/schiessstand-update.sh, root): der Server legt
// einen Auftrag in updateStateDir ab, schiessstand-update.path startet den
// Dienst. Dieser sichert immer zuerst die Datenbank und die Programme
// (Rueckkehr-Punkt in <Programmverzeichnis>/update-backups/<id>/) und
// schreibt seinen Fortschritt nach status.json/update.log, was die Kachel hier
// anzeigt.
// ============================================================================
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	updateStateDir    = "/var/lib/schiessstand-update"
	updateCacheTTL    = 10 * time.Minute
	updateHTTPTimeout = 15 * time.Second
)

// releaseFile: Aufbau von release.json.
type releaseFile struct {
	Repo     string         `json:"repo"`
	Version  string         `json:"version"`
	Releases []releaseEntry `json:"releases"`
}

type releaseEntry struct {
	Version     string          `json:"version"`
	Datum       string          `json:"datum"`
	Aenderungen []string        `json:"aenderungen"`
	Firmware    releaseFirmware `json:"firmware"`
}

type releaseFirmware struct {
	Min        string            `json:"min"`
	Empfohlen  string            `json:"empfohlen"`
	Hinweis    string            `json:"hinweis"`
	Funktionen []releaseFunktion `json:"funktionen"`
}

type releaseFunktion struct {
	Ab       string `json:"ab"`
	Funktion string `json:"funktion"`
}

// ── Versionsnummern ─────────────────────────────────────────────────────────

var semverRe = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)`)

func parseSemver(s string) ([3]int, bool) {
	m := semverRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return [3]int{}, false
	}
	var v [3]int
	for i := 0; i < 3; i++ {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return v, true
}

// cmpSemver: -1/0/1; nicht lesbare Versionen gelten als kleiner.
func cmpSemver(a, b string) int {
	va, oka := parseSemver(a)
	vb, okb := parseSemver(b)
	switch {
	case !oka && !okb:
		return 0
	case !oka:
		return -1
	case !okb:
		return 1
	}
	for i := 0; i < 3; i++ {
		if va[i] != vb[i] {
			if va[i] < vb[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

// ── installierte Version ────────────────────────────────────────────────────

// installDir: Programmverzeichnis (enthaelt server/, standpc/, release.json).
func installDir() string {
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(filepath.Dir(exe))
		if _, err := os.Stat(filepath.Join(d, "release.json")); err == nil {
			return d
		}
	}
	if wd, err := os.Getwd(); err == nil {
		for _, d := range []string{filepath.Dir(wd), wd} {
			if _, err := os.Stat(filepath.Join(d, "release.json")); err == nil {
				return d
			}
		}
	}
	return ""
}

func readReleaseFile(path string) (*releaseFile, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var r releaseFile
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &r, nil
}

// ── GitHub ──────────────────────────────────────────────────────────────────

type remoteInfo struct {
	Latest  string       `json:"latest"`
	Release *releaseFile `json:"-"`
	Error   string       `json:"error,omitempty"`
	Checked time.Time    `json:"checked"`
}

var (
	remoteMu    sync.Mutex
	remoteCache *remoteInfo
)

func httpGetJSON(ctx context.Context, url string, v any) error {
	ctx, cancel := context.WithTimeout(ctx, updateHTTPTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "schiessstand-update")
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("%s: HTTP %d %s", url, resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(v)
}

// fetchRemote: hoechster Tag v<x.y.z> und dessen release.json.
func fetchRemote(ctx context.Context, repo string, force bool) *remoteInfo {
	remoteMu.Lock()
	defer remoteMu.Unlock()
	if !force && remoteCache != nil && time.Since(remoteCache.Checked) < updateCacheTTL {
		return remoteCache
	}
	info := &remoteInfo{Checked: time.Now()}
	defer func() { remoteCache = info }()

	var tags []struct {
		Name string `json:"name"`
	}
	if err := httpGetJSON(ctx, "https://api.github.com/repos/"+repo+"/tags?per_page=100", &tags); err != nil {
		info.Error = "GitHub nicht erreichbar: " + err.Error()
		return info
	}
	for _, t := range tags {
		if !strings.HasPrefix(t.Name, "v") {
			continue
		}
		if _, ok := parseSemver(t.Name); ok && cmpSemver(t.Name, info.Latest) > 0 {
			info.Latest = strings.TrimPrefix(t.Name, "v")
		}
	}
	if info.Latest == "" {
		info.Error = "Auf GitHub gibt es noch keine Version (Tag v<x.y.z>)."
		return info
	}
	var rel releaseFile
	if err := httpGetJSON(ctx, "https://raw.githubusercontent.com/"+repo+"/v"+info.Latest+"/release.json", &rel); err != nil {
		info.Error = "release.json der Version " + info.Latest + " nicht lesbar: " + err.Error()
		return info
	}
	info.Release = &rel
	return info
}

// ── Geraete (Firmware) ──────────────────────────────────────────────────────

type updateDevice struct {
	LaneNo    int      `json:"lane_no"`
	Name      string   `json:"name,omitempty"`
	Reachable bool     `json:"reachable"`
	Connected bool     `json:"connected"`
	Firmware  string   `json:"firmware,omitempty"`
	Board     string   `json:"board,omitempty"`      // Platinenlayout (status.board)
	MicLayout string   `json:"mic_layout,omitempty"` // Mikrofon-Anordnung (config.mic_layout)
	Transport string   `json:"transport,omitempty"`
	Level     string   `json:"level"`             // ok | hinweis | fehler | unbekannt
	Missing   []string `json:"missing,omitempty"` // Funktionen, die diese Firmware nicht hat
	Note      string   `json:"note,omitempty"`
}

func (a *APIServer) updateDevices(ctx context.Context, fw *releaseFirmware) []updateDevice {
	rows, err := a.store.pool.Query(ctx, `
		SELECT lane_no, COALESCE(name,''), COALESCE(standpc_url,'')
		FROM lanes WHERE active AND NOT virtual ORDER BY lane_no`)
	if err != nil {
		return nil
	}
	var out []updateDevice
	var urls []string
	for rows.Next() {
		var d updateDevice
		var url string
		if rows.Scan(&d.LaneNo, &d.Name, &url) == nil {
			out = append(out, d)
			urls = append(urls, strings.TrimRight(url, "/"))
		}
	}
	rows.Close()

	var wg sync.WaitGroup
	client := standpcHTTPClient(3 * time.Second)
	for i := range out {
		if urls[i] == "" {
			out[i].Level, out[i].Note = "unbekannt", "Stand-PC hat sich noch nicht gemeldet"
			continue
		}
		wg.Add(1)
		go func(d *updateDevice, url string) {
			defer wg.Done()
			resp, err := client.Get(url + "/device")
			if err != nil {
				d.Level, d.Note = "unbekannt", "Stand-PC nicht erreichbar"
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				d.Level, d.Note = "unbekannt", "Stand-PC zu alt für die Abfrage (vor Version 0.9.9)"
				return
			}
			var info struct {
				Firmware        string `json:"firmware"`
				Board           string `json:"board"`
				MicLayout       string `json:"mic_layout"`
				Connected       bool   `json:"connected"`
				TransportActive string `json:"transport_active"`
			}
			json.NewDecoder(resp.Body).Decode(&info)
			d.Reachable, d.Connected, d.Firmware, d.Transport = true, info.Connected, info.Firmware, info.TransportActive
			d.Board, d.MicLayout = info.Board, info.MicLayout
		}(&out[i], urls[i])
	}
	wg.Wait()

	for i := range out {
		d := &out[i]
		if !d.Reachable {
			continue
		}
		if d.Firmware == "" {
			d.Level, d.Note = "unbekannt", "kein Gerät verbunden bzw. Firmware noch nicht gemeldet"
			continue
		}
		d.Level = "ok"
		if fw == nil {
			continue
		}
		for _, f := range fw.Funktionen {
			if cmpSemver(d.Firmware, f.Ab) < 0 {
				d.Missing = append(d.Missing, f.Funktion+" (ab "+f.Ab+")")
			}
		}
		switch {
		case fw.Min != "" && cmpSemver(d.Firmware, fw.Min) < 0:
			d.Level, d.Note = "fehler", "Firmware "+d.Firmware+" wird nicht mehr unterstützt (mindestens "+fw.Min+")"
		case fw.Empfohlen != "" && cmpSemver(d.Firmware, fw.Empfohlen) < 0:
			d.Level, d.Note = "hinweis", "empfohlen: "+fw.Empfohlen
		}
	}
	return out
}

// ── Rueckkehr-Punkte und Status des Update-Dienstes ─────────────────────────

type rollbackPoint struct {
	ID              string   `json:"id"`
	Created         string   `json:"created"`
	FromVersion     string   `json:"from_version"`
	ToVersion       string   `json:"to_version"`
	ToCommit        string   `json:"to_commit,omitempty"` // Update aus ZIP: Commit des Archivs
	DBBackup        string   `json:"db_backup"`
	DBBackupExists  bool     `json:"db_backup_exists"`
	NewMigrations   []string `json:"new_migrations"`    // seit dem Rueckkehr-Punkt hinzugekommen
	DBRestoreNeeded bool     `json:"db_restore_needed"` // Rueckkehr spielt die Datenbank-Sicherung zurueck
}

var rollbackIDRe = regexp.MustCompile(`^\d{8}-\d{6}$`)

func (a *APIServer) rollbackPoints(ctx context.Context, dir string) []rollbackPoint {
	root := filepath.Join(dir, "update-backups")
	entries, err := os.ReadDir(root)
	if err != nil {
		return []rollbackPoint{}
	}
	current := map[string]bool{}
	if rows, err := a.store.pool.Query(ctx, `SELECT version FROM schema_migrations`); err == nil {
		for rows.Next() {
			var v string
			if rows.Scan(&v) == nil {
				current[v] = true
			}
		}
		rows.Close()
	}
	out := []rollbackPoint{}
	for _, e := range entries {
		if !e.IsDir() || !rollbackIDRe.MatchString(e.Name()) {
			continue
		}
		var meta struct {
			ID          string `json:"id"`
			Created     string `json:"created"`
			FromVersion string `json:"from_version"`
			ToVersion   string `json:"to_version"`
			ToCommit    string `json:"to_commit"`
			DBBackup    string `json:"db_backup"`
		}
		b, err := os.ReadFile(filepath.Join(root, e.Name(), "meta.json"))
		if err != nil || json.Unmarshal(b, &meta) != nil {
			continue
		}
		p := rollbackPoint{ID: e.Name(), Created: meta.Created, FromVersion: meta.FromVersion,
			ToVersion: meta.ToVersion, ToCommit: meta.ToCommit, DBBackup: filepath.Base(meta.DBBackup), NewMigrations: []string{}}
		if _, err := os.Stat(meta.DBBackup); err == nil {
			p.DBBackupExists = true
		}
		saved := map[string]bool{}
		if f, err := os.Open(filepath.Join(root, e.Name(), "migrations.txt")); err == nil {
			sc := bufio.NewScanner(f)
			for sc.Scan() {
				if l := strings.TrimSpace(sc.Text()); l != "" {
					saved[l] = true
				}
			}
			f.Close()
		}
		for v := range current {
			if !saved[v] {
				p.NewMigrations = append(p.NewMigrations, v)
			}
		}
		sort.Strings(p.NewMigrations)
		p.DBRestoreNeeded = len(p.NewMigrations) > 0
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out
}

func readUpdaterStatus() (installed bool, status map[string]any, logTail []string) {
	if _, err := os.Stat(updateStateDir); err != nil {
		return false, nil, nil
	}
	if b, err := os.ReadFile(filepath.Join(updateStateDir, "status.json")); err == nil {
		json.Unmarshal(b, &status)
	}
	if b, err := os.ReadFile(filepath.Join(updateStateDir, "update.log")); err == nil {
		lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
		if len(lines) > 400 {
			lines = lines[len(lines)-400:]
		}
		logTail = lines
	}
	return true, status, logTail
}

func updaterBusy(status map[string]any) bool {
	if status == nil || status["state"] != "running" {
		return false
	}
	// haengengebliebener Status (Dienst abgebrochen): nach 1 h nicht mehr blockieren
	if s, _ := status["updated"].(string); s != "" {
		if t, err := time.Parse(time.RFC3339, s); err == nil && time.Since(t) > time.Hour {
			return false
		}
	}
	return true
}

func pendingRequest() bool {
	_, err := os.Stat(filepath.Join(updateStateDir, "request"))
	return err == nil
}

// ── HTTP ────────────────────────────────────────────────────────────────────

// GET /api/update/status[?refresh=1]
func (a *APIServer) getUpdateStatus(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	ctx := r.Context()
	dir := installDir()
	res := map[string]any{"install_dir": dir}
	var local *releaseFile
	if dir != "" {
		var err error
		if local, err = readReleaseFile(filepath.Join(dir, "release.json")); err != nil {
			res["local_error"] = err.Error()
		}
	} else {
		res["local_error"] = "release.json im Programmverzeichnis nicht gefunden (Installation vor Version 0.9.9?)"
	}
	installed := ""
	repo := "boeslh/elektronischer-schiessstand"
	if local != nil {
		installed = local.Version
		if local.Repo != "" {
			repo = local.Repo
		}
	}
	res["installed"] = installed
	res["repo"] = repo
	res["installed_source"] = readInstalledSource(dir)
	res["zip"] = zipStatus(installed)

	if r.URL.Query().Get("only") != "progress" {
		remote := fetchRemote(ctx, repo, r.URL.Query().Get("refresh") == "1")
		res["latest"] = remote.Latest
		res["checked"] = remote.Checked
		if remote.Error != "" {
			res["remote_error"] = remote.Error
		}
		res["update_available"] = remote.Latest != "" && cmpSemver(remote.Latest, installed) > 0
		var changelog []releaseEntry
		var fw *releaseFirmware
		if remote.Release != nil {
			for _, e := range remote.Release.Releases {
				if installed == "" || cmpSemver(e.Version, installed) > 0 {
					changelog = append(changelog, e)
				}
			}
			for _, e := range remote.Release.Releases {
				if e.Version == remote.Latest {
					f := e.Firmware
					fw = &f
				}
			}
		}
		if fw == nil && local != nil {
			for _, e := range local.Releases {
				if e.Version == installed {
					f := e.Firmware
					fw = &f
				}
			}
		}
		res["changelog"] = changelog
		res["firmware"] = fw
		res["devices"] = a.updateDevices(ctx, fw)
	}
	if dir != "" {
		res["rollback_points"] = a.rollbackPoints(ctx, dir)
	}
	inst, st, logTail := readUpdaterStatus()
	res["updater_installed"] = inst
	res["updater_status"] = st
	res["updater_log"] = logTail
	res["busy"] = updaterBusy(st) || pendingRequest()
	return res, nil
}

func writeUpdateRequest(lines ...string) error {
	if _, err := os.Stat(updateStateDir); err != nil {
		return errBadRequest("Der Update-Dienst ist auf diesem Rechner nicht eingerichtet (einmalig mit install.sh ab Version 0.9.9 installieren).")
	}
	_, st, _ := readUpdaterStatus()
	if updaterBusy(st) || pendingRequest() {
		return errBadRequest("Es läuft bereits ein Update bzw. eine Rückkehr.")
	}
	tmp := filepath.Join(updateStateDir, ".request.tmp")
	if err := os.WriteFile(tmp, []byte(strings.Join(lines, "\n")+"\n"), 0o664); err != nil {
		return fmt.Errorf("Auftrag nicht schreibbar: %w", err)
	}
	// atomar umbenennen: schiessstand-update.path reagiert auf "request"
	return os.Rename(tmp, filepath.Join(updateStateDir, "request"))
}

// POST /api/update/start {version}
func (a *APIServer) postUpdateStart(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		Version string `json:"version"`
	}](r)
	if err != nil {
		return nil, errBadRequest("ungültiger Body")
	}
	v := strings.TrimPrefix(strings.TrimSpace(body.Version), "v")
	if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(v) {
		return nil, errBadRequest("ungültige Versionsnummer")
	}
	// nur eine Version, die es auf GitHub gibt (aktueller Stand der Abfrage)
	remoteMu.Lock()
	known := remoteCache != nil && remoteCache.Latest == v
	remoteMu.Unlock()
	if !known {
		return nil, errBadRequest("Version " + v + " ist nicht die neueste auf GitHub - bitte neu prüfen.")
	}
	if err := writeUpdateRequest("action=update", "version="+v); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

// POST /api/update/rollback {id}
func (a *APIServer) postUpdateRollback(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		ID string `json:"id"`
	}](r)
	if err != nil || !rollbackIDRe.MatchString(body.ID) {
		return nil, errBadRequest("ungültiger Rückkehr-Punkt")
	}
	dir := installDir()
	found := false
	for _, p := range a.rollbackPoints(r.Context(), dir) {
		if p.ID == body.ID {
			found = true
			if p.DBRestoreNeeded && !p.DBBackupExists {
				return nil, errBadRequest("Seit dem Update hat sich die Datenbank geändert, die Sicherung " + p.DBBackup + " fehlt aber - Rückkehr nicht möglich.")
			}
		}
	}
	if !found {
		return nil, errors.New("Rückkehr-Punkt nicht gefunden")
	}
	if err := writeUpdateRequest("action=rollback", "id="+body.ID); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}
