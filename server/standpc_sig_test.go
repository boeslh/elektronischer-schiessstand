package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSigRoundTrip(t *testing.T) {
	psk := bytes.Repeat([]byte{7}, 32)
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := sigVerify(psk, r)
		b, _ := io.ReadAll(r.Body)
		if err != nil {
			got = append(got, "ERR:"+err.Error())
		} else {
			got = append(got, "OK:"+string(b))
		}
	}))
	defer srv.Close()
	c := &http.Client{Transport: &sigTransport{psk: psk, base: http.DefaultTransport}}
	for i := 0; i < 2; i++ { // gleicher Inhalt zweimal hintereinander: verschiedene Nonces
		req, _ := http.NewRequest(http.MethodPut, srv.URL+"/api/x?y=1", strings.NewReader(`{"a":1}`))
		if _, err := c.Do(req); err != nil {
			t.Fatal(err)
		}
	}
	// falscher Schluessel
	c2 := &http.Client{Transport: &sigTransport{psk: bytes.Repeat([]byte{8}, 32), base: http.DefaultTransport}}
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/x", nil)
	c2.Do(req)
	// ohne Signatur
	http.Get(srv.URL + "/api/x")
	if len(got) != 4 || got[0] != `OK:{"a":1}` || got[1] != `OK:{"a":1}` ||
		!strings.Contains(got[2], "ungueltig") || !strings.Contains(got[3], "fehlt") {
		t.Fatalf("unerwartet: %v", got)
	}
}

func TestSigReplay(t *testing.T) {
	psk := bytes.Repeat([]byte{9}, 32)
	req := httptest.NewRequest(http.MethodPost, "/api/z", strings.NewReader("body"))
	if err := sigSign(psk, req); err != nil {
		t.Fatal(err)
	}
	h := req.Header.Get(sigHeader)
	mk := func() *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/api/z", strings.NewReader("body"))
		r.Header.Set(sigHeader, h)
		return r
	}
	if err := sigVerify(psk, mk()); err != nil {
		t.Fatal(err)
	}
	if err := sigVerify(psk, mk()); err == nil || !strings.Contains(err.Error(), "bereits") {
		t.Fatalf("Wiederholung nicht erkannt: %v", err)
	}
	r := mk()
	r.Body = io.NopCloser(strings.NewReader("anders"))
	if err := sigVerify(psk, r); err == nil {
		t.Fatal("veraenderter Body nicht erkannt")
	}
}
