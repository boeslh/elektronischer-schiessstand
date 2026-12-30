# 4. Preis- & Vereinsschießen

Die Kachel **Preis- & Vereinsschießen** bildet ein komplettes Preis- oder
Traditionsschießen ab: Teilnehmer anmelden, Scheiben und Sets verkaufen, Kasse führen, am Stand
schießen lassen, Wertungen berechnen und Gewinne zuordnen. Die
[Vereinsabend-Saison](05-vereinsabend.md) nutzt dieselbe Grundlage und
bekommt zusätzlich den Reiter **Vereinsabend**.

Beim Öffnen der Kachel ist der Reiter **Teilnehmer** aktiv. Am rechten Rand
steht in allen Reitern die [Stand-Leiste](#stand-leiste).

## Alle Preisschießen

Über „Liste“ (oben rechts) erreicht man alle Preisschießen und
Vereinsabend-Saisons; Saisons sind mit „Vereinsabend“ gekennzeichnet und
öffnen sich direkt im Reiter Vereinsabend. Dort werden neue Preisschießen und
Saisons angelegt. **Klonen** legt eine Kopie mit allen Einstellungen,
Scheiben, Sets und Wertungen an (ohne Teilnehmer). Das aktuell bearbeitete
Preisschießen wählt man oben rechts in der Auswahlliste.

![Liste aller Preisschießen](bilder/preisschiessen-liste.png)

## Anmeldung

Mitglied suchen (siehe [Namenssuche](01-ueberblick.md#namenssuche); bei
einer Vereinsabend-Saison ist „nur priorisierte Vereine“ voreingestellt) oder
direkt neu anlegen. Danach geht
es automatisch in der Kasse weiter.

![Anmeldung](bilder/ps-anmeldung.png)

## Kasse

Die Kasse zeigt das Konto eines Teilnehmers: Guthaben, buchbare Sets und
einzelne Scheiben, den Warenkorb und alle bisherigen Käufe. Gekaufte, noch
nicht beschossene Scheiben können zurückgegeben werden. Über „Bezahlen“ wird
Guthaben aufgeladen bzw. ein Minus ausgeglichen.

Je Scheibe lassen sich zwei Grenzen einstellen:

- **Maximale Anzahl pro Teilnehmer:** gilt beim Kaufen und zählt nur
  einzeln gekaufte Scheiben, keine Scheiben aus Sets.
- **Maximal pro Tag schießen:** gilt nur beim Schießen, nicht beim Kaufen.
  Ein Set mit vielen Scheiben einer Art und zusätzliche Einzelscheiben
  derselben Art lassen sich also zusammen kaufen. Erst wenn eine weitere
  Scheibe dieser Art am selben Tag einem Stand zugewiesen wird, lehnt das
  System ab (z. B. „LGA Jahreswertung: höchstens 1 pro Tag schießen – heute
  bereits 1 beschossen“). Eine bereits begonnene Scheibe darf immer zu Ende
  geschossen werden. Papierscheiben, deren Ergebnis nachträglich über die
  Wertmaschine oder von Hand erfasst wird, prüft das System dabei nicht.

![Kasse mit Teilnehmerkonto](bilder/ps-kasse-konto.png)

Unterreiter:

- **Auswertung:** Bareinnahmen und Verkäufe nach Scheiben-/Set-Typ für einen
  Zeitraum.
- **Guthaben:** Teilnehmer mit Guthaben im Minus bzw. im Plus.

## Teilnehmer

Alle Teilnehmer mit Nummer, Klasse, Guthaben und Anzahl Scheiben. Von hier
aus gelangt man direkt in die Kasse. Einen Stand weist man zu, indem man die
Zeile auf einen freien Stand in der [Stand-Leiste](#stand-leiste) zieht oder
auf **Stand** klickt und dann den Stand anklickt.

![Teilnehmer](bilder/ps-teilnehmer.png)

### Ergebnisse manuell erfassen

Ist die manuelle Erfassung in der [Verwaltung](#verwaltung) freigegeben,
gibt es in der Teilnehmer-Liste neben **Kasse** und **Stand** den Button
**Ergebnis**. In den Teilnehmer-Details steht außerdem bei jeder Scheibe im
Status „Gekauft“ ein ✎. Im Dialog wählt man die Scheibe und die Art der
Erfassung (Einzelschüsse, Serien oder Gesamtergebnis, vorbelegt aus der
Verwaltung) und trägt Ringe und optional den Teiler ein. Mit Enter geht es
ins nächste Ringe-Feld, mit Tab ins Teiler-Feld. Bleibt bei Einzelschüssen der Teiler
leer, wird beim Speichern der schlechteste für den Ringwert mögliche Teiler
der Scheibe eingetragen (z. B. LG Ring 9 → 500, LG 9,5 → 375, LP Ring 9 →
1600); bei 0 Ringen ein Teiler 5 mm außerhalb der Scheibe. Das gilt auch für
die manuelle Erfassung beim Wettkampf.

Erfasst werden kann nur auf Scheiben, die noch nicht beschossen sind. Ist
es erlaubt, kann im Dialog auch eine **neue Scheibe** gewählt werden. Sie wird
beim Speichern wie an der Kasse gekauft und vom Guthaben abgebucht; das
erlaubte Minus gilt, bei Papierscheiben wird die Seriennummer abgefragt.

## Stand-Leiste

Die Leiste am rechten Rand zeigt in allen Reitern alle Stände: frei (grün),
Teilnehmer wartet auf die Scheibenwahl (orange), Teilnehmer schießt mit
Scheibe und Schusszahl (blau), Selbstbedienung (violett) und anderweitig
belegt (blass, z. B. Training oder ein anderes Preisschießen). Mit » wird sie
eingeklappt, mit „◀ Stände“ wieder geöffnet. Der virtuelle Stand 901
(manuelle Eingabe / Wertmaschine) erscheint hier nicht und kann weder
zugewiesen noch auf Selbstbedienung geschaltet werden; die manuelle Erfassung
von Scheiben nutzt ihn intern weiter.

Oben in der Leiste schalten zwei Buttons alle Stände auf einmal um (in
Klammern die Anzahl betroffener Stände):

- **Alle → Selbstbedienung:** alle freien Stände der Leiste werden für dieses
  Preisschießen auf Selbstbedienung geschaltet (ausgeblendete Stände ohne
  Messrahmen nicht, siehe [Einstellungen](08-verwaltung.md#einstellungen)).
- **Selbstbedienung beenden:** beendet die Selbstbedienung an allen Ständen
  dieses Preisschießens. Wo gerade ein Teilnehmer schießt, wird nichts
  abgebrochen – die laufende Scheibe bleibt, danach ist der Stand frei statt
  wieder in Selbstbedienung.

Einen Teilnehmer weist man so einem Stand zu:

- **Ziehen:** eine Zeile der Teilnehmerliste, ein Suchergebnis oder den
  Namenskopf in der Kasse auf einen freien Stand ziehen. Freie Stände
  leuchten grün, belegte nehmen nichts an.
- **Klicken:** **Stand** in der Teilnehmerliste, **Stand zuweisen** in der
  Kasse oder ein Treffer aus dem Suchfeld der Leiste wählt den Teilnehmer
  aus; danach einen freien Stand anklicken. Esc oder ✕ hebt die Auswahl auf.
- **Umsetzen:** einen wartenden Teilnehmer in der Leiste auf einen anderen
  freien Stand ziehen.

Die Scheibe wählt der Schütze danach am Stand-PC. Bei **Selbstbedienung**
wählt sich der Teilnehmer am Stand selbst aus und sucht dort seine Scheibe
aus (siehe [Preisschießen am Stand](02-standbetrieb.md#preisschießen-am-stand)).

Direkt auf der Kachel schaltet **Selbstbed.** einen freien Stand auf
Selbstbedienung, **beenden** hebt sie an einem wartenden Stand wieder auf.
Über ⋯ an belegten Ständen: **Zuweisung aufheben** (wartend), **Stand
freigeben** (schießt) sowie **Scheiben anzeigen**. Letzteres öffnet die Scheiben des
Teilnehmers mit Kurzübersicht (z. B. „12 Scheiben: 1 Begonnen · 8 Gekauft ·
3 Beendet“), Seriennummer, Status und Stand in einem Fenster über der Seite
(schließen mit ✕, Esc oder Klick daneben).

## Auswertung

Unterreiter **Ergebnisvorschau**, **Vereins-Wertung** und **Berechnen**. Die
Wertungen selbst, die Gewinne und die Anzeige-Konfiguration werden unter
[Verwaltung](#verwaltung) eingerichtet.

### Ergebnisvorschau und Vereins-Wertung

Die **Ergebnisvorschau** zeigt die berechneten Ranglisten aller Wertungen,
die **Vereins-Wertung** vergleicht die Vereine nach Teilnehmerzahl, Anteil
und Punkten. Beide lassen sich als CSV oder PDF exportieren.

![Ergebnisvorschau](bilder/ps-auswertung-vorschau.png)

![Vereins-Wertung](bilder/ps-auswertung-verein.png)

### Berechnen

**Berechnen** stößt die Neuberechnung aller Wertungen an (sie läuft
zusätzlich regelmäßig automatisch, Intervall hier einstellbar).

## Verwaltung

| Unterreiter | Inhalt |
|---|---|
| **Grunddaten** | Name, Zeitraum, Typ, erlaubtes Minus-Guthaben, aktiv/aktuell, Sets am Stand buchbar, manuelle Ergebniserfassung (für Papier- und/oder elektronische Scheiben, vorgeschlagene Erfassungsart, nur gekaufte oder auch neue Scheiben), Art (Preisschießen oder Vereinsabend-Saison, nachträglich änderbar; bei Vereinsabend-Saison erscheint der Reiter **Vereinsabend**) |
| **Scheiben** | buchbare Scheiben mit Disziplin, Preis, Zielscheibenfarbe, Höchstanzahl je Teilnehmer und Tag, Einschränkung auf Klassen und Vereine, **Meyton-Name** für den [Meyton-Import](05-vereinsabend.md#meyton-import) (regulärer Ausdruck, mehrere Namen mit `|`) |
| **Sets** | Pakete aus mehreren Scheiben zu einem Gesamtpreis |
| **Wertungen** | welche Scheiben wie zusammengezählt werden, siehe [Wertungen](#wertungen) |
| **Gewinne** | Preise je Platz für jede Auswertungsliste, siehe [Gewinne](#gewinne) |
| **Vereine** | teilnehmende Vereine |
| **Anzeige-Konfiguration** | welche Listen die Preisanzeige zeigt, siehe [Anzeige-Konfiguration](#anzeige-konfiguration) |

![Verwaltung – Grunddaten](bilder/ps-verwaltung.png)

![Verwaltung – Scheiben](bilder/ps-verwaltung-scheiben.png)

### Wertungen

Eine Wertung legt fest, welche Scheiben wie zusammengezählt werden, z. B.
„Meister“ (beste Ringe) oder „Punkte-Saison“. Je Wertung einstellbar:

- **Typ** und **Wertungsfeld** (Ganzring, Zehntel, Teiler)
- **Serien:** alle einzeln, gesamt oder nur die ersten/besten N Serien
- **Scheiben mit Faktor:** gleicht unterschiedliche Scheiben aus (z. B. LG und
  LP in einer gemeinsamen Wertung)
- Einschränkung auf **Schützenklassen**
- Sichtbarkeit auf der Preisanzeige

Mit **Kopieren** entsteht eine Kopie der Wertung im selben oder in einem
anderen Preisschießen. Im anderen Preisschießen werden die Scheiben über ihren
Namen zugeordnet; Scheiben, die es dort nicht gibt, werden weggelassen und
angezeigt.

**Punkte-Saison** (Vereinsabend): Je Schießtag entsteht ein Tageswert aus
Ring-Punkten (bester Ringwert des Tages), Teiler-Punkten (bester Teiler des
Tages) und Anwesenheits-Punkten; die Saisonwertung summiert die Tageswerte.
Die Punktetabellen bestehen aus Bereichen:

- **Ring-Tabelle:** je Zeile die Untergrenze, z. B. „ab 80 → 3“, „ab 85 → 4“
  ergibt 80–84 Ringe = 3 Punkte, 85–89 Ringe = 4 Punkte.
- **Teiler-Tabelle:** je Zeile die Obergrenze, z. B. „bis 100 → 1“,
  „bis 79,9 → 2“ ergibt Teiler 100–80 = 1 Punkt, 79,9–60 = 2 Punkte.
- Unter der Tabelle steht, welche Bereiche sich daraus ergeben.
- Mit Serien „Alle (je Serie einzeln)“ zählt die beste 10er-Serie des Tages.
- Damit auch reine Anwesenheit zählt, die Scheibe „Anwesenheit“ mit anhaken.
- **Höchstens … Ergebnisse werten** (leer = alle): Ist ein Wert gesetzt,
  zählen je Teilnehmer nur so viele Abende mit den meisten Tagespunkten für
  die Jahreswertung; die übrigen sind **Streichergebnisse**. Bei gleichen
  Punkten zählt der frühere Abend. In der Saisonwertung des Vereinsabends
  steht hinter der Zahl der Abende z. B. „25 (−10)“, in den
  Einzelergebnissen sind gestrichene Abende durchgestrichen und nicht in der
  Summe. Bester Ring und bester Teiler beziehen sich weiter auf alle Abende.

![Wertungen](bilder/ps-auswertung-wertungen.png)

### Gewinne

Für jede Auswertungsliste (Teilnehmer-Wertungen und die drei
Vereins-Auswertungen) werden die Preise je Platz hinterlegt.

![Gewinne](bilder/ps-gewinne.png)

### Anzeige-Konfiguration

Hier wird festgelegt, welche Listen die
[Preisanzeige](06-ergebnisse.md#preisanzeige) auf den Bildschirmen zeigt.

![Anzeige-Konfiguration](bilder/ps-auswertung-anzeige.png)
