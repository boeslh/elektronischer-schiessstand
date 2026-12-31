# 1. Systemüberblick

## Aufbau der Anlage

Die Anlage erfasst Treffer auf Luftgewehr- und Luftpistolenscheiben (10 m)
elektronisch und verwaltet alles rund um den Schießbetrieb: Mitglieder,
Disziplinen, Preis- & Vereinsschießen (Preisschießen und Vereinsabende), Wettkämpfe und Ergebnisse.

```
 Je Stand                              Zentral
┌───────────────────────────┐  HTTP   ┌──────────────────────────────┐
│ Kugelfang mit Mikrofonen  │ ◄─────► │ Server (:8090)               │ ◄── Browser
│   │ (USB oder TCP)        │         │  Verwaltung, PDF, Mail, Druck│     (Büro, Kasse,
│   ▼                       │         └──────────────┬───────────────┘      Aufsicht)
│ ESP32-Messplatine         │                        │ SQL
│   │                       │  SQL    ┌──────────────▼───────────────┐
│   ▼                       │ ──────► │ Datenbank (PostgreSQL)       │
│ Stand-PC (:900x)          │ (nur    └──────────────▲───────────────┘
│   ▲                       │ Schüsse)               │ SQL (nur lesen)
│   │ HTTP + SSE            │         ┌──────────────┴───────────────┐
│ Schützenanzeige           │         │ Preisanzeige (:8091)         │ ◄── Anzeige-
│ (Browser oder App)        │         └──────────────────────────────┘     Bildschirme
└───────────────────────────┘         Wertmaschine (:8092) ◄─HTTP─► Server; RS-232 zur Disag
```

| Baustein | Aufgabe |
|---|---|
| **Messplatine (ESP32)** | misst die Laufzeiten des Schalls an den Mikrofonen und berechnet daraus die Trefferlage |
| **Stand-PC** | berechnet aus der Trefferlage Ring, Zehntel und Teiler, zählt Probe- und Wertungsschüsse, speichert die Schüsse und zeigt dem Schützen Scheibe und Ergebnisse |
| **Server** | zentrale Verwaltung im Browser: Stände belegen, Stammdaten, Preis- & Vereinsschießen, Wettkämpfe, Ergebnisse, Einstellungen |
| **Datenbank** | PostgreSQL; gemeinsamer Datenbestand von Server, Stand-PCs (Schüsse) und Preisanzeige |
| **Preisanzeige** | eigener Dienst für die Bildschirme: Live-Anzeigen der Stände und Wettkämpfe sowie Ergebnislisten |
| **Wertmaschine** | bindet eine Disag-Auswertemaschine für Papierscheiben an |
| **Apps** | Standanzeige als Android-App, Ergebnisübernahme in die App „My Shootings“ |

Wie die Bausteine im Einzelnen miteinander kommunizieren, beschreibt
[Kapitel 10](10-kommunikation.md).

## Startseite

Nach dem Aufruf des Servers im Browser erscheint die Startseite mit allen
Modulen als Kacheln. Welche Kacheln sichtbar und nutzbar sind, hängt von der
gewählten **Rolle** ab (siehe unten).

![Startseite mit allen Modulen](bilder/start.png)

*Startseite in der Rolle „Admin“. Im unteren Bereich „System“ liegen die
Verwaltungsfunktionen.*

Rechts in der Kopfzeile stehen Schnellzugriffe auf die installierten Dienste;
sie öffnen sich in einem neuen Tab:

- **🎯 Stände** – Auswahlliste aller Standanzeigen (Stand-PC). Der Punkt ist
  grün, wenn sich der Stand-PC beim Server meldet; „belegt“ heißt, dass auf dem
  Stand ein Durchgang läuft. Die Zahl im Knopf zeigt, wie viele Stand-PCs
  verbunden sind. Unten in der Liste geht es zur Standsteuerung.
- **📺 Anzeigen** – Auswahlliste aller Anzeige-Slots aus der Kachel
  „Anzeigen“ (Nummer, Name, Typ); öffnet `/anzeige/<id>` des
  Preisanzeige-Dienstes. Unten geht es zur Verwaltung der Anzeigen. Bei
  Slots vom Typ „Preisschießen (Kiosk)“ steht dabei, welcher Kiosk (1 oder 2)
  welches Preisschießens darauf liegt – auch, wenn „aktuell“ gewählt, aber
  keins markiert ist oder das Preisschießen gelöscht wurde.
- **🏆 Preisanzeige** und **🖨 Wertmaschine** (bei mehreren Wertmaschinen je
  ein Knopf) – nur, wenn der Dienst auf dem Server installiert ist; blass,
  wenn er gerade nicht antwortet.

Über den https-Zugang führen die Links auf die Pfade `/standNN/`,
`/preisanzeige/` und `/wertmaschine/`, sonst direkt auf die Ports.

## Namenssuche

Alle Felder, in denen nach Schützen oder Teilnehmern gesucht wird, verhalten
sich gleich: angezeigt werden nur Namen, die mit dem eingegebenen Text
**beginnen**.

- „Mü“ findet Nachnamen oder Vornamen, die mit „Mü“ beginnen.
- „Müller, Ha“ findet Nachname „Müller…“ mit Vorname „Ha…“ – wie die Anzeige
  „Nachname, Vorname“.
- „, Hans“ sucht nur nach dem Vornamen.
- Wo es passt, wird auch nach Passnummer oder Teilnehmernummer gesucht.

**Nur priorisierte Vereine:** Bei der Anmeldung zum Preis- und
Vereinsschießen, bei den Spielen und beim Belegen eines Standes in der
Standsteuerung lässt sich die Suche mit dem Häkchen **nur priorisierte
Vereine** auf Mitglieder der Vereine einschränken, die in den Stammdaten
eine **Suchpriorität** haben (z. B. der eigene Verein). Bei Spielen und bei
Preisschießen der Art „Vereinsabend-Saison“ ist das Häkchen
voreingestellt, sonst nicht. Ist kein Verein priorisiert, findet die Suche
wie gewohnt alle Mitglieder.

## Rollen und Rechte

Die Anlage arbeitet mit **Rollen** statt persönlichen Benutzerkonten. Unten
rechts auf jeder Seite steht die aktuelle Rolle; ein Klick darauf wechselt
sie. Eine Rolle kann durch ein gemeinsames Passwort geschützt sein. Das
Passwort gilt für die Browsersitzung und muss nach dem Schließen des Browsers
oder nach einer Stunde ohne Nutzung erneut eingegeben werden.

Fest eingebaut sind:

| Rolle | gedacht für |
|---|---|
| **Admin** | Vereinsverantwortliche: alle Kacheln, alle Rechte |
| **Entwickler** | Technik: Kalibrierung, Simulator, Diagnose |
| **Anwender** | Schießleitung/Aufsicht im täglichen Betrieb |
| **Revisor** | Prüfung, inkl. Ergebniskorrekturen |

Weitere Rollen lassen sich in der [Benutzerverwaltung](08-verwaltung.md#benutzerverwaltung)
anlegen. Dort wird je Rolle festgelegt, welche Kacheln sie sieht und ob sie
Ergebnisse korrigieren oder Preisschießen bearbeiten darf.
