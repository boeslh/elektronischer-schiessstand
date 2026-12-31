package main

import (
	"testing"
	"time"
)

func TestGeraetetestKlartext(t *testing.T) {
	gt = geraetetest{start: time.Now(), sensoren: map[string]int{}}
	for _, l := range []string{"AIR0 links-unten     +0.000 ms\r", "PIEZO stahlplatte    +0.412 ms",
		"AIR0 links-unten     +3.100 ms", "----------", "PAPER EN(GPIO19) = LOW (aktiv)", ""} {
		gt.klartext(l)
	}
	if gt.sensoren["AIR0 links-unten"] != 2 || gt.sensoren["PIEZO stahlplatte"] != 1 {
		t.Fatalf("Sensoren falsch gezaehlt: %v", gt.sensoren)
	}
	if len(gt.log) != 5 {
		t.Fatalf("erwartet 5 Protokollzeilen, %d: %+v", len(gt.log), gt.log)
	}
	if gt.log[4].Text != "Messrahmen: PAPER EN(GPIO19) = LOW (aktiv)" {
		t.Fatalf("Klartextzeile: %q", gt.log[4].Text)
	}
}

func TestFwMindestens(t *testing.T) {
	for v, want := range map[string]bool{"4.31.0": true, "4.30.9": false, "4.32.1-dev": true, "5.0.0": true, "": false, "x": false} {
		if got := fwMindestens(v, 4, 31); got != want {
			t.Errorf("%q: %v", v, got)
		}
	}
}

// Adapter-Telegramm {"type":"test"} (Firmware 4.31.0) und Doppelte bei HYBRID.
func TestTestTelegrammUndDoppelte(t *testing.T) {
	cm := NewCommandManager(nil)
	var got []string
	cm.SetPlainTap(func(s string) { got = append(got, s) })
	dispatchLine([]byte(`{"type":"test","msg":"AIR2 links-oben       +0.930 ms"}`), nil, cm, nil)
	dispatchLine([]byte("AIR2 links-oben       +0.930 ms\r"), nil, cm, nil) // dieselbe Zeile ueber WLAN
	dispatchLine([]byte(`{"type":"test","msg":"PIEZO stahlplatte    +0.100 ms"}`), nil, cm, nil)
	if len(got) != 2 || got[0] != "AIR2 links-oben       +0.930 ms" || got[1] != "PIEZO stahlplatte    +0.100 ms" {
		t.Fatalf("Tap: %q", got)
	}
}

func TestGtTeileAuswahl(t *testing.T) {
	alle, err := gtTeileAuswahl(nil)
	if err != nil || len(alle) != len(gtTeile) {
		t.Fatalf("leer = alle: %v %v", alle, err)
	}
	got, err := gtTeileAuswahl([]string{"sensoren", "licht", "licht"})
	if err != nil || len(got) != 2 || got[0] != "licht" || got[1] != "sensoren" {
		t.Fatalf("Reihenfolge/Doppelte: %v %v", got, err)
	}
	if _, err := gtTeileAuswahl([]string{"rakete"}); err == nil {
		t.Fatal("unbekannter Teil muss Fehler geben")
	}
}
