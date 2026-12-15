package main

import (
	"math"
	"math/rand/v2"
	"testing"
)

// Testschuss: hoechstens 3 Ringbreiten vom Klickpunkt, in alle Richtungen.
func TestDevShotScatter(t *testing.T) {
	if w := ringWidthMm(builtinTargets["1"]); math.Abs(w-2.5) > 1e-9 {
		t.Fatalf("LG Ringbreite %v", w)
	}
	if w := ringWidthMm(builtinTargets["7"]); math.Abs(w-8) > 1e-9 {
		t.Fatalf("LP Ringbreite %v", w)
	}
	maxD, quad := 0.0, map[[2]bool]bool{}
	tens := 0
	for i := 0; i < 20000; i++ {
		x, y := devShotScatter(0, 0, 2.5, rand.Float64(), rand.Float64())
		d := math.Hypot(x, y)
		maxD = math.Max(maxD, d)
		quad[[2]bool{x > 0, y > 0}] = true
		if d <= 2.5 { // ungefaehr ein Zehner/Neuner-Bereich
			tens++
		}
	}
	if maxD > 7.5+1e-9 || maxD < 7 {
		t.Fatalf("maximale Abweichung %v mm, erwartet knapp 7,5", maxD)
	}
	if len(quad) != 4 {
		t.Fatalf("nicht in alle Richtungen: %v", quad)
	}
	// gleichmaessig ueber die Flaeche: innerhalb 1 Ringbreite nur ~1/9
	if f := float64(tens) / 20000; f > 0.15 {
		t.Fatalf("zu viele Treffer nahe am Klickpunkt: %.2f", f)
	}
}
