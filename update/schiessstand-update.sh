#!/usr/bin/env bash
# ============================================================================
# schiessstand-update – Update von GitHub bzw. Rueckkehr zur vorherigen
# Version (Update-Kachel, server/update.go).
#
# Laeuft als root (schiessstand-update.service), gestartet von
# schiessstand-update.path, sobald der Server einen Auftrag nach
#   /var/lib/schiessstand-update/request
# schreibt (Zeilen key=value):
#   action=update   version=1.2.0
#   action=zip      version=1.2.0 [commit=<sha>]   (Archiv upload.zip, vom
#                   Server geprueft; z.B. GitHub "Download ZIP" von main)
#   action=rollback id=20261204-201500
# Der Fortschritt steht in status.json/update.log im selben Verzeichnis, die
# Kachel liest beides. Bewusst ein eigener Dienst: der Server wird waehrend
# des Updates neu gestartet, das Update laeuft davon unabhaengig weiter.
#
# Update:   1. Datenbank sichern (Pflicht - schlaegt das fehl, bricht das
#              Update ab), 2. Programme + Liste der Migrationen sichern
#              (Rueckkehr-Punkt), 3. Stand v<version> von GitHub laden
#              bzw. upload.zip entpacken, 4. install.sh --auto-update (baut,
#              migriert, startet neu), 5. Herkunft in release-source.json.
# Rueckkehr: Programme des Rueckkehr-Punkts zurueckspielen; die Datenbank-
#              Sicherung nur, wenn seitdem Migrationen hinzugekommen sind
#              (sonst gehen keine Daten verloren). Vorher wird der aktuelle
#              Stand der Datenbank noch einmal gesichert.
# ============================================================================
set -uo pipefail

STATE_DIR=/var/lib/schiessstand-update
REQ="${STATE_DIR}/request"
STATUS="${STATE_DIR}/status.json"
LOG="${STATE_DIR}/update.log"
RUN_USER=myshoot
REPO=boeslh/elektronischer-schiessstand
[[ -f /etc/schiessstand/update.env ]] && . /etc/schiessstand/update.env
HOME_DIR="/home/${RUN_USER}"
BACKUP_ROOT="${HOME_DIR}/update-backups"
DB_BACKUPS="${HOME_DIR}/db-backups"
COMPONENTS=(server standpc preisanzeige wertmaschine)
KEEP_POINTS=5

ACTION=""; VERSION=""; ID=""; COMMIT=""; FROM=""; STARTED="$(date -Iseconds)"

json_str() { python3 -c 'import json,sys; print(json.dumps(sys.argv[1]))' "$1"; }

status() { # status <state> <schritt>
  local tmp="${STATUS}.tmp"
  printf '{"state":%s,"action":%s,"from":%s,"to":%s,"id":%s,"step":%s,"started":%s,"updated":%s}\n' \
    "$(json_str "$1")" "$(json_str "$ACTION")" "$(json_str "$FROM")" "$(json_str "$VERSION")" \
    "$(json_str "$ID")" "$(json_str "$2")" "$(json_str "$STARTED")" "$(json_str "$(date -Iseconds)")" > "$tmp"
  chmod 644 "$tmp"; mv "$tmp" "$STATUS"
  echo "[$(date '+%H:%M:%S')] $2" >> "$LOG"
}

fail() { status failed "FEHLER: $1"; exit 1; }

installed_version() {
  python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("version",""))' "${HOME_DIR}/release.json" 2>/dev/null || true
}

dsn() { grep -oP '(?<=SCHIESSSTAND_DSN=).*' /etc/schiessstand/server.env 2>/dev/null | tr -d '"'; }

as_user() { sudo -u "${RUN_USER}" "$@"; }

services() {
  systemctl list-units --all --plain --no-legend 'schiessstand-*.service' | awk '{print $1}' | grep -v '^schiessstand-update'
}

backup_db() { # backup_db <dateiname> -> Pfad
  local f="${DB_BACKUPS}/$1"
  mkdir -p "${DB_BACKUPS}"; chown "${RUN_USER}:${RUN_USER}" "${DB_BACKUPS}"
  as_user pg_dump -Fc "$DSN" -f "$f" >> "$LOG" 2>&1 || { rm -f "$f"; return 1; }
  [[ -s "$f" ]] || return 1
  echo "$f"
}

# ── Auftrag lesen ───────────────────────────────────────────────────────────
mkdir -p "${STATE_DIR}"
exec 9>"${STATE_DIR}/lock"
flock -n 9 || exit 0
[[ -f "$REQ" ]] || exit 0
ACTION="$(grep -oP '^action=\K[a-z]+$' "$REQ" || true)"
VERSION="$(grep -oP '^version=\K[0-9]+\.[0-9]+\.[0-9]+$' "$REQ" || true)"
ID="$(grep -oP '^id=\K[0-9]{8}-[0-9]{6}$' "$REQ" || true)"
COMMIT="$(grep -oP '^commit=\K[0-9a-f]{7,40}$' "$REQ" || true)"
rm -f "$REQ"
: > "$LOG"; chmod 644 "$LOG"
FROM="$(installed_version)"
DSN="$(dsn)"
[[ -n "$DSN" ]] || fail "Kein Server auf diesem Rechner (/etc/schiessstand/server.env fehlt)."
export PATH="/usr/local/go/bin:${PATH}"

# ── Update ──────────────────────────────────────────────────────────────────
# do_update <quelle>: quelle = tag (GitHub v<VERSION>) oder zip (upload.zip)
do_update() {
  local src="$1"
  [[ -n "$VERSION" ]] || fail "Ungültige Versionsnummer im Auftrag."
  local stamp bdir stage dump label
  stamp="$(date +%Y%m%d-%H%M%S)"
  ID="$stamp"
  bdir="${BACKUP_ROOT}/${stamp}"
  stage="$(mktemp -d /tmp/schiessstand-update.XXXXXX)"
  label="$VERSION"
  [[ "$src" == zip && -n "$COMMIT" ]] && label="${VERSION}-${COMMIT:0:7}"

  # Archiv sofort in den Arbeitsordner uebernehmen (der Server kann upload.zip
  # danach nicht mehr unter dem laufenden Update austauschen)
  local zipname=""
  if [[ "$src" == zip ]]; then
    [[ -f "${STATE_DIR}/upload.zip" ]] || fail "Keine hochgeladene ZIP-Datei vorhanden - nichts geändert."
    cp "${STATE_DIR}/upload.zip" "${stage}/src.zip" || fail "ZIP-Datei nicht lesbar - nichts geändert."
    zipname="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("datei",""))' "${STATE_DIR}/upload.json" 2>/dev/null || true)"
  fi

  status running "Datenbank sichern"
  dump="$(backup_db "vor-update-${FROM:-alt}-auf-${label}-${stamp}.dump")" \
    || fail "Datenbank-Sicherung fehlgeschlagen - Update abgebrochen, nichts geändert."

  status running "Programme sichern (Rückkehr-Punkt)"
  mkdir -p "$bdir"
  local present=()
  for c in "${COMPONENTS[@]}" release.json release-source.json; do [[ -e "${HOME_DIR}/$c" ]] && present+=("$c"); done
  tar -czf "${bdir}/programme.tar.gz" -C "${HOME_DIR}" \
    --exclude='*/shotlog' --exclude='*/logs' --exclude='*.log' "${present[@]}" >> "$LOG" 2>&1 \
    || fail "Sicherung der Programme fehlgeschlagen - Update abgebrochen, nichts geändert."
  as_user psql -At "$DSN" -c "SELECT version FROM schema_migrations ORDER BY 1" > "${bdir}/migrations.txt" 2>>"$LOG" \
    || fail "Migrationsstand nicht lesbar - Update abgebrochen."
  python3 - "$bdir/meta.json" "$stamp" "$FROM" "$VERSION" "$dump" "$src" "$COMMIT" <<'PY'
import json, sys, datetime
p, stamp, frm, to, dump, src, commit = sys.argv[1:]
json.dump({"id": stamp, "created": datetime.datetime.now().astimezone().isoformat(timespec="seconds"),
           "from_version": frm, "to_version": to, "source": src, "to_commit": commit, "db_backup": dump,
           "programs": "programme.tar.gz", "migrations": "migrations.txt"}, open(p, "w"), indent=2)
PY
  chown -R "${RUN_USER}:${RUN_USER}" "${BACKUP_ROOT}"

  mkdir -p "${stage}/src"
  if [[ "$src" == zip ]]; then
    status running "ZIP-Datei entpacken${zipname:+ (${zipname})}"
    # Python statt unzip: Ausfuehrungsrechte aus dem Archiv uebernehmen und ein
    # gemeinsames Oberverzeichnis (GitHub: <repo>-<ref>/) entfernen
    python3 - "${stage}/src.zip" "${stage}/src" <<'PY' >> "$LOG" 2>&1 || fail "ZIP-Datei defekt - nichts geändert."
import os, sys, zipfile
zf, dst = sys.argv[1:]
z = zipfile.ZipFile(zf)
names = z.namelist()
top = names[0].split("/", 1)[0] + "/" if "/" in names[0] else ""
if top and not all(n.startswith(top) for n in names):
    top = ""
for info in z.infolist():
    rel = info.filename[len(top):]
    if not rel or rel.startswith("/") or ".." in rel.split("/"):
        continue
    out = os.path.join(dst, rel)
    if info.is_dir():
        os.makedirs(out, exist_ok=True)
        continue
    os.makedirs(os.path.dirname(out), exist_ok=True)
    with z.open(info) as s, open(out, "wb") as d:
        while True:
            b = s.read(1 << 20)
            if not b:
                break
            d.write(b)
    mode = (info.external_attr >> 16) & 0o777
    os.chmod(out, 0o755 if mode & 0o111 else 0o644)
print("entpackt:", len(names), "Einträge")
PY
  else
    status running "Version ${VERSION} von GitHub laden"
    curl -fsSL --retry 3 "https://codeload.github.com/${REPO}/tar.gz/refs/tags/v${VERSION}" -o "${stage}/src.tgz" >> "$LOG" 2>&1 \
      || fail "Download von GitHub fehlgeschlagen (Internet? Tag v${VERSION}?) - nichts geändert."
    tar -xzf "${stage}/src.tgz" -C "${stage}/src" --strip-components=1 >> "$LOG" 2>&1 || fail "Archiv defekt - nichts geändert."
  fi
  local got
  got="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["version"])' "${stage}/src/release.json" 2>/dev/null || true)"
  [[ "${got#v}" == "$VERSION" ]] || fail "Archiv enthält Version '${got}' statt ${VERSION} - nichts geändert."

  status running "Installieren (bauen, Datenbank aktualisieren, Dienste neu starten) – dauert einige Minuten"
  if ! (cd "${stage}/src" && bash ./install.sh --auto-update --user "${RUN_USER}") >> "$LOG" 2>&1; then
    fail "install.sh fehlgeschlagen (siehe Protokoll). Rückkehr zu ${FROM:-der vorherigen Version} ist über die Kachel möglich."
  fi
  rm -rf "$stage"

  # Herkunft des installierten Stands (Kachel zeigt bei ZIP den Commit)
  python3 - "${HOME_DIR}/release-source.json" "$src" "$VERSION" "$COMMIT" "$zipname" <<'PY'
import json, sys, datetime
p, art, ver, commit, datei = sys.argv[1:]
d = {"art": art, "version": ver,
     "installiert": datetime.datetime.now().astimezone().isoformat(timespec="seconds")}
if commit: d["commit"] = commit
if datei: d["datei"] = datei
json.dump(d, open(p, "w"), indent=2)
PY
  chown "${RUN_USER}:${RUN_USER}" "${HOME_DIR}/release-source.json"
  [[ "$src" == zip ]] && rm -f "${STATE_DIR}/upload.zip" "${STATE_DIR}/upload.json"

  # alte Rueckkehr-Punkte (nur Programme, die DB-Sicherungen bleiben in db-backups)
  ls -1d "${BACKUP_ROOT}"/[0-9]*-[0-9]* 2>/dev/null | sort | head -n -"${KEEP_POINTS}" | xargs -r rm -rf
  if [[ "$src" == zip ]]; then
    status done "Update aus ZIP auf ${VERSION}${COMMIT:+ (Commit ${COMMIT:0:7})} abgeschlossen. Datenbank-Sicherung: $(basename "$dump")"
  else
    status done "Update auf ${VERSION} abgeschlossen. Datenbank-Sicherung: $(basename "$dump")"
  fi
}

# ── Rückkehr ────────────────────────────────────────────────────────────────
do_rollback() {
  [[ -n "$ID" ]] || fail "Ungültiger Rückkehr-Punkt im Auftrag."
  local bdir="${BACKUP_ROOT}/${ID}" now
  [[ -f "${bdir}/meta.json" && -f "${bdir}/programme.tar.gz" ]] || fail "Rückkehr-Punkt ${ID} nicht gefunden."
  VERSION="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("from_version",""))' "${bdir}/meta.json")"
  local dump
  dump="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("db_backup",""))' "${bdir}/meta.json")"
  now="$(date +%Y%m%d-%H%M%S)"

  status running "Aktuellen Stand der Datenbank sichern"
  local safety
  safety="$(backup_db "vor-rueckkehr-${FROM:-neu}-auf-${VERSION:-alt}-${now}.dump")" \
    || fail "Datenbank-Sicherung fehlgeschlagen - Rückkehr abgebrochen, nichts geändert."

  # seit dem Rueckkehr-Punkt hinzugekommene Migrationen?
  local extra
  extra="$(comm -13 <(sort "${bdir}/migrations.txt") <(as_user psql -At "$DSN" -c "SELECT version FROM schema_migrations" | sort))"
  if [[ -n "$extra" ]]; then
    [[ -f "$dump" ]] || fail "Datenbank-Änderungen seit dem Update, aber die Sicherung ${dump} fehlt - Rückkehr abgebrochen."
    echo "Neue Migrationen seit dem Update: ${extra//$'\n'/, }" >> "$LOG"
  fi

  status running "Dienste anhalten"
  local svcs; svcs="$(services)"
  [[ -n "$svcs" ]] && systemctl stop $svcs >> "$LOG" 2>&1

  status running "Programme zurückspielen"
  local replaced="${bdir}/ersetzt-${now}"
  mkdir -p "$replaced"
  # Dateien, die erst mit der neueren Version kamen, beiseitelegen (z.B. neue
  # Migrationen) - Laufzeitdaten (shotlog, logs) bleiben, wo sie sind
  python3 - "${bdir}/programme.tar.gz" "${HOME_DIR}" "$replaced" "${COMPONENTS[@]}" <<'PY' >> "$LOG" 2>&1
import os, shutil, sys, tarfile
tgz, home, replaced, *comps = sys.argv[1:]
keep = {m.name.lstrip("./") for m in tarfile.open(tgz)}
for c in comps:
    root = os.path.join(home, c)
    for d, dirs, files in os.walk(root):
        rel_d = os.path.relpath(d, home)
        if any(p in ("shotlog", "logs") for p in rel_d.split(os.sep)):
            dirs[:] = []
            continue
        for f in files:
            rel = os.path.join(rel_d, f)
            if rel not in keep and not f.endswith(".log"):
                dst = os.path.join(replaced, rel)
                os.makedirs(os.path.dirname(dst), exist_ok=True)
                shutil.move(os.path.join(home, rel), dst)
                print("beiseitegelegt:", rel)
PY
  tar -xzf "${bdir}/programme.tar.gz" -C "${HOME_DIR}" >> "$LOG" 2>&1 || fail "Entpacken fehlgeschlagen - Dienste sind angehalten, bitte Protokoll prüfen."
  # Herkunftsvermerk passend zum zurueckgespielten Stand
  tar -tzf "${bdir}/programme.tar.gz" 2>/dev/null | grep -qx 'release-source.json' || rm -f "${HOME_DIR}/release-source.json"
  chown -R "${RUN_USER}:${RUN_USER}" "${HOME_DIR}/release.json" "${replaced}" 2>/dev/null
  for c in "${COMPONENTS[@]}"; do [[ -d "${HOME_DIR}/$c" ]] && chown -R "${RUN_USER}:${RUN_USER}" "${HOME_DIR}/$c"; done

  if [[ -n "$extra" ]]; then
    status running "Datenbank zurückspielen ($(basename "$dump"))"
    as_user pg_restore --clean --if-exists --no-owner -d "$DSN" "$dump" >> "$LOG" 2>&1 \
      || echo "pg_restore meldete Fehler (teilweise normal) - bitte Protokoll prüfen" >> "$LOG"
  fi

  status running "Dienste starten"
  [[ -n "$svcs" ]] && systemctl start $svcs >> "$LOG" 2>&1
  if [[ -n "$extra" ]]; then
    status done "Zurück auf ${VERSION}. Datenbank auf den Stand vor dem Update zurückgesetzt; der Stand davor ist gesichert in $(basename "$safety")."
  else
    status done "Zurück auf ${VERSION}. Datenbank unverändert (keine Schema-Änderung seit dem Update)."
  fi
}

case "$ACTION" in
  update)   do_update tag ;;
  zip)      do_update zip ;;
  rollback) do_rollback ;;
  *)        fail "Unbekannter Auftrag." ;;
esac
