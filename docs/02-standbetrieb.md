# 2. Standbetrieb

## Standsteuerung

Die Standsteuerung ist die Übersicht für die Aufsicht: Jeder Stand ist eine
Karte mit Schütze, Disziplin bzw. Scheibe, aktuellem Ergebnis und Status.
Der Punkt oben rechts zeigt Stand-PC und Messrahmen zusammen: **grün** =
Stand-PC und Messrahmen verbunden, **gelb** = Stand-PC verbunden, aber kein
Messrahmen, **rot** = keine Verbindung zum Stand-PC (meldet sich seit mehr als
10 s nicht), **grau** = Stand-PC hat sich nie gemeldet. Mit der Maus über dem
Punkt steht der Zustand als Text. Bei Anbindung über
WLAN oder USB gilt der Messrahmen als verbunden, solange die Verbindung
steht. Beim Serial-to-Ethernet-Adapter genügt die Verbindung zum Adapter
nicht: Die Platine muss auch ihre Lebenszeichen schicken (alle 30 s, ab
Firmware 4.23). Denselben Punkt zeigen die Stand-Leisten bei Wettkämpfen
und beim Preisschießen neben der Standnummer; in der Standauswahl der Spiele steht
„(kein Messrahmen)“ bzw. „(Stand-PC offline)“ hinter der Standnummer. Stände
ohne Messrahmen lassen sich in den
[Einstellungen](08-verwaltung.md#einstellungen) ausblenden.

![Standsteuerung](bilder/standsteuerung.png)

Funktionen:

- **Stand belegen:** Schütze (aus den Mitgliedern) und Disziplin wählen; der
  Stand-PC übernimmt die Belegung automatisch. Beim Tippen in das
  Schützenfeld erscheinen passende Mitglieder direkt darunter (siehe
  [Namenssuche](01-ueberblick.md#namenssuche)); per Klick oder Pfeiltasten und
  Enter auswählen, ✕ leert das Feld. Bleibt es leer, wird anonym (Training)
  geschossen. Zur Wahl stehen nur Disziplinen, die elektronisch geschossen
  werden – erst die Ringscheiben, dann die Glücksscheiben; Papierscheiben und
  Anwesenheit erscheinen hier nicht.
- **Sitzung steuern:** Probe/Wertung, Pause, Beenden bzw. Freigeben.
- **Live-Übersicht:** Ergebnisse und Schusszahlen aktualisieren sich laufend.
- **Preisschießen-Stände** werden gekennzeichnet (z. B. „wartet auf
  Teilnehmerwahl am Stand“ bei Selbstbedienung), ebenso Stände in
  **Wettkampf-Selbstbedienung** („Selbstbedienung“, „wartet auf Starterwahl
  am Stand“). Schießt dort ein Starter, zeigt die Karte ihn wie bei jeder
  Wettkampf-Belegung.
- **Wettkampf-Schnellbelegung:** Starter eines Wettkampfs direkt auf die
  Stände verteilen, siehe [unten](#wettkampf-schnellbelegung).
- **Wartungs-Schütze** (nur Admin): Stand ohne echten Schützen belegen, z. B.
  für Probeschüsse zur Kalibrierung. Auswahl nach Scheibe (vorgewählt
  LP 10m ISSF) und Disziplin, ohne Glücksscheiben. Diese Ergebnisse erscheinen
  nicht in der normalen Ergebnisliste.
  Mit **Papiervorschub abschalten (Fotokalibrierung)** schiebt der Messrahmen
  nach den Schüssen kein Papier vor. So landen mehrere Schüsse auf demselben
  Papier und lassen sich gemeinsam fotografieren. Beim Belegen wird vorher noch
  einmal auf frisches Papier vorgeschoben. Während der Wartung lässt sich der
  Vorschub in der Stand-Ansicht ein- und ausschalten, die Karte zeigt dann
  „ohne Vorschub“. Nach dem Freigeben schaltet der Stand-PC den Vorschub
  wieder ein, auch nach einem Neustart.
- **Preisschießmodus beenden:** Ein Stand im Preisschießen (Selbstbedienung)
  lässt sich über seine Karte wieder freigeben; eine laufende Scheibe wird
  dabei beendet. Bei Wettkampf-Selbstbedienung heißt der Knopf
  **Selbstbedienung beenden**.

Ein Klick auf eine Karte öffnet die Detailansicht des Stands mit allen
Schüssen und den Knöpfen zum Steuern, darunter **⏱ Zeit starten** und
**🔒 Bedienung sperren** (siehe unten).

### Gemeinsame Standaktionen

Über das Kästchen oben rechts auf jeder Karte lassen sich Stände
**markieren**. Sobald mindestens ein Stand markiert ist, erscheint eine
Aktionsleiste, deren Aktionen für alle markierten Stände gleichzeitig gelten:

![Standsteuerung mit markierten Ständen](bilder/standsteuerung-aktionen.png)

| Aktion | Wirkung |
|---|---|
| **⏱ Zeit starten** | Die Schießzeit läuft ab jetzt (siehe [Schießzeit](06-ergebnisse.md#schießzeit-und-umschalten-probe--wertung)) |
| **▶ Serie starten** | Nächste Serie einer [mehrteiligen Disziplin](03-stammdaten.md#mehrteilige-disziplin) mit Serien-Takt (z. B. Mehrkampf) starten |
| **Probe / Wertung** | Stände in die Probe bzw. die Wertung schalten – beim zentralen Umschalten der einzige Weg |
| **Stände freigeben** | Sitzungen beenden; Stände im Preisschießmodus werden dabei aus der Selbstbedienung geholt |
| **🔒 Bedienung sperren / 🔓 freigeben** | Bedienung an der Schützenanzeige sperren bzw. wieder erlauben |
| **⚔ Stechschuss** | nächster Stechschuss einer unentschiedenen Paarung (genau zwei Stände markieren, siehe [Stechschüsse](06-ergebnisse.md#stechschüsse)) |

Gesperrte Stände tragen auf ihrer Karte ein 🔒 neben der Standnummer. Die
Sperre gehört zum Stand und bleibt auch beim Schützenwechsel bestehen, bis
sie aufgehoben wird.

Steht in einem laufenden Paarungswettkampf eine Paarung nach allen
Wertungsschüssen gleich, erscheint oben der Kasten **„Stechen
erforderlich“** mit dem Hinweis **Stand räumen** (die Schützen verlassen
den Stand, ihre Ergebnisse bleiben stehen). Je Paarung wählt der Bediener
die beiden Stände (frei oder die der beiden Schützen), an die die Schützen
aufgerufen werden, und startet mit **⚔ Stechschuss n
starten**. Bei mehreren Stechen ist die Liste von hinten nach vorne
sortiert. Ablauf und Wertung siehe [Stechschüsse](06-ergebnisse.md#stechschüsse).


### Wettkampf-Schnellbelegung

Unten in der Standsteuerung (aufklappen, Wettkampf wählen). Links stehen die
Starter, rechts die Stände im eingestellten Bereich als Kacheln.

- **Ziehen:** einen Starter auf einen freien Stand ziehen.
- **Klicken:** Starter anklicken, dann einen freien Stand anklicken (Esc hebt
  die Auswahl auf).
- **Alle verteilen:** verteilt alle noch offenen Starter der Reihe nach auf
  die freien Stände. Vorher erscheint die Liste „Stand → Schütze“ zur
  Bestätigung.

**Paarungswettkampf:** Die Starter erscheinen als Paarungstabelle (P1, P2 …,
Heim links, Gast rechts). Es tritt immer der Heimschütze einer Paarung gegen
den Gastschützen derselben Paarung an.

- **▲ / ▼** schiebt einen Schützen eine Paarung nach oben bzw. unten; der
  Mannschaftskamerad aus der Nachbar-Paarung tauscht dafür den Platz.
- Starter ohne Paarung stehen darunter und lassen sich über „Paarung …“
  einer Paarung zuordnen.
- Eine **Paarung (⠿ P1)** auf einen freien Stand ziehen belegt diesen Stand
  mit dem Heimschützen und den rechten Nachbarstand mit dem Gastschützen.
- **Alle verteilen** setzt jede Paarung auf zwei nebeneinanderliegende freie
  Stände (Heim links). Ist das nicht möglich, steht ein Hinweis in der
  Rückfrage; ⚠ in der Tabelle zeigt Paarungen, die nicht nebeneinander stehen.

## Anzeige am Stand

Am Stand sieht der Schütze seine Scheibe mit den Treffern der laufenden
Serie, den letzten Schuss groß, das Gesamtergebnis, die Serien und eine
Liste aller Schüsse. Die Anzeige läuft im Browser des Stand-PC oder als
[Android-App](09-apps.md#standanzeige-app).

![Anzeige am Stand](bilder/standpc-anzeige.png)

*Kopfzeile: Name, Disziplin, Umschalter Probe | Wertung, Knöpfe für die
Menüs und das Schloss; rechts der Verbindungsstatus und die Standnummer.
Rechts unten läuft die Schießzeit.*

Nach dem letzten Wertungsschuss meldet die Anzeige „Disziplin beendet“.
Weitere Schüsse erscheinen orange (Überzahl), werden als verworfen
gespeichert und zählen nicht zum Ergebnis.

| Knopf | Funktion |
|---|---|
| **PROBE \| WERTUNG** | Umschalter: links immer Probe (orange), rechts immer Wertung (grün). Der aktive Modus ist fett mit gefülltem Hintergrund, der andere wird angetippt. Zurück zur Probe nur vor dem ersten Wertungsschuss; bei zentralem Umschalten nur über die Standsteuerung |
| 🏆 | Preisschießen-Menü (nur im Preisschießen) |
| 🚪 | Stand freigeben (beendet die Sitzung, Schüsse bleiben gespeichert) |
| 📤 | Ergebnis mitnehmen: E-Mail, Ausdruck, QR-Code |
| 🎯 | Disziplin wählen (nur ohne zugewiesenen Schützen) |
| 🔍 | Zoom |
| 🔓 / 🔒 | zeigt, ob die Bedienung möglich (offen) oder in der Standsteuerung gesperrt ist (zu) |

Ist die **Bedienung gesperrt**, bleibt nur der Zoom: Freigeben, Ergebnis
mitnehmen, Disziplin und Preisschießen-Menü sind ausgeblendet, der
Umschalter zeigt den Modus nur an. Der Stand-PC lehnt diese Aktionen auch
selbst ab.

Treffer werden farbig dargestellt (Zehner rot, Neuner gelb, sonst blau; die
vorherigen Schüsse der Serie grau), mit einem schmalen, deckenden Rand in der
Farbe des Schusses. Bei verdeckten Disziplinen zeigt die Anzeige keine Werte
bzw. kein Trefferbild.

### Schießzeit

Rechts unten zeigt die Anzeige die Schießzeit, je nach Einstellung des
Wettkampfs (siehe [Schießzeit](06-ergebnisse.md#schießzeit-und-umschalten-probe--wertung)):

- **Uhrzeit** (weiß): nur die aktuelle Uhrzeit.
- **Soft** (grün): Countdown ohne Wirkung; nach Ablauf läuft er negativ
  weiter („überschritten“).
- **Hard** (rot): Countdown; nach Ablauf steht „Zeit abgelaufen 00:00“, und
  jeder weitere Schuss wird als ungültig gespeichert.

Bei getrennten Zeiten steht dort erst „Probezeit“, dann „Wertungszeit“. Vor
dem Start erscheint die volle Zeit abgeblendet („nicht gestartet“ bzw. beim
zentralen Umschalten „warten auf Start“). Nicht gewertete Schüsse kündigt die
Anzeige mit einem Hinweis an.

### Serien-Takt (Mehrkampf)

Bei einer [mehrteiligen Disziplin](03-stammdaten.md#mehrteilige-disziplin)
nennt die Kopfzeile den Teil („Teil 2/2 Schnellfeuer“), die Scheibe wechselt
nach dem letzten Wertungsschuss eines Teils, ein Hinweis kündigt den nächsten
Teil an. Über der Uhr steht der Serien-Takt:

- vor dem Start „BEREIT“ mit dem Knopf **Serie starten** (beim zentralen
  Umschalten „warten auf Start“ – gestartet wird in der Standsteuerung),
- Präzision: Countdown der Serienzeit und „Schuss n / 5“,
- Schnellfeuer: **ACHTUNG** (rot, Pause) und **FEUER** (grün, Feuerzeit) mit
  Sekunden-Countdown, die Scheibe ist rot bzw. grün umrandet,
- danach „Serie beendet“ bis zum nächsten Start. Bei Zeitmodus Hard stehen
  verpasste Schnellfeuer-Fenster dann als Fehlschuss 0 in der Liste (Teiler
  „Fehler“, kein Treffer auf der Scheibe).

Die Anzeige-App zeigt dieselben Signale.

### Stechschuss

Bei einem Stechschuss beginnt die Scheibe leer und zeigt nur diesen Schuss.
Der Umschalter zeigt „STECHSCHUSS n“, ein roter Hinweis nennt den Durchgang,
die Wertung (volle Ringe oder ab dem 4. Zehntel) und das unveränderte
Gesamtergebnis der Wertung. Die Uhr zeigt vor dem ersten Stechschuss die
Vorbereitungszeit („Vorbereitung · nur Trockenschüsse“, 2 Minuten), danach
50 Sekunden Schießzeit. Ein Schuss in der Vorbereitungszeit wird nicht
gewertet, die Anzeige weist darauf hin.

### Bedienung per Nummernpad

Wo am Stand kein Platz für Maus oder Touch ist, lässt sich die Anzeige
vollständig mit einem Nummernpad bedienen. Ein Feld muss dafür nicht
angeklickt werden; Nummern und eine gelbe Markierung erscheinen, sobald
eine Pad-Taste gedrückt wird, und verschwinden bei Maus- oder
Touch-Bedienung wieder. **\*** zeigt die Tastenhilfe. Für einen Mini-PC,
der die Anzeige nach dem Einschalten selbst startet, siehe
[Mini-PC am Stand](13-installation.md#mini-pc-am-stand-kiosk).

| Taste | In der Anzeige |
|---|---|
| **Enter** | Menü: Serie starten, Starter wählen, Preisschießen, Probe/Wertung umschalten, Disziplin, Ergebnis mitnehmen, Zoom, Stand freigeben, Tastenhilfe (nur was gerade möglich ist) |
| **/** | Probe ↔ Wertung umschalten, mit Rückfrage; dieselben Regeln wie beim Umschalter |
| **+** / **−** | Zoomstufe näher / weiter, **0** = Auto |
| **↑ ↓ Bild↑ Bild↓ Pos1 Ende** | Schussliste blättern (mit NumLock an: 8, 2, 9, 3, 7, 1) |
| **\*** | Tastenhilfe; **3 Sekunden halten** lädt die Seite neu |

| Taste | In Menüs und Rückfragen |
|---|---|
| **1 … 9** | Eintrag mit dieser Nummer (bei bis zu neun Einträgen) |
| **↑ ↓**, **Bild↑ Bild↓ Pos1 Ende** | Markierung verschieben (lange Starterlisten) |
| **Enter** | markierten Eintrag ausführen; in Rückfragen „Ja“ |
| **−** oder **.** | zurück bzw. „Nein“ |

Im Preisschießen mit Selbstbedienung tippt der Teilnehmer seine
**Teilnehmer- oder Passnummer** ein (**−** löscht die letzte Ziffer), der
erste Treffer ist markiert und wird mit **Enter** gewählt. Im Wettkampf
wählt der Starter wie gewohnt aus der Liste.

Die Bediensperre der Standsteuerung gilt auch für das Pad.

### Zoom

Im Modus **Auto** wählt die Anzeige selbst die kleinste Vergrößerung, in der
alle Schüsse der laufenden Serie zu sehen sind. Alternativ gibt es fünf feste
Stufen.

![Zoom-Menü](bilder/standpc-zoom.png)

### Ergebnis mitnehmen

Über 📤 kann sich der Schütze das Ergebnis seiner letzten Scheibe auf diesem
Stand mitnehmen, auch nachdem der Stand schon freigegeben wurde (Ergebnisse
der letzten 12 Stunden).

![Ergebnis mitnehmen](bilder/standpc-ergebnis.png)

- **Per E-Mail senden:** schickt das Einzelergebnis als PDF an die in den
  Stammdaten hinterlegte Adresse. Die Adresse wird am Stand nur gekürzt
  angezeigt. Voraussetzung: Mailserver in den
  [Einstellungen](08-verwaltung.md#einstellungen) eingerichtet.
- **Ausdrucken:** druckt das PDF auf dem in den Einstellungen gewählten
  Drucker.
- **QR-Code für die App:** zeigt einen QR-Code mit bis zu 60 Schüssen
  inklusive Trefferlage. Er wird mit der App „My Shootings“ gescannt (siehe
  [Apps](09-apps.md#app-my-shootings)).

Zum Schutz vor Missbrauch sind E-Mail und Druck auf drei Vorgänge je Ergebnis
in zehn Minuten begrenzt.

![QR-Code für die App](bilder/standpc-ergebnis-qr.png)

### Preisschießen am Stand

Läuft am Stand ein Preisschießen, öffnet sich das Menü automatisch, sobald
eine Auswahl ansteht. Der Teilnehmer wählt seine nächste Scheibe, kann
weitere Scheiben oder Sets buchen und den Stand freigeben. Ist ein Stand für
**Selbstbedienung** freigegeben, sucht sich der Teilnehmer zuerst selbst
über Teilnehmernummer, Passnummer oder Namen aus.

![Preisschießen-Menü am Stand](bilder/standpc-preisschiessen.png)

*Die Zahlen hinter den Scheiben bedeuten gekauft/beendet.*

### Wettkampf-Selbstbedienung am Stand

Ist ein Stand für einen Wettkampf auf Selbstbedienung geschaltet (siehe
[Stand-Leiste](06-ergebnisse.md#selbstbedienung)), zeigt die Anzeige
„Starter wählen…“ und öffnet die Starterliste automatisch (sonst über
**📋**). Angezeigt werden nur Starter ohne Ergebnis, mit Verein,
Mannschaft, Startnummer bzw. Paarung; das Suchfeld filtert nach Name,
Verein oder Mannschaft. Nach der Bestätigung „Als … starten?“ ist der Stand
belegt und es geht wie gewohnt mit Probe und Wertung weiter. Nach **Stand
freigeben** erscheint wieder die Starterliste. Die
[Standanzeige-App](09-apps.md#standanzeige-app) bietet dieselbe Auswahl.

## Standaktion

Hilfsfunktionen für Störungen im laufenden Betrieb:

- **Schütze transferieren:** Eine laufende Sitzung auf einen anderen, freien
  Stand verschieben, z. B. bei einem Geräteausfall. Erst den Quell-Stand,
  dann den Ziel-Stand anklicken. Gehört die Sitzung zu einem laufenden
  [Spiel](12-spiele.md), zieht das Spiel mit um: alle Spieler des alten
  Stands schießen am neuen weiter, die Scheibe (LG/LP) bleibt, der
  Spielverlauf vermerkt den Wechsel.
- **Lokale Durchgänge importieren:** Durchgänge, die ein Stand ohne Server
  geschossen hat (z. B. die Standanzeige-App mit
  [eingebautem Stand-PC](09-apps.md#eingebauter-stand-pc)), vom Stand-PC
  abrufen und einem Schützen, Wettkampf oder Preisschießen zuordnen.
- **Disziplinen auf Stand-PC übertragen:** Disziplinliste für den Betrieb
  ohne Serververbindung auf einen Stand-PC schreiben.

![Standaktion](bilder/standaktion.png)
