package main

import (
	"net/http/httptest"
	"testing"
)

func TestFwdPrefix(t *testing.T) {
	cases := []struct {
		remote, hdr, want string
	}{
		{"127.0.0.1:5000", "/preisanzeige", "/preisanzeige"},
		{"[::1]:5000", "/preisanzeige", "/preisanzeige"},
		{"192.168.9.50:5000", "/preisanzeige", ""},
		{"127.0.0.1:5000", "", ""},
		{"127.0.0.1:5000", "//evil.example", ""},
		{"127.0.0.1:5000", "/a\"><script>", ""},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.hdr != "" {
			r.Header.Set("X-Forwarded-Prefix", c.hdr)
		}
		if got := fwdPrefix(r); got != c.want {
			t.Errorf("%s %q: got %q want %q", c.remote, c.hdr, got, c.want)
		}
	}
}
