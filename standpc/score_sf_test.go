package main

import "testing"

// Scheibe 8 (Schnellfeuer): Ringe 5..10, ausserhalb des 5ers 0 (auch Zehntel).
func TestScoreSchnellfeuer(t *testing.T) {
	sc := NewScorer(func() *TargetDef { td := TargetGeomToTargetDef(builtinTargets["8"], 4.5, true); return &td }())
	cases := []struct {
		r        float64
		ring     int
		dec      float64
		innerTen bool
	}{
		{0, 10, 10.9, true},
		{7.75, 10, 10.4, true},   // Rand beruehrt Innenzehner (5,5 + 2,25)
		{13.25, 10, 10.0, false}, // Rand beruehrt Ring 10 (11 + 2,25)
		{13.3, 9, 9.9, false},
		{79.5, 5, 5.0, false}, // Rand beruehrt Ring 5 (77,25 + 2,25)
		{79.6, 0, 0, false},   // daneben
		{120, 0, 0, false},
	}
	for _, c := range cases {
		res := sc.Score(c.r, 0)
		if res.Ring != c.ring || res.Decimal != c.dec || res.InnerTen != c.innerTen {
			t.Errorf("r=%.2f: Ring %d Zehntel %.1f IZ %v, erwartet %d %.1f %v", c.r, res.Ring, res.Decimal, res.InnerTen, c.ring, c.dec, c.innerTen)
		}
	}
	if tg, err := loadTargets("targets.json"); err != nil || len(tg["8"].Rings) != 6 || tg["8"].Rings[5].D != 154.5 {
		t.Fatalf("targets.json Scheibe 8: %v %v", err, tg["8"])
	}
}
