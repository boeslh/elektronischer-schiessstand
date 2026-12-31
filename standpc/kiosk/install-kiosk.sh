#!/usr/bin/env bash
# ============================================================================
# install-kiosk.sh – Anzeige-Rechner am Stand als Kiosk einrichten
#
# Richtet einen Debian-Rechner (Mini-PC) so ein, dass er nach dem Einschalten
# ohne Anmeldung und ohne Maus direkt die Schützenanzeige seines Stands zeigt:
#   - automatische Anmeldung des Benutzers "anzeige" auf tty1
#   - X ohne Desktop, Chromium im Vollbild (--kiosk), Mauszeiger aus
#   - NumLock an, Bildschirmschoner/Abschalten aus
#   - wartet, bis der Stand-PC antwortet; startet Chromium nach einem
#     Absturz neu, ohne "Wiederherstellen?"-Leiste
# Bedienung dann per Nummernpad (Tastenhilfe: * drücken).
#
# Verwendung (als root, Rechner braucht Internet oder lokalen Paketspiegel):
#   sudo ./install-kiosk.sh --stand 3
#   sudo ./install-kiosk.sh --stand 3 --server 192.168.9.2
#   sudo ./install-kiosk.sh --stand 3 --https
#   sudo ./install-kiosk.sh --url http://192.168.9.2:9003
#   sudo ./install-kiosk.sh --remove
#
# Optionen:
#   --stand N        Standnummer, Adresse wird http://<server>:<9000+N>
#   --server IP      Server-Rechner (Standard 192.168.9.2)
#   --https          über den https-Zugang des Servers (nginx-einrichten.sh):
#                    https://<server>/standNN/; das CA-Zertifikat wird von
#                    http://<server>/ca.crt geholt und für Chromium und curl
#                    installiert (auch bei --url https://...)
#   --url URL        Adresse direkt angeben (statt --stand/--server)
#   --user NAME      Kiosk-Benutzer (Standard: anzeige)
#   --no-packages    keine Pakete installieren
#   --remove         automatische Anmeldung und Kiosk-Start entfernen
#
# Wartung am Rechner: Strg+Alt+F2 öffnet eine Textkonsole zum Anmelden,
# Strg+Alt+F1 führt zurück zur Anzeige.
# ============================================================================
set -euo pipefail

STAND=""
SERVER="192.168.9.2"
URL=""
KUSER="anzeige"
PACKAGES=true
REMOVE=false
HTTPS=false

usage() { sed -n '2,36p' "$0" | sed 's/^# \{0,1\}//'; exit "${1:-0}"; }

while [ $# -gt 0 ]; do
  case "$1" in
    --stand)       STAND="${2:-}"; shift 2 ;;
    --server)      SERVER="${2:-}"; shift 2 ;;
    --url)         URL="${2:-}"; shift 2 ;;
    --user)        KUSER="${2:-}"; shift 2 ;;
    --no-packages) PACKAGES=false; shift ;;
    --remove)      REMOVE=true; shift ;;
    --https)       HTTPS=true; shift ;;
    -h|--help)     usage 0 ;;
    *) echo "Unbekannte Option: $1" >&2; usage 1 ;;
  esac
done

[ "$(id -u)" -eq 0 ] || { echo "Bitte mit sudo bzw. als root ausführen." >&2; exit 1; }

CONF=/etc/schiessstand-kiosk.conf
LIBDIR=/usr/local/lib/schiessstand-kiosk
GETTY_DIR=/etc/systemd/system/getty@tty1.service.d
MARK="# schiessstand-kiosk"

if $REMOVE; then
  rm -f "$GETTY_DIR/autologin.conf"
  rmdir "$GETTY_DIR" 2>/dev/null || true
  if [ -f "$CONF" ]; then
    # shellcheck disable=SC1090
    . "$CONF"
    home=$(getent passwd "${KIOSK_USER:-$KUSER}" | cut -d: -f6 || true)
    [ -n "$home" ] && [ -f "$home/.bash_profile" ] && sed -i "/$MARK/d" "$home/.bash_profile"
  fi
  rm -rf "$LIBDIR" "$CONF"
  systemctl daemon-reload
  echo "Kiosk-Start entfernt (Benutzer und Pakete bleiben). Wirksam nach Neustart."
  exit 0
fi

if [ -z "$URL" ]; then
  [[ "$STAND" =~ ^[0-9]+$ ]] && [ "$STAND" -ge 1 ] && [ "$STAND" -le 99 ] \
    || { echo "Bitte --stand N (1–99) oder --url angeben." >&2; usage 1; }
  if $HTTPS; then URL="$(printf 'https://%s/stand%02d/' "$SERVER" "$STAND")"; else URL="http://${SERVER}:$((9000 + STAND))"; fi
fi
URL="${URL%/}"
[[ "$URL" =~ ^https?://[A-Za-z0-9.:-]+(/.*)?$ ]] || { echo "Ungültige Adresse: $URL" >&2; exit 1; }
[[ "$KUSER" =~ ^[a-z_][a-z0-9_-]*$ ]] || { echo "Ungültiger Benutzername: $KUSER" >&2; exit 1; }

echo "== Kiosk für $URL (Benutzer $KUSER)"

# ── 1. Pakete ───────────────────────────────────────────────────────────────
if $PACKAGES; then
  echo "== Pakete installieren"
  apt-get update
  DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
    xserver-xorg xinit x11-xserver-utils numlockx matchbox-window-manager \
    chromium fonts-dejavu-core curl ca-certificates libnss3-tools
fi
command -v chromium >/dev/null || { echo "chromium fehlt (ohne --no-packages erneut aufrufen)." >&2; exit 1; }

# ── 2. Benutzer ─────────────────────────────────────────────────────────────
if ! id "$KUSER" >/dev/null 2>&1; then
  echo "== Benutzer $KUSER anlegen"
  adduser --disabled-password --gecos "Schiessstand-Anzeige" "$KUSER"
fi
usermod -aG video,input,audio "$KUSER"
KHOME=$(getent passwd "$KUSER" | cut -d: -f6)

# ── 2b. CA-Zertifikat des https-Zugangs ─────────────────────────────────────
# Eigene Zertifizierungsstelle der Anlage (nginx-einrichten.sh): ins System
# (curl beim Warten auf den Stand-PC) und in die NSS-Datenbank des Kiosk-
# Benutzers (Chromium) - sonst zeigt Chromium nur die Zertifikatswarnung.
if [[ "$URL" == https://* ]]; then
  CA_HOST="${URL#https://}"; CA_HOST="${CA_HOST%%/*}"; CA_HOST="${CA_HOST%:*}"
  echo "== CA-Zertifikat von http://${CA_HOST}/ca.crt installieren"
  tmpca=$(mktemp)
  if curl -fsS --max-time 10 -o "$tmpca" "http://${CA_HOST}/ca.crt" && grep -q "BEGIN CERTIFICATE" "$tmpca"; then
    echo "   Fingerabdruck: $(openssl x509 -in "$tmpca" -noout -fingerprint -sha256 2>/dev/null | cut -d= -f2)"
    install -m 0644 "$tmpca" /usr/local/share/ca-certificates/schiessstand-ca.crt
    update-ca-certificates >/dev/null
    if command -v certutil >/dev/null; then
      sudo -u "$KUSER" mkdir -p "$KHOME/.pki/nssdb"
      [ -f "$KHOME/.pki/nssdb/cert9.db" ] || sudo -u "$KUSER" certutil -d "sql:$KHOME/.pki/nssdb" -N --empty-password
      sudo -u "$KUSER" certutil -d "sql:$KHOME/.pki/nssdb" -D -n schiessstand-ca 2>/dev/null || true
      sudo -u "$KUSER" certutil -d "sql:$KHOME/.pki/nssdb" -A -t "C,," -n schiessstand-ca -i "$tmpca"
    else
      echo "   WARNUNG: certutil fehlt (libnss3-tools) – Chromium zeigt eine Zertifikatswarnung." >&2
    fi
  else
    echo "   WARNUNG: CA-Zertifikat nicht abrufbar – Chromium zeigt eine Zertifikatswarnung." >&2
  fi
  rm -f "$tmpca"
fi

# ── 3. Konfiguration + Sitzungsskript ───────────────────────────────────────
cat > "$CONF" <<EOF
# Schützenanzeige-Kiosk (install-kiosk.sh). Änderung wirkt nach Neustart.
KIOSK_URL="$URL"
KIOSK_USER="$KUSER"
EOF

mkdir -p "$LIBDIR"
cat > "$LIBDIR/session" <<'EOF'
#!/bin/sh
# X-Sitzung des Kiosks (gestartet über startx aus ~/.bash_profile)
. /etc/schiessstand-kiosk.conf

xset s off
xset s noblank
xset -dpms
numlockx on
matchbox-window-manager -use_titlebar no -use_cursor no &

# Warten, bis der Stand-PC antwortet (Server fährt evtl. noch hoch)
until curl -fsS -o /dev/null --max-time 3 "$KIOSK_URL/status"; do sleep 3; done

PREFS="$HOME/.config/chromium/Default/Preferences"
while true; do
  # nach Absturz/Stromausfall keine "Seiten wiederherstellen?"-Leiste
  [ -f "$PREFS" ] && sed -i 's/"exited_cleanly":false/"exited_cleanly":true/; s/"exit_type":"[^"]*"/"exit_type":"Normal"/' "$PREFS"
  chromium --kiosk --no-first-run --noerrdialogs --disable-infobars \
    --disable-session-crashed-bubble --disable-translate \
    --disable-features=Translate,TranslateUI --overscroll-history-navigation=0 \
    --disable-pinch --password-store=basic --check-for-update-interval=31536000 \
    "$KIOSK_URL/"
  sleep 2
done
EOF
chmod 755 "$LIBDIR/session"

# ── 4. Automatische Anmeldung auf tty1 + Start von X ────────────────────────
mkdir -p "$GETTY_DIR"
cat > "$GETTY_DIR/autologin.conf" <<EOF
[Service]
ExecStart=
ExecStart=-/sbin/agetty --autologin $KUSER --noclear %I \$TERM
EOF

touch "$KHOME/.bash_profile"
sed -i "/$MARK/d" "$KHOME/.bash_profile"
echo "[ -z \"\$DISPLAY\" ] && [ \"\$(tty)\" = /dev/tty1 ] && exec startx $LIBDIR/session -- -nocursor -nolisten tcp $MARK" >> "$KHOME/.bash_profile"
chown "$KUSER:" "$KHOME/.bash_profile"

# Ein grafischer Anmeldebildschirm (Desktop-Installation) würde tty1 belegen
if systemctl is-enabled display-manager.service >/dev/null 2>&1; then
  echo "== Desktop-Anmeldung gefunden: Rechner startet künftig ohne Desktop (multi-user.target)"
  systemctl set-default multi-user.target
fi

systemctl daemon-reload
echo
echo "Fertig. Nach einem Neustart zeigt der Rechner $URL."
echo "Neustart jetzt: sudo reboot"
