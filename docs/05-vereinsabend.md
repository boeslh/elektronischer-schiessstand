# 5. Vereinsabend

Eine **Vereinsabend-Saison** begleitet den regelmäßigen Schießabend des
Vereins über ein ganzes Jahr: an festen Wochentagen geschossene Scheiben
werden zu Tages- und Saisonwertungen zusammengefasst, die Anwesenheit wird
mitgezählt.

Eine Saison wird in der Kachel [Preis- & Vereinsschießen](04-preisschiessen.md)
geführt: Verkauf, Guthaben, Teilnehmer und Wertungen laufen dort wie beim
Preisschießen. Steht unter Verwaltung die Art auf „Vereinsabend-Saison“,
erscheint zusätzlich der Reiter **Vereinsabend** mit den unten beschriebenen
Unterreitern.

![Reiter Vereinsabend im Preis- & Vereinsschießen](bilder/vereinsabend-reiter.png)

## Saisons

Saisons stehen zusammen mit den Preisschießen in der Liste (oben rechts
„Liste“), gekennzeichnet mit „Vereinsabend“. Ein Klick öffnet die Saison direkt
im Reiter Vereinsabend. Neue Saisons entstehen über „+ Neue
Vereinsabend-Saison“ oder durch Umstellen der Art eines Preisschießens.

## Tagesergebnisse

Alle Scheiben eines Schießabends mit Serien, Ringen, Zehnteln und bestem
Teiler. Mit den Pfeilen bzw. „Heute“ wechselt man den Tag. Je Zeile führen
Knöpfe zur grafischen Trefferansicht und zum PDF. Die Liste lässt sich nach
Scheibe filtern und als **CSV**, **PDF** oder **PDF kompakt** exportieren.

![Tagesergebnisse](bilder/vereinsabend-tagesergebnisse.png)

## Tageswertung

Die Wertungen des gewählten Abends mit Platzierung, z. B. eine
Punktewertung aus Ring-, Teiler- und Anwesenheitspunkten.

![Tageswertung](bilder/vereinsabend-tageswertung.png)

## Saisonwertung

Die Jahreswertung über alle Abende: Punkte werden addiert, je Teilnehmer
zählen bestes Ringergebnis und bester Teiler. Darüber stehen Kennzahlen wie
Anzahl der Schießabende und durchschnittliche Anwesenheit (auch je Klasse).
Spalten lassen sich durch Klick auf die Überschrift sortieren.

Ein Klick auf einen **Namen** öffnet ein Fenster mit den Einzelergebnissen
dieses Teilnehmers: je Abend die geschossenen Scheiben (Ring/Teiler, 👁 öffnet
das Trefferbild), bester Ring und Teiler, Ring-, Teiler- und
Anwesenheitspunkte und die Tagespunkte, darunter die Summe. Schließen mit
„Schließen“, Esc oder Klick neben das Fenster.

![Saisonwertung](bilder/vereinsabend-saisonwertung.png)

## Anwesenheit

Anwesenheit je Abend per Klick eintragen, auch für Mitglieder ohne
geschossene Scheibe. Wer an dem Tag eine Scheibe geschossen hat, gilt
automatisch als anwesend. Über die Teilnahme-Scheibe (z. B. „Anwesenheit
1 €“) wird die Anwesenheit gleichzeitig abgerechnet.

![Anwesenheit](bilder/vereinsabend-anwesenheit.png)

## Meyton-Import

Ergebnisse einer Meyton-Anlage lassen sich direkt aus deren Datenbank
(SSMDB2) in die Saison übernehmen – mit allen Einzelschüssen, sodass
Trefferbild, Teiler und alle Wertungen wie bei eigenen Scheiben funktionieren.

![Meyton-Import](bilder/vereinsabend-meyton.png)

- **Zeitraum:** Tag des ersten Schusses von … bis … (Standard: heute). In
  Meyton laufen manche Scheiben über mehrere Abende – sie zählen für den
  Abend, an dem sie begonnen wurden.
- **Starterliste:** Auswahl aus den Meyton-Starterlisten (z. B.
  „Saison-2025-2026“); ★ merkt die gewählte Liste als Standard der Saison.
- **Scheiben:** „zugeordnete Scheiben“ nimmt nur Meyton-Scheiben, die einer
  Saison-Scheibe zugeordnet sind. Die Zuordnung steht in der
  Verwaltung unter Scheiben im Feld **Meyton-Name**
  (z. B. „LG40 Jahreswertung“, mehrere Namen mit `|`, regulärer Ausdruck
  über den ganzen Namen). Alternativ ein eigener Ausdruck oder alle Scheiben
  im Zeitraum.
- **Schießtag:** wie Meyton oder ein fest gewählter anderer Tag.
- **Übernahme automatisch:** je Schütze, Abend und Saison-Scheibe wird nur
  die zuletzt fertige *vollständige* Scheibe übernommen (und nur, wenn an
  diesem Abend noch keine dieser Art importiert ist). Von Meyton mit „0P“
  aufgefüllte, also vorzeitig beendete Scheiben gelten als unvollständig.
- **Übernahme einzeln bestätigen:** „Vorschau laden“ zeigt alle gefundenen
  Scheiben; der Vorschlag der Automatik ist grün hinterlegt und vorgehakt.
  Haken und Saison-Scheibe lassen sich je Zeile ändern, danach
  „Importieren“.
- **Schützen** werden über die Passnummer, sonst über den Namen gefunden und
  bei Bedarf automatisch als Teilnehmer angemeldet. Wer noch nicht in der
  Datenbank ist, wird übersprungen oder – je nach Einstellung – in einem
  Fenster angelegt (vorbefüllt mit Name, Passnummer, Geschlecht und Verein).
- **Abrechnung:** zuerst wird eine noch offene Scheibe des Teilnehmers
  verwendet (z. B. aus seiner Einlage), sonst wird die Scheibe zu ihrem
  Preis gekauft. Beim Import gelten die Kauf-Einschränkungen (Klasse, Verein,
  Set-Voraussetzung, Höchstmengen) und das Guthaben-Limit nicht. Die
  Anwesenheit des Abends wird automatisch eingetragen. Kauf und Buchung
  tragen die Meyton-Zeit.
- **Wertungs-Scheiben ohne Zuordnung:** Meyton-Scheiben mit „Wertung“ im
  Namen (Vereinskonvention: nur diese zählen für den Vereinsabend, der Rest
  ist Training oder Wettkampf), denen keine Saison-Scheibe zugeordnet ist,
  werden in der Vorschau gelb hervorgehoben.
- Jede Meyton-Scheibe wird je Saison nur einmal übernommen („bereits
  importiert“); ein erneuter Import desselben Zeitraums ist also gefahrlos.
- **Verbindung** (unten auf der Seite, nur Admin): Server, Port, Benutzer,
  Passwort und Datenbank der Meyton-Anlage. Es wird nur gelesen.

## Verwaltung

- **Saison-Einstellungen:** Name, Zeitraum, Vereinsabend-Wochentage, Vor-
  und Nachschießen erlaubt, Anzahl der Abende, die in die Jahreswertung
  zählen.
- **Abweichender Wochentag:** Scheiben, die an einem anderen Tag geschossen
  wurden, als Vor-/Nachschuss einem Abend zuordnen oder bewusst ignorieren.

![Verwaltung](bilder/vereinsabend-verwaltung.png)
