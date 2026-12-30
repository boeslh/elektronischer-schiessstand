// ============================================================================
// panic_guard.go – Absturzschutz für einzelne Anfragen
//
// Ohne diesen Schutz beendet Go bei einem Programmfehler (panic) in einem
// Handler nur die betroffene Verbindung ohne Antwort - der Browser meldet
// dann "Failed to fetch", als wäre das Netz weg, und im Log steht höchstens
// eine knappe Zeile. withPanicGuard fängt den Fehler ab, schreibt Anfrage,
// Fehler und Aufrufstapel ins Log und antwortet mit 500 und einer
// JSON-Fehlermeldung, die die Seiten wie jede andere anzeigen.
// ============================================================================
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"runtime/debug"
)

func withPanicGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			if rec == http.ErrAbortHandler { // bewusster Abbruch (z.B. Proxy), nicht melden
				panic(rec)
			}
			log.Printf("PANIC %s %s: %v\n%s", r.Method, r.URL.Path, rec, debug.Stack())
			// Ist die Antwort schon (teilweise) geschrieben, kommt das hier
			// nicht mehr an - dann bleibt es beim Verbindungsabbruch.
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"error": "Interner Fehler bei " + r.Method + " " + r.URL.Path + " – Details im Log des Stand-PC",
			})
		}()
		next.ServeHTTP(w, r)
	})
}
