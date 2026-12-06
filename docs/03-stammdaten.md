# 3. Stammdaten und Disziplinen

## Stammdaten

Die Stammdaten enthalten alle Personen und Organisationen, die die übrigen
Module verwenden. Die Seite hat fünf Reiter:

| Reiter | Inhalt |
|---|---|
| **Gaue** | Schützengaue (übergeordnete Verbände) |
| **Vereine** | Vereine mit Zuordnung zum Gau, CSV-Import |
| **Mitglieder** | Schützen mit Verein, Geburtsdatum, Passnummer, Sportklasse, Kontaktdaten (u. a. E-Mail für den Ergebnisversand), CSV-Import |
| **Mannschaften** | Mannschaften eines Vereins mit ihren Mitgliedern (für Wettkämpfe) |
| **Sportklassen** | Klassen wie Herren I, Damen II, Jugend; Zuordnung nach Alter |

![Mitglieder](bilder/stammdaten-mitglieder.png)

*Mitgliederliste mit Suche nach Name oder Passnummer und Filter nach Verein;
rechts das Formular zum Anlegen. „Sportklasse neu berechnen“ ordnet alle
Mitglieder anhand des Geburtsdatums neu zu.*

![Vereine](bilder/stammdaten-vereine.png)

## Disziplinen

Eine Disziplin legt fest, wie geschossen und gewertet wird.

![Disziplinen](bilder/disziplinen.png)

Je Disziplin:

- **Scheibe** (z. B. LG 10 m ISSF, LP 10 m ISSF oder eine
  [Glücksscheibe](#glücksscheiben)); der Knopf mit dem Scheibensymbol neben der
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
