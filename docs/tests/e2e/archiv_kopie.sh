#!/bin/bash
# archiv_kopie.sh – Archiv- und Import/Export-Test (t_archiv.py) auf einer
# Kopie der Datenbank mit eigenem Testserver (Port 8099). Die echte
# Datenbank und der echte Server bleiben unberuehrt; Kopie und Testserver
# werden am Ende entfernt.
#   ./archiv_kopie.sh [bericht.md]
set -u
cd "$(dirname "$0")"
PY=${PY:-../../.venv/bin/python}
OUT=${1:-ergebnis-$(date +%Y-%m-%d).md}
DB=e2earchiv
WORK=$(mktemp -d)
DSN=$(grep -h -o 'postgres://[^" ]*' /etc/schiessstand/*.env | head -1)
BASE=${DSN%/*}
mask() { sed 's/:[^@]*@/:***@/g'; }
psql "$DSN" -qc "DROP DATABASE IF EXISTS $DB" -c "CREATE DATABASE $DB" 2>&1 | mask
pg_dump -Fc "$DSN" | pg_restore -d "$BASE/$DB" --no-owner 2>&1 | mask | tail -3
( set -a; . /etc/schiessstand/server.env; set +a
  cd ../../../server   # Migrationen relativ zum Server-Verzeichnis
  exec ./server_bin -dsn "$BASE/$DB" -listen 127.0.0.1:8099 -backup-dir "$WORK" ) > "$WORK/server.log" 2>&1 &
PID=$!
for i in $(seq 30); do curl -s -m1 -o /dev/null 127.0.0.1:8099/api/lanes && break; sleep 1; done
E2E_OUT=${E2E_OUT:-$WORK} E2E_SERVER=http://127.0.0.1:8099 E2E_DSN_DB=$DB "$PY" t_archiv.py "$OUT"
RC=$?
kill $PID; wait $PID 2>/dev/null
psql "$DSN" -qc "DROP DATABASE IF EXISTS $DB" 2>&1 | mask
rm -rf "$WORK"
exit $RC
