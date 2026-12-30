# 12. Spiele

Die Kachel **Spiele** bietet Spiele für bis zu 8 Schützen, bei denen der Schuss
den Würfel ersetzt. Die Spieler müssen nichts entscheiden: jeder Schuss vom
Stand des Spielers, der dran ist, ist ein Zug. Das Spielbrett läuft auf einem
Bildschirm mit, am Stand steht, wer gerade dran ist. Jedes Spiel wird
gespeichert und kann später noch einmal abgespielt werden.

Ein Klick auf die Kachel öffnet direkt das Formular für ein **neues Spiel**.
Laufende Spiele stehen immer oben auf der Seite. Die übrigen Spiele zeigt der
Knopf **📂 Gespeicherte Spiele** rechts oben (mit **+ Neues Spiel** geht es
zurück zum Formular). In dieser Liste stehen unterbrochene Spiele oben, alle
anderen nach Datum, die neuesten zuerst.

![Spiele](bilder/spiele.png)

*Oben ein laufendes Spiel mit der Spielleitung je Spieler (🎯 = am Zug, ein
Spieler pausiert, sein Stand ist frei). Darunter die gespeicherten Spiele: ein
unterbrochenes mit der Standauswahl zum Fortsetzen und ein beendetes mit
Plätzen.*

## Spiel anlegen

![Neues Spiel](bilder/spiele-neu.png)

Im Formular für ein neues Spiel werden festgelegt:

- **Spiel:** per Klick auf eine der Kacheln mit dem Bild des Spiels. Links
  stehen die **Einzelspieler-Spiele** (jeder für sich), rechts eingerahmt die
  **Mannschaftsspiele** (Rot gegen Blau, erkennbar an 🔴🔵). Fährt man mit der
  Maus über eine Kachel, erscheint die Kurzbeschreibung.
- **Name** (erscheint auf der Anzeige). Der Vorschlag „Spiel + Datum“ wechselt
  mit der gewählten Kachel.
- **Scheibe:** **Spielscheibe** (Standard, Ringe 1–6, siehe unten) oder
  **normale Ringscheibe** (Werte 0–10).
- **Vorwärtszug:** **Ganzring** (0–10 Felder) oder nur die **Zehntelstelle**
  (9,7 → 7 Felder, 10,0 → 0). Die Zehntelstelle ist fast reiner Zufall wie
  ein Würfel und gleicht starke und schwache Schützen aus.
- **Rückwärtszug:** **ohne** (Standard), **Ganzring** oder **Zehntelstelle**.
  Derselbe Schuss zieht dann erst vorwärts und anschließend um diesen Wert
  zurück – mit Ganzring vor und Zehntelstelle zurück bringt eine 9,7 also
  9 Felder vor und 7 zurück. Wer mit dem Vorwärtszug ins Ziel kommt, zieht
  nicht mehr zurück.
- Spieloptionen je Spiel, z. B. das **Ziel** beim Schlammrennen oder
  **Streckenlänge** und **Rennen** beim Pferderennen (siehe unten)
- **Runden nach dem ersten Zieleinlauf** (1–99, Standard 5): Ist der erste
  Spieler im Ziel, hat jeder übrige Spieler höchstens noch so viele Züge;
  danach endet das Spiel und die erreichte Position entscheidet. So zieht
  sich ein Spiel nicht endlos, wenn einzelne Spieler weit zurückliegen.
- **Spieler in Zugreihenfolge:** Schütze aus den Mitgliedern (Suche nach
  Namen, voreingestellt nur Mitglieder priorisierter Vereine – siehe
  [Namenssuche](01-ueberblick.md#namenssuche); ein Gast kann direkt als
  neuer Schütze angelegt werden), **Stand**
  und **Scheibe** (LG oder LP). Mehrere Spieler können sich einen Stand
  teilen, sie schießen dann abwechselnd auf dieselbe Scheibe. Die
  Reihenfolge lässt sich verschieben oder **auslosen**.

**Speichern und starten** belegt die Stände: je Stand eine Scheibe ohne
Probeschüsse mit der Disziplin „Spiel LG“ bzw. „Spiel LP“ (wird beim ersten
Spiel automatisch angelegt). Ein belegter Stand muss vorher freigegeben
werden. **Nur speichern** legt das Spiel unter den gespeicherten Spielen
ab; dort kann es bearbeitet und später gestartet werden. **Eingaben verwerfen**
leert das Formular.

## Ablauf

- Wer dran ist, steht groß auf der Anzeige und am Stand-PC. Ein Schuss vom
  Stand des Spielers, der dran ist, ist sein Zug; danach ist der Nächste dran.
- 0 Ringe (bzw. Zehntelstelle 0) und Fehlschüsse: kein Zug (beim
  Rückwärtszug entsprechend kein Zug zurück).
- Schüsse von einem anderen Stand zählen nicht; der Stand-PC meldet dann
  „Schuss nicht gewertet – … ist dran“.
- Wer im Ziel ist, setzt aus. Das Spiel endet, sobald die Plätze 1 bis 3
  feststehen (bei zwei oder drei Spielern, sobald nur noch einer übrig ist)
  oder die eingestellten Runden nach dem ersten Zieleinlauf geschossen sind;
  die übrigen Plätze ergeben sich aus der erreichten Position. Danach werden
  die Stände automatisch freigegeben. Anzeige und Stand-PC zeigen nach dem
  ersten Zieleinlauf „Runde x von y“.
- **Letzten Zug zurücknehmen** (z. B. nach einer Fehlauslösung) nimmt den
  zuletzt gewerteten Zug zurück, **Abbrechen** beendet das Spiel und gibt die
  Stände frei.
- **🏁 Jetzt werten** beendet das Spiel sofort und vergibt die Plätze nach
  der erreichten Position.
- **⏸ Unterbrechen** gibt alle Stände frei, der Spielstand bleibt erhalten
  (siehe unten).
- **Revanche** legt ein neues Spiel mit denselben Spielern an.

### Spielleitung während des Spiels

Bei einem laufenden Spiel steht in der Kachel jeder Spieler mit Stand,
Position und eigenen Knöpfen:

- **⏸ Pausieren:** Der Spieler setzt auf unbestimmte Zeit aus und wird beim
  Schießen übersprungen; seine Figur bleibt stehen. Schießt außer ihm niemand
  mehr an seinem Stand, wird gefragt, ob der **Stand freigegeben** werden
  soll – er steht dann für andere Schützen zur Verfügung. Das geht auch
  später noch über **Stand freigeben**.
- **▶ Fortsetzen:** Der Spieler spielt wieder mit und kommt in der normalen
  Reihenfolge dran. Ein freigegebener Stand wird dabei wieder belegt; ist er
  inzwischen besetzt, den Spieler vorher mit **Stand wechseln** auf einen
  anderen Stand legen.
- **⇄ Stand wechseln:** Legt den Spieler auf einen anderen Stand (z. B. wenn
  ein Stand nicht richtig funktioniert), auf Wunsch mit anderer Scheibe.
  Schießt dort schon ein Spieler dieses Spiels, teilen sie sich den Stand
  (gleiche Scheibe nötig). Der alte Stand wird frei, sobald dort niemand mehr
  spielt. Einen ganzen Stand mit allen seinen Spielern verschiebt auch
  **Standaktion → Schütze transferieren** (siehe
  [Standaktion](02-standbetrieb.md#standaktion)).

Sind alle übrigen Spieler pausiert, ist niemand am Zug („Spielpause“), bis
einer fortgesetzt wird. Pausen, Standwechsel und Freigaben erscheinen in der
Liste der letzten Schüsse und in der Wiedergabe.

### Unterbrechen und später fortsetzen

Ein Spiel kann unterbrochen und später – auch an einem anderen Tag – fortgesetzt
werden. **⏸ Unterbrechen** gibt sofort alle Stände des Spiels frei; Positionen,
Pausen und Züge bleiben gespeichert, die Anzeige zeigt „Spiel unterbrochen“.

Beim unterbrochenen Spiel steht in der Kachel jeder Spieler mit Stand und
Scheibe zur Auswahl. Vor **▶ Fortsetzen** die Stände prüfen: ist ein Stand
inzwischen belegt (⚠ „Stand belegt“) oder nicht nutzbar, den Spieler auf einen
anderen Stand legen. Fortsetzen belegt alle Stände neu und das Spiel läuft mit
dem Spieler weiter, der vor der Unterbrechung dran war. Ist dabei ein Stand
belegt, wird nichts belegt und die Kachel meldet, welche Stände das Problem
sind. Pausierte Spieler bekommen ihren Stand erst, wenn sie fortgesetzt werden.
Auch ein unterbrochenes Spiel kann direkt gewertet oder abgebrochen werden.

![Anzeige am Stand](bilder/standpc-spiel.png)

*Am Stand-PC (und in der Standanzeige-App): grün und mit Signalton, wenn ein
Spieler dieses Stands dran ist, sonst „Bitte warten – … ist dran“ bzw. „…
pausiert“; rechts die Positionen der Spieler dieses Stands und der letzte
Zug.*

**Spielbrett am Stand:** Mit dem Häkchen **Spielbrett verkleinert in der
Anzeige am Stand einblenden** beim Anlegen erscheint das Spielbrett mit allen
Figuren zusätzlich rechts unten in der Anzeige am Stand-PC (höchstens die
halbe Höhe und 40 % der Breite, also höchstens 20 % des Bildschirms; Klicks
gehen durch). Das Anzeigegerät braucht dafür keinen Zugang zum Server – der
Stand-PC holt die Daten selbst. Im laufenden oder unterbrochenen Spiel
schaltet **🖼 Brett am Stand einblenden / ausblenden** in der Spielkarte das
Brett jederzeit um; die Stände übernehmen das nach etwa einer Sekunde. Die
native Standanzeige-App zeigt das Brett nicht.

## Anzeige

**📺 Anzeige öffnen** zeigt das Spielbrett im Browser (Adresse
`/spiele/anzeige/<id>` am Server). Für einen Bildschirm im Vorraum wählt man
eine der [Anzeigen](06-ergebnisse.md#anzeigen) und klickt **Auf Anzeige
zeigen** – der Bildschirm wechselt dann zum Spiel. **Anzeige zurückgeben**
stellt die vorherige Belegung des Bildschirms wieder her.

![Schlammrennen](bilder/spiel-schlammrennen.png)

Die Figuren laufen Feld für Feld, rutschen die Schlammrutschen entlang und
springen über besetzte Felder. Rechts stehen der Spieler am Zug, alle Spieler
mit Stand und Position und die letzten Schüsse (auch nicht gewertete). Am Ende
erscheint die Siegerehrung.

Bei beendeten Spielen spielt **▶ Wiedergabe** das ganze Spiel noch einmal ab
(Pause, von vorne, 0,5- bis 4-fache Geschwindigkeit), **📺 Endstand** zeigt
das Brett nach dem letzten Zug.

## Schlammrennen

100 Felder in Schlangenlinien vom Start zum Ziel, vier **Schlammrutschen**
(7–29, 23–51, 44–76, 67–94). Wer auf einem Ende einer Rutsche landet, rutscht
zum anderen Ende – vom unteren Ende vor, vom oberen zurück.

- **Besetzte Felder** werden in Laufrichtung übersprungen, auch am Ende einer
  Rutsche. Landet ein Spieler dadurch auf einer Rutsche, rutscht er.
  Start und Ziel nehmen beliebig viele Spieler auf.
- **Rückwärtszug:** Feld für Feld zurück, höchstens bis zum Start. Besetzte
  Felder werden rückwärts übersprungen, Rutschen gelten wie beim Vorwärtszug.
- **Ziel:** Standard ist **genau treffen** – wer zu viel schießt, prallt am
  Ziel um den Rest zurück (Feld 98 + 5 → Feld 97). Alternativ genügt es, das
  Ziel zu **erreichen oder zu überschreiten**.

## Pferderennen

![Pferderennen](bilder/spiel-pferderennen.png)

*Ein Hindernisrennen über 80 Felder: Hürden (rot-weiß) und Wassergräben
(blau). Jedes Pferd läuft in seiner eigenen Spur.*

Eine Runde auf der Ovalbahn gegen den Uhrzeigersinn. Start und Ziel liegen
auf der Zielgeraden. Jedes Pferd hat eine eigene Spur, die Pferde behindern
sich nicht gegenseitig.

- **Streckenlänge:** 60, **80** (Standard) oder 100 Felder.
- **Rennen:** **Hindernisrennen** (Standard) oder **Flachrennen** ohne
  Hindernisse. Beim Hindernisrennen gibt es vier Hürden und drei
  Wassergräben, gleichmäßig über die Strecke verteilt:
  - **Hürde:** Ist der Zug kleiner als der eingestellte **Hürdenwert**
    (1–10, Standard 5), reicht der Anlauf nicht. Das Pferd verweigert und
    bleibt vor der Hürde stehen. Ab dem Hürdenwert springt es darüber.
  - **Wassergraben:** Wer genau darauf landet, fällt 3 Felder zurück.
- **Ziel:** Standard ist **erreichen oder überschreiten**. Alternativ muss
  das Ziel **genau** getroffen werden, sonst prallt das Pferd zurück.
- Spielscheibe, Vorwärts- und Rückwärtszug, Runden nach dem ersten
  Zieleinlauf sowie Pausieren, Standwechsel und Unterbrechen funktionieren
  wie beim Schlammrennen. Beim Rückwärtszug spielen Hürden keine Rolle, ein
  Wassergraben schon.

## Fuchsjagd

![Fuchsjagd](bilder/spiel-fuchsjagd.png)

*Der Fuchs (🦊, erster Spieler) läuft mit Vorsprung voraus, die Jäger folgen
auf dem Waldpfad.*

Ein Pfad mit 100 Feldern durch den Wald, von der Start-Lichtung bis zum
Fuchsbau.

- **Der Fuchs** ist der erste Spieler der Zugreihenfolge (im Formular mit 🦊
  markiert). Er startet mit **Vorsprung** (1–20 Felder, Standard 10) und
  schießt als Erster. Alle anderen Spieler sind **Jäger** und starten am
  Start. Es braucht mindestens 2 Spieler.
- **Fuchs gefangen:** Erreicht ein Jäger das Feld des Fuchses, hat dieser
  Jäger gewonnen. Ein Jäger, der weiter ziehen könnte, bleibt auf dem Feld
  des Fuchses stehen.
- **Fuchs entkommen:** Erreicht der Fuchs den Fuchsbau (Feld 100, erreichen
  genügt), bevor er eingeholt wird, hat der Fuchs gewonnen.
- **Besetzte Felder:** Jäger dürfen an anderen Jägern vorbeiziehen. Endet der
  Zug auf dem Feld eines anderen Jägers, bleibt der Jäger auf dem nächsten
  freien Feld davor stehen (Beispiel: Jäger auf 4 und 6, ein Jäger am Start
  schießt eine 6 → Feld 5). Am Start dürfen beliebig viele stehen.
- **Plätze:** Der Sieger wird Erster, die übrigen Jäger folgen nach Position,
  ein gefangener Fuchs wird Letzter.
- Spielscheibe, Vorwärts- und Rückwärtszug gibt es wie bei den anderen
  Spielen. Kommt der Fuchs mit einem Rückwärtszug auf das Feld eines Jägers,
  ist er gefangen. Fängt ein Jäger den Fuchs, entfällt sein Rückwärtszug aus
  demselben Schuss. Eine Rundenbegrenzung gibt es nicht, das Spiel endet mit
  Fang oder Flucht.

## Ringkampf

![Ringkampf](bilder/spiel-ringkampf.png)

*Oben der gemeinsame Ringvorrat (hier zählen nur 3 bis 10, die 8, 9 und 10
sind schon vergriffen), unten die Punkte der Spieler.*

Alle Spieler kämpfen um einen gemeinsamen **Vorrat an Ringwerten**. Es gibt
kein Spielbrett, die Position eines Spielers sind seine Punkte.

- **Vorrat:** Jeder Wert ist gleich oft vorhanden (Option **Vorrat je Wert**,
  2–20, Standard 3 – also drei Zehner, drei Neuner …). Welche Werte es gibt,
  hängt vom **Schusswert** ab: Ganzring 1–10, Zehntelstelle 1–9, mit
  Spielscheibe Ringe bzw. Sechstel 1–6.
- **Wert holen:** Wer einen Wert schießt, holt sich einen davon, solange noch
  welche übrig sind. Ist der Wert vergriffen, zählt der Schuss **0**.
- **Schlechtester Wert, der zählt** (Standard 1): kleinere Werte sind aus dem
  Spiel, als wären sie schon vergriffen. Bei 3 zählen die 1 und die 2 also 0.
- **Runden** (Standard 10): Jeder Spieler hat so viele Schüsse. Das Spiel
  endet danach oder schon früher, sobald kein zählbarer Wert mehr übrig ist.
- **Tabelle:** nach der Summe der geholten Werte, bei Gleichstand gewinnt,
  wer mehr Werte geholt hat.
- **Anzeige:** Die Röhren oben zeigen, wie viele Werte jeweils noch übrig
  sind (✗ = vergriffen, – = zählt nicht). Ein geholter Wert fliegt zur Figur
  des Spielers, dessen Säule dann wächst. Am Stand-PC und in der Spielleitung
  steht der Vorrat als Zeile, z. B. „Vorrat 10×– · 9×2 · 8×2“.

## Mannschafts-Tauziehen

![Tauziehen](bilder/spiel-tauziehen.png)

*Rot (3 Schützen) gegen Blau (2 Schützen): das Seil hängt 6 zu Rot, die
Markierungen liegen bei 15.*

Zwei Mannschaften, **Rot** und **Blau**, ziehen an einem Seil. Beim Anlegen
bekommt jeder Spieler in der Spielerliste seine **Mannschaft** (die Spalte
erscheint nur bei diesem Spiel). Jede Mannschaft braucht mindestens einen
Schützen.

- **Reihenfolge:** abwechselnd Rot, Blau, Rot, Blau …, innerhalb der
  Mannschaft der Reihe nach. Jeder Schuss zieht das Seil um seinen Wert zur
  eigenen Seite.
- **Ungleiche Mannschaften:** Hat eine Mannschaft weniger Schützen, schießen
  ihre Schützen reihum öfter. Je Runde gibt einer von ihnen einen zweiten
  Schuss ab, in der nächsten Runde der nächste (bei 3 gegen 2: Runde 1
  B1 B2 B1, Runde 2 B2 B1 B2).
- **Markierung** (5–100, Standard 15): Wer das Seil so weit zu sich zieht,
  gewinnt. Gewertet wird aber erst, wenn beide Mannschaften gleich oft
  geschossen haben, also nach jedem Paar Rot/Blau. Zieht Rot das Seil über
  die Markierung, hat Blau noch einen Schuss und kann es wieder zurückziehen.
  Die Anzeige zeigt die Seillage trotzdem nach jedem Schuss. Mit der
  Zehntelstelle geht es schneller als mit Ganzring, weil die Werte stärker
  streuen.
- **Runden** (Standard 15): Eine Runde hat so viele Schüsse je Mannschaft, wie
  die größere Mannschaft Schützen hat. Nach der letzten Runde gewinnt die
  Mannschaft, zu der das Seil hängt. Steht es genau in der Mitte, ist es
  unentschieden. **Jetzt werten** wertet ebenso nach der Seillage.
- **Plätze:** Alle Schützen der Siegermannschaft bekommen Platz 1, die anderen
  Platz 2, bei Unentschieden alle Platz 1.
- **Pausieren:** Ein pausierter Schütze wird übersprungen, seine Mannschaft
  schießt mit den übrigen weiter. Sind alle Schützen einer Mannschaft
  pausiert, wartet das Spiel.
- **Anzeige:** Das Seil mit der gelben Mitte gleitet bei jedem Schuss, die
  Mannschaften ziehen mit. Oben stehen die Seillage und die gezogene Summe je
  Mannschaft. Am Stand-PC steht z. B. „Seil 6 zu Rot · Markierung 15“.

## Turmbau

![Turmbau](bilder/spiel-turmbau.png)

*Rot baut schon an Reihe 3, Blau fehlt in Reihe 2 noch eine 5. Gestrichelt:
die Steine der aktuellen Reihe, blass: die Reihen darüber.*

Rot und Blau bauen je einen **Burgturm**. Die Mannschaften werden wie beim
Tauziehen je Spieler gewählt, auch die Reihenfolge ist gleich: abwechselnd Rot
und Blau, die kleinere Mannschaft schießt reihum öfter.

- **Turm:** Er hat die gewählte **Höhe** (5–10 Reihen, Standard 10) mit je
  5 Steinen. Jeder Stein trägt einen zufälligen Wert vom **kleinsten
  Steinwert** (Standard 3) bis zum Höchstwert der Scheibe (Spielscheibe 6,
  Ganzring 10, Zehntelstelle 9). Werte dürfen in einer Reihe doppelt
  vorkommen. Beide Türme sind gleich.
- **Bauen:** Ein Schuss setzt einen Stein der aktuellen Reihe mit genau diesem
  Wert, egal welches Mannschaftsmitglied schießt. Passt der Wert nicht, gibt
  es keinen Stein. Die nächste Reihe beginnt erst, wenn alle 5 Steine der
  aktuellen Reihe gesetzt sind.
- **Sieg:** Wer den Turm zuerst fertig hat, gewinnt. Gewertet wird erst, wenn
  beide Mannschaften gleich oft geschossen haben: Wird Rot fertig, hat Blau
  noch einen Schuss. Werden beide im selben Zug fertig, ist es unentschieden.
- **Runden** (10–99, Standard 40): Ist bis dahin kein Turm fertig, gewinnt die
  Mannschaft mit den meisten Steinen (gleich viele: unentschieden). **Jetzt
  werten** wertet ebenso.
- **Anzeige:** Gesetzte Steine sind grau mit Mannschaftsfarbe, die aktuelle
  Reihe ist gestrichelt hervorgehoben. Ein gesetzter Stein fliegt vom Schützen
  in den Turm, ein unpassender Wert erscheint als rotes ✗. Ein fertiger Turm
  bekommt Zinnen und eine Fahne. Am Stand-PC stehen die noch fehlenden Werte,
  z. B. „Rot Reihe 3/10: 9 · 10 | Blau Reihe 2/10: 10“.

## Spielscheibe (Ringe 1–6)

![Spielscheibe LG](bilder/spielscheibe-lg.png)

*Spielscheibe LG am Stand-PC. Die Ringe 1–6 liegen im schwarzen Spiegel,
außen bleibt ein schwarzer 0-Ring.*

Mit der Option **Scheibe → Spielscheibe** (bei allen Spielen der Standard)
wird statt der normalen Ringwertung wie mit einem Würfel gewertet. Geschossen wird weiter auf die normale LG- bzw.
LP-Karte und wie gewohnt auf den schwarzen Spiegel gezielt. Am Stand-PC und
auf den Anzeigen erscheint die Spielscheibe.

- **Ringe 1–6** liegen komplett im Spiegel. Außen bleibt ein schwarzer
  **0-Ring**: Wer ihn oder das Weiße trifft, bekommt 0 (kein Zug). So wird auf
  den Spiegel gezielt, ohne an den Rand der Karte zu kommen.
  - **LG:** Ringbreite 2,5 mm. Die Ringe entsprechen den gedruckten
    Ringlinien 10 bis 5 der LG-Scheibe (6er = Innenzehner-Punkt Ø 0,5 mm,
    1er Ø 25,5 mm), der 0-Ring ist der gedruckte 4er.
  - **LP:** Alle Ringe sind gleich breit, auch der 0-Ring. Die sieben Ringe
    0–6 füllen genau den Spiegel (Ringbreite ≈ 4,57 mm, 1er Ø ≈ 50,4 mm).
- **Sechstel statt Zehntel:** Jeder Ring ist in Sechstel 1–6 unterteilt.
  1 ist der äußere Rand des Rings, 6 innen. Sie stehen wie die Zehntel hinter
  dem Komma: **4,3** = Ring 4, Sechstel 3. Es gibt keine 0 hinter dem Komma.
  Die Option **Zehntelstelle** beim Vorwärts- oder Rückwärtszug zählt bei der
  Spielscheibe diese Sechstel (4,3 → 3 Felder).
- Gewertet wird wie bei den Ringscheiben mit „Rand zählt“. Die Sechstel
  ergeben sich wie die Zehntel aus dem Abstand der Lochmitte.
- Die Spielscheiben sind auch in den Stammdaten unter den Glücksscheiben
  aufgeführt (Nr. 401 LG, 402 LP). Die Wertung der normalen Ringscheiben
  ist davon nicht betroffen.
