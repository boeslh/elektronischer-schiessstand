package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWithRecover(t *testing.T) {
	h := withRecover(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]int
		m["x"] = 1 // panic: assignment to entry in nil map
	}))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("POST", "/api/spiele/x/werten", nil))
	if rr.Code != 500 || !strings.Contains(rr.Body.String(), "Interner Fehler bei POST /api/spiele/x/werten") {
		t.Fatalf("Code %d, Body %q", rr.Code, rr.Body.String())
	}
	ok := withRecover(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	rr = httptest.NewRecorder()
	ok.ServeHTTP(rr, httptest.NewRequest("GET", "/", nil))
	if rr.Code != 200 || rr.Body.String() != "ok" {
		t.Fatalf("ohne panic: %d %q", rr.Code, rr.Body.String())
	}
}
