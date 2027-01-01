# 8. Systemverwaltung

## Einstellungen

Zentrale Einstellungen für die gesamte Anlage:

| Bereich | Inhalt |
|---|---|
| **Anzeige** | Einträge pro Seite in langen Listen |
| **Schießstände** | welche Standnummern in der Standsteuerung erscheinen (je Browser, Standard: alle); **Stände ohne Messrahmen ausblenden** (je Browser, wirkt sofort): blendet in Standsteuerung, Stand-Leisten und der Standauswahl der Spiele Stände aus, an deren Stand-PC kein Messrahmen verbunden ist oder deren Stand-PC sich nicht meldet – belegte Stände bleiben sichtbar; darunter eine Tabelle mit zwei Zeilen je Stand: **1.** Verbindungsstatus, Adresse des Stand-PC (meldet sich normalerweise automatisch an, Kennzeichen *auto*), lokaler Dienst, Anzahl Durchgänge, Löschen; **2. Messrahmen** (Platine mit Mikrofonen und Ziel): Anbindung WLAN oder Serial-to-Ethernet-Adapter mit Adresse, der Stand-PC übernimmt die Änderung und startet neu, siehe [Anbindung über Serial-to-Ethernet-Adapter](07-technik.md#anbindung-über-serial-to-ethernet-adapter), dazu 🔒, wenn die Kommunikation mit dem Stand-PC signiert ist ([Stand-PC-Schlüssel](10-kommunikation.md#stand-pc-schlüssel)). Rechts daneben **Test** (Verkabelungstest, z. B. für einen neuen Stand; nicht während eines Durchgangs): öffnet ein Fenster mit laufendem Protokoll. Mit **Alle Tests** arbeitet der Stand-PC über die eingestellte Anbindung des Messrahmens nacheinander ab: 2× Licht aus/an (je 1 s), 2× Papiervorschub um den eingestellten Wert (Abstand 4 s), 2× Scheibenwechsler LG/LP (Abstand 4 s), Temperatur/Luftfeuchte des Temperatursensors, danach eine Sensorphase (Dauer einstellbar, Standard 30 s), in der man Mikrofone, Piezo und Frontplatte nacheinander antippt. Die Knöpfe **Licht**, **Vorschub**, **Umschalten LG/LP**, **Mikrofone & Piezo** und **Temperatur** testen nur diesen einen Teil. Während des ganzen Tests steht die Firmware im Sensor-Testmodus (`SET TESTMODE=1`): jede Auslösung erscheint mit Sensorname und Zeitabstand im Protokoll und als Zähler oben, es entsteht kein Schuss. Am Ende (auch bei **Abbrechen**) schaltet der Stand-PC den Testmodus aus, das Licht wieder auf automatisch und stellt den Scheibenwechsler auf die Disziplin des Stands zurück. Über den Adapter kommen die Sensorzeilen erst ab Firmware 4.31.0 (bei älterer Firmware und Anbindung „nur Adapter“ weist das Protokoll darauf hin). **Konfig sichern** (liest die komplette Konfiguration des Messrahmens jetzt aus und speichert sie mit optionaler Notiz beim Server, nur wenn ein Messrahmen verbunden ist) und **Gesichert (N)**: Liste der Sicherungen des Stands mit Firmware, MAC und Zahl der Änderungen gegenüber der vorherigen Sicherung; **Ansehen** zeigt nur die Einstellungen, die vom Firmware-Standard abweichen (mit Standardwert), sowie Änderungen gegenüber der vorherigen Sicherung (markiert, mit dem vorherigen Wert daneben); vollständig stehen alle Einstellungen in den Rohdaten, dazu die Rohdaten (WLAN-Passwort ausgeblendet) und **Als Datei herunterladen**. Unabhängig davon hält der Server jede Änderung automatisch im Verlauf der [Gerätekonfiguration](07-technik.md#gerätekonfiguration) fest. Dienst, Löschen, Messrahmen und Stände hinzufügen nur für Admin, siehe [Stände hinzufügen und löschen](#stände-hinzufügen-und-löschen) |
| **Online-Veröffentlichung (Internet)** | Adresse und API-Schlüssel des Online-Servers, Liste der übertragenen Preisschießen und Rundenwettkämpfe, siehe [Online-Anzeige](11-online.md) |
| **Wettkampf-Vorgaben (Schießzeit)** | Vorbelegung neuer Wettkämpfe: Zeithandling (Uhrzeit/Soft/Hard) und Umschalten Probe → Wertung (Individuell/Zentral/Automatisch), siehe [Schießzeit](06-ergebnisse.md#schießzeit-und-umschalten-probe--wertung) |
| **Entwicklermodus** | Schüsse per Mausklick auf die Scheibe auslösen (nur für Tests). Der Schuss landet zufällig bis zu 3 Ringe neben dem Klickpunkt, damit sich so keine guten Ergebnisse erzeugen lassen. Testschüsse der Messplatine (`TESTSHOOT`) zählen ebenfalls nur bei eingeschaltetem Entwicklermodus, sonst werden sie als verworfen gespeichert |
| **Schriftgrößen (Stand-PC)** | Schriftgrößen der Standanzeige je Bereich, Versand an alle Stände |
| **Admin-Passwort (Stand-PC)** | Passwort für die Admin-Oberfläche der Stand-PCs, Versand an alle Stände |
| **Ergebnis-Ausgabe am Stand** | Mailserver und Drucker für „Ergebnis mitnehmen“ |

![Einstellungen](bilder/einstellungen.png)

### Ergebnis-Ausgabe am Stand (E-Mail / Drucker)

Hier wird eingerichtet, was der Schütze am Stand über 📤 nutzen kann (siehe
[Ergebnis mitnehmen](02-standbetrieb.md#ergebnis-mitnehmen)):

- **Mailserver (SMTP):** Server, Port, Verschlüsselung (STARTTLS, SSL/TLS
  oder keine), Benutzername, Passwort, Absenderadresse und -name. Das
  Passwort wird nie angezeigt; ein leeres Feld lässt es unverändert.
- **Drucker:** Auswahl aus den auf dem Server eingerichteten Druckern (CUPS).
- **Testmail senden** und **Testseite drucken** prüfen die Einrichtung.

E-Mail und Druck werden am Stand nur angeboten, wenn sie hier eingerichtet
sind. Der QR-Code für die App ist immer verfügbar.

![Einstellungen – Ergebnis-Ausgabe](bilder/einstellungen-ergebnis-ausgabe.png)

*Server, Benutzer und Absender sind im Bild Beispielwerte.*

### Stände hinzufügen und löschen

Unter **Schießstände** listet die Tabelle alle Stände mit Stand-PC-Adresse,
Verbindungsstatus, lokalem Dienst und Anzahl der Durchgänge (nur Admin).

- **Hinzufügen:** Standnummer (1–99, die nächste freie ist vorgeschlagen)
  und optional ein Name. Mit **„Lokalen Stand-PC auf diesem Rechner
  einrichten“** wird zusätzlich der Stand-PC-Dienst auf dem Server-Rechner
  angelegt und gestartet (Konfiguration aus `config.json` als Vorlage, Ports
  nach Schema: Anzeige 9000+N, Messrahmen 9200+N). Die Anbindung des
  Messrahmens (WLAN, Adapter, WLAN + Adapter, USB) wird dabei gleich
  mitgegeben; die Adapter-Adresse ist nach dem
  [IP-Adressschema](10-kommunikation.md#ip-adressschema) vorbelegt.
- **Löschen:** Der Stand verschwindet aus allen Listen, seine Ergebnisse
  bleiben erhalten. Läuft auf dem Stand ein Durchgang, ist Löschen gesperrt.
  Gibt es auf diesem Rechner einen Dienst für den Stand, wird er gestoppt und
  entfernt; die Konfiguration wandert nach `standpc/geloeschte-staende/`
  (Stand 1 behält `config.json`, sie ist die Vorlage). Ein Stand-PC auf einem
  anderen Rechner muss dort abgeschaltet werden.
- **Wieder aufnehmen:** Eine gelöschte Nummer kann erneut hinzugefügt
  werden; alte Ergebnisse gehören dann wieder zu diesem Stand.
- **Selbstanmeldung:** Ein Stand-PC, der sich mit einer noch unbekannten
  Standnummer meldet, legt den Stand automatisch an. Gelöschte Stände
  bleiben gelöscht. Die Standsteuerung legt Stände nur noch beim allerersten
  Start an (Stand 1–10).
- Hinzufügen und Löschen erscheinen im [Protokoll](#protokoll).

Technik: Der Server läuft ohne root-Rechte. Für den Dienst legt er einen
Auftrag in `/var/lib/schiessstand-lanectl` ab, `schiessstand-lanectl.path`
startet das Hilfsskript (`standpc/lanectl/schiessstand-lanectl.sh`, root),
das `create-lane.sh` und `install-service.sh` aufruft. `install.sh` richtet
den Hilfsdienst auf dem Server-Rechner ein; Protokoll des Hilfsdienstes:
`/var/lib/schiessstand-lanectl/lanectl.log`.

### Dienste ein- und ausschalten

Der Abschnitt **Dienste** (nur Admin) listet die Dienste dieses Rechners mit
Zustand (läuft, gestoppt, Fehler) und Autostart:

- Preisanzeige;
- Wertmaschine(n);
- nginx (https-Zugang);
- darunter aufklappbar die lokalen Stand-PCs.

Die Knöpfe je Dienst:

- **Ausschalten** stoppt den Dienst und schaltet den automatischen Start ab.
  Das gilt auch nach einem Neustart des Rechners und nach einem Update.
- **Einschalten** startet ihn und schaltet den Autostart wieder ein.
- **Neu starten** gibt es nur bei laufenden Diensten.

Ein Stand-PC lässt sich so vorübergehend abschalten, ohne den Stand zu
löschen. Der Verwaltungsserver selbst ist nicht schaltbar.

Besonderheiten bei nginx:

- **Ausschalten** nimmt den https-Zugang weg: Ports 80/443 und die Pfade
  `/standNN/`, `/preisanzeige/` und `/wertmaschine/`. Tablets und
  Kiosk-Anzeigen, die darüber laufen, verlieren die Verbindung.
- Ist die Seite selbst über nginx geöffnet, verlangt das Ausschalten eine
  ausdrückliche Bestätigung. Die Verwaltung ist danach nur noch direkt über
  den Server-Port erreichbar (z. B. `http://<server>:8090/`).
- Solange nginx abgeschaltet ist, starten es weder `install.sh` beim Update
  noch der tägliche Zertifikats-Timer wieder. Die Markierung dafür ist
  `/etc/schiessstand/nginx-aus`.
- **Einschalten** auf einem Rechner ohne eingerichteten https-Zugang führt
  `nginx-einrichten.sh` aus. Ist nginx noch nicht installiert, braucht das
  Internet und dauert einige Minuten.

Technik: Die Aufträge laufen über denselben Hilfsdienst
`schiessstand-lanectl` wie das Anlegen von Ständen. Er nimmt nur einen
Auftrag gleichzeitig an und schaltet nur eine feste Liste von Diensten.
Aktionen: `enable`, `disable`, `restart`.

## Benutzerverwaltung

Nur für Admin. Je Rolle wird festgelegt:

- **Passwort** (optional, gemeinsam für alle, die die Rolle nutzen)
- Sonderrechte **Ergebnisse korrigieren** und **Preisschießen verwalten**
  (Preisschießen und Vereinsabend-Saisons anlegen, bearbeiten, löschen)
- sichtbare **Kacheln** der Startseite

Die Kacheln wirken auch serverseitig: Aktionen der Admin-Kacheln
(Einstellungen, Disziplinen, Anzeigen, Simulator) sind ohne die Kachel
gesperrt, siehe [Rechteprüfung im Server](10-kommunikation.md#rechteprüfung-im-server).

Die vier eingebauten Rollen lassen sich nicht löschen; weitere Rollen können
angelegt und wieder entfernt werden.

![Benutzerverwaltung](bilder/benutzerverwaltung.png)

## Protokoll

Die Kachel **Protokoll** zeigt, wer wann was geändert hat. Standardmäßig
nur für Admin; in der Benutzerverwaltung kann sie z. B. dem Revisor
freigegeben werden. Jeder Eintrag enthält Zeit, Aktion, eine Beschreibung
im Klartext, Schütze, Stand, Wettkampf bzw. Preisschießen, die **Rolle**
und die **IP-Adresse des Geräts** (siehe [IP-Adressschema](10-kommunikation.md#ip-adressschema)).

| Bereich | Protokollierte Aktionen |
|---|---|
| Schüsse | Annullieren, Trefferwert korrigieren, Korrektur zurücknehmen, Simulation übernehmen |
| Ergebnisse | manuelle Ergebniseingabe, Schießtag korrigieren, Vor-/Nachschuss, Scheibe umbuchen |
| Import | Ergebnisse aus dem Meyton-Import und die dabei gesetzten Schießtage |
| Wertmaschine | Ergebnisse, die die Wertmaschine überträgt |
| Anwesenheit | Vereinsabend-Anwesenheit erfasst, Anwesenheitstag gesetzt, Anwesenheit ausgetragen (die zugehörige Kassenbuchung steht unter Kasse) |
| Kasse | Einzahlung, Kauf, Rückgabe, Auszahlung (mit Betrag, Artikel, Teilnehmer) |
| Löschen | Wettkampf, Starter, Schütze, Preisschießen (alle Kassenbuchungen werden im Eintrag gesichert), Archiv „exportieren und löschen“, Löschen über Import/Export, Werkseinstellung, Backup wiederhergestellt, Protokoll bereinigt |
| Anmeldung & Verwaltung | Rollenwechsel, Art eines Preisschießens geändert |
| Durchgänge | Start und Ende jeder Scheibe (standardmäßig ausgeblendet) |

- **Vorher/Nachher:** Bei Schüssen und Ergebnissen steht im Eintrag, was
  sich geändert hat, z. B. „Schuss 2: 8,5 → 10,9 · Ergebnis 124 → 126
  Ringe (134,4 → 136,8)“. Gespeichert werden:
  - Annullieren: Wert des Schusses und Gesamtergebnis vorher/nachher
  - Trefferwert korrigieren bzw. Korrektur zurücknehmen: alter und neuer
    Wert, Gesamtergebnis vorher/nachher
  - Simulation übernehmen: jeder Schuss mit geändertem Wert (alt → neu),
    Gesamtergebnis vorher/nachher
  - manuelle Ergebnisse, Wertmaschine, Meyton-Import: eingegebene Werte und
    neues Gesamtergebnis, beim Überschreiben auch das bisherige Ergebnis
  - Schießtag, Vor-/Nachschuss, Scheibe umbuchen: alter und neuer Wert
- **Filter:** Zeitraum, Bereiche und Freitextsuche (Schütze, Preisschießen,
  Wettkampf, Rolle, IP). Ein Klick auf eine Zeile zeigt alle gespeicherten
  Details.
- **CSV-Export** mit den aktuellen Filtern (für Excel, Trennzeichen `;`).
- **Schutz:** Einträge können nicht geändert werden. Löschen ist erst nach
  365 Tagen möglich. Das erzwingt die Datenbank selbst (Trigger), auch das
  Löschen von Ergebnissen, „Werkseinstellung“ oder ein Backup-Restore
  entfernen keine Protokolleinträge. Beim Restore werden Einträge, die
  neuer als das Backup sind, automatisch wieder ergänzt.
- **Alte Einträge löschen** (nur Admin): Anzahl Tage wählen (mindestens
  365, z. B. 400), **Vorschau** zeigt, wie viele Einträge betroffen sind,
  **Löschen** legt vorher ein Datenbank-Backup an. Die Bereinigung wird
  selbst protokolliert.
- **Rolle „ohne Anmeldung“:** Aufruf von einem Gerät ohne Rollen-Sitzung
  (z. B. Tablet am Stand). Das Gerät ist über die IP-Adresse erkennbar.
  `standpc` steht für signierte Aufrufe eines Stand-PCs.

## Import/Export

Nur für Admin. Datensicherung und Datenpflege:

- **Datenbank-Backup:** komplette Sicherung als Datei auf dem Server
  erstellen, herunterladen, umbenennen, wiederherstellen und löschen (mit
  Rückfrage). Die Liste enthält auch die Export-Dateien und zeigt die neueste
  zuerst; nach dem Sichern oder Exportieren steht direkt ein Link zum
  Herunterladen in der Meldung. Die
  Wiederherstellung ersetzt den gesamten Datenbestand in einem Schritt –
  schlägt sie fehl, bleibt alles unverändert. Vorher wird der aktuelle Stand
  gesichert. Ältere Sicherungen (frühere Programmversion) werden danach
  automatisch auf den aktuellen Stand gebracht. Das [Protokoll](#protokoll)
  bleibt vollständig erhalten.
- **Selektiver Export/Import:** nur ausgewählte Bereiche (z. B. Stammdaten)
  übertragen. Ergebnisse lassen sich auf einen Zeitraum beschränken. Zu
  jedem Export legt der Server zusätzlich eine komplette Sicherung an (die
  Quelle des Exports); sie bleibt in der Liste und kann gelöscht werden.
  Importieren lässt sich aus einer Sicherung oder einer Export-Datei. Der
  Import ergänzt nur: schon vorhandene Mitglieder, Wettkämpfe, Disziplinen,
  Stände usw. bleiben unverändert (in der Zusammenfassung als „schon
  vorhanden, übersprungen“). Sind Ergebnisse des Zeitraums schon vorhanden,
  wird nichts importiert. **Preisschießen / Vereinsabende** überträgt alle
  Preisschießen und Vereinsabend-Saisons komplett: Teilnehmer (die Mitglieder
  kommen mit), Kasse und Guthaben, Scheiben, Sets, Wertungen, Gewinne und die
  Durchgänge der geschossenen Scheiben – ohne die momentanen
  Stand-Zuweisungen. Disziplinen, Klassen, Vereine und Stände müssen im Ziel
  vorhanden sein. Beim Import wird ein schon vorhandenes Preisschießen bzw.
  eine vorhandene Saison komplett übersprungen; hat das Ziel schon ein
  „aktuelles“ Preisschießen, verliert das importierte diese Kennzeichnung.
  Spiele und Fotos werden nicht übertragen – dafür die komplette Sicherung
  verwenden. Werden nur Ergebnisse (ohne Preisschießen) gelöscht und erneut
  importiert, sind Preisschießen-Scheiben danach nicht mehr mit ihrem
  Durchgang verknüpft. Bezüge von Ergebnissen
  auf Durchgänge außerhalb des Zeitraums (Fortsetzung, Stechen) entfallen im
  Export.
- **Meisterschaften** sind eine eigene Kategorie: alle Meisterschaften
  komplett mit Angaben, Disziplinen, Durchgängen, Starts, Mannschaften und
  Ergebnissen (ohne Zeitraum) sowie Urkunden-Vorlagen, Schriften und die
  Mannschaftsklassen-Zuordnung. Die
  Kategorien Wettkämpfe und Ergebnisse enthalten keine Meisterschaften. Beim
  Löschen bleiben die Urkunden-Vorlagen erhalten. Siehe
  [Meisterschaften](14-meisterschaften.md).
- **Daten löschen:** gezielt Bereiche leeren. Vorher wird automatisch ein
  Backup angelegt. Beim Löschen von **Ergebnissen** eines Zeitraums bleibt
  nichts Verwaistes zurück, Stammdaten und Disziplinen bleiben unberührt:
  - Spiele, zu denen eine der Scheiben gehört, werden ganz gelöscht.
  - Gekaufte Preisschießen- und Vereinsabend-Scheiben bleiben gekauft,
    gelten aber wieder als **nicht geschossen** (Ergebnis, Meyton-Zuordnung,
    Schießtag-Korrektur und Vor-/Nachschuss werden entfernt). Kauf und
    Kassenbuchung bleiben unverändert, die Auswertung wird neu berechnet.
  - Läuft im Zeitraum noch ein Durchgang oder ein Spiel, wird nichts
    gelöscht. Leere Durchgänge ohne Schüsse werden unabhängig vom Zeitraum
    mit entfernt, außer sie warten gerade an einem Stand.
  - **Preisschießen / Vereinsabende** löscht alle Preisschießen und
    Vereinsabend-Saisons mit Teilnehmern, Kasse, Scheiben, Wertungen,
    Stand-Zuweisungen und den Durchgängen ihrer Scheiben; die Mitglieder
    bleiben (außer Stammdaten ist mit gewählt).
  - Die Löschung erscheint mit allen Zahlen im [Protokoll](#protokoll).
- **Auf Werkszustand zurücksetzen:** Anlage in den Auslieferungszustand
  bringen. Sportklassen bleiben erhalten, von den Disziplinen die mit
  DSB-Regelnummer unter der angegebenen Schwelle. Fehlende Sportklassen und
  Standard-Disziplinen (1.10, 1.11, 2.10, 2.11) werden aus den
  Grunddaten wieder ergänzt.
- **Wiederherstellung von Datei:** eine heruntergeladene Sicherung wieder
  einspielen. Die Datei wird vorher vollständig geprüft; defekte oder
  abgeschnittene Dateien werden abgewiesen.

![Import/Export](bilder/import-export.png)

## Update

Die Kachel **Update** (nur Admin) zeigt die installierte Version und die
neueste Version auf GitHub. Gibt es eine neuere, stehen darunter die
Änderungen aller Versionen seit der installierten und die
Firmware-Anforderungen der neuen Version. Für jeden Stand wird die Firmware
der Messplatine abgefragt und bewertet: passt, älter als empfohlen (mit den
Funktionen, die dann fehlen) oder nicht mehr unterstützt.

**Update installieren** läuft in dieser Reihenfolge ab:

1. Datenbank sichern (erscheint unter Import/Export als
   `vor-update-<alt>-auf-<neu>-….dump`). Schlägt das fehl, wird nichts
   geändert.
2. Rückkehr-Punkt anlegen: bisherige Programme und Stand der
   Datenbank-Migrationen.
3. Die neue Version von GitHub laden und installieren (bauen, Datenbank
   aktualisieren, alle Dienste neu starten – einige Minuten, in dieser Zeit
   kann nicht geschossen werden). Der Fortschritt und das Protokoll stehen in
   der Kachel.

**Update aus ZIP-Datei:** Statt einer Version von GitHub lässt sich ein
Programm-Archiv einspielen, z. B. auf GitHub über **Code → Download ZIP** der
aktuelle Stand (`main`), auch wenn er noch nicht als Version getaggt ist, oder
ein Archiv für einen Rechner ohne Internet. **Hochladen und prüfen** kontrolliert
das Archiv (Aufbau des Repositorys, `release.json` mit Versionsnummer, keine
Pfade außerhalb) und zeigt Version, Commit (GitHub schreibt ihn in das
ZIP-Archiv) und die Änderungen laut `release.json`. Eine gleiche
Versionsnummer wie installiert ist erlaubt (ungetaggter neuerer Stand), eine
ältere nicht – dafür gibt es die Rückkehr-Punkte. **Aus ZIP installieren**
läuft wie oben ab (Datenbank-Sicherung, Rückkehr-Punkt, installieren). Danach
steht unter der installierten Version „aus ZIP, Commit …“, und der
Rückkehr-Punkt nennt den Commit. Der Update-Dienst muss dafür mindestens auf
dem Stand dieser Funktion sein; ein älterer Dienst wird erkannt und gemeldet.

**Zur vorherigen Version zurückkehren:** Je Update gibt es einen
Rückkehr-Punkt (die letzten 5). Hat das Update die Datenbank nicht verändert,
werden nur die Programme zurückgespielt – keine Daten gehen verloren. Hat es
die Datenbank verändert, wird zusätzlich die Sicherung von vor dem Update
zurückgespielt; alles, was seitdem erfasst wurde, ist danach nicht mehr in der
Datenbank. Die Kachel zeigt vorher, welcher Fall vorliegt, und der aktuelle
Stand wird vor der Rückkehr noch einmal gesichert.

**Firmware der Messplatinen (OTA):** Der Bereich zeigt den neuesten Stand
des Firmware-Repositorys (Branch `main`) mit Version und Commit. **Firmware
bauen** übersetzt ihn auf dem Server (PlatformIO; beim ersten Mal werden
mehrere GB Werkzeuge geladen). Je Platine und Mikrofon-Anordnung der
verbundenen Geräte entsteht ein eigenes Image. **Übertragen** spielt es über
den Stand-PC auf das Gerät eines freien Stands (WLAN unter einer Minute,
Adapter 2–3 Minuten); nach dem Neustart prüft der Stand-PC die Version und
bestätigt sie. Ohne Bestätigung startet das Gerät nach 3 Minuten wieder die
bisherige Firmware. Jede einmal gebaute Firmware bleibt mit Version und Commit
erhalten; je Stand lässt sich jede passende Version auswählen (Upgrade oder
Downgrade). Voraussetzung für OTA ist Firmware ab 4.24.0 auf dem Gerät;
sonst das Gerät einmalig per USB aktualisieren.

Unter **Gebaute Versionen** lädt **Herunterladen** ein Image als ZIP
(`fw-<Version>-<Commit>-b<Platine>-<Mikrofone>.zip` mit `.bin`, `.json` mit
Version, Commit, Platine, Mikrofon-Anordnung, Größe und SHA-256 sowie
`LIESMICH.txt`). **Image hochladen (ZIP)** übernimmt ein solches ZIP, z. B. auf
einem Server ohne Internet oder nach dem Löschen; geprüft werden Name,
Prüfsumme und die Versionskennung im Image, ein bereits vorhandenes Image wird
nicht doppelt angelegt. Ein selbst gebautes Image (`pio run`) lässt sich
ebenso hochladen: `firmware.bin` und eine `firmware.json` mit
`{"commit": "…", "board": "1.0", "mic_layout": "angled"}` in ein ZIP packen –
Version, Größe und Prüfsumme ermittelt der Server. **Löschen** entfernt ein
Image (nicht während es übertragen wird).

Voraussetzungen: Internetzugang des Server-Rechners (nicht für das Update
aus ZIP) und der Update-Dienst,
der einmalig mit dem Installationspaket (`sudo ./install.sh`) eingerichtet
wird. Ausgeführt wird das Update von
diesem Dienst (`schiessstand-update`), nicht vom Server selbst.

## Zertifikatsverwaltung

Nur für Admin und nur sinnvoll mit [https-Zugang](13-installation.md#https-zugang-nginx).
Die Kachel zeigt das CA-Zertifikat der Anlage und das https-Zertifikat des
Servers mit Laufzeit, den Adressen, für die es gilt, und dem
SHA-256-Fingerabdruck (zum Vergleich beim Installieren auf einem Gerät).

- **⬇ CA-Zertifikat herunterladen** – Datei `schiessstand-ca.crt` zum
  Installieren auf Bürorechnern, Tablets und Handys; darunter Anleitungen für
  Windows, Firefox, Android, iPhone/iPad und Linux/Kiosk. Ohne Anmeldung
  auch unter `http://<server>/ca.crt`.
- **↻ CA-Zertifikat erneuern** – stellt die CA mit demselben Schlüssel für
  weitere 10 Jahre aus. Geräte mit dem bisherigen CA-Zertifikat vertrauen bis
  zu dessen Ablauf weiter; danach braucht jedes Gerät das neue, also gleich
  herunterladen und verteilen. Das alte bleibt als `ca-alt-<Datum>.crt` liegen.
- **↻ Jetzt neu ausstellen** – neues https-Zertifikat des Servers (sonst
  automatisch 60 Tage vor Ablauf bzw. nach einer Adressänderung).

Läuft das CA-Zertifikat in weniger als 365 Tagen ab, zeigt die Startseite
einen Hinweis mit Link zur Kachel – nur wenn der https-Zugang eingerichtet
ist. Erneuern erledigt der Hilfsdienst `schiessstand-tlsctl` (root), weil
der Server den Schlüssel der CA nicht lesen darf.

## Archiv

Archivierte Wettkämpfe als JSON-Datei exportieren und dabei auf Wunsch aus
der Datenbank löschen (wie beim Löschen von Ergebnissen: Preisschießen-Scheiben
gelten wieder als nicht geschossen, Spiele werden gelöscht, laufende
Durchgänge verhindern das Löschen) (optional auch nicht mehr benötigte Schützen und
Vereine). Archivdateien lassen sich später wieder importieren.
Archivierte Meisterschaften kommen mit Angaben, Disziplinen, Durchgängen,
Mannschaften und den zugeordneten Urkunden-Vorlagen samt Schriften ins
Archiv; beim Löschen bleiben die Vorlagen in der Datenbank.

![Archiv-Verwaltung](bilder/archiv.png)

## Entwicklung

Nur für Admin; dient dem Testen.

- **Testschüsse über den Messrahmen:** einen oder mehrere Stände anhaken,
  Schüsse je Stand, Abstand (s) und Streuung um die Mitte (± mm) eingeben.
  Die Firmware jedes gewählten Messrahmens erzeugt gleichzeitig synthetische
  Schüsse (TESTSHOOT, ab Firmware 4.9.1), die den normalen Weg über Stand-PC,
  Server und Anzeige nehmen. Ohne Entwicklermodus werden sie als verworfen
  gespeichert. Die Tabelle zeigt je Stand Fortschritt, die letzten Werte und
  Fehler; ein Stand bricht nach 3 Fehlern in Folge ab, „Stoppen“ beendet alle.

Für Preisschießen gibt es außerdem:

- **Testdaten generieren:** neue Test-Mitglieder anlegen, anmelden, Sets und
  Scheiben kaufen und mit Zufallswerten beschießen.
- **Teilnehmer & Ergebnisse (bestehende Schützen):** vorhandene Mitglieder
  für einen bestimmten Schießtag anmelden und beschießen.
- **Testdaten löschen:** alle erzeugten Testdaten wieder entfernen.

![Entwicklung](bilder/entwicklung.png)
