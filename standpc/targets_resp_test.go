package main

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestRoundJSONFloats(t *testing.T) {
	in := []byte(`{"name":"LG 0.123456","a":[1.23456789,-0.0004,1.6104105408787672e-15,7,85],"b":{"c":45.00000000000001}}`)
	var got, want any
	json.Unmarshal(roundJSONFloats(in, 3), &got)
	json.Unmarshal([]byte(`{"name":"LG 0.123456","a":[1.235,-0,0,7,85],"b":{"c":45}}`), &want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestServeTargets(t *testing.T) {
	s := buildTargetsResponse(builtinTargets)
	if len(s.gz) == 0 || len(s.gz) >= len(s.raw) {
		t.Fatalf("gzip %d / roh %d", len(s.gz), len(s.raw))
	}
	r := httptest.NewRequest("GET", "/targets", nil)
	r.Header.Set("Accept-Encoding", "gzip, deflate")
	w := httptest.NewRecorder()
	serveStaticJSON(w, r, s)
	if w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatal("nicht komprimiert")
	}
	zr, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(zr)
	var m map[string]TargetGeometry
	if err := json.Unmarshal(body, &m); err != nil || len(m) != len(builtinTargets) {
		t.Fatalf("Inhalt: %v, %d Scheiben", err, len(m))
	}
	r = httptest.NewRequest("GET", "/targets", nil)
	r.Header.Set("If-None-Match", s.etag)
	w = httptest.NewRecorder()
	serveStaticJSON(w, r, s)
	if w.Code != 304 || w.Body.Len() != 0 {
		t.Fatalf("ETag: %d", w.Code)
	}
}
