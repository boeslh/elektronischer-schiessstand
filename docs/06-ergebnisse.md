# 6. Ergebnisse, Wettkämpfe und Anzeigen

## Ergebnisse

Alle geschossenen Ergebnisse mit Schütze, Datum, Veranstaltung, Disziplin,
Schusszahl, Ergebnis (mit Anzahl Zehner) und Status. Filter nach Datum,
Name und Veranstaltung; archivierte Veranstaltungen lassen sich einblenden.
Je Ergebnis gibt es die **grafische Ansicht** und das **PDF**.

![Ergebnisse](bilder/ergebnisse.png)

### Grafische Ansicht

Alle Treffer einer Scheibe auf der Zielscheibe, daneben jede Serie mit
Zehntelwert und Teiler je Schuss. Zoomstufen wie am Stand. Mit dem Recht
„Ergebnisse korrigieren“ lassen sich einzelne Schüsse nachträglich
korrigieren (✎); jede Korrektur wird protokolliert. Rollen mit der Kachel
„Simulator“ sehen oben rechts zusätzlich **Bandkontrolle**: Dort werden die
Löcher im Papierband mit dem Ergebnis verglichen (siehe
[Bandkontrolle](07-technik.md#bandkontrolle)).

![Grafische Ansicht eines Ergebnisses](bilder/ergebnis-ansicht.png)

### Einzelergebnis als PDF

Das PDF fasst ein Ergebnis auf einer Seite zusammen: Kopf mit Name, Verein,
Sportklasse, Disziplin, Datum und Stand; Gesamtergebnis mit Innenzehnern
und den fünf besten Teilern; Trefferbild gesamt und je Serie mit
Ringbeschriftung. Unter jedem Schuss steht in Klammern der Wert der jeweils
anderen Wertungsart: bei Zehntelwertung der ganze Ring, bei Ringwertung der
Zehntelwert. Dasselbe PDF wird auch per E-Mail verschickt und am Stand
gedruckt.

![Einzelergebnis-PDF (Beispiel mit erfundenen Daten)](bilder/pdf-einzelergebnis.png)

## Wettkämpfe

Planung von Einzel-, Runden- und Gruppenwettkämpfen: Grunddaten,
teilnehmende Mannschaften und Einheiten, Starter. Ergebnisse können auch
manuell erfasst werden. Beendete Wettkämpfe
werden archiviert (siehe [Archiv](08-verwaltung.md#archiv)).

![Wettkämpfe](bilder/wettkaempfe.png)

In den Grunddaten eines Wettkampfs werden neben Name, Typ, Datum, Disziplin
und Ort auch die Wertung und der Umgang mit der Schießzeit festgelegt:

![Grunddaten eines Rundenwettkampfs](bilder/wettkampf-bearbeiten.png)

Mannschaften lassen sich direkt in der Wettkampf-Bearbeitung anlegen und
bearbeiten, ohne zu den Stammdaten zu wechseln. **„+ Neue Mannschaft“** (beim
Rundenwettkampf neben Heim/Gast, beim Gruppenwettkampf in der Suche) öffnet
ein Fenster mit denselben Feldern wie unter Stammdaten → Mannschaften. Nach
dem Anlegen können dort gleich die Mitglieder gesucht und hinzugefügt werden.
Eine neue Mannschaft wird beim Rundenwettkampf als Heim bzw. Gast
vorgewählt, beim Gruppenwettkampf gleich als Teilnehmer eingetragen.
Bestehende Mannschaften öffnet **✎** (neben der Auswahl, am
Teilnehmer und im Mannschaftsabschnitt der Starter).

### Rundenwettkampf

Ein Rundenwettkampf hat eine Heim- und eine Gastmannschaft. Sie werden
ausgewählt und mit **„Mannschaften übernehmen“** in den Wettkampf
eingetragen. Danach übernimmt **„Starter beider Mannschaften
übernehmen“** die Mitglieder beider Mannschaften als Starter. Je Starter
gibt es die Rolle **S** (Stammschütze), **E** (Ersatz, wird gewertet) oder
**AK** (außer Konkurrenz). Es gibt zwei Wertungsarten:

- **Mannschaftswettkampf:** Es entscheidet das Mannschaftsergebnis. Unter
  **Mannschaftswertung** wird festgelegt, wie viele Schützen je Mannschaft
  zählen (die besten 2 bis 10 oder alle). Diese Vorgabe gilt für die
  Auswertung, das PDF und die Anzeigen (Ergebnis und Hochrechnung).
- **Paarungswettkampf:** Je **Paarung** schießt ein Heim- gegen einen
  Gastschützen; das bessere Ergebnis (Zehntel bzw. Ringe) bringt der
  Mannschaft einen Punkt. Es gewinnt die Mannschaft mit den meisten Punkten.
  Bei vier Paarungen und Punktgleichstand zählt das Mannschaftsergebnis (Summe
  der gepaarten Schützen) als weiterer Punkt. Die Paarungen (1–5) werden je
  Starter zugeordnet, **„Automatisch zuordnen“** verteilt die Stammschützen
  der Reihe nach. Eine Übersicht zeigt, wer gegen wen schießt; **▲ / ▼**
  schiebt dort einen Schützen eine Paarung nach oben bzw. unten (der
  Mannschaftskamerad der Nachbar-Paarung tauscht den Platz).

### Stand-Leiste

Sobald ein Wettkampf Starter hat, zeigt die Wettkampf-Bearbeitung rechts eine
**Stand-Leiste** mit den Ständen im eingestellten Bereich (frei, für diesen
Wettkampf belegt, anderweitig belegt). Sie funktioniert wie die
[Wettkampf-Schnellbelegung](02-standbetrieb.md#wettkampf-schnellbelegung) der
Standsteuerung:

- Einen Starter am **⠿** auf einen freien Stand ziehen – oder ⠿ anklicken und
  dann den Stand anklicken.
- Im Paarungswettkampf eine ganze **Paarung** (⠿ vor der Paarungsnummer)
  ziehen: Heim auf den Stand, Gast rechts daneben.
- **Alle verteilen** verteilt alle offenen Starter (Paarungen nebeneinander)
  nach einer Rückfrage mit der Liste.
- **✕** auf einer Kachel hebt eine Zuweisung dieses Wettkampfs auf, solange
  noch kein Schuss gefallen ist.
- Neben dem Namen steht, auf welchem Stand ein Starter bereits ist („Stand 3 ·“
  = für einen anderen Wettkampf belegt).

Die Leiste lässt sich mit ✕ ausblenden und über **◀ Stände** am rechten Rand
wieder öffnen.

#### Selbstbedienung

Statt die Starter selbst zu verteilen, kann die Aufsicht Stände für den
Wettkampf auf **Selbstbedienung** schalten. Der Starter wählt sich dann
am Stand selbst aus der Starterliste aus (siehe
[Wettkampf-Selbstbedienung am Stand](02-standbetrieb.md#wettkampf-selbstbedienung-am-stand)).

- **Selbstbed.** auf einer freien Kachel reserviert diesen Stand, **beenden**
  hebt die Reservierung wieder auf. Reservierte Stände sind violett markiert
  („wartet auf Starterwahl“).
- **Alle → Selbstbed. (n)** schaltet alle freien Stände der Leiste um,
  **Selbstbed. beenden (n)** beendet die Selbstbedienung an allen Ständen
  dieses Wettkampfs. Wo gerade geschossen wird, bleibt die Scheibe; danach
  ist der Stand frei.
- Zur Auswahl stehen nur Starter **ohne Ergebnis**, die nicht gerade auf
  einem anderen Stand schießen. Ein Ergebnis hat, wer in diesem Wettkampf
  mindestens einen Wertungsschuss hat (auch manuell erfasst). Wer den Stand
  ohne Wertungsschuss freigibt, kann sich erneut auswählen.
- Disziplin und Wettkampf übernimmt der Stand wie bei einer Zuweisung durch
  die Aufsicht. Nach der Scheibe wartet der Stand wieder auf den nächsten
  Starter, bis die Reservierung beendet wird.
- Auch bei Paarungswettkämpfen möglich; die Stände sind dann nicht nach
  Paarungen geordnet.
- Ein Stand gehört höchstens zu einer Reservierung: Stände, die für ein
  Preisschießen oder einen anderen Wettkampf reserviert sind, gelten als
  belegt, normale Zuweisungen sind dort nicht möglich.

### Stechschüsse

Steht eine Paarung gleich, entscheiden einzelne Stechschüsse, bis der
Gleichstand gebrochen ist. Gesteuert wird über den Kasten **„Stechen
erforderlich“** in der [Standsteuerung](02-standbetrieb.md#gemeinsame-standaktionen).

Ablauf:

1. **Stand räumen:** Vor dem Aufruf zum Stechen verlassen alle Schützen den
   Stand. Der Kasten weist darauf hin; die Schützen bleiben angemeldet, ihre
   Ergebnisse bleiben an den Ständen stehen.
2. **Paarung aufrufen:** Der Bediener wählt die Paarung und für beide
   Schützen einen Stand. Angeboten werden freie Stände und die Stände der
   beiden Schützen; Stände anderer Schützen bleiben unberührt. Gibt es mehrere Stechen, wird von hinten
   nach vorne geschossen (Paarung 5 vor Paarung 4). Die Liste ist so
   sortiert, die erste Paarung ist mit „als Nächstes“ markiert.
3. **Stechschuss starten:** Mit **⚔ Stechschuss n starten** beginnt die
   Zeit. Vor dem ersten Stechschuss hat die Paarung **2 Minuten
   Vorbereitungszeit**, in der nur Trockenschüsse erlaubt sind. Ein Schuss
   in dieser Zeit wird nicht gewertet. Danach hat jeder Stechschuss
   **50 Sekunden**. Bei harter Schießzeit des Wettkampfs zählt ein Schuss
   nach Ablauf nicht, sonst läuft der Countdown ohne Wirkung.
4. Nach jedem Durchgang startet der Bediener den nächsten, bis die Paarung
   entschieden ist.

Wertung:

- Stechschuss 1 bis 3 werden in **vollen Ringen** verglichen, auch in
  Zehntel-Disziplinen, ab dem 4. Stechschuss in **Zehntel**.
- Die Paarung ist entschieden, sobald in einem Durchgang ein Schütze besser
  ist; bei Gleichstand folgt der nächste Durchgang.
- Kein Schuss zählt 0 („k. A.“): wenn die Zeit bei harter Schießzeit
  abgelaufen ist oder der Stand ohne Schuss freigegeben wurde.
- Jeder Stechschuss beginnt am Stand mit leerer Scheibe; das Ergebnis der
  Wertung bleibt unverändert. Stechschüsse erscheinen nicht als eigenes
  Ergebnis in der Ergebnisliste.
- In der Auswertung und im Ergebnis-PDF stehen die Stechschüsse separat im Abschnitt **Stechen**:
  je Paarung und Durchgang beide Schützen mit Wertung (Ringe/Zehntel) und
  wer den Punkt bekommt.

Der bisherige Weg über die Standaktionen (zwei Stände markieren →
**⚔ Stechschuss**) funktioniert weiter, wenn die Schützen noch an ihren
Ständen sitzen.

### Schießzeit und Umschalten Probe → Wertung

Die Zeiten selbst stehen in der [Disziplin](03-stammdaten.md#disziplinen)
(Gesamtzeit oder getrennte Probe- und Wertungszeit). Im Wettkampf wird
festgelegt, wie sie wirken:

| Schießzeit | Wirkung |
|---|---|
| **Uhrzeit** | nur die Uhrzeit wird angezeigt (weiße Schrift) |
| **Soft** | Zeit zählt herunter, hat aber keine Wirkung (grüne Schrift); nach Ablauf wird sie negativ |
| **Hard** | Zeit zählt herunter; nach Ablauf wird kein Schuss mehr gewertet (rote Schrift) |

| Umschalten Probe → Wertung | Ablauf |
|---|---|
| **Individuell** | Jeder Schütze schaltet selbst um. Gilt immer, wenn die Disziplin nur eine Gesamtzeit hat. Die Wertungszeit beginnt mit dem Ende der Probezeit oder früher mit dem Umschalten. |
| **Zentral** | Zeitstart (**⏱ Zeit starten**) und Umschalten (**Wertung**) nur über die Standsteuerung; am Stand ist der Umschalter gesperrt. Vor dem Start und nach Ablauf der Probezeit bis zur Wertungsfreigabe wird kein Schuss gewertet. Die Wertungszeit beginnt mit der Freigabe. |
| **Automatisch** | Nach Ablauf der Probezeit schaltet der Stand selbst auf Wertung, falls der Schütze das nicht schon vorher getan hat. |

Die Zeit läuft ab **⏱ Zeit starten** in der Standsteuerung (einzeln oder für
alle markierten Stände), sonst ab dem Beginn der Probe. Die Vorbelegung für
neue Wettkämpfe steht in den [Einstellungen](08-verwaltung.md#einstellungen).

### Trainingswettkampf mit virtuellen Gegnern

Ein Einzel- oder Rundenwettkampf kann in den Grunddaten als
**Trainingswettkampf mit virtuellen Gegnern** angelegt werden (nicht beim
Gruppenwettkampf). Darunter steht die Karte **🤖 Virtuelle Gegner**.

Jeder Gegner ist entweder eine **Stufe** mit **Tempo** oder ein vorhandenes
**Ergebnis**:

| Stufe | Schnitt je 10 Schuss (Zehntel) | Streuung je Serie |
|---|---|---|
| Neuling | 60,0 | ± 15 |
| Anfänger | 70,0 | ± 10 |
| Ungeübt | 80,0 | ± 9 |
| Erfahren | 90,0 | ± 7 |
| Gut | 95,0 | ± 6 |
| Sehr gut | 99,0 | ± 4 |
| Profi | 102,0 | ± 3 |
| Olympia | 104,0 | ± 2 |

Jede Serie des Gegners liegt im Bereich Schnitt ± Streuung, die Treffer
liegen um die Mitte gestreut und werden wie echte Schüsse gewertet. Bei
Ganzring-Disziplinen liegt das Ergebnis dadurch rund 5 Ringe je 10 Schuss
unter dem Zehntelwert.

| Tempo | fertig nach |
|---|---|
| sehr schnell | 50 % der Wertungszeit |
| schnell | 70 % |
| mittel | 80 % |
| langsam | 90 % |
| sehr langsam | 99 % |
| zu langsam | 99 %, braucht aber für die erste Hälfte der Schüsse 70 % der Zeit und muss sich dann beeilen |

**+ Gegner aus vorhandenem Ergebnis** wählt ein abgeschlossenes Ergebnis
derselben Disziplin mit gleicher Schusszahl (Suche nach Namen). Es wird
genau so abgespielt, wie es geschossen wurde: dieselben Treffer im
ursprünglichen zeitlichen Abstand. In der Anzeige erscheint der Gegner unter
seinem Namen in der Liste („Gegner C (12.11.)“), der Name ist änderbar.

Die Gegner schießen nur die Wertung. Sie starten, sobald der erste echte
Starter des Wettkampfs auf Wertung umschaltet (bzw. die Wertung zentral
freigegeben wird). Die **Wertungszeit der virtuellen Gegner** ist in den
Grunddaten einstellbar, leer gilt die Wertungszeit der Disziplin (ohne
Zeit: 75 s je Schuss). Nach dem Start lassen sich die Gegner nicht mehr
ändern; **↺ Gegner zurücksetzen** löscht ihre Schüsse, sie starten dann mit
dem nächsten Wertungsbeginn neu (Stufen-Gegner mit neuen Schüssen).

Beim **Rundenwettkampf** wird nur die Heim-Mannschaft gewählt, Gast ist die
**Virtuelle Mannschaft**. **⇄ Virtuelle Mannschaft abgleichen** bringt sie auf
so viele Gegner, wie die Heim-Mannschaft Starter hat (ohne außer
Konkurrenz). Neue Gegner bekommen die daneben gewählte Stufe und das Tempo,
beim Paarungswettkampf dieselben Paarungsnummern wie die Heim-Schützen.

Die Gegner zählen in Ergebnisliste, Rundenwettkampf-Auswertung, PDF und
grafischer Ansicht wie echte Starter. In Stammdaten, Schützensuche,
Standbelegung und Selbstbedienung erscheinen sie nicht. Trainingswettkämpfe
werden nicht in die Online-Anzeige übertragen. Beim Löschen des
Wettkampfs werden die virtuellen Gegner mit entfernt.

**📺 Live-Ansicht** (in der Wettkampf-Bearbeitung und in der Liste **Live**)
zeigt Rangliste und Scheiben aller Teilnehmer, beim Rundenwettkampf dazu
die Mannschaftswerte bzw. Punkte:

![Live-Ansicht eines Trainingswettkampfs (Testdaten)](bilder/training-live.png)

Am Stand blendet die Anzeige rechts unten die Rangliste und die Scheiben
der Gegner ein, der eigene Platz ist grün markiert, beim Paarungswettkampf
steht der eigene Gegner vorne:

![Anzeige am Stand mit virtuellen Gegnern (Testdaten)](bilder/training-stand.png)

## Auswertung

Auswertungen von Wettkämpfen. Ergebnisse lassen sich als PDF ausgeben und
als „gespeicherte Auswertung“ ablegen:

| Reiter | Auswertung |
|---|---|
| **Rundenwettkampf** | nur die im Wettkampf eingestellte Wertungsart: Mannschaftswertung mit der festgelegten Anzahl der besten Schützen (vorbelegt, für gespeicherte Auswertungen änderbar) oder beim Paarungswettkampf die Paarungswertung mit Punkten, Mannschaftspunkt und Endstand sowie den Stechschüssen in einem eigenen Abschnitt; je Schütze nur der Wert der Disziplin (Ringe oder Zehntel) – am Bildschirm wie im PDF |
| **Gruppenwettkampf** | Gruppenwertung nach Ringen, Zehnteln oder Teiler, mit wählbarer Besten-Anzahl je Gruppe |
| **Meisterschaft** | Verweis auf die Kachel Meisterschaften, siehe [Kapitel 14](14-meisterschaften.md) |
| **Mannschaften Ringe** | Direktvergleich der Mannschaftsringe über mehrere Veranstaltungen – *in Entwicklung* |
| **Variable Auswertung** | frei zusammengestellte Auswertung über alle Scheiben, siehe unten |

![Auswertung](bilder/auswertung.png)

### Variable Auswertung

Die Auswertung entsteht in drei Schritten; jede Änderung rechnet sofort neu.
Unter einem Namen gespeichert wird die Einstellung, nicht das Ergebnis: Eine
geladene Auswertung zeigt immer den aktuellen Stand.

**1 Auswahl** – welche Scheiben zählen: Zeitraum, Wettkampf, Preisschießen,
Scheibe, Disziplin, Verein und Schützenklasse. Je Kriterium lassen sich mehrere
Einträge wählen („oder“), verschiedene Kriterien gelten zusammen („und“).
Wettkampf, Preisschießen und Scheibe beschreiben die Herkunft und ergänzen
sich: Wettkampf A und Preisschießen B ergibt die Scheiben aus beiden. Die
Schützenklasse stammt aus dem Starter bzw. dem Preisschießen-Teilnehmer;
Scheiben ohne beides (freies Training) fallen bei einer Klassenauswahl heraus.

**2 Wertung**

| Einstellung | Bedeutung |
|---|---|
| **Wertung** | Ringe, Zehntel, Teiler, Adler (abwechselnd aus Ring- und Teilerliste) oder Spaßwertungen: Vor- und Nachkomma eines Schusses addiert (9,7 → 16) bzw. nur die Nachkommastelle (9,7 → 7) |
| **Je Scheibe zählt** | Summe aller Schüsse oder bester Schuss |
| **Zielergebnis** | Es gewinnt, wer am nächsten daran liegt (z. B. Teiler, Ziel 222) |
| **Mehrere Ergebnisse je Teilnehmer** | *Summe der besten*: die gewählte Anzahl bester Ergebnisse wird addiert; wer weniger hat, steht hinter denen mit voller Anzahl. *Mittelwert*: Durchschnitt aller Ergebnisse, die Anzahl der Ergebnisse spielt für den Platz keine Rolle |
| **Faktoren** | Multiplikator für Ringe und Teiler je Disziplin oder Scheibe; die Scheibe hat Vorrang |
| **Gruppenwertung** | Mannschaften (aus den Startern der Wettkämpfe), Vereine, Gaue, Sportklassen oder Altersklassen. Die maximale Anzahl Mitglieder in der Wertung ist wählbar, es zählen die besten Ergebnisse der Gruppe. Altersklassen fassen die männliche und die weibliche Klasse gleichen Alters zusammen (Klassennummer der weiblichen Klasse = männliche + 1, z. B. Schüler männlich 20 und Schüler weiblich 21) |

**3 Ergebnis** – Einzelwertung oder, mit Gruppenwertung, die Gruppen in der
Reihenfolge ihrer Platzierung mit allen Einzelergebnissen darunter. Ergebnisse,
die nicht zu den gewerteten Besten der Gruppe gehören, stehen abgesetzt als
„nicht gewertet“ dabei. Gleiche Werte ergeben denselben Platz. Scheiben ohne Wert für die gewählte Wertung
(z. B. Gesamteingabe ohne Einzelschüsse bei einer Spaßwertung) werden nicht
gewertet und als Hinweis gezählt.

Die Ergebnisliste lässt sich ausgeben: **PDF** mit den Einstellungen der
Auswertung und der Ergebnisliste, Gruppen samt aller Mitglieder in einer
Datei. **CSV** für die Tabellenkalkulation, bei einer Gruppenwertung als zwei
Dateien: **CSV Gruppen** mit den Platzierungen und **CSV Einzel** mit den
Einzelergebnissen je Gruppe, einschließlich der Angabe, ob sie gewertet wurden.

Das PDF zeigt standardmäßig nur Platz, Name und Ergebnis, mit Gruppenwertung
auch die Gruppe. Unter **PDF-Liste** lassen sich Verein, Gau, Mannschaft,
Klasse, Anzahl Ergebnisse und gewertete Scheiben zuschalten und das Querformat
wählen. Die Auswahl wird mit der Auswertung gespeichert. Die CSV-Dateien
enthalten immer alle Spalten.

## Anzeigen

Bildschirme im Vorraum werden fest auf eine Adresse der
[Preisanzeige](#preisanzeige) eingestellt: `http://<Server>:8091/anzeige/<id>`.
Was dort erscheint, wird hier im Server zentral festgelegt, ohne an den
Bildschirm gehen zu müssen:

- **Standanzeige (Raster):** die Scheiben mehrerer Stände nebeneinander, live
- **Rundenwettkampf:** Zwischenstand eines Wettkampfs, wahlweise als
  **Liste** (Schützen mit Ergebnis) oder als **Scheiben** (je Mannschaft bis
  zu fünf Trefferbilder, in der Mitte Stand und Hochrechnung)
- **RWK-Dynamisch:** links alle belegten Stände als Trefferbilder (bei vielen
  Ständen seitenweise wechselnd), rechts die heute laufenden
  Rundenwettkämpfe mit Mannschaftsergebnis, Hochrechnung (HR) und den
  Einzelergebnissen, im Wechsel alle 10 Sekunden (einstellbar). Die Farben
  der Mannschaften (bis zu 5 Paarungen / 10 Mannschaften) sind einstellbar.
- **Meisterschaft:** Ergebnislisten einer
  [Meisterschaft](14-meisterschaften.md#anzeige). Zur Auswahl stehen nur
  angelegte Meisterschaften und ihre vorhandenen Listen (Disziplin · Klasse,
  Einzel oder Mannschaft); keine Auswahl = alle Listen. Noch nicht
  abgeschlossene Ergebnisse werden nach der Hochrechnung (HR) platziert.
  Mehrere Listen sowie Listen, die nicht auf eine Seite passen, wechseln
  nach der eingestellten Zeit (Standard 10 Sekunden).
- **Preisschießen (Kiosk):** Ergebnislisten eines Preisschießens (auch
  „automatisch das aktuell markierte“)
- **Spiel:** Spielbrett eines Spiels der Kachel [Spiele](12-spiele.md#anzeige)
  – wird dort per „Auf Anzeige zeigen“ belegt und wieder zurückgegeben

Einstellbar sind außerdem die angezeigten Stände, die Rastergröße und das
Wechselintervall.

![Anzeigen](bilder/anzeigen.png)

Die **Hochrechnung** rechnet den bisherigen Schnitt auf die volle
Schusszahl hoch; für die Mannschaft zählen die besten Schützen nach der im
Wettkampf festgelegten Wertung. Jedes Trefferbild zeigt außerdem die
Restzeit (Soft grün, Hard rot, siehe
[Schießzeit](#schießzeit-und-umschalten-probe--wertung)).

![Rundenwettkampf in der Scheibenansicht](bilder/anzeige-runde-scheiben.png)

Im **Paarungswettkampf** stehen die Schützen einer Paarung in der
Scheibenansicht übereinander. Wer nach Hochrechnung vorne liegt, bekommt
oben rechts einen grünen Punkt, der andere einen grauen; in der Mitte stehen
die Punkte. Während eines Stechschusses zeigt das Trefferbild nur den
Stechschuss, Gesamtergebnis und Hochrechnung bleiben die der Wertung.

![RWK-Dynamisch](bilder/anzeige-rwk-dynamisch.png)

## Preisanzeige

Die Preisanzeige ist ein eigener Dienst (Port 8091) für die Bildschirme:
Ergebnislisten von Preisschießen und Vereinsabenden sowie die oben
beschriebenen Anzeigen (`/anzeige/<id>`). Sie liest die Datenbank nur und
rechnet keine Wertungen selbst: Preisschießen-Wertungen kommen aus dem vom
Server vorberechneten Ergebnis-Speicher, die Live-Anzeigen lesen die
aktuellen Schüsse direkt. Der Server wird dadurch nicht belastet (siehe
[Kommunikation](10-kommunikation.md)).

![Preisanzeige – Auswahl](bilder/preisanzeige-start.png)

Je Preisschießen gibt es eine Startseite mit Kennzahlen und
Teilnehmersuche sowie die in der Anzeige-Konfiguration freigegebenen Listen.

![Preisanzeige – Startseite eines Preisschießens](bilder/preisanzeige.png)

![Preisanzeige – Ergebnisliste](bilder/preisanzeige-liste.png)
