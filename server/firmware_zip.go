// ============================================================================
// firmware_zip.go – gebaute Firmware-Images (Update-Kachel) herunterladen,
// hochladen und loeschen.
//
// Ein Image besteht aus <name>.bin und <name>.json (Version, Commit,
// Platine, Mikrofon-Anordnung, Groesse, SHA-256 - siehe fwImage). Beides
// steckt im ZIP, dazu eine LIESMICH.txt. Beim Hochladen wird jedes
// .json/.bin-Paar im ZIP geprueft (Name passt zu den Angaben, Groesse und
// SHA-256 stimmen, Image traegt die Versionskennung ~FWID:schiessstand:<v>;)
// und danach wie ein selbst gebautes Image behandelt - so laesst sich eine
// Firmware von einem anderen Server uebernehmen, ohne sie hier zu bauen.
// ============================================================================
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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

// fwZipMaxUpload: ein Image ist ~1 MB, ein ZIP mit mehreren Varianten
// bleibt weit darunter.
const fwZipMaxUpload = 32 << 20

func fwImageByName(name string) *fwImage {
	for _, im := range listFirmwareImages() {
		if im.Name == name {
			c := im
			return &c
		}
	}
	return nil
}

// GET /api/firmware/images/{name}/zip
func (a *APIServer) getFirmwareImageZip(w http.ResponseWriter, r *http.Request) {
	if _, err := a.requireAdmin(w, r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	name := r.PathValue("name")
	im := fwImageByName(name)
	if !fwImageNameRe.MatchString(name) || im == nil {
		http.Error(w, "Image nicht gefunden", http.StatusNotFound)
		return
	}
	dir := filepath.Join(firmwareBuildRoot(), "bin")
	bin, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	meta, _ := json.MarshalIndent(im, "", "  ")
	base := strings.TrimSuffix(name, ".bin")
	readme := fmt.Sprintf(`Firmware der Messplatine – Schießstand

Version:            %s
Commit:             %s
Platine:            %s
Mikrofon-Anordnung: %s
Gebaut:             %s
Größe:              %d Bytes
SHA-256:            %s

%s.bin  – Image für die Übertragung per OTA (ab Firmware %s)
%s.json – Angaben zum Image (für das Hochladen nötig)

Hochladen: Update-Kachel → Firmware der Messplatinen aktualisieren →
„Image hochladen (ZIP)“. Danach steht die Version bei allen Ständen mit
passender Platine und Mikrofon-Anordnung zur Auswahl.
`, im.Version, im.SHA, im.Board, im.MicLayout, im.Built, im.Size, im.SHA256, base, firmwareMinOTA, base)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range []struct {
		name string
		data []byte
	}{{name, bin}, {base + ".json", meta}, {"LIESMICH.txt", []byte(readme)}} {
		hdr := &zip.FileHeader{Name: f.name, Method: zip.Deflate, Modified: time.Now()}
		fw, err := zw.CreateHeader(hdr)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		fw.Write(f.data)
	}
	if err := zw.Close(); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+base+`.zip"`)
	w.Write(buf.Bytes())
}

// POST /api/firmware/images/upload (multipart, Feld "file" = ZIP)
func (a *APIServer) postFirmwareImageUpload(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	r.Body = http.MaxBytesReader(w, r.Body, fwZipMaxUpload)
	file, _, err := r.FormFile("file")
	if err != nil {
		return nil, errBadRequest("ZIP-Datei erwartet (Feld 'file', höchstens 32 MB)")
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		return nil, errBadRequest("Upload abgebrochen: " + err.Error())
	}
	imgs, err := parseFirmwareZip(data)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(firmwareBuildRoot(), "bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	type result struct {
		Name   string `json:"name"`
		Status string `json:"status"` // neu | vorhanden
	}
	var out []result
	for _, u := range imgs {
		if old := fwImageByName(u.meta.Name); old != nil && old.SHA256 == u.meta.SHA256 {
			out = append(out, result{u.meta.Name, "vorhanden"})
			continue
		}
		binPath := filepath.Join(dir, u.meta.Name)
		if err := writeFileAtomic(binPath, u.bin); err != nil {
			return nil, err
		}
		meta, _ := json.MarshalIndent(u.meta, "", "  ")
		if err := writeFileAtomic(strings.TrimSuffix(binPath, ".bin")+".json", meta); err != nil {
			return nil, err
		}
		appendBuildLog(fmt.Sprintf("Image %s hochgeladen (%d Bytes)", u.meta.Name, u.meta.Size))
		out = append(out, result{u.meta.Name, "neu"})
	}
	return map[string]any{"images": out}, nil
}

type fwUpload struct {
	meta fwImage
	bin  []byte
}

// parseFirmwareZip liest und prueft alle Images im ZIP (Ordner im ZIP
// werden ignoriert, es zaehlt nur der Dateiname).
func parseFirmwareZip(data []byte) ([]fwUpload, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errBadRequest("Keine gültige ZIP-Datei")
	}
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		files[path.Base(f.Name)] = f
	}
	read := func(f *zip.File, max int64) ([]byte, error) {
		if f.UncompressedSize64 > uint64(max) {
			return nil, errBadRequest(f.Name + " ist zu groß")
		}
		rc, err := f.Open()
		if err != nil {
			return nil, errBadRequest(f.Name + ": " + err.Error())
		}
		defer rc.Close()
		return io.ReadAll(io.LimitReader(rc, max+1))
	}
	var out []fwUpload
	for base, f := range files {
		if !strings.HasSuffix(base, ".json") || !strings.HasPrefix(base, "fw-") {
			continue
		}
		raw, err := read(f, 64<<10)
		if err != nil {
			return nil, err
		}
		var im fwImage
		if err := json.Unmarshal(raw, &im); err != nil {
			return nil, errBadRequest(base + ": keine gültigen Angaben (" + err.Error() + ")")
		}
		if err := checkUploadedImageMeta(base, im); err != nil {
			return nil, err
		}
		bf := files[im.Name]
		if bf == nil {
			return nil, errBadRequest(base + ": zugehöriges Image " + im.Name + " fehlt im ZIP")
		}
		bin, err := read(bf, 8<<20)
		if err != nil {
			return nil, err
		}
		if len(bin) != im.Size {
			return nil, errBadRequest(fmt.Sprintf("%s: Größe %d statt %d Bytes", im.Name, len(bin), im.Size))
		}
		sum := sha256.Sum256(bin)
		if hex.EncodeToString(sum[:]) != strings.ToLower(im.SHA256) {
			return nil, errBadRequest(im.Name + ": Prüfsumme (SHA-256) stimmt nicht – Datei beschädigt?")
		}
		if !bytes.Contains(bin, []byte("~FWID:schiessstand:"+im.Version+";")) {
			return nil, errBadRequest(im.Name + ": Image enthält nicht die Kennung der Version " + im.Version)
		}
		im.SHA256 = strings.ToLower(im.SHA256)
		out = append(out, fwUpload{im, bin})
	}
	if len(out) == 0 {
		if f := files["firmware.json"]; f != nil {
			u, err := parseManualFirmware(files, f, read)
			if err != nil {
				return nil, err
			}
			out = append(out, u)
		}
	}
	if len(out) == 0 {
		return nil, errBadRequest("Im ZIP ist kein Firmware-Image: erwartet fw-….bin mit fw-….json (ZIP aus „Herunterladen“) " +
			"oder eine selbst gebaute firmware.bin mit firmware.json")
	}
	return out, nil
}

var fwIDRe = regexp.MustCompile(`~FWID:schiessstand:([0-9]+\.[0-9]+\.[0-9]+);`)

// parseManualFirmware: selbst gebautes Image (z.B. "pio run" am eigenen
// Rechner) - im ZIP genau eine .bin (meist firmware.bin) und firmware.json
// mit {"commit","board","mic_layout"}; "version" ist optional und wird aus
// der Kennung im Image gelesen, Groesse/Pruefsumme/Name berechnet der Server.
func parseManualFirmware(files map[string]*zip.File, jf *zip.File, read func(*zip.File, int64) ([]byte, error)) (fwUpload, error) {
	raw, err := read(jf, 64<<10)
	if err != nil {
		return fwUpload{}, err
	}
	var m struct {
		Version   string `json:"version"`
		Commit    string `json:"commit"`
		Board     string `json:"board"`
		MicLayout string `json:"mic_layout"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return fwUpload{}, errBadRequest("firmware.json: keine gültigen Angaben (" + err.Error() + ")")
	}
	var bf *zip.File
	for base, f := range files {
		if strings.HasSuffix(base, ".bin") {
			if bf != nil {
				return fwUpload{}, errBadRequest("firmware.json: im ZIP darf dann nur eine .bin liegen (firmware.bin)")
			}
			bf = f
		}
	}
	if bf == nil {
		return fwUpload{}, errBadRequest("firmware.json: firmware.bin fehlt im ZIP")
	}
	bin, err := read(bf, 8<<20)
	if err != nil {
		return fwUpload{}, err
	}
	id := fwIDRe.FindSubmatch(bin)
	if id == nil {
		return fwUpload{}, errBadRequest(path.Base(bf.Name) + ": keine Firmware des Schießstands (Kennung ~FWID fehlt) – bootloader/partitions statt firmware.bin?")
	}
	if m.Version == "" {
		m.Version = string(id[1])
	} else if m.Version != string(id[1]) {
		return fwUpload{}, errBadRequest(fmt.Sprintf("firmware.json: Version %s, das Image ist aber %s", m.Version, id[1]))
	}
	sum := sha256.Sum256(bin)
	im := fwImage{Version: m.Version, SHA: strings.ToLower(m.Commit), Board: m.Board, MicLayout: m.MicLayout,
		Size: len(bin), SHA256: hex.EncodeToString(sum[:]), Built: time.Now().Format(time.RFC3339)}
	if len(im.SHA) < 7 || !isHex(im.SHA) {
		return fwUpload{}, errBadRequest("firmware.json: \"commit\" fehlt oder ist kein Git-Commit (mindestens 7 Hex-Zeichen)")
	}
	if !fwVariantRe.MatchString(im.Board) || !fwMicRe.MatchString(im.MicLayout) {
		return fwUpload{}, errBadRequest("firmware.json: \"board\" (z.B. \"1.0\") und \"mic_layout\" (z.B. \"angled\") angeben – sie stecken nicht im Image")
	}
	im.Name = fwImageName(im.Version, im.SHA, im.Board, im.MicLayout)
	if err := checkUploadedImageMeta(strings.TrimSuffix(im.Name, ".bin")+".json", im); err != nil {
		return fwUpload{}, err
	}
	return fwUpload{im, bin}, nil
}

func checkUploadedImageMeta(jsonName string, im fwImage) error {
	switch {
	case !fwImageNameRe.MatchString(im.Name):
		return errBadRequest(jsonName + ": ungültiger Image-Name " + im.Name)
	case strings.TrimSuffix(jsonName, ".json") != strings.TrimSuffix(im.Name, ".bin"):
		return errBadRequest(jsonName + ": passt nicht zu " + im.Name)
	case !fwVariantRe.MatchString(im.Board) || !fwMicRe.MatchString(im.MicLayout):
		return errBadRequest(jsonName + ": Platine/Mikrofon-Anordnung fehlen oder ungültig")
	case len(im.SHA) < 7 || !isHex(im.SHA):
		return errBadRequest(jsonName + ": Commit fehlt oder ungültig")
	case im.Version == "" || cmpSemver(im.Version, firmwareMinOTA) < 0:
		return errBadRequest(fmt.Sprintf("%s: Version %q – per OTA erst ab %s übertragbar", jsonName, im.Version, firmwareMinOTA))
	case im.Name != fwImageName(im.Version, im.SHA, im.Board, im.MicLayout):
		return errBadRequest(jsonName + ": Name passt nicht zu Version/Commit/Platine/Mikrofonen")
	case im.Size <= 0 || len(im.SHA256) != 64 || !isHex(im.SHA256):
		return errBadRequest(jsonName + ": Größe oder Prüfsumme fehlen")
	}
	if _, err := time.Parse(time.RFC3339, im.Built); err != nil {
		return errBadRequest(jsonName + ": Bauzeitpunkt fehlt oder ungültig")
	}
	return nil
}

var hexRe = regexp.MustCompile(`^[0-9a-fA-F]+$`)

func isHex(s string) bool { return hexRe.MatchString(s) }

func writeFileAtomic(p string, data []byte) error {
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// DELETE /api/firmware/images/{name}
func (a *APIServer) deleteFirmwareImage(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	name := r.PathValue("name")
	if !fwImageNameRe.MatchString(name) || fwImageByName(name) == nil {
		return nil, &httpError{code: http.StatusNotFound, msg: "Image nicht gefunden"}
	}
	otaMu.Lock()
	for _, o := range otaJobs {
		otaExpire(o)
		if otaActive(o) && strings.HasSuffix(o.Job.URL, "/"+name) {
			otaMu.Unlock()
			return nil, &httpError{code: http.StatusConflict, msg: fmt.Sprintf("Image wird gerade auf Stand %d übertragen", o.LaneNo)}
		}
	}
	otaMu.Unlock()
	dir := filepath.Join(firmwareBuildRoot(), "bin")
	if err := os.Remove(filepath.Join(dir, name)); err != nil {
		return nil, err
	}
	os.Remove(filepath.Join(dir, strings.TrimSuffix(name, ".bin")+".json"))
	appendBuildLog("Image " + name + " gelöscht")
	return map[string]string{"status": "ok"}, nil
}
