package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

func testZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, d := range files {
		w, _ := zw.Create(n)
		w.Write(d)
	}
	zw.Close()
	return buf.Bytes()
}

func TestParseFirmwareZip(t *testing.T) {
	bin := append(bytes.Repeat([]byte{0xE9}, 2000), []byte("~FWID:schiessstand:4.29.1;")...)
	sum := sha256.Sum256(bin)
	im := fwImage{Version: "4.29.1", SHA: "b3d19941d01f80848442962af81f70ac932739aa", Board: "1.0", MicLayout: "angled",
		Size: len(bin), SHA256: hex.EncodeToString(sum[:]), Built: "2026-12-27T13:59:06+01:00"}
	im.Name = fwImageName(im.Version, im.SHA, im.Board, im.MicLayout)
	meta, _ := json.Marshal(im)
	base := strings.TrimSuffix(im.Name, ".bin")

	// Download-ZIP (auch in einem Ordner)
	got, err := parseFirmwareZip(testZip(t, map[string][]byte{"x/" + im.Name: bin, "x/" + base + ".json": meta, "LIESMICH.txt": []byte("x")}))
	if err != nil || len(got) != 1 || got[0].meta.Name != im.Name {
		t.Fatalf("gueltiges ZIP: %v %+v", err, got)
	}
	bad := append([]byte{}, bin...)
	bad[5] ^= 1
	if _, err := parseFirmwareZip(testZip(t, map[string][]byte{im.Name: bad, base + ".json": meta})); err == nil || !strings.Contains(err.Error(), "Prüfsumme") {
		t.Errorf("manipuliertes Image: %v", err)
	}
	if _, err := parseFirmwareZip(testZip(t, map[string][]byte{base + ".json": meta})); err == nil || !strings.Contains(err.Error(), "fehlt") {
		t.Errorf("Image fehlt: %v", err)
	}
	old := im
	old.Version = "4.23.0"
	om, _ := json.Marshal(old)
	if _, err := parseFirmwareZip(testZip(t, map[string][]byte{im.Name: bin, base + ".json": om})); err == nil {
		t.Errorf("Version unter 4.24.0 / Name passt nicht: kein Fehler")
	}
	if _, err := parseFirmwareZip([]byte("kein zip")); err == nil {
		t.Errorf("kein ZIP: kein Fehler")
	}

	// selbst gebaut: firmware.bin + firmware.json, Version aus der Kennung
	man := []byte(`{"commit":"B3D1994","board":"1.0","mic_layout":"angled"}`)
	got, err = parseFirmwareZip(testZip(t, map[string][]byte{"firmware.bin": bin, "firmware.json": man}))
	if err != nil || len(got) != 1 || got[0].meta.Version != "4.29.1" || got[0].meta.Name != "fw-4.29.1-b3d1994-b1_0-angled.bin" || got[0].meta.SHA256 != im.SHA256 {
		t.Fatalf("selbst gebaut: %v %+v", err, got)
	}
	for name, j := range map[string]string{
		"ohne Platine":    `{"commit":"b3d1994","mic_layout":"angled"}`,
		"ohne Commit":     `{"board":"1.0","mic_layout":"angled"}`,
		"falsche Version": `{"version":"4.28.0","commit":"b3d1994","board":"1.0","mic_layout":"angled"}`,
	} {
		if _, err := parseFirmwareZip(testZip(t, map[string][]byte{"firmware.bin": bin, "firmware.json": []byte(j)})); err == nil {
			t.Errorf("selbst gebaut %s: kein Fehler", name)
		}
	}
	if _, err := parseFirmwareZip(testZip(t, map[string][]byte{"firmware.bin": []byte("bootloader"), "firmware.json": man})); err == nil || !strings.Contains(err.Error(), "FWID") {
		t.Errorf("ohne Kennung: %v", err)
	}
}
