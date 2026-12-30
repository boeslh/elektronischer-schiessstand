# 3. Stammdaten und Disziplinen

## Stammdaten

Die Stammdaten enthalten alle Personen und Organisationen, die die übrigen
Module verwenden. Die Seite hat fünf Reiter:

| Reiter | Inhalt |
|---|---|
| **Gaue** | Schützengaue (übergeordnete Verbände) |
| **Vereine** | Vereine mit Zuordnung zum Gau, Suchpriorität (Spalte **Prio**, siehe [Namenssuche](01-ueberblick.md#namenssuche)), CSV-Import |
| **Mitglieder** | Schützen mit Verein, Geburtsdatum, Passnummer, Sportklasse, Kontaktdaten (u. a. E-Mail für den Ergebnisversand), CSV-Import |
| **Mannschaften** | Mannschaften eines Vereins mit ihren Mitgliedern (für Wettkämpfe) |
| **Sportklassen** | Klassen wie Herren I, Damen II, Jugend; Zuordnung nach Alter; CSV-Import aus dem Verwaltungstool und **CSV-Export** im selben Format (ISO-8859-1, Semikolon, Spalten KLASSENNR, KLASSE, KlasseKURZ, ALTERVON, ALTERBIS, TYP, KLASSENTYP). Werden Ergebnisse, Wettkämpfe oder Preisschießen auf eine andere Anlage übertragen, die Sportklassen stattdessen mit dem Bereich *Disziplinen* in [Import/Export](08-verwaltung.md#importexport) übertragen – nur dann behalten sie ihre interne Kennung, auf die Starts und Teilnehmer verweisen |

![Mitglieder](bilder/stammdaten-mitglieder.png)

*Mitgliederliste mit Suche nach Name oder Passnummer und Filter nach Verein;
rechts das Formular zum Anlegen. „Sportklasse neu berechnen“ ordnet alle
Mitglieder anhand des Geburtsdatums neu zu.*

![Vereine](bilder/stammdaten-vereine.png)

## Disziplinen

Eine Disziplin legt fest, wie geschossen und gewertet wird.

![Disziplinen](bilder/disziplinen.png)

Je Disziplin:

- **Scheibe** (z. B. LG 10 m ISSF, LP 10 m ISSF, SF 10m Pistole Schnellfeuer
  oder eine [Glücksscheibe](#glücksscheiben)). Die Schnellfeuerscheibe
  (Scheibe Nr. 8) hat nur die Ringe 5 bis 10, Treffer außerhalb des 5ers
  zählen 0. Der Knopf mit dem Scheibensymbol neben der
  Auswahlliste öffnet eine grafische Auswahl aller Scheiben mit Filter (die
  Seite bleibt dabei geöffnet, Esc oder „Schließen“ beendet ohne Änderung)
- **Wertungsmethode** (nur bei Glücksscheiben, siehe unten)
- **Wertungsschüsse** und **Probeschüsse** (∞ = unbegrenzt)
- **Schüsse je Serie**
- **Schießzeit:** entweder eine **Gesamtzeit für Probe und Wertung** oder
  **getrennte Zeiten** für Probe und Wertung (in Minuten, halbe Minuten
  möglich; leer = keine Zeit). Wie die Zeit wirkt (nur Uhrzeit, Countdown
  oder harte Grenze) und wie umgeschaltet wird, legt der
  [Wettkampf](06-ergebnisse.md#schießzeit-und-umschalten-probe--wertung) fest.
- **Zehntelwertung** (Kennzeichen **Z**) oder ganze Ringe
- **Anzeige** am Stand: voll, teilverdeckt (Kennzeichen **TV**: keine Werte)
  oder verdeckt (Kennzeichen **V**: auch kein Trefferbild)
- **Papierscheibe** (Kennzeichen **P**): wird nicht elektronisch, sondern über
  die [Wertmaschine](07-technik.md#wertmaschine) ausgewertet
- aktiv/inaktiv
- **Mehrteilige Disziplin** (z. B. 2.17 LP-Mehrkampf), siehe unten

### Mehrteilige Disziplin

Eine Disziplin kann aus mehreren Teilen bestehen, die nacheinander auf
eigenen Scheiben geschossen werden. Beispiel 2.17 LP-Mehrkampf (Knopf
**Vorlage LP-Mehrkampf**):

| Teil | Scheibe | Probe | Wertung | Serien-Takt |
|---|---|---|---|---|
| Präzision | LP 10m ISSF | 5 | 4 × 5 | Präzision: 150 s je Serie |
| Schnellfeuer | SF 10m Pistole Schnellfeuer (Nr. 8) | 5 | 4 × 5 | Schnellfeuer: je Schuss 7 s Pause, dann 3 s Feuer |

Je Teil werden Name, Scheibe, Probe- und Wertungsschüsse, Schüsse je Serie
und der Serien-Takt eingestellt. Scheibe, Wertungsschüsse und Serienlänge der
Disziplin ergeben sich aus den Teilen (im Beispiel 40 Schuss).

Ein Start bleibt ein Ergebnis: Der Stand schießt Teil 1 (Probe, Wertung),
wechselt danach Scheibe und Anzeige und beginnt Teil 2 mit der Probe. Die
Seriennummern laufen über alle Teile durch (Mehrkampf: Serien 1–4 Präzision,
5–8 Schnellfeuer), das Gesamtergebnis ist die Summe. Am Schuss ist
vermerkt, zu welchem Teil er gehört. Danach richtet sich überall die Scheibe: Die
Ergebnisansicht hat einen Umschalter je Teil (Auswahl einer Serie wechselt
zum passenden Teil), das Einzelergebnis-PDF zeigt oben je Teil eine
Gesamtgrafik und jede Serie auf der Scheibe ihres Teils, die Live-Anzeige
und die Online-Anzeige zeigen den laufenden Teil. Korrekturen, die
Neuberechnung im Simulator, die Bandkontrolle und der Simulator-Export
werten jeden Schuss mit der Scheibe seines Teils.

Serien-Takt: Jede Serie wird gestartet – vom Schützen mit **Serie starten**
an der Anzeige oder, bei zentralem Umschalten, über **▶ Serie starten** in der
[Standsteuerung](02-standbetrieb.md#gemeinsame-standaktionen). Bei Zeitmodus
**Hard** des Wettkampfs werden Schüsse ohne laufende Serie, nach der
Serienzeit, in der Schnellfeuer-Pause oder ein zweiter Schuss im selben
Feuerfenster nicht gewertet; jedes Schnellfeuer-Fenster ohne Schuss zählt
nach Ablauf der Serie als **Fehlschuss 0** (ohne Trefferlage, in der Liste
„Fehler“). Bei Soft und Uhrzeit zeigt die Anzeige nur die Signale. Die Wertungsfreigabe der Standsteuerung (**Wertung**) gilt beim
zentralen Umschalten jeweils für den laufenden Teil.

## Glücksscheiben

Glücksscheiben werten nicht nach Ringen, sondern nach Zielen mit Punktwerten
(Felder, Sterne, Kugeln …). Sie stehen in der Scheibenauswahl der Disziplin in
eigenen Gruppen und werden wie jede andere Scheibe am Stand, in der
Ergebnisansicht, im Einzelergebnis-PDF, in der Preisanzeige, in der
Online-Anzeige und in der App gezeichnet. Die Firmware der Messrahmen braucht
dafür keine Änderung – gewertet wird auf dem Stand-PC aus der Trefferlage.

Alle Scheiben werden mit dem Kreis der Frontblende (Ø 170 mm) gezeigt, damit
der Schütze sieht, wo die Ziele im Ausschnitt liegen.

### Eigene Scheiben (elektronisch, leeres Band)

![Eigene Glücksscheiben](bilder/glueck-eigene.png)

Christbaum, Sonne/Mond/Sterne, Ostereier, Luftballons, Schachbrett 7×7 bis
10×10, Dartscheibe, Halloween (Kürbis, Mond, Fledermäuse), Flaschenschießen
(Flaschen auf Zaun und Wasserfass), Blumen und Geldscheine (Wert = Dollar,
die rosa Blüte „$3“ kostet 10 Punkte) – jeweils in zwei Größen: **voll**
(Nr. 101–113, kein wertendes Ziel außerhalb des 2er-Rings der LP-Scheibe,
Ø 139,5 mm) und **halb** (Nr. 201–213, halber Maßstab). Gestrichelte Achsen und
Uhr-Marken am Rand helfen beim Anvisieren, da auf dem Band nichts gedruckt ist.

### Meyton-Vordrucke (gedruckte Karten)

![Meyton-Vordrucke](bilder/glueck-vordrucke.png)

Nachbildungen der Meyton-Glücksscheibensätze (LP 6330, LG 6320) mit der
Meyton-Nummer im Namen. Bei den quadratischen LP-Karten liegen die Eckfelder
außerhalb des Blendenkreises – sie werten nicht und sind grau durchgekreuzt.
Auf den Sternen-Karten sind keine Werte gedruckt; die Anlage vergibt 1 bis 10
(der Stern am Rand hat den niedrigsten Wert). Die Maße von 6322 (Schach 5×5 LG)
und 6324 (7×7 LG) sind aus den übrigen LG-Karten abgeleitet.

### Spielscheiben (Ringe 1–6)

Für die Kachel [Spiele](12-spiele.md#spielscheibe-ringe-16) gibt es die
Spielscheiben **401 (LG)** und **402 (LP)**. Geschossen wird auf die normale
LG- bzw. LP-Karte, die sechs Ringe liegen komplett im schwarzen Spiegel. Statt
Zehnteln gibt es Sechstel 1–6. Die Wertung läuft getrennt von den
Ringscheiben, deren Wertung bleibt unverändert. Einzelheiten stehen in
Kapitel 12.

### Scheiben drucken

Über **Scheiben drucken** in der Kopfzeile der Disziplinen öffnet sich eine
Seite mit allen Glücksscheiben. Scheiben anklicken (oder **PDF** an einer
einzelnen Scheibe), Anzahl je Scheibe wählen und **PDF erstellen**: je Scheibe
eine A4-Seite in Originalgröße mit

- Karte 176 × 176 mm mit Schnittlinie und Schnittmarken,
- vier Befestigungslöchern Ø 9 mm im Lochabstand 141 mm (wie bei den
  Meyton-Karten) mit Kreuz zum Lochen,
- wahlweise dem Sichtkreis der Frontblende (Ø 170 mm, gestrichelt),
- wahlweise **ohne Hintergrund** (spart Farbe: die Hintergrundfläche entfällt,
  helle Flächen bleiben weiß, Ziele bekommen eine dünne Kontur) und **ohne
  Randmarken** (die Uhr-Marken am Rand des Sichtkreises der eigenen Scheiben),
- einer Kontrollstrecke von 100 mm.

Beim Drucken **„Tatsächliche Größe“ bzw. 100 %** wählen (nicht „An Seite
anpassen“) und die Kontrollstrecke nachmessen.

### Wertungsmethode

Bei einer Disziplin mit Glücksscheibe wird die Wertungsmethode gewählt (leer =
Vorschlag der Scheibe):

| Methode | Wertung |
|---|---|
| **Zentrum** | Es zählt das Ziel unter der Lochmitte. |
| **Lochrand – bester Wert** | Jedes Ziel, das der Lochrand berührt, ist getroffen; es zählt das höchste. |
| **Lochrand – Summe** | Wie oben, aber die Werte aller berührten Ziele werden addiert. |

Punkte sind immer ganzzahlig und können negativ sein (z. B. Glücks-Schach),
die Zehntelwertung ist deshalb abgeschaltet. Statt des Ringwerts zeigen die
Anzeigen **Punkte** und das getroffene **Ziel**; der Teiler ist der Abstand
zum Mittelpunkt des gewerteten Ziels (bei einem Fehlschuss zur Scheibenmitte).
