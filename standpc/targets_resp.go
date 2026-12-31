// targets_resp.go – Antwort fuer GET /targets.
//
// Die Scheibengeometrie ist mit den Gluecksscheiben-Umrissen gut 770 KB gross
// (Koordinaten mit 16 Nachkommastellen). Ueber ein langsames WLAN dauerte das
// Laden auf einem Tablet rund 15 s, erst danach zeichnet die Anzeige die
// Scheibe. Deshalb einmal nach dem Start vorbereitet: Kommazahlen auf 1/1000
// mm gerundet (fuer die Darstellung belanglos), gzip-komprimiert und mit ETag,
// damit ein Neuladen nur noch 304 bekommt. Ergebnis ca. 80 KB statt 770 KB.
package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"math"
	"net/http"
	"strings"
)

type staticJSON struct {
	raw  []byte
	gz   []byte
	etag string
}

func buildTargetsResponse(targets map[string]TargetGeometry) staticJSON {
	raw, err := json.Marshal(targets)
	if err != nil {
		log.Printf("Scheiben: Antwort nicht erzeugbar: %v", err)
		return staticJSON{raw: []byte("{}")}
	}
	return newStaticJSON(roundJSONFloats(raw, 3))
}

func newStaticJSON(raw []byte) staticJSON {
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	zw.Write(raw)
	zw.Close()
	sum := sha256.Sum256(raw)
	return staticJSON{raw: raw, gz: buf.Bytes(), etag: `"` + hex.EncodeToString(sum[:8]) + `"`}
}

// roundJSONFloats rundet alle Zahlen eines JSON-Dokuments auf dec
// Nachkommastellen (Zeichenketten bleiben unberuehrt). Bei einem Fehler
// bleibt das Dokument unveraendert.
func roundJSONFloats(raw []byte, dec int) []byte {
	dc := json.NewDecoder(bytes.NewReader(raw))
	dc.UseNumber()
	var v any
	if err := dc.Decode(&v); err != nil {
		return raw
	}
	f := math.Pow10(dec)
	var walk func(any) any
	walk = func(x any) any {
		switch t := x.(type) {
		case map[string]any:
			for k, e := range t {
				t[k] = walk(e)
			}
		case []any:
			for i, e := range t {
				t[i] = walk(e)
			}
		case json.Number:
			if !strings.ContainsAny(string(t), ".eE") {
				return t // ganze Zahl unveraendert
			}
			if n, err := t.Float64(); err == nil {
				return math.Round(n*f) / f
			}
		}
		return x
	}
	out, err := json.Marshal(walk(v))
	if err != nil {
		return raw
	}
	return out
}

// serveStaticJSON liefert eine vorbereitete JSON-Antwort, komprimiert wenn
// der Client gzip annimmt, und beantwortet If-None-Match mit 304.
func serveStaticJSON(w http.ResponseWriter, r *http.Request, s staticJSON) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Vary", "Accept-Encoding")
	h.Set("Cache-Control", "no-cache") // immer nachfragen, ETag spart die Uebertragung
	if s.etag != "" {
		h.Set("ETag", s.etag)
		if r.Header.Get("If-None-Match") == s.etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	if len(s.gz) > 0 && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		h.Set("Content-Encoding", "gzip")
		w.Write(s.gz)
		return
	}
	w.Write(s.raw)
}
