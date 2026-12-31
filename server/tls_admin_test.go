package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func tlsTestCA(t *testing.T, dir string, gueltig time.Duration) {
	t.Helper()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(gueltig), IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "ca.crt"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644)
}

func TestTLSWarnung(t *testing.T) {
	alt := tlsPaths
	defer func() { tlsPaths = alt }()
	dir := t.TempDir()
	tlsPaths.dir, tlsPaths.ctl, tlsPaths.nginx = dir, dir, filepath.Join(dir, "site")
	a := &APIServer{}
	warn := func() map[string]any {
		v, _ := a.getTLSWarnung(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/tls/warnung", nil))
		return v.(map[string]any)
	}
	// ohne nginx-Zugang: nie warnen, auch wenn eine CA herumliegt
	tlsTestCA(t, dir, 30*24*time.Hour)
	if w := warn(); w["aktiv"] != false || w["warnen"] != false {
		t.Fatalf("ohne nginx: %v", w)
	}
	os.WriteFile(tlsPaths.nginx, []byte("x"), 0o644)
	if w := warn(); w["aktiv"] != true || w["warnen"] != true {
		t.Fatalf("CA 30 Tage: %v", w)
	}
	tlsTestCA(t, dir, 400*24*time.Hour)
	if w := warn(); w["warnen"] != false {
		t.Fatalf("CA 400 Tage: %v", w)
	}
	tlsTestCA(t, dir, 364*24*time.Hour)
	if w := warn(); w["warnen"] != true {
		t.Fatalf("CA 364 Tage: %v", w)
	}
}
