#!/usr/bin/env bash
# ============================================================================
# schiessstand-lanectl – lokale Stand-PC-Dienste anlegen/löschen (root)
#
# Der Verwaltungsserver läuft ohne root-Rechte. Für "Stand hinzufügen /
# löschen" in den Einstellungen legt er einen Auftrag (JSON) in
# /var/lib/schiessstand-lanectl/request ab; schiessstand-lanectl.path startet
# dieses Skript. Ergebnis: status.json im selben Verzeichnis.
#
# Auftrag: {"id":"…","action":"create|delete","lane":N,
#           "transport":"tcp|adapter|tcp+adapter|serial|both" (optional),
#           "adapter":"HOST:PORT" (optional)}
#
#   create: Stand 1 → config.json / schiessstand-standpc
#           Stand N → config-laneNN.json (aus config.json per create-lane.sh,
#                     eine vorhandene Datei bleibt erhalten) /
#                     schiessstand-standpc-laneNN
#   delete: Dienst stoppen, deaktivieren, Unit entfernen; config-laneNN.json
#           wird nach standpc/geloeschte-staende/ verschoben (Stand 1:
#           config.json bleibt, sie ist die Vorlage für neue Stände)
#
# Seit 1.5: Dienste ein-/ausschalten (Einstellungen → Dienste)
# Auftrag: {"id":"…","action":"enable|disable|restart","unit":"…"}
#   unit: schiessstand-preisanzeige, schiessstand-wertmaschine[-N],
#         schiessstand-standpc[-laneNN] oder nginx (feste Liste, der
#         Verwaltungsserver selbst ist nicht dabei)
#   enable:  systemctl enable --now; nginx: Markierung /etc/schiessstand/
#            nginx-aus entfernen, ist der https-Zugang noch nicht
#            eingerichtet, nginx-einrichten.sh ausführen (installiert nginx,
#            braucht dafür Internet)
#   disable: systemctl disable --now; nginx: zusätzlich Markierung anlegen,
#            damit Update/Zertifikats-Timer nginx nicht wieder starten
#   restart: systemctl restart (nur laufende bzw. aktivierte Dienste)
#
# Alle Eingaben werden streng geprüft (Stand 1–99, feste Aktionen/Transporte,
# Adapter HOST:PORT) - das Skript führt nichts aus dem Auftrag direkt aus.
# ============================================================================
set -uo pipefail

RUN_USER=myshoot
[[ -f /etc/schiessstand/update.env ]] && . /etc/schiessstand/update.env
STANDPC_DIR="/home/${RUN_USER}/standpc"
[[ -f /etc/schiessstand/lanectl.env ]] && . /etc/schiessstand/lanectl.env
STATE=/var/lib/schiessstand-lanectl
REQ="${STATE}/request"
STATUS="${STATE}/status.json"
LOG="${STATE}/lanectl.log"

[[ -f "$REQ" ]] || exit 0
WORK="$(mktemp -d)"
mv "$REQ" "${WORK}/request.json"   # Auftrag sofort entfernen (Path-Unit nicht erneut auslösen)

status() { # status STATE MESSAGE
  python3 - "$1" "$2" "${ID:-}" "${ACTION:-}" "${LANE:-}" "${UNIT:-}" > "${STATUS}.tmp" <<'PY'
import json, sys, datetime
state, msg, id_, action, lane, unit = sys.argv[1:7]
print(json.dumps({"id": id_, "action": action, "lane": int(lane) if lane.isdigit() else None,
                  "unit": unit if unit not in ("", "-") else None,
                  "state": state, "message": msg,
                  "at": datetime.datetime.now().astimezone().isoformat()}, ensure_ascii=False))
PY
  chgrp "${RUN_USER}" "${STATUS}.tmp" 2>/dev/null; chmod 664 "${STATUS}.tmp"
  mv "${STATUS}.tmp" "${STATUS}"
}
fail() { echo "FEHLER: $1" >> "$LOG"; status error "$1"; rm -rf "$WORK"; exit 1; }

# ── Auftrag lesen und prüfen ────────────────────────────────────────────────
PARSED="$(python3 - "${WORK}/request.json" <<'PY'
import json, re, sys
try:
    r = json.load(open(sys.argv[1]))
except Exception:
    print("ERR ungültiger Auftrag"); sys.exit()
id_ = str(r.get("id", ""))
action = r.get("action")
lane = r.get("lane")
transport = r.get("transport") or ""
adapter = r.get("adapter") or ""
if not re.fullmatch(r"[A-Za-z0-9-]{1,64}", id_): print("ERR ungültige Auftrags-ID"); sys.exit()
if action in ("enable", "disable", "restart"):
    unit = r.get("unit")
    if not isinstance(unit, str) or not re.fullmatch(
            r"nginx|schiessstand-(preisanzeige|wertmaschine(-[0-9]{1,2})?|standpc(-lane[0-9]{2})?)", unit):
        print("ERR unzulässiger Dienst"); sys.exit()
    print("OK", id_, action, 0, "-", "-", unit); sys.exit()
if action not in ("create", "delete"): print("ERR unbekannte Aktion"); sys.exit()
if not isinstance(lane, int) or not 1 <= lane <= 99: print("ERR Standnummer 1–99"); sys.exit()
if transport not in ("", "tcp", "adapter", "tcp+adapter", "serial", "both"): print("ERR ungültiger Transport"); sys.exit()
if adapter and not re.fullmatch(r"[A-Za-z0-9.-]{1,253}:[0-9]{1,5}", adapter): print("ERR ungültige Adapter-Adresse"); sys.exit()
if transport in ("adapter", "tcp+adapter") and not adapter: print("ERR Adapter-Adresse fehlt"); sys.exit()
print("OK", id_, action, lane, transport or "-", adapter or "-", "-")
PY
)"
read -r OK ID ACTION LANE TRANSPORT ADAPTER UNIT <<< "$PARSED"
if [[ "$OK" != "OK" ]]; then
  ID=""; UNIT=""; fail "${PARSED#ERR }"
fi
[[ "$UNIT" == "-" ]] && UNIT=""

# ── Dienst ein-/ausschalten, neu starten ────────────────────────────────────
if [[ -n "$UNIT" ]]; then
  LANE=""
  echo "$(date '+%F %T') ${ACTION} ${UNIT}" >> "$LOG"
  status running "läuft"
  NGINX_AUS=/etc/schiessstand/nginx-aus
  if [[ "$UNIT" == "nginx" ]]; then
    case "$ACTION" in
    enable)
      rm -f "$NGINX_AUS"
      if [[ -f /etc/nginx/sites-available/schiessstand ]] && command -v nginx >/dev/null; then
        nginx -t -q >> "$LOG" 2>&1 || fail "nginx-Konfiguration ungültig (siehe ${LOG})"
        systemctl enable --now nginx >> "$LOG" 2>&1 || fail "nginx konnte nicht gestartet werden (siehe ${LOG})"
        # Weiterleitungen an die aktuell installierten Dienste anpassen
        [[ -x /usr/local/sbin/schiessstand-nginx ]] && /usr/local/sbin/schiessstand-nginx --refresh >> "$LOG" 2>&1
        status ok "nginx (https-Zugang) eingeschaltet"
      else
        SETUP=/usr/local/sbin/schiessstand-nginx
        [[ -x "$SETUP" ]] || SETUP="$(dirname "$STANDPC_DIR")/nginx-einrichten.sh"
        [[ -x "$SETUP" ]] || fail "nginx-einrichten.sh nicht gefunden"
        "$SETUP" >> "$LOG" 2>&1 \
          || fail "https-Zugang konnte nicht eingerichtet werden – nginx-Paket braucht Internet (siehe ${LOG})"
        status ok "https-Zugang eingerichtet, nginx läuft"
      fi
      ;;
    disable)
      command -v nginx >/dev/null || fail "nginx ist nicht installiert"
      touch "$NGINX_AUS"
      systemctl disable --now nginx >> "$LOG" 2>&1 || fail "nginx konnte nicht gestoppt werden (siehe ${LOG})"
      status ok "nginx (https-Zugang) abgeschaltet"
      ;;
    restart)
      [[ -f "$NGINX_AUS" ]] && fail "nginx ist abgeschaltet – erst einschalten"
      nginx -t -q >> "$LOG" 2>&1 || fail "nginx-Konfiguration ungültig (siehe ${LOG})"
      systemctl restart nginx >> "$LOG" 2>&1 || fail "nginx konnte nicht neu gestartet werden (siehe ${LOG})"
      status ok "nginx neu gestartet"
      ;;
    esac
  else
    [[ -f "/etc/systemd/system/${UNIT}.service" ]] || fail "Dienst ${UNIT} ist nicht installiert"
    case "$ACTION" in
    enable)  systemctl enable --now "${UNIT}.service" >> "$LOG" 2>&1 || fail "${UNIT} konnte nicht gestartet werden (siehe ${LOG})"
             status ok "${UNIT} eingeschaltet" ;;
    disable) systemctl disable --now "${UNIT}.service" >> "$LOG" 2>&1 || fail "${UNIT} konnte nicht gestoppt werden (siehe ${LOG})"
             status ok "${UNIT} abgeschaltet" ;;
    restart) systemctl restart "${UNIT}.service" >> "$LOG" 2>&1 || fail "${UNIT} konnte nicht neu gestartet werden (siehe ${LOG})"
             status ok "${UNIT} neu gestartet" ;;
    esac
  fi
  rm -rf "$WORK"
  exit 0
fi
[[ "$TRANSPORT" == "-" ]] && TRANSPORT=""
[[ "$ADAPTER" == "-" ]] && ADAPTER=""

PADDED="$(printf '%02d' "$LANE")"
if [[ "$LANE" == "1" ]]; then
  NAME="schiessstand-standpc"; CFG="${STANDPC_DIR}/config.json"
else
  NAME="schiessstand-standpc-lane${PADDED}"; CFG="${STANDPC_DIR}/config-lane${PADDED}.json"
fi
echo "$(date '+%F %T') ${ACTION} Stand ${LANE} (${NAME})" >> "$LOG"
status running "läuft"

case "$ACTION" in
create)
  [[ -x "${STANDPC_DIR}/standpc_bin" ]] || fail "standpc_bin fehlt in ${STANDPC_DIR}"
  if [[ "$LANE" != "1" && ! -f "$CFG" ]]; then
    args=(--lane "$LANE")
    [[ -n "$TRANSPORT" ]] && args+=(--transport "$TRANSPORT")
    [[ -n "$ADAPTER" ]] && args+=(--adapter "$ADAPTER")
    sudo -u "${RUN_USER}" "${STANDPC_DIR}/create-lane.sh" "${args[@]}" >> "$LOG" 2>&1 \
      || fail "Konfiguration für Stand ${LANE} konnte nicht erzeugt werden (siehe ${LOG})"
  fi
  [[ -f "$CFG" ]] || fail "Konfiguration ${CFG} fehlt"
  "${STANDPC_DIR}/install-service.sh" --config "$CFG" --name "$NAME" --user "${RUN_USER}" --no-build >> "$LOG" 2>&1 \
    || fail "Dienst ${NAME} konnte nicht eingerichtet werden (siehe ${LOG})"
  status ok "Dienst ${NAME} eingerichtet und gestartet"
  ;;
delete)
  "${STANDPC_DIR}/install-service.sh" --name "$NAME" --uninstall >> "$LOG" 2>&1 \
    || fail "Dienst ${NAME} konnte nicht entfernt werden (siehe ${LOG})"
  msg="Dienst ${NAME} entfernt"
  if [[ "$LANE" != "1" && -f "$CFG" ]]; then
    dest="${STANDPC_DIR}/geloeschte-staende"
    install -d -o "${RUN_USER}" -g "${RUN_USER}" "$dest"
    mv "$CFG" "${dest}/config-lane${PADDED}-$(date +%Y%m%d-%H%M%S).json"
    msg="${msg}, Konfiguration nach geloeschte-staende/ verschoben"
  fi
  status ok "$msg"
  ;;
esac
# https-Zugang (nginx-einrichten.sh): Pfad /standNN/ des Stands anlegen/entfernen
if [[ -x /usr/local/sbin/schiessstand-nginx ]]; then
  /usr/local/sbin/schiessstand-nginx --refresh >> "$LOG" 2>&1 || echo "nginx-Konfiguration nicht aktualisiert" >> "$LOG"
fi
rm -rf "$WORK"
exit 0
