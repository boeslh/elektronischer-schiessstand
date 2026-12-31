package main

// httperr.go: HTTP-Status fuer Fehler aus Handlern (api.go h()).
//
// Eingabefehler sollen als 4xx mit verstaendlicher Meldung beim Aufrufer
// ankommen, nicht als 500 mit roher Datenbank-Meldung: kaputtes JSON,
// ungueltige UUID/Zahl, fehlender Verweis, Loeschen noch verwendeter
// Datensaetze. 500 bleibt fuer echte Serverfehler.

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func errNotFound(msg string) error {
	return &httpError{code: http.StatusNotFound, msg: msg}
}

// fkTabellen: Anzeigename der verweisenden Tabelle bei "wird noch verwendet".
var fkTabellen = map[string]string{
	"starters": "Starter", "sessions": "Ergebnisse (Sessions)", "event_participants": "Teilnehmer",
	"shooters": "Schützen", "clubs": "Vereine", "teams": "Mannschaften", "team_members": "Mannschaftsmitglieder",
	"events": "Wettkämpfe", "ps_teilnehmer": "Preisschießen-Teilnehmer", "ps_scheiben": "Preisschießen-Scheiben",
	"shots": "Schüsse", "disciplines": "Disziplinen", "ms_starter": "Meisterschafts-Starter",
}

// classifyErr liefert HTTP-Status und Meldung fuer einen Handler-Fehler.
func classifyErr(r *http.Request, err error) (int, string) {
	var he *httpError
	if errors.As(err, &he) {
		return he.code, he.msg
	}
	switch {
	case errors.Is(err, ErrLaneBusy), errors.Is(err, ErrLaneInSelfService), errors.Is(err, ErrDisciplinePaperOnly),
		errors.Is(err, ErrResultExists), errors.Is(err, ErrNoMaintenance), errors.Is(err, ErrShooterBusy), errors.Is(err, ErrStarterExists):
		return http.StatusConflict, err.Error()
	case errors.Is(err, ErrWrongPassword):
		return http.StatusUnauthorized, err.Error()
	case errors.Is(err, ErrUnknownRole):
		return http.StatusBadRequest, err.Error()
	}

	var se *json.SyntaxError
	var ue *json.UnmarshalTypeError
	if errors.As(err, &se) || errors.As(err, &ue) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return http.StatusBadRequest, "ungültige Anfrage (JSON): " + err.Error()
	}
	var ne *strconv.NumError
	if errors.As(err, &ne) {
		return http.StatusBadRequest, "ungültige Zahl: " + ne.Num
	}

	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		switch pe.Code {
		case "22P02", "22003", "22007", "22008", "22023", "22001", "23502", "23514":
			// ungueltige UUID/Zahl/Datum, Wert zu gross/lang, Pflichtfeld, CHECK
			return http.StatusBadRequest, "ungültiger Wert in der Anfrage"
		case "23503":
			if r.Method == http.MethodDelete {
				name := fkTabellen[pe.TableName]
				if name == "" {
					name = "anderen Daten"
				}
				return http.StatusConflict, "Kann nicht gelöscht werden: wird noch von " + name + " verwendet – diese zuerst entfernen."
			}
			return http.StatusBadRequest, "Verweis auf einen nicht vorhandenen Datensatz"
		case "23505":
			return http.StatusConflict, "Eintrag existiert bereits"
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return http.StatusNotFound, strings.Replace(err.Error(), pgx.ErrNoRows.Error(), "nicht gefunden", 1)
	}
	return http.StatusInternalServerError, err.Error()
}
