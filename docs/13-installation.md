# 13. Installation

Dieses Kapitel beschreibt die Installation der Anlage auf einem vorhandenen
Debian-System und die Einrichtung der Stände. Die Installation des
Betriebssystems selbst ist nicht beschrieben.

**Ablauf in Kürze:**

1. Voraussetzungen prüfen (Debian 12, Netzwerk, Uhrzeit).
2. Installationspaket holen und `sudo ./install.sh` ausführen.
3. Dienste und Erreichbarkeit prüfen, Passwörter setzen.
4. Firmware auf die Messplatinen spielen und jede Platine per USB mit dem
   Netzwerk verbinden (WLAN oder Serial-to-Ethernet-Adapter).
5. Stände kalibrieren.

## Voraussetzungen

### Rechner und Betriebssystem

| | |
|---|---|
| **Betriebssystem** | Debian 12 „Bookworm“, 64 Bit (amd64 oder arm64), frisch installiert; eine Minimalinstallation ohne Desktop genügt |
| **Rechte** | Zugang mit `sudo` bzw. als `root` |
| **Netzwerk** | feste IP-Adresse nach dem [IP-Adressschema](10-kommunikation.md#ip-adressschema): Server **192.168.9.2**, Gateway 192.168.9.1. Eigene Rechner für Stand-PCs 192.168.9.4–7 |
| **Internet** | für die Installation (Debian-Pakete, Go-Toolchain), die [Update-Kachel](08-verwaltung.md#update) und das Bauen der Firmware. Ohne Internet: Offline-Paket, siehe [Installationspaket](#installationspaket) |
| **Uhrzeit** | muss stimmen (NTP), weil Server und Stand-PCs ihre Aufrufe mit Zeitstempel signieren. Prüfen mit `timedatectl` („System clock synchronized: yes“); sonst `sudo apt install systemd-timesyncd` |
| **Größe** | Hinweise zur Hardware für große Preisschießen: Abschnitt „Hardware-Dimensionierung“ im `README.md` des Projekts |

Die Messplatinen (ESP32) und die Tablets an den Ständen brauchen ein WLAN im
Netz 192.168.9.0/24, außer die Platine hängt an einem
Serial-to-Ethernet-Adapter oder per USB direkt am Stand-PC.

### Pakete

`install.sh` installiert alles, was für den Betrieb nötig ist:

| Paket | Wofür | Installiert von |
|---|---|---|
| `sudo`, `curl`, `ca-certificates`, `openssl`, `python3`, `python3-venv`, `git` | Grundwerkzeuge, Schlüssel erzeugen, Firmware-Bau | `install.sh` (Schritt 1) |
| Go 1.26.4 | Übersetzen der Programme; das Debian-Paket ist zu alt, deshalb nach `/usr/local/go` | `install.sh` (Schritt 4, Download von go.dev) |
| `postgresql-client` | `pg_dump`/`pg_restore` für Backups, Demo-Datenbank | `install.sh` (Schritt 4) |
| `postgresql` | Datenbank (nur auf dem Server-Rechner) | `install.sh` (Schritt 6) |

**Nicht** von `install.sh` installiert und nur bei Bedarf nötig:

| Paket | Wofür | Installation |
|---|---|---|
| `cups` | Drucken: Ergebnis mitnehmen als Ausdruck, Etiketten für Papierscheiben (der Server ruft `lp`/`lpstat` auf) | `sudo apt install cups`, Drucker danach unter `http://localhost:631` oder mit `lpadmin` einrichten |
| `picocom` (oder `screen`, `minicom`) | serielle Konsole zum Einrichten der Messplatinen per USB, siehe [Messplatine per USB einrichten](#messplatine-per-usb-einrichten) | `sudo apt install picocom` |
| PlatformIO | erstes Aufspielen der Firmware per USB, siehe [Firmware aufspielen](#firmware-erstmalig-aufspielen) | `python3 -m venv ~/pio && ~/pio/bin/pip install platformio` |
| Browser im Kiosk-Modus (z. B. `chromium`) | Rechner, die nur einen Anzeige-Bildschirm zeigen | auf dem jeweiligen Anzeige-Rechner; für Mini-PCs am Stand übernimmt das `standpc/kiosk/install-kiosk.sh`, siehe [Mini-PC am Stand](#mini-pc-am-stand-kiosk) |

Ein Mailserver für den Versand der Ergebnisse wird nicht installiert; die
Zugangsdaten eines vorhandenen SMTP-Servers stehen in den
[Einstellungen](08-verwaltung.md#einstellungen) (Ergebnis-Ausgabe).

Debian 12 hat keine aktive Firewall. Wer eine einrichtet (z. B. `ufw`), gibt
die Ports aus [Erreichbarkeit der Dienste](#erreichbarkeit-der-dienste) frei.

## Installationspaket

Zwei Wege:

- **Von GitHub** (Rechner mit Internet). Das Repository ist öffentlich, die
  Versionen sind als Tags `vX.Y.Z` hinterlegt:

  ```bash
  curl -fsSL https://codeload.github.com/boeslh/elektronischer-schiessstand/tar.gz/refs/tags/v1.1.2 | tar xz
  cd elektronischer-schiessstand-1.1.2
  ```

  (statt `1.1.2` die gewünschte Version). Dieses Paket enthält keine
  Demo-Datenbank.
- **Vom Entwicklungsrechner:** `./package.sh` packt den aktuellen Stand samt
  Demo-Datenbank (`db-backups/demodb1.dump`) in ein Archiv. Mit
  `./package.sh --with-deps` kommen Go, Go-Module und alle Debian-Pakete mit
  hinein (300 MB und mehr); damit läuft `install.sh` auch **ohne Internet**,
  sofern Zielrechner und Entwicklungsrechner dieselbe Debian-Version und
  Architektur haben.

## install.sh ausführen

Im entpackten Verzeichnis:

```bash
sudo ./install.sh
```

Das Skript arbeitet in sieben Schritten und fragt nur, was es nicht selbst
weiß. **Enter** übernimmt jeweils die Vorgabe in eckigen Klammern.

| Option | Wirkung |
|---|---|
| `-all` | alle Komponenten installieren (Server, Stand-PC, Preisanzeige, Wertmaschine), den [https-Zugang](#https-zugang-nginx) einrichten und, falls connman das Netzwerk verwaltet, auf NetworkManager umstellen |
| `-nginx` | [https-Zugang](#https-zugang-nginx) mit nginx einrichten (ohne `-all` sonst Rückfrage, Vorgabe nein; bei `-y` ohne `-all` nicht) |
| `-y` | keine Rückfragen, überall die Vorgabe. Ein neu angelegter Systembenutzer bekommt dabei kein Passwort (später `sudo passwd <Benutzer>`); Pakete werden ohne Rückfragen installiert (vorhandene Konfigurationsdateien bleiben), die Datenbank mit den Vorgaben eingerichtet (zufälliges Passwort der Datenbankrolle); die Netzwerk-Umstellung (nur mit `-all`) setzt die statische Adresse **192.168.9.3/24**, Gateway und DNS **192.168.9.1** |
| `--user <Name>` | Systembenutzer der Dienste ohne Rückfrage |
| `-dbpass <Passwort>` | Passwort der Datenbankrolle `schiessstand` ohne Rückfrage setzen (sonst Rückfrage mit zufälligem Vorschlag). Erlaubt: Buchstaben, Ziffern und `. _ ~ -`, mindestens 8 Zeichen. Bei einer bestehenden Anlage ändert ein erneuter Aufruf mit `-dbpass` das Passwort in PostgreSQL, in `/etc/schiessstand/server.env` und in den Preisanzeige- und Stand-PC-Konfigurationen dieses Rechners |

Am Ende gibt das Skript das Passwort der Datenbankrolle aus (gut aufbewahren)
und zeigt, wie es sich ändern lässt: `sudo ./install.sh -dbpass 'NeuesPasswort-2027' -y`.
Stand-PCs oder Preisanzeige auf anderen Rechnern danach dort ebenfalls mit
`-dbpass` aktualisieren.

`sudo ./install.sh -all -y` installiert also alles ohne eine einzige Frage.
Eine andere Adresse geht mit Umgebungsvariablen, z. B.
`sudo NET_ADDR=192.168.9.2/24 ./install.sh -all -y` (`NET_GW`, `NET_DNS`
entsprechend). Mit `-y` gilt auch die Vorgabe „Demo-Datenbank einspielen:
ja“, sofern das Paket eine enthält (nur Pakete vom Entwicklungsrechner).

| Schritt | Was passiert | Fragen (Vorgabe) |
|---|---|---|
| 1/7 Basis-Pakete | installiert fehlende Grundwerkzeuge; ein `deb cdrom:`-Eintrag in `/etc/apt/sources.list` wird auskommentiert | – |
| 2/7 Systembenutzer | legt den Benutzer der Dienste an (Gruppe `dialout` für USB) | Benutzer (`myshoot`), bei neuem Benutzer dessen Passwort |
| 3/7 Quellcode | kopiert die Programme nach `/home/<Benutzer>/` (`server/`, `standpc/`, `preisanzeige/`, `wertmaschine/`) | – |
| 4/7 Voraussetzungen | Go und `postgresql-client` | – |
| 5/7 Komponentenauswahl | welche Teile auf diesem Rechner laufen | Server (ja), Stand-PC (ja), Preisanzeige (nein), Wertmaschine (nein) |
| 6/7 Server & Datenbank | PostgreSQL, Datenbank `schiessstand` und Rolle `schiessstand`, `/etc/schiessstand/server.env` mit Port und Schlüsseln | Passwort der Datenbankrolle, HTTP-Adresse des Servers (`:8090`), Demo-Datenbank einspielen (ja, nur Paket vom Entwicklungsrechner) |
| 7/7 Komponenten | baut die Programme und richtet je Komponente einen systemd-Dienst ein | Stand-PC: Anzahl Stände auf diesem Rechner (1), ESP32-Schlüssel (Werksschlüssel der Firmware); Preisanzeige: Adresse (`:8091`); Wertmaschine: serieller Port (`/dev/ttyUSB0`), Protokoll (`rmiii-win`), Adresse (`:8092`) |

Auf dem Server-Rechner richtet das Skript außerdem zwei Hilfsdienste ein,
die Aufgaben mit root-Rechten für den Server erledigen:

- `schiessstand-update.path` – Updates aus der
  [Update-Kachel](08-verwaltung.md#update),
- `schiessstand-lanectl.path` – lokale Stand-PC-Dienste beim
  [Hinzufügen und Löschen von Ständen](08-verwaltung.md#stände-hinzufügen-und-löschen),
- mit https-Zugang zusätzlich `schiessstand-tlsctl.path` (Aufträge der
  [Zertifikatsverwaltung](08-verwaltung.md#zertifikatsverwaltung)) und
  `schiessstand-tls-renew.timer` (tägliche Zertifikatsprüfung).

**Schlüssel:** Beim ersten Server-Lauf erzeugt das Skript den
[Stand-PC-Schlüssel](10-kommunikation.md#stand-pc-schlüssel)
(`SCHIESSSTAND_STANDPC_PSK`) und den Schlüssel der Wertmaschine
(`SCHIESSSTAND_WERTMASCHINE_PSK`), beide in `/etc/schiessstand/server.env`.
Stand-PCs auf demselben Rechner bekommen den Stand-PC-Schlüssel automatisch.
Am Ende zeigt das Skript die Adressen der eingerichteten Dienste.

**Netzwerk (connman → NetworkManager):** Verwaltet connman das Netzwerk
(manche Desktop-Installationen), bietet das Skript zum Schluss an, auf
NetworkManager umzustellen (Vorgabe: nein). Es fragt nach der
kabelgebundenen Schnittstelle und nach **DHCP** oder **statischer IP**
(Adresse mit Präfix, Gateway, DNS; Vorgaben sind die aktuellen Werte).
Dasselbe geht später einzeln mit `sudo ./netzwerk-umstellen.sh`, auch ohne
Rückfragen, z. B.:

```bash
sudo ./netzwerk-umstellen.sh --iface enp1s0 --static 192.168.9.3/24 \
     --gateway 192.168.9.1 --dns 192.168.9.1 --yes
sudo ./netzwerk-umstellen.sh --iface enp1s0 --dhcp
./netzwerk-umstellen.sh --dry-run        # nur anzeigen, nichts ändern
```

Das Skript installiert `network-manager` und `network-manager-gnome` (Netzwerk-Symbol und Verbindungseditor auf dem Desktop), legt das Profil
`/etc/NetworkManager/system-connections/schiessstand-<Schnittstelle>.nmconnection`
an und kommentiert Einträge der Schnittstelle in `/etc/network/interfaces`
aus (Sicherung `.bak`). Umgeschaltet wird im Hintergrund – eine
SSH-Verbindung darf dabei abbrechen, bei geänderter Adresse neu verbinden.
Hat die Schnittstelle nach 60 Sekunden keine (bzw. nicht die gewünschte)
Adresse, schaltet der Rechner von selbst auf connman zurück. Das Ergebnis
steht in `/var/log/schiessstand-netzwerk.log`.

Ein erneuter Aufruf von `install.sh` aktualisiert eine bestehende
Installation; vorhandene Konfigurationen bleiben, wenn man das Überschreiben
verneint.

### Verteilte Installation

Normalerweise läuft alles auf dem Server-Rechner, auch die Stand-PCs (einer
je Stand, mit eigenem Dienst). Sollen Stand-PC, Preisanzeige oder
Wertmaschine auf einem eigenen Rechner laufen, dort ebenfalls
`sudo ./install.sh` ausführen und nur die gewünschte Komponente wählen. Das
Skript fragt dann nach:

| Frage | Woher |
|---|---|
| IP-Adresse und Port des Servers | `192.168.9.2`, `8090` |
| Passwort der Datenbankrolle `schiessstand` (Stand-PC, Preisanzeige) | bei der Server-Installation vergeben; steht in `SCHIESSSTAND_DSN` in `/etc/schiessstand/server.env` |
| Stand-PC-Schlüssel (Stand-PC) | `SCHIESSSTAND_STANDPC_PSK` in `/etc/schiessstand/server.env` des Servers |
| Wertmaschine-Schlüssel (Wertmaschine) | `SCHIESSSTAND_WERTMASCHINE_PSK` in derselben Datei |

Stand-PC und Preisanzeige greifen direkt auf die Datenbank zu. Dafür muss
PostgreSQL auf dem Server Verbindungen aus dem Netz annehmen (Debian 12,
PostgreSQL 15):

```bash
# /etc/postgresql/15/main/postgresql.conf
listen_addresses = '*'

# /etc/postgresql/15/main/pg_hba.conf  (Zeile anhängen)
host  schiessstand  schiessstand  192.168.9.0/24  scram-sha-256

sudo systemctl restart postgresql
```

## Nach der Installation

### Dienste prüfen

```bash
systemctl list-units 'schiessstand-*'       # alle Dienste der Anlage
sudo journalctl -u schiessstand-server -f   # Protokoll eines Dienstes
```

**Fehlermeldungen im Browser:** „Keine Verbindung zum Server – bitte erneut
versuchen“ heißt, die Anfrage hat den Server nicht erreicht (Netz,
Neustart). „Interner Fehler bei …“ ist ein Programmfehler; Anfrage und
Code-Stelle stehen dann im Protokoll:

```bash
sudo journalctl -u schiessstand-server --since today | grep -A30 PANIC
```

| Dienst | Aufgabe |
|---|---|
| `schiessstand-server` | Verwaltung, Datenbankzugriff, REST-API |
| `schiessstand-standpc` | Stand-PC für Stand 1 (`standpc/config.json`) |
| `schiessstand-standpc-laneNN` | Stand-PC für Stand NN (`standpc/config-laneNN.json`) |
| `schiessstand-preisanzeige` | Anzeige-Bildschirme und Ergebnislisten |
| `schiessstand-wertmaschine` | Anbindung der Disag-Wertmaschine |
| `schiessstand-update.path` | wartet auf Update-Aufträge der Update-Kachel |
| `schiessstand-lanectl.path` | wartet auf Aufträge zum Anlegen/Löschen lokaler Stand-PC-Dienste und zum Ein-/Ausschalten von Diensten (Einstellungen → Dienste) |
| `postgresql` | Datenbank |

### Erreichbarkeit der Dienste

Adressen bei einer Installation nach dem IP-Schema, alles auf dem
Server-Rechner 192.168.9.2:

| Dienst | Adresse / Port | Wer verbindet sich | Aufruf |
|---|---|---|---|
| **Server** (Verwaltung) | TCP **8090** | Browser, Stand-PCs, Wertmaschine | `http://192.168.9.2:8090` |
| **Stand-PC Stand N** – Anzeige | TCP **9000 + N** | Tablet/Browser am Stand, Server | `http://192.168.9.2:9001` (Stand 1), `…:9005` (Stand 5) |
| **Stand-PC Stand N** – Admin-Oberfläche | TCP 9000 + N, Pfad `/admin` | Browser | `http://192.168.9.2:9005/admin` |
| **Stand-PC Stand N** – Messplatine | TCP **9200 + N** | Messplatine über WLAN (sie verbindet sich hierher) | – |
| **Preisanzeige** | TCP **8091** | Anzeige-Bildschirme | `http://192.168.9.2:8091/anzeige/<id>` |
| **Wertmaschine** | TCP **8092** (auf dem Rechner an der Wertmaschine) | Browser an der Wertmaschine | `http://<Rechner>:8092` |
| **PostgreSQL** | TCP **5432** | Server; Stand-PCs und Preisanzeige auf anderen Rechnern (siehe oben) | – |
| Serial-to-Ethernet-Adapter Stand N | 192.168.9.(70 + N), TCP **1000** | der Stand-PC verbindet sich zum Adapter | Web-Oberfläche des Adapters |
| CUPS (optional) | TCP 631, nur lokal | Einrichtung der Drucker | `http://localhost:631` |

Ausgehende Verbindungen des Server-Rechners: GitHub (HTTPS 443) für Update
und Firmware, optional die [Online-Anzeige](11-online.md) (HTTPS 443), eine
Meyton-Datenbank (TCP 3306) und der Mailserver (SMTP).

Prüfen, ob alle Dienste lauschen:

```bash
sudo ss -ltnp | grep -E ':(8090|8091|8092|5432|90[0-9][0-9]|92[0-9][0-9]) '
curl -s http://localhost:8090/api/lanes | head -c 200
```

Eine Übersicht aller Verbindungen zeigt das Diagramm in
[Kapitel 10](10-kommunikation.md) (auch als `docs/kommunikation.drawio`).

### https-Zugang (nginx)

Optional stellt nginx die Oberflächen zusätzlich verschlüsselt bereit
(`sudo ./install.sh -nginx`, bei `-all` immer, oder einzeln
`sudo ./nginx-einrichten.sh`). Die bisherigen http-Ports bleiben
unverändert – Stand-PCs, Messplatinen, Wertmaschine und Apps sprechen
weiter direkt miteinander, nginx ist nur ein zusätzlicher Zugang für
Browser.

nginx belegt nur die Ports **443** (https) und **80** (http, ohne
Umleitung auf https); die Dienste unterscheiden sich am Pfad:

| Dienst | Adresse | leitet weiter auf |
|---|---|---|
| Server | `https://192.168.9.2/` | 8090 |
| Stand-PC Stand N | `https://192.168.9.2/stand01/` … `/stand19/` (zweistellig; `/stand3` wird auf `/stand03/` umgeleitet) | 9000 + N |
| Preisanzeige | `https://192.168.9.2/preisanzeige/` | 8091 |
| Wertmaschine 1, 2, … | `/wertmaschine/`, `/wertmaschine2/`, … | 8092, 8093, … |

Die Oberflächen von Stand-PC und Wertmaschine verwenden relative Adressen
und laufen so unter dem Pfad wie direkt am Port; die Preisanzeige erhält
ihr Präfix von nginx (`X-Forwarded-Prefix`). Die Admin-Anmeldung am
Stand-PC gilt nur für den jeweiligen Stand (Cookie-Pfad `/standNN/admin`).

**Zertifikate** (`/etc/schiessstand/tls`): Das Skript legt eine eigene
Zertifizierungsstelle der Anlage an (CA, 10 Jahre gültig) und stellt damit
das Server-Zertifikat aus (825 Tage, der Höchstwert für Apple-Geräte). Es
gilt für den Rechnernamen, `localhost` und alle IPv4-Adressen des Rechners.
Ein täglicher Timer stellt es 60 Tage vor Ablauf oder nach einer
Adressänderung neu aus; die CA bleibt dabei gleich. Laufzeiten, Erneuern
und Download: Kachel [Zertifikatsverwaltung](08-verwaltung.md#zertifikatsverwaltung).

**Browser und selbst signierte Zertifikate:** Ohne installierte CA zeigt
jeder Browser zunächst eine ganzseitige Warnung (Chrome/Edge: „Dies ist
keine sichere Verbindung“ → Erweitert → Weiter; Firefox: „Risiko
akzeptieren“, wird dauerhaft gemerkt; Safari: „Details → Website
besuchen“). Da alle Dienste unter derselben Adresse laufen, genügt das
einmal pro Gerät (Chrome/Edge fragen nach einiger Zeit erneut). Bequemer
und ohne Warnung: das CA-Zertifikat einmal auf jedem Gerät installieren:
`http://192.168.9.2/ca.crt` (Anleitungen je Gerät in der
Zertifikatsverwaltung). Die Android-Apps vertrauen von Haus aus keiner selbst
installierten CA und nutzen weiter die http-Adressen.

Neue Stände bekommen ihren Pfad beim
[Hinzufügen](08-verwaltung.md#stände-hinzufügen-und-löschen) automatisch,
ebenso bei jedem Update. Weitere Aufrufe: `sudo ./nginx-einrichten.sh
--refresh` (Konfiguration neu erzeugen), `--dry-run` (nur anzeigen),
`--remove` (Weiterleitungen entfernen, Zertifikate bleiben).

Hinter nginx steht im [Protokoll](08-verwaltung.md#protokoll) weiterhin die
Adresse des Geräts (`X-Real-IP`, nur bei Anfragen von nginx ausgewertet).

### Erste Schritte in der Oberfläche

1. `http://192.168.9.2:8090` öffnen. Bei einer neuen Datenbank haben die
   Rollen noch **keine Passwörter**: unten rechts auf die Rolle klicken,
   **Admin** wählen, dann in der [Benutzerverwaltung](08-verwaltung.md#benutzerverwaltung)
   Passwörter für Admin (und je nach Bedarf Entwickler, Revisor, Anwender)
   setzen.
2. [Einstellungen](08-verwaltung.md#einstellungen) → **Admin-Passwort
   (Stand-PC)**: Passwort setzen und an alle Stände senden. Vorher ist die
   Admin-Oberfläche der Stand-PCs gesperrt.
3. Einstellungen → **Schießstände**: Die Stände dieses Rechners sind
   angelegt und melden sich (grüner Punkt), sobald ihr Dienst läuft. Weitere
   Stände dort hinzufügen.
4. [Import/Export](08-verwaltung.md#importexport): ein erstes Backup
   anlegen.

Eine neue Datenbank enthält schon die **Sportklassen** und die
**Disziplinen** nach DSB 1.10, 1.11, 2.10 und 2.11 (LG/LP-20, -40,
Auflage), auf jeder Anlage mit denselben internen Kennungen.
Ergebnisse, Wettkämpfe und Preisschießen lassen sich dadurch per
Import/Export zwischen Anlagen übertragen. Sportklassen deshalb auf einer
neuen Anlage nicht zusätzlich per CSV importieren, wenn später Daten
übertragen werden sollen.

## Stände einrichten

Jeder Stand besteht aus einer **Messplatine** (ESP32 im Kugelfang), einem
**Stand-PC** (Programm, normalerweise als Dienst auf dem Server) und einer
**Anzeige** (Tablet mit Standanzeige-App oder Browser). Die Messplatine
erreicht ihren Stand-PC auf einem von drei Wegen:

| Anbindung | Messplatine | Stand-PC | Einsatz |
|---|---|---|---|
| **WLAN** (Standard) | verbindet sich als TCP-Client zu 192.168.9.2:9200 + N | `"transport": "tcp"` | WLAN am Stand vorhanden |
| **WLAN, Stand-PC verbindet sich** (ab Firmware 4.30.0) | wartet als TCP-Server auf Port 1000 (`TCPMODE=SERVER`) | `"transport": "tcp"` mit `"tcp_dial": "192.168.9.(20 + N):1000"`, siehe [WLAN-Server-Modus](07-technik.md#wlan-server-modus-stand-pc-verbindet-sich) | Standanzeige-App mit eingebautem Stand-PC, Tablet ohne feste Adresse |
| **Serial-to-Ethernet-Adapter** | sendet über einen eigenen UART an den Adapter (`TRANSPORTMODE=SERIAL` oder `HYBRID`) | `"transport": "adapter"` bzw. `"tcp+adapter"`, verbindet sich zum Adapter 192.168.9.(70 + N):1000 | kein oder unzuverlässiges WLAN, Netzwerkkabel vorhanden |
| **USB-Kabel** | USB-Konsole, 115200 Baud | `"transport": "serial"` auf einem Rechner direkt am Stand | Einzelstand, Test |

### Stand anlegen

- Bei der Installation: `install.sh` fragt nach der Anzahl der Stände auf
  diesem Rechner und richtet Stand 1 … N mit WLAN-Anbindung ein.
- Später: [Einstellungen](08-verwaltung.md#stände-hinzufügen-und-löschen) →
  Schießstände → **Stand hinzufügen**, mit „Lokalen Stand-PC auf diesem
  Rechner einrichten“ und der gewünschten Anbindung (die Adapter-Adresse ist
  nach dem Schema vorbelegt).
- Von Hand auf der Kommandozeile:
  `standpc/create-lane.sh --lane 5 --install` (WLAN) bzw.
  `standpc/create-lane.sh --lane 5 --adapter auto --install` (Adapter
  192.168.9.75:1000).

### Firmware erstmalig aufspielen

Eine neue Messplatine bekommt die Firmware einmal per USB. Danach geht jedes
weitere Update über die [Firmware-Kachel](08-verwaltung.md#update) (OTA, ab
Firmware 4.24.0 auf dem Gerät).

Der Quelltext der aktuellen Firmware (Version **4.27.0**) liegt in
`standpc/firmware/`. Gebaut wird mit PlatformIO; die Werkzeuge (einige
hundert MB) lädt PlatformIO beim ersten Bau aus dem Internet.

```bash
# einmalig: PlatformIO installieren
python3 -m venv ~/pio && ~/pio/bin/pip install platformio

# Projektordner aus standpc/firmware zusammenstellen
mkdir -p ~/fw/src ~/fw/include
cp ~/standpc/firmware/platformio.ini ~/fw/
cp ~/standpc/firmware/schiessstand_firmware.ino ~/fw/src/
cp ~/standpc/firmware/board_layout.h ~/standpc/firmware/shot_locator.h ~/fw/include/

# Platine per USB anschließen, bauen und aufspielen
cd ~/fw && ~/pio/bin/pio run -t upload --upload-port /dev/ttyUSB0
```

- Die Firmware ist für das **Platinenlayout 1.0** voreingestellt
  (`BOARD_LAYOUT` in `board_layout.h`). Für eine Platine mit Layout 0.9 in
  `platformio.ini` die Zeile `build_flags = -DBOARD_LAYOUT=BOARD_LAYOUT_0_9`
  ergänzen.
- Die Plattform ist in `platformio.ini` bewusst auf eine feste Version
  gesetzt (Arduino-ESP32 3.3.11); mit neueren Versionen baut die Firmware
  nicht.
- Nach dem Aufspielen startet die Platine mit den Werkseinstellungen
  (siehe unten); WLAN ist noch aus.

### Messplatine per USB einrichten

Alle Einstellungen der Platine werden über Textbefehle gesetzt und
dauerhaft gespeichert (sie überstehen Neustart und Firmware-Update). Über
USB braucht es dafür keinen Schlüssel.

1. Platine per USB-Kabel an einen Rechner anschließen. Sie erscheint unter
   Linux als `/dev/ttyUSB0` (USB-Seriell-Chip CP210x oder CH340, Treiber
   sind im Linux-Kernel enthalten; unter Windows ggf. den Treiber des
   Herstellers installieren und die COM-Nummer im Gerätemanager ablesen).
   Der Benutzer braucht die Gruppe `dialout` (`sudo usermod -aG dialout
   $USER`, danach neu anmelden).
2. Serielle Konsole öffnen, **115200 Baud, 8N1**:

   ```bash
   picocom -b 115200 /dev/ttyUSB0      # beenden mit Strg+A, Strg+X
   ```

   Unter Windows z. B. PuTTY (Verbindungsart „Serial“). Die Platine schreibt
   jedes eingegebene Zeichen zurück; jede Zeile mit Enter abschließen.
3. Nützliche Befehle zum Nachsehen:

   | Befehl | Zeigt |
   |---|---|
   | `HELP` | alle Befehle und Parameter (nur über USB) |
   | `STATUS` | Firmware-Version (`version`), Platinenlayout (`board`), Standnummer, Anbindung (`transport`) |
   | `SHOWNET` | Netzwerkeinstellungen und aktuellen WLAN-/TCP-Zustand (`wifi_ip`, `tcp_connected`) |
   | `SHOWSET` | alle gespeicherten Werte (alles andere läuft mit dem Werkswert) |

**Werkseinstellungen** (frisch geflasht oder nach `FACTORY`): `LANE` 1,
`HOST` 192.168.9.2, `PORT` 9201, feste IP (`STATIC` 1) 192.168.9.21,
`SUBNET` 255.255.255.0, `GW` 192.168.9.1, `TRANSPORTMODE` WLAN, keine SSID
(WLAN aus). Sie passen damit zu **Stand 1** nach dem IP-Schema.

#### Sicherheitsnetz für Netzwerkänderungen

Änderungen an `SSID`, `PASS`, `HOST`, `PORT`, `STATIC`, `IP`, `GW`,
`SUBNET`, `DNS`, `TRANSPORTMODE` und `LINKBAUD` wirken erst nach `REBOOT`.
Nach diesem Neustart bleiben **3 Minuten**, um die neue Einstellung mit
`NET CONFIRM` zu bestätigen – sonst stellt die Platine die vorherige
Einstellung wieder her und startet neu. So kann man sich nicht dauerhaft
aussperren. Bestätigen geht über die USB-Konsole oder in der
Admin-Oberfläche des Stand-PCs (Reiter **Netzwerk** → **Bestätigen**).
`NET STATUS` zeigt die verbleibende Zeit.

### Stand über WLAN

Für **Stand N** (Beispielwerte Stand 5) in der USB-Konsole eingeben:

```
SET SSID=Vereins-WLAN
SET PASS=geheimes-Passwort
SET LANE=5
SET IP=192.168.9.25
SET PORT=9205
SHOWNET
REBOOT
```

| Befehl | Wert für Stand N | Hinweis |
|---|---|---|
| `SET SSID=…`, `SET PASS=…` | Name und Passwort des WLANs | Groß-/Kleinschreibung zählt; der Wert darf nicht auf „Leerzeichen # Ziffern“ enden |
| `SET LANE=…` | N | Standnummer |
| `SET IP=…` | 192.168.9.(20 + N) | feste Adresse der Platine; für DHCP stattdessen `SET STATIC=0` |
| `SET PORT=…` | 9200 + N | Port des Stand-PCs dieses Stands |
| `SET HOST=…` | 192.168.9.2 (Werkswert) | nur ändern, wenn der Stand-PC auf einem anderen Rechner läuft |
| `SET GW=…`, `SET SUBNET=…` | 192.168.9.1, 255.255.255.0 (Werkswerte) | nur bei abweichendem Netz |

Nach dem `REBOOT` (innerhalb von 3 Minuten):

```
SHOWNET          → "wifi_ip":"192.168.9.25", "tcp_connected":true
NET CONFIRM
```

Steht `tcp_connected` auf `false`, läuft der Stand-PC dieses Stands nicht
oder Port/Host stimmen nicht; dann nicht bestätigen, die Platine kehrt nach
3 Minuten von selbst zur vorherigen Einstellung zurück.

Am Stand-PC ist für WLAN nichts einzustellen (`"transport": "tcp"` ist die
Vorgabe). Die Admin-Oberfläche des Stand-PCs
(`http://192.168.9.2:9000+N/admin`) zeigt in der Übersicht, dass die
Messplatine verbunden ist. Spätere Änderungen an den Netzwerkwerten gehen
auch dort im Reiter **Netzwerk**.

### Stand über Serial-to-Ethernet-Adapter

Die Messplatine sendet dabei über einen zweiten UART an einen
Serial-to-Ethernet-Adapter (Firmware ab 4.23). Der Stand-PC verbindet sich
als TCP-Client zum Adapter. Details zum Betrieb:
[Anbindung über Serial-to-Ethernet-Adapter](07-technik.md#anbindung-über-serial-to-ethernet-adapter).

**1. Verkabeln** (3,3-V-Pegel):

| Messplatine (ESP32) | Adapter |
|---|---|
| GPIO33 (TX) | RX |
| GPIO32 (RX) | TX |
| GND | GND |

**2. Adapter einstellen** (über dessen Web-Oberfläche):

| Einstellung | Wert für Stand N |
|---|---|
| IP-Adresse | 192.168.9.(70 + N), z. B. 192.168.9.75 für Stand 5 (fest, kein DHCP) |
| Subnetzmaske / Gateway | 255.255.255.0 / 192.168.9.1 |
| Betriebsart | **TCP-Server**, Port **1000** |
| Serielle Schnittstelle | 115200 Baud, 8N1, keine Flusskontrolle |
| Registrier-/Heartbeat-Pakete, Modbus | aus |
| Web-Oberfläche | Passwort setzen |

**3. Stand-PC einstellen:** in den
[Einstellungen](08-verwaltung.md#einstellungen) → **Schießstände**, Zeile
**Messrahmen** des Stands: „WLAN + Adapter“ bzw. „nur Adapter“ wählen,
**Schema** (trägt 192.168.9.(70 + N):1000 ein), **Setzen**. Bei einem neuen
Stand geht das direkt beim Hinzufügen. Alternativ in der Admin-Oberfläche
des Stand-PCs (Netzwerk → Anbindung an diesen Stand-PC).

**4. Messplatine umstellen** – am einfachsten in der Admin-Oberfläche des
Stand-PCs (Netzwerk → **Übertragungsweg Messrahmen ↔ Stand-PC**, Ziel wählen,
**Automatisch umschalten**; Ablauf siehe
[Technik](07-technik.md)). Das setzt voraus, dass der Stand-PC das Gerät schon
erreicht (z.B. per WLAN). Von Hand über die USB-Konsole:

- **Stand mit WLAN** – zuerst beide Wege parallel:

  ```
  SET TRANSPORTMODE=HYBRID
  REBOOT
  NET CONFIRM            (nach dem Neustart, wenn SHOWNET "link_host_ok":1 zeigt)
  ```

  Optional danach WLAN abschalten: `SET TRANSPORTMODE=SERIAL`, `REBOOT`,
  und **über den Adapter** bestätigen (Admin-Oberfläche des Stand-PCs →
  Netzwerk → **Bestätigen**). Danach den Stand-PC auf „nur Adapter“
  umstellen.
- **Stand ohne WLAN** – Stand-PC vorher auf „nur Adapter“ stellen (Schritt
  3), dann:

  ```
  SET LANE=5
  SET TRANSPORTMODE=SERIAL
  REBOOT
  ```

  Nach dem Neustart innerhalb von 3 Minuten in der Admin-Oberfläche des
  Stand-PCs **Bestätigen** – das beweist zugleich, dass der Weg über den
  Adapter funktioniert.

Der Stand-PC quittiert alle 30 Sekunden ein Lebenszeichen der Platine; die
Admin-Oberfläche zeigt „Adapter …: verbunden“.

### Stand über USB-Kabel

Der Stand-PC läuft auf einem Rechner direkt am Stand, die Platine hängt per
USB daran. In seiner Konfiguration (`standpc/config.json`):

```json
"transport": "serial",
"serial_port": "/dev/ttyUSB0",
"baud_rate": 115200
```

Danach `sudo systemctl restart schiessstand-standpc`. Der Dienstbenutzer
ist durch `install.sh` bereits in der Gruppe `dialout`. Mit
`"transport": "both"` nimmt der Stand-PC zusätzlich eine WLAN-Verbindung
an.

### Schlüssel der Messplatinen

Die Verbindung Messplatine ↔ Stand-PC über WLAN und Adapter ist signiert.
Ab Werk nutzen alle Platinen denselben Schlüssel, und `install.sh` schlägt
genau diesen für die Stand-PCs vor (`esp32_psk_hex`) – es ist also nichts
zu tun.

Eigener Schlüssel für die Anlage (empfohlen, wenn das Netz nicht
abgeschlossen ist):

1. Schlüssel erzeugen: `openssl rand -hex 32`
2. An jeder Platine in der USB-Konsole: `SET PSK=<64 Hex-Zeichen>`
3. In jeder Stand-PC-Konfiguration `"esp32_psk_hex": "<derselbe Wert>"`
   eintragen und den Dienst neu starten.

Passen die Schlüssel nicht zusammen, verwirft der Stand-PC die Telegramme
(Protokoll des Dienstes: „TCP: Signatur ungueltig, Zeile verworfen“).

### Kalibrieren

Sitzt die Platine im Kugelfang und ist verbunden, wird jeder Stand einmal
kalibriert (Admin-Oberfläche des Stand-PCs bzw. Simulator), siehe
[Kapitel 7](07-technik.md).

## Tablets und Anzeige-Bildschirme

- **Tablet am Stand:** [Standanzeige-App](09-apps.md#standanzeige-app)
  installieren und als Adresse den Stand-PC angeben, z. B.
  `192.168.9.2:9005` für Stand 5. Tablet-Adresse nach Schema:
  192.168.9.(120 + N). Alternativ genügt ein Browser mit
  `http://192.168.9.2:9005`.
- **Anzeige-Bildschirm:** Browser im Vollbild auf
  `http://192.168.9.2:8091/anzeige/<id>`; was angezeigt wird, stellt die
  Seite [Anzeigen](06-ergebnisse.md#anzeigen) ein.
- **Mini-PC am Stand mit Nummernpad:** siehe unten.

### Mini-PC am Stand (Kiosk)

Ein Debian-Rechner am Stand kann nach dem Einschalten ohne Anmeldung und
ohne Maus direkt die Schützenanzeige seines Stands zeigen. Bedient wird sie
dann mit einem Nummernpad (siehe
[Bedienung per Nummernpad](02-standbetrieb.md#bedienung-per-nummernpad)).
Das Skript `standpc/kiosk/install-kiosk.sh` steht für sich allein und
wird nur auf den Mini-PC kopiert:

```bash
sudo ./install-kiosk.sh --stand 3                         # http://192.168.9.2:9003
sudo ./install-kiosk.sh --stand 3 --server 192.168.9.2
sudo ./install-kiosk.sh --stand 3 --https                 # https://192.168.9.2/stand03/
sudo ./install-kiosk.sh --url http://192.168.9.2:9003     # Adresse direkt
sudo reboot
```

Was das Skript einrichtet:

- Pakete `xserver-xorg`, `xinit`, `numlockx`, `matchbox-window-manager`,
  `chromium` (ohne Desktop), Benutzer `anzeige` mit automatischer
  Anmeldung auf der ersten Konsole.
- Chromium im Vollbild (`--kiosk`), ohne Mauszeiger, NumLock an,
  Bildschirmschoner und Abschalten des Bildschirms aus.
- Der Browser startet erst, wenn der Stand-PC antwortet (der Server darf
  später hochfahren), und nach einem Absturz von selbst neu.
- Ist ein Desktop installiert, startet der Rechner künftig ohne
  grafische Anmeldung.
- Mit `--https` (bzw. einer `https://`-Adresse) holt das Skript das
  CA-Zertifikat vom Server (`http://<server>/ca.crt`) und installiert es für
  Chromium und das System – die Anzeige läuft dann ohne Zertifikatswarnung.
  Nach einem [Erneuern der CA](08-verwaltung.md#zertifikatsverwaltung) das
  Skript erneut aufrufen.

Die Adresse steht in `/etc/schiessstand-kiosk.conf` und kann dort geändert
werden (wirkt nach Neustart). Zur Wartung öffnet **Strg+Alt+F2** eine
Textkonsole zum Anmelden, **Strg+Alt+F1** führt zurück zur Anzeige.
`sudo ./install-kiosk.sh --remove` nimmt automatische Anmeldung und
Kiosk-Start wieder heraus.

## Aktualisieren

- Über die [Update-Kachel](08-verwaltung.md#update): sichert Datenbank und
  Programme, installiert die gewählte Version und erlaubt die Rückkehr.
- Von Hand: neues Paket holen und `sudo ./install.sh` erneut ausführen
  (bestehende Konfiguration nicht überschreiben lassen).
- Firmware der Messplatinen: Firmware-Kachel (OTA).

## Fehlersuche

| Beobachtung | Ursache / Abhilfe |
|---|---|
| Seite `http://192.168.9.2:8090` nicht erreichbar | `systemctl status schiessstand-server`; Adresse in `SCHIESSSTAND_LISTEN` (`/etc/schiessstand/server.env`); Firewall |
| Stand bleibt grau in den Einstellungen | Stand-PC-Dienst läuft nicht (`systemctl status schiessstand-standpc-laneNN`) oder Server-Schlüssel fehlt/falsch (Einstellungen → Schießstände zeigt in der Messrahmen-Zeile „abgelehnt“) |
| Stand-PC-Protokoll: „TCP: Signatur ungueltig, Zeile verworfen“ | ESP32-Schlüssel von Platine und Stand-PC verschieden, siehe [Schlüssel der Messplatinen](#schlüssel-der-messplatinen) |
| Server lehnt Stand-PC ab: „Signatur abgelaufen“ | Uhrzeit der Rechner prüfen (`timedatectl`) |
| `SHOWNET` zeigt `"wifi_ip":"none"` | SSID/Passwort falsch (Groß-/Kleinschreibung) oder WLAN außer Reichweite; ohne `NET CONFIRM` kehrt die Platine nach 3 Minuten zurück |
| `"tcp_connected":false` bei WLAN | `PORT` nicht 9200 + N, `HOST` falsch, oder der Stand-PC des Stands läuft nicht |
| Adapter: keine Lebenszeichen | Verkabelung TX/RX vertauscht, Baudrate, Adapter nicht im TCP-Server-Modus oder falsche Adresse im Stand-PC |
| `permission denied /dev/ttyUSB0` | Benutzer nicht in der Gruppe `dialout`, neu anmelden |
| Drucken geht nicht | `cups` installiert und Drucker eingerichtet? `lpstat -e` muss den Drucker zeigen |
| Stand-PC auf eigenem Rechner schreibt keine Schüsse in die Datenbank | PostgreSQL nimmt keine Verbindungen aus dem Netz an, siehe [Verteilte Installation](#verteilte-installation) |
