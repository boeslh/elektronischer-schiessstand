#!/usr/bin/env python3
"""Erzeugt die Screenshots der Dokumentation (docs/bilder/*.png).

Voraussetzung: laufender Server (:8090), Stand-PC (:9004) und Preisanzeige
(:8091) auf diesem Rechner, Python-Umgebung mit Playwright (siehe
docs/build-pdf.sh, das docs/.venv anlegt).

Fuer den Zugriff auf alle Kacheln legt das Skript eine kurzlebige Admin-
Sitzung in ui_role_sessions an und loescht sie am Ende wieder (Datenbank-
Zugang aus /etc/schiessstand/server.env, daher mit sudo-Rechten zum Lesen).

Aufruf:   docs/.venv/bin/python docs/tools/screenshots.py [name ...]
          (ohne Namen: alle Screenshots)
"""

import json
import re
import subprocess
import sys
from pathlib import Path

from playwright.sync_api import sync_playwright

sys.path.insert(0, str(Path(__file__).resolve().parent))
from anon import Anonymizer  # noqa: E402

SERVER = "http://localhost:8090"
STANDPC = "http://localhost:9004"
PREISANZEIGE = "http://localhost:8091"
WERTMASCHINE = "http://localhost:8092"
OUT = Path(__file__).resolve().parent.parent / "bilder"
TOKEN = "doku-screenshots-tmp-token"
VIEW = {"width": 1440, "height": 900}


def dsn() -> str:
    env = subprocess.run(["sudo", "cat", "/etc/schiessstand/server.env"],
                         capture_output=True, text=True, check=True).stdout
    return re.search(r"SCHIESSSTAND_DSN=(.*)", env).group(1).strip().strip('"')


def sql(query: str) -> str:
    return subprocess.run(["psql", dsn(), "-At", "-c", query],
                          capture_output=True, text=True, check=True).stdout.strip()


# Unterkante des sichtbaren Inhalts (ohne fest positionierte Elemente) -
# Bilder werden darauf zugeschnitten, damit keine grossen Leerflaechen bleiben.
CONTENT_BOTTOM_JS = """() => {
  // Blatt-Elemente (Text, Eingabefelder ...) und umrandete Kaesten, die nicht
  // die ganze Seite umspannen - Seitencontainer mit min-height:100vh zaehlen nicht.
  let b = 0;
  const vh = window.innerHeight;
  for (const el of document.querySelectorAll('body *')) {
    const cs = getComputedStyle(el);
    if (cs.position === 'fixed' || cs.display === 'none' || cs.visibility === 'hidden') continue;
    const r = el.getBoundingClientRect();
    if (r.width === 0 || r.height === 0) continue;
    const leaf = el.children.length === 0;
    const boxed = parseFloat(cs.borderBottomWidth) > 0 && r.height < vh * 0.9;
    if (!leaf && !boxed) continue;
    b = Math.max(b, r.bottom + window.scrollY);
  }
  return Math.ceil(b);
}"""


def shot(page, name, full=False, clip_h=None, crop=True):
    path = OUT / f"{name}.png"
    if clip_h:
        page.screenshot(path=str(path), clip={"x": 0, "y": 0, "width": VIEW["width"], "height": clip_h},
                        full_page=True)
    elif full:
        page.screenshot(path=str(path), full_page=True)
    elif crop:
        h = min(VIEW["height"], page.evaluate(CONTENT_BOTTOM_JS) + 20)
        h = max(h, 200)
        page.screenshot(path=str(path), clip={"x": 0, "y": 0, "width": VIEW["width"], "height": h})
    else:
        page.screenshot(path=str(path))
    print("  ", path.name)


def goto(page, url, wait=800):
    page.goto(url, wait_until="networkidle")
    page.wait_for_timeout(wait)


def click_text(page, text, wait=900):
    page.get_by_text(text, exact=True).first.click()
    page.wait_for_timeout(wait)


# ---------------------------------------------------------------------------
# Pseudonymisierung aller Antworten (siehe anon.py)
# ---------------------------------------------------------------------------

ANON = None


def install_anon(ctx):
    def handle(route):
        url = route.request.url
        path = url.split("?")[0]
        # Live-Streams nicht anfassen (wuerden beim Puffern haengen)
        if path.endswith("/events"):
            route.continue_()
            return
        if re.search(r"\.(js|css|png|jpg|svg|ico|woff2?)$", path) and "/qr.svg" not in path:
            route.continue_()
            return
        try:
            resp = route.fetch()
        except Exception:
            route.abort()
            return
        ct = resp.headers.get("content-type", "")
        if "json" in ct:
            route.fulfill(response=resp, body=ANON.json_text(resp.text()))
        elif "html" in ct and (url.startswith(PREISANZEIGE) or url.startswith(WERTMASCHINE)):
            route.fulfill(response=resp, body=ANON.html_text(resp.text()))
        else:
            route.fulfill(response=resp)
    ctx.route("**/*", handle)


# ---------------------------------------------------------------------------
# Szenen
# ---------------------------------------------------------------------------

def start_page(ctx, ids):
    p = ctx.new_page()
    goto(p, SERVER + "/")
    shot(p, "start", full=True)
    p.close()


def server_pages(ctx, ids):
    start_page(ctx, ids)
    p = ctx.new_page()

    goto(p, SERVER + "/lanes", 1500)
    shot(p, "standsteuerung")
    # zwei belegte Staende markieren -> Aktionsleiste fuer gemeinsame Aktionen
    marks = p.locator(".lane:has(.state.sighting, .state.match, .state.assigned) .mark")
    for i in range(min(2, marks.count())):
        marks.nth(i).click()
        p.wait_for_timeout(200)
    p.wait_for_timeout(400)
    shot(p, "standsteuerung-aktionen", clip_h=620)

    goto(p, SERVER + "/stammdaten")
    click_text(p, "Mitglieder")
    shot(p, "stammdaten-mitglieder")
    click_text(p, "Vereine")
    shot(p, "stammdaten-vereine")

    goto(p, SERVER + "/disciplines")
    shot(p, "disziplinen")

    goto(p, SERVER + "/wettkampf")
    shot(p, "wettkaempfe")

    if ids.get("runde"):
        goto(p, SERVER + f"/wettkampf-bearbeiten?id={ids['runde']}", 1500)
        p.locator(".card").first.screenshot(path=str(OUT / "wettkampf-bearbeiten.png"))
        print("   wettkampf-bearbeiten.png")

    goto(p, SERVER + "/standaktion")
    shot(p, "standaktion")

    goto(p, SERVER + "/ergebnisse", 1500)
    shot(p, "ergebnisse")

    goto(p, SERVER + "/simulator", 1500)
    p.fill("#f-date", ids["raw_date"])
    p.get_by_text("Suchen", exact=True).first.click()
    p.wait_for_timeout(1500)
    p.locator("tr").nth(1).click()
    p.wait_for_timeout(3000)
    shot(p, "simulator", clip_h=1600)

    goto(p, SERVER + "/geraetekonfiguration", 1500)
    shot(p, "geraetekonfiguration")

    goto(p, SERVER + "/auswertung")
    shot(p, "auswertung")

    goto(p, SERVER + "/anzeigen")
    shot(p, "anzeigen")

    goto(p, SERVER + "/settings")
    shot(p, "einstellungen", clip_h=1500)
    p.locator("h2", has_text="Ergebnis-Ausgabe am Stand").evaluate(
        "e => { e.closest('.section').scrollIntoView({block: 'start'}); window.scrollBy(0, -16); }")
    p.wait_for_timeout(300)
    shot(p, "einstellungen-ergebnis-ausgabe")

    goto(p, SERVER + "/benutzerverwaltung")
    shot(p, "benutzerverwaltung")

    goto(p, SERVER + "/import-export")
    shot(p, "import-export")

    goto(p, SERVER + "/archiv")
    shot(p, "archiv")

    goto(p, SERVER + "/entwicklung")
    shot(p, "entwicklung")
    p.close()


def preisschiessen_pages(ctx, ids):
    p = ctx.new_page()
    p.add_init_script(f"localStorage.setItem('ps_current_id', '{ids['ps']}')")
    goto(p, SERVER + "/preisschiessen-liste")
    shot(p, "preisschiessen-liste")
    goto(p, SERVER + "/preisschiessen", 1500)
    p.locator(".tab-btn", has_text=re.compile("^Anmeldung$")).first.click()  # Start-Reiter ist Teilnehmer
    p.wait_for_timeout(800)
    shot(p, "ps-anmeldung")
    for tab, name in [("Kasse", "ps-kasse"), ("Teilnehmer", "ps-teilnehmer"), ("Verwaltung", "ps-verwaltung")]:
        p.locator(".tab-btn", has_text=re.compile(f"^{tab}$")).first.click()
        p.wait_for_timeout(1200)
        shot(p, name)
    # Unterreiter der Verwaltung (Wertungen/Gewinne/Anzeige-Konfiguration seit 2026-12 dort)
    for tab, name in [("Scheiben", "ps-verwaltung-scheiben"), ("Wertungen", "ps-auswertung-wertungen"),
                      ("Gewinne", "ps-gewinne"), ("Anzeige-Konfiguration", "ps-auswertung-anzeige")]:
        p.locator("#maintab-verwaltung .tab-btn", has_text=re.compile(f"^{tab}$")).first.click()
        p.wait_for_timeout(1200)
        shot(p, name)
    p.locator(".tab-btn", has_text=re.compile("^Auswertung$")).first.click()
    p.wait_for_timeout(1200)
    for tab, name in [("Ergebnisvorschau", "ps-auswertung-vorschau"), ("Vereins-Wertung", "ps-auswertung-verein")]:
        p.locator(".tab-btn", has_text=re.compile(f"^{tab}$")).first.click()
        p.wait_for_timeout(1500)
        shot(p, name)
    p.close()

    # Kasse mit geoeffnetem Teilnehmerkonto
    p = ctx.new_page()
    p.add_init_script(f"localStorage.setItem('ps_current_id', '{ids['ps']}');"
                      f"localStorage.setItem('ps_kasse_open_teilnehmer_id', '{ids['teilnehmer']}')")
    goto(p, SERVER + "/preisschiessen", 2500)
    shot(p, "ps-kasse-konto", clip_h=1300)
    p.close()


def vereinsabend_pages(ctx, ids):
    p = ctx.new_page()
    # Reiter "Vereinsabend" im Preis- & Vereinsschießen (Saison vorgewählt)
    goto(p, SERVER + "/", 300)
    p.evaluate("id => localStorage.setItem('ps_current_id', id)", ids['saison'])
    goto(p, SERVER + "/preisschiessen?tab=vereinsabend", 1500)
    # Abend mit den meisten Ergebnissen statt "heute"
    p.evaluate("u => document.getElementById('va-frame').src = u",
               f"/vereinsabende?embed=1&id={ids['saison']}&datum={ids['saison_tag']}#ergebnisse")
    p.wait_for_timeout(3000)
    shot(p, "vereinsabend-reiter")
    # Unterreiter: eingebettete Ansicht wie im Reiter
    goto(p, SERVER + f"/vereinsabende?embed=1&id={ids['saison']}&datum={ids['saison_tag']}#ergebnisse", 1500)
    shot(p, "vereinsabend-tagesergebnisse")
    for tab, name in [("Tageswertung", "vereinsabend-tageswertung"), ("Saisonwertung", "vereinsabend-saisonwertung"),
                      ("Anwesenheit", "vereinsabend-anwesenheit"), ("Verwaltung", "vereinsabend-verwaltung")]:
        p.locator(".tab-btn", has_text=re.compile(f"^{tab}$")).first.click()
        p.wait_for_timeout(1500)
        shot(p, name)
    p.close()


def meyton_import(ctx, ids):
    """Reiter Meyton-Import (Testsaison mit Meyton-Starterliste, Daten pseudonymisiert)."""
    if not ids.get("saison_meyton"):
        print("  (keine Saison mit Meyton-Starterliste - übersprungen)")
        return
    p = ctx.new_page()
    goto(p, SERVER + f"/vereinsabende?embed=1&id={ids['saison_meyton']}", 1500)
    p.locator(".tab-btn", has_text=re.compile("^Meyton-Import$")).first.click()
    p.wait_for_timeout(2500)
    p.fill("#my-von", "2025-01-10")
    p.fill("#my-bis", "2025-01-10")
    p.check("input[name=my-modus][value=liste]")
    p.evaluate("document.getElementById('my-nur-neu').checked = false")
    p.click("text=Vorschau laden")
    p.wait_for_timeout(3000)
    shot(p, "vereinsabend-meyton", clip_h=1250)
    p.close()


def ergebnis_ansicht(ctx, ids):
    p = ctx.new_page()
    sid = ids["session"]
    goto(p, SERVER + f"/ergebnis-ansicht?session_id={sid}&shots_per_series=10&decimal=1"
         f"&shooter=Huber%2C%20Anna&discipline=LGA-30", 2000)
    shot(p, "ergebnis-ansicht")
    p.close()


def bandkontrolle(ctx, ids):
    # Bandkontrolle mit dem zuletzt hochgeladenen Bandfoto (nur lesen:
    # Markierungen werden nicht zurueckgeschrieben)
    sid = sql("SELECT session_id FROM session_strip_photos ORDER BY uploaded_at DESC LIMIT 1")
    if not sid:
        print("   (kein Bandfoto vorhanden - uebersprungen)")
        return
    p = ctx.new_page()
    p.route("**/strip-photos/*/markers", lambda r: r.fulfill(status=200, content_type="application/json", body='{"ok":true}'))
    goto(p, SERVER + f"/bandkontrolle?session_id={sid}&shooter=Huber%2C%20Anna&discipline=LGA-30", 1000)
    p.wait_for_function("window.bandTest && window.bandTest.B.photos.length && window.bandTest.B.photos.every(P => P.result || P.error)",
                        timeout=90000)
    p.wait_for_timeout(800)
    shot(p, "bandkontrolle", clip_h=1100)
    p.close()


def anzeigen_live(ctx, ids):
    # Live-Anzeigen des Rundenwettkampfs (Scheibenansicht, RWK-Dynamisch)
    p = ctx.new_page()
    for key, name in (("anz_runde", "anzeige-runde-scheiben"), ("anz_rwkdyn", "anzeige-rwk-dynamisch")):
        if ids.get(key):
            goto(p, PREISANZEIGE + f"/anzeige/{ids[key]}", 2500)
            shot(p, name, crop=False)
    p.close()


def preisanzeige(ctx, ids):
    p = ctx.new_page()
    goto(p, PREISANZEIGE + "/")
    shot(p, "preisanzeige-start")
    goto(p, PREISANZEIGE + f"/ps/{ids['saison']}/", 2500)
    shot(p, "preisanzeige")
    p.get_by_text("Punkte1", exact=True).first.click()
    p.wait_for_timeout(2500)
    shot(p, "preisanzeige-liste")
    p.close()


# ---- Stand-PC-Anzeige: Status/Schuesse/Preisschiessen werden simuliert ----

def _stand_status(shooter="Huber, Anna", mode="wertung"):
    import time
    now = int(time.time() * 1000)
    # Schiesszeit Soft (Gesamtzeit 45 min, noch gut 23 min) fuer die Uhr rechts unten
    timer = {"mode": "soft", "switch": "individuell", "separate": False, "started": True,
             "deadline_ms": now + (23 * 60 + 41) * 1000, "total_s": 2700}
    return {"lane_no": 4, "mode": mode, "shooter": shooter, "wertung_count": 23, "history_gen": 1,
            "dev_mode": False, "discipline_name": "LGA-30", "timer": timer, "now_ms": now, "ui_locked": False,
            "discipline": {"name": "LGA-30", "target_no": 1, "trial_shots": 100, "scoring_shots": 30,
                           "shots_per_series": 10, "decimal_scoring": True}}


def _stand_shots(ids, n=23):
    rows = json.loads(subprocess.run(
        ["curl", "-s", "-b", f"ss_role={TOKEN}", f"{SERVER}/api/sessions/{ids['session']}/shots"],
        capture_output=True, text=True, check=True).stdout)
    rows = [r for r in rows if r["kind"] == "match" and r["status"] == "valid"][:n]
    return [{"x_mm": r["x_mm"], "y_mm": r["y_mm"], "ring": r["ring"], "decimal": r["decimal"],
             "inner_ten": r["inner_ten"], "center_distance": r["center_distance"], "mode": "wertung"}
            for r in rows]


PS_INFO = {
    "preisschiessen_name": "Traditionsschießen 2027", "teilnehmer_id": "t1", "teilnehmer_nr": 17,
    "shooter_name": "Huber, Anna", "guthaben": 4.5, "pending": True,
    "scheiben_typen": [{"scheibe_id": "s1", "name": "Ehrenscheibe", "gekauft": 1, "beendet": 0},
                       {"scheibe_id": "s2", "name": "Meisterscheibe", "gekauft": 2, "beendet": 1}],
    "angebot": {"sets": [{"id": "x1", "name": "Set Ehren + Meister", "price": 12.0}],
                "scheiben": [{"id": "y1", "name": "Ehrenscheibe", "price": 5.0},
                             {"id": "y2", "name": "Meisterscheibe", "price": 8.0},
                             {"id": "y3", "name": "Glücksscheibe", "price": 2.0}]},
}


def _qr_svg(ids, shots):
    import segno
    parts = []
    for s in shots:
        parts.append(f"{round(s['x_mm'] * 10)},{round(s['y_mm'] * 10)},{round(s['decimal'] * 10)}")
    text = "|".join(["MS1", "123456789", "202610021930", "Huber, Anna", "", "LGA-30", "lg", "z", "10",
                     "2", "38", ";".join(parts)])
    import io
    buf = io.BytesIO()
    segno.make(text, error="l", micro=False).save(buf, kind="svg", scale=8, border=4, xmldecl=False)
    return buf.getvalue().decode()


def stand_pc(ctx, ids):
    shots = _stand_shots(ids)
    erg = {"session_id": "doku", "shooter_name": "Anna Huber", "discipline": "LGA-30",
           "started_at": "2026-10-02T19:30:00+02:00", "shot_count": 30, "mail_configured": True,
           "has_email": True, "email_masked": "an…@example.org", "print_available": True, "qr_max_shots": 60}
    state = {"ps": None, "status": _stand_status()}

    def handle(route):
        path = route.request.url.split("?")[0][len(STANDPC):]
        body = None
        if path == "/status":
            body = state["status"]
        elif path == "/shots":
            body = shots
        elif path == "/preisschiessen":
            body = state["ps"]
        elif path == "/ergebnis":
            body = erg
        elif path == "/ergebnis/qr.svg":
            route.fulfill(status=200, content_type="image/svg+xml", body=_qr_svg(ids, _stand_shots(ids, 30)))
            return
        elif path == "/events":
            return  # bleibt offen (keine Live-Daten noetig)
        if body is not None or path == "/preisschiessen":
            route.fulfill(status=200, content_type="application/json", body=json.dumps(body))
        else:
            route.continue_()

    p = ctx.new_page()
    p.route(STANDPC + "/**", handle)

    def live():
        p.evaluate("() => { const c = document.getElementById('connStatus'); c.textContent = '● live'; c.className = 'live'; }")

    goto(p, STANDPC + "/", 1500)
    live()
    shot(p, "standpc-anzeige")

    p.click("#zoomBtn")
    p.wait_for_timeout(400)
    shot(p, "standpc-zoom")
    p.keyboard.press("Escape")
    p.evaluate("() => closeMenu('zoomOverlay')")

    p.click("#ergBtn")
    p.wait_for_timeout(800)
    shot(p, "standpc-ergebnis")
    p.click("#ergQRBtn")
    p.wait_for_timeout(800)
    shot(p, "standpc-ergebnis-qr")
    p.unroute_all(behavior="ignoreErrors")
    p.close()

    # Preisschiessen: Scheibenwahl am Stand
    state["ps"] = PS_INFO
    state["status"] = _stand_status(shooter="")
    p = ctx.new_page()
    p.route(STANDPC + "/**", handle)
    goto(p, STANDPC + "/", 1500)
    live()
    shot(p, "standpc-preisschiessen")
    p.unroute_all(behavior="ignoreErrors")
    p.close()

    # Spiel: "Du bist dran" (SSE-Event "spiel", hier direkt gesetzt)
    state["ps"] = None
    state["status"] = _stand_status(shooter="")
    p = ctx.new_page()
    p.route(STANDPC + "/**", handle)
    goto(p, STANDPC + "/", 1500)
    live()
    p.evaluate("""() => renderSpiel({name: 'Schlammrennen am Vereinsabend', typ_name: 'Schlammrennen',
      wert_art: 'ring', ende: false, dran: true, am_zug: {name: 'Georg Brandl', farbe: '#1e88e5', pos: 42},
      am_zug_lane: 4, ziel: 100, hinweis: '',
      hier: [{name: 'Anna Huber', farbe: '#e53935', pos: 24}, {name: 'Georg Brandl', farbe: '#1e88e5', pos: 42}],
      letzter: 'Anna Huber: 8 → Feld 24', rangliste: []})""")
    p.wait_for_timeout(500)
    shot(p, "standpc-spiel")
    p.unroute_all(behavior="ignoreErrors")
    p.close()


# ---- Spiele: Beispielspiel mit erfundenen Spielern, gerechnet von der echten
# Spiel-Engine (server/spiel_test.go TestSpielDokuDump) ----

def _spiel_dump(test="TestSpielDokuDump", var="SPIEL_DUMP"):
    import os
    import tempfile
    with tempfile.TemporaryDirectory() as tmp:
        p = Path(tmp) / "spiel.json"
        subprocess.run(["/usr/local/go/bin/go", "test", "-run", test, "-count=1", "."],
                       cwd=Path(__file__).resolve().parents[2] / "server",
                       env={**os.environ, var: str(p)}, check=True, stdout=subprocess.DEVNULL)
        return json.loads(p.read_text())


def spiele(ctx, ids):
    d = _spiel_dump()
    for i, sp in enumerate(d["spieler"]):
        sp["shooter_id"] = f"doku{i}"
    laufend = {k: d[k] for k in d if k != "zuege"}
    laufend.update(anzeige_id=2, created_at="2027-01-15T19:20:00+01:00", started_at="2027-01-15T19:30:00+01:00",
                   finished_at=None)
    fertig = json.loads(json.dumps(laufend))
    fertig.update(id="doku2", name="Schlammrennen Jugend", status="beendet", anzeige_id=None,
                  optionen={"wert": "zehntel", "ziel": "ueber", "runden": 3},
                  zustand={"pos": [100, 100, 71, 100], "platz": [2, 1, 4, 3], "dran": -1, "zuege": 41, "ende": True},
                  started_at="2027-01-08T18:05:00+01:00", finished_at="2027-01-08T18:41:00+01:00")
    fertig["spieler"] = [dict(sp, name=n) for sp, n in zip(fertig["spieler"],
                         ["Emma Lechner", "Jakob Riedl", "Nina Strobl", "Elias Auer"])]
    pause = json.loads(json.dumps(laufend))
    pause.update(id="doku3", name="Schlammrennen Damen", status="unterbrochen", anzeige_id=None,
                 created_at="2027-01-10T19:00:00+01:00", started_at="2027-01-10T19:10:00+01:00")
    pause["spieler"] = [dict(sp, name=n) for sp, n in zip(pause["spieler"],
                        ["Theresa Wimmer", "Maria Gruber", "Rosa Eder", "Lisa Hofer"])]
    p = ctx.new_page()
    p.route(SERVER + "/api/spiele", lambda r: r.fulfill(status=200, content_type="application/json",
                                                      body=json.dumps([laufend, pause, fertig])))
    p.route(SERVER + "/api/lanes", lambda r: r.fulfill(status=200, content_type="application/json", body=json.dumps(
        [{"lane_no": n, "active": True, "shot_count": 0, "total_rings": 0, "ui_locked": False} for n in range(1, 9)])))
    goto(p, SERVER + "/spiele", 1500)
    p.evaluate("() => ansichtSetzen('liste')")
    p.wait_for_timeout(300)
    shot(p, "spiele", full=True)
    p.evaluate("v => neuesSpiel(v)", {"typ": "schlammrennen", "name": "Schlammrennen am Vereinsabend",
                                      "optionen": d["optionen"], "spieler": d["spieler"]})
    p.evaluate("() => { document.getElementById('form-title').textContent = 'Neues Spiel'; "
               "document.getElementById('lauf-sec').style.display = 'none'; window.scrollTo(0, 0); }")
    p.add_style_tag(content="#lauf-sec{display:none!important}")  # laden() blendet ihn sonst wieder ein
    p.wait_for_timeout(600)
    shot(p, "spiele-neu", clip_h=760)
    p.close()

    p = ctx.new_page()
    p.route(SERVER + "/api/spiele/doku/anzeige.json", lambda r: r.fulfill(
        status=200, content_type="application/json", body=json.dumps(d)))
    goto(p, SERVER + "/spiele/anzeige/doku", 2500)
    shot(p, "spiel-schlammrennen", crop=False)

    pf = _spiel_dump("TestPferdDokuDump", "PFERD_DUMP")
    p.route(SERVER + "/api/spiele/doku-pferd/anzeige.json", lambda r: r.fulfill(
        status=200, content_type="application/json", body=json.dumps(pf)))
    goto(p, SERVER + "/spiele/anzeige/doku-pferd", 2500)
    shot(p, "spiel-pferderennen", crop=False)

    fu = _spiel_dump("TestFuchsDokuDump", "FUCHS_DUMP")
    p.route(SERVER + "/api/spiele/doku-fuchs/anzeige.json", lambda r: r.fulfill(
        status=200, content_type="application/json", body=json.dumps(fu)))
    goto(p, SERVER + "/spiele/anzeige/doku-fuchs", 2500)
    shot(p, "spiel-fuchsjagd", crop=False)

    rk = _spiel_dump("TestRingkampfDokuDump", "RING_DUMP")
    p.route(SERVER + "/api/spiele/doku-ring/anzeige.json", lambda r: r.fulfill(
        status=200, content_type="application/json", body=json.dumps(rk)))
    goto(p, SERVER + "/spiele/anzeige/doku-ring", 2500)
    shot(p, "spiel-ringkampf", crop=False)

    tz = _spiel_dump("TestTauziehenDokuDump", "TAU_DUMP")
    p.route(SERVER + "/api/spiele/doku-tau/anzeige.json", lambda r: r.fulfill(
        status=200, content_type="application/json", body=json.dumps(tz)))
    goto(p, SERVER + "/spiele/anzeige/doku-tau", 2500)
    shot(p, "spiel-tauziehen", crop=False)

    tb = _spiel_dump("TestTurmbauDokuDump", "TURM_DUMP")
    p.route(SERVER + "/api/spiele/doku-turm/anzeige.json", lambda r: r.fulfill(
        status=200, content_type="application/json", body=json.dumps(tb)))
    goto(p, SERVER + "/spiele/anzeige/doku-turm", 2500)
    shot(p, "spiel-turmbau", crop=False)
    p.close()


def wertmaschine(ctx, ids):
    p = ctx.new_page()
    goto(p, WERTMASCHINE + "/", 1500)
    shot(p, "wertmaschine")
    p.close()


SCENES = {
    "start": start_page,
    "server": server_pages,
    "preisschiessen": preisschiessen_pages,
    "vereinsabend": vereinsabend_pages,
    "meyton": meyton_import,
    "ergebnisansicht": ergebnis_ansicht,
    "bandkontrolle": bandkontrolle,
    "anzeigen": anzeigen_live,
    "preisanzeige": preisanzeige,
    "standpc": stand_pc,
    "spiele": spiele,
    "wertmaschine": wertmaschine,
}


def main():
    OUT.mkdir(parents=True, exist_ok=True)
    wanted = sys.argv[1:] or [n for n in SCENES if n != "start"]  # start steckt in "server"
    sql(f"INSERT INTO ui_role_sessions(token, role_key, browser_session) VALUES ('{TOKEN}','admin',true) "
        "ON CONFLICT (token) DO UPDATE SET last_seen_at=now()")
    global ANON
    ANON = Anonymizer(sql("SELECT string_agg(first_name, chr(10)) FROM shooters").splitlines(),
                      sql("SELECT string_agg(last_name, chr(10)) FROM shooters").splitlines())
    ids = {
        "saison": sql("SELECT id FROM preisschiessen WHERE kind='vereinsabend_saison' AND meyton_starterliste = '' "
                      "ORDER BY created_at DESC LIMIT 1"),
        "saison_meyton": sql("SELECT id FROM preisschiessen WHERE kind='vereinsabend_saison' AND meyton_starterliste <> '' "
                             "ORDER BY created_at DESC LIMIT 1"),
        # Preisschiessen mit den meisten Teilnehmern (fuer gefuellte Tabellen)
        "ps": sql("SELECT p.id FROM preisschiessen p ORDER BY (SELECT count(*) FROM ps_teilnehmer t "
                  "WHERE t.preisschiessen_id=p.id) DESC LIMIT 1"),
        # beendete Zehntel-Session mit 30 Wertungsschuessen (Beispiel Trefferbild)
        "session": sql("SELECT se.id FROM sessions se JOIN disciplines d ON d.id=se.discipline_id "
                       "WHERE d.decimal_scoring AND (SELECT count(*) FROM shots s WHERE s.session_id=se.id "
                       "AND s.kind='match')=30 ORDER BY se.started_at DESC LIMIT 1"),
    }
    ids["saison_tag"] = sql("SELECT COALESCE(ks.schiesstag_override, s.finished_at::date) FROM ps_kauf_scheiben ks "
                            "JOIN sessions s ON s.id=ks.session_id WHERE ks.preisschiessen_id='%s' "
                            "GROUP BY 1 ORDER BY count(*) DESC, 1 DESC LIMIT 1" % ids["saison"]) or ""
    ids["runde"] = sql("SELECT id FROM events WHERE type='runde' ORDER BY starts_on DESC NULLS LAST LIMIT 1")
    ids["anz_runde"] = sql("SELECT id FROM anzeige_config WHERE type='runde' ORDER BY id LIMIT 1")
    ids["anz_rwkdyn"] = sql("SELECT id FROM anzeige_config WHERE type='rwk_dynamisch' ORDER BY id LIMIT 1")
    ids["teilnehmer"] = sql("SELECT t.id FROM ps_teilnehmer t WHERE t.preisschiessen_id='%s' "
                            "ORDER BY t.teilnehmer_nr LIMIT 1" % ids["ps"])
    ids["raw_date"] = sql("SELECT se.started_at::date FROM sessions se WHERE EXISTS (SELECT 1 FROM shots s "
                          "WHERE s.session_id=se.id AND s.air_ns IS NOT NULL) ORDER BY 1 DESC LIMIT 1")
    try:
        with sync_playwright() as pw:
            browser = pw.chromium.launch()
            ctx = browser.new_context(viewport=VIEW, locale="de-DE", timezone_id="Europe/Berlin")
            ctx.add_cookies([{"name": "ss_role", "value": TOKEN, "url": SERVER}])
            install_anon(ctx)
            ctx.add_init_script("""document.addEventListener('DOMContentLoaded', () => {
              const st = document.createElement('style');
              st.textContent = '#ssrole-badge{display:none!important}';
              document.head.appendChild(st);
            });""")
            for name in wanted:
                print(name)
                SCENES[name](ctx, ids)
            ctx.unroute_all(behavior="ignoreErrors")
            browser.close()
    finally:
        sql(f"DELETE FROM ui_role_sessions WHERE token='{TOKEN}'")


if __name__ == "__main__":
    main()
