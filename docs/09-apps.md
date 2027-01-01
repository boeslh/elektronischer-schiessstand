# 9. Apps

## Standanzeige-App

Die Standanzeige gibt es zusätzlich als App für Android-Tablets und -Handys
sowie für Linux- und Windows-Rechner (siehe [Linux und Windows](#linux-und-windows)).
Sie zeigt dasselbe wie die Anzeige im Browser des Stand-PC (siehe
[Anzeige am Stand](02-standbetrieb.md#anzeige-am-stand)), ist aber auf den
Dauerbetrieb am Stand ausgelegt:

- **Vollbild** ohne Status- und Navigationsleiste; der Bildschirm bleibt an.
- **Stabile Verbindung:** Die App überwacht die Live-Verbindung zum Stand-PC
  selbst, baut sie bei Störungen neu auf und gleicht ihren Stand regelmäßig
  ab.
- **Quer- und Hochformat:** im Querformat Scheibe links und Ergebnisse
  rechts, im Hochformat Scheibe oben und Ergebnisse darunter.
- Alle Menüs wie im Browser: Umschalter Probe | Wertung, Preisschießen,
  Stand freigeben (🚪), Ergebnis mitnehmen, Disziplin, Zoom, dazu das Schloss
  für die gesperrte Bedienung, die Schießzeit rechts unten und die Anzeige
  des Stechschusses. Den Testmodus (Schuss per Klick) gibt es in der App
  nicht.

![Standanzeige-App auf einem Tablet (quer)](bilder/app-tablet.png)

![Standanzeige-App auf einem Handy (hoch)](bilder/app-handy.png)

### Einrichtung

Beim ersten Start fragt die App nach der Adresse des Stand-PC – dieselbe,
unter der die Anzeige im Browser läuft (z. B. `192.168.9.2:9004` für
Stand 4). „Verbindung testen“ zeigt, welcher Stand antwortet. Die
**Skalierung** vergrößert Schrift und Bedienelemente auf diesem Gerät.

Später erreicht man die Einstellungen über einen **langen Druck auf die
Standnummer** oben rechts. Dort lässt sich die App auch beenden; die
Zurück-Taste beendet die Anzeige bewusst nicht.

![Einstellungen der App](bilder/app-einstellungen.png)

### Eingebauter Stand-PC

Mit **Eingebauter Stand-PC (ohne Server)** übernimmt die App selbst die
Aufgaben des Stand-PC: Die Messplatine verbindet sich direkt mit dem Tablet,
und die Anzeige läuft ohne Server und ohne separaten Rechner. Einzustellen
sind:

- **Standnummer** und **Port für den ESP32**,
- **Schlüssel der Anlage** (optional, wie `esp32_psk_hex` der Stand-PCs),
- **Serial-to-Ethernet-Adapter** (optional, siehe
  [Anbindung über Adapter](07-technik.md#anbindung-über-serial-to-ethernet-adapter)),
- **Messrahmen anwählen** (optional, Firmware ab 4.30.0): IP und
  `LISTENPORT` der Platine im
  [WLAN-Server-Modus](07-technik.md#wlan-server-modus-stand-pc-verbindet-sich),
  z. B. `192.168.9.25:1000`.

Mit **Messrahmen anwählen** verbindet sich das Tablet selbst zur Platine; an
der Platine ist dann nur einmal `TCPMODE=SERVER` einzustellen (am einfachsten
über die automatische Umschaltung eines Stand-PCs), und das Tablet braucht
keine feste Adresse. Ohne diesen Eintrag zeigt die Seite die Adresse des
Tablets und die Befehle, mit denen die Messplatine darauf umgestellt wird
(`SET HOST`, `SET PORT`); das Tablet braucht dafür eine feste Adresse im
WLAN. Jeder Durchgang wird mit Disziplin
und Zeitpunkt auf dem Tablet gespeichert. Später übernimmt der Server die
Durchgänge über [Standaktion → Lokale Durchgänge importieren](02-standbetrieb.md#standaktion);
dort lassen sich unter „Disziplinen übertragen“ auch weitere Disziplinen auf
das Tablet schicken.

### Linux und Windows

Dieselbe App läuft auch auf Linux- und Windows-Rechnern, z. B. auf einem
Mini-PC mit Bildschirm am Stand. Bedienung, Einstellungen und der eingebaute
Stand-PC sind wie unter Android; der eingebaute Stand-PC (`standpc` bzw.
`standpc.exe`) liegt neben dem Programm und wird von der App gestartet,
nach einem Absturz neu gestartet und beim Schließen des Fensters beendet.

- **Linux:** Archiv `Standanzeige_…_linux-x64.tar.gz` entpacken und
  `Standanzeige/standanzeige` starten (braucht GTK 3, bei jedem Desktop
  vorhanden).
- **Windows:** ZIP `Standanzeige_…_windows-x64.zip` entpacken und
  `standanzeige.exe` starten. Beim ersten Start mit eingebautem Stand-PC fragt
  die Windows-Firewall nach dem Netzwerkzugriff für `standpc.exe` – für
  private Netzwerke erlauben.
- **Vollbild:** Start mit `--vollbild` (Kiosk-Betrieb), **F11** schaltet um.

Daten und Protokoll des eingebauten Stand-PC liegen unter
`~/.local/share/standanzeige/standpc` (Linux) bzw.
`%APPDATA%\Standanzeige\standpc` (Windows).

Gebaut wird mit `standanzeige/build-linux.sh` (unter Linux) bzw.
`standanzeige/build-windows.ps1` (unter Windows mit Visual Studio 2022
„Desktopentwicklung mit C++“ und Go); die Ergebnisse landen in
`standanzeige/Versionen/`.

## App „My Shootings“

„My Shootings“ ist eine Android-App, in der Schützen ihre Ergebnisse sammeln
und auswerten. Ergebnisse dieser Anlage werden per QR-Code übernommen:

1. Am Stand über 📤 → **QR-Code für die App** den Code anzeigen
   (siehe [Ergebnis mitnehmen](02-standbetrieb.md#ergebnis-mitnehmen)),
   oder später am Server: in den **Ergebnissen** (Liste und aufgeklappte
   Zeile), bei den **Vereinsabenden** und in der **grafischen Ansicht** über
   **📱 QR**; außerdem steht der Code am Ende jedes Einzelergebnis-PDFs
   (Download, E-Mail und Ausdruck).
2. In der App den QR-Scanner öffnen und den Code scannen.
3. Die App zeigt Name, Disziplin, Datum, Schusszahl und Ringe; mit
   **Übernehmen** wird das Ergebnis mit allen Serien und der Trefferlage
   jedes Schusses gespeichert.

Der QR-Code enthält bis zu 60 Schüsse mit Koordinaten (0,1 mm genau),
Zehntelwerten, Innenzehnern und bestem Teiler. Wird dasselbe Ergebnis ein
zweites Mal gescannt, ersetzt die App den vorhandenen Eintrag (egal ob vom Stand, vom Bildschirm oder vom PDF). Ergebnisse mit mehr als 60
Wertungsschüssen haben keinen QR-Code, das PDF erscheint dann ohne.
