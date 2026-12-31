# 10. Kommunikation der Komponenten

Dieses Kapitel beschreibt, welche Programme der Anlage miteinander
sprechen, über welchen Weg, wer eine Aktion auslöst und welche Daten
dabei fließen.

![Kommunikationsbeziehungen – Beispiel mit 3 Ständen (je eine Anbindung: WLAN, Serial-to-Ethernet-Adapter, USB) und 2 Anzeige-Bildschirmen](bilder/kommunikation.png)

*Das Bild gibt es auch als bearbeitbare draw.io-Datei:
[kommunikation.drawio](kommunikation.drawio). Beide werden mit
`docs/tools/kommunikation_diagramm.py` erzeugt.*

## Komponenten und Ports

| Komponente | Dienst (systemd) | Läuft auf | Netzwerk |
|---|---|---|---|
| **PostgreSQL** | `postgresql` | Server-Rechner | TCP 5432 |
| **Server** | `schiessstand-server` | Server-Rechner | HTTP 8090 |
| **Stand-PC** (einer je Stand) | `schiessstand-standpc`, `schiessstand-standpc-laneNN` | Stand-PC oder Server-Rechner | HTTP `http_listen` (z. B. 9001), ESP-Verbindung `tcp_listen` (z. B. 9201) |
| **ESP32-Messplatine** (eine je Stand) | Firmware | im Kugelfang | TCP-Client über WLAN zum Stand-PC (Port 9200 + N) oder ab Firmware 4.30.0 TCP-Server auf Port 1000 (`TCPMODE=SERVER`, der Stand-PC verbindet sich), UART zum Serial-to-Ethernet-Adapter oder USB-Seriell |
| **Serial-to-Ethernet-Adapter** (optional, einer je Stand) | – | im Stand | TCP-Server Port 1000; der Stand-PC verbindet sich dorthin, siehe [Anbindung über Serial-to-Ethernet-Adapter](07-technik.md#anbindung-über-serial-to-ethernet-adapter) |
| **Preisanzeige** | `schiessstand-preisanzeige` | Server-Rechner (oder ein anderer Rechner mit Datenbankzugang) | HTTP 8091 |
| **Wertmaschine** | `schiessstand-wertmaschine` | Rechner an der Disag-Maschine | HTTP 8092, RS-232 zur Maschine |
| **Browser** | – | beliebige Geräte im Netz | greifen per HTTP auf die Dienste oben zu |
| **Standanzeige-App** | Android-App | Tablet am Stand | wie ein Browser zum Stand-PC; mit [eingebautem Stand-PC](09-apps.md#eingebauter-stand-pc) zusätzlich TCP-Server für die Messplatine |
| **Meyton-Datenbank** (optional) | MariaDB/MySQL einer Meyton-Anlage | fremder Rechner | TCP 3306; der Server liest nur, siehe [Meyton-Import](05-vereinsabend.md#meyton-import) |
| **App „My Shootings“** | Android-App | Smartphone des Schützen | **keine** Netzverbindung zur Anlage, nur QR-Code |
| **Mailserver, Drucker** | extern | – | SMTP, CUPS (`lp`) |
| **Online-Anzeige** (optional) | `schiessstand-online` | Server im Internet, eigene Datenbank | HTTPS (443); siehe [Kapitel 11](11-online.md) |

Die Ports der Stand-PCs stehen in deren Konfigurationsdatei
(`config.json` bzw. `config-laneNN.json`). Mehrere Stand-PC-Instanzen
können auf einem Rechner laufen, jede mit eigenen Ports. Wie die Dienste
nach der Installation erreichbar sind und wie man das prüft, steht in
[Kapitel 13](13-installation.md#erreichbarkeit-der-dienste).

## IP-Adressschema

Geplantes Netz **192.168.9.0/24**. Alle Vorgaben der Anlage (Werkseinstellungen
der Messplatine in der Admin-Oberfläche, Beispiele in Skripten und Apps)
folgen diesem Schema.

| Adresse | Gerät |
|---|---|
| 192.168.9.1 | Gateway |
| 192.168.9.2 | Server (Datenbank, Server, Preisanzeige, Stand-PCs und weitere Dienste) |
| 192.168.9.3 | Server Lesemaschine (optional) |
| 192.168.9.4–7 | Rechner für Stand-PCs (optional, falls nicht auf dem Server) |
| 192.168.9.10–12 | Drucker |
| 192.168.9.13–20 | Anzeigen |
| 192.168.9.21–70 | ESP32-Messrahmen |
| 192.168.9.71–120 | Serial-to-Ethernet-Adapter (ETH2Serial) |
| 192.168.9.121–171 | Stand-Tablets |
| 192.168.9.201–250 | DHCP für Browser-Geräte |

**Je Stand N** (Stand 1–50) ergeben sich daraus:

| | Adresse | Beispiel Stand 5 |
|---|---|---|
| Stand-PC-Anzeige (auf dem Server) | 192.168.9.2, Port 9000 + N | `http://192.168.9.2:9005` |
| ESP32-Messrahmen | 192.168.9.(20 + N) | 192.168.9.25 |
| ESP32 verbindet sich zu (`SET HOST`/`SET PORT`) | 192.168.9.2, Port 9200 + N | 192.168.9.2:9205 |
| Serial-to-Ethernet-Adapter | 192.168.9.(70 + N), Port 1000 | 192.168.9.75:1000 |
| Stand-Tablet | 192.168.9.(120 + N) | 192.168.9.125 |

Die Werkseinstellungen der Messplatine (`HOST` 192.168.9.2, `PORT` 9201,
`IP` 192.168.9.21, `GW` 192.168.9.1) passen zu Stand 1. Für jeden weiteren
Stand werden `IP` und `PORT` per USB-Konsole (siehe
[Stand über WLAN](13-installation.md#stand-über-wlan)) oder in der
Admin-Oberfläche des Stand-PCs (Netzwerk) angepasst. Die Adresse des Adapters steht in der Konfiguration des Stand-PCs,
siehe [Anbindung über Serial-to-Ethernet-Adapter](07-technik.md#anbindung-über-serial-to-ethernet-adapter).

## Wer greift direkt auf die Datenbank zu?

| Komponente | Zugriff | Was |
|---|---|---|
| **Server** | lesen und schreiben | alle Tabellen; legt das Schema an (Migrationen), dauerhafte `LISTEN shot_fired`-Verbindung; Sicherung/Wiederherstellung mit `pg_dump`/`pg_restore` |
| **Stand-PC** | **nur schreiben, nur Schüsse** | `INSERT INTO shots …` (mit `ON CONFLICT DO NOTHING`); alles andere holt er über die REST-API des Servers |
| **Preisanzeige** | **nur lesen** | Anzeige-Konfiguration (`anzeige_config`, `ps_anzeige_config`), vorberechnete Preisschießen-Wertungen (`ps_wertung_ergebnisse`), für die Live-Anzeigen auch Stände, Sitzungen, Schüsse, Starter und Wettkämpfe |
| **Wertmaschine** | keiner | spricht nur mit der REST-API des Servers |
| **Online-Anzeige** | nur eigene Datenbank | kein Zugriff auf die Datenbank der Anlage; erhält Momentaufnahmen vom Server |
| Browser, Apps, ESP32 | keiner | – |

In der Datenbank arbeiten Trigger auf der Tabelle `shots`:

- `trg_shots_notify` sendet bei jedem neuen Schuss eine Benachrichtigung
  `pg_notify('shot_fired', …)` mit Sitzung, Schussnummer, Lage, Ring und
  Zehntel. Darüber erfährt der Server von Schüssen, die der Stand-PC direkt
  geschrieben hat.
- weitere Trigger setzen den Beginn der Sitzung und den Wechsel in die
  Wertung (`started_at`, `match_started_at`) und verhindern das Löschen von
  Schüssen.

Die Preisschießen-Wertungen rechnet der Server regelmäßig vor und legt sie
in `ps_wertung_ergebnisse` ab. Die Preisanzeige liest sie nur, damit viele
Bildschirme den Server nicht belasten.

## Ein Schießstand im Detail

### ESP32 ↔ Stand-PC

| | |
|---|---|
| **Weg** | **USB-Seriell** (115200 Baud) oder **TCP** über WLAN/LAN. Bei TCP verbindet sich der ESP32 als Client zum Stand-PC (`tcp_listen`); die Zieladresse wird am ESP32 mit `SET HOST`/`SET PORT` eingestellt. Der Stand-PC hält genau eine Geräteverbindung. |
| **Format** | ein Text-Zeilenstrom: ESP32 → Stand-PC je Zeile ein JSON-Telegramm, Stand-PC → ESP32 Befehlszeilen (`SET …`, `SHOW`, `CAL …`, `STATUS`, …). Mit einem Suffix `#<id>` tragen die Antworten die Kennung `"corr"`, so ordnet der Stand-PC sie dem Befehl zu. |
| **Absicherung** | Ist ein anlagenweiter Schlüssel (`esp32_psk_hex`) eingerichtet, trägt jede TCP-Zeile in beide Richtungen eine HMAC-SHA256-Signatur (64 Bit). Die serielle Verbindung ist unsigniert (Kabelzugang ist die Absicherung). |
| **ESP32 → Stand-PC** | `shot` (Trefferlage `x_um`/`y_um`, Laufzeiten `air_ns`, Qualitätswerte, Zone), `reject` (verworfene Auslösung), `raw` (Rohdaten für den Simulator, nur mit `SET RAWLOG=1`), `status`, `config`, `confignet`, `zones`, `cal` (Kalibrierfortschritt), `ok`/`error`/`pong`/`ready` |
| **Stand-PC → ESP32** | Konfiguration (`SET <KEY>=<Wert>`, z. B. `SET RAWLOG` bei Wartungsbelegung, `SET PAPERAUTO=0` bei Wartung mit abgeschaltetem Papiervorschub), Disziplin je Scheibe (`ACTION DISCIPLINE=LP\|LG` stellt den Scheibenwechsler um und setzt den Lochradius; bei Firmware vor 4.25.0 nur `SET ZHOLE`), Abfragen (`SHOW`, `SHOWZONES`, `SHOWNET`, `STATUS`), Kalibrierung (`CAL START`, `CAL IMPORT`, `CAL STATUS`) |

Die Messplatine **berechnet die Trefferlage selbst**. Der Stand-PC rechnet
daraus nur Ring, Zehntel und Teiler und zählt Probe- und Wertungsschüsse.
Die vollständige Befehls- und Telegrammreferenz steht in
`standpc/firmware/protokoll-referenz.md`.

**Testschüsse ohne Munition:** Der Befehl `TESTSHOOT` (Firmware ab 4.9.1)
lässt die Messplatine einen Schuss an zufälliger Lage nachbilden. Das
`shot`-Telegramm trägt dann `"synthetic":1`. Der Stand-PC speichert das in
`shots.synthetic`, ebenso bei Klick-Schüssen im Entwicklermodus.
Testschüsse zählen nur bei eingeschaltetem Entwicklermodus. Sonst werden sie
als verworfen gespeichert („Testschuss (synthetisch) – zählt nur im
Entwicklermodus“). Auslösen lässt sich `TESTSHOOT`

- über die Admin-Seite des Stand-PC (Aktionen → Testschuss), um die
  Verbindung zu prüfen,
- für Tests über `POST /dev/testshoot {"z_mm": 25}` (nur im
  Entwicklermodus). Die Antwort enthält die von der Platine gewählte Lage
  (`target_x_um`/`target_y_um`) und den ausgewerteten Schuss (`shot` mit
  Ring, Zehntel, Probe/Wertung). Fehler der Platine wie `debounce active`
  kommen als HTTP 409 zurück.

### Stand-PC → Server (REST-API, Port 8090)

Der Stand-PC holt seinen Sollzustand beim Server ab und meldet seinen
Zustand. Der Server muss den Stand-PC dafür nicht kennen.

**Weckruf (Push):** Jeder Stand-PC hält die Verbindung
`GET /api/lanes/{n}/events` (SSE, signiert) zum Server offen. Ändert sich
etwas für diesen Stand – Belegung, Freigabe, Zeitstart, Wertungsfreigabe,
Serienstart, Stechen, Bediensperre, Preisschießen-Zuweisung,
Selbstbedienung, Wettkampf-Zeitmodus, Disziplinen oder Einstellungen –,
melden Datenbank-Trigger das per `pg_notify('lane_changed', Standnummer)`
(Migration 118). Der Server schickt dem Stand-PC daraufhin `event: wake`,
und der Stand-PC fragt sofort ab (gemessen etwa 30 ms vom Klick bis zur
Anzeige). Der Weckruf enthält keine Daten; Schüsse lösen keinen aus.

**Rückfallebene:** Steht die Verbindung, fragt der Stand-PC zusätzlich alle
**10 Sekunden** ab; ohne Verbindung wie früher alle **3 Sekunden**. Bricht
sie ab (Server-Neustart, Netz), verbindet er sich mit wachsendem Abstand
neu und fragt danach einmal ab. Ohne Lebenszeichen des Servers (alle 20 s)
gilt die Verbindung nach 50 s als getrennt. Der Status des Stand-PC zeigt
`push: true`, solange sie steht.

| Aufruf | Wann | Daten |
|---|---|---|
| `GET /api/lanes/{n}/events` | ständig offen | Weckruf, siehe oben |
| `GET /api/lanes/{n}/session` | nach Weckruf, sonst alle 10 s (ohne Push 3 s) | aktive Sitzung des Stands: Schütze, Disziplin mit Schusszahlen und Wertungsart, Kalibrierung, Zählerstände, Modus (Wertung durch die Standsteuerung), Schießzeit, Stechschuss; leer = Stand frei |
| `GET /api/lanes/{n}/ui-lock` | wie `session` | Bedienung gesperrt ja/nein |
| `GET /api/lanes/{n}/preisschiessen` | wie `session` | Preisschießen am Stand: Teilnehmer, Guthaben, Scheibenauswahl, Angebot |
| `GET /api/lanes/{n}/spiel` | jede Sekunde während eines Spiels, sonst alle 3 s | [Spiel](12-spiele.md) am Stand: wer dran ist, Positionen, Hinweis bei nicht gewertetem Schuss; geht als SSE-Ereignis `spiel` an die Anzeige |
| `GET /api/settings/standpc-dev-mode` | wie `session` | Entwicklermodus (Schuss per Mausklick) |
| `PUT /api/lanes/{n}/livestate` | alle 3 s und bei jeder Änderung | Modus, Anzahl und Summe der Wertungsschüsse, eigene Adresse (Anmeldung beim Server, siehe unten), Anbindung der Messplatine (`transport`, `adapter_addr`, änderbar ja/nein, `frame`: Messrahmen erreichbar). Die Antwort enthält ggf. einen Auftrag zur Änderung der Anbindung aus den [Einstellungen](08-verwaltung.md#einstellungen); der Stand-PC holt ihn so selbst ab |
| `GET /api/sessions/{id}/shots` | bei Übernahme einer Sitzung mit vorhandenen Schüssen (z. B. Standwechsel) | Schussliste zum Wiederherstellen der Anzeige |
| `POST /api/sessions/{id}/status` | „Stand freigeben“ am Stand | Sitzung beenden |
| `POST /api/lanes/{n}/preisschiessen/…` | Aktion des Schützen im Preisschießen-Menü | wird unverändert weitergereicht (Scheibe wählen, buchen, freigeben, Teilnehmer wählen, …) |
| `/api/lanes/{n}/ergebnis-ausgabe/…` | „Ergebnis mitnehmen“ | wird weitergereicht; der Server erzeugt PDF, versendet die E-Mail, druckt oder liefert den QR-Code |
| `POST /api/esp32-config`, `POST /api/esp32-calibrations` | nach Änderungen an der Messplatine und regelmäßig | Sicherung der kompletten Platinen-Konfiguration bzw. Kalibrierung (je MAC-Adresse) |
| `GET /api/lanes/{n}/calibration-transfer`, `…/simulator-configs`, `POST …/calibration-transfer/from-config`, `POST …/calibration-transfer/applied` | Admin-Oberfläche am Stand | im Simulator freigegebene Kalibrierung holen, prüfen, aufspielen und das Ergebnis zurückmelden |

**Anmeldung beim Server:** Mit dem Live-Status schickt jeder Stand-PC seine
eigene Adresse (z. B. `http://192.168.9.2:9004`). Der Server speichert
sie als Stand-PC-Adresse des Stands (`lanes.standpc_url`, sichtbar in den
[Einstellungen](08-verwaltung.md#einstellungen)) und nutzt sie für die
wenigen Aufrufe in Gegenrichtung.

### Server → Stand-PC

Nur wenige Funktionen gehen vom Server zum Stand-PC (an die gemeldete
Adresse). Alle sind signiert, siehe [Stand-PC-Schlüssel](#stand-pc-schlüssel):

| Aufruf am Stand-PC | Ausgelöst durch | Daten |
|---|---|---|
| `PUT /api/font-sizes` | Einstellungen → Schriftgrößen „an alle Stände senden“ | Schriftgrößen der Anzeige |
| `PUT /api/admin-password-hash` | Einstellungen → Admin-Passwort | Passwort-Hash der Admin-Oberfläche |
| `PUT /api/disciplines/config` | Standaktion → Disziplinen übertragen | Disziplinliste für den Betrieb ohne Server |
| `GET /api/local-sessions`, `…/{id}/shots` | Standaktion → Lokale Durchgänge importieren | ohne Server geschossene Durchgänge und ihre Schüsse |

### Stand-PC → Datenbank

Jeder Schuss wird zuerst in das **lokale Schussprotokoll** des Stand-PC
geschrieben (eine JSON-Zeile je Schuss, eine Datei je Stand und Tag) und
dann über eine Warteschlange in die Tabelle `shots` eingetragen. Ist die
Datenbank nicht erreichbar, wiederholt der Stand-PC das mit wachsendem
Abstand. Nach einem Neustart reiht er alle Schüsse des laufenden Tages aus
dem lokalen Protokoll erneut ein; bereits gespeicherte Schüsse werden dabei
übersprungen. Schüsse zu einer inzwischen gelöschten Sitzung verwirft er.

Den Stand des laufenden Durchgangs (Sitzung, Schütze, Disziplin, Teil,
Zähler, laufende Serie) hält der Stand-PC zusätzlich in einer
**Zustandsdatei**. Startet er neu, übernimmt er die Sitzung wie gewohnt vom
Server und zählt die schon geschossenen Schüsse der laufenden Serie nach.
Ist der Server beim Start nicht erreichbar (z. B. nach einem Stromausfall,
wenn der Server langsamer hochfährt), setzt er den Durchgang aus der
Zustandsdatei fort: weitere Schüsse gehören zur selben Sitzung und kommen
über die Warteschlange in die Datenbank. Meldet sich der Server später mit
derselben Sitzung, geht es nahtlos weiter; hat er inzwischen etwas anderes
zugewiesen (oder den Stand freigegeben), gilt die Vorgabe des Servers.

### Stand-PC ↔ Schützenanzeige (Browser oder App)

Die Anzeige am Stand ist eine Webseite des Stand-PC (`http_listen`). Der
Browser bzw. die Standanzeige-App

- lädt die Seite und die Grunddaten (`/status`, `/shots`, `/targets`,
  `/disciplines`, `/font-sizes`, `/preisschiessen`),
- hält eine **SSE-Verbindung** `/events`, über die der Stand-PC sofort
  `shot` (neuer Schuss), `status` (Modus, Disziplin, Schütze, Schießzeit,
  Sperre, Stechschuss), `preisschiessen` und `fontsizes` schickt,
  dazu alle 15 Sekunden ein `ping` als Lebenszeichen. Kommt 45 Sekunden
  lang nichts an (Tablet im Standby, WLAN-Wechsel, „hängende“ Verbindung)
  oder baut der Browser die Verbindung selbst neu auf, wartet die Anzeige,
  bis der Stand-PC antwortet, und lädt sich dann neu – so fehlen auch
  keine Schüsse aus der Lücke,
- sendet Bedienaktionen als `POST`: `/mode` (Probe/Wertung), `/freigeben`,
  `/discipline`, `/preisschiessen/…`, `/ergebnis/…`. Bei gesperrter
  Bedienung lehnt der Stand-PC sie ab.

Unter `/admin` liegt die passwortgeschützte Admin-Oberfläche des Stand-PC.

### Ablauf eines Schusses

1. Die Messplatine erkennt den Schuss, berechnet die Trefferlage und
   schickt ein `shot`-Telegramm an den Stand-PC.
2. Der Stand-PC prüft Zeit-, Umschalt- und Sperrregeln, berechnet Ring,
   Zehntel und Teiler und vergibt Schuss- und Seriennummer.
3. Er schreibt den Schuss in das lokale Protokoll und reiht ihn für die
   Datenbank ein.
4. Er schickt den Schuss per SSE an die Schützenanzeige – unabhängig davon,
   ob Server und Datenbank erreichbar sind.
5. Er meldet den neuen Stand (Schusszahl, Summe) per Live-Status an den
   Server.
6. Der Eintrag in `shots` löst `pg_notify` aus; der Server verteilt den
   Schuss per SSE (`/events`) an alle offenen Standsteuerungen.
7. Die Anzeige-Bildschirme der Preisanzeige zeigen ihn beim nächsten Abruf
   (alle 3 Sekunden).

## Wie werden Aktionen ausgelöst?

Grundprinzip: **Der Server legt den Sollzustand in der Datenbank ab, der
Stand-PC holt ihn ab.** Dank Weckruf wirkt eine Aktion in der
Standsteuerung praktisch sofort am Stand; ohne stehende Verbindung nach
höchstens 3 Sekunden. Aktionen am Stand schickt der Stand-PC
sofort an den Server.

| Aktion | Auslöser | Weg |
|---|---|---|
| Stand belegen | Standsteuerung, Wettkampf-Schnellbelegung | Server legt Sitzung an → Stand-PC übernimmt sie beim nächsten Poll (Schütze, Disziplin, Kalibrierung) |
| Probe/Wertung zentral, Zeit starten | Standsteuerung | Sitzungsstatus bzw. Startzeit in der Datenbank → Poll |
| Bedienung sperren | Standsteuerung | `lanes.ui_locked` → Poll `ui-lock` |
| Stechschuss | Standsteuerung (Paarung + zwei Stände) | Server beendet laufende Sitzungen der beiden Schützen und legt je gewähltem Stand eine Stechschuss-Sitzung an (Vorbereitungs- und Schießzeit in `timing.prep_s`/`match_time_s`) → Poll |
| Serie starten (mehrteilige Disziplin) | Standsteuerung bzw. Schütze am Stand-PC | Server erhöht `series_seq` der Sitzung (`series_start_ms`) → Poll; am Stand-PC lokal `POST /series/start`. Teile kommen in `parts`, der laufende Teil in `part_no`, der Stand-PC schreibt `shots.part_no` |
| Stand freigeben | Standsteuerung | Sitzung beendet → Poll liefert „frei“ |
| Stand freigeben | Schütze am Stand (🚪) | Stand-PC → `POST /api/sessions/{id}/status` |
| Probe/Wertung umschalten | Schütze am Stand | bleibt im Stand-PC; der Server sieht es im Live-Status und an der Art der Schüsse |
| Preisschießen: Scheibe wählen, buchen … | Teilnehmer am Stand | Stand-PC reicht weiter, fragt danach sofort neu ab |
| Ergebnis mitnehmen | Schütze am Stand | Stand-PC reicht weiter; Server sendet E-Mail (SMTP) bzw. druckt (CUPS) |
| Kalibrierung übernehmen | Simulator (Freigabe) und Admin am Stand-PC | Server speichert die Freigabe → Admin-Oberfläche holt sie ab → Stand-PC schreibt sie per `SET`/`CAL IMPORT` auf die Messplatine → meldet das Ergebnis zurück |
| Schriftgrößen, Admin-Passwort, Disziplinen | Einstellungen, Standaktion | Server ruft den Stand-PC direkt auf |
| Live-Übersicht in der Standsteuerung | neuer Schuss in der Datenbank | Trigger → `pg_notify` → Server → SSE an den Browser; zusätzlich Abruf alle 10 s |
| Anzeige-Bildschirm umstellen | Seite „Anzeigen“ | Server schreibt `anzeige_config` → Preisanzeige liest sie bei jedem Abruf |
| Papierscheibe auswerten | Browser der Wertmaschine | Wertmaschine steuert die Disag per RS-232 und schickt die Ergebnisse an den Server |

## Welche Daten fließen?

| Verbindung | Richtung | Inhalt |
|---|---|---|
| ESP32 → Stand-PC | Messdaten | Trefferlage, Laufzeiten je Mikrofon, Qualitätswerte, Zone, ggf. Rohflanken; Status und Konfiguration der Platine |
| Stand-PC → ESP32 | Befehle | Parameter, Kalibrierwerte, Abfragen |
| Stand-PC → Datenbank | Schüsse | je Schuss Lage, Ring, Zehntel, Teiler, Art (Probe/Wertung), Status, Serie sowie alle Rohdaten für den Simulator |
| Server → Stand-PC (Poll-Antwort) | Sollzustand | Belegung, Disziplin, Kalibrierung, Schießzeit, Sperre, Preisschießen-Daten |
| Stand-PC → Server | Zustand und Weiterleitungen | Live-Status, Konfigurations- und Kalibrier-Sicherungen, Aktionen des Schützen |
| Server ↔ Browser | Verwaltung | Seiten, REST-API (JSON), Live-Schüsse per SSE, PDFs |
| Preisanzeige → Browser | Anzeigen | fertige HTML-Seiten, bei Live-Anzeigen alle 3 s neue Inhalte (`?partial=1`) |
| Wertmaschine → Server | Papierscheiben | Seriennummer der Scheibe, Schüsse mit Ring/Zehntel/Teiler; Abfrage von Konfiguration und Preisschießen |
| Schützenanzeige, Ergebnisseiten und Einzelergebnis-PDF → App „My Shootings“ | QR-Code (optisch) | bis zu 60 Schüsse mit Lage, Zehntel und Kopfdaten |
| Server → Mailserver / Drucker | Ergebnisausgabe | Einzelergebnis als PDF |
| Meyton-Datenbank → Server | Meyton-Import (nur lesen) | Scheiben einer Starterliste mit allen Einzelschüssen (Lage, Ring, Zehntel, Teiler, Zeit) |
| Server → Online-Anzeige | Veröffentlichungen | Momentaufnahmen von Preisschießen (Ergebnislisten) und Rundenwettkämpfen (Starter, Ergebnisse, Treffer), siehe [Kapitel 11](11-online.md#was-wird-übertragen) |

## Anmeldung und Absicherung

| Verbindung | Absicherung |
|---|---|
| Browser → Server | Rolle per Cookie (`ss_role`), optional mit Passwort; Seiten sind je Rolle freigegeben, Admin-Aktionen werden serverseitig geprüft (siehe [Rechteprüfung im Server](#rechteprüfung-im-server)). Rollen mit Passwort enden nach 1 Stunde ohne Nutzung. |
| Stand-PC ↔ Server | HMAC-Signatur je Anfrage in beide Richtungen (Kopfzeile `X-Schiessstand-Sig`, statischer Stand-PC-Schlüssel), siehe [Stand-PC-Schlüssel](#stand-pc-schlüssel) |
| Wertmaschine → Server | HMAC-Signatur je Anfrage (Kopfzeile `X-Wertmaschine-Auth`, gemeinsamer Schlüssel) |
| ESP32 ↔ Stand-PC (TCP) | HMAC-Signatur je Zeile, sobald ein Schlüssel eingerichtet ist |
| Browser → Stand-PC-Admin | Passwort (Hash wird vom Server verteilt) |
| Server, Stand-PC, Preisanzeige → Datenbank | Benutzer und Passwort der Datenbank aus der jeweiligen Konfiguration (`/etc/schiessstand/…`, `config.json`) |
| Browser → Preisanzeige | keine (nur lesende, öffentliche Anzeigen) |
| Server → Meyton-Datenbank | Benutzer und Passwort der Meyton-Datenbank (Einstellung im Meyton-Import, nur Admin); nur lesende Abfragen |
| Server → Online-Anzeige | HTTPS mit Zertifikatsprüfung, API-Schlüssel des Vereins (`Authorization: Bearer ssk_…`) |

### Rechteprüfung im Server

Der Server prüft bei jeder Anfrage die Rolle aus dem Cookie. Grundsatz:

- **Admin-Themen sind abgesichert.** Alle Aktionen der Kacheln, die die Rolle
  Anwender standardmäßig nicht hat, verlangen die jeweilige Kachel:
  - **Einstellungen:** Stand-PC-URL, Schriftgrößen (speichern und senden),
    Wettkampf-Vorgaben, Entwicklermodus, Ergebnis-Ausgabe, Papierscheiben
  - **Disziplinen:** anlegen, ändern, löschen, RMIII/RMIV-Vorschau
  - **Anzeigen:** Anzeige-Konfigurationen anlegen, ändern, löschen
  - **Simulator / Gerätekonfiguration:** Simulation, Kalibrierung,
    Foto-Kalibrierung, Simulator-Konfigurationen, Kalibrier-Übernahme,
    Verlauf der Platinen-Konfiguration
- **Nur Admin:** Benutzerverwaltung, Stand-PC-Admin-Passwort (setzen und
  verteilen), Anbindung der Messrahmen, Online-Anzeige, Import/Export und
  Backups, Update, Firmware, Wartungsbelegung, Meyton-Zugangsdaten, Art eines
  Preisschießens, alte Protokolleinträge löschen.
- **Kachel Protokoll:** Protokoll ansehen und als CSV exportieren
  (siehe [Protokoll](08-verwaltung.md#protokoll)).
- **Sonderrechte:** Ergebnisse korrigieren (Annullieren, Trefferwert
  korrigieren, Simulation übernehmen) und Preisschießen verwalten.
- **Bewusst offen:** Funktionen des Anwenders (Stände belegen, Wettkampf,
  Preisschießen-Anmeldung und Kasse, Stammdaten, Ergebnisse, Auswertung,
  Archiv, Spiele, Standaktion) sowie alle Lesezugriffe, die Anzeigen,
  Tablets und Stand-PCs ohne Anmeldung brauchen. Wer diese Funktionen
  einschränken will, setzt ein Passwort für die Rolle Anwender.

Endpunkte, die Browser und Stand-PC gemeinsam nutzen (Kalibrier-Übernahme,
Verlauf der Platinen-Konfiguration), erlauben die Kachel **oder** eine
gültige Stand-PC-Signatur. Ist kein Stand-PC-Schlüssel eingerichtet bzw.
`SCHIESSSTAND_STANDPC_AUTH=optional` gesetzt, dürfen Geräte ohne
Rollen-Cookie dort weiterhin lesen, damit Stand-PCs ohne Schlüssel nicht
ausgesperrt werden.

### Stand-PC-Schlüssel

Server und Stand-PCs signieren ihre Aufrufe gegenseitig mit einem
anlagenweiten Schlüssel (HMAC-SHA256 über Methode, Pfad, Zeitstempel,
Zufallswert und Inhalt). Eine Signatur gilt 5 Minuten und wird nur einmal
angenommen; die Uhren der Rechner müssen daher stimmen (NTP).

| Wo | Eintrag |
|---|---|
| Server | `SCHIESSSTAND_STANDPC_PSK=<64 Hex-Zeichen>` in `/etc/schiessstand/server.env` |
| Stand-PC | `"server_psk_hex": "<derselbe Wert>"` in `config.json` bzw. `config-laneNN.json` |

- **Einrichtung:** `install.sh` erzeugt den Schlüssel bei der Installation des
  Servers einmalig und trägt ihn in alle Stand-PC-Konfigurationen auf dem
  Server-Rechner ein (auch bei einem Update, falls er dort noch fehlt).
  `create-lane.sh` übernimmt ihn aus `config.json`. Für einen Stand-PC auf
  einem anderen Rechner fragt `install.sh` danach; der Wert steht in der
  `server.env` des Servers und am Ende der Server-Installation.
- **Statisch:** Der Schlüssel lässt sich nicht über die Oberfläche ändern.
  So kann sich der Server nicht von den Stand-PCs aussperren. Zum Wechseln
  den Wert in `server.env` und allen Stand-PC-Konfigurationen ersetzen und
  die Dienste neu starten.
- **Server:** Die Aufrufe, die nur Stand-PCs machen (Live-Status mit
  Anmeldung der Adresse, Sicherung von Platinen-Konfiguration und
  Kalibrierung, Kalibrier-Übernahme, Firmware-Aufträge), nimmt er nur
  signiert an. Mit `SCHIESSSTAND_STANDPC_AUTH=optional` in `server.env`
  lässt er unsignierte Stand-PCs übergangsweise noch zu.
- **Stand-PC:** Mit Schlüssel nimmt er die Aufrufe des Servers (siehe
  [Server → Stand-PC](#server--stand-pc)) nur signiert an. Ohne Schlüssel
  bleibt er offen wie bisher – z. B. der eingebaute Stand-PC der Android-App.
- **Kontrolle:** [Einstellungen](08-verwaltung.md#einstellungen) → Schießstände
  zeigt in der Messrahmen-Zeile je Stand „🔒“, „⚠ unsigniert“ oder den
  Grund abgelehnter Anfragen. Die Admin-Oberfläche des Stand-PCs zeigt im
  Reiter Netzwerk, ob der Server-Schlüssel eingerichtet ist.

### Server → Online-Anzeige (Internet)

Optional überträgt der Server ausgewählte Preisschießen und
Rundenwettkämpfe an einen Online-Server im Internet: per
`PUT https://<online-server>/api/v1/publish/<art>/<id>` im eingestellten
Takt (Rundenwettkampf 3–5 s, Preisschießen 1–5 min), nur bei Änderungen.
Die Verbindung geht immer vom Server aus; der Online-Server baut keine
Verbindung zur Anlage auf. Details: [Kapitel 11](11-online.md).

## Verhalten bei Störungen

- **Server oder Netz fällt aus:** Der Stand schießt weiter. Treffer
  erscheinen sofort auf der Schützenanzeige, das lokale Protokoll läuft
  weiter, die Datenbank-Einträge werden nachgeholt. Neue Belegungen und
  Aktionen der Standsteuerung kommen erst wieder an, wenn der Server
  erreichbar ist.
- **Stand-PC startet neu:** Er übernimmt Sitzung und Zählerstände vom
  Server, stellt die Trefferliste aus dem lokalen Protokoll bzw. vom Server
  wieder her und schreibt fehlende Schüsse des Tages nach.
- **Messplatine verliert die Verbindung:** Bei TCP verbindet sie sich neu,
  der Stand-PC ersetzt die alte Verbindung.
- **Preisanzeige ausgefallen:** betrifft nur die Bildschirme; Server und
  Stände arbeiten unabhängig davon.
