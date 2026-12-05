// glueck_script.go – Zeichnung der Glücksscheiben im Browser (drawGlueck).
// glueck.js ist eine unveränderte Kopie von server/web/glueck.js
// (server/glueck_test.go prüft die Gleichheit).
package main

import _ "embed"

//go:embed glueck.js
var glueckJS string
