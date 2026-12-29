#!/usr/bin/env bash
# ============================================================================
# netzwerk-umstellen.sh – Netzwerkverwaltung von connman auf NetworkManager
# umstellen, wahlweise mit DHCP oder statischer IP (kabelgebundene
# Schnittstelle). Wird am Ende von install.sh angeboten, laesst sich aber
# auch einzeln aufrufen:
#
#   sudo ./netzwerk-umstellen.sh                        # fragt alles ab
#   sudo ./netzwerk-umstellen.sh --iface enp1s0 --dhcp
#   sudo ./netzwerk-umstellen.sh --iface enp1s0 --static 192.168.9.3/24 \
#        --gateway 192.168.9.1 --dns 192.168.9.1 --yes
#   ./netzwerk-umstellen.sh --dry-run                   # nur anzeigen
#
# Ablauf:
#   1. network-manager und network-manager-gnome (Netzwerk-Symbol und
#      Verbindungseditor fuer den Desktop) installieren, solange connman das
#      Netz noch haelt
#   2. Verbindungsprofil /etc/NetworkManager/system-connections/
#      schiessstand-<iface>.nmconnection schreiben; steht die Schnittstelle
#      in /etc/network/interfaces, werden diese Zeilen auskommentiert
#      (Sicherung .bak), sonst ignoriert NetworkManager sie
#   3. Umschalten im Hintergrund (systemd-run - eine SSH-Sitzung darf dabei
#      abreissen): connman stoppen/deaktivieren, NetworkManager starten,
#      Profil aktivieren
#   4. Sicherheitsnetz: hat die Schnittstelle nach 60 s keine (bzw. nicht
#      die gewuenschte) IPv4-Adresse, wird auf connman zurueckgeschaltet.
#      Protokoll: /var/log/schiessstand-netzwerk.log
#
# Rueckgaengig von Hand: systemctl disable --now NetworkManager;
#   systemctl unmask connman; systemctl enable --now connman
# ============================================================================
set -euo pipefail

IFACE=""
MODE=""          # dhcp | static
ADDR=""          # 192.168.9.3/24
GW=""
DNS=""
YES=false
DRY=false
FORCE=false      # auch ohne connman (zum Testen mit --dry-run)
LOG=/var/log/schiessstand-netzwerk.log
WAIT_S=60

usage() { sed -n '3,30p' "$0" | sed 's/^# \{0,1\}//'; exit "${1:-0}"; }

while [[ $# -gt 0 ]]; do
  case "$1" in
    --iface)   IFACE="${2:-}"; shift 2 ;;
    --dhcp)    MODE=dhcp; shift ;;
    --static)  MODE=static; ADDR="${2:-}"; shift 2 ;;
    --gateway) GW="${2:-}"; shift 2 ;;
    --dns)     DNS="${2:-}"; shift 2 ;;
    --yes|-y)  YES=true; shift ;;
    --dry-run) DRY=true; shift ;;
    --force)   FORCE=true; shift ;;
    -h|--help) usage 0 ;;
    *) echo "Unbekannte Option: $1" >&2; usage 1 ;;
  esac
done

if ! $DRY && [[ $EUID -ne 0 ]]; then
  echo "Bitte mit sudo bzw. als root ausführen." >&2
  exit 1
fi

ask() { # ask "Frage" "Standard" -> stdout
  local reply
  if $YES; then echo "$2"; return; fi
  read -r -p "$1 [$2] " reply </dev/tty || reply=""
  echo "${reply:-$2}"
}
ask_yn() { # ask_yn "Frage" j|n
  local reply hint
  [[ "$2" == j ]] && hint="[J/n]" || hint="[j/N]"
  if $YES; then [[ "$2" == j ]]; return; fi
  read -r -p "$1 $hint " reply </dev/tty || reply=""
  reply="${reply:-$2}"
  [[ "$reply" =~ ^[jJyY] ]]
}

valid_ip()   { [[ "$1" =~ ^([0-9]{1,3})\.([0-9]{1,3})\.([0-9]{1,3})\.([0-9]{1,3})$ ]] || return 1
               local o; for o in "${BASH_REMATCH[@]:1}"; do (( o <= 255 )) || return 1; done; }
valid_cidr() { [[ "$1" =~ ^(.+)/([0-9]{1,2})$ ]] || return 1
               local ip="${BASH_REMATCH[1]}" pre="${BASH_REMATCH[2]}"   # valid_ip ueberschreibt BASH_REMATCH
               valid_ip "$ip" && (( pre >= 1 && pre <= 32 )); }

# ── connman vorhanden? ──────────────────────────────────────────────────────
connman_present() { systemctl is-active --quiet connman 2>/dev/null || dpkg -s connman &>/dev/null; }
if ! connman_present && ! $FORCE; then
  echo "    connman ist nicht installiert bzw. aktiv – nichts umzustellen."
  exit 0
fi
if systemctl is-active --quiet NetworkManager 2>/dev/null && ! systemctl is-active --quiet connman 2>/dev/null && ! $FORCE; then
  echo "    NetworkManager läuft bereits, connman ist aus – nichts umzustellen."
  exit 0
fi

# ── Schnittstelle ───────────────────────────────────────────────────────────
wired_ifaces() {
  local d n
  for d in /sys/class/net/*; do
    n="$(basename "$d")"
    [[ "$n" == lo || -d "$d/wireless" || ! -e "$d/device" ]] && continue
    echo "$n"
  done
}
mapfile -t IFS_LIST < <(wired_ifaces)
DEF_IF="$(ip -4 route show default 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="dev"){print $(i+1); exit}}')"
[[ -z "$DEF_IF" && ${#IFS_LIST[@]} -gt 0 ]] && DEF_IF="${IFS_LIST[0]}"
if [[ -z "$IFACE" ]]; then
  echo "    Kabelgebundene Schnittstellen: ${IFS_LIST[*]:-keine gefunden}"
  IFACE="$(ask "Schnittstelle" "${DEF_IF}")"
fi
[[ -n "$IFACE" && -e "/sys/class/net/$IFACE" ]] || { echo "Schnittstelle '$IFACE' gibt es nicht." >&2; exit 1; }
[[ -d "/sys/class/net/$IFACE/wireless" ]] && { echo "'$IFACE' ist eine WLAN-Schnittstelle – dieses Skript stellt nur kabelgebundene um." >&2; exit 1; }

# ── DHCP oder statisch ──────────────────────────────────────────────────────
CUR_ADDR="$(ip -4 -o addr show dev "$IFACE" 2>/dev/null | awk '{print $4; exit}')"
CUR_GW="$(ip -4 route show default dev "$IFACE" 2>/dev/null | awk '{print $3; exit}')"
CUR_DNS="$(awk '/^nameserver/{print $2; exit}' /etc/resolv.conf 2>/dev/null || true)"
[[ "$CUR_DNS" == 127.* || -z "$CUR_DNS" ]] && CUR_DNS="$CUR_GW"   # connman-DNS-Proxy

if [[ -z "$MODE" ]]; then
  echo "    Aktuell: ${CUR_ADDR:-keine IPv4-Adresse}${CUR_GW:+, Gateway $CUR_GW}"
  m="$(ask "IP-Adresse per DHCP oder statisch? (dhcp/statisch)" "statisch")"
  case "${m,,}" in d|dhcp) MODE=dhcp ;; s|static|statisch) MODE=static ;; *) echo "Bitte dhcp oder statisch." >&2; exit 1 ;; esac
fi
if [[ "$MODE" == static ]]; then
  [[ -z "$ADDR" ]] && ADDR="$(ask "IP-Adresse mit Präfix (z.B. 192.168.9.3/24)" "${CUR_ADDR:-192.168.9.3/24}")"
  [[ "$ADDR" == */* ]] || ADDR="$ADDR/24"
  valid_cidr "$ADDR" || { echo "Ungültige Adresse: $ADDR" >&2; exit 1; }
  [[ -z "$GW" ]] && GW="$(ask "Gateway" "${CUR_GW:-192.168.9.1}")"
  valid_ip "$GW" || { echo "Ungültiges Gateway: $GW" >&2; exit 1; }
  [[ -z "$DNS" ]] && DNS="$(ask "DNS-Server (mehrere mit Komma)" "${CUR_DNS:-$GW}")"
  for d in ${DNS//,/ }; do valid_ip "$d" || { echo "Ungültiger DNS-Server: $d" >&2; exit 1; }; done
fi

# ── Profil ──────────────────────────────────────────────────────────────────
CON="schiessstand-${IFACE}"
KEYFILE="/etc/NetworkManager/system-connections/${CON}.nmconnection"
UUID="$(cat /proc/sys/kernel/random/uuid)"
if [[ "$MODE" == static ]]; then
  IPV4="method=manual
address1=${ADDR},${GW}
dns=$(echo "${DNS//,/;}" | tr -d ' ');"
else
  IPV4="method=auto"
fi
PROFILE="[connection]
id=${CON}
uuid=${UUID}
type=ethernet
interface-name=${IFACE}
autoconnect=true
autoconnect-priority=100

[ethernet]

[ipv4]
${IPV4}

[ipv6]
method=auto
"

echo ""
echo "    Schnittstelle : ${IFACE}"
if [[ "$MODE" == static ]]; then
  echo "    IPv4          : statisch ${ADDR}, Gateway ${GW}, DNS ${DNS}"
else
  echo "    IPv4          : DHCP"
fi
echo "    Profil        : ${KEYFILE}"
if [[ "$MODE" == static && -n "$CUR_ADDR" && "${CUR_ADDR}" != "${ADDR}" ]]; then
  echo "    Hinweis       : Die Adresse ändert sich von ${CUR_ADDR} auf ${ADDR} – eine SSH-Sitzung bricht dann ab."
fi

if $DRY; then
  echo ""
  echo "--dry-run: es wird nichts verändert. Profil wäre:"
  echo "$PROFILE" | sed 's/^/      /'
  grep -qE "^[[:space:]]*(iface|auto|allow-hotplug)[[:space:]]+${IFACE}([[:space:]]|$)" /etc/network/interfaces 2>/dev/null \
    && echo "      /etc/network/interfaces: Einträge für ${IFACE} würden auskommentiert."
  exit 0
fi

ask_yn "Netzwerk jetzt auf NetworkManager umstellen?" j || { echo "    Abgebrochen – nichts verändert."; exit 0; }

# ── 1. Paket (connman hält das Netz noch) ──────────────────────────────────
NM_PKGS=()
for p in network-manager network-manager-gnome; do
  dpkg -s "$p" &>/dev/null || NM_PKGS+=("$p")
done
if (( ${#NM_PKGS[@]} > 0 )); then
  echo "    Installiere ${NM_PKGS[*]} ..."
  apt-get update -qq || true
  DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=a apt-get install -y -qq \
    -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold "${NM_PKGS[@]}"
fi
# Das Paket startet NetworkManager sofort - bis zum Umschalten anhalten,
# damit er connman nicht dazwischenfunkt
systemctl stop NetworkManager 2>/dev/null || true

# ── 2. Profil + /etc/network/interfaces ────────────────────────────────────
install -d -m 755 /etc/NetworkManager/system-connections
umask 077
printf '%s' "$PROFILE" > "$KEYFILE"
chmod 600 "$KEYFILE"
umask 022
if grep -qE "^[[:space:]]*(iface|auto|allow-hotplug)[[:space:]]+${IFACE}([[:space:]]|$)" /etc/network/interfaces 2>/dev/null; then
  cp -a /etc/network/interfaces /etc/network/interfaces.bak
  # Stanza "iface IFACE ..." samt eingerueckter Folgezeilen sowie auto/allow-hotplug
  awk -v ifc="$IFACE" '
    /^[[:space:]]*(auto|allow-hotplug)[[:space:]]/ { n=split($0,a," "); hit=0; rest=""
      for(i=2;i<=n;i++) { if(a[i]==ifc) hit=1; else rest=rest " " a[i] }
      if(hit){ print "# (NetworkManager) " $0; if(rest!="") print a[1] rest; next } }
    /^[[:space:]]*iface[[:space:]]/ { inb = ($2==ifc) }
    /^[^[:space:]#]/ && !/^[[:space:]]*iface[[:space:]]/ { inb=0 }
    inb { print "# (NetworkManager) " $0; next }
    { print }' /etc/network/interfaces.bak > /etc/network/interfaces
  echo "    /etc/network/interfaces: Einträge für ${IFACE} auskommentiert (Sicherung interfaces.bak)."
fi

# ── 3./4. Umschalten im Hintergrund mit Ruecksprung ────────────────────────
WANT=""
[[ "$MODE" == static ]] && WANT="${ADDR%/*}"
cat > /run/schiessstand-netzwerk-umstellen.sh <<EOF
#!/bin/sh
exec >>"${LOG}" 2>&1
echo "\$(date '+%F %T') Umstellung connman -> NetworkManager (${IFACE}, ${MODE}${WANT:+ ${ADDR}})"
RESOLV_LINK=""
[ -L /etc/resolv.conf ] && RESOLV_LINK="\$(readlink /etc/resolv.conf)"
systemctl stop connman
systemctl disable connman
systemctl mask connman
case "\$RESOLV_LINK" in *connman*) rm -f /etc/resolv.conf ;; esac
systemctl enable NetworkManager
systemctl restart NetworkManager
sleep 3
nmcli connection reload
nmcli connection up "${CON}" || true
i=0
while [ \$i -lt ${WAIT_S} ]; do
  A="\$(ip -4 -o addr show dev ${IFACE} | awk '{print \$4}' | cut -d/ -f1)"
  if [ -n "\$A" ] && { [ -z "${WANT}" ] || echo "\$A" | grep -qx "${WANT}"; }; then
    echo "\$(date '+%F %T') OK: ${IFACE} hat \$A – NetworkManager bleibt aktiv"
    exit 0
  fi
  sleep 2; i=\$((i+2))
done
echo "\$(date '+%F %T') FEHLER: ${IFACE} ohne ${WANT:-IPv4-Adresse} nach ${WAIT_S} s – zurück auf connman"
systemctl disable --now NetworkManager
systemctl unmask connman
[ -n "\$RESOLV_LINK" ] && [ ! -e /etc/resolv.conf ] && ln -s "\$RESOLV_LINK" /etc/resolv.conf
systemctl enable --now connman
exit 1
EOF
chmod 700 /run/schiessstand-netzwerk-umstellen.sh
systemctl reset-failed schiessstand-netzwerk-umstellen 2>/dev/null || true
systemd-run --unit=schiessstand-netzwerk-umstellen --collect /run/schiessstand-netzwerk-umstellen.sh >/dev/null

echo ""
echo "    Umstellung läuft im Hintergrund (bis zu ${WAIT_S} s)."
if [[ "$MODE" == static ]]; then
  echo "    Danach ist der Rechner unter ${ADDR%/*} erreichbar."
else
  echo "    Danach bezieht der Rechner seine Adresse per DHCP."
fi
echo "    Kommt keine Verbindung zustande, schaltet er von selbst auf connman zurück."
echo "    Protokoll: ${LOG}   (Ergebnis: tail ${LOG})"
