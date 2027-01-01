#!/usr/bin/env bash
# ============================================================================
# nginx-einrichten.sh – nginx als https-Zugang vor den Diensten der Anlage
#
# Richtet nginx mit einer eigenen kleinen Zertifizierungsstelle (CA) ein und
# erzeugt die Weiterleitungen aus den installierten Diensten:
#
# Alles läuft über die Ports 80 (http) und 443 (https), unterschieden am Pfad:
#   Server             /                   -> :8090 (server.env)
#   Stand-PC Stand N   /stand01/ … /stand19/ -> http_listen der Konfig
#   Preisanzeige       /preisanzeige/      -> listen_addr (preisanzeige.json)
#   Wertmaschine 1,2…  /wertmaschine/, /wertmaschine2/ … -> wertmaschine*.json
#
# Die bisherigen http-Ports bleiben unverändert erreichbar (Stand-PCs, Apps,
# ESP32 sprechen weiter direkt miteinander); nginx ist ein zusätzlicher
# Zugang für Browser. Port 80 leitet NICHT auf 443 um.
#
# Zertifikate (/etc/schiessstand/tls):
#   ca.crt/ca.key          eigene CA, 10 Jahre - einmal auf den Geräten
#                          installieren, dann keine Warnungen mehr
#   server.crt/server.key  von der CA signiert, 825 Tage (Höchstwert für
#                          Apple-Geräte), SAN: Rechnername, localhost und
#                          alle IPv4-Adressen des Rechners
# Das Server-Zertifikat wird neu ausgestellt, wenn es fehlt, in weniger als
# 60 Tagen abläuft oder sich Name/Adressen geändert haben. Die CA bleibt.
# Download der CA: http://<server>/ca.crt
#
# Verwendung (als root):
#   sudo ./nginx-einrichten.sh            nginx installieren, Zertifikate,
#                                          Konfiguration erzeugen, Timer
#   sudo ./nginx-einrichten.sh --refresh  nur Konfiguration neu erzeugen
#                                          (z. B. nach Stand hinzufügen)
#   sudo ./nginx-einrichten.sh --renew    nur Zertifikat prüfen/erneuern
#                                          (täglicher Timer, auch nach dem
#                                          Start - neue IP-Adresse)
#   sudo ./nginx-einrichten.sh --renew-ca CA-Zertifikat erneuern (gleicher
#                                          Schlüssel, neue 10 Jahre)
#   sudo ./nginx-einrichten.sh --auftrag  Auftrag der Kachel Zertifikats-
#                                          verwaltung abarbeiten (Path-Unit)
#   sudo ./nginx-einrichten.sh --remove   Weiterleitungen und Timer
#                                          entfernen (Zertifikate bleiben)
#   --dry-run                              Konfiguration nur ausgeben
#
# install.sh installiert dieses Skript nach /usr/local/sbin/schiessstand-nginx;
# der Hilfsdienst schiessstand-lanectl ruft es nach "Stand hinzufügen /
# löschen" mit --refresh auf.
# ============================================================================
set -euo pipefail

TLS_DIR=/etc/schiessstand/tls
ETC=/etc/schiessstand
SITE=/etc/nginx/sites-available/schiessstand
SITE_LINK=/etc/nginx/sites-enabled/schiessstand
SELF_INSTALLED=/usr/local/sbin/schiessstand-nginx
# Aufträge der Kachel Zertifikatsverwaltung (Server ohne root-Rechte legt
# request ab, schiessstand-tlsctl.path startet "--auftrag")
TLSCTL=/var/lib/schiessstand-tlsctl
# nginx über Einstellungen → Dienste abgeschaltet (schiessstand-lanectl):
# solange diese Datei existiert, wird nginx weder gestartet noch neu geladen -
# auch nicht von install.sh beim Update oder vom täglichen Zertifikats-Timer
NGINX_AUS=/etc/schiessstand/nginx-aus
RUN_USER=myshoot
[[ -f "${ETC}/update.env" ]] && . "${ETC}/update.env"
[[ -f "${ETC}/lanectl.env" ]] && . "${ETC}/lanectl.env"
STANDPC_DIR="${STANDPC_DIR:-/home/${RUN_USER}/standpc}"

MODE=install
DRY=false
for a in "$@"; do
  case "$a" in
    --refresh) MODE=refresh ;;
    --renew)   MODE=renew ;;
    --remove)  MODE=remove ;;
    --renew-ca) MODE=renewca ;;
    --auftrag) MODE=auftrag ;;
    --dry-run) DRY=true ;;
    -h|--help) sed -n '3,44p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "Unbekannte Option: $a (siehe --help)" >&2; exit 1 ;;
  esac
done

if ! $DRY && [[ $EUID -ne 0 ]]; then
  echo "Bitte als root ausführen (sudo $0 $*)." >&2
  exit 1
fi

log() { echo "    $*"; }

# ── Dienste ermitteln ────────────────────────────────────────────────────────
# port_of ":8090" / "0.0.0.0:8090" / "8090" -> 127.0.0.1:8090; ein fest
# eingetragener Host ("192.168.9.2:8090") bleibt, nginx muss genau dorthin
port_of() {
  local p="${1##*:}" h="${1%:*}"
  [[ "$p" =~ ^[0-9]+$ ]] || return 1
  [[ "$1" == *:* ]] || h=""
  case "$h" in ""|0.0.0.0|"[::]"|localhost) h=127.0.0.1 ;; esac
  echo "${h}:${p}"
}

json_val() { # json_val DATEI SCHLUESSEL
  python3 -c 'import json,sys
try: print(json.load(open(sys.argv[1])).get(sys.argv[2],""))
except Exception: pass' "$1" "$2" 2>/dev/null
}

server_port() {
  local v=""
  [[ -f "${ETC}/server.env" ]] && v="$(grep -oP '^SCHIESSSTAND_LISTEN=\K.*' "${ETC}/server.env" | tr -d '"' || true)"
  port_of "${v:-:8090}"
}

# Stand-PCs: "STAND HTTPPORT" je installiertem Dienst
standpc_list() {
  local unit cfg lane port
  for unit in /etc/systemd/system/schiessstand-standpc.service /etc/systemd/system/schiessstand-standpc-lane*.service; do
    [[ -f "$unit" ]] || continue
    cfg="$(grep -oP 'ExecStart=.*-config\s+\K\S+' "$unit" || true)"
    [[ -n "$cfg" && -f "$cfg" ]] || continue
    lane="$(json_val "$cfg" lane_no)"
    port="$(port_of "$(json_val "$cfg" http_listen)")"
    [[ "$lane" =~ ^[0-9]+$ && -n "$port" ]] || continue
    (( lane >= 1 && lane <= 99 )) || continue
    echo "$lane $port"
  done | sort -n -u
}

preisanzeige_port() {
  [[ -f /etc/systemd/system/schiessstand-preisanzeige.service && -f "${ETC}/preisanzeige.json" ]] || return 0
  port_of "$(json_val "${ETC}/preisanzeige.json" listen_addr)"
}

# Wertmaschinen: http-Ports in Instanz-Reihenfolge (wertmaschine.json = 1)
wertmaschine_ports() {
  local f n
  { [[ -f "${ETC}/wertmaschine.json" ]] && echo "1 ${ETC}/wertmaschine.json"
    for f in "${ETC}"/wertmaschine-*.json; do
      [[ -f "$f" ]] || continue
      n="${f##*/wertmaschine-}"; n="${n%.json}"
      [[ "$n" =~ ^[0-9]+$ ]] && echo "$n $f"
    done; } | sort -n | while read -r n f; do
      port_of "$(json_val "$f" http_listen)" || true
    done
}

# ── Zertifikate ──────────────────────────────────────────────────────────────
san_list() {
  local h ips
  h="$(hostname -s 2>/dev/null || hostname)"
  ips="$(ip -4 -o addr show 2>/dev/null | awk '{print $4}' | cut -d/ -f1 | grep -v '^127\.' | sort -u || true)"
  { echo "DNS:${h}"; echo "DNS:${h}.local"; echo "DNS:localhost"; echo "IP:127.0.0.1"
    for i in $ips; do echo "IP:${i}"; done; } | paste -sd, -
}

ensure_ca() {
  install -d -m 0755 "$TLS_DIR"
  if [[ -f "${TLS_DIR}/ca.crt" && -f "${TLS_DIR}/ca.key" ]]; then
    return 0
  fi
  log "Erzeuge eigene Zertifizierungsstelle (10 Jahre) ..."
  openssl req -x509 -new -nodes -newkey rsa:3072 -sha256 -days 3650 \
    -keyout "${TLS_DIR}/ca.key" -out "${TLS_DIR}/ca.crt" \
    -subj "/O=Schiessstand/CN=Schiessstand CA $(hostname -s) $(date +%Y-%m-%d)" \
    -addext "basicConstraints=critical,CA:TRUE,pathlen:0" \
    -addext "keyUsage=critical,keyCertSign,cRLSign" 2>/dev/null
  chmod 0600 "${TLS_DIR}/ca.key"
  chmod 0644 "${TLS_DIR}/ca.crt"
}

cert_needs_renew() {
  local san="$1"
  [[ -f "${TLS_DIR}/server.crt" && -f "${TLS_DIR}/server.key" ]] || return 0
  openssl x509 -checkend $((60 * 86400)) -noout -in "${TLS_DIR}/server.crt" >/dev/null 2>&1 || return 0
  [[ "$(cat "${TLS_DIR}/server.san" 2>/dev/null)" == "$san" ]] || return 0
  # mit der aktuellen CA signiert?
  openssl verify -CAfile "${TLS_DIR}/ca.crt" "${TLS_DIR}/server.crt" >/dev/null 2>&1 || return 0
  return 1
}

ensure_server_cert() {
  local san tmp
  san="$(san_list)"
  cert_needs_renew "$san" || { log "Zertifikat gültig bis $(openssl x509 -enddate -noout -in "${TLS_DIR}/server.crt" | cut -d= -f2)"; return 1; }
  log "Stelle Server-Zertifikat aus (825 Tage) für ${san//,/ } ..."
  tmp="$(mktemp -d)"
  openssl req -new -nodes -newkey rsa:2048 -sha256 \
    -keyout "${tmp}/server.key" -out "${tmp}/server.csr" \
    -subj "/O=Schiessstand/CN=$(hostname -s)" 2>/dev/null
  printf 'basicConstraints=CA:FALSE\nkeyUsage=critical,digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth\nsubjectAltName=%s\n' "$san" > "${tmp}/ext.cnf"
  openssl x509 -req -in "${tmp}/server.csr" -CA "${TLS_DIR}/ca.crt" -CAkey "${TLS_DIR}/ca.key" \
    -CAcreateserial -CAserial "${TLS_DIR}/ca.srl" -days 825 -sha256 \
    -extfile "${tmp}/ext.cnf" -out "${tmp}/server.crt" 2>/dev/null
  cat "${tmp}/server.crt" "${TLS_DIR}/ca.crt" > "${tmp}/fullchain.crt"
  install -m 0600 "${tmp}/server.key" "${TLS_DIR}/server.key"
  install -m 0644 "${tmp}/server.crt" "${TLS_DIR}/server.crt"
  install -m 0644 "${tmp}/fullchain.crt" "${TLS_DIR}/fullchain.crt"
  echo "$san" > "${TLS_DIR}/server.san"
  rm -rf "$tmp"
  return 0
}

# renew_ca: CA-Zertifikat mit DEMSELBEN Schlüssel und Namen neu ausstellen
# (neue Seriennummer, 10 Jahre ab heute). Die Server-Zertifikate bleiben
# damit gültig, und Geräte mit der alten CA vertrauen weiter, bis deren
# Laufzeit endet - das neue ca.crt sollte trotzdem verteilt werden.
renew_ca() {
  [[ -f "${TLS_DIR}/ca.crt" && -f "${TLS_DIR}/ca.key" ]] || { ensure_ca; return 0; }
  local tmp; tmp="$(mktemp -d)"
  cp -p "${TLS_DIR}/ca.crt" "${TLS_DIR}/ca-alt-$(date +%Y%m%d-%H%M%S).crt"
  openssl x509 -in "${TLS_DIR}/ca.crt" -signkey "${TLS_DIR}/ca.key" -days 3650 -sha256 \
    -set_serial "0x$(openssl rand -hex 16)" -out "${tmp}/ca.crt" 2>/dev/null
  if ! openssl x509 -in "${tmp}/ca.crt" -noout -text | grep -q "CA:TRUE"; then
    rm -rf "$tmp"; echo "neues CA-Zertifikat ohne CA-Kennzeichen" >&2; return 1
  fi
  install -m 0644 "${tmp}/ca.crt" "${TLS_DIR}/ca.crt"
  rm -rf "$tmp"
  if [[ -f "${TLS_DIR}/server.crt" ]] && openssl verify -CAfile "${TLS_DIR}/ca.crt" "${TLS_DIR}/server.crt" >/dev/null 2>&1; then
    cat "${TLS_DIR}/server.crt" "${TLS_DIR}/ca.crt" > "${TLS_DIR}/fullchain.crt"
  else
    rm -f "${TLS_DIR}/server.san"; ensure_server_cert || true
  fi
  log "CA-Zertifikat erneuert, gültig bis $(openssl x509 -enddate -noout -in "${TLS_DIR}/ca.crt" | cut -d= -f2)."
}

# tls_status ID STATE TEXT: Ergebnis für die Kachel (status.json)
tls_status() {
  python3 -c 'import json,sys,time
json.dump({"id":sys.argv[1],"state":sys.argv[2],"message":sys.argv[3],"at":time.strftime("%Y-%m-%dT%H:%M:%S%z")}, open(sys.argv[4]+".tmp","w"), ensure_ascii=False)' \
    "$1" "$2" "$3" "${TLSCTL}/status.json" && mv "${TLSCTL}/status.json.tmp" "${TLSCTL}/status.json"
  chmod 0644 "${TLSCTL}/status.json"
}

# auftrag: {"id":"…","action":"renew-ca|renew-server"} aus ${TLSCTL}/request
auftrag() {
  local req="${TLSCTL}/request" work id action msg rc=0
  [[ -f "$req" ]] || return 0
  work="$(mktemp)"; mv "$req" "$work"
  id="$(json_val "$work" id)"; action="$(json_val "$work" action)"; rm -f "$work"
  [[ "$id" =~ ^[A-Za-z0-9-]{1,64}$ ]] || id="?"
  tls_status "$id" running "läuft"
  case "$action" in
    renew-ca)     msg="$(renew_ca 2>&1)" || rc=$? ;;
    renew-server) rm -f "${TLS_DIR}/server.san"; msg="$(ensure_server_cert 2>&1)" || true ;;
    *)            tls_status "$id" error "unbekannter Auftrag"; return 0 ;;
  esac
  if (( rc == 0 )) && nginx -t -q 2>/dev/null && nginx_laden; then
    tls_status "$id" ok "$(echo "$msg" | sed 's/^ *//' | tail -1)"
  else
    tls_status "$id" error "$(echo "$msg" | sed 's/^ *//' | tail -1) (nginx nicht neu geladen)"
  fi
}

# ── nginx-Konfiguration ──────────────────────────────────────────────────────
# path_block PFAD ZIEL - Dienst unter https://server/PFAD/ veröffentlichen.
# nginx schneidet das Präfix ab (proxy_pass mit "/"), die Seiten der Dienste
# arbeiten mit relativen Adressen. Weiterleitungen und Cookie-Pfade (Admin-
# Login am Stand-PC gilt so nur für diesen Stand) bekommen das Präfix,
# X-Forwarded-Prefix nutzt die Preisanzeige für ihre absoluten Links.
path_block() { # path_block /stand01 127.0.0.1:9001
  cat <<EOF
    location = $1 { return 301 $1/\$is_args\$args; }
    location ^~ $1/ {
        proxy_pass http://$2/;
        include /etc/nginx/snippets/schiessstand-proxy.conf;
        proxy_set_header X-Forwarded-Prefix $1;
        proxy_redirect / $1/;
        proxy_cookie_path / $1/;
    }
EOF
}

# listen_lines PORT PARAMETER - IPv6 nur, wenn der Rechner IPv6 hat (sonst
# startet nginx nicht)
listen_lines() {
  echo "    listen $1 $2;"
  [[ -f /proc/net/if_inet6 ]] && echo "    listen [::]:$1 $2;"
  return 0
}

tls_lines() {
  cat <<EOF
    ssl_certificate     ${TLS_DIR}/fullchain.crt;
    ssl_certificate_key ${TLS_DIR}/server.key;
EOF
}

ca_location() {
  cat <<EOF
    location = /ca.crt {
        alias ${TLS_DIR}/ca.crt;
        default_type application/x-x509-ca-cert;
        add_header Content-Disposition 'attachment; filename="schiessstand-ca.crt"';
    }
EOF
}

proxy_snippet() {
  cat <<'EOF'
# Erzeugt von nginx-einrichten.sh - gemeinsame Proxy-Einstellungen.
# Live-Daten (SSE: Schüsse, Stand-PC-Anzeige, Weckruf) dürfen nicht gepuffert
# werden und laufen stundenlang; Uploads (Backup-Import, Firmware, Fotos)
# bis 2 GB direkt durchreichen.
proxy_http_version 1.1;
proxy_set_header Connection "";
proxy_set_header Host $http_host;
proxy_set_header X-Real-IP $remote_addr;
proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
proxy_set_header X-Forwarded-Proto $scheme;
proxy_buffering off;
proxy_cache off;
proxy_request_buffering off;
proxy_read_timeout 3600s;
proxy_send_timeout 3600s;
client_max_body_size 2g;
EOF
}

# Pfade: Stand N -> /standNN (zweistellig), Preisanzeige -> /preisanzeige,
# Wertmaschine 1 -> /wertmaschine, weitere -> /wertmaschine2, /wertmaschine3 …
lane_path() { printf '/stand%02d' "$1"; }
wm_path() { if (( $1 == 1 )); then echo /wertmaschine; else echo "/wertmaschine$1"; fi; }

build_site() {
  local sp pa n wp lane port
  sp="$(server_port)"
  echo "# Erzeugt von nginx-einrichten.sh am $(date '+%Y-%m-%d %H:%M') - nicht von Hand ändern,"
  echo "# wird bei Updates und beim Hinzufügen/Löschen von Ständen neu geschrieben."
  echo
  echo "server {"
  listen_lines 80 "default_server"
  listen_lines 443 "ssl default_server"
  echo "    server_name _;"
  tls_lines
  echo
  ca_location
  while read -r lane port; do
    [[ -n "$lane" ]] || continue
    echo
    echo "    # Stand-PC Stand ${lane}"
    path_block "$(lane_path "$lane")" "$port"
  done < <(standpc_list)
  # /stand1 -> /stand01/ (Tippfehler-Komfort)
  echo
  echo '    location ~ ^/stand([1-9])(/.*)?$ { return 301 /stand0$1$2$is_args$args; }'
  pa="$(preisanzeige_port || true)"
  if [[ -n "$pa" ]]; then
    echo
    echo "    # Preisanzeige"
    path_block /preisanzeige "$pa"
  fi
  n=0
  while read -r wp; do
    [[ -n "$wp" ]] || continue
    n=$((n + 1))
    echo
    echo "    # Wertmaschine ${n}"
    path_block "$(wm_path "$n")" "$wp"
  done < <(wertmaschine_ports)
  echo
  echo "    # Server"
  echo "    location / {"
  echo "        proxy_pass http://${sp};"
  echo "        include /etc/nginx/snippets/schiessstand-proxy.conf;"
  echo "    }"
  echo "}"
}

summary() {
  local h lane port n wp
  # Anlagen-Netz 192.168.9.x bevorzugen, sonst die erste Adresse
  h="$(ip -4 -o addr show 2>/dev/null | awk '{print $4}' | cut -d/ -f1 | grep -v '^127\.' | awk '/^192\.168\.9\./{print; f=1; exit} !a{a=$0} END{if(!f&&a)print a}')"
  h="${h:-$(hostname -s)}"
  echo "    https-Zugänge:"
  echo "      Server        https://${h}/   (auch http://${h}/)"
  while read -r lane port; do
    [[ -n "$lane" ]] && printf '      Stand %-2s      https://%s%s/\n' "$lane" "$h" "$(lane_path "$lane")"
  done < <(standpc_list)
  [[ -n "$(preisanzeige_port || true)" ]] && echo "      Preisanzeige  https://${h}/preisanzeige/"
  n=0
  while read -r wp; do
    [[ -n "$wp" ]] && { n=$((n + 1)); echo "      Wertmaschine ${n} https://${h}$(wm_path "$n")/"; }
  done < <(wertmaschine_ports)
  echo "    Alle Pfade gibt es auch über http (Port 80)."
  echo "    Zertifizierungsstelle zum Installieren auf den Geräten: http://${h}/ca.crt"
}

write_config() {
  local new
  new="$(build_site)"
  if $DRY; then
    echo "# --- /etc/nginx/snippets/schiessstand-proxy.conf"; proxy_snippet
    echo; echo "# --- ${SITE}"; echo "$new"
    return 0
  fi
  install -d /etc/nginx/snippets
  proxy_snippet > /etc/nginx/snippets/schiessstand-proxy.conf
  local old=""
  [[ -f "$SITE" ]] && old="$(grep -v '^# Erzeugt von' "$SITE" || true)"
  printf '%s\n' "$new" > "${SITE}.neu"
  ln -sfn "$SITE" "$SITE_LINK"
  # Die Debian-Vorgabeseite belegt ebenfalls Port 80 (default_server)
  if [[ -L /etc/nginx/sites-enabled/default ]]; then
    rm -f /etc/nginx/sites-enabled/default
    log "Debian-Vorgabeseite von nginx deaktiviert (Port 80 gehört jetzt dem Server)."
  fi
  mv "${SITE}.neu" "$SITE"
  if ! nginx -t -q 2>/tmp/nginx-test.$$; then
    cat /tmp/nginx-test.$$ >&2; rm -f /tmp/nginx-test.$$
    if [[ -n "$old" ]]; then echo "$old" > "$SITE"; fi
    echo "FEHLER: nginx-Konfiguration ungültig - vorherige Fassung wiederhergestellt." >&2
    return 1
  fi
  rm -f /tmp/nginx-test.$$
  if nginx_aus; then
    log "nginx-Konfiguration geschrieben (${SITE}); nginx bleibt abgeschaltet (Einstellungen → Dienste)."
    return 0
  fi
  systemctl enable -q nginx
  if systemctl is-active -q nginx; then systemctl reload nginx; else systemctl start nginx; fi
  log "nginx-Konfiguration geschrieben und geladen (${SITE})."
}

install_timer() {
  cat > /etc/systemd/system/schiessstand-tls-renew.service <<EOF
[Unit]
Description=Schiessstand: https-Zertifikat pruefen und erneuern
After=network-online.target

[Service]
Type=oneshot
ExecStart=${SELF_INSTALLED} --renew
EOF
  cat > /etc/systemd/system/schiessstand-tls-renew.timer <<'EOF'
[Unit]
Description=Schiessstand: https-Zertifikat taeglich pruefen

[Timer]
OnBootSec=5min
OnCalendar=daily
Persistent=true

[Install]
WantedBy=timers.target
EOF
  cat > /etc/systemd/system/schiessstand-tlsctl.service <<UNIT
[Unit]
Description=Schiessstand: Auftrag der Zertifikatsverwaltung abarbeiten

[Service]
Type=oneshot
ExecStart=${SELF_INSTALLED} --auftrag
TimeoutStartSec=2min
UNIT
  cat > /etc/systemd/system/schiessstand-tlsctl.path <<UNIT
[Unit]
Description=Schiessstand: Auftraege der Zertifikatsverwaltung

[Path]
PathExists=${TLSCTL}/request
Unit=schiessstand-tlsctl.service

[Install]
WantedBy=multi-user.target
UNIT
  install -d -m 2775 -o root -g "${RUN_USER}" "$TLSCTL"
  systemctl daemon-reload
  systemctl enable -q --now schiessstand-tls-renew.timer
  systemctl enable -q --now schiessstand-tlsctl.path
}

nginx_aus() { [[ -f "$NGINX_AUS" ]]; }
# nginx_laden: Konfiguration/Zertifikat übernehmen (nicht, wenn abgeschaltet)
nginx_laden() { nginx_aus && return 0; systemctl reload nginx; }

# ── Ablauf ───────────────────────────────────────────────────────────────────
case "$MODE" in
  remove)
    rm -f "$SITE_LINK" "$SITE" /etc/nginx/snippets/schiessstand-proxy.conf
    systemctl disable -q --now schiessstand-tls-renew.timer schiessstand-tlsctl.path 2>/dev/null || true
    rm -f /etc/systemd/system/schiessstand-tls-renew.{service,timer} /etc/systemd/system/schiessstand-tlsctl.{service,path}
    systemctl daemon-reload
    if command -v nginx >/dev/null && nginx -t -q 2>/dev/null; then systemctl reload nginx 2>/dev/null || true; fi
    log "Weiterleitungen entfernt (Zertifikate in ${TLS_DIR} bleiben erhalten)."
    exit 0 ;;
  renewca)
    renew_ca
    if [[ -f "$SITE" ]]; then nginx -t -q && nginx_laden; fi
    exit 0 ;;
  auftrag)
    auftrag
    exit 0 ;;
  renew)
    [[ -f "$SITE" ]] || exit 0
    ensure_ca
    if ensure_server_cert; then nginx_laden; log "nginx mit neuem Zertifikat neu geladen."; fi
    exit 0 ;;
  refresh)
    if ! $DRY && [[ ! -f "$SITE" ]]; then exit 0; fi   # nginx nicht eingerichtet
    $DRY || { ensure_ca; ensure_server_cert || true; }
    write_config
    $DRY || summary
    exit 0 ;;
esac

# install
if $DRY; then write_config; exit 0; fi
if ! command -v nginx >/dev/null; then
  log "Installiere nginx ..."
  apt-get update -qq || true
  DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=a apt-get install -y -qq \
    -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold nginx openssl
fi
ensure_ca
ensure_server_cert || true
# Skript an festen Ort (Timer, lanectl), falls von woanders aufgerufen
if [[ "$(readlink -f "$0")" != "$SELF_INSTALLED" ]]; then
  install -m 0755 "$0" "$SELF_INSTALLED"
fi
write_config
install_timer
summary
