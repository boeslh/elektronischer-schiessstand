package main

// standpc_sig_server.go: Aufrufe des Servers am Stand-PC pruefen.

import (
	"log"
	"net/http"
)

// fromServer: Endpunkt, den nur der Server aufruft (Admin-Passwort,
// Schriftgroessen, Disziplinen, Import lokaler Durchgaenge). Mit
// server_psk_hex nur signiert, ohne Schluessel wie bisher offen (einfache
// Einrichtung, z.B. eingebauter Stand-PC der Android-App).
func (ws *WebServer) fromServer(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if len(ws.serverPSK) > 0 {
			if err := sigVerify(ws.serverPSK, r); err != nil {
				log.Printf("Aufruf abgelehnt (%s %s von %s): %v", r.Method, r.URL.Path, r.RemoteAddr, err)
				http.Error(w, "nicht autorisiert: "+err.Error(), http.StatusUnauthorized)
				return
			}
		}
		next(w, r)
	}
}
