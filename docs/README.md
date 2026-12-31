# Elektronischer Schießstand – Funktionsübersicht

Diese Dokumentation gibt einen Überblick über alle Funktionen der Anlage: die
Verwaltungsoberfläche des Servers, die Anzeige am Stand, die Zusatzprogramme
und die Apps.

| Kapitel | Inhalt |
|---|---|
| [1. Systemüberblick](01-ueberblick.md) | Aufbau der Anlage, Startseite, Namenssuche, Rollen |
| [2. Standbetrieb](02-standbetrieb.md) | Standsteuerung mit gemeinsamen Standaktionen, Anzeige am Stand, Schießzeit, Ergebnis mitnehmen, Standaktion |
| [3. Stammdaten und Disziplinen](03-stammdaten.md) | Gaue, Vereine, Mitglieder, Mannschaften, Sportklassen, Disziplinen, Glücksscheiben |
| [4. Preis- & Vereinsschießen](04-preisschiessen.md) | Anmeldung, Kasse, Teilnehmer, Stände, Auswertung mit Wertungen und Punkte-Saison, Gewinne, Verwaltung |
| [5. Vereinsabend](05-vereinsabend.md) | Reiter Vereinsabend: Tagesergebnisse, Tages- und Saisonwertung mit Einzelergebnissen, Anwesenheit, Meyton-Import |
| [6. Ergebnisse, Wettkämpfe und Anzeigen](06-ergebnisse.md) | Ergebnisliste, Trefferbild, PDF, Wettkämpfe (Rundenwettkampf, Paarungen, Stechschüsse, Schießzeit, Trainingswettkampf mit virtuellen Gegnern), Auswertung, Anzeigebildschirme |
| [7. Technik und Kalibrierung](07-technik.md) | Simulator, Zonen- und Foto-Kalibrierung, Bandkontrolle, Gerätekonfiguration, Adapter-Anbindung, Wertmaschine |
| [8. Systemverwaltung](08-verwaltung.md) | Einstellungen, Benutzerverwaltung, Import/Export, Update und Firmware, Zertifikatsverwaltung, Archiv, Entwicklung |
| [9. Apps](09-apps.md) | Standanzeige-App (Android) mit eingebautem Stand-PC, App „My Shootings“ |
| [10. Kommunikation der Komponenten](10-kommunikation.md) | Ports, Datenbankzugriffe, Kommunikation eines Stands (ESP32, Stand-PC, Server), Auslösen von Aktionen, Datenflüsse, Absicherung; Diagramm auch als draw.io-Datei |
| [11. Online-Anzeige im Internet](11-online.md) | Preisschießen und Rundenwettkämpfe mehrerer Vereine im Internet: Einrichtung, übertragene Daten, Verwaltung, Sicherheit |
| [12. Spiele](12-spiele.md) | Spiele für bis zu 8 Schützen, der Schuss ersetzt den Würfel: Schlammrennen, Pferderennen, Fuchsjagd, Ringkampf, Tauziehen, Turmbau, Spielscheibe; Anzeige am Stand und auf dem Bildschirm |
| [13. Installation](13-installation.md) | Voraussetzungen und Pakete, install.sh, Dienste und Ports nach der Installation, https-Zugang (nginx), Firmware aufspielen, Messplatine per USB einrichten, Stände über WLAN, Serial-to-Ethernet-Adapter oder USB |
| [14. Meisterschaften](14-meisterschaften.md) | Vereins- bis Bundesmeisterschaften: Import aus dem Planungsprogramm, Durchgänge und Stände planen und ändern, Stände belegen, Mannschaften, Ergebnislisten mit Gleichstandsregel als PDF und XML, Einzel- und Mannschaftsurkunden mit Vorlagen

## Hinweise

- **Personendaten:** Alle Namen, Geburtsdaten, Passnummern und
  Kontaktdaten in den Screenshots sind erfunden. Die Bilder wurden aus dem
  Entwicklungssystem erzeugt; personenbezogene Daten werden dabei
  automatisch durch Pseudonyme ersetzt.

## PDF erzeugen

```bash
docs/build-pdf.sh            # eine Gesamt-PDF:  docs/pdf/Schiessstand-Funktionsuebersicht.pdf
docs/build-pdf.sh --einzeln  # zusätzlich je Kapitel eine PDF
```

Beim ersten Aufruf richtet das Skript eine eigene Python-Umgebung mit einem
Browser zum Drucken ein (`docs/.venv`, ca. 300 MB, Internet nötig). Die
erzeugten PDFs liegen in `docs/pdf/` und werden nicht im Git-Repo
gespeichert.

## Screenshots erneuern

```bash
docs/tools/make-images.sh
```

Erzeugt alle Bilder in `docs/bilder/` neu. Voraussetzung: Server, Stand-PC
Stand 4 und Preisanzeige laufen auf diesem Rechner, Flutter ist installiert
(für die App-Bilder). Einzelne Bereiche lassen sich mit
`docs/.venv/bin/python docs/tools/screenshots.py standpc` usw. erneuern.
