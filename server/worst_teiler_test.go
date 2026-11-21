package main

import (
	"math"
	"testing"
)

func issfTarget(diams []float64) *TargetDef {
	t := &TargetDef{CaliberMM: 4.5, EdgeScoring: true}
	for i, d := range diams {
		t.Rings = append(t.Rings, RingDef{Value: 10 - i, DiameterMM: d})
	}
	return t
}

var (
	lgTarget = issfTarget([]float64{0.5, 5.5, 10.5, 15.5, 20.5, 25.5, 30.5, 35.5, 40.5, 45.5})
	lpTarget = issfTarget([]float64{11.5, 27.5, 43.5, 59.5, 75.5, 91.5, 107.5, 123.5, 139.5, 155.5})
)

func TestWorstTeiler(t *testing.T) {
	cases := []struct {
		name  string
		tgt   *TargetDef
		v     float64
		dec   bool
		want  float64
	}{
		{"LG 10,9", lgTarget, 10.9, true, 25},
		{"LG 10,0", lgTarget, 10.0, true, 250},
		{"LG 9,5", lgTarget, 9.5, true, 375},
		{"LG Ring 10", lgTarget, 10, false, 250},
		{"LG Ring 9", lgTarget, 9, false, 500},
		{"LG Ring 1", lgTarget, 1, false, 2500},
		{"LG Ring 0", lgTarget, 0, false, 2775},
		{"LG 0,0", lgTarget, 0, true, 2775},
		{"LP 10,0", lpTarget, 10.0, true, 800},
		{"LP Ring 9", lpTarget, 9, false, 1600},
		{"LP Ring 0", lpTarget, 0, false, 8275},
	}
	for _, c := range cases {
		sc := NewScorer(c.tgt)
		got := sc.WorstTeiler(c.v, c.dec)
		if math.Abs(got-c.want) > 0.05 {
			t.Errorf("%s: Teiler %.1f, erwartet %.1f", c.name, got, c.want)
			continue
		}
		// der Teiler muss genau den eingegebenen Wert ergeben, 0,1 mehr nicht mehr
		res := sc.Score(got/100, 0)
		if c.v >= 1 {
			if c.dec && math.Abs(res.Decimal-c.v) > 1e-9 {
				t.Errorf("%s: Teiler %.1f ergibt %.1f", c.name, got, res.Decimal)
			}
			if !c.dec && res.Ring != int(c.v) {
				t.Errorf("%s: Teiler %.1f ergibt Ring %d", c.name, got, res.Ring)
			}
			worse := sc.Score((got+0.1)/100, 0)
			if (c.dec && worse.Decimal >= c.v) || (!c.dec && worse.Ring >= int(c.v)) {
				t.Errorf("%s: Teiler %.1f ist nicht der schlechteste", c.name, got)
			}
		} else if res.Ring != 0 {
			t.Errorf("%s: Ring 0 erwartet, %d", c.name, res.Ring)
		}
	}
}
