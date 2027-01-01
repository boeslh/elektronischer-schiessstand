package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Ablehnungen vor dem Auftrag an den Hilfsdienst (es wird nichts abgelegt).
func TestPostDienstAdminAblehnung(t *testing.T) {
	dir := t.TempDir()
	alt := dienstAdminPaths
	t.Cleanup(func() { dienstAdminPaths = alt })
	dienstAdminPaths.units = dir
	dienstAdminPaths.nginxBin = filepath.Join(dir, "nginx")
	os.WriteFile(dienstAdminPaths.nginxBin, nil, 0o755)

	a := &APIServer{listen: ":8090"}
	post := func(body string, viaNginx bool) error {
		r := httptest.NewRequest("POST", "/api/dienst-admin", strings.NewReader(body))
		if viaNginx {
			r.RemoteAddr = "127.0.0.1:5000"
			r.Header.Set("X-Forwarded-Proto", "https")
		}
		_, err := a.postDienstAdmin(httptest.NewRecorder(), r)
		return err
	}
	code := func(err error) int {
		var he *httpError
		if errors.As(err, &he) {
			return he.code
		}
		return 0
	}
	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"unit":"schiessstand-server","action":"disable"}`, http.StatusBadRequest},
		{`{"unit":"sshd","action":"disable"}`, http.StatusBadRequest},
		{`{"unit":"schiessstand-preisanzeige","action":"kill"}`, http.StatusBadRequest},
		{`{"unit":"schiessstand-standpc-lane05; rm -rf /","action":"enable"}`, http.StatusBadRequest},
		{`{"unit":"schiessstand-preisanzeige","action":"disable"}`, http.StatusNotFound}, // nicht installiert
	} {
		if got := code(post(tc.body, false)); got != tc.want {
			t.Errorf("%s: Code %d, erwartet %d", tc.body, got, tc.want)
		}
	}
	err := post(`{"unit":"nginx","action":"disable"}`, true)
	if code(err) != http.StatusConflict || !strings.Contains(err.Error(), "8090") {
		t.Errorf("nginx über nginx abschalten ohne Bestätigung: %v", err)
	}
}

func TestDienstUnits(t *testing.T) {
	dir := t.TempDir()
	alt := dienstAdminPaths
	t.Cleanup(func() { dienstAdminPaths = alt })
	dienstAdminPaths.units = dir
	for _, u := range []string{"schiessstand-server", "schiessstand-preisanzeige", "schiessstand-standpc",
		"schiessstand-standpc-lane07", "schiessstand-wertmaschine-2", "schiessstand-lanectl", "schiessstand-tls-renew"} {
		os.WriteFile(filepath.Join(dir, u+".service"), nil, 0o644)
	}
	got := strings.Join(dienstUnits(), ",")
	want := "schiessstand-preisanzeige,schiessstand-standpc-lane07,schiessstand-standpc,schiessstand-wertmaschine-2"
	if got != want {
		t.Errorf("dienstUnits = %s, erwartet %s", got, want)
	}
	if dienstLaneNo("schiessstand-standpc") != 1 || dienstLaneNo("schiessstand-standpc-lane07") != 7 {
		t.Error("dienstLaneNo")
	}
}
