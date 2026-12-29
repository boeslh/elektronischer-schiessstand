package main

// shooter_classes_export.go: Sportklassen als CSV im Format des
// Sportklassen-Exports des Verwaltungstools - dasselbe Format, das der
// CSV-Import in den Stammdaten liest (ISO-8859-1, Semikolon, Spalten
// KLASSENNR;KLASSE;KlasseKURZ;ALTERVON;ALTERBIS;TYP;KLASSENTYP).

import (
	"bytes"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// GET /api/shooter-classes/export.csv
func (a *APIServer) exportShooterClassesCSV(w http.ResponseWriter, r *http.Request) {
	classes, err := a.store.ListShooterClasses(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	data := shooterClassesCSV(classes)
	w.Header().Set("Content-Type", "text/csv; charset=ISO-8859-1")
	w.Header().Set("Content-Disposition", `attachment; filename="sportklassen_`+time.Now().Format("20060102")+`.csv"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Write(data)
}

// shooterClassesCSV baut die Datei (Zeilenende CRLF wie das Verwaltungstool).
func shooterClassesCSV(classes []ShooterClass) []byte {
	var b strings.Builder
	b.WriteString("KLASSENNR;KLASSE;KlasseKURZ;ALTERVON;ALTERBIS;TYP;KLASSENTYP\r\n")
	num := func(p *int) string {
		if p == nil {
			return ""
		}
		return strconv.Itoa(*p)
	}
	for _, c := range classes {
		b.WriteString(strings.Join([]string{csvField(c.Code), csvField(c.Name), csvField(c.ShortName),
			num(c.MinAge), num(c.MaxAge), num(c.Type), num(c.Sex)}, ";"))
		b.WriteString("\r\n")
	}
	return latin1(b.String())
}

// csvField: das Format kennt keine Anfuehrungszeichen - Semikolon und
// Zeilenumbruch wuerden die Spalten verschieben und werden ersetzt.
func csvField(s string) string {
	return strings.NewReplacer(";", ",", "\r", " ", "\n", " ").Replace(strings.TrimSpace(s))
}

// latin1: UTF-8 -> ISO-8859-1; Zeichen ausserhalb (z.B. €) werden zu "?".
func latin1(s string) []byte {
	var out bytes.Buffer
	for _, r := range s {
		if r < 256 {
			out.WriteByte(byte(r))
		} else {
			out.WriteByte('?')
		}
	}
	return out.Bytes()
}
