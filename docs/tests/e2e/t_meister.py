"""
t_meister.py – Meisterschaften Ende zu Ende (Szenarien M1–M2).

M1 Gaumeisterschaft aus input/Gaumeisterschaft _2023.csv: anlegen, Import
   (Vorschau + Import), einen Durchgang auf die Staende 4–7 umplanen und
   belegen, Testschuesse, Ergebnisliste (Platzierung), manuelles AK-Ergebnis
   (neuer Schuetze), Mitarbeiter-AK, PDF, XML, Urkunden-Vorlage mit
   PDF-Hintergrund, Urkunden-PDF, Mannschaftsliste, Anzeige mit Hochrechnung.
M2 LP-Mehrkampf aus input/Starterliste_Meyton_2026.txt: mehrteilige
   Disziplin "E2E LP-Mehrkampf" (2.17), Import, Start auf Stand 4 belegen,
   Teil 1 Praezision (Serienstart durch Schuetzen), Teil 2 Schnellfeuer im
   Zeitmodus hard mit verpassten Feuerfenstern (Fehlschuss 0), Teile am
   Schuss, Serien 1–8, Ergebnisliste.
"""
import sys, time, datetime, json
from e2elib import *

TODAY = datetime.date.today().isoformat()
INPUT = "/home/myshoot/input"


def ms_import(api, mid, path):
    data = open(path, "rb").read()
    pv = api.multipart(f"/api/meisterschaften/{mid}/import", {"mode": "vorschau"}, path.split("/")[-1], data)
    # ohne passende eigene Disziplin (z. B. Mix, Standard): ersatzweise LG-40/LP-40
    fb = {"1": discipline_id("LG-40"), "2": discipline_id("LP-40")}
    zu = {"disziplinen": {d["ext_no"]: d["discipline_id"] or fb.get(d["ext_no"][:1], fb["1"]) for d in pv["disziplinen"]},
          "lokale_orte": [o["ort"] for o in (pv.get("orte") or []) if o["lokal"]]}
    r = api.multipart(f"/api/meisterschaften/{mid}/import", {"mode": "import", "zuordnung": json.dumps(zu)},
                      path.split("/")[-1], data)
    return pv, r


def m1(api, rep, sh):
    mid = api.post("/api/meisterschaften", {"name": f"{PREFIX} Gaumeisterschaft {TODAY}", "ebene": "gau", "team_size": 3,
                                            "location": "Neufahrn", "starts_on": TODAY, "status": "running",
                                            "urkunde_ort": "Neufahrn", "urkunde_name": "E2E Gauschützenmeister"})["id"]
    pv, r = ms_import(api, mid, f"{INPUT}/Gaumeisterschaft _2023.csv")
    rep.check("M1 Import: 204 Starts, 25 Durchgänge, 20 Mannschaften",
              r["starter"] == 204 and pv["durchgaenge"] == 25 and pv["mannschaften"] == 20,
              {k: r.get(k) for k in ("starter", "neue_schuetzen", "durchgaenge", "mannschaften")})
    D = api.get(f"/api/meisterschaften/{mid}")
    # lokalen Durchgang mit den meisten Starts auf die Staende 4-7 umplanen
    lok = {d["id"]: d for d in D["durchgaenge"] if d["lokal"]}
    by = {}
    for s in D["starter"]:
        if s["durchgang_id"] in lok:
            by.setdefault(s["durchgang_id"], []).append(s)
    dg = max(by, key=lambda k: len(by[k]))
    starts = sorted(by[dg], key=lambda s: s["lane_no"] or 99)
    def body(s, lane):
        return {"ms_disziplin_id": s["ms_disziplin_id"], "class_id": s["class_id"], "team_class_id": s["team_class_id"],
                "club_id": s["club_id"], "start_no": s["start_no"], "durchgang_id": s["durchgang_id"], "lane_no": lane, "ak": s["ak"]}
    for i, s in enumerate(starts):
        api.put(f"/api/meisterschaften/{mid}/starter/{s['id']}", body(s, [4, 5, 6, 7][i] if i < 4 else 0))
    bel = api.post(f"/api/meisterschaften/{mid}/durchgaenge/{dg}/belegen")["ergebnis"]
    ok = [b for b in bel if b["ok"]]
    rep.check("M1 Durchgang belegt: 4 Stände, Rest „kein Stand“", len(ok) == 4,
              [(b["name"], b["lane_no"], b.get("message", "")) for b in bel][:6])
    names = {b["lane_no"]: b["name"] for b in ok}
    D = api.get(f"/api/meisterschaften/{mid}")
    shots_of = {s["lane_no"]: s["match_shots"] for s in D["starter"] if s["durchgang_id"] == dg and s["lane_no"]}

    def run(lane):
        st = wait_lane(lane, lambda s: bool(s.get("shooter")), 20)
        shoot(lane, 2)
        mode(lane, "wertung")
        n = shots_of.get(lane, 40)
        shoot(lane, n // 2)  # erst halb -> Hochrechnung
    parallel([lambda l=l: run(l) for l in names])
    time.sleep(3)
    slot = api.post("/api/anzeige-config", {"type": "meisterschaft", "name": f"{PREFIX} Meisterschaft",
                                            "params": {"meisterschaft_id": mid, "gruppen": [], "seconds": 8}})["id"]
    js = json.loads(urllib.request.urlopen(f"{ANZEIGE}/anzeige/{slot}/meisterschaft.json", timeout=20).read())
    hr_rows = [r for g in js["groups"] for r in g["rows"] if r["shots"] and not r["complete"]]
    rep.check("M1 Anzeige: halbe Ergebnisse mit Hochrechnung", len(hr_rows) >= 4 and all(r["hr"] > r["total"] for r in hr_rows),
              [(r["name"], r["total"], r["hr"], r["place"]) for r in hr_rows][:4])
    parallel([lambda l=l: shoot(l, shots_of.get(l, 40) - shots_of.get(l, 40) // 2) for l in names])
    time.sleep(3)
    E = api.get(f"/api/meisterschaften/{mid}/ergebnisse")
    done = [e for g in E if g["art"] == "einzel" for e in g["einzel"] if e["shots"] and e["complete"]]
    rep.check("M1 4 vollständige Ergebnisse in den Listen mit Platz", len(done) == 4 and all(e["place"] > 0 for e in done),
              [(e["last_name"], e["total"], e["place"]) for e in done])
    free_lanes(api, list(names))
    # manuelles AK-Ergebnis (neuer Schuetze) + Mitarbeiter-AK in der Gruppe eines geschossenen Starts
    g0 = next(g for g in E if g["art"] == "einzel" and any(e["shots"] for e in g["einzel"]))
    _, dis_id, cls_id = g0["key"].split(":")
    d = next(x for x in D["disziplinen"] if x["id"] == dis_id)
    n_ser = -(-d["match_shots"] // d["shots_per_series"])
    val = (lambda v: {"decimal": v * d["shots_per_series"] / 10, "count": d["shots_per_series"]}) if d["decimal_scoring"] else \
          (lambda v: {"ring": v, "count": d["shots_per_series"]})
    top = [dict(val(99 if not d["decimal_scoring"] else 104), series_no=i + 1) for i in range(n_ser)]
    rep.step("M1 manuelles AK-Ergebnis (neuer Schütze)", lambda: api.post(f"/api/meisterschaften/{mid}/manuell", {
        "neu": {"last_name": f"{PREFIX}-Gast", "first_name": "Ak", "gender": "M"}, "ms_disziplin_id": dis_id, "class_id": cls_id,
        "ak": "ak", "granularity": "series", "shots": top}))
    E = api.get(f"/api/meisterschaften/{mid}/ergebnisse")
    g = next(x for x in E if x["key"] == g0["key"])
    ak = [e for e in g["einzel"] if e["ak"] == "ak"]
    rep.check("M1 AK steht am Ende ohne Platz", ak and ak[0]["place"] == 0 and g["einzel"][-1]["ak"] == "ak",
              [(e["last_name"], e["place"], e["ak"]) for e in g["einzel"][-3:]])
    for path, kind in (("ergebnisse.pdf?art=einzel", "PDF"), ("ergebnisse.pdf?art=mannschaft", "PDF"), ("ergebnisse.xml", "XML")):
        b = api.get(f"/api/meisterschaften/{mid}/{path}", raw=True)
        rep.check(f"M1 {path}", (b[:4] == b"%PDF") if kind == "PDF" else (b"<?xml" in b[:100] and b"ResultRecord" in b), f"{len(b)} Bytes")
    # Urkunden-Vorlage mit PDF-Hintergrund
    v = api.post("/api/ms-vorlagen", {"name": f"{PREFIX} Urkunde Einzel", "art": "einzel", "font": "Times"})
    up = rep.step("M1 Urkunden-Hintergrund (PDF) hochladen", lambda: api.multipart(
        f"/api/ms-vorlagen/{v['id']}/hintergrund", {}, "urkunde.pdf", open(f"{INPUT}/Urkunde-Gaumeisterschaft_leer.pdf", "rb").read(), "application/pdf"))
    m = api.get(f"/api/meisterschaften/{mid}")["meisterschaft"]
    m["vorlage_einzel"] = v["id"]
    api.put(f"/api/meisterschaften/{mid}", m)
    for bg in (1, 0):
        b = rep.step(f"M1 Urkunden-PDF ({'mit' if bg else 'ohne'} Hintergrund)", lambda bg=bg: api.get(
            f"/api/meisterschaften/{mid}/urkunden.pdf?art=einzel&gruppe={g0['key']}&bis=3&hintergrund={bg}", raw=True))
        rep.check(f"M1 Urkunden-PDF {'mit' if bg else 'ohne'} Hintergrund", b and b[:4] == b"%PDF", f"{len(b or b'')} Bytes")
    html = urllib.request.urlopen(f"{ANZEIGE}/anzeige/{slot}", timeout=10).read().decode()
    rep.check("M1 Anzeige-Seite", "meisterschaft.json" in html, f"Anzeige {slot}")
    return mid


def m2(api, rep, sh):
    lp, sf = "00000000-0000-0000-0000-00000000b010", "00000000-0000-0000-0000-00000000e010"
    mk = q(f"SELECT id FROM disciplines WHERE name = '{PREFIX} LP-Mehrkampf'")
    if not mk:
        mk = api.post("/api/disciplines", {"name": f"{PREFIX} LP-Mehrkampf", "rule_no": "2.17", "distance_m": 10, "target_id": lp,
            "match_shot_count": 40, "shots_per_series": 5, "active": True, "decimal_scoring": False, "parts": [
                {"name": "Präzision", "target_id": lp, "trial_shots": 5, "scoring_shots": 20, "shots_per_series": 5,
                 "series_mode": "praezision", "series_time_s": 150},
                {"name": "Schnellfeuer", "target_id": sf, "trial_shots": 5, "scoring_shots": 20, "shots_per_series": 5,
                 "series_mode": "schnellfeuer", "sf_pause_s": 7, "sf_window_s": 3}]})["id"]
    # je Lauf eine eigene Meisterschaft (die 2.17-Starts einer frueheren sind schon geschossen)
    mid = api.post("/api/meisterschaften", {"name": f"{PREFIX} Gaumeisterschaft 2026 (Meyton) {time.strftime('%H%M')}", "ebene": "gau",
                                            "team_size": 3, "starts_on": TODAY, "status": "running"})["id"]
    pv, r = ms_import(api, mid, f"{INPUT}/Starterliste_Meyton_2026.txt")
    z = {d["ext_no"]: d["discipline_id"] for d in pv["disziplinen"]}
    rep.check("M2 Meyton-Import, 2.17 → Mehrkampf-Disziplin", z.get("2.17") == mk and r["starter"] == 250,
              {"starter": r["starter"], "2.17": z.get("2.17"), "mannschaften": r["mannschaften"]})
    D = api.get(f"/api/meisterschaften/{mid}")
    mds = next(d for d in D["disziplinen"] if d["ext_no"] == "2.17")
    rep.check("M2 Mannschaftsgröße Mehrkampf = 2", mds["team_size_eff"] == 2, mds["team_size_eff"])
    s = next(x for x in D["starter"] if x["ms_disziplin_id"] == mds["id"] and not x["shot_count"] and not x["active_lane"])
    # Zeitmodus hard fuer den Serien-Takt
    q(f"UPDATE events SET time_mode = 'hard' WHERE id = '{mid}'")
    api.put(f"/api/meisterschaften/{mid}/starter/{s['id']}", {"ms_disziplin_id": s["ms_disziplin_id"], "class_id": s["class_id"],
        "team_class_id": s["team_class_id"], "club_id": s["club_id"], "start_no": s["start_no"],
        "durchgang_id": s["durchgang_id"], "lane_no": 4, "ak": ""})
    bel = api.post(f"/api/meisterschaften/{mid}/durchgaenge/{s['durchgang_id']}/belegen")["ergebnis"]
    rep.check("M2 Mehrkampf-Start auf Stand 4 belegt", any(b["ok"] and b["lane_no"] == 4 for b in bel),
              [(b["name"], b["lane_no"], b.get("message")) for b in bel if b["lane_no"] == 4])
    st = wait_lane(4, lambda x: (x.get("discipline") or {}).get("part_count") == 2, 20)
    rep.check("M2 Stand-PC: Teil 1/2 Präzision, Serien-Takt hard", st["discipline"]["part_no"] == 1 and st["timer"]["series"]["enforced"], st["timer"].get("series"))
    def serie(n, pause=0.15):
        sp_post(4, "/series/start")
        shoot(4, n, delay=pause)
    shoot(4, 1)
    st = sp_get(4)
    rej = q(f"SELECT COUNT(*) FROM shots WHERE session_id='{lane_session(4)}' AND status='rejected'")
    rep.check("M2 Schuss ohne gestartete Serie verworfen (hard)", rej == "1", rej)
    serie(5)                     # Probe Teil 1
    for _ in range(4):
        serie(5)                 # 4 Wertungsserien
    st = wait_lane(4, lambda x: x["discipline"]["part_no"] == 2, 10)
    rep.check("M2 nach 20 Wertungsschüssen Teil 2 Schnellfeuer (Scheibe 8)", st["discipline"]["target_no"] == 8 and st["mode"] == "probe", st["discipline"])
    # Schnellfeuer-Probeserie: nur 2 Fenster treffen, Rest verpassen -> Fehlschuss 0
    sp_post(4, "/series/start")
    t0 = time.time()
    time.sleep(7.5); shoot(4, 1)
    time.sleep(max(0, 17.5 - (time.time() - t0))); shoot(4, 1)
    time.sleep(max(0, 54 - (time.time() - t0)))
    sid = lane_session(4)
    miss = q(f"SELECT COUNT(*) FROM shots WHERE session_id='{sid}' AND part_no=2 AND x_mm IS NULL AND status='valid'")
    rep.check("M2 verpasste Schnellfeuer-Fenster = 3 Fehlschüsse 0", miss == "3", miss)
    # Wertung Teil 2: 4 Serien, je Fenster ein Schuss
    st = wait_lane(4, lambda x: x["mode"] == "wertung", 10)
    for k in range(4):
        sp_post(4, "/series/start")
        t0 = time.time()
        for j in range(5):
            time.sleep(max(0, 7.5 + j * 10 - (time.time() - t0)))
            shoot(4, 1, delay=0)
        time.sleep(max(0, 50.5 - (time.time() - t0)))
    time.sleep(4)
    parts = q(f"SELECT string_agg(part_no||':'||kind||':'||n, ' ') FROM (SELECT part_no, kind, COUNT(*) n FROM shots WHERE session_id='{sid}' AND status='valid' GROUP BY 1,2 ORDER BY 1,2) t")
    ser = q(f"SELECT MIN(series_no)||'-'||MAX(series_no) FROM shots WHERE session_id='{sid}' AND kind='match' AND status='valid'")
    rep.check("M2 Teile am Schuss, Wertungsserien 1–8", "1:match:20" in parts and "2:match:20" in parts and ser == "1-8", f"{parts} / Serien {ser}")
    E = api.get(f"/api/meisterschaften/{mid}/ergebnisse")
    g = next(x for x in E if x["art"] == "einzel" and x["key"].split(":")[1] == mds["id"] and any(e["shots"] for e in x["einzel"]))
    e = next(e for e in g["einzel"] if e["shots"])
    rep.check("M2 Ergebnisliste: 40 Schuss, 8 Serien, Platz", e["shots"] == 40 and len(e["series"]) == 8 and e["place"] == 1,
              (e["last_name"], e["total"], e["series"]))
    pdf = api.get(f"/api/sessions/{sid}/pdf", raw=True)
    rep.check("M2 Einzelergebnis-PDF (Scheibe je Teil)", pdf[:4] == b"%PDF", f"{len(pdf)} Bytes")
    free_lanes(api, [4])
    return mid


if __name__ == "__main__":
    api = Api().admin()
    rep = Report("Meisterschaften (M1–M2)")
    free_lanes(api, list(range(4, 20)))  # Meyton-Planung belegt auch Staende ab 8
    sh = test_shooters(api)
    only = set(sys.argv[2:])
    for f in (m1, m2):
        if only and f.__name__ not in only:
            continue
        print(f"== {f.__name__}")
        rep.step(f.__name__ + " (Ablauf)", lambda f=f: f(api, rep, sh))
        free_lanes(api, list(range(4, 20)))  # Meyton-Planung belegt auch Staende ab 8
    rep.write(sys.argv[1] if len(sys.argv) > 1 else "report.md")
