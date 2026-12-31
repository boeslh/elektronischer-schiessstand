package main

import (
	"net/http/httptest"
	"testing"
)

func TestRemoteIP(t *testing.T) {
	cases := []struct{ remote, real, want string }{
		{"192.168.9.120:5000", "", "192.168.9.120"},
		{"192.168.9.120:5000", "1.2.3.4", "192.168.9.120"},   // von außen nicht fälschbar
		{"127.0.0.1:5000", "192.168.9.121", "192.168.9.121"}, // über nginx
		{"[::1]:5000", "192.168.9.122", "192.168.9.122"},
		{"127.0.0.1:5000", "", "127.0.0.1"},
		{"127.0.0.1:5000", "kein-ip", "127.0.0.1"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.real != "" {
			r.Header.Set("X-Real-IP", c.real)
		}
		if got := remoteIP(r); got != c.want {
			t.Errorf("%s / %q: %s, erwartet %s", c.remote, c.real, got, c.want)
		}
	}
}
