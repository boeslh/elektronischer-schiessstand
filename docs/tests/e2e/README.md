# Ende-zu-Ende-Tests

Wiederholbare Tests gegen die **echte Installation** auf dem Server-Rechner:
Wettkämpfe, Schießzeit, Preis- und Vereinsschießen, Meisterschaften,
Anzeigen und Oberflächen, mehrere Veranstaltungen gleichzeitig, Robustheit
(Neustarts, Datenbankausfall) und weitere Kombinationen; Archiv und
Import/Export auf einer Datenbank-Kopie. Jeder Ablauf geht den Weg wie im Betrieb:
anlegen → Schützen zuweisen → Stände belegen → Testschüsse am Stand-PC →
Ergebnislisten / PDF → Anzeigen.

> Die Tests schreiben Testdaten in die laufende Datenbank und belegen die
> Stände 4–19. `t_robust.py` startet Stand-PC-Dienste und den Server neu und
> hält die Datenbank 20 s an. **Vorher ein Backup anlegen** (Kachel
> Import/Export) und nur laufen lassen, wenn die Anlage nicht im Betrieb ist.

## Voraussetzungen

- Server (Port 8090), Stand-PC-Dienste der Stände 4–19 (Ports 9004–9019) und
  Preisanzeige (Port 8091) laufen auf diesem Rechner. Die Stände 8–19 wurden
  am 25.12.2026 über Einstellungen → Schießstände → Stand hinzufügen (mit
  lokalem Dienst) angelegt; `t_wettkampf`, `t_zeit`, `t_preis`, `t_meister`
  und `t_ui` brauchen nur 4–7.
- Für `t_robust.py`: `sudo` ohne Passwort für `systemctl` (Dienste neu
  starten, `postgresql@15-main` anhalten).
- **Entwicklermodus** der Stand-PCs ist an (Einstellungen → Stand-PC
  Entwicklermodus): `POST http://127.0.0.1:90NN/dev/shot` erzeugt einen
  Testschuss, der wie ein echter Treffer verarbeitet wird (Lage zufällig um
  den angegebenen Punkt).
  `POST /dev/testshoot` löst `TESTSHOOT` an der Messplatine aus (siehe
  `t_testshoot.py`).
- Python mit Playwright (`docs/.venv`), `psql` mit Zugriff auf die Datenbank
  (DSN aus `/etc/schiessstand/*.env`).
- Admin-Passwort `Admin` (sonst `E2E_ADMIN_PW` setzen).
- Eingabedateien in `~/input/`: `Gaumeisterschaft _2023.csv`,
  `Starterliste_Meyton_2026.txt`, `Urkunde-Gaumeisterschaft_leer.pdf`.
- Automatischer Etikettendruck muss aus sein (sonst druckt jeder Kauf).

## Ausführen

```bash
cd docs/tests/e2e
./run_all.sh                 # alle Szenarien nacheinander, Bericht ergebnis-<Datum>.md (OUT=… ändert den Namen)
../../.venv/bin/python t_wettkampf.py bericht.md w1 w3   # einzelne Szenarien
./archiv_kopie.sh bericht.md # nur Archiv/Import-Export (legt DB-Kopie + Testserver an und räumt auf)
E2E_ZUGANG=https ./run_all.sh   # alle Szenarien über den https-Zugang (nginx)
```

**Zugang:** Standardmäßig sprechen die Tests die Dienste direkt an (Ports
8090, 90NN, 8091). Mit `E2E_ZUGANG=https` laufen alle Aufrufe über nginx
([https-Zugang](../../13-installation.md#https-zugang-nginx)): Server
`https://127.0.0.1/`, Stand N `https://127.0.0.1/standNN`, Preisanzeige
`https://127.0.0.1/preisanzeige`. Das Zertifikat wird dabei gegen die CA der
Anlage (`/etc/schiessstand/tls/ca.crt`, sonst `E2E_CA`) geprüft, die
Berichtsüberschriften tragen den Zusatz „über https/nginx“. Archiv und
Import/Export laufen immer auf dem Testserver der DB-Kopie (Port 8099).

Nie zwei Skripte gleichzeitig laufen lassen – sie geben dieselben Stände
frei. Parallelbetrieb testet `t_parallel.py` selbst (höchstens drei
Veranstaltungen gleichzeitig).

## Testdaten

Alles trägt das Präfix **E2E**: Verein „E2E Testverein“, Schützen
„E2E-Anna, Test“ … „E2E-Theresa, Test“ (20 Schützen, Passnummern
99000001–20, verschiedene Jahrgänge und damit Klassen), Wettkämpfe „E2E …“, Preisschießen
„E2E Preisschießen“, Saison „E2E Vereinsabend-Saison“, Meisterschaften
„E2E Gaumeisterschaft …“, „E2E C2 Gleichstand …“, Disziplinen
„E2E LP-Mehrkampf“ und „E2E Glück 101“ … „E2E Glück 402“ (eine je
Glücksscheibe, nach dem Test inaktiv), Anzeigen „E2E …“.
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

### Mehrere Veranstaltungen gleichzeitig – `t_parallel.py`

Höchstens drei Veranstaltungen laufen parallel. Geprüft wird jeweils: jede
Session gehört zur richtigen Veranstaltung und zum richtigen Schützen, alle
Schüsse kommen an (keine doppelten Schussnummern), Listen und Wertungen
enthalten genau die eigenen Teilnehmer.

| Nr | Ablauf | Prüfungen |
|---|---|---|
| K1 | Einzel LG-40 (8–11) + RWK Mannschaft LP-40 (12–15) + Preisschießen (16–18, je Meister-Scheibe und Teiler) gleichzeitig | Sessions/Schusszahlen je Stand, keine fremden Stände; Ergebnisliste nur eigene Starter; RWK-Auswertung; 6 PS-Scheiben, jede vom eigenen Teilnehmer; Wertung |
| K2 | Meisterschafts-Durchgang (4–7, Meisterschaft aus M1) + Vereinsabend (8–10) + Wettkampf-Selbstbedienung (15–16, 4 Starter in zwei Runden) | Meisterschafts-Starts vollständig; Tagesergebnisse; 4 Selbstbedienungs-Ergebnisse, jede Session mit Starter |
| K3 | Zwei Preisschießen (PS-A zugewiesen 17–18, PS-B Selbstbedienung 19) + Gruppenwettkampf (11–14) | Suche und Angebot am Stand nur aus dem eigenen Preisschießen; Käufe/Wertungen getrennt; Gruppenauswertung |
| K4 | Last: Einzel LG-40, 16 Starter auf 4–19, 20 Schuss/s je Stand | 16 × 40 Wertungsschüsse, keine Doppel; Standanzeige mit 16 Ständen |

### Robustheit – `t_robust.py`

| Nr | Ablauf | Prüfungen |
|---|---|---|
| R1 | Stand-PC-Neustart in der Wertung (Stand 8) | Schütze, Modus und Zähler danach gleich; 40 Schuss, keine Doppel |
| R2 | Stand-PC hart beendet (SIGKILL) direkt nach 10 schnellen Schüssen (9) | alle 10 gespeichert, danach weiter bis 40 |
| R3 | Server-Neustart, während drei Stände schießen (10–12) | je 40 Schuss |
| R4 | Datenbank 20 s angehalten, während drei Stände schießen (13–15) | Stand-PCs zählen weiter; danach alle 40 Schuss nachgeschrieben; Server und Preisanzeige wieder bedienbar |
| R5 | Stand-PC-Neustart mitten in einer Preisschießen-Scheibe (16) | Scheibe läuft weiter, nach 20 Schuss fertig und wieder Auswahl |
| R6 | Stand-PC-Neustart im Mehrkampf (17, Zeitmodus hard): in laufender, vom Schützen gestarteter Präzisionsserie und zwischen den Teilen | Serie läuft mit Startzeit und 3 von 5 Schuss weiter; danach Teil 2 auf Scheibe 8; Schnellfeuerserie gültig; Teil 1 mit 20 Wertungsschüssen |
| R7 | Stand-PC-Neustart in der Stechen-Vorbereitung (18/19) | Vorbereitungszeit bleibt; Stechen entschieden |
| R8 | Server angehalten, Stand-PC startet ohne Server neu, es wird weitergeschossen (4; Entwicklermodus dafür kurz in `config-lane04.json`) | Stand-PC setzt den Durchgang fort; nach Server-Rückkehr dieselbe Sitzung; 40 Schuss, keine Doppel |
| R9 | Weckruf-Verbindung (Push): alle Stände verbunden; Belegen an Stand 4; Server-Neustart; Datenbank-Neustart | alle 4–19 `push: true`; Belegen kommt in < 500 ms an (gemessen ca. 30 ms), auch nach beiden Neustarts |

### Kombinationen – `t_kombi.py`

| Nr | Ablauf | Prüfungen |
|---|---|---|
| C1 | Mehrkampf als RWK Mannschaft 2 gegen 2 (4–7), Zeitmodus hard, jede Serie zentral über die Standsteuerung (`/api/lanes/{n}/series-start`) | je Teil 20 Wertungstreffer, nichts verworfen/verpasst; Auswertung 4 × 40; PDF |
| C2 | Kleine Meisterschaft, Ergebnisse schussweise manuell: Gleichstände über letzte Serie, vorletzte Serie, Zehner; AK-Mitarbeiter, AK; zwei ringgleiche Mannschaften | Reihenfolge G D E F A C B, AK ohne Platz am Ende; Mannschaft über letzte Serie; AK nicht in Mannschaft; PDF/XML |
| C3 | Paarungswettkampf, zwei Stechen gleichzeitig (4/6 und 5/7), Paarung 1 im ersten Stechen wieder gleich → zweites Stechen | Standsteuerung meldet beide (von hinten nach vorne); Entscheidungen; PDF mit Stechen |
| C4 | RWK Mannschaft in Zehntel (LGA-30, 3 gegen 3, beste 2, Stände 8–13) | Zehntelsummen = Summe der Schüsse; PDF |
| C5 | Preisschießen mit allen Glücksscheiben des Katalogs (40 Scheiben, je 5 Schuss, Stände 14–16) und Kauf ohne Guthaben | jede Scheibe mit 5 gewerteten Schuss, Glückswerte; Kauf ohne Guthaben wird abgelehnt |
| C6 | Meisterschaft (aus M1): zwei Durchgänge nacheinander auf 4–7, laufenden Start umplanen | beide Durchgänge vollständig; Umplanen lässt den laufenden Stand weiterlaufen |

C1 dauert durch die Schnellfeuer-Takte rund 7 Minuten, C3 durch die
Stechen-Vorbereitung rund 5 Minuten.

### Messrahmen-Nachbau: Testschüsse und Papiervorschub – `t_testshoot.py`

Ein nachgebauter Messrahmen meldet sich wie die Firmware per TCP am
Stand-PC von Stand 4 an. Er verwendet den Schlüssel aus
`standpc/config-lane04.json` und beantwortet `TESTSHOOT` wie Firmware 4.27.
Der Entwicklermodus wird dabei kurz aus- und danach wieder auf den alten
Wert geschaltet.

| Nr | Ablauf | Prüfungen |
|---|---|---|
| T1 | Entwicklermodus an, drei `POST /dev/testshoot`, ein Klick-Schuss | Antwort mit Lage und ausgewertetem Schuss (Lage = Vorgabe der Platine); alle vier gültig und in `shots.synthetic` markiert |
| T2 | Entwicklermodus aus, `/dev/testshoot`; Platine meldet trotzdem einen Testschuss | 403; Schuss als verworfen gespeichert („zählt nur im Entwicklermodus“) |
| T3 | Platine meldet einen echten Schuss | gültig, `synthetic` = false |
| T4 | Platine antwortet `debounce active` | HTTP 409 mit der Meldung der Platine |
| V5 | Wartungsbelegung ohne Option, Umschalten aus/ein | `PAPERAUTO` bleibt unberührt |
| V1 | Wartungsbelegung mit „Papiervorschub abschalten“ | erst `ACTION TARGETCHANGE` (frisches Papier), dann `SET PAPERAUTO=0`; Standsteuerung zeigt `paper_feed_off`; `RAWLOG` wie bisher an |
| V2 | drei Schüsse, dann in der Standsteuerung ein- und wieder ausschalten | Schüsse ändern nichts; Umschalten kommt jeweils am Rahmen an |
| V3 | Stand freigeben | `PAPERAUTO=1` und `RAWLOG=0` wieder gesetzt |
| V4 | Umschalten ohne Admin-Anmeldung bzw. ohne Wartungsbelegung | 403 bzw. 409 |

### https-Zugang über nginx – `t_https.py`

Läuft immer über nginx (unabhängig von `E2E_ZUGANG`) auf den Ständen
17–19; ohne eingerichteten https-Zugang wird es übersprungen. Setzt die
Testdaten aus `t_preis.py`/`t_ui.py` voraus (E2E-Preisschießen, E2E-Anzeigen).

| Nr | Ablauf | Prüfungen |
|---|---|---|
| H1 | Alle Pfade über https und http, Zertifikat, Umleitungen | Server, `/standNN/`, `/preisanzeige/`, `/wertmaschine/` antworten (CA geprüft); ohne Anlagen-CA abgelehnt; Zertifikat gilt für Rechnername, `localhost`, alle IPv4-Adressen, ist von der CA signiert und noch > 60 Tage gültig; `/stand18` → `/stand18/`, `/stand9/` → `/stand09/`; `/ca.crt` als Download; Ports 10001 ff./8443/8444 geschlossen |
| H2 | Schütze per Server-API über https zuweisen, Probe/Wertung und 10 Testschüsse über `https://…/stand18/` | Zuweisung am Stand sichtbar; 10 Wertungsschüsse in der Datenbank, keine doppelt; Stand-PC-Status stimmt |
| H3 | Ereignisstrom `/stand18/events` über nginx lesen, einen Schuss abgeben | Schuss kommt sofort an (< 2 s, keine Pufferung); Keepalive-Ping nach 15 s |
| H4 | Stand-PC-Anzeige im Browser unter `/stand18/`, Admin-Anmeldung, Dienst neu starten | „live“, Schüsse erscheinen; keine Anfrage außerhalb `/stand18/`; Anmeldung gilt nur für Stand 18 (Stand 19: 401, Cookie-Pfad `/stand18/admin`); Abmelden; nach Neustart des Stand-PC-Dienstes wieder live; keine JavaScript-/HTTP-Fehler |
| H5 | Preisanzeige unter `/preisanzeige/` | alle Links mit Präfix; Unterseite und „Alle Preisschießen“ bleiben unter dem Präfix; alle E2E-Anzeigen ohne Fehler; gefälschter `X-Forwarded-Prefix` von außen wird ignoriert |
| H6 | Server über `https://<LAN-Adresse>/` | Admin-Anmeldung, Protokoll zeigt die Adresse des Geräts; gefälschter `X-Real-IP` direkt an Port 8090 wird ignoriert; Zertifikatsverwaltung (Status, keine Ablaufwarnung, Kachel); neun Server-Seiten ohne Fehler |
| H7 | Wertmaschine unter `/wertmaschine/` | Status-JSON; Seite ohne Fehler |

### Trainingswettkampf – `t_training.py`

Virtuelle Gegner (server/training.go) auf den Ständen 16–18, Wertungszeit der
Gegner 40–60 s. Die Wettkämpfe „E2E Training …“ bleiben stehen (außer T3).

| Nr | Ablauf | Erwartung |
|---|---|---|
| T1 | Einzel: Gegner Olympia/sehr schnell, Neuling/zu langsam, vorhandenes E2E-Ergebnis; echter Schütze auf Stand 17, Probe, Umschalten, 40 Wertungsschüsse | Gegner warten während der Probe und starten mit dem Umschalten; Zehntel im Bereich der Stufe, Ganzring rund 5 Ringe je 10 Schuss darunter; sehr schnell fertig bei 50 %, zu langsam Schuss 20 bei 70 % und letzter bei 99 %; Wiedergabe mit identischen Werten und gleichem Zeitablauf; Rangliste, Live-Daten, Anzeige am Stand (`/training.json`), PDF, Ergebnisliste; Gegner nicht in Schützensuche, Stammdaten, Selbstbedienung; Ändern nach Start 409, Zurücksetzen |
| T2 | Runde (Paarung): Heim mit 3 Startern, „Mannschaft abgleichen“, ein Heim-Starter weniger, erneut abgleichen; 2 Heim-Schützen schießen | virtuelle Mannschaft mit 3 bzw. 2 Gegnern, Paarungen wie Heim; Gast virtuell; Live mit Mannschaftswerten und Punkten; Rundenwettkampf-Auswertung enthält die virtuelle Mannschaft |
| T3 | Training als Gruppenwettkampf; Anwender legt Gegner an; Training abschalten mit Gegnern; Löschen mit echtem Starter; Löschen | 400; nur mit Kachel „Wettkämpfe“; 409; 409 und Gegner bleiben erhalten; Gegner und virtuelle Schützen entfernt |

### Negativtests – `t_negativ.py`

Aktionen, die abgelehnt werden **müssen**, auf den Ständen 16–19. Jede
Prüfung beschreibt die erwartete Ablehnung; ✘ heißt, die Aktion ging durch
oder lieferte einen Serverfehler. Die Rechte-Aufrufe tragen absichtlich
ungültige Daten bzw. nicht vorhandene IDs: Fehlt eine Prüfung, scheitert
der Aufruf erst im Handler (anderer Code als 403), ohne etwas zu verändern.
Einzige Ausnahme ist die Gegenprobe in N2, die einen eigens angelegten
E2E-Wettkampf zu löschen versucht. Die Testrolle „E2E Ohne Rechte“ wird am
Ende wieder gelöscht.

| Nr | Ablauf | Erwartung |
|---|---|---|
| N1 | Zweiter Schütze auf belegtem Stand; zwei gleichzeitige Zuweisungen auf denselben Stand; derselbe Schütze auf einem zweiten Stand; Übertragung auf belegten, nicht vorhandenen und denselben Stand; Starter doppelt im Wettkampf; Wettkampf mit Startern löschen; Schüsse nach dem Freigeben | 409/400; genau eine Zuweisung gewinnt; Schütze nur auf einem Stand; Starter nur einmal; verständliche Ablehnung statt Serverfehler; Schüsse landen nicht in der beendeten Session |
| N2 | Testrolle ohne Kacheln ruft je Bereich (Stammdaten, Wettkampf, Standsteuerung, Standaktion, Preisschießen, Spiele, Archiv, Simulator, Disziplinen, Anzeigen, Einstellungen, Admin) Funktionen auf; Gegenprobe: echten E2E-Wettkampf löschen; Grundrolle „Anwender“ ruft Admin-, Einstellungs-, Disziplin-, Anzeigen- und Simulator-Funktionen auf | 403; Wettkampf bleibt; Anwender darf Stände lesen |
| N3 | Admin mit falschem/ohne Passwort, unbekannte Rolle, gefälschtes Rollen-Cookie, 20 falsche Passwörter in Folge | 401/400; Cookie gibt keine Rechte; Detail zeigt, ob gebremst wird (429) |
| N4 | Stand-PC: Admin ohne Anmeldung, falsches Passwort, gefälschtes Cookie, Befehl an die Platine; Server-Funktionen des Stand-PC ohne Signatur; Server-Funktionen für Stand-PCs ohne Signatur; Modus/Freigeben bei Sperre aus der Standsteuerung | 401; 423 bei Sperre |
| N5 | Kaputtes JSON an 12 Funktionen; falsche IDs (kein UUID, nicht vorhanden), unbekannte/negative/riesige Standnummern; kaputte Eingaben am Stand-PC | 4xx statt Serverfehler; Stand bleibt frei |

### Archiv und Import/Export auf einer DB-Kopie – `archiv_kopie.sh` / `t_archiv.py`

`archiv_kopie.sh` legt die Kopie `e2earchiv` an, startet einen Testserver
auf Port 8099, ruft `t_archiv.py` auf und entfernt Kopie und Testserver
wieder. `t_archiv.py` verweigert den Lauf gegen Port 8090.

| Nr | Ablauf | Prüfungen |
|---|---|---|
| X1 | Alle E2E-Wettkämpfe und -Meisterschaften „exportieren und löschen“, Archivdatei wieder importieren, ein zweites Mal importieren | danach weg, alle anderen Schüsse unverändert; nach Import Fingerabdruck je Veranstaltung (Starter, Sessions, Schüsse, Ringe/Zehntel, Mannschaften, Meisterschafts-Planung) und Ergebnislisten identisch; zweiter Import verdoppelt nichts |
| X2 | Export aller Kategorien, Wettkämpfe + Ergebnisse + Meisterschaften löschen, wieder einspielen | Fingerabdruck aller Veranstaltungen und globale Zählung identisch (nie begonnene, leere Sessions fallen bewusst weg; Preisschießen-Verknüpfungen und Spiele werden laut Doku nicht übertragen) |
| X3 | Nur Ergebnisse löschen und wieder einspielen | Veranstaltungen und Meisterschafts-Sessions bleiben; danach identisch |

## Nicht automatisiert

- Meyton-Import aus der SSMDB2 (Server 192.168.10.200 war beim Testlauf nicht
  erreichbar) – manuell über den Reiter „Meyton-Import“ der Saison.
- Wertmaschine, Etikettendruck, E-Mail/Druck der Ergebnisausgabe (würden
  echte Geräte ansprechen).
- Spiele-Kachel, Bandkontrolle, Rollen/Rechte, Update aus ZIP,
  Standanzeige-APK, Scheibenwechsler und Adapter (Hardware).
