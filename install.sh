#!/usr/bin/env bash
# ============================================================================
# install.sh – interaktive Gesamtinstallation des elektronischen Schiessstand-
# Systems auf einem frischen Debian 12 ("Bookworm") Rechner.
#
# Wird aus dem entpackten Archiv von package.sh heraus ausgefuehrt (dieses
# Verzeichnis muss server/, standpc/, preisanzeige/, wertmaschine/ und
# db-backups/demodb1.dump enthalten):
#
#   sudo ./install.sh
#
# Fragt nacheinander, welche Komponenten installiert werden sollen (Server,
# StandPC, Preisanzeige/Display-Server, Wertmaschine), legt bei Bedarf den
# Systembenutzer an, baut die Binaries und richtet je Komponente einen
# systemd-Service ein (wiederverwendet die bestehenden
# <komponente>/install-service.sh-Skripte).
#
# Nicht-interaktive Nutzung einzelner Komponenten weiterhin ueber die
# jeweiligen <komponente>/install-service.sh moeglich - dieses Skript ist der
# gefuehrte Weg fuer eine komplette Neuinstallation.
# ============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
GO_VERSION="1.26.4"

# --auto-update: ohne Rueckfragen nur die bereits installierten Komponenten
# aktualisieren, jeweils mit den Vorgaben (bestehende Konfiguration bleibt) -
# fuer den Update-Dienst der Update-Kachel (update/schiessstand-update.sh).
# --user U: Systembenutzer der Dienste (sonst Rueckfrage, Vorgabe myshoot).
# -all / --all: alle Komponenten installieren (Server, StandPC, Preisanzeige,
#   Wertmaschine) und - falls connman das Netz verwaltet - auf
#   NetworkManager umstellen (netzwerk-umstellen.sh).
# -y / --yes: keine Rueckfragen, ueberall die Vorgabe; die Netzwerk-
#   Umstellung (mit -all) setzt dann 192.168.9.3/24, Gateway und DNS
#   192.168.9.1 (Vorgaben ueberschreibbar mit NET_ADDR/NET_GW/NET_DNS).
#   Pakete werden ohne debconf-/Konfigurationsdatei-Rueckfragen installiert
#   (vorhandene Konfigurationsdateien bleiben), die Datenbank mit den
#   Vorgaben eingerichtet.
#   Beispiel Komplettinstallation ohne Rueckfragen: sudo ./install.sh -all -y
# -nginx / --nginx: https-Zugang einrichten (nginx mit eigener
#   Zertifizierungsstelle, siehe nginx-einrichten.sh): alles über 80/443,
#   Stand-PCs unter /standNN/, /preisanzeige/, /wertmaschine/. Mit
#   -all immer dabei; ein bestehender Zugang wird bei jedem Lauf (auch
#   --auto-update) an die installierten Dienste angepasst.
# -dbpass PASSWORT / --dbpass PASSWORT: Passwort der Datenbankrolle
#   'schiessstand' ohne Rueckfrage setzen - bei einer bestehenden Anlage
#   auch zum Aendern (PostgreSQL, server.env, Preisanzeige- und Stand-PC-
#   Konfigurationen). Erlaubt: Buchstaben, Ziffern und . _ ~ - (mind. 8).
AUTO_UPDATE=false
INSTALL_ALL=false
ASSUME_YES=false
CLI_USER=""
CLI_DBPASS=""
CLI_NGINX=false
while [[ $# -gt 0 ]]; do
  case "$1" in
    --auto-update) AUTO_UPDATE=true; shift ;;
    --user)        CLI_USER="$2"; shift 2 ;;
    -all|--all)    INSTALL_ALL=true; shift ;;
    -y|--yes)      ASSUME_YES=true; shift ;;
    -nginx|--nginx) CLI_NGINX=true; shift ;;
    -dbpass|--dbpass)
                   CLI_DBPASS="${2:-}"; shift 2 || { echo "-dbpass braucht ein Passwort" >&2; exit 1; } ;;
    -h|--help)     sed -n '3,20p;/^# --auto-update/,/^AUTO_UPDATE=/{/^AUTO_UPDATE=/!p}' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "Unbekannte Option: $1" >&2; exit 1 ;;
  esac
done
# Datenbank-Passwort steht roh in der DSN (postgres://schiessstand:PW@...)
# und im SQL - nur Zeichen, die dort nichts verschieben
valid_dbpass() { [[ "$1" =~ ^[A-Za-z0-9._~-]{8,}$ ]]; }
if [[ -n "${CLI_DBPASS}" ]] && ! valid_dbpass "${CLI_DBPASS}"; then
  echo "-dbpass: mindestens 8 Zeichen, nur Buchstaben, Ziffern und . _ ~ -" >&2
  exit 1
fi
NET_ADDR="${NET_ADDR:-192.168.9.3/24}"
NET_GW="${NET_GW:-192.168.9.1}"
NET_DNS="${NET_DNS:-${NET_GW}}"

# Paketinstallation ohne Rueckfragen (-y bzw. automatisches Update): keine
# debconf-Dialoge, bei geaenderten Konfigurationsdateien die vorhandene
# behalten, needrestart startet Dienste selbst neu statt zu fragen
APT_OPTS=(-y -qq)
if $ASSUME_YES || $AUTO_UPDATE; then
  export DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=a
  APT_OPTS+=(-o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold)
fi

# OFFLINE_DIR: von package.sh --with-deps mitgeliefertes Abhaengigkeiten-
# Buendel (Go-Toolchain, Go-Modul-Cache, apt-.deb-Pakete) - existiert nur,
# wenn das Archiv damit gepackt wurde (siehe dortigen Kommentar). Wo vorhanden,
# wird es unten bevorzugt genutzt statt aus dem Internet zu laden; ohne
# Internetzugang UND ohne dieses Buendel schlagen apt_ensure()/der Go-Download
# entsprechend fehl.
OFFLINE_DIR="${SCRIPT_DIR}/offline-deps"

# ── Root prüfen ─────────────────────────────────────────────────────────────
if [[ $EUID -ne 0 ]]; then
  echo "Bitte mit sudo ausführen: sudo $0" >&2
  exit 1
fi

# ── Hilfsfunktionen ─────────────────────────────────────────────────────────
# Debian-Installationen ab DVD/ISO tragen einen "deb cdrom:..."-Eintrag in
# /etc/apt/sources.list ein - ohne eingelegtes Medium bricht "apt-get update"
# daran mit Fehlercode ab, obwohl die eigentlichen Netz-Repos erreichbar
# waeren. Zeile auskommentieren (Backup als .bak), statt den Fehler bei jedem
# apt-get update zu riskieren.
if grep -qE '^\s*deb\s+cdrom:' /etc/apt/sources.list 2>/dev/null; then
  echo "    Deaktiviere cdrom-Eintrag in /etc/apt/sources.list (Installations-DVD nicht eingelegt)..."
  cp /etc/apt/sources.list /etc/apt/sources.list.bak
  sed -i -E 's/^(\s*deb\s+cdrom:.*)$/# \1/' /etc/apt/sources.list
fi

apt_ensure() {
  # apt_ensure pkg1 pkg2 ... - installiert nur, was tatsaechlich fehlt (kein
  # "apt-get update" bei bereits vollstaendiger Paketliste).
  #
  # Offline-Fall (OFFLINE_DIR/apt mit .deb-Dateien vorhanden, siehe
  # package.sh --with-deps): installiert direkt aus den mitgelieferten Paketen
  # statt "apt-get update"+netzwerkbasiertem Install - apt loest dabei
  # Abhaengigkeiten weiterhin selbst auf, braucht dafuer aber ALLE benoetigten
  # .deb-Dateien lokal (package.sh laedt die volle rekursive Abhaengigkeits-
  # kette). Passt die .deb-Architektur/Debian-Version nicht zu diesem Rechner,
  # bricht apt-get hier mit einer klaren Fehlermeldung ab statt still auf
  # Online umzuschalten (ein Zielrechner ohne Internet wird sonst erst beim
  # naechsten Schritt unklar scheitern).
  local missing=() p
  for p in "$@"; do
    dpkg -s "$p" &>/dev/null || missing+=("$p")
  done
  if (( ${#missing[@]} > 0 )); then
    echo "    Installiere: ${missing[*]}"
    if [[ -d "${OFFLINE_DIR}/apt" ]] && compgen -G "${OFFLINE_DIR}/apt/*.deb" > /dev/null; then
      echo "    (offline aus mitgelieferten .deb-Paketen: ${OFFLINE_DIR}/apt)"
      apt-get install "${APT_OPTS[@]}" "${OFFLINE_DIR}/apt"/*.deb
    else
      # "|| true": ein einzelnes nicht erreichbares Repo (z.B. verbliebener
      # cdrom-Eintrag) liefert einen Fehlercode, auch wenn alle anderen
      # Quellen erfolgreich aktualisiert wurden - apt-get install schlaegt
      # danach von selbst fehl, falls das Paket wirklich nirgends verfuegbar
      # ist.
      apt-get update -qq || true
      apt-get install "${APT_OPTS[@]}" "${missing[@]}"
    fi
  fi
}
ask_yn() {
  # ask_yn "Frage" default(j|n)  ->  Rueckgabewert 0=ja, 1=nein
  local prompt="$1" default="${2:-j}" reply hint
  [[ "$default" == "j" ]] && hint="[J/n]" || hint="[j/N]"
  if $AUTO_UPDATE || $ASSUME_YES; then
    echo "${prompt} ${hint} -> ${default} (automatisch)" >&2
    [[ "$default" =~ ^[jJyY] ]]
    return
  fi
  read -r -p "${prompt} ${hint} " reply </dev/tty || reply=""
  reply="${reply:-$default}"
  [[ "$reply" =~ ^[jJyY] ]]
}

ask_val() {
  # ask_val "Frage" "Standard"  ->  Ausgabe auf stdout
  local prompt="$1" default="$2" reply
  if $AUTO_UPDATE || $ASSUME_YES; then
    echo "${prompt} [${default}] -> ${default} (automatisch)" >&2
    echo "${default}"
    return
  fi
  read -r -p "${prompt} [${default}] " reply </dev/tty || reply=""
  echo "${reply:-$default}"
}

section() {
  echo ""
  echo "━━━ $1 ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
}

service_exists() {
  # service_exists <name> (ohne .service) -> 0 wenn die Unit-Datei existiert,
  # egal ob gerade aktiv/inaktiv.
  [[ -f "/etc/systemd/system/$1.service" ]]
}

# existing_standpc_lanes: Anzahl bereits vorhandener StandPC-Instanzen
# (schiessstand-standpc + schiessstand-standpc-laneNN) auf diesem Rechner -
# fuer die Update-Erkennung unten.
existing_standpc_lanes() {
  local n=0
  service_exists schiessstand-standpc && n=1
  local f
  for f in /etc/systemd/system/schiessstand-standpc-lane*.service; do
    [[ -f "$f" ]] || continue
    n=$((n + 1))
  done
  echo "$n"
}

echo "╔══════════════════════════════════════════════════════════════╗"
echo "║   Elektronischer Schiessstand – Installation (Debian 12)     ║"
echo "╚══════════════════════════════════════════════════════════════╝"

# ── 1. Basis-Pakete ──────────────────────────────────────────────────────────
# Diese Pakete haben alle Prioritaet "optional" - auf einer minimalen Debian-
# Installation (Netinst ohne "Standard-Systemwerkzeuge", schlankes Cloud-
# Image) NICHT garantiert vorhanden. sudo wird sowohl hier als auch in allen
# <komponente>/install-service.sh-Skripten fuer "sudo -u <user>" gebraucht,
# curl fuer den Go-Download (Schritt 4), openssl fuer PSK/Passwort-Erzeugung.
section "1/7 Basis-Pakete"
apt_ensure sudo curl ca-certificates openssl python3 python3-venv git

# ── 1b. Systembenutzer ───────────────────────────────────────────────────────
section "2/7 Systembenutzer"
RUN_USER="${CLI_USER:-$(ask_val "Unter welchem Benutzer sollen die Dienste laufen?" "myshoot")}"
if id "${RUN_USER}" &>/dev/null; then
  echo "    Benutzer '${RUN_USER}' existiert bereits."
else
  echo "    Lege Benutzer '${RUN_USER}' an..."
  useradd -m -s /bin/bash "${RUN_USER}"
  if $ASSUME_YES; then
    echo "    WARNUNG: ohne Rueckfragen (-y) kein Passwort gesetzt - spaeter mit 'sudo passwd ${RUN_USER}' nachholen."
  else
    echo "    Passwort setzen (fuer lokale Anmeldung/SSH):"
    passwd "${RUN_USER}" || echo "    WARNUNG: Passwort nicht gesetzt, spaeter mit 'sudo passwd ${RUN_USER}' nachholen."
  fi
fi
usermod -aG dialout "${RUN_USER}" 2>/dev/null || true
TARGET_HOME="/home/${RUN_USER}"

# ── 2. Quellcode an Ort und Stelle bringen ──────────────────────────────────
section "3/7 Quellcode"
if [[ "$(cd "${SCRIPT_DIR}" && pwd)" == "$(cd "${TARGET_HOME}" && pwd 2>/dev/null || echo /nonexistent)" ]]; then
  echo "    Wird bereits aus ${TARGET_HOME} ausgefuehrt - kein Kopieren noetig."
  DEPLOY_DIR="${TARGET_HOME}"
else
  echo "    Kopiere server/, standpc/, preisanzeige/, wertmaschine/ nach ${TARGET_HOME}..."
  for comp in server standpc preisanzeige wertmaschine; do
    if [[ -d "${SCRIPT_DIR}/${comp}" ]]; then
      if command -v rsync &>/dev/null; then
        rsync -a "${SCRIPT_DIR}/${comp}/" "${TARGET_HOME}/${comp}/"
      else
        mkdir -p "${TARGET_HOME}/${comp}"
        cp -a "${SCRIPT_DIR}/${comp}/." "${TARGET_HOME}/${comp}/"
      fi
    fi
  done
  # Versionsdatei (Update-Kachel)
  [[ -f "${SCRIPT_DIR}/release.json" ]] && cp "${SCRIPT_DIR}/release.json" "${TARGET_HOME}/release.json"
  chown -R "${RUN_USER}:${RUN_USER}" "${TARGET_HOME}"
  DEPLOY_DIR="${TARGET_HOME}"
fi
SERVER_DIR="${DEPLOY_DIR}/server"
STANDPC_DIR="${DEPLOY_DIR}/standpc"
PREISANZEIGE_DIR="${DEPLOY_DIR}/preisanzeige"
WERTMASCHINE_DIR="${DEPLOY_DIR}/wertmaschine"

# ── 3. Voraussetzungen (Go-Toolchain, psql-Client) ──────────────────────────
section "4/7 Voraussetzungen"
NEED_GO=true
if command -v /usr/local/go/bin/go &>/dev/null; then
  CUR_GO="$(/usr/local/go/bin/go version | grep -oP 'go\K[0-9]+\.[0-9]+' || echo 0.0)"
  MAJ="${CUR_GO%%.*}"; MIN="${CUR_GO##*.}"
  if (( MAJ > 1 || (MAJ == 1 && MIN >= 22) )); then
    NEED_GO=false
    echo "    Go-Toolchain gefunden: $(/usr/local/go/bin/go version)"
  fi
fi
if $NEED_GO; then
  rm -rf /usr/local/go
  if [[ -f "${OFFLINE_DIR}/go-toolchain.tar.gz" ]]; then
    echo "    Installiere Go-Toolchain aus mitgeliefertem Offline-Paket..."
    tar -C /usr/local -xzf "${OFFLINE_DIR}/go-toolchain.tar.gz"
  else
    echo "    Installiere Go ${GO_VERSION} (Debian-Paket ist zu alt fuer dieses Projekt)..."
    TMP_TGZ="$(mktemp --suffix=.tar.gz)"
    ARCH="$(dpkg --print-architecture 2>/dev/null || echo amd64)"
    [[ "$ARCH" == "arm64" ]] || ARCH="amd64"
    curl -fsSL "https://go.dev/dl/go${GO_VERSION}.linux-${ARCH}.tar.gz" -o "${TMP_TGZ}" \
      || { echo "FEHLER: Go-Download fehlgeschlagen (kein Internetzugang? Alternativ das Archiv mit 'package.sh --with-deps' bauen)." >&2; exit 1; }
    tar -C /usr/local -xzf "${TMP_TGZ}"
    rm -f "${TMP_TGZ}"
  fi
  for prof in /etc/profile.d/go.sh; do
    echo 'export PATH=$PATH:/usr/local/go/bin' > "$prof"
    chmod 644 "$prof"
  done
  echo "    OK: $(/usr/local/go/bin/go version)"
fi

# Go-Modul-Cache aus dem Offline-Buendel (package.sh --with-deps) vor jedem
# "go build" in den GOPATH des Zielbenutzers entpacken - macht die vier
# go-build-Aufrufe in server/standpc/wertmaschine/preisanzeige's jeweiligem
# install-service.sh transparent offline-faehig, ohne diese Skripte selbst
# aendern zu muessen (Go findet den vorbefuellten Cache automatisch am
# Standard-GOPATH-Pfad ~/go/pkg/mod).
if [[ -f "${OFFLINE_DIR}/go-mod-cache.tar.gz" ]]; then
  echo "    Entpacke mitgelieferten Go-Modul-Cache nach ${TARGET_HOME}/go (offline)..."
  mkdir -p "${TARGET_HOME}/go"
  tar -C "${TARGET_HOME}/go" --strip-components=1 -xzf "${OFFLINE_DIR}/go-mod-cache.tar.gz"
  chown -R "${RUN_USER}:${RUN_USER}" "${TARGET_HOME}/go"
fi

apt_ensure postgresql-client

# ── 4. Komponentenauswahl ────────────────────────────────────────────────────
# Erkennt bereits vorhandene Installationen (systemd-Unit vorhanden) und
# fragt dann nach einem UPDATE statt einer Neuinstallation - Entscheidung
# liegt in jedem Fall beim Benutzer (ask_yn), nichts laeuft automatisch.
section "5/7 Komponentenauswahl"
INSTALL_SERVER=false; INSTALL_STANDPC=false; INSTALL_PREISANZEIGE=false; INSTALL_WERTMASCHINE=false
SERVER_EXISTING=false; STANDPC_EXISTING_COUNT=0; PREISANZEIGE_EXISTING=false; WERTMASCHINE_EXISTING=false

if service_exists schiessstand-server; then
  SERVER_EXISTING=true
  echo "    Server ist bereits installiert ($(systemctl is-active schiessstand-server 2>/dev/null))."
  ask_yn "Server aktualisieren (Binary neu bauen, Konfiguration beibehalten, DB-Schema aktualisieren)?" j && INSTALL_SERVER=true
else
  if $INSTALL_ALL && ! $AUTO_UPDATE; then
    echo "    Server (zentrale Verwaltung, Datenbank) installieren? -> ja (-all)"; INSTALL_SERVER=true
  else
    $AUTO_UPDATE || { ask_yn "Server (zentrale Verwaltung, Datenbank) installieren?" j && INSTALL_SERVER=true || true; }
  fi
fi

STANDPC_EXISTING_COUNT="$(existing_standpc_lanes)"
if (( STANDPC_EXISTING_COUNT > 0 )); then
  echo "    StandPC ist bereits installiert (${STANDPC_EXISTING_COUNT} Instanz(en) gefunden)."
  ask_yn "StandPC aktualisieren (bestehende Konfiguration bleibt erhalten, kann pro Bahn ueberschrieben werden)?" j && INSTALL_STANDPC=true
else
  if $INSTALL_ALL && ! $AUTO_UPDATE; then
    echo "    StandPC (Treffererfassung je Bahn) installieren? -> ja (-all)"; INSTALL_STANDPC=true
  else
    $AUTO_UPDATE || { ask_yn "StandPC (Treffererfassung je Bahn) installieren?" j && INSTALL_STANDPC=true || true; }
  fi
fi

if service_exists schiessstand-preisanzeige; then
  PREISANZEIGE_EXISTING=true
  echo "    Preisanzeige ist bereits installiert ($(systemctl is-active schiessstand-preisanzeige 2>/dev/null))."
  ask_yn "Preisanzeige aktualisieren?" j && INSTALL_PREISANZEIGE=true
else
  if $INSTALL_ALL && ! $AUTO_UPDATE; then
    echo "    Preisanzeige/Display-Server (Kiosk/Ergebnisse) installieren? -> ja (-all)"; INSTALL_PREISANZEIGE=true
  else
    $AUTO_UPDATE || { ask_yn "Preisanzeige/Display-Server (Kiosk/Ergebnisse) installieren?" n && INSTALL_PREISANZEIGE=true || true; }
  fi
fi

if service_exists schiessstand-wertmaschine; then
  WERTMASCHINE_EXISTING=true
  echo "    Wertmaschine-Anbindung ist bereits installiert ($(systemctl is-active schiessstand-wertmaschine 2>/dev/null))."
  ask_yn "Wertmaschine-Anbindung aktualisieren?" j && INSTALL_WERTMASCHINE=true
else
  if $INSTALL_ALL && ! $AUTO_UPDATE; then
    echo "    Wertmaschine-Anbindung (Disag RM III/IV) installieren? -> ja (-all)"; INSTALL_WERTMASCHINE=true
  else
    $AUTO_UPDATE || { ask_yn "Wertmaschine-Anbindung (Disag RM III/IV) installieren?" n && INSTALL_WERTMASCHINE=true || true; }
  fi
fi

if ! $INSTALL_SERVER && ! $INSTALL_STANDPC && ! $INSTALL_PREISANZEIGE && ! $INSTALL_WERTMASCHINE; then
  echo "Nichts ausgewaehlt - Installation abgebrochen."
  exit 0
fi

NEEDS_DB=false
$INSTALL_STANDPC && NEEDS_DB=true
$INSTALL_PREISANZEIGE && NEEDS_DB=true

# ── 5. Server-Adresse/Datenbank klären ──────────────────────────────────────
section "6/7 Server & Datenbank"
DB_HOST="127.0.0.1"
DB_PASSWORD=""
SERVER_URL="http://localhost:8090"
WERTMASCHINE_PSK=""
STANDPC_PSK=""

if $INSTALL_SERVER; then
  # ---- lokale Postgres-Installation ----
  apt_ensure postgresql

  # Bei einem Update bestehende Werte aus server.env als Vorgabe uebernehmen,
  # statt Passwort/Adresse jedes Mal neu zu erfinden - einfach Enter druecken
  # behaelt den bisherigen Stand bei.
  DEFAULT_DB_PASSWORD="$(openssl rand -hex 12)"
  DEFAULT_SERVER_LISTEN=":8090"
  if $SERVER_EXISTING && [[ -f /etc/schiessstand/server.env ]]; then
    EXISTING_DSN="$(grep -oP '(?<=SCHIESSSTAND_DSN=).*' /etc/schiessstand/server.env || true)"
    EXISTING_PW="$(echo "${EXISTING_DSN}" | grep -oP '(?<=schiessstand:)[^@]*' || true)"
    [[ -n "${EXISTING_PW}" ]] && DEFAULT_DB_PASSWORD="${EXISTING_PW}"
    EXISTING_LISTEN="$(grep -oP '(?<=SCHIESSSTAND_LISTEN=).*' /etc/schiessstand/server.env || true)"
    [[ -n "${EXISTING_LISTEN}" ]] && DEFAULT_SERVER_LISTEN="${EXISTING_LISTEN}"
  fi
  if [[ -n "${CLI_DBPASS}" ]]; then
    DB_PASSWORD="${CLI_DBPASS}"
    echo "    Passwort der Datenbankrolle 'schiessstand': aus -dbpass"
  else
    DB_PASSWORD="$(ask_val "Passwort fuer die Datenbankrolle 'schiessstand'" "${DEFAULT_DB_PASSWORD}")"
  fi
  # nur ein neu gesetztes Passwort pruefen - ein vorhandenes bleibt nutzbar
  if [[ "${DB_PASSWORD}" != "${DEFAULT_DB_PASSWORD}" ]] && ! valid_dbpass "${DB_PASSWORD}"; then
    echo "FEHLER: Datenbank-Passwort: mindestens 8 Zeichen, nur Buchstaben, Ziffern und . _ ~ -" >&2
    exit 1
  fi
  # psql als postgres aus "/" starten: sonst meldet psql bei jedem Aufruf
  # 'could not change directory to "<Installationsverzeichnis>"', wenn das
  # Verzeichnis (z.B. unter /home) fuer postgres nicht lesbar ist
  pg_psql() { (cd / && sudo -u postgres psql "$@"); }
  if ! pg_psql -tAc "SELECT 1 FROM pg_roles WHERE rolname='schiessstand'" | grep -q 1; then
    # CREATEDB: der Server legt fuer den selektiven Export/Import (Import/
    # Export-Kachel) kurzzeitig eine Wegwerf-Datenbank an (siehe
    # staged-transfer.go stagedSetup) - ohne dieses Recht schlaegt die
    # Funktion mit "keine Berechtigung, um Datenbank zu erzeugen" fehl.
    pg_psql -c "CREATE USER schiessstand WITH PASSWORD '${DB_PASSWORD}' CREATEDB;" >/dev/null
  else
    pg_psql -c "ALTER USER schiessstand WITH PASSWORD '${DB_PASSWORD}' CREATEDB;" >/dev/null
  fi
  if ! pg_psql -tAc "SELECT 1 FROM pg_database WHERE datname='schiessstand'" | grep -q 1; then
    pg_psql -c "CREATE DATABASE schiessstand OWNER schiessstand;" >/dev/null
  fi

  SERVER_LISTEN="$(ask_val "HTTP-Adresse des Servers" "${DEFAULT_SERVER_LISTEN}")"
  DB_HOST="127.0.0.1"
  DSN="postgres://schiessstand:${DB_PASSWORD}@${DB_HOST}/schiessstand"

  # Demo-Restore nur bei einer echten Erstinstallation anbieten - bei einem
  # Update ist der Server schon in Betrieb, ein Ueberschreiben mit der
  # Demo-DB waere hier eher ein Unfall als eine sinnvolle Option.
  RESTORE_DEMO=false
  DEMO_DUMP="${DEPLOY_DIR}/db-backups/demodb1.dump"
  if ! $SERVER_EXISTING && [[ -f "${DEMO_DUMP}" ]] && ask_yn "Demo-Datenbank (demodb1.dump) jetzt einspielen?" j; then
    RESTORE_DEMO=true
  fi

  MIGRATE_ARGS=()
  if $RESTORE_DEMO; then
    echo "    Spiele ${DEMO_DUMP} ein..."
    PGPASSWORD="${DB_PASSWORD}" pg_restore --no-owner --role=schiessstand \
      -h "${DB_HOST}" -U schiessstand -d schiessstand "${DEMO_DUMP}" \
      || echo "    WARNUNG: pg_restore meldete Fehler (teilweise normal bei bereits vorhandenen Objekten)."
    # Migrationen laufen danach trotzdem (install-service.sh): der Dump
    # bringt seine schema_migrations-Tabelle mit, nachgezogen werden also
    # nur die Migrationen, die NACH dem Dump-Zeitpunkt entstanden sind (der
    # Demo-Dump kann aelter sein als der Code - frueher hier per
    # --no-migrate uebersprungen, dann fehlten z.B. Tabellen neuerer
    # Funktionen).
  fi

  bash "${SERVER_DIR}/install-service.sh" \
    --user "${RUN_USER}" \
    --dsn "${DSN}" \
    --listen "${SERVER_LISTEN}" \
    --backup-dir "${TARGET_HOME}/db-backups" \
    "${MIGRATE_ARGS[@]+"${MIGRATE_ARGS[@]}"}"

  WERTMASCHINE_PSK="$(grep -oP '(?<=SCHIESSSTAND_WERTMASCHINE_PSK=).*' /etc/schiessstand/server.env || true)"
  STANDPC_PSK="$(grep -oP '(?<=SCHIESSSTAND_STANDPC_PSK=).*' /etc/schiessstand/server.env || true)"
  SERVER_URL="http://localhost${SERVER_LISTEN}"

elif $NEEDS_DB || $INSTALL_WERTMASCHINE; then
  echo "    Der Server wird NICHT auf diesem Rechner installiert."
  SERVER_IP="$(ask_val "IP-Adresse/Hostname des Servers" "192.168.9.2")"
  SERVER_PORT="$(ask_val "Server-Port" "8090")"
  SERVER_URL="http://${SERVER_IP}:${SERVER_PORT}"
  DB_HOST="${SERVER_IP}"
  if $NEEDS_DB; then
    if [[ -n "${CLI_DBPASS}" ]]; then
      DB_PASSWORD="${CLI_DBPASS}"
    else
      DB_PASSWORD="$(ask_val "Passwort der Datenbankrolle 'schiessstand' auf dem Server" "")"
    fi
    echo "    Hinweis: Die Postgres-Instanz auf ${SERVER_IP} muss Verbindungen von"
    echo "    diesem Rechner annehmen (listen_addresses/pg_hba.conf)."
  fi
  if $INSTALL_WERTMASCHINE; then
    WERTMASCHINE_PSK="$(ask_val "Wertmaschine-PSK (Hex, vom Server-Log/server.env übernehmen)" "")"
  fi
  if $INSTALL_STANDPC; then
    EX=""
    [[ -f "${STANDPC_DIR}/config.json" ]] && EX="$(grep -oP '"server_psk_hex"\s*:\s*"\K[^"]*' "${STANDPC_DIR}/config.json" || true)"
    STANDPC_PSK="$(ask_val "Stand-PC-Schlüssel (SCHIESSSTAND_STANDPC_PSK aus /etc/schiessstand/server.env des Servers)" "${EX}")"
  fi
fi

DSN="postgres://schiessstand:${DB_PASSWORD}@${DB_HOST}/schiessstand"

# ── 6. Komponenten installieren ─────────────────────────────────────────────
section "7/7 Komponenten"

# Stand-PC-Schluessel (SCHIESSSTAND_STANDPC_PSK) als "server_psk_hex" in eine
# bestehende Stand-PC-Konfiguration eintragen; Reihenfolge der Eintraege
# bleibt erhalten. Rueckgabe 0 = geaendert.
set_server_psk() {
  [[ -n "${STANDPC_PSK}" && -f "$1" ]] || return 1
  python3 - "$1" "${STANDPC_PSK}" << 'PYEOF2'
import json, sys, collections
path, psk = sys.argv[1], sys.argv[2]
with open(path) as f:
    cfg = json.load(f, object_pairs_hook=collections.OrderedDict)
if cfg.get("server_psk_hex") == psk:
    sys.exit(1)
cfg["server_psk_hex"] = psk
with open(path, "w") as f:
    json.dump(cfg, f, indent=2, ensure_ascii=False)
    f.write("\n")
print(f"    Stand-PC-Schlüssel eingetragen: {path}")
PYEOF2
}

# Datenbank-Adresse (postgres_dsn) in eine bestehende Stand-PC-Konfiguration
# eintragen, falls sie dort steht und abweicht (geaendertes Passwort).
# Rueckgabe 0 = geaendert.
set_standpc_dsn() {
  [[ -n "${DSN}" && -n "${DB_PASSWORD}" && -f "$1" ]] || return 1
  python3 - "$1" "${DSN}" << 'PYEOF3'
import json, sys, collections
path, dsn = sys.argv[1], sys.argv[2]
with open(path) as f:
    cfg = json.load(f, object_pairs_hook=collections.OrderedDict)
if "postgres_dsn" not in cfg or cfg.get("postgres_dsn") == dsn:
    sys.exit(1)
cfg["postgres_dsn"] = dsn
with open(path, "w") as f:
    json.dump(cfg, f, indent=2, ensure_ascii=False)
    f.write("\n")
print(f"    Datenbank-Passwort eingetragen: {path}")
PYEOF3
}

if $INSTALL_STANDPC; then
  echo ""
  echo "--- StandPC ---"
  DEFAULT_LANE_COUNT=1
  (( STANDPC_EXISTING_COUNT > 0 )) && DEFAULT_LANE_COUNT="${STANDPC_EXISTING_COUNT}"
  LANE_COUNT="$(ask_val "Wie viele Stände/StandPC-Instanzen auf diesem Rechner?" "${DEFAULT_LANE_COUNT}")"
  if ! [[ "${LANE_COUNT}" =~ ^[0-9]+$ ]] || (( LANE_COUNT < 1 )); then
    echo "    Ungueltige Zahl, verwende 1."
    LANE_COUNT=1
  fi

  # ESP32-PSK: bestehenden Wert wiederverwenden (config.json vom letzten
  # Lauf), sonst den Firmware-Standard (AUTH_PSK_DEFAULT_HEX in
  # schiessstand_firmware.ino) vorschlagen - JEDE ESP32 verwendet diesen
  # Wert ab Werk, bis er einmal per "SET PSK=<hex>" am Geraet geaendert
  # wurde. Ein hier frei erfundener/zufaelliger Schluessel wuerde mit einer
  # unveraenderten ESP32 zu "TCP: Signatur ungueltig" fuehren.
  FIRMWARE_DEFAULT_PSK="df07c9827321073c62f4edd830aa8b6adbac934a126605b25b33006c03fb2c9f"
  ESP32_PSK=""
  if [[ -f "${STANDPC_DIR}/config.json" ]]; then
    ESP32_PSK="$(grep -oP '"esp32_psk_hex"\s*:\s*"\K[^"]*' "${STANDPC_DIR}/config.json" || true)"
  fi
  [[ -z "${ESP32_PSK}" ]] && ESP32_PSK="${FIRMWARE_DEFAULT_PSK}"
  ESP32_PSK="$(ask_val "ESP32-PSK (muss mit dem an den Geraeten dieser Anlage eingestellten Wert uebereinstimmen)" "${ESP32_PSK}")"

  for ((i=1; i<=LANE_COUNT; i++)); do
    if (( i == 1 )); then
      CONFIG_PATH="${STANDPC_DIR}/config.json"
      SVC_NAME="schiessstand-standpc"
    else
      LN="$(printf '%02d' "$i")"
      CONFIG_PATH="${STANDPC_DIR}/config-lane${LN}.json"
      SVC_NAME="schiessstand-standpc-lane${LN}"
    fi
    TCP_PORT=$((9200 + i))
    HTTP_PORT=$((9000 + i))

    if [[ -f "${CONFIG_PATH}" ]] && ! ask_yn "    ${CONFIG_PATH} existiert bereits - überschreiben?" n; then
      echo "    Überspringe ${CONFIG_PATH} (bestehende Konfiguration bleibt erhalten)."
    else
      cat > "${CONFIG_PATH}" << EOF
{
  "lane_no": ${i},
  "transport": "tcp",
  "serial_port": "/dev/ttyUSB$((i-1))",
  "baud_rate": 115200,
  "tcp_listen": ":${TCP_PORT}",
  "esp32_psk_hex": "${ESP32_PSK}",
  "server_psk_hex": "${STANDPC_PSK}",
  "sensors": [
    { "x_mm": 0,   "y_mm": 0   },
    { "x_mm": 250, "y_mm": 0   },
    { "x_mm": 250, "y_mm": 250 },
    { "x_mm": 0,   "y_mm": 250 }
  ],
  "sound_speed_mps": 3000,
  "plate_angle_deg": 30,
  "plate_offset_x_mm": 0,
  "plate_offset_y_mm": 0,
  "caliber_mm": 4.5,
  "edge_scoring": true,
  "shot_log_dir": "${STANDPC_DIR}/shotlog",
  "postgres_dsn": "${DSN}",
  "server_url": "${SERVER_URL}",
  "session_id": "",
  "http_listen": ":${HTTP_PORT}",
  "hybrid": {
    "enabled": false,
    "air_sound_speed_mps": 343,
    "gate_us": 15,
    "air_sensors": [
      { "x_mm": -20,  "y_mm": -20,  "z_mm": 40 },
      { "x_mm": 270,  "y_mm": -20,  "z_mm": 40 },
      { "x_mm": 270,  "y_mm": 270,  "z_mm": 40 },
      { "x_mm": -20,  "y_mm": 270,  "z_mm": 40 }
    ]
  },
  "shot_display": {
    "color_ring10":     "#FF0000",
    "color_ring9":      "#F3FB06",
    "color_other":      "#0209F9",
    "color_previous":   "#AAAAAA",
    "opacity_previous": 0.85,
    "fill_color":       "#000000"
  }
}
EOF
      chown "${RUN_USER}:${RUN_USER}" "${CONFIG_PATH}"
      echo "    Geschrieben: ${CONFIG_PATH} (Bahn ${i}, TCP :${TCP_PORT}, HTTP :${HTTP_PORT})"
    fi

    set_server_psk "${CONFIG_PATH}" || true
    set_standpc_dsn "${CONFIG_PATH}" || true
    bash "${STANDPC_DIR}/install-service.sh" \
      --config "${CONFIG_PATH}" \
      --user "${RUN_USER}" \
      --name "${SVC_NAME}"
  done
  # Weitere Stände (create-lane.sh) ebenfalls mit Schluessel und
  # Datenbank-Passwort versorgen
  for cfg in "${STANDPC_DIR}"/config-lane*.json; do
    [[ -f "${cfg}" ]] || continue
    changed=false
    set_server_psk "${cfg}" && changed=true
    set_standpc_dsn "${cfg}" && changed=true
    if $changed; then
      unit="schiessstand-standpc-$(basename "${cfg}" .json | sed 's/^config-//')"
      systemctl restart "${unit}.service" 2>/dev/null || true
    fi
  done
  if [[ -z "${STANDPC_PSK}" ]]; then
    echo "    WARNUNG: Kein Stand-PC-Schlüssel bekannt - der Server weist die Stand-PCs"
    echo "    ab, bis server_psk_hex in der Konfiguration eingetragen ist."
  fi
  echo ""
  echo "    Hinweis: Sensor-Positionen/Schallgeschwindigkeit (sensors/"
  echo "    sound_speed_mps) sind Platzhalter je physischem Stand - vor dem"
  echo "    ersten Einsatz je Bahn kalibrieren (Admin-GUI, siehe README)."
fi

if $INSTALL_PREISANZEIGE; then
  echo ""
  echo "--- Preisanzeige/Display-Server ---"
  DEFAULT_PA_LISTEN=":8091"
  if $PREISANZEIGE_EXISTING && [[ -f /etc/schiessstand/preisanzeige.json ]]; then
    EX="$(grep -oP '"listen_addr"\s*:\s*"\K[^"]*' /etc/schiessstand/preisanzeige.json || true)"
    [[ -n "${EX}" ]] && DEFAULT_PA_LISTEN="${EX}"
  fi
  PA_LISTEN="$(ask_val "HTTP-Adresse der Preisanzeige" "${DEFAULT_PA_LISTEN}")"
  bash "${PREISANZEIGE_DIR}/install-service.sh" \
    --user "${RUN_USER}" \
    --dsn "${DSN}" \
    --listen "${PA_LISTEN}"
fi

if $INSTALL_WERTMASCHINE; then
  echo ""
  echo "--- Wertmaschine ---"
  DEFAULT_WM_COM="/dev/ttyUSB0"; DEFAULT_WM_PROTO="rmiii-win"; DEFAULT_WM_LISTEN=":8092"
  if $WERTMASCHINE_EXISTING && [[ -f /etc/schiessstand/wertmaschine.json ]]; then
    EX="$(grep -oP '"com_port"\s*:\s*"\K[^"]*' /etc/schiessstand/wertmaschine.json || true)"
    [[ -n "${EX}" ]] && DEFAULT_WM_COM="${EX}"
    EX="$(grep -oP '"protocol"\s*:\s*"\K[^"]*' /etc/schiessstand/wertmaschine.json || true)"
    [[ -n "${EX}" ]] && DEFAULT_WM_PROTO="${EX}"
    EX="$(grep -oP '"http_listen"\s*:\s*"\K[^"]*' /etc/schiessstand/wertmaschine.json || true)"
    [[ -n "${EX}" ]] && DEFAULT_WM_LISTEN="${EX}"
    if [[ -z "${WERTMASCHINE_PSK}" ]]; then
      EX="$(grep -oP '"server_psk_hex"\s*:\s*"\K[^"]*' /etc/schiessstand/wertmaschine.json || true)"
      [[ -n "${EX}" ]] && WERTMASCHINE_PSK="${EX}"
    fi
  fi
  WM_COM="$(ask_val "Serieller Port/COM-Port der Wertmaschine" "${DEFAULT_WM_COM}")"
  WM_PROTO="$(ask_val "Protokoll (rmiii / rmiv / rmiii-win)" "${DEFAULT_WM_PROTO}")"
  WM_LISTEN="$(ask_val "HTTP-Adresse der Wertmaschinen-Bedienoberfläche" "${DEFAULT_WM_LISTEN}")"
  if [[ -z "${WERTMASCHINE_PSK}" ]]; then
    echo "    WARNUNG: Kein Wertmaschine-PSK bekannt - Anbindung an den Server"
    echo "    wird fehlschlagen, bis der PSK nachgetragen wird (/etc/schiessstand/wertmaschine.json)."
  fi
  bash "${WERTMASCHINE_DIR}/install-service.sh" \
    --user "${RUN_USER}" \
    --server-url "${SERVER_URL}" \
    --psk-hex "${WERTMASCHINE_PSK}" \
    --com-port "${WM_COM}" \
    --protocol "${WM_PROTO}" \
    --listen "${WM_LISTEN}"
  # Weitere Wertmaschinen (install-service.sh --instance N) nutzen dasselbe,
  # eben neu gebaute Programm - mit neu starten, Konfiguration bleibt.
  for unit in $(systemctl list-units --all --plain --no-legend 'schiessstand-wertmaschine-*.service' | awk '{print $1}'); do
    echo "    Starte ${unit} neu ..."
    systemctl restart "${unit}" || true
  done
fi

# ── Update-Dienst (Update-Kachel) ─────────────────────────────────────────
# Nur auf dem Server-Rechner: der Server legt Auftraege in
# /var/lib/schiessstand-update ab, schiessstand-update.path startet den
# Dienst (root), siehe update/schiessstand-update.sh.
if $INSTALL_SERVER && [[ -f "${SCRIPT_DIR}/update/schiessstand-update.sh" ]]; then
  section "Update-Dienst"
  install -m 755 -o root -g root "${SCRIPT_DIR}/update/schiessstand-update.sh" /usr/local/sbin/schiessstand-update
  install -m 644 "${SCRIPT_DIR}/update/schiessstand-update.service" /etc/systemd/system/schiessstand-update.service
  install -m 644 "${SCRIPT_DIR}/update/schiessstand-update.path" /etc/systemd/system/schiessstand-update.path
  mkdir -p /etc/schiessstand
  echo "RUN_USER=${RUN_USER}" > /etc/schiessstand/update.env
  install -d -m 2775 -o root -g "${RUN_USER}" /var/lib/schiessstand-update
  systemctl daemon-reload
  systemctl enable --now schiessstand-update.path >/dev/null 2>&1 || true
  echo "    Update-Dienst eingerichtet (schiessstand-update.path aktiv)."
fi

# ── Hilfsdienst lokale Stand-PC-Dienste (Einstellungen → Stände) ───────────
# Der Server legt Auftraege in /var/lib/schiessstand-lanectl ab,
# schiessstand-lanectl.path startet standpc/lanectl/schiessstand-lanectl.sh
# (root): lokalen Stand-PC-Dienst anlegen bzw. entfernen, Dienste ein-/
# ausschalten (Einstellungen → Dienste).
if $INSTALL_SERVER && [[ -f "${SCRIPT_DIR}/standpc/lanectl/schiessstand-lanectl.sh" ]]; then
  section "Hilfsdienst Stand-PC-Dienste"
  install -m 755 -o root -g root "${SCRIPT_DIR}/standpc/lanectl/schiessstand-lanectl.sh" /usr/local/sbin/schiessstand-lanectl
  install -m 644 "${SCRIPT_DIR}/standpc/lanectl/schiessstand-lanectl.service" /etc/systemd/system/schiessstand-lanectl.service
  install -m 644 "${SCRIPT_DIR}/standpc/lanectl/schiessstand-lanectl.path" /etc/systemd/system/schiessstand-lanectl.path
  # nginx-einrichten.sh an festen Ort, auch ohne https-Zugang: Einstellungen →
  # Dienste → nginx "Einschalten" richtet ihn darüber erst ein
  [[ -f "${SCRIPT_DIR}/nginx-einrichten.sh" ]] \
    && install -m 755 -o root -g root "${SCRIPT_DIR}/nginx-einrichten.sh" /usr/local/sbin/schiessstand-nginx
  mkdir -p /etc/schiessstand
  echo "RUN_USER=${RUN_USER}" > /etc/schiessstand/update.env
  echo "STANDPC_DIR=${STANDPC_DIR}" > /etc/schiessstand/lanectl.env
  install -d -m 2775 -o root -g "${RUN_USER}" /var/lib/schiessstand-lanectl
  systemctl daemon-reload
  systemctl enable --now schiessstand-lanectl.path >/dev/null 2>&1 || true
  echo "    Hilfsdienst eingerichtet (schiessstand-lanectl.path aktiv)."
fi

# ── Zusammenfassung ──────────────────────────────────────────────────────────
echo ""
echo "╔══════════════════════════════════════════════════════════════╗"
echo "║  Installation abgeschlossen.                                  ║"
echo "╠══════════════════════════════════════════════════════════════╣"
$INSTALL_SERVER       && echo "║  Server       : ${SERVER_URL}"
$INSTALL_PREISANZEIGE && echo "║  Preisanzeige : http://localhost${PA_LISTEN}"
$INSTALL_WERTMASCHINE && echo "║  Wertmaschine : http://localhost${WM_LISTEN}"
$INSTALL_STANDPC      && echo "║  StandPC      : http://localhost:9001 ... :$((9000 + LANE_COUNT))"
echo "╠══════════════════════════════════════════════════════════════╣"
echo "║  DB-Backups   : ${TARGET_HOME}/db-backups                     "
echo "║  Logs         : sudo journalctl -u schiessstand-<dienst> -f   "
echo "╚══════════════════════════════════════════════════════════════╝"

# ── Netzwerk: connman -> NetworkManager (optional) ──────────────────────────
# Manche Debian-Installationen (z.B. mit bestimmten Desktops) verwalten das
# Netz mit connman. Auf Wunsch auf NetworkManager umstellen, mit DHCP oder
# statischer IP - siehe netzwerk-umstellen.sh (auch einzeln aufrufbar). Nicht
# beim automatischen Update.
if ! $AUTO_UPDATE && [[ -x "${SCRIPT_DIR}/netzwerk-umstellen.sh" ]] \
   && { systemctl is-active --quiet connman 2>/dev/null || dpkg -s connman &>/dev/null; }; then
  section "Netzwerk"
  echo "    Das Netzwerk wird von connman verwaltet."
  NET_ARGS=()
  # ohne Rueckfragen: statische Adresse nach IP-Schema (Server-Rechner)
  $ASSUME_YES && NET_ARGS=(--static "${NET_ADDR}" --gateway "${NET_GW}" --dns "${NET_DNS}" --yes)
  if $INSTALL_ALL || ask_yn "Auf NetworkManager umstellen (DHCP oder statische IP)?" "n"; then
    $INSTALL_ALL && echo "    Umstellung auf NetworkManager (-all)"
    $ASSUME_YES && echo "    Statische Adresse ${NET_ADDR}, Gateway ${NET_GW}, DNS ${NET_DNS} (-y)"
    "${SCRIPT_DIR}/netzwerk-umstellen.sh" "${NET_ARGS[@]+"${NET_ARGS[@]}"}" \
      || echo "    WARNUNG: Netzwerk-Umstellung nicht durchgeführt – später mit sudo ${SCRIPT_DIR}/netzwerk-umstellen.sh"
  else
    echo "    Unverändert. Später möglich mit: sudo ${SCRIPT_DIR}/netzwerk-umstellen.sh"
  fi
fi

# ── https-Zugang (nginx) ─────────────────────────────────────────────────────
# Nach der Netzwerk-Umstellung, damit das Zertifikat die neue Adresse
# enthält (sonst holt das der tägliche Timer nach). Bestehender Zugang:
# immer an die installierten Dienste anpassen, auch beim automatischen Update.
if [[ -x "${SCRIPT_DIR}/nginx-einrichten.sh" ]]; then
  NGINX_DA=false
  [[ -f /etc/nginx/sites-available/schiessstand ]] && NGINX_DA=true
  NGINX_JA=false
  if $NGINX_DA || $CLI_NGINX || { $INSTALL_ALL && ! $AUTO_UPDATE; }; then
    NGINX_JA=true
  elif ! $AUTO_UPDATE && ! $ASSUME_YES; then
    ask_yn "https-Zugang (nginx, selbst signierte Zertifikate) einrichten?" "n" && NGINX_JA=true || true
  fi
  if $NGINX_JA; then
    section "https-Zugang (nginx)"
    "${SCRIPT_DIR}/nginx-einrichten.sh" \
      || echo "    WARNUNG: https-Zugang nicht eingerichtet – später mit sudo ${SCRIPT_DIR}/nginx-einrichten.sh"
  fi
fi

# ── Datenbank-Passwort ausgeben ─────────────────────────────────────────────
if ! $AUTO_UPDATE && [[ -n "${DB_PASSWORD}" ]]; then
  echo ""
  if $INSTALL_SERVER; then
    echo "  Passwort der Datenbankrolle 'schiessstand': ${DB_PASSWORD}"
  else
    echo "  Verwendetes Passwort der Datenbankrolle 'schiessstand' (Server ${DB_HOST}): ${DB_PASSWORD}"
  fi
  echo "  (steht auch in /etc/schiessstand/server.env bzw. den Konfigurationen - gut aufbewahren)"
  echo ""
  echo "  Passwort ändern: install.sh erneut mit dem neuen Passwort aufrufen, z. B."
  echo "      sudo ${SCRIPT_DIR}/install.sh -dbpass 'NeuesPasswort-2027' -y"
  echo "  Das setzt es in PostgreSQL und trägt es in server.env sowie in die Preisanzeige-"
  echo "  und Stand-PC-Konfigurationen dieses Rechners ein. Erlaubt sind Buchstaben, Ziffern"
  echo "  und . _ ~ - (mindestens 8 Zeichen). Stand-PCs/Preisanzeige auf anderen Rechnern"
  echo "  dort ebenfalls mit -dbpass aktualisieren."
fi
