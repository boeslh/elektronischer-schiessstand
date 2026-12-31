package main

import (
	"math"
	"math/rand"
	"testing"
)

// LG-Scheibe wie in der DB (Randwertung, Kaliber 4,5 mm)
func trainingTestScorer() *Scorer {
	td := &TargetDef{Name: "LG", CaliberMM: 4.5, EdgeScoring: true}
	for _, r := range targetGeometries[1].Rings {
		td.Rings = append(td.Rings, RingDef{Value: r.V, DiameterMM: r.D})
	}
	return NewScorer(td)
}

func TestTrainingStufenSchnitt(t *testing.T) {
	sc := trainingTestScorer()
	rng := rand.New(rand.NewSource(1))
	tempo, _ := tempoByKey("mittel")
	for _, st := range trainingStufen {
		const laeufe = 40
		var sumDec, sumRing float64
		serienAusserhalb := 0
		for l := 0; l < laeufe; l++ {
			plan := trainingStufenPlan(sc, 40, 10, 3000, st, tempo, rng)
			if len(plan) != 40 {
				t.Fatalf("%s: %d Schüsse", st.Key, len(plan))
			}
			serie := map[int]float64{}
			for _, p := range plan {
				sumDec += p.Dec
				sumRing += float64(p.Ring)
				serie[p.Serie] += p.Dec
			}
			for _, v := range serie {
				// Bereich + Toleranz der Würfelung
				if math.Abs(v-st.Schnitt) > st.Bereich+math.Max(1.0, 0.3*st.Bereich)+0.01 {
					serienAusserhalb++
				}
			}
		}
		schnitt := sumDec / laeufe / 4 // je 10 Schuss
		ring := sumRing / laeufe / 4
		if math.Abs(schnitt-st.Schnitt) > 1.5 {
			t.Errorf("%s: Schnitt %.1f statt %.1f", st.Key, schnitt, st.Schnitt)
		}
		if serienAusserhalb > 0 {
			t.Errorf("%s: %d Serien außerhalb des Bereichs", st.Key, serienAusserhalb)
		}
		diff := schnitt - ring
		t.Logf("%-10s Zehntel %.1f  Ring %.1f  (Differenz %.1f)", st.Key, schnitt, ring, diff)
		if diff < 3 || diff > 7 {
			t.Errorf("%s: Ganzring %.1f weicht um %.1f ab (erwartet ca. 5)", st.Key, ring, diff)
		}
	}
}

func TestTrainingZeiten(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	const T = 3000.0 // s
	for _, tp := range trainingTempi {
		z := trainingZeiten(40, T, tp, rng)
		if len(z) != 40 {
			t.Fatalf("%s: %d Zeiten", tp.Key, len(z))
		}
		for i := 1; i < len(z); i++ {
			if z[i] <= z[i-1] {
				t.Fatalf("%s: Zeiten nicht aufsteigend", tp.Key)
			}
		}
		ende := float64(z[39]) / 1000 / T
		if math.Abs(ende-tp.Anteil) > 0.001 {
			t.Errorf("%s: fertig bei %.3f statt %.2f", tp.Key, ende, tp.Anteil)
		}
		if tp.Bummler {
			halb := float64(z[19]) / 1000 / T
			if math.Abs(halb-0.70) > 0.001 {
				t.Errorf("zu langsam: Hälfte bei %.3f statt 0,70", halb)
			}
		}
	}
}

func TestSplitTrainingName(t *testing.T) {
	for in, want := range map[string][2]string{"Anna Neuling": {"Anna", "Neuling"}, "Gegner A (12.11.)": {"Gegner A", "(12.11.)"},
		"Solo": {"", "Solo"}, "  Max   Mustermann ": {"Max", "Mustermann"}} {
		f, l := splitTrainingName(in)
		if f != want[0] || l != want[1] {
			t.Errorf("%q: %q/%q", in, f, l)
		}
	}
}
