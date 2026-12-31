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
	"encoding/json"
	"errors"
	"net/http"
	"strings"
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

// ── Kachel-Rechte fuer Anwender-Funktionen (API) ────────────────────────────
//
// Die Kacheln der Anwender-Funktionen (Standsteuerung, Stammdaten, Wettkampf,
// Standaktion, Preisschiessen-Kasse, Archiv ...) wurden frueher nur in der
// Oberflaeche ausgeblendet. tileRules bindet die schreibenden Routen (und die
// Mitgliederliste) an die Kacheln der Seiten, die sie aufrufen: erlaubt ist,
// wer mindestens eine der genannten Kacheln hat. Schluessel = Routen-Muster
// genau wie in mux.HandleFunc (TestTileRulesRegistered prueft das).
//
// Ausnahmen: signierte Stand-PC-Anfragen; ohne Rollen-Cookie zaehlt die Rolle
// "Anwender", solange sie kein Passwort hat (wie resolveRole, ohne Sitzung
// anzulegen); Routen aus standpcRoutes ohne Cookie zusaetzlich, solange die
// Signatur nicht eingerichtet bzw. optional ist (wie withTileOrStandpc).

var userTiles = []string{"lanes", "stammdaten", "wettkampf", "standaktion", "ergebnisse",
	"auswertung", "archiv", "preisschiessen", "spiele", "meisterschaft"}

var tileRules = map[string][]string{
	// Standsteuerung
	"POST /api/lanes/init":                             {"lanes", "settings"},
	"POST /api/lanes/{no}/assign":                      {"lanes", "wettkampf", "standaktion"},
	"POST /api/lanes/stechen":                          {"lanes", "wettkampf", "auswertung"},
	"POST /api/lanes/{no}/time-start":                  {"lanes"},
	"POST /api/lanes/{no}/series-start":                {"lanes"},
	"PUT /api/lanes/{no}/ui-lock":                      {"lanes"},
	"POST /api/sessions/{id}/status":                   {"lanes", "wettkampf", "standaktion", "preisschiessen", "spiele"},
	"POST /api/transfer":                               {"standaktion", "lanes"},
	"POST /api/lanes/{no}/push-disciplines":            {"standaktion", "lanes"},
	"POST /api/lanes/{no}/local-sessions/{sid}/import": {"standaktion"},

	// Selbstbedienung am Stand (ruft der Stand-PC auf, siehe standpcRoutes)
	"POST /api/lanes/{no}/preisschiessen/scheibe":              {"preisschiessen", "lanes"},
	"POST /api/lanes/{no}/preisschiessen/buchen":               {"preisschiessen", "lanes"},
	"POST /api/lanes/{no}/preisschiessen/freigeben":            {"preisschiessen", "lanes"},
	"POST /api/lanes/{no}/preisschiessen/scheibe-abschliessen": {"preisschiessen", "lanes"},
	"GET /api/lanes/{no}/preisschiessen/teilnehmer-suche":      {"preisschiessen", "lanes"},
	"POST /api/lanes/{no}/preisschiessen/teilnehmer":           {"preisschiessen", "lanes"},
	"POST /api/lanes/{no}/preisschiessen/verlassen":            {"preisschiessen", "lanes"},
	"POST /api/lanes/{no}/wettkampf-selbstbedienung/starter":   {"wettkampf", "lanes"},
	"POST /api/lanes/{no}/ergebnis-ausgabe/mail":               {"lanes", "ergebnisse"},
	"POST /api/lanes/{no}/ergebnis-ausgabe/print":              {"lanes", "ergebnisse"},

	// Stammdaten
	"GET /api/shooters":                          userTiles, // Mitglieder mit Geburtsdatum
	"GET /api/shooters/list":                     userTiles,
	"POST /api/shooters":                         {"stammdaten", "lanes", "wettkampf", "standaktion", "preisschiessen", "spiele", "meisterschaft"},
	"POST /api/shooters/full":                    {"stammdaten", "preisschiessen", "meisterschaft"},
	"POST /api/shooters/import":                  {"stammdaten"},
	"PUT /api/shooters/{id}":                     {"stammdaten", "preisschiessen", "meisterschaft"},
	"DELETE /api/shooters/{id}":                  {"stammdaten"},
	"POST /api/shooters/recalculate-classes":     {"stammdaten"},
	"POST /api/gaue":                             {"stammdaten", "wettkampf"},
	"PUT /api/gaue/{id}":                         {"stammdaten"},
	"DELETE /api/gaue/{id}":                      {"stammdaten"},
	"POST /api/clubs":                            {"stammdaten", "wettkampf", "preisschiessen", "meisterschaft"},
	"PUT /api/clubs/{id}":                        {"stammdaten"},
	"DELETE /api/clubs/{id}":                     {"stammdaten"},
	"POST /api/clubs/import":                     {"stammdaten"},
	"POST /api/clubs/recalculate-member-counts":  {"stammdaten"},
	"POST /api/shooter-classes":                  {"stammdaten", "preisschiessen", "meisterschaft"},
	"PUT /api/shooter-classes/{id}":              {"stammdaten"},
	"DELETE /api/shooter-classes/{id}":           {"stammdaten"},
	"POST /api/shooter-classes/import":           {"stammdaten"},
	"POST /api/teams":                            {"stammdaten", "wettkampf"},
	"PUT /api/teams/{id}":                        {"stammdaten", "wettkampf"},
	"DELETE /api/teams/{id}":                     {"stammdaten", "wettkampf"},
	"POST /api/teams/{id}/members":               {"stammdaten", "wettkampf"},
	"DELETE /api/teams/{id}/members/{shooterID}": {"stammdaten", "wettkampf"},

	// Wettkampf
	"POST /api/competitions":                                   {"wettkampf"},
	"PUT /api/competitions/{id}":                               {"wettkampf"},
	"DELETE /api/competitions/{id}":                            {"wettkampf"},
	"PUT /api/competitions/{id}/status":                        {"wettkampf", "lanes"},
	"POST /api/competitions/{id}/participants":                 {"wettkampf", "lanes"},
	"DELETE /api/competitions/{id}/participants/{pid}":         {"wettkampf"},
	"POST /api/competitions/{id}/starters":                     {"wettkampf", "lanes", "standaktion"},
	"POST /api/competitions/{id}/starters/import-team":         {"wettkampf"},
	"PUT /api/competitions/{id}/starters/{sid}/role":           {"wettkampf"},
	"PUT /api/competitions/{id}/starters/{sid}/pair":           {"wettkampf", "lanes"},
	"DELETE /api/competitions/{id}/starters/{sid}":             {"wettkampf"},
	"POST /api/competitions/{id}/starters/{sid}/manual-result": {"wettkampf"},
	"POST /api/competitions/{id}/selbstbedienung":              {"wettkampf", "lanes"},
	"POST /api/competitions/{id}/selbstbedienung-alle":         {"wettkampf", "lanes"},
	"DELETE /api/competitions/{id}/selbstbedienung/{no}":       {"wettkampf", "lanes"},
	// Trainingswettkampf (training.go)
	"GET /api/competitions/{id}/training":                 {"wettkampf"},
	"POST /api/competitions/{id}/training/gegner":         {"wettkampf"},
	"PUT /api/competitions/{id}/training/gegner/{gid}":    {"wettkampf"},
	"DELETE /api/competitions/{id}/training/gegner/{gid}": {"wettkampf"},
	"POST /api/competitions/{id}/training/reset":          {"wettkampf", "lanes"},
	"POST /api/competitions/{id}/training/mannschaft":     {"wettkampf"},
	"GET /api/competitions/{id}/training/quellen":         {"wettkampf"},
	"POST /api/auswertungen":                              {"auswertung"},
	"DELETE /api/auswertungen/{id}":                       {"auswertung"},

	// Preisschiessen: Anmeldung/Kasse (Anlegen/Bearbeiten: requireManagePreisschiessen)
	"POST /api/preisschiessen/{id}/teilnehmer":                              {"preisschiessen", "standaktion"},
	"POST /api/preisschiessen/{id}/teilnehmer/recalculate-classes":          {"preisschiessen"},
	"GET /api/preisschiessen/{id}/teilnehmer":                               {"preisschiessen", "standaktion", "simulator", "lanes"},
	"GET /api/preisschiessen/{id}/teilnehmer/{tid}":                         {"preisschiessen", "standaktion", "simulator", "lanes"},
	"GET /api/preisschiessen/{id}/teilnehmer/{tid}/konto":                   {"preisschiessen", "standaktion"},
	"POST /api/preisschiessen/{id}/teilnehmer/{tid}/aufladung":              {"preisschiessen"},
	"POST /api/preisschiessen/{id}/teilnehmer/{tid}/auszahlung":             {"preisschiessen"},
	"POST /api/preisschiessen/{id}/teilnehmer/{tid}/bezahlen":               {"preisschiessen"},
	"POST /api/preisschiessen/{id}/kaeufe/{kid}/ruckgabe":                   {"preisschiessen"},
	"POST /api/preisschiessen/{id}/kaeufe/{kid}/label":                      {"preisschiessen"},
	"POST /api/preisschiessen/{id}/scheiben-einheiten/{unit}/manual-result": {"preisschiessen"},
	"POST /api/preisschiessen/{id}/teilnehmer/{tid}/manual-result":          {"preisschiessen"},
	"POST /api/preisschiessen/{id}/teilnehmer/{tid}/stand":                  {"preisschiessen"},
	"DELETE /api/preisschiessen/{id}/teilnehmer/{tid}/stand":                {"preisschiessen"},
	"POST /api/preisschiessen/{id}/lane-selfservice":                        {"preisschiessen"},
	"POST /api/preisschiessen/{id}/selbstbedienung-alle":                    {"preisschiessen"},
	"POST /api/preisschiessen/{id}/vereinsabend/pdf":                        {"preisschiessen"},
	"POST /api/preisschiessen/{id}/liste/pdf":                               {"preisschiessen"},

	// Archiv
	"GET /api/archive/events":         {"archiv"},
	"POST /api/archive/export":        {"archiv"},
	"POST /api/archive/export-delete": {"archiv"},
	"POST /api/archive/import":        {"archiv"},
}

// standpcRoutes: ruft der Stand-PC auf (signiert, sofern eingerichtet).
var standpcRoutes = map[string]bool{
	"POST /api/sessions/{id}/status":                           true,
	"POST /api/lanes/{no}/preisschiessen/scheibe":              true,
	"POST /api/lanes/{no}/preisschiessen/buchen":               true,
	"POST /api/lanes/{no}/preisschiessen/freigeben":            true,
	"POST /api/lanes/{no}/preisschiessen/scheibe-abschliessen": true,
	"GET /api/lanes/{no}/preisschiessen/teilnehmer-suche":      true,
	"POST /api/lanes/{no}/preisschiessen/teilnehmer":           true,
	"POST /api/lanes/{no}/preisschiessen/verlassen":            true,
	"POST /api/lanes/{no}/wettkampf-selbstbedienung/starter":   true,
	"POST /api/lanes/{no}/ergebnis-ausgabe/mail":               true,
	"POST /api/lanes/{no}/ergebnis-ausgabe/print":              true,
}

// withTileGate prueft tileRules vor dem eigentlichen Handler.
func (a *APIServer) withTileGate(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, pattern := mux.Handler(r)
		tiles, ok := tileRules[pattern]
		if ok {
			if code, msg := a.checkTileRule(w, r, pattern, tiles); code != 0 {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(code)
				json.NewEncoder(w).Encode(map[string]string{"error": msg})
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

// checkTileRule: 0 = erlaubt, sonst HTTP-Status + Meldung.
func (a *APIServer) checkTileRule(w http.ResponseWriter, r *http.Request, pattern string, tiles []string) (int, string) {
	if r.Header.Get(sigHeader) != "" && len(a.standpcPSK) > 0 {
		if err := sigVerify(a.standpcPSK, r); err != nil {
			return http.StatusUnauthorized, "Stand-PC: " + err.Error()
		}
		return 0, ""
	}
	var have []string
	if _, err := r.Cookie(roleCookieName); errors.Is(err, http.ErrNoCookie) {
		if standpcRoutes[pattern] && (len(a.standpcPSK) == 0 || a.standpcAuthOptional) {
			return 0, ""
		}
		var mitPasswort bool
		if err := a.store.pool.QueryRow(r.Context(),
			`SELECT password_hash IS NOT NULL FROM ui_roles WHERE role_key='anwender'`).Scan(&mitPasswort); err != nil {
			return http.StatusInternalServerError, err.Error()
		}
		if mitPasswort {
			return http.StatusUnauthorized, "Anmeldung erforderlich."
		}
		info, err := a.store.RoleInfo(r.Context(), "anwender")
		if err != nil {
			return http.StatusInternalServerError, err.Error()
		}
		have = info.Tiles
	} else {
		role, ok, err := a.resolveRole(w, r)
		if err != nil {
			return http.StatusInternalServerError, err.Error()
		}
		if !ok {
			return http.StatusUnauthorized, "Anmeldung erforderlich."
		}
		have = role.Tiles
	}
	for _, t := range tiles {
		if containsStr(have, t) {
			return 0, ""
		}
	}
	return http.StatusForbidden, "Keine Berechtigung: nur für Rollen mit der Kachel „" + tileListTitle(tiles) + "“."
}

var tileNames = map[string]string{
	"lanes": "Standsteuerung", "stammdaten": "Stammdaten", "wettkampf": "Wettkampf", "standaktion": "Standaktion",
	"ergebnisse": "Ergebnisse", "auswertung": "Auswertung", "archiv": "Archiv", "preisschiessen": "Preis- & Vereinsschießen",
	"spiele": "Spiele", "meisterschaft": "Meisterschaften", "settings": "Einstellungen", "simulator": "Simulator",
}

func tileListTitle(tiles []string) string {
	if len(tiles) > 3 {
		tiles = tiles[:3]
	}
	names := make([]string, len(tiles))
	for i, t := range tiles {
		names[i] = tileNames[t]
		if names[i] == "" {
			names[i] = t
		}
	}
	return strings.Join(names, "“ oder „")
}
