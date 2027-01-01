package main

import (
	"encoding/json"
	"testing"
)

// Firmware 4.32.0 meldet lg_overshoot_deg im config-Telegramm - der Wert muss
// in Sicherung/Uebernahme (LGOVERSHOOT) landen, aeltere Firmware ohne das Feld nicht.
func TestLgOvershootConfig(t *testing.T) {
	var c ConfigTelegram
	line := `{"type":"config","servo_lp_deg":50,"servo_lg_deg":125,"front":0,"lg_feed_mm":5.00,"lg_overshoot_deg":4}`
	if err := json.Unmarshal([]byte(line), &c); err != nil {
		t.Fatal(err)
	}
	if got := deviceConfigSettings(&c)["LGOVERSHOOT"]; got != "4" {
		t.Errorf("LGOVERSHOOT=%q, erwartet 4", got)
	}
	var alt ConfigTelegram
	json.Unmarshal([]byte(`{"type":"config","lg_feed_mm":5.00}`), &alt)
	if v, ok := deviceConfigSettings(&alt)["LGOVERSHOOT"]; ok {
		t.Errorf("Firmware 4.31: LGOVERSHOOT=%q gesichert", v)
	}
	if !firmwareOptionalKeys["LGOVERSHOOT"] || !adminKeysFrom432["LGOVERSHOOT"] {
		t.Error("LGOVERSHOOT nicht als optional/ab 4.32.0 markiert")
	}
}
