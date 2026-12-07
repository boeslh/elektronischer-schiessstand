package main

import "testing"

func TestMeytonMuster(t *testing.T) {
	re, err := meytonMusterRegexp("LG40 Jahreswertung|LG40 0.1 Training")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{
		"LG40 Jahreswertung":    true,
		"lg40 jahreswertung":    true,  // Groß-/Kleinschreibung egal
		"LG40 Jahreswertung 2":  false, // ganzer Name
		"VM LG40 Jahreswertung": false,
		"LG40 0.1 Training":     true,
		"LG40 Training":         false,
	} {
		if got := re.MatchString(name); got != want {
			t.Errorf("%q: %v, erwartet %v", name, got, want)
		}
	}
	if re, err := meytonMusterRegexp("  "); re != nil || err != nil {
		t.Errorf("leeres Muster: %v %v", re, err)
	}
	if _, err := meytonMusterRegexp("LG40("); err == nil {
		t.Error("ungültiger Ausdruck nicht erkannt")
	}
}

func TestMeytonTrefferOhneLage(t *testing.T) {
	cases := []struct {
		t    meytonTreffer
		ohne bool
	}{
		{meytonTreffer{Text: "9", X: -429, Y: 19, Ring: 90, Ring01: 92, Teiler01: 4294}, false},
		{meytonTreffer{Text: "10*", X: 10, Y: -219, Ring: 100, Ring01: 107, Teiler01: 2192}, false},
		{meytonTreffer{Text: "0F", X: 2500, Y: 3000, Ring: 0}, true},
		{meytonTreffer{Text: "0P", X: meytonOhneLage, Y: meytonOhneLage, Teiler01: meytonOhneLage}, true},
		{meytonTreffer{Text: "inv inv", X: meytonOhneLage, Y: meytonOhneLage}, true},
		{meytonTreffer{Text: "10.2* 177T", X: 120, Y: -130, Ring: 100, Ring01: 102, Teiler01: 1770}, false},
	}
	for _, c := range cases {
		if got := c.t.keineLage(); got != c.ohne {
			t.Errorf("%q: keineLage=%v, erwartet %v", c.t.Text, got, c.ohne)
		}
	}
}
