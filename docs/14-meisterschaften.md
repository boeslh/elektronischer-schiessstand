# 14. Meisterschaften

Die Kachel **Meisterschaften** verwaltet Meisterschaften auf Vereins-, Gau-,
Bezirks-, Landes- und Bundesebene. Alle laufen gleich ab:

1. Die Planung kommt aus dem Planungsprogramm (Import) oder wird hier
   angelegt: Durchgänge je Disziplin und Klasse mit den Ständen.
2. Vor dem Durchgang lässt sich die Planung ändern, etwa wenn sich eine
   Mannschaft geändert hat oder ein Stand ausfällt.
3. **Stände belegen** bringt alle Starts eines Durchgangs auf ihre Stände.
4. Aus den Ergebnissen entstehen Ergebnislisten je Disziplin und Klasse (Einzel
   und Mannschaft), als PDF und als XML für das Planungsprogramm.
5. Für die Platzierten werden Einzel- und Mannschaftsurkunden gedruckt.

Die Seite zeigt zuerst alle Meisterschaften. **+ Neue Meisterschaft** legt eine
an (Name, Ebene, Sportjahr, Beginn), ein Klick auf eine Zeile öffnet sie.
**Urkunden-Vorlagen** führt zu den Vorlagen, die für alle Meisterschaften gelten.

## Reiter einer Meisterschaft

| Reiter | Inhalt |
|---|---|
| **Allgemein** | Name (steht auf Listen und Urkunden), Ebene, Sportjahr, Veranstalter, Zeitraum, Schießort dieser Anlage, Schützen je Mannschaft (Standard 3), Status. Für die Urkunden: Vorlage Einzel und Mannschaft, Urkunden für Platz 1 bis N, Ort, Datum (leer = Druckdatum) und Unterzeichner. |
| **Import** | Planung aus dem Planungsprogramm übernehmen, siehe unten. |
| **Disziplinen** | Disziplinen der Ausschreibung (Nummer, z. B. 1.10, und Name) mit der eigenen Disziplin, nach der geschossen und gewertet wird (Schusszahl, Serien, Ringe oder Zehntel). Name und ID für den XML-Export lassen sich eigens festlegen. **Schützen je Mannschaft** je Disziplin (leer = Angabe der Meisterschaft); Mix- und Mehrkampf-Disziplinen werden beim Import mit 2 angelegt. |
| **Durchgänge** | Planung je Durchgang, siehe unten. |
| **Mannschaften** | Mannschaften je Disziplin und Mannschaftsklasse mit ihren Schützen. |
| **Ergebnisse** | Ergebnislisten am Bildschirm, als PDF und als XML. |
| **Urkunden** | Urkunden drucken. |

## Import aus dem Planungsprogramm

Eingelesen wird die CSV-Datei des Planungsprogramms (Semikolon, eine Zeile je
Start, z. B. „Gaumeisterschaft_2023.csv“) oder eine Meyton-Starterliste
(siehe [unten](#meyton-starterliste)). Format und Zeichensatz (ISO-8859-1
oder UTF-8) werden erkannt.

1. Datei wählen → **Vorschau**. Angezeigt werden die Zahl der Starts,
   Durchgänge und Mannschaften, wie viele Schützen, Vereine und Klassen neu
   angelegt werden, und Hinweise (z. B. Starts ohne Durchgang). Ist schon
   eine Planung vorhanden, zeigt die Vorschau die Änderungen: **neue Starts**,
   **umgeplant** (Durchgang oder Stand), **Mannschaft geändert** und **nicht
   in der Datei**. Starts, die nicht in der Datei stehen, bleiben unverändert;
   gezählt werden nur Disziplinen, die in der Datei vorkommen.
2. Jeder Disziplin der Ausschreibung eine eigene Disziplin zuordnen. Ein
   Vorschlag ist vorbelegt: eigene Disziplin mit derselben Regelnummer
   (Ausschreibung 2.10 → Disziplin mit Regelnummer 2.10), bei mehreren die
   mit den meisten Wertungsschüssen (LP-40 statt LP-20); ohne passende
   Regelnummer über den Namen (Luftgewehr → LG-40 usw.).
3. Bei den Schießorten ankreuzen, welcher an dieser Anlage liegt. Durchgänge
   an anderen Orten werden nicht auf die Stände gebracht, ihre Ergebnisse
   lassen sich nachtragen.
4. **Importieren**.

Abgleich mit den Stammdaten:

- Schützen über die Passnummer, Vereine über die Vereinsnummer, Klassen über
  die Klassennummer. Fehlende werden angelegt, bei vorhandenen Schützen wird
  nur ein fehlendes Geburtsdatum oder Geschlecht ergänzt.
- Der Verein des Starts ist der Verein aus der Datei, auch wenn der Schütze
  einen anderen Stammverein hat.
- Durchgang = Datum, Uhrzeit, Ort und Nummer aus der Datei. Mehrere
  Durchgänge zur selben Zeit sind möglich. Starts mit Durchgang 0 bleiben
  „ungeplant“.
- Mannschaften aus Verein, Disziplin, Mannschaftsklasse und
  Mannschaftsnummer, die Schützen aus den Spalten „Mannschaftsschütze 2/3“.

Ein erneuter Import derselben Meisterschaft aktualisiert Durchgänge, Stände,
Klassen und Mannschaften. Vorhandene Starts werden nicht doppelt angelegt.

### Meyton-Starterliste

Textdatei ohne Kopfzeile, eine Zeile je Start, z. B.

```
2817;"Muster, Max";41800000;"SV Beispiel 1";1;"SV Beispiel";418099;5;-c;"14";-t;"LP Herren III";-m;"210040";-D;"202302041630"
```

| Feld | Inhalt |
|---|---|
| 1 | Kennung des Starts (nicht die Startnummer) |
| 2, 3 | „Nachname, Vorname“, Passnummer |
| 4, 5 | Mannschaft („Verein 1“) und 1 = Mannschaftsschütze; bei 0 steht in Feld 4 der Verein |
| 6, 7 | Verein und Vereinsnummer |
| 8 | Stand |
| `-c`, `-t` | Klassennummer und Klasse |
| `-m` | Disziplinkennzahl: Regelnummer und Zahl der Wertungsschüsse, z. B. 210040 = 2.10 mit 40 Schuss |
| `-D` | Beginn des Durchgangs (JJJJMMTTHHMM) |

Die Kennzahl ergibt die Disziplin der Ausschreibung (2.10) und die Zahl der
Wertungsschüsse (40). Vorgeschlagen wird die eigene Disziplin mit
Regelnummer 2.10 und 40 Wertungsschüssen. Gibt es keine, weist die Vorschau
darauf hin und die Disziplin ist von Hand zuzuordnen bzw. anzulegen; passt
eine schon zugeordnete Disziplin nicht zur Schusszahl, gibt es ebenfalls
einen Hinweis. Unterschiede zur CSV:

- Alle Durchgänge gelten als an dieser Anlage. Ein Durchgang wird über seinen
  Beginn gefunden, neue werden zeitlich durchnummeriert.
- Startnummer, Geburtsdatum, Geschlecht und Mannschaftsklasse fehlen in der
  Datei – vorhandene Startnummern bleiben erhalten. Die Mannschaftsklasse
  ergibt sich aus der Einzelklasse (siehe
  [Mannschaftsklassen](#mannschaftsklassen)).
- Feld 5 ist die Mannschaftsnummer (0 = keine). Mannschaft = Verein,
  Disziplin, Nummer und Mannschaftsklasse – so werden z. B. „Verein 1“
  Damen und „Verein 1“ Damen III zwei Mannschaften. Wer nicht mehr als
  Mannschaftsschütze geführt ist, verlässt die Mannschaft.
- Mehrteilige Disziplinen (z. B. 2170005 = 2.17 LP-Mehrkampf): die Kennzahl
  nennt keine Wertungsschüsse, zugeordnet wird die
  [mehrteilige Disziplin](03-stammdaten.md#mehrteilige-disziplin) mit
  Regelnummer 2.17.
- Name und Nummer der Disziplin bleiben, wie sie schon in der Meisterschaft
  stehen; neue Disziplinen erhalten den Namen nach der DSB-Nummer
  (2.10 → Luftpistole).

### Mannschaftsklassen

Im Reiter Disziplinen steht unter **Mannschaftsklassen**, in welcher
Mannschaftsklasse eine Einzelklasse je Disziplin startet (z. B. Luftgewehr:
Herren II → Herren I, Herren V → Herren IV; Luftpistole: Herren V → Herren
III). Die Zuordnung gilt für alle Meisterschaften. Sie ist aus der
Gaumeisterschaft 2023 vorbelegt (Senioren IV/w, V/w und VI → Senioren III,
LP-Auflage und Mix entsprechend) und wird bei jedem CSV-Import aus dem
Planungsprogramm ergänzt bzw. aktualisiert. Zeilen lassen sich ändern,
hinzufügen und löschen. Fehlt für eine Einzelklasse die Zuordnung, nimmt
der Meyton-Import die Einzelklasse als Mannschaftsklasse und weist in der
Vorschau darauf hin.

## Durchgänge und Planung

Je Durchgang eine Karte mit Beginn, Nummer, Ort („an dieser Anlage“ oder
anderer Ort) und den Starts, nach Stand sortiert. Starts ohne Durchgang
stehen oben unter **Ungeplant**. Filter nach Disziplin und Suche nach Name,
Verein oder Startnummer.

- **Stand** direkt in der Tabelle ändern, gespeichert wird sofort. Ist ein
  Stand im Durchgang doppelt vergeben, ist das Feld markiert und die Karte
  zeigt „Stand doppelt belegt“.
- **Durchgang** eines Starts über die Auswahl ändern.
- ✎ ändert Disziplin, Klasse, Mannschaftsklasse, Verein, Startnummer,
  Durchgang, Stand und die **Wertung** (normal, AK, AK Mitarbeiter, siehe
  [Außer Konkurrenz](#außer-konkurrenz-ak)). AK-Starts sind in der Tabelle
  gekennzeichnet. **+ Start** meldet einen Schützen nach (Suche nach Name
  oder Passnummer), **+ Durchgang** legt einen Durchgang an.
- **Ergebnis** trägt Serienwerte von Hand ein, etwa für einen anderen
  Schießort oder zur Korrektur. Ein vorhandenes Ergebnis wird ersetzt und im
  Protokoll festgehalten.
- ✕ entfernt einen Start ohne Ergebnis.

**▶ Stände belegen** (nur an dieser Anlage) weist alle Starts des Durchgangs
ihren Ständen zu, mit Schütze, Disziplin und Meisterschaft. Die Rückmeldung
nennt Starts, die nicht belegt wurden: kein Stand geplant, Stand belegt oder
für Selbstbedienung reserviert, Stand gibt es nicht, Start hat schon ein
Ergebnis oder schießt bereits. Danach läuft alles wie gewohnt über die Stände.
Die Spalte Ergebnis zeigt den Stand (schießt an Stand n, Ringe und Schusszahl).

## Außer Konkurrenz (AK)

Ein Start lässt sich als AK kennzeichnen:

| Wertung | Ergebnisliste | Mannschaft | XML / Urkunde |
|---|---|---|---|
| **normal** | mit Platz | ja | ja |
| **AK – außer Konkurrenz** | am Ende der Liste, statt Platz „AK“ | nein (wird aus der Mannschaft genommen, kann nicht aufgenommen werden) | nein |
| **AK Mitarbeiter** (Mitarbeiter der Meisterschaft) | normal mit Platz | ja | ja |

AK-Ergebnisse werden meist von Hand eingetragen: im Reiter Ergebnisse
**+ Ergebnis manuell erfassen**. Schütze suchen oder mit **neuer Schütze**
Name, Geschlecht, Geburtsdatum, Passnummer und Verein angeben (wird in den
Stammdaten angelegt). Dazu Disziplin, Klasse, Verein des Starts, Wertung
(vorbelegt mit AK) und die Serien. Disziplin und Klasse sind mit der gerade
angezeigten Liste vorbelegt. Ist der Schütze in der Disziplin schon gemeldet,
wird sein Start verwendet; ein vorhandenes Ergebnis wird erst nach Rückfrage
ersetzt.

## Mannschaften

Die Zahl der Schützen je Mannschaft gilt je Disziplin (Reiter Disziplinen,
z. B. 2 bei Mix und LP-Mehrkampf, sonst die Angabe der Meisterschaft).
Je Disziplin und Mannschaftsklasse die Mannschaften mit Nummer, Verein und
Schützen. Hat eine Mannschaft weniger Schützen als vorgesehen, steht
„unvollständig“ dabei. ✎ öffnet die Bearbeitung: Disziplin,
Mannschaftsklasse, Verein, Nummer, Name (leer = Verein und Nummer) und die
Schützen. Angeboten werden die Starts derselben Disziplin, bei gewähltem
Verein nur dessen Schützen. Schützen, die schon in einer anderen Mannschaft
stehen, sind gekennzeichnet. Änderungen sind jederzeit möglich, auch nach dem
Schießen; die Ergebnisliste rechnet dann neu.

## Ergebnislisten

Eine Liste je Disziplin und Klasse (Einzel) bzw. je Disziplin und
Mannschaftsklasse (Mannschaft). Gewertet wird in Zehntel, wenn die Disziplin
Zehntelwertung hat, sonst in Ringen.

- Einzel: Platz, Startnummer, Name, Verein, Passnummer, Serien, Gesamt,
  Zehner.
- Mannschaft: Platz, Mannschaft mit Nummer, Seriensummen und Gesamt, darunter
  die Schützen mit ihren Serien.
- **Gleichstand:** vorne ist, wer die bessere letzte Serie hat, dann die
  vorletzte und so weiter. Sind alle Serien gleich, entscheidet die Zahl der
  Zehner. Bei Mannschaften gilt dieselbe Regel mit den Seriensummen und den
  Zehnern der Mannschaft. Wer auch dann gleich ist, erhält denselben Platz.
- `*` = Ergebnis unvollständig (noch nicht alle Schüsse bzw. Mannschaft
  nicht vollständig). Starts ohne Ergebnis stehen ohne Platz am Ende,
  danach die AK-Starts (im PDF mit „AK“ in der Platz-Spalte und Fußnote).

Ausgaben:

| Knopf | Ergebnis |
|---|---|
| **📄 PDF dieser Liste** | die gewählte Liste |
| **📄 alle Einzellisten** / **📄 alle Mannschaftslisten** | je Liste eine Seite (Kopf mit Meisterschaft, Datum, Disziplin und Klasse, Durchgängen mit Startzeit) |
| **⬇ XML-Export (Einzel)** | Ergebnisliste im Meyton-Format (ResultList 0.2.2) für das Planungsprogramm: je Start Schütze, Klasse, Verein, Mannschaft, Disziplin (Export-Name und -ID aus dem Reiter Disziplinen), Gesamt, Serien und die Einzelschüsse mit Koordinaten, Wert, Teiler und Zeit |

Von Hand eingetragene Serien haben keine Einzelschüsse; im XML stehen dann nur
Serien und Gesamt, die Zehner-Spalte bleibt leer und sie zählen beim
Gleichstand nicht. AK-Starts (ohne Mitarbeiter) stehen nicht im XML.

## Urkunden

Im Reiter **Urkunden**: Art (Einzel oder Mannschaft), Ergebnisliste (alle oder
eine), Vorlage, Plätze 1 bis N und **mit Hintergrund**:

- mit Hintergrund: fertige Urkunde zum Druck auf weißes Papier
- ohne Hintergrund: nur die Texte an derselben Stelle, für vorgedrucktes
  Urkundenpapier

Je Platzierten eine Seite. Bei gleichem Platz bekommen beide eine Urkunde
mit diesem Platz.

### Urkunden-Vorlagen

Die Vorlagen gelten für alle Meisterschaften (A4 hochkant):

- **Name** und **Art** (Einzel- oder Mannschaftsurkunde).
- **Schrift:** eingebaut Times, Helvetica, Courier, oder eine selbst
  hochgeladene TrueType-Schrift (.ttf), z. B. eine Fraktur. Eine TTF-Datei ist
  ein Schnitt; für fette Schrift die fette Datei als eigene Schrift hochladen.
- **Hintergrund:** JPEG, PNG oder eine PDF-Datei. Von einer PDF wird die
  erste Seite mit allen Ebenen übernommen, z. B. die leere Gau-Urkunde.
- **Textzeilen:** Text mit Platzhaltern, Höhe (Abstand der Zeilenmitte vom
  oberen Rand in mm), Größe (pt), Stil, Ausrichtung und Rand. Neue Vorlagen
  starten mit einem Standard-Layout nach dem Muster der Gau-Urkunde.
  **Standard-Layout laden** stellt es wieder her.
- **Vorschau mit Hintergrund** / **Vorschau nur Text** zeigt die Vorlage mit
  Beispieldaten.

Platzhalter: `{meisterschaft}` `{ebene}` `{jahr}` `{disziplin}` `{klasse}`
`{platz}` `{ergebnis}` `{einheit}` `{name}` `{vorname}` `{nachname}`
`{verein}` `{mannschaft}` `{datum}` `{ort}` `{unterzeichner}`
`{veranstalter}`. Ergebnisse stehen mit Komma (305,4).

Bei Mannschaftsurkunden setzt die Zeile `{mitglieder}` je Schütze Vorname,
Name und Ergebnis untereinander: der Name links ab „Rand“, das Ergebnis rechts
mit demselben Abstand zum Rand.

## Anzeige

Für die Bildschirme gibt es den Anzeige-Typ **Meisterschaft** (Kachel
Anzeigen, siehe [Anzeigen](06-ergebnisse.md)): Meisterschaft wählen, die
gewünschten Listen ankreuzen (Reihenfolge wie aufgeführt, keine Auswahl =
alle) und die Wechselzeit in Sekunden einstellen.

Die Anzeige zeigt je Liste Platz, Name mit Verein (bei Mannschaften die
Schützen), die Serien, bei noch laufenden Ergebnissen die Schusszahl
(z. B. 20/40), das Gesamt und die **Hochrechnung (HR)** = bisheriger Schnitt ×
Schusszahl. Platziert wird nach dem Ergebnis bzw. – solange es nicht
abgeschlossen ist – nach der Hochrechnung; bei Gleichstand abgeschlossener
Ergebnisse gilt die Regel der Ergebnisliste (Serien von hinten, Zehner).
Mannschaften: Summe der Mitglieder, Hochrechnung = Summe der
Hochrechnungen (Schützen ohne Schuss zählen 0). Starts ohne Ergebnis und AK
stehen am Ende ohne Platz.

Die Seite ermittelt selbst, wie viele Zeilen auf den Bildschirm passen, und
blättert: erst die Seiten einer Liste, dann die nächste Liste, jeweils nach
der eingestellten Zeit. Die Ergebnisse werden bei jedem Wechsel neu geladen.

## Hinweise

- Meisterschaften erscheinen nicht in der Liste der Wettkämpfe und nicht in
  der Wettkampf-Schnellbelegung. Ihre Mannschaften stehen nicht in den
  Stammdaten.
- Löschen geht nur, solange keine Schüsse vorliegen; danach Status
  „Archiviert“. Archivierte Meisterschaften lassen sich in der
  [Archiv-Kachel](08-verwaltung.md#archiv) als Datei sichern und aus der
  Datenbank entfernen – mit Angaben, Disziplinen, Durchgängen, Mannschaften
  und den zugeordneten Urkunden-Vorlagen.
- Import/Export-Kachel: eigene Kategorie **Meisterschaften** (alle
  Meisterschaften komplett, siehe
  [Verwaltung](08-verwaltung.md#importexport)).
