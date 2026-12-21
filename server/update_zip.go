// ============================================================================
// update_zip.go – Update aus einer ZIP-Datei (Update-Kachel).
//
// Statt eines Tags von GitHub kann ein Archiv hochgeladen werden, z.B. über
// GitHub „Code → Download ZIP“ vom aktuellen Stand (main), auch wenn dieser
// noch nicht als Version getaggt ist. Der Server prueft das Archiv (Aufbau,
// release.json, Version), legt es als upload.zip im Verzeichnis des
// Update-Dienstes ab und stellt dann einen Auftrag action=zip ein. Der Dienst
// (update/schiessstand-update.sh) sichert wie beim normalen Update zuerst
// Datenbank und Programme (Rueckkehr-Punkt) und installiert dann aus dem ZIP.
//
// GitHub schreibt den Commit (SHA) als Kommentar in das ZIP; er wird
// angezeigt und nach der Installation in release-source.json vermerkt, damit
// ein ungetaggter Stand erkennbar bleibt.
// ============================================================================
package main

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	updateZipMaxUpload   = 300 << 20 // 300 MB (Repository-ZIP etwa 15 MB)
	updateZipMaxUnpacked = 2 << 30   // 2 GB entpackt
)

var commitRe = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// updateZipInfo: Ergebnis der Pruefung, gespeichert als upload.json.
type updateZipInfo struct {
	Datei     string         `json:"datei"` // Originalname
	Groesse   int64          `json:"groesse"`
	Version   string         `json:"version"`
	Commit    string         `json:"commit,omitempty"` // aus dem ZIP-Kommentar (GitHub)
	Prefix    string         `json:"prefix,omitempty"` // Oberverzeichnis im Archiv
	Hochgel   time.Time      `json:"hochgeladen"`
	Release   *releaseFile   `json:"-"`
	Changelog []releaseEntry `json:"changelog,omitempty"`
}

// installedSource: release-source.json im Programmverzeichnis (vom Update-Dienst geschrieben).
type installedSource struct {
	Art         string `json:"art"` // tag | zip
	Version     string `json:"version"`
	Commit      string `json:"commit,omitempty"`
	Datei       string `json:"datei,omitempty"`
	Installiert string `json:"installiert,omitempty"`
}

func readInstalledSource(dir string) *installedSource {
	if dir == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(dir, "release-source.json"))
	if err != nil {
		return nil
	}
	var s installedSource
	if json.Unmarshal(b, &s) != nil {
		return nil
	}
	return &s
}

// validateUpdateZip prueft ein Programm-Archiv: genau ein Oberverzeichnis
// (oder keins), keine Pfade ausserhalb, die noetigen Dateien, lesbare
// release.json mit Versionsnummer.
func validateUpdateZip(file string) (*updateZipInfo, error) {
	zr, err := zip.OpenReader(file)
	if err != nil {
		return nil, errors.New("keine gültige ZIP-Datei")
	}
	defer zr.Close()
	if len(zr.File) == 0 {
		return nil, errors.New("ZIP-Datei ist leer")
	}

	// gemeinsames Oberverzeichnis (GitHub: <repo>-<ref>/)
	prefix := ""
	if i := strings.Index(zr.File[0].Name, "/"); i > 0 {
		prefix = zr.File[0].Name[:i+1]
	}
	var total uint64
	byName := map[string]*zip.File{}
	for _, f := range zr.File {
		n := f.Name
		if strings.Contains(n, "\\") || strings.HasPrefix(n, "/") {
			return nil, fmt.Errorf("unzulässiger Pfad im Archiv: %s", n)
		}
		for _, p := range strings.Split(n, "/") {
			if p == ".." {
				return nil, fmt.Errorf("unzulässiger Pfad im Archiv: %s", n)
			}
		}
		if prefix != "" && !strings.HasPrefix(n, prefix) {
			prefix = ""
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("symbolischer Link im Archiv nicht erlaubt: %s", n)
		}
		total += f.UncompressedSize64
		byName[n] = f
	}
	if total > updateZipMaxUnpacked {
		return nil, errors.New("Archiv entpackt zu groß")
	}
	// prefix gilt nur, wenn wirklich alle Eintraege darunter liegen
	if prefix != "" {
		for _, f := range zr.File {
			if !strings.HasPrefix(f.Name, prefix) {
				prefix = ""
				break
			}
		}
	}
	for _, need := range []string{"release.json", "install.sh", "server/go.mod", "standpc/go.mod", "update/schiessstand-update.sh"} {
		if byName[prefix+need] == nil {
			return nil, fmt.Errorf("Archiv enthält kein Schießstand-Programm (%s fehlt) – bitte die ZIP-Datei des Repositorys verwenden", need)
		}
	}
	rc, err := byName[prefix+"release.json"].Open()
	if err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(rc, 4<<20))
	rc.Close()
	if err != nil {
		return nil, err
	}
	var rel releaseFile
	if err := json.Unmarshal(b, &rel); err != nil {
		return nil, fmt.Errorf("release.json im Archiv nicht lesbar: %v", err)
	}
	v := strings.TrimPrefix(strings.TrimSpace(rel.Version), "v")
	if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(v) {
		return nil, fmt.Errorf("release.json im Archiv ohne gültige Versionsnummer (%q)", rel.Version)
	}
	info := &updateZipInfo{Version: v, Prefix: strings.TrimSuffix(prefix, "/"), Release: &rel}
	if c := strings.ToLower(strings.TrimSpace(zr.Comment)); commitRe.MatchString(c) {
		info.Commit = c
	}
	return info, nil
}

func updateZipPaths() (zipFile, infoFile string) {
	return filepath.Join(updateStateDir, "upload.zip"), filepath.Join(updateStateDir, "upload.json")
}

// readUploadedZip: abgelegtes Archiv samt Pruefergebnis (nil = keins).
func readUploadedZip() *updateZipInfo {
	zf, jf := updateZipPaths()
	if _, err := os.Stat(zf); err != nil {
		return nil
	}
	b, err := os.ReadFile(jf)
	if err != nil {
		return nil
	}
	var info updateZipInfo
	if json.Unmarshal(b, &info) != nil {
		return nil
	}
	return &info
}

// zipStatus: Angaben zum hochgeladenen Archiv fuer GET /api/update/status.
func zipStatus(installed string) map[string]any {
	info := readUploadedZip()
	if info == nil {
		return nil
	}
	cmp := cmpSemver(info.Version, installed)
	res := map[string]any{"datei": info.Datei, "groesse": info.Groesse, "version": info.Version,
		"commit": info.Commit, "hochgeladen": info.Hochgel, "changelog": info.Changelog,
		"vergleich": cmp, "installierbar": installed == "" || cmp >= 0}
	for _, e := range info.Changelog {
		if e.Version == info.Version {
			res["firmware"] = e.Firmware
		}
	}
	if installed != "" && cmp < 0 {
		res["hinweis"] = "Das Archiv enthält eine ältere Version (" + info.Version + ") als installiert (" + installed +
			"). Zurück zu einer früheren Version geht über die Rückkehr-Punkte."
	}
	return res
}

func installedVersion() string {
	if dir := installDir(); dir != "" {
		if r, err := readReleaseFile(filepath.Join(dir, "release.json")); err == nil {
			return r.Version
		}
	}
	return ""
}

// POST /api/update/upload (multipart, Feld "file"): Archiv pruefen und ablegen.
func (a *APIServer) postUpdateUpload(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	if _, err := os.Stat(updateStateDir); err != nil {
		return nil, errBadRequest("Der Update-Dienst ist auf diesem Rechner nicht eingerichtet (einmalig mit install.sh installieren).")
	}
	_, st, _ := readUpdaterStatus()
	if updaterBusy(st) || pendingRequest() {
		return nil, errBadRequest("Es läuft bereits ein Update bzw. eine Rückkehr.")
	}
	r.Body = http.MaxBytesReader(w, r.Body, updateZipMaxUpload)
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, errBadRequest("Datei-Upload erwartet")
	}
	var part interface {
		io.Reader
		FileName() string
		FormName() string
	}
	for {
		p, err := mr.NextPart()
		if err != nil {
			return nil, errBadRequest("Kein Datei-Feld 'file'")
		}
		if p.FormName() == "file" {
			part = p
			break
		}
	}
	name := path.Base(strings.ReplaceAll(part.FileName(), "\\", "/"))
	if !strings.HasSuffix(strings.ToLower(name), ".zip") {
		return nil, errBadRequest("Bitte eine ZIP-Datei wählen")
	}
	zf, jf := updateZipPaths()
	tmp := zf + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o664)
	if err != nil {
		return nil, fmt.Errorf("Archiv nicht speicherbar: %w", err)
	}
	n, err := io.Copy(out, part)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return nil, errBadRequest("Datei zu groß (höchstens 300 MB)")
		}
		return nil, fmt.Errorf("Upload abgebrochen: %w", err)
	}
	info, err := validateUpdateZip(tmp)
	if err != nil {
		os.Remove(tmp)
		return nil, errBadRequest(err.Error())
	}
	info.Datei, info.Groesse, info.Hochgel = name, n, time.Now()
	installed := installedVersion()
	for _, e := range info.Release.Releases {
		if installed == "" || cmpSemver(e.Version, installed) >= 0 {
			info.Changelog = append(info.Changelog, e)
		}
	}
	b, _ := json.MarshalIndent(info, "", "  ")
	if err := os.WriteFile(jf, b, 0o664); err != nil {
		os.Remove(tmp)
		return nil, fmt.Errorf("upload.json nicht schreibbar: %w", err)
	}
	if err := os.Rename(tmp, zf); err != nil {
		return nil, err
	}
	return zipStatus(installed), nil
}

// DELETE /api/update/upload: abgelegtes Archiv verwerfen.
func (a *APIServer) deleteUpdateUpload(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	_, st, _ := readUpdaterStatus()
	if updaterBusy(st) || pendingRequest() {
		return nil, errBadRequest("Es läuft gerade ein Update.")
	}
	zf, jf := updateZipPaths()
	os.Remove(zf)
	os.Remove(jf)
	return map[string]any{"ok": true}, nil
}

// POST /api/update/start-zip: Update aus dem abgelegten Archiv.
func (a *APIServer) postUpdateStartZip(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	info := readUploadedZip()
	if info == nil {
		return nil, errBadRequest("Es ist keine ZIP-Datei hochgeladen.")
	}
	zf, _ := updateZipPaths()
	// erneut pruefen (Datei koennte inzwischen ersetzt worden sein)
	chk, err := validateUpdateZip(zf)
	if err != nil {
		return nil, errBadRequest(err.Error())
	}
	if chk.Version != info.Version {
		return nil, errBadRequest("Archiv wurde verändert – bitte erneut hochladen.")
	}
	if inst := installedVersion(); inst != "" && cmpSemver(chk.Version, inst) < 0 {
		return nil, errBadRequest("Das Archiv enthält eine ältere Version als installiert – bitte die Rückkehr-Punkte verwenden.")
	}
	// der installierte Update-Dienst muss Auftraege aus ZIP kennen (ab dieser Version)
	if b, err := os.ReadFile("/usr/local/sbin/schiessstand-update"); err == nil && !strings.Contains(string(b), "do_update zip") {
		return nil, errBadRequest("Der installierte Update-Dienst ist älter und kennt Updates aus ZIP noch nicht. " +
			"Einmalig über ein Update von GitHub oder mit sudo ./install.sh aus dem entpackten Archiv aktualisieren.")
	}
	lines := []string{"action=zip", "version=" + chk.Version}
	if chk.Commit != "" {
		lines = append(lines, "commit="+chk.Commit)
	}
	if err := writeUpdateRequest(lines...); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}
