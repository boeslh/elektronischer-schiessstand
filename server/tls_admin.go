// ============================================================================
// tls_admin.go – Kachel Zertifikatsverwaltung (nur Admin) und Warnung auf der
// Startseite, wenn das CA-Zertifikat bald abläuft.
//
// Die Zertifikate richtet nginx-einrichten.sh ein (/etc/schiessstand/tls,
// nginx als https-Zugang). Der Server liest nur die öffentlichen Zertifikate;
// den CA-Schlüssel darf nur root lesen. Erneuern läuft deshalb wie das
// Anlegen von Ständen über einen Auftrag: der Server legt
// /var/lib/schiessstand-tlsctl/request ab, schiessstand-tlsctl.path startet
// "schiessstand-nginx --auftrag", das Ergebnis steht in status.json.
//
//	GET  /api/tls/warnung   öffentlich: {aktiv, ca_bis, ca_tage, warnen}
//	GET  /api/tls/ca.crt    öffentlich: CA-Zertifikat zum Installieren
//	GET  /api/tls/status    Admin: Details zu CA und Server-Zertifikat
//	POST /api/tls/auftrag   Admin: {"action":"renew-ca"|"renew-server"}
//
// ============================================================================
package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	tlsDir      = "/etc/schiessstand/tls"
	tlsctlDir   = "/var/lib/schiessstand-tlsctl"
	tlsNginxOn  = "/etc/nginx/sites-enabled/schiessstand"
	tlsWarnTage = 365 // Warnung auf der Startseite, wenn die CA früher abläuft
)

// Für Tests umstellbar.
var tlsPaths = struct{ dir, ctl, nginx string }{tlsDir, tlsctlDir, tlsNginxOn}

type tlsCertInfo struct {
	Subject string   `json:"subject"`
	Von     string   `json:"von"`
	Bis     string   `json:"bis"`
	Tage    int      `json:"tage"`
	Serial  string   `json:"serial"`
	SHA256  string   `json:"sha256"`
	SAN     []string `json:"san,omitempty"`
}

func tlsLoadCert(path string) (*x509.Certificate, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	b, _ := pem.Decode(raw)
	if b == nil {
		return nil, errors.New("kein PEM-Zertifikat")
	}
	return x509.ParseCertificate(b.Bytes)
}

func tlsInfo(c *x509.Certificate, now time.Time) tlsCertInfo {
	sum := sha256.Sum256(c.Raw)
	fp := strings.ToUpper(hex.EncodeToString(sum[:]))
	var parts []string
	for i := 0; i < len(fp); i += 2 {
		parts = append(parts, fp[i:i+2])
	}
	info := tlsCertInfo{
		Subject: c.Subject.CommonName,
		Von:     c.NotBefore.Local().Format("02.01.2006"),
		Bis:     c.NotAfter.Local().Format("02.01.2006"),
		Tage:    int(c.NotAfter.Sub(now).Hours() / 24),
		Serial:  strings.ToUpper(c.SerialNumber.Text(16)),
		SHA256:  strings.Join(parts, ":"),
	}
	info.SAN = append(info.SAN, c.DNSNames...)
	for _, ip := range c.IPAddresses {
		info.SAN = append(info.SAN, ip.String())
	}
	return info
}

// tlsAktiv: Zertifikate werden genutzt (nginx-Zugang eingerichtet und CA da).
func tlsAktiv() bool {
	if _, err := os.Stat(tlsPaths.nginx); err != nil {
		return false
	}
	_, err := os.Stat(filepath.Join(tlsPaths.dir, "ca.crt"))
	return err == nil
}

func (a *APIServer) getTLSWarnung(w http.ResponseWriter, r *http.Request) (any, error) {
	out := map[string]any{"aktiv": false, "warnen": false}
	if !tlsAktiv() {
		return out, nil
	}
	ca, err := tlsLoadCert(filepath.Join(tlsPaths.dir, "ca.crt"))
	if err != nil {
		return out, nil
	}
	i := tlsInfo(ca, time.Now())
	out["aktiv"], out["ca_bis"], out["ca_tage"] = true, i.Bis, i.Tage
	out["warnen"] = i.Tage < tlsWarnTage
	return out, nil
}

func (a *APIServer) getTLSCA(w http.ResponseWriter, r *http.Request) {
	raw, err := os.ReadFile(filepath.Join(tlsPaths.dir, "ca.crt"))
	if err != nil {
		http.Error(w, "kein CA-Zertifikat eingerichtet", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Content-Disposition", `attachment; filename="schiessstand-ca.crt"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(raw)
}

func tlsctlAvailable() bool {
	f, err := os.CreateTemp(tlsPaths.ctl, ".probe-*")
	if err != nil {
		return false
	}
	f.Close()
	os.Remove(f.Name())
	return true
}

func (a *APIServer) getTLSStatus(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	now := time.Now()
	out := map[string]any{
		"aktiv":       tlsAktiv(),
		"warn_tage":   tlsWarnTage,
		"hilfsdienst": tlsctlAvailable(),
	}
	if ca, err := tlsLoadCert(filepath.Join(tlsPaths.dir, "ca.crt")); err == nil {
		out["ca"] = tlsInfo(ca, now)
	}
	if sc, err := tlsLoadCert(filepath.Join(tlsPaths.dir, "server.crt")); err == nil {
		out["server"] = tlsInfo(sc, now)
	}
	_, err := os.Stat(filepath.Join(tlsPaths.ctl, "request"))
	out["wartet"] = err == nil
	if raw, err := os.ReadFile(filepath.Join(tlsPaths.ctl, "status.json")); err == nil {
		var st map[string]any
		if json.Unmarshal(raw, &st) == nil {
			out["auftrag"] = st
		}
	}
	return out, nil
}

func (a *APIServer) postTLSAuftrag(w http.ResponseWriter, r *http.Request) (any, error) {
	if _, err := a.requireAdmin(w, r); err != nil {
		return nil, err
	}
	body, err := decodeBody[struct {
		Action string `json:"action"`
	}](r)
	if err != nil || (body.Action != "renew-ca" && body.Action != "renew-server") {
		return nil, errBadRequest("unbekannter Auftrag")
	}
	if !tlsAktiv() {
		return nil, errBadRequest("Zertifikate sind nicht eingerichtet (nginx-einrichten.sh)")
	}
	if !tlsctlAvailable() {
		return nil, errBadRequest("Hilfsdienst schiessstand-tlsctl fehlt – nginx-einrichten.sh erneut ausführen")
	}
	req := filepath.Join(tlsPaths.ctl, "request")
	if _, err := os.Stat(req); err == nil {
		return nil, errBadRequest("es wartet bereits ein Auftrag")
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	raw, _ := json.Marshal(map[string]string{"id": id, "action": body.Action})
	tmp := req + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o664); err != nil {
		return nil, fmt.Errorf("Auftrag ablegen: %w", err)
	}
	if err := os.Rename(tmp, req); err != nil {
		return nil, fmt.Errorf("Auftrag ablegen: %w", err)
	}
	return map[string]string{"id": id}, nil
}
