# Ende-zu-Ende-Tests

Wiederholbare Tests gegen die **echte Installation** auf dem Server-Rechner:
Wettkämpfe, Schießzeit, Preis- und Vereinsschießen, Meisterschaften,
Anzeigen und Oberflächen. Jeder Ablauf geht den Weg wie im Betrieb:
anlegen → Schützen zuweisen → Stände belegen → Testschüsse am Stand-PC →
Ergebnislisten / PDF → Anzeigen.

> Die Tests schreiben Testdaten in die laufende Datenbank und belegen die
> Stände 4–7. **Vorher ein Backup anlegen** (Kachel Import/Export) und nur
> laufen lassen, wenn an diesen Ständen niemand schießt.

## Voraussetzungen

- Server (Port 8090), Stand-PC-Dienste der Stände 4–7 (Ports 9004–9007) und
  Preisanzeige (Port 8091) laufen auf diesem Rechner.
- **Entwicklermodus** der Stand-PCs ist an (Einstellungen → Stand-PC
  Entwicklermodus): `POST http://127.0.0.1:90NN/dev/shot` erzeugt einen
  Testschuss, der wie ein echter Treffer verarbeitet wird (Lage zufällig um
  den angegebenen Punkt).
- Python mit Playwright (`docs/.venv`), `psql` mit Zugriff auf die Datenbank
  (DSN aus `/etc/schiessstand/*.env`).
- Admin-Passwort `Admin` (sonst `E2E_ADMIN_PW` setzen).
- Eingabedateien in `~/input/`: `Gaumeisterschaft _2023.csv`,
  `Starterliste_Meyton_2026.txt`, `Urkunde-Gaumeisterschaft_leer.pdf`.
- Automatischer Etikettendruck muss aus sein (sonst druckt jeder Kauf).

## Ausführen

```bash
cd docs/tests/e2e
./run_all.sh                 # alle Szenarien nacheinander, Bericht ergebnis-<Datum>.md
../../.venv/bin/python t_wettkampf.py bericht.md w1 w3   # einzelne Szenarien
```

Nie zwei Skripte gleichzeitig laufen lassen – sie geben dieselben Stände
frei.

## Testdaten

Alles trägt das Präfix **E2E**: Verein „E2E Testverein“, Schützen
„E2E-Anna, Test“ … „E2E-Hans, Test“ (Passnummern 99000001–08, verschiedene
Jahrgänge und damit Klassen), Wettkämpfe „E2E …“, Preisschießen
„E2E Preisschießen“, Saison „E2E Vereinsabend-Saison“, Meisterschaften
„E2E Gaumeisterschaft …“, Disziplin „E2E LP-Mehrkampf“, Anzeigen „E2E …“.
Die Meisterschafts-Importe verwenden die echten Namen aus den
Eingabedateien (legen fehlende Schützen und Vereine an).

## Szenarien

### Wettkämpfe – `t_wettkampf.py`

| Nr | Ablauf | Prüfungen |
|---|---|---|
| W1 | Einzelwettkampf LG-40, 4 Starter, Stände 4–7 belegen (mit Wettkampf), 3 Probe, Wertung, 40 Schuss, ein 41. Schuss | 40 Wertungsschüsse am Stand-PC; Überzahl-Schuss zählt nicht; Ergebnisliste 4 × 40; Sessions den Startern zugeordnet; Einzelergebnis-PDF |
| W2 | Rundenwettkampf Mannschaft LP-40 (beste 2), Heim/Gast je 2 Schützen | Auswertung, RWK-PDF |
| W3 | Rundenwettkampf Paarung LG-40, Paarung 1 am Stand, Paarung 2 manuell gleichstand → Stechen auf Ständen 5/7 | Stechschuss mit 2 min Vorbereitung und 50 s; Schuss in der Vorbereitung verworfen; Stechen per Stechschuss entschieden; PDF |
| W4 | Gruppenwettkampf LG-40, 4 Starter | Gruppenauswertung |
| W5 | Wettkampf-Selbstbedienung LG-20 auf Stand 7 | Stand bietet die Starter an; Schütze wählt sich, schießt; danach nur noch Starter ohne Ergebnis |

### Schießzeit – `t_zeit.py`

Stellt **LG-20** auf 30 s Gesamtzeit und **LP-20** auf 30 s Probe + 30 s
Wertung und am Ende wieder zurück (Originalwerte werden ausgegeben).

| Nr | Stand | Einstellung | Erwartung |
|---|---|---|---|
| Z1 | 4 | hard, individuell, Gesamtzeit | Schüsse in der Zeit gültig, danach verworfen |
| Z2 | 5 | hard, zentral, getrennte Zeiten | vor „Zeit starten“ verworfen; Probe gültig; nach Probezeit verworfen; nach Wertungsfreigabe gültig; nach Wertungszeit verworfen |
| Z3 | 6 | hard, automatisch | nach Ablauf der Probezeit schaltet der Stand selbst in die Wertung |
| Z4 | 7 | soft | nach Ablauf wird weiter gewertet |

### Preis- und Vereinsschießen – `t_preis.py`

| Nr | Ablauf | Prüfungen |
|---|---|---|
| P1 | Preisschießen neu: Scheiben Meister LG-20, Teiler LG-1-W, Glücksscheibe Gestirn; Wertungen Meister + Teiler; 3 Teilnehmer, Guthaben 20 €, Kauf; Stand zuweisen, am Stand-PC Scheibe wählen, schießen; zweite und dritte Scheibe am selben Stand | nach fertiger Scheibe wieder Auswahl; 9 Scheiben beschossen; Wertungsergebnisse je 3 Teilnehmer; Listen-PDF; Kiosk-Anzeige |
| P2 | Vereinsabend: „Saison 2026-27“ klonen, 3 Teilnehmer, Einlage aus dem eigenen Angebot (Klasse), Anwesenheit, am Stand schießen | Tagesergebnisse, Tages- und Saisonwertung, Anwesenheit, Vereinsabend-PDF |
| P3 | Preisschießen-Selbstbedienung auf Stand 6 | Teilnehmer-Suche am Stand; Kauf am Stand belastet das Guthaben; nach fertiger Scheibe Auswahl; „Freigeben“ → nächster Teilnehmer; „Verlassen“ beendet die Selbstbedienung |

### Meisterschaften – `t_meister.py`

| Nr | Ablauf | Prüfungen |
|---|---|---|
| M1 | Gaumeisterschaft aus der CSV 2023: Import, größten lokalen Durchgang auf Stände 4–7 umplanen, belegen, erst halbe, dann volle Ergebnisse, manuelles AK-Ergebnis (neuer Schütze), Urkunden-Vorlage mit PDF-Hintergrund | 204 Starts / 25 Durchgänge / 20 Mannschaften; Belegen 4 Stände, Rest „kein Stand“; Anzeige mit Hochrechnung; Platzierung; AK am Ende ohne Platz; Einzel-/Mannschafts-PDF, XML; Urkunden mit/ohne Hintergrund; Anzeige-Seite |
| M2 | LP-Mehrkampf aus der Meyton-Starterliste 2026: Disziplin „E2E LP-Mehrkampf“ (Präzision 150 s, Schnellfeuer 7/3 s), Import (Mix/Standard ersatzweise LG-40/LP-40), Zeitmodus hard, ein 2.17-Start auf Stand 4 | Zuordnung 2.17; Mannschaftsgröße 2; Schuss ohne Serienstart verworfen; nach 20 Schuss Teil 2 auf Scheibe 8; verpasste Feuerfenster = Fehlschuss 0; Teile am Schuss, Serien 1–8; Ergebnisliste 40 Schuss / 8 Serien; PDF |

M2 dauert durch die echten Schnellfeuer-Takte rund 6 Minuten.

### Anzeigen und Oberflächen – `t_ui.py`

| Nr | Ablauf | Prüfungen |
|---|---|---|
| A1 | Anzeigen anlegen/aktualisieren: Standanzeige 4–7, Rundenwettkampf Liste und Scheiben, RWK-Dynamisch, Preisschießen-Kiosk, Meisterschaft; je 6 s im Browser (1920×1080) | keine JavaScript-Fehler, keine Serverfehler, kein „nicht verfügbar"; Bildschirmfotos nach `E2E_OUT` |
| A2 | Server-Seiten als Admin: Start, Standsteuerung, Auswertung, Ergebnisse, Ergebnisansicht, Preisschießen, Disziplinen, Anzeigen, Archiv, Import/Export, Protokoll, Meisterschaften (alle Reiter, Vorlagen) | keine JavaScript-Fehler, keine HTTP-500 |

## Nicht automatisiert

- Meyton-Import aus der SSMDB2 (Server 192.168.10.200 war beim Testlauf nicht
  erreichbar) – manuell über den Reiter „Meyton-Import“ der Saison.
- Wertmaschine, Etikettendruck, E-Mail/Druck der Ergebnisausgabe (würden
  echte Geräte ansprechen).
- Archiv „exportieren und löschen“ und Löschen nach Kategorie (zerstören
  Daten) – geprüft auf Datenbank-Kopien bei der Entwicklung.
