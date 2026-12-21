package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestZip(t *testing.T, comment string, files map[string]string, symlink string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "x.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	if symlink != "" {
		h := &zip.FileHeader{Name: symlink}
		h.SetMode(os.ModeSymlink | 0o777)
		w, _ := zw.CreateHeader(h)
		w.Write([]byte("/etc/passwd"))
	}
	if comment != "" {
		zw.SetComment(comment)
	}
	zw.Close()
	f.Close()
	return p
}

func repoFiles(prefix, release string) map[string]string {
	m := map[string]string{}
	for _, n := range []string{"install.sh", "server/go.mod", "standpc/go.mod", "update/schiessstand-update.sh", "README.md"} {
		m[prefix+n] = "x"
	}
	m[prefix+"release.json"] = release
	return m
}

const testRelease = `{"repo":"a/b","version":"1.2.0","releases":[{"version":"1.2.0","aenderungen":["neu"]},{"version":"1.1.0"}]}`

func TestValidateUpdateZip(t *testing.T) {
	sha := "0a461422bb1d9549ba4955f4475d4a13580ee511"
	// GitHub-Archiv: Oberverzeichnis + Commit als Kommentar
	info, err := validateUpdateZip(writeTestZip(t, sha, repoFiles("elektronischer-schiessstand-main/", testRelease), ""))
	if err != nil {
		t.Fatal(err)
	}
	if info.Version != "1.2.0" || info.Commit != sha || info.Prefix != "elektronischer-schiessstand-main" {
		t.Fatalf("unerwartet: %+v", info)
	}
	// ohne Oberverzeichnis, ohne Kommentar
	info, err = validateUpdateZip(writeTestZip(t, "", repoFiles("", testRelease), ""))
	if err != nil || info.Prefix != "" || info.Commit != "" {
		t.Fatalf("flach: %+v %v", info, err)
	}

	bad := map[string]func() string{
		"fehlt": func() string {
			m := repoFiles("r/", testRelease)
			delete(m, "r/server/go.mod")
			return writeTestZip(t, "", m, "")
		},
		"Pfad": func() string {
			m := repoFiles("r/", testRelease)
			m["r/../../etc/x"] = "x"
			return writeTestZip(t, "", m, "")
		},
		"Link": func() string { return writeTestZip(t, "", repoFiles("r/", testRelease), "r/link") },
		"Versionsnummer": func() string {
			return writeTestZip(t, "", repoFiles("r/", `{"version":"main"}`), "")
		},
		"keine gültige ZIP": func() string {
			p := filepath.Join(t.TempDir(), "k.zip")
			os.WriteFile(p, []byte("kein zip"), 0o644)
			return p
		},
	}
	for want, mk := range bad {
		if _, err := validateUpdateZip(mk()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: Fehler erwartet, bekommen %v", want, err)
		}
	}
}
