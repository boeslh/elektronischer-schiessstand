package main

// standpc_sig.go: Signatur der HTTP-Aufrufe zwischen Server und Stand-PC.
// Identische Datei in server/ und standpc/ - Aenderungen in beiden nachziehen.
//
// Statischer anlagenweiter Schluessel (Server: SCHIESSSTAND_STANDPC_PSK in
// /etc/schiessstand/server.env, Stand-PC: "server_psk_hex" in der
// Konfiguration). Er laesst sich bewusst nicht ueber die Oberflaeche
// aendern - so kann sich der Server nicht von den Stand-PCs aussperren.
//
// Header  X-Schiessstand-Sig: <unix-sekunden>.<nonce>.<hex HMAC-SHA256>
// ueber   METHODE "\n" Pfad+Query "\n" Zeitstempel "\n" Nonce "\n" hex(SHA256(Body))
// Gueltig 5 Minuten (Uhren von Server und Stand-PC-Rechnern per NTP); eine
// Signatur wird nur einmal angenommen (Schutz gegen Wiederholung).

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const sigHeader = "X-Schiessstand-Sig"
const sigMaxAge = 5 * time.Minute

func sigCompute(psk []byte, method, uri string, ts int64, nonce string, body []byte) string {
	bh := sha256.Sum256(body)
	mac := hmac.New(sha256.New, psk)
	io.WriteString(mac, method+"\n"+uri+"\n"+strconv.FormatInt(ts, 10)+"\n"+nonce+"\n"+hex.EncodeToString(bh[:]))
	return hex.EncodeToString(mac.Sum(nil))
}

// sigSign setzt den Header; der Body wird gelesen und wiederhergestellt.
func sigSign(psk []byte, req *http.Request) error {
	var body []byte
	if req.Body != nil {
		b, err := io.ReadAll(req.Body)
		req.Body.Close()
		if err != nil {
			return err
		}
		body = b
		req.Body = io.NopCloser(bytes.NewReader(body))
		req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
		req.ContentLength = int64(len(body))
	}
	ts := time.Now().Unix()
	nb := make([]byte, 8)
	if _, err := rand.Read(nb); err != nil {
		return err
	}
	nonce := hex.EncodeToString(nb)
	req.Header.Set(sigHeader, strconv.FormatInt(ts, 10)+"."+nonce+"."+sigCompute(psk, req.Method, req.URL.RequestURI(), ts, nonce, body))
	return nil
}

var errSigMissing = errors.New("Signatur fehlt")

type sigReplay struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

var sigSeen = &sigReplay{seen: map[string]time.Time{}}

// sigVerify prueft den Header (errSigMissing, wenn keiner da ist). Der Body
// wird gelesen und fuer den Handler wiederhergestellt.
func sigVerify(psk []byte, r *http.Request) error {
	h := r.Header.Get(sigHeader)
	if h == "" {
		return errSigMissing
	}
	parts := strings.Split(h, ".")
	if len(parts) != 3 {
		return errors.New("Signatur ungueltig")
	}
	tsStr, nonce, tag := parts[0], parts[1], parts[2]
	ts, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil || nonce == "" {
		return errors.New("Signatur ungueltig")
	}
	if d := time.Since(time.Unix(ts, 0)); d > sigMaxAge || d < -sigMaxAge {
		return errors.New("Signatur abgelaufen (Uhrzeit von Server und Stand-PC pruefen)")
	}
	var body []byte
	if r.Body != nil {
		b, err := io.ReadAll(io.LimitReader(r.Body, 64<<20))
		r.Body.Close()
		if err != nil {
			return err
		}
		body = b
		r.Body = io.NopCloser(bytes.NewReader(body))
	}
	want := sigCompute(psk, r.Method, r.URL.RequestURI(), ts, nonce, body)
	if !hmac.Equal([]byte(want), []byte(tag)) {
		return errors.New("Signatur ungueltig (Schluessel von Server und Stand-PC verschieden?)")
	}
	sigSeen.mu.Lock()
	defer sigSeen.mu.Unlock()
	now := time.Now()
	if len(sigSeen.seen) > 5000 {
		for k, t := range sigSeen.seen {
			if now.Sub(t) > 2*sigMaxAge {
				delete(sigSeen.seen, k)
			}
		}
	}
	if _, dup := sigSeen.seen[tag]; dup {
		return errors.New("Signatur bereits verwendet")
	}
	sigSeen.seen[tag] = now
	return nil
}

// sigTransport signiert alle Anfragen an host (leer = alle).
type sigTransport struct {
	psk  []byte
	host string
	base http.RoundTripper
}

func (t *sigTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if len(t.psk) > 0 && (t.host == "" || strings.EqualFold(req.URL.Host, t.host)) {
		req = req.Clone(req.Context())
		if err := sigSign(t.psk, req); err != nil {
			return nil, err
		}
	}
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(req)
}
