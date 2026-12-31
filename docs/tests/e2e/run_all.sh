#!/bin/bash
# run_all.sh – alle Ende-zu-Ende-Szenarien nacheinander (siehe README.md).
# Bericht: ergebnis-<Datum>.md in diesem Verzeichnis.
# E2E_ZUGANG=https ./run_all.sh  – alle Szenarien über den https-Zugang (nginx)
set -u
cd "$(dirname "$0")"
PY=${PY:-../../.venv/bin/python}
OUT=${OUT:-ergebnis-$(date +%Y-%m-%d).md}
export E2E_OUT=${E2E_OUT:-/tmp}
echo "# Ende-zu-Ende-Test $(date '+%d.%m.%Y %H:%M')" > "$OUT"
echo "" >> "$OUT"
if [[ "${E2E_ZUGANG:-http}" == "https" ]]; then
  echo "Zugang: https über nginx (https://127.0.0.1/, /standNN/, /preisanzeige/)" >> "$OUT"
else
  echo "Zugang: http direkt (Ports 8090, 90NN, 8091)" >> "$OUT"
fi
echo "" >> "$OUT"
for t in t_wettkampf t_zeit t_preis t_meister t_ui t_parallel t_robust t_kombi t_testshoot t_https t_negativ t_training; do
  echo "== $t"
  "$PY" "$t.py" "$OUT" || echo "$t: Abbruch (Exit $?)" | tee -a "$OUT"
done
echo "== Archiv auf DB-Kopie"
./archiv_kopie.sh "$OUT" || echo "archiv_kopie: Abbruch (Exit $?)" | tee -a "$OUT"
echo
grep -c "| ✔ |" "$OUT" | xargs echo "bestanden:"
grep -c "| ✘ |" "$OUT" | xargs echo "fehlgeschlagen:"
echo "Bericht: $(pwd)/$OUT"
