# 8. Systemverwaltung

## Einstellungen

Zentrale Einstellungen für die gesamte Anlage:

| Bereich | Inhalt |
|---|---|
| **Anzeige** | Einträge pro Seite in langen Listen |
| **Schießstände** | welche Standnummern in der Standsteuerung erscheinen |
| **StandPC-Verbindungen** | Adresse jedes Stand-PC (meldet sich normalerweise automatisch an) |
| **Online-Veröffentlichung (Internet)** | Adresse und API-Schlüssel des Online-Servers, Liste der übertragenen Preisschießen und Rundenwettkämpfe, siehe [Online-Anzeige](11-online.md) |
| **Wettkampf-Vorgaben (Schießzeit)** | Vorbelegung neuer Wettkämpfe: Zeithandling (Uhrzeit/Soft/Hard) und Umschalten Probe → Wertung (Individuell/Zentral/Automatisch), siehe [Schießzeit](06-ergebnisse.md#schießzeit-und-umschalten-probe--wertung) |
| **Entwicklermodus** | Schüsse per Mausklick auf die Scheibe auslösen (nur für Tests). Der Schuss landet zufällig bis zu 3 Ringe neben dem Klickpunkt, damit sich so keine guten Ergebnisse erzeugen lassen |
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

## Benutzerverwaltung

Nur für Admin. Je Rolle wird festgelegt:

- **Passwort** (optional, gemeinsam für alle, die die Rolle nutzen)
- Sonderrechte **Ergebnisse korrigieren** und **Preisschießen verwalten**
  (Preisschießen und Vereinsabend-Saisons anlegen, bearbeiten, löschen)
- sichtbare **Kacheln** der Startseite

Die vier eingebauten Rollen lassen sich nicht löschen; weitere Rollen können
angelegt und wieder entfernt werden.

![Benutzerverwaltung](bilder/benutzerverwaltung.png)

## Import/Export

Nur für Admin. Datensicherung und Datenpflege:

- **Datenbank-Backup:** komplette Sicherung als Datei auf dem Server
  erstellen, herunterladen, umbenennen und wiederherstellen.
- **Selektiver Export/Import:** nur ausgewählte Bereiche (z. B. Stammdaten)
  übertragen.
- **Daten löschen:** gezielt Bereiche leeren.
- **Auf Werkszustand zurücksetzen:** Anlage in den Auslieferungszustand
  bringen.
- **Wiederherstellung von Datei:** eine heruntergeladene Sicherung wieder
  einspielen.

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

Voraussetzungen: Internetzugang des Server-Rechners und der Update-Dienst,
der einmalig mit dem Installationspaket (`sudo ./install.sh`) eingerichtet
wird. Ausgeführt wird das Update von
diesem Dienst (`schiessstand-update`), nicht vom Server selbst.

## Archiv

Archivierte Wettkämpfe als JSON-Datei exportieren und dabei auf Wunsch aus
der Datenbank löschen (optional auch nicht mehr benötigte Schützen und
Vereine). Archivdateien lassen sich später wieder importieren.

![Archiv-Verwaltung](bilder/archiv.png)

## Entwicklung

Nur für Admin; dient dem Testen. Erzeugt Testdaten für Preisschießen:

- **Testdaten generieren:** neue Test-Mitglieder anlegen, anmelden, Sets und
  Scheiben kaufen und mit Zufallswerten beschießen.
- **Teilnehmer & Ergebnisse (bestehende Schützen):** vorhandene Mitglieder
  für einen bestimmten Schießtag anmelden und beschießen.
- **Testdaten löschen:** alle erzeugten Testdaten wieder entfernen.

![Entwicklung](bilder/entwicklung.png)
