#!/usr/bin/env python3
"""Katalogbilder der Glücksscheiben für die Dokumentation.

   docs/bilder/glueck-eigene.png     eigene Scheiben (101–113, Größe voll)
   docs/bilder/glueck-vordrucke.png  Meyton-Vordrucke (301–312)

Quelle ist der Katalog im Code (standpc/glueck.go, per Test als JSON
ausgegeben) und die Browser-Zeichnung server/web/glueck.js – die Bilder
zeigen also genau das, was die Anzeigen zeichnen. Keine Personendaten.

Aufruf:   docs/.venv/bin/python docs/tools/glueck_katalog.py
"""

import json
import os
import subprocess
import tempfile
from pathlib import Path

from playwright.sync_api import sync_playwright

REPO = Path(__file__).resolve().parents[2]
OUT = REPO / "docs" / "bilder"
GO = os.environ.get("GO", "/usr/local/go/bin/go")

METHODEN = {"zentrum": "Zentrum", "lochrand-best": "Lochrand – bester Wert",
            "lochrand-summe": "Lochrand – Summe"}


def katalog():
    with tempfile.TemporaryDirectory() as tmp:
        p = Path(tmp) / "glueck.json"
        subprocess.run([GO, "test", "-run", "TestGlueckDump", "-count=1", "."],
                       cwd=REPO / "standpc", env={**os.environ, "GLUECK_DUMP": str(p)},
                       check=True, stdout=subprocess.DEVNULL)
        return json.loads(p.read_text())


def seite(scheiben, spalten):
    js = (REPO / "server" / "web" / "glueck.js").read_text()
    karten = []
    for t in scheiben:
        unter = f"Werte {t['min_v']} … {t['max_v']} · {METHODEN.get(t['scoring'], t['scoring'])}"
        karten.append(f"""<div class="k"><svg id="s{t['no']}"></svg>
<div class="n">{t['no']} · {t['name']}</div><div class="u">{unter}</div></div>""")
    return f"""<!DOCTYPE html><html><head><meta charset="utf-8"><style>
body{{margin:0;padding:16px;background:#fff;font-family:sans-serif}}
.g{{display:grid;grid-template-columns:repeat({spalten},260px);gap:14px}}
.k{{text-align:center}} svg{{width:260px;height:260px}}
.n{{font-weight:700;font-size:14px;margin-top:4px}} .u{{font-size:12px;color:#555}}
</style></head><body><div class="g">{''.join(karten)}</div>
<script>{js}
const T = {json.dumps(scheiben)};
for (const t of T) {{
  const svg = document.getElementById('s' + t.no), W = t.window_r || 85, p = 2;
  svg.setAttribute('viewBox', (-W-p) + ' ' + (-W-p) + ' ' + (2*W+2*p) + ' ' + (2*W+2*p));
  drawGlueck(svg, t);
}}
</script></body></html>"""


def main():
    kat = katalog()
    bilder = {
        "glueck-eigene": ([t for t in kat if 101 <= t["no"] <= 199], 5),
        "glueck-vordrucke": ([t for t in kat if t["no"] >= 301], 6),
    }
    with sync_playwright() as pw:
        b = pw.chromium.launch()
        for name, (scheiben, spalten) in bilder.items():
            page = b.new_page(viewport={"width": spalten * 274 + 20, "height": 400})
            page.set_content(seite(scheiben, spalten))
            page.wait_for_timeout(300)
            page.screenshot(path=str(OUT / f"{name}.png"), full_page=True)
            page.close()
            print("  ", f"{name}.png")
        b.close()


if __name__ == "__main__":
    main()
