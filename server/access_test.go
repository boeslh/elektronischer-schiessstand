package main

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// TestTileRulesRegistered: jeder Schluessel in tileRules/standpcRoutes muss
// genau so als Route registriert sein - sonst greift die Pruefung still nicht.
func TestTileRulesRegistered(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	re := regexp.MustCompile(`HandleFunc\("([^"]+)"`)
	reg := map[string]bool{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllSubmatch(b, -1) {
			reg[string(m[1])] = true
		}
	}
	for p := range tileRules {
		if !reg[p] {
			t.Errorf("tileRules: Route %q nicht registriert", p)
		}
	}
	for p := range standpcRoutes {
		if !reg[p] {
			t.Errorf("standpcRoutes: Route %q nicht registriert", p)
		}
		if _, ok := tileRules[p]; !ok {
			t.Errorf("standpcRoutes: %q fehlt in tileRules", p)
		}
	}
}
