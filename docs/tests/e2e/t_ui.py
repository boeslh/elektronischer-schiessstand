"""
t_ui.py – Anzeigen und Oberflaechen (Szenarien A1–A2).

A1 Anzeigen (Preisanzeige /anzeige/<id>): je Typ eine Anzeige anlegen
   (Standanzeige 4–7, Rundenwettkampf, RWK-Dynamisch, Preisschiessen,
   Meisterschaft) und im Browser laden: keine JavaScript-Fehler, kein
   "nicht verfügbar".
A2 Server-Seiten im Browser (Admin): Startseite, Standsteuerung, Auswertung,
   Ergebnisse, Ergebnisansicht, Meisterschaften (alle Reiter),
   Preisschiessen, Disziplinen, Anzeigen, Archiv, Import/Export, Protokoll -
   keine JavaScript-Fehler, keine Serverfehler (HTTP >= 500).
Setzt die Testdaten aus t_wettkampf/t_preis/t_meister voraus.
"""
import sys, json, os
from e2elib import *
from playwright.sync_api import sync_playwright


def latest(sql):
    return q(sql + " ORDER BY created_at DESC LIMIT 1")


def slots(api):
    rwk = latest(f"SELECT id FROM events WHERE name LIKE '{PREFIX} RWK Mannschaft%'")
    ps = latest(f"SELECT id FROM preisschiessen WHERE name LIKE '{PREFIX} Preisschießen%'")
    ms = latest(f"SELECT id FROM events WHERE name LIKE '{PREFIX} Gaumeisterschaft%' AND type='meister'")
    want = [("stand", f"{PREFIX} Stände 4–7", {"lane_nos": [4, 5, 6, 7], "grid_size": "auto", "reload_seconds": 8}),
            ("runde", f"{PREFIX} RWK Liste", {"event_id": rwk, "ansicht": "liste"}),
            ("runde", f"{PREFIX} RWK Scheiben", {"event_id": rwk, "ansicht": "scheiben"}),
            ("rwk_dynamisch", f"{PREFIX} RWK-Dynamisch", {"lane_nos": [], "rotate_seconds": 10, "lane_page_seconds": 10, "side_percent": 18}),
            ("preisschiessen", f"{PREFIX} Kiosk 2", {"preisschiessen_id": ps, "kiosk": 2}),
            ("meisterschaft", f"{PREFIX} Meisterschaft alle", {"meisterschaft_id": ms, "gruppen": [], "seconds": 5})]
    existing = {s["name"]: s["id"] for s in api.get("/api/anzeige-config")}
    out = []
    for typ, name, params in want:
        if name in existing:
            api.put(f"/api/anzeige-config/{existing[name]}", {"type": typ, "name": name, "params": params})
            out.append((existing[name], typ, name))
        else:
            out.append((api.post("/api/anzeige-config", {"type": typ, "name": name, "params": params})["id"], typ, name))
    return out


def watch(page, errs, bad):
    page.on("pageerror", lambda e: errs.append(str(e)))
    page.on("console", lambda m: m.type == "error" and "favicon" not in m.text and errs.append(m.text))
    page.on("response", lambda r: r.status >= 500 and bad.append(f"{r.status} {r.url}"))


if __name__ == "__main__":
    api = Api().admin()
    rep = Report("Anzeigen und Oberflächen (A1–A2)")
    sl = slots(api)
    ms = latest(f"SELECT id FROM events WHERE name LIKE '{PREFIX} Gaumeisterschaft%' AND type='meister'")
    eid = latest(f"SELECT id FROM events WHERE name LIKE '{PREFIX} RWK Mannschaft%'")
    ps = latest(f"SELECT id FROM preisschiessen WHERE name LIKE '{PREFIX} Preisschießen%'")
    sid = latest(f"SELECT se.id FROM sessions se JOIN shooters s ON s.id = se.shooter_id WHERE s.last_name LIKE '{PREFIX}-%' AND se.status='finished'").replace("created_at", "")
    with sync_playwright() as p:
        b = p.chromium.launch()
        for sid_, typ, name in sl:
            pg = browser_context(b, viewport={"width": 1920, "height": 1080}).new_page()
            errs, bad = [], []
            watch(pg, errs, bad)
            pg.goto(f"{ANZEIGE}/anzeige/{sid_}")
            pg.wait_for_timeout(6000)
            txt = pg.inner_text("body")
            rep.check(f"A1 Anzeige {sid_} ({typ}: {name})", not errs and not bad and "noch nicht verfügbar" not in txt,
                      "; ".join(errs + bad)[:200] or f"{len(txt)} Zeichen Text")
            pg.screenshot(path=os.path.join(os.environ.get("E2E_OUT", "/tmp"), f"e2e-anzeige-{sid_}.png"))
            pg.close()
        ctx = browser_context(b, viewport={"width": 1400, "height": 1000})
        pg = ctx.new_page()
        pg.goto(SERVER + "/")
        pg.evaluate("fetch('/api/role/switch',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({role_key:'admin',password:'%s'})})" % ADMIN_PW)
        pg.wait_for_timeout(500)
        pages = ["/", "/lanes", f"/auswertung?event_id={eid}", "/ergebnisse", f"/ergebnis-ansicht?session_id={sid}",
                 "/preisschiessen", "/disciplines", "/anzeigen", "/archiv", "/import-export", "/protokoll", "/meisterschaften"]
        pages += [f"/meisterschaften?id={ms}&tab={t}" for t in ("allgemein", "import", "disziplinen", "planung", "mannschaften", "ergebnisse", "urkunden")]
        pages += ["/meisterschaften?vorlagen=1"]
        for path in pages:
            errs, bad = [], []
            pg2 = ctx.new_page()
            watch(pg2, errs, bad)
            try:
                pg2.goto(SERVER + path, timeout=30000)
                pg2.wait_for_timeout(2500)
            except Exception as e:
                errs.append(str(e)[:120])
            rep.check(f"A2 Seite {path.split('?')[0]}{' ' + path.split('tab=')[1] if 'tab=' in path else ''}", not errs and not bad,
                      "; ".join(errs + bad)[:240])
            pg2.close()
        b.close()
    rep.write(sys.argv[1] if len(sys.argv) > 1 else "report.md")
