#!/bin/bash
# run_all.sh – alle Ende-zu-Ende-Szenarien nacheinander (siehe README.md).
# Bericht: ergebnis-<Datum>.md in diesem Verzeichnis.
set -u
cd "$(dirname "$0")"
PY=${PY:-../../.venv/bin/python}
OUT="ergebnis-$(date +%Y-%m-%d).md"
export E2E_OUT=${E2E_OUT:-/tmp}
echo "# Ende-zu-Ende-Test $(date '+%d.%m.%Y %H:%M')" > "$OUT"
echo "" >> "$OUT"
for t in t_wettkampf t_zeit t_preis t_meister t_ui; do
  echo "== $t"
  "$PY" "$t.py" "$OUT" || echo "$t: Abbruch (Exit $?)" | tee -a "$OUT"
done
echo
grep -c "| ✔ |" "$OUT" | xargs echo "bestanden:"
grep -c "| ✘ |" "$OUT" | xargs echo "fehlgeschlagen:"
echo "Bericht: $(pwd)/$OUT"
