package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRewriteConfigLink(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config-lane05.json")
	orig := "{\n  \"_kommentar\": \"x\",\n  \"lane_no\": 5,\n  \"transport\": \"tcp\",\n  \"sensors\": [{\"x_mm\": 0, \"y_mm\": 0}]\n}\n"
	if err := os.WriteFile(p, []byte(orig), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := rewriteConfigLink(p, "tcp+adapter", "192.168.9.75:1000", ""); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	s := string(got)
	if !strings.Contains(s, `"transport": "tcp+adapter"`) || !strings.Contains(s, `"adapter_addr": "192.168.9.75:1000"`) {
		t.Fatalf("Werte fehlen:\n%s", s)
	}
	if strings.Index(s, "_kommentar") > strings.Index(s, "lane_no") || strings.Index(s, "lane_no") > strings.Index(s, "transport") {
		t.Fatalf("Reihenfolge nicht erhalten:\n%s", s)
	}
	if bak, _ := os.ReadFile(p + ".bak"); string(bak) != orig {
		t.Fatal(".bak enthaelt nicht die vorherige Fassung")
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o640 {
		t.Fatalf("Dateirechte geaendert: %v", st.Mode().Perm())
	}
	// leere Adresse entfernt den Eintrag wieder
	if err := rewriteConfigLink(p, "tcp", "", ""); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(p)
	if strings.Contains(string(got), "adapter_addr") {
		t.Fatalf("adapter_addr nicht entfernt:\n%s", got)
	}
}

func TestValidateLink(t *testing.T) {
	ok := [][2]string{{"tcp", ""}, {"tcp+adapter", "192.168.9.71:1000"}, {"adapter", "adapter5:1000"}, {"serial", ""}}
	for _, c := range ok {
		if err := validateLink(c[0], c[1]); err != nil {
			t.Errorf("%v: %v", c, err)
		}
	}
	bad := [][2]string{{"wlan", ""}, {"adapter", ""}, {"tcp+adapter", "192.168.9.71"}, {"adapter", "192.168.9.71:0"}, {"adapter", ":1000"}}
	for _, c := range bad {
		if err := validateLink(c[0], c[1]); err == nil {
			t.Errorf("%v: Fehler erwartet", c)
		}
	}
}
