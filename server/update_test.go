package main

import "testing"

func TestCmpSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0}, {"v1.2.0", "1.10.0", -1}, {"1.10.0", "1.9.9", 1},
		{"4.23.0", "4.9.0", 1}, {"", "1.0.0", -1}, {"2.0.0", "", 1}, {"x", "y", 0},
	}
	for _, c := range cases {
		if got := cmpSemver(c.a, c.b); got != c.want {
			t.Errorf("cmpSemver(%q,%q)=%d, erwartet %d", c.a, c.b, got, c.want)
		}
	}
}
