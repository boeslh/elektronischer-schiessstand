// ============================================================================
// spiel_engine.go – gemeinsame Spielregeln aller Spiele der Kachel "Spiele".
//
// Ein Spiel ist ein Modul (spielModul) mit eigenem Spielbrett und eigener
// Zugregel. Alles Übrige ist für alle Spiele gleich und steht hier:
//   - Vorwärtszug: Ganzring (0..10) oder nur die Zehntelstelle (9,7 -> 7),
//     beim Anlegen des Spiels gewählt; 0 = kein Zug
//   - Rückwärtszug (Option "rueck", Standard "ohne"): derselbe Schuss zieht
//     danach um Ganzring bzw. Zehntelstelle zurück (9,7 Ganzring/Zehntel:
//     +9, dann -7); wer mit dem Vorwärtszug ins Ziel kommt, zieht nicht zurück
//   - Zugreihenfolge: Reihenfolge der Spielerliste, wer im Ziel ist oder von
//     der Spielleitung pausiert wurde, wird übersprungen
//   - Ende: sobald die Plätze 1..3 feststehen (bei 2-3 Spielern: bis nur noch
//     einer übrig ist) oder - Option "runden" - wenn nach dem ersten
//     Zieleinlauf jeder übrige Spieler noch so viele Züge hatte; die übrigen
//     Plätze nach erreichter Position. Die Spielleitung kann das Spiel auch
//     vorzeitig so werten lassen (Ereignis "ende").
//
// Der Zustand ergibt sich immer vollständig aus Spielbrett, Optionen und der
// Folge der Ereignisse (gewertete Schusswerte, Pausen; spielNachspielen) -
// so funktionieren "Zug zurücknehmen" und die Wiedergabe ohne gespeicherte
// Zwischenstände.
// ============================================================================
package main

import (
	"encoding/json"
	"math"
	"sort"
	"strconv"
)

// SpielOptionen: beim Anlegen gewählte Einstellungen.
type SpielOptionen struct {
	Wert string `json:"wert"` // Vorwärtszug: "ring" | "zehntel"
	// Rückwärtszug aus demselben Schuss: "ohne" | "ring" | "zehntel"
	Rueck string `json:"rueck,omitempty"`
	// Pferderennen: Streckenlänge "60" | "80" | "100", Hindernisse
	// "hindernis" (Hürden + Wassergraben) | "flach"
	Laenge      string `json:"laenge,omitempty"`
	Hindernisse string `json:"hindernisse,omitempty"`
	// Pferderennen: Mindestzug, um über eine Hürde zu springen (1..10)
	Huerde int `json:"huerde,omitempty"`
	// Fuchsjagd: Vorsprung des Fuchses in Feldern (1..20)
	Vorsprung int `json:"vorsprung,omitempty"`
	// Ringkampf: Vorrat je Wert (2..20, direkte Anzahl); Faktor nur in
	// alten Spielen (Vorrat = Faktor × Spieleranzahl); schlechtester Wert,
	// der noch zählt
	Vorrat int `json:"vorrat,omitempty"`
	// Tauziehen: Abstand der Markierungen von der Mitte (5..100); Teams =
	// Mannschaft je Spieler (0 Rot, 1 Blau) – keine Auswahl-Option, wird aus
	// der Spielerliste übernommen (spielEingabe.pruefen)
	Markierung int `json:"markierung,omitempty"`
	// Turmbau: Höhe des Turms in Reihen (5..10)
	Hoehe   int   `json:"hoehe,omitempty"`
	Teams   []int `json:"teams,omitempty"`
	Faktor  int   `json:"faktor,omitempty"`
	MinWert int   `json:"minwert,omitempty"`
	// Scheibe: "ring" (normale LG/LP-Ringscheibe) | "spiel" (Spielscheibe
	// 401/402: Ringe 1..6, Sechstel 1..6 statt Zehntel, siehe glueck.go)
	Scheibe string `json:"scheibe,omitempty"`
	Ziel    string `json:"ziel"` // Schlammrennen: "genau" (mit Rückprall) | "ueber"
	// Runden: höchstens so viele Züge je übrigem Spieler nach dem ersten
	// Zieleinlauf (1..99; 0 = unbegrenzt, nur alte Spiele); Ringkampf:
	// Schüsse je Spieler insgesamt
	Runden int `json:"runden,omitempty"`
	// StandAnzeige: Spielbrett verkleinert rechts unten in der Anzeige am
	// Stand-PC einblenden (für alle Spieltypen, keine Typ-Option).
	StandAnzeige bool `json:"stand_anzeige,omitempty"`
}

// Schritt: ein Feld auf dem Weg eines Zugs (für die Animation).
//
//	Art: "lauf" | "prall" (Rückprall am Ziel) | "sprung" (besetztes Feld
//	übersprungen) | "rutsche"
type Schritt struct {
	Feld int    `json:"f"`
	Art  string `json:"a"`
}

// ZugErgebnis: was ein gewerteter Schuss bewirkt hat.
type ZugErgebnis struct {
	Spieler int       `json:"spieler"`
	Wert    int       `json:"wert"`
	Rueck   int       `json:"rueck,omitempty"` // Rückwärtszug (0 = keiner)
	Von     int       `json:"von"`
	Nach    int       `json:"nach"`
	Pfad    []Schritt `json:"pfad"`
	Text    string    `json:"text"`
	Ziel    bool      `json:"ziel,omitempty"`
	Platz   int       `json:"platz,omitempty"`
	// Entscheidet: der Zug entscheidet das Spiel (z.B. Fuchs gefangen) –
	// ein Rückwärtszug aus demselben Schuss entfällt
	Entscheidet bool `json:"entscheidet,omitempty"`
	// Ringkampf: geholter Wert (0 = nichts geholt)
	Genommen int `json:"genommen,omitempty"`
	// Tauziehen: Seillage nach dem Zug
	Seil *int `json:"seil,omitempty"`
	// Turmbau: gesetzter Stein [Mannschaft, Reihe, Platz]
	Stein []int `json:"stein,omitempty"`
}

// SpielZustand: Positionen, Plätze, wer am Zug ist.
type SpielZustand struct {
	Pos      []int  `json:"pos"`
	Platz    []int  `json:"platz"` // 0 = noch im Spiel
	Dran     int    `json:"dran"`  // Index in der Spielerliste, -1 = niemand (Ende oder alle pausiert)
	Zuege    int    `json:"zuege"`
	Ende     bool   `json:"ende"`
	Pausiert []bool `json:"pausiert"`  // von der Spielleitung pausiert (setzt aus)
	NachZiel []int  `json:"nach_ziel"` // Züge je Spieler nach dem ersten Zieleinlauf
	Runde    int    `json:"runde"`     // laufende Runde nach dem ersten Zieleinlauf (0 = noch keiner im Ziel)
	// Ringkampf (nur gesetzt, wenn das Modul sie braucht):
	//   Vorrat   – übrige Anzahl je Wert (Index = Wert)
	//   Schuesse – gewertete Schüsse je Spieler; gesetzt = "runden" zählt
	//              alle Schüsse (nicht erst nach dem ersten Zieleinlauf)
	//   Anzahl   – geholte Werte je Spieler (Gleichstand: mehr ist besser)
	Vorrat   []int `json:"vorrat,omitempty"`
	Schuesse []int `json:"schuesse,omitempty"`
	Anzahl   []int `json:"anzahl,omitempty"`
	// Tauziehen: Seillage (negativ = zu Rot, positiv = zu Blau) und
	// Schüsse je Mannschaft
	Seil      int   `json:"seil,omitempty"`
	TeamZuege []int `json:"team_zuege,omitempty"`
	// Turmbau: aktuelle Reihe je Mannschaft und welche Steine der aktuellen
	// Reihe schon gesetzt sind
	Reihe  []int    `json:"reihe,omitempty"`
	Belegt [][]bool `json:"belegt,omitempty"`
}

// spielEreignis: ein Eintrag der Spielfolge zum Nachspielen.
//
//	Art "schuss" (Wert/Rueck = Zugweite vor/zurück des Spielers, der dran
//	ist), "pause",
//	"weiter" (Spieler), "ende" (vorzeitig werten)
type spielEreignis struct {
	Art     string
	Spieler int
	Wert    int
	Rueck   int
}

// SpielOptionDef beschreibt eine Auswahl beim Anlegen (für die Oberfläche).
type SpielOptionDef struct {
	Key      string            `json:"key"`
	Label    string            `json:"label"`
	Standard string            `json:"standard"`
	Werte    []SpielOptionWert `json:"werte,omitempty"`
	// Typ "zahl": freie Zahl Min..Max statt Auswahl
	Typ   string `json:"typ,omitempty"`
	Min   int    `json:"min,omitempty"`
	Max   int    `json:"max,omitempty"`
	Hilfe string `json:"hilfe,omitempty"`
}

type SpielOptionWert struct {
	V     string `json:"v"`
	Label string `json:"label"`
}

// SpielTypInfo: Katalogeintrag eines Spiels.
type SpielTypInfo struct {
	Key          string           `json:"key"`
	Name         string           `json:"name"`
	Beschreibung string           `json:"beschreibung"`
	Icon         string           `json:"icon,omitempty"` // Emoji für die Spielauswahl (Kacheln)
	Optionen     []SpielOptionDef `json:"optionen"`
	// Mannschaftsspiele: Namen der Mannschaften (Auswahl je Spieler)
	Mannschaften []string `json:"mannschaften,omitempty"`
}

type spielModul interface {
	Info() SpielTypInfo
	// Brett liefert das Spielbrett zu den (normalisierten) Optionen, wird
	// beim Anlegen gespeichert.
	Brett(o SpielOptionen) json.RawMessage
	// Bewege führt den Zug von Spieler sp mit Wert wert aus (negativ =
	// Rückwärtszug). pos enthält die Positionen aller Spieler, fertig die
	// bereits im Ziel.
	Bewege(brett json.RawMessage, o SpielOptionen, pos []int, fertig []bool, sp, wert int) ZugErgebnis
}

// Gemeinsame Option für alle Spiele: welcher Teil des Schusses zählt.
var spielOptionWert = SpielOptionDef{
	Key: "wert", Label: "Vorwärtszug", Standard: "ring",
	Werte: []SpielOptionWert{
		{V: "ring", Label: "Ganzring (0–10)"},
		{V: "zehntel", Label: "Zehntelstelle (9,7 → 7) bzw. Sechstel"},
	},
}

// Gemeinsame Option: normale Ringscheibe oder Spielscheibe (Ringe 1–6).
var spielOptionScheibe = SpielOptionDef{
	Key: "scheibe", Label: "Scheibe", Standard: "spiel", // Nutzerwunsch 2026-12-06: Spielscheibe als Standard
	Werte: []SpielOptionWert{
		{V: "ring", Label: "Normale Ringscheibe (1–10)"},
		{V: "spiel", Label: "Spielscheibe (Ringe 1–6)"},
	},
	Hilfe: "Spielscheibe: sechs Ringe im Spiegel der normalen LG-/LP-Scheibe, Werte 1–6 wie ein Würfel. " +
		"Statt der Zehntel zählen Sechstel 1–6 (4,3 = Ring 4, Sechstel 3); außerhalb der Ringe 0.",
}

// spielscheibe: Spielscheibe 1–6 statt normaler Ringscheibe.
func (o SpielOptionen) spielscheibe() bool { return o.Scheibe == "spiel" }

// Option für Rennspiele: derselbe Schuss zieht danach zurück.
var spielOptionRueck = SpielOptionDef{
	Key: "rueck", Label: "Rückwärtszug", Standard: "ohne",
	Werte: []SpielOptionWert{
		{V: "ohne", Label: "ohne"},
		{V: "ring", Label: "Ganzring (0–10)"},
		{V: "zehntel", Label: "Zehntelstelle (9,7 → 7) bzw. Sechstel"},
	},
	Hilfe: "Derselbe Schuss zieht erst vorwärts, dann um diesen Wert zurück " +
		"(z. B. 9,7 mit Ganzring vor und Zehntelstelle zurück: 9 vor, 7 zurück).",
}

// Option für Rennspiele: Spieldauer nach dem ersten Zieleinlauf begrenzen.
var spielOptionRunden = SpielOptionDef{
	Key: "runden", Label: "Runden nach dem ersten Zieleinlauf", Typ: "zahl", Standard: "5", Min: 1, Max: 99,
	Hilfe: "Ist der erste Spieler im Ziel, hat jeder übrige Spieler noch so viele Züge; " +
		"danach entscheidet die erreichte Position.",
}

// Optionale Erweiterungen eines Spielmoduls:
//
//	spielStartPos  – eigene Startpositionen (z.B. Vorsprung des Fuchses)
//	spielNachZug   – eigene Siegbedingung nach jedem Zug; true = Spiel
//	                 entschieden (das Modul setzt die Plätze), sonst gelten
//	                 die gemeinsamen Regeln (Plätze 1..3, Runden)
//	spielMinSpieler – Mindestzahl an Spielern (sonst 1)
//	spielStartZustand – eigener Anfangszustand (z.B. Vorrat des Ringkampfs)
//	spielZugZustand – Zug mit Zugriff auf den ganzen Zustand statt Bewege
//	                 (z.B. Vorrat verbrauchen); setzt Nach = neue Position
type spielStartPos interface {
	StartPos(brett json.RawMessage, o SpielOptionen, pos []int)
}

// spielReihenfolge – eigene Zugreihenfolge (z.B. Mannschaften abwechselnd):
//
//	liefert, wer als Nächstes dran ist (-1 = niemand, z.B. alle pausiert)
//
// spielWertung – eigene Wertung bei "Jetzt werten" (z.B. nach Seillage)
// spielMannschaften – Spieler werden Mannschaften zugeordnet (Teams)
type spielReihenfolge interface {
	Naechster(brett json.RawMessage, o SpielOptionen, z *SpielZustand) int
}
type spielWertung interface {
	Werten(brett json.RawMessage, o SpielOptionen, z *SpielZustand)
}
type spielMannschaften interface {
	Mannschaften() []string
}

// reihenfolge: eigene Zugreihenfolge des Moduls anwenden.
func reihenfolge(m spielModul, brett json.RawMessage, o SpielOptionen, z *SpielZustand) {
	if r, ok := m.(spielReihenfolge); ok && !z.Ende {
		z.Dran = r.Naechster(brett, o, z)
	}
}

// spielWerten: "Jetzt werten" – eigene Wertung des Moduls oder nach Position.
func spielWerten(m spielModul, brett json.RawMessage, o SpielOptionen, z *SpielZustand) {
	if w, ok := m.(spielWertung); ok {
		w.Werten(brett, o, z)
		z.Ende, z.Dran = true, -1
		return
	}
	z.werten()
}

type spielStartZustand interface {
	StartZustand(brett json.RawMessage, o SpielOptionen, z *SpielZustand)
}
type spielZugZustand interface {
	ZugMitZustand(brett json.RawMessage, o SpielOptionen, z *SpielZustand, sp, wert int) ZugErgebnis
}
type spielNachZug interface {
	NachZug(brett json.RawMessage, o SpielOptionen, z *SpielZustand, sp int, e *ZugErgebnis) bool
}
type spielMinSpieler interface {
	MinSpieler() int
}

// startZustand: Anfangszustand eines Spiels (Startpositionen des Moduls).
func startZustand(m spielModul, brett json.RawMessage, o SpielOptionen, n int) SpielZustand {
	z := neuerZustand(n)
	if s, ok := m.(spielStartPos); ok {
		s.StartPos(brett, o, z.Pos)
	}
	if s, ok := m.(spielStartZustand); ok {
		s.StartZustand(brett, o, &z)
	}
	return z
}

var spielModule = map[string]spielModul{}

func registriereSpiel(m spielModul) { spielModule[m.Info().Key] = m }

// SpielTypen: alle Spiele, sortiert nach Name.
func SpielTypen() []SpielTypInfo {
	out := []SpielTypInfo{}
	for _, m := range spielModule {
		info := m.Info()
		if mm, ok := m.(spielMannschaften); ok {
			info.Mannschaften = mm.Mannschaften()
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// normalisiereOptionen setzt fehlende/ungültige Optionen auf den Standard.
func normalisiereOptionen(m spielModul, o SpielOptionen) SpielOptionen {
	raw, _ := json.Marshal(o)
	mp := map[string]any{}
	_ = json.Unmarshal(raw, &mp)
	out := map[string]any{}
	for _, d := range m.Info().Optionen {
		if d.Typ == "zahl" {
			n, ok := 0, false
			switch v := mp[d.Key].(type) {
			case float64:
				n, ok = int(v), v == math.Trunc(v)
			case string:
				var err error
				n, err = strconv.Atoi(v)
				ok = err == nil
			}
			if !ok || n < d.Min || n > d.Max {
				n, _ = strconv.Atoi(d.Standard)
			}
			out[d.Key] = n
			continue
		}
		v, _ := mp[d.Key].(string)
		ok := false
		for _, w := range d.Werte {
			if v == w.V {
				ok = true
			}
		}
		if !ok {
			v = d.Standard
		}
		out[d.Key] = v
	}
	raw, _ = json.Marshal(out)
	var res SpielOptionen
	_ = json.Unmarshal(raw, &res)
	return res
}

// mitZehntel: die Zehntelstelle zählt (vor oder zurück) - dann wird die
// Scheibe mit Zehntelwertung belegt.
func (o SpielOptionen) mitZehntel() bool { return o.Wert == "zehntel" || o.Rueck == "zehntel" }

// RueckWert: Rückwärtszug aus dem Schuss (0 ohne Rückwärtszug).
func RueckWert(o SpielOptionen, ring int, decimal float64) int {
	if o.Rueck != "ring" && o.Rueck != "zehntel" {
		return 0
	}
	return SchussWert(o.Rueck, ring, decimal)
}

// SchussWert: Zugweite aus dem Schuss. Ganzring 0..10, Zehntel nur die
// Stelle hinter dem Komma (10,0 -> 0, 9,7 -> 7).
func SchussWert(art string, ring int, decimal float64) int {
	if art == "zehntel" {
		z := int(math.Round(decimal*10)) % 10
		if z < 0 {
			z = 0
		}
		return z
	}
	if ring < 0 {
		return 0
	}
	return ring
}

func neuerZustand(n int) SpielZustand {
	return SpielZustand{Pos: make([]int, n), Platz: make([]int, n), Dran: 0,
		Pausiert: make([]bool, n), NachZiel: make([]int, n)}
}

// vervollstaendigen: Zustände ohne die neueren Felder (alte Spiele) auffüllen.
func (z *SpielZustand) vervollstaendigen() {
	n := len(z.Pos)
	if len(z.Pausiert) != n {
		z.Pausiert = make([]bool, n)
	}
	if len(z.NachZiel) != n {
		z.NachZiel = make([]int, n)
	}
}

// benoetigtImZiel: so viele Spieler müssen im Ziel sein, damit das Spiel
// endet (Plätze 1..3; bei 2-3 Spielern bis einer übrig ist).
func benoetigtImZiel(n int) int {
	if n <= 1 {
		return 1
	}
	return min(3, n-1)
}

func (z *SpielZustand) imZiel() int {
	k := 0
	for _, p := range z.Platz {
		if p > 0 {
			k++
		}
	}
	return k
}

// hatZuegeUebrig: Spieler i darf (Rundenbegrenzung) noch ziehen.
func (z *SpielZustand) hatZuegeUebrig(o SpielOptionen, i int) bool {
	if z.Schuesse != nil { // Ringkampf: Runden = Schüsse je Spieler
		return z.Platz[i] == 0 && (o.Runden <= 0 || z.Schuesse[i] < o.Runden)
	}
	return z.Platz[i] == 0 && (z.imZiel() == 0 || o.Runden <= 0 || z.NachZiel[i] < o.Runden)
}

// werten beendet das Spiel: restliche Plätze nach Position (weiter vorne =
// besser), bei Gleichstand nach Anzahl (Ringkampf), dann Zugreihenfolge.
func (z *SpielZustand) werten() {
	platz := z.imZiel()
	var rest []int
	for i := range z.Pos {
		if z.Platz[i] == 0 {
			rest = append(rest, i)
		}
	}
	sort.SliceStable(rest, func(a, b int) bool {
		i, j := rest[a], rest[b]
		if z.Pos[i] != z.Pos[j] || len(z.Anzahl) != len(z.Pos) {
			return z.Pos[i] > z.Pos[j]
		}
		return z.Anzahl[i] > z.Anzahl[j]
	})
	for _, i := range rest {
		platz++
		z.Platz[i] = platz
	}
	z.Ende, z.Dran = true, -1
}

// weiterGeben bestimmt, wer als Nächstes dran ist: der erste Spieler nach
// ab (zyklisch, ab selbst zuletzt), der weder im Ziel noch pausiert ist und
// noch Züge übrig hat. Ist keiner mehr übrig, endet das Spiel - außer es
// warten noch pausierte Spieler mit Zügen (dann Dran = -1).
func (z *SpielZustand) weiterGeben(o SpielOptionen, ab int) {
	n := len(z.Pos)
	if z.imZiel() >= benoetigtImZiel(n) {
		z.werten()
		return
	}
	z.Dran = -1
	for k := 1; k <= n; k++ {
		i := ((ab+k)%n + n) % n
		if !z.Pausiert[i] && z.hatZuegeUebrig(o, i) {
			z.Dran = i
			break
		}
	}
	wartend := false
	minNach := -1
	for i := range z.Pos {
		if z.hatZuegeUebrig(o, i) {
			wartend = true
			nz := z.NachZiel[i]
			if z.Schuesse != nil {
				nz = z.Schuesse[i]
			}
			if minNach < 0 || nz < minNach {
				minNach = nz
			}
		}
	}
	if !wartend {
		z.werten()
		return
	}
	if z.imZiel() > 0 || z.Schuesse != nil {
		z.Runde = minNach + 1
	}
}

// spielZug führt einen gewerteten Zug des Spielers aus, der dran ist.
func spielZug(m spielModul, brett json.RawMessage, o SpielOptionen, z *SpielZustand, wert, rueck int) ZugErgebnis {
	z.vervollstaendigen()
	n := len(z.Pos)
	sp := z.Dran
	fertig := make([]bool, n)
	for i, p := range z.Platz {
		fertig[i] = p > 0
	}
	schonImZiel := z.imZiel() > 0
	var e ZugErgebnis
	if mz, ok := m.(spielZugZustand); ok {
		e = mz.ZugMitZustand(brett, o, z, sp, wert)
	} else {
		e = m.Bewege(brett, o, append([]int(nil), z.Pos...), fertig, sp, wert)
	}
	if rueck > 0 && !e.Ziel && !e.Entscheidet {
		pos := append([]int(nil), z.Pos...)
		pos[sp] = e.Nach
		r := m.Bewege(brett, o, pos, fertig, sp, -rueck)
		if wert <= 0 {
			e.Text = "0 vor"
		}
		e.Text += " · " + r.Text
		e.Pfad = append(e.Pfad, r.Pfad...)
		e.Nach, e.Ziel, e.Rueck = r.Nach, r.Ziel, rueck
	}
	e.Spieler, e.Wert = sp, wert
	z.Pos[sp] = e.Nach
	z.Zuege++
	if schonImZiel {
		z.NachZiel[sp]++
	}
	if nz, ok := m.(spielNachZug); ok && nz.NachZug(brett, o, z, sp, &e) {
		z.Ende, z.Dran = true, -1
		return e
	}
	if e.Ziel {
		z.Platz[sp] = z.imZiel() + 1
		e.Platz = z.Platz[sp]
	}
	z.weiterGeben(o, sp)
	reihenfolge(m, brett, o, z)
	return e
}

// spielPausieren setzt Spieler sp aus bzw. lässt ihn wieder mitspielen.
func spielPausieren(m spielModul, brett json.RawMessage, o SpielOptionen, z *SpielZustand, sp int, pause bool) {
	defer reihenfolge(m, brett, o, z)
	z.vervollstaendigen()
	if z.Ende || sp < 0 || sp >= len(z.Pos) {
		return
	}
	z.Pausiert[sp] = pause
	switch {
	case pause && z.Dran == sp:
		z.weiterGeben(o, sp)
	case !pause && z.Dran < 0:
		z.weiterGeben(o, sp-1)
	case pause:
		z.weiterGeben(o, z.Dran-1) // Ende/Runde neu bestimmen, Dran bleibt
	}
}

// spielNachspielen berechnet den Zustand aus allen Ereignissen.
func spielNachspielen(m spielModul, brett json.RawMessage, o SpielOptionen, n int, ev []spielEreignis) (SpielZustand, []ZugErgebnis) {
	z := startZustand(m, brett, o, n)
	var erg []ZugErgebnis
	for _, e := range ev {
		if z.Ende {
			break
		}
		switch e.Art {
		case "schuss":
			if z.Dran >= 0 {
				erg = append(erg, spielZug(m, brett, o, &z, e.Wert, e.Rueck))
			}
		case "pause", "weiter":
			spielPausieren(m, brett, o, &z, e.Spieler, e.Art == "pause")
		case "ende":
			spielWerten(m, brett, o, &z)
		}
	}
	return z, erg
}

// schussFolge: Hilfe für Tests - nur Schüsse.
func schussFolge(werte ...int) []spielEreignis {
	out := make([]spielEreignis, len(werte))
	for i, w := range werte {
		out[i] = spielEreignis{Art: "schuss", Wert: w}
	}
	return out
}
