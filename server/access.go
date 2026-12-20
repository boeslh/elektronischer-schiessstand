package main

// access.go: Rechte-Wrapper fuer die Routen-Registrierung (api.go).
//
// Grundsatz: Admin-Themen (Kacheln, die die Rolle "Anwender" nicht hat:
// Einstellungen, Disziplinen, Anzeigen, Simulator/Geraetekonfiguration, sowie
// alles rund um Stand-PC-Anbindung und Passwoerter) sind serverseitig
// abgesichert. Funktionen des Anwenders (Staende, Wettkampf, Preisschiessen,
// Stammdaten, Ergebnisse, Auswertung, Archiv, Spiele, Standaktion) und
// Lesezugriffe der Anzeigen/Tablets bleiben bewusst ohne Login nutzbar.
//
// Endpunkte, die sowohl Browser (Admin-Seite) als auch Stand-PCs aufrufen,
// akzeptieren entweder die Kachel ODER eine gueltige Stand-PC-Signatur
// (standpc_sig.go).

import (
	"errors"
	"net/http"
)

// withTile: Endpunkt nur fuer Rollen mit der Kachel tile.
func (a *APIServer) withTile(tile string, fn handlerFunc) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		if _, err := a.requireTile(w, r, tile); err != nil {
			return nil, tileDenied(tile, err)
		}
		return fn(w, r)
	}
}

var tileTitles = map[string]string{
	"settings": "Einstellungen", "disciplines": "Disziplinen", "anzeigen": "Anzeigen",
	"simulator": "Simulator / Gerätekonfiguration", "standaktion": "Standaktion", "protokoll": "Protokoll",
}

// tileDenied: verstaendliche Meldung statt "Diese Seite ...", wenn eine
// Aktion auf einer fremden Seite (z. B. Standaktion -> Stand-PC-URL) gesperrt ist.
func tileDenied(tile string, err error) error {
	var he *httpError
	if errors.As(err, &he) && he.code == http.StatusForbidden {
		name := tileTitles[tile]
		if name == "" {
			name = tile
		}
		return errForbidden("Keine Berechtigung: nur für Rollen mit der Kachel „" + name + "“ (z. B. Admin).")
	}
	return err
}

// withAdmin: Endpunkt nur fuer die Rolle "admin".
func (a *APIServer) withAdmin(fn handlerFunc) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		if _, err := a.requireAdmin(w, r); err != nil {
			return nil, err
		}
		return fn(w, r)
	}
}

// withTileOrStandpc: Kachel tile ODER signierte Anfrage eines Stand-PCs.
//
// Ohne eingerichteten Schluessel bzw. mit SCHIESSSTAND_STANDPC_AUTH=optional
// duerfen unsignierte Geraete (Anfrage ohne Rollen-Cookie) weiterhin zugreifen,
// sonst wuerden Stand-PCs ohne server_psk_hex ausgesperrt. Ein Browser hat
// immer ein Rollen-Cookie und braucht dann die Kachel.
func (a *APIServer) withTileOrStandpc(tile string, fn handlerFunc) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		if r.Header.Get(sigHeader) != "" && len(a.standpcPSK) > 0 {
			if err := sigVerify(a.standpcPSK, r); err != nil {
				return nil, &httpError{code: http.StatusUnauthorized, msg: "Stand-PC: " + err.Error()}
			}
			return fn(w, r)
		}
		if len(a.standpcPSK) == 0 || a.standpcAuthOptional {
			if _, err := r.Cookie(roleCookieName); errors.Is(err, http.ErrNoCookie) {
				return fn(w, r)
			}
		}
		if _, err := a.requireTile(w, r, tile); err != nil {
			return nil, tileDenied(tile, err)
		}
		return fn(w, r)
	}
}
