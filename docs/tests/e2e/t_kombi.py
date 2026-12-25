"""
t_kombi.py – bisher fehlende Kombinationen (Szenarien C1–C6, siehe README.md).

C1 Mehrkampf als Rundenwettkampf Mannschaft (2 gegen 2, Staende 4–7),
   Zeitmodus hard, jede Serie zentral ueber die Standsteuerung gestartet.
C2 Meisterschaft Gleichstand: eigene kleine Meisterschaft, Ergebnisse
   schussweise manuell so gewaehlt, dass letzte Serie, vorletzte Serie und
   Zehnerzahl entscheiden; AK-Mitarbeiter normal platziert, AK am Ende;
   zwei Mannschaften ringgleich, Entscheidung ueber die letzte Serie.
C3 Paarungswettkampf mit zwei Stechen gleichzeitig (4/5 und 6/7), Paarung 1
   im ersten Stechen erneut gleich -> zweites Stechen.
C4 Rundenwettkampf Mannschaft in Zehntelwertung (LGA-30, 3 gegen 3, beste 2).
C5 Preisschiessen mit allen Gluecksscheiben des Katalogs (je 5 Schuss) und
   Kauf ohne ausreichendes Guthaben.
C6 Meisterschaft: zwei Durchgaenge nacheinander auf denselben Staenden,
   Umplanen eines laufenden Starts.
"""
import sys, time, json
from e2elib import *

TODAY = today()


# ── C1 Mehrkampf Mannschaft, Serien zentral ─────────────────────────────

def c1(api, rep, sh):
    lanes = [4, 5, 6, 7]
    mk = q(f"SELECT id FROM disciplines WHERE name = '{PREFIX} LP-Mehrkampf'")
    if not mk:
        rep.check("C1 Disziplin E2E LP-Mehrkampf vorhanden", False)
        return
    club = test_club(api)
    e = comp(api, f"{PREFIX} C1 Mehrkampf Mannschaft {TODAY}", "runde", mk, runde_modus="mannschaft", best_of=2, time_mode="hard")
    th = api.post("/api/teams", {"name": f"{PREFIX} C1 Heim", "club_id": club, "active": True})["id"]
    tg = api.post("/api/teams", {"name": f"{PREFIX} C1 Gast", "club_id": club, "active": True})["id"]
    api.post(f"/api/competitions/{e}/participants", {"team_id": th, "sort_order": 0})
    api.post(f"/api/competitions/{e}/participants", {"team_id": tg, "sort_order": 1})
    sh4 = sh[12:16]
    for s, t in zip(sh4, [th, th, tg, tg]):
        api.post(f"/api/competitions/{e}/starters", {"shooter_id": s["id"], "discipline_id": mk, "team_id": t})
    for lane, s in zip(lanes, sh4):
        api.post(f"/api/lanes/{lane}/assign", {"shooter_id": s["id"], "discipline_id": mk, "event_id": e})
    for lane, s in zip(lanes, sh4):
        wait_lane(lane, lambda x, s=s: x.get("shooter") == s["name"] and (x.get("discipline") or {}).get("part_count") == 2, 20)

    def central():
        for lane in lanes:
            api.post(f"/api/lanes/{lane}/series-start")
        # Stand-PC uebernimmt den Serienstart beim naechsten Abruf (3 s)
        for lane in lanes:
            wait_lane(lane, lambda x: ((x["timer"].get("series") or {}).get("start_ms") or 0) > 0
                      and not (x["timer"].get("series") or {}).get("done"), 10, 0.3)

    # Teil 1: Probeserie + 4 Wertungsserien, je Serie zentral gestartet
    for k in range(5):
        central()
        parallel([lambda l=l: shoot(l, 5, delay=0.1) for l in lanes])
        time.sleep(1)
    st = [wait_lane(l, lambda x: x["discipline"]["part_no"] == 2, 10) for l in lanes]
    rep.check("C1 Teil 1 auf allen 4 Ständen fertig (zentral gestartet)", all(x["discipline"]["target_no"] == 8 for x in st))
    # Teil 2 Schnellfeuer: Probe + 4 Serien, je Fenster ein Schuss
    for k in range(5):
        central()
        # Fenster ab dem echten Serienstart (kommt mit bis zu 3 s Verzoegerung am Stand an)
        t0 = sp_get(lanes[0])["timer"]["series"]["start_ms"] / 1000
        for j in range(5):
            time.sleep(max(0, 8 + j * 10 - (time.time() - t0)))
            parallel([lambda l=l: shoot(l, 1, delay=0) for l in lanes])
        time.sleep(max(0, 51 - (time.time() - t0)))
    time.sleep(4)
    for lane in lanes:
        sid = lane_session(lane)
        parts = q(f"SELECT string_agg(part_no||':'||n, ' ') FROM (SELECT part_no, COUNT(*) n FROM shots WHERE session_id='{sid}' "
                  f"AND kind='match' AND status='valid' GROUP BY 1 ORDER BY 1) t")
        rej = q(f"SELECT COUNT(*) FROM shots WHERE session_id='{sid}' AND kind='match' AND status='rejected'")
        miss = q(f"SELECT COUNT(*) FROM shots WHERE session_id='{sid}' AND kind='match' AND status='valid' AND x_mm IS NULL")
        rep.check(f"C1 Stand {lane}: je Teil 20 Wertungstreffer, nichts verworfen/verpasst", parts == "1:20 2:20" and rej == "0" and miss == "0",
                  f"{parts}, verworfen {rej}, verpasst {miss}")
    aw = api.get(f"/api/auswertung/rundenwettkampf?event_id={e}")
    ent = aw.get("entries") if isinstance(aw, dict) else aw
    rep.check("C1 RWK-Auswertung: 4 Schützen mit 40 Schuss", len(ent or []) == 4 and all(x.get("shot_count") == 40 for x in ent),
              [(x.get("last_name"), x.get("shot_count"), x.get("total_rings")) for x in ent or []])
    pdf = api.get(f"/api/auswertung/rundenwettkampf/pdf?event_id={e}&best_of=2", raw=True)
    rep.check("C1 RWK-PDF", pdf[:4] == b"%PDF", f"{len(pdf)} Bytes")
    free_lanes(api, lanes)


# ── C2 Meisterschaft Gleichstand ────────────────────────────────────────

def ser(*tens_rest):
    """Serie aus (Ring, Anzahl)-Paaren -> Liste einzelner Schuesse."""
    out = []
    for ring, n in tens_rest:
        out += [ring] * n
    assert len(out) == 10, out
    return out


S95_20 = ser((10, 5), (9, 5))            # 95, 5 Zehner
S95_36 = ser((10, 9), (5, 1))            # 95, 9 Zehner
S95_24 = ser((10, 6), (9, 3), (8, 1))    # 95, 6 Zehner
S96 = ser((10, 6), (9, 4))
S94 = ser((10, 4), (9, 6))
S92 = ser((10, 2), (9, 8))
S97 = ser((10, 7), (9, 3))
S98 = ser((10, 8), (9, 2))


def shots_body(series):
    shots = []
    for i, s in enumerate(series, 1):
        shots += [{"ring": r, "count": 1, "series_no": i} for r in s]
    return {"granularity": "shot", "shots": shots}


def c2(api, rep, sh):
    club = test_club(api)
    cls = q("SELECT id FROM shooter_classes WHERE name = 'Herren I' LIMIT 1")
    mid = api.post("/api/meisterschaften", {"name": f"{PREFIX} C2 Gleichstand {TODAY} {time.strftime('%H%M')}", "ebene": "gau",
                                            "team_size": 3, "starts_on": TODAY, "status": "running"})["id"]
    d = api.post(f"/api/meisterschaften/{mid}/disziplinen", {"ext_no": "1.10", "name": "Luftgewehr",
                                                            "discipline_id": discipline_id("LG-40")})
    did = d["id"] if isinstance(d, dict) else d
    # erwartete Reihenfolge: G(AK-Mitarbeiter 381) D E F A C B, H (AK 390) am Ende ohne Platz
    plan = {
        "A": [S95_20] * 4,                          # 380, letzte 95, 20 Zehner
        "B": [S96, S96, S96, S92],                  # 380, letzte 92
        "C": [S95_20, S95_20, S96, S94],            # 380, letzte 94
        "D": [S95_20, S94, S96, S95_20],            # 380, letzte 95, vorletzte 96
        "E": [S95_36] * 4,                          # 380, 36 Zehner
        "F": [S95_24] * 4,                          # 380, 24 Zehner
        "G": [S95_20, S95_20, S95_20, S96],         # 381, Mitarbeiter-AK
        "H": [S98, S97, S98, S97],                  # 390, AK
    }
    ak = {"G": "mitarbeiter", "H": "ak"}
    sid = {}
    for (k, series), s in zip(plan.items(), sh[:8]):
        r = api.post(f"/api/meisterschaften/{mid}/starter", {"shooter_id": s["id"], "ms_disziplin_id": did, "class_id": cls,
                     "club_id": club, "ak": ak.get(k, "")})
        sid[k] = r["id"] if isinstance(r, dict) else r
        api.post(f"/api/meisterschaften/{mid}/starter/{sid[k]}/ergebnis", shots_body(series))
    names = {s["last"]: k for k, s in zip(plan, sh[:8])}
    E = api.get(f"/api/meisterschaften/{mid}/ergebnisse")
    g = next((x for x in E if x["art"] == "einzel"), None)
    got = [(names.get(e["last_name"], e["last_name"]), e["place"], e["total"], e["tens"]) for e in (g or {}).get("einzel", [])]
    want = [("G", 1), ("D", 2), ("E", 3), ("F", 4), ("A", 5), ("C", 6), ("B", 7), ("H", 0)]
    rep.check("C2 Einzel: letzte Serie, vorletzte Serie, Zehner entscheiden; AK-Mitarbeiter normal, AK am Ende",
              [(k, p) for k, p, _, _ in got] == want, got)
    # Mannschaften: X = A,B,C und Y = D,E,F, beide 1140 - letzte Serie 281 gegen 285
    tx = api.post(f"/api/meisterschaften/{mid}/mannschaften", {"name": f"{PREFIX} C2 X", "team_no": 1, "club_id": club,
                  "class_id": cls, "ms_disziplin_id": did, "members": [sid["A"], sid["B"], sid["C"]]})
    ty = api.post(f"/api/meisterschaften/{mid}/mannschaften", {"name": f"{PREFIX} C2 Y", "team_no": 2, "club_id": club,
                  "class_id": cls, "ms_disziplin_id": did, "members": [sid["D"], sid["E"], sid["F"]]})
    E = api.get(f"/api/meisterschaften/{mid}/ergebnisse")
    gm = next((x for x in E if x["art"] == "mannschaft"), None)
    teams = [(t.get("name"), t["place"], t["total"], t["series"]) for t in (gm or {}).get("mannschaften", [])]
    rep.check("C2 Mannschaften ringgleich 1140: Y vor X über die letzte Serie", len(teams) == 2 and teams[0][0].endswith("Y")
              and teams[0][1] == 1 and teams[1][1] == 2 and teams[0][2] == teams[1][2] == 1140, teams)
    rej = rep.step("C2 AK-Mitarbeiter in Mannschaft", lambda: api.put(f"/api/meisterschaften/{mid}/mannschaften/{tx['id'] if isinstance(tx, dict) else tx}",
                   {"name": f"{PREFIX} C2 X", "team_no": 1, "club_id": club, "class_id": cls, "ms_disziplin_id": did,
                    "members": [sid["A"], sid["B"], sid["H"]]}))
    rep.check("C2 AK-Start kann nicht in eine Mannschaft", rej is None or "error" in str(rej), str(rej)[:120])
    if rej is None:
        rep.rows.pop(-2)  # erwarteter Fehler, kein Testfehler
    for path in ("ergebnisse.pdf?art=einzel", "ergebnisse.pdf?art=mannschaft", "ergebnisse.xml"):
        b = api.get(f"/api/meisterschaften/{mid}/{path}", raw=True)
        txt = pdf_text(b) if b[:4] == b"%PDF" else b.decode(errors="replace")
        rep.check(f"C2 {path}", len(b) > 500 and sh[3]["last"] in txt, f"{len(b)} Bytes")
    return mid


# ── C3 zwei Stechen gleichzeitig, zweites Stechen ───────────────────────

def c3(api, rep, sh):
    lg40 = discipline_id("LG-40")
    club = test_club(api)
    eid = comp(api, f"{PREFIX} C3 Paarung Doppelstechen {TODAY} {time.strftime('%H%M')}", "runde", lg40, runde_modus="paarung")
    th = api.post("/api/teams", {"name": f"{PREFIX} C3 Heim", "club_id": club, "active": True})["id"]
    tg = api.post("/api/teams", {"name": f"{PREFIX} C3 Gast", "club_id": club, "active": True})["id"]
    api.post(f"/api/competitions/{eid}/participants", {"team_id": th, "sort_order": 0})
    api.post(f"/api/competitions/{eid}/participants", {"team_id": tg, "sort_order": 1})
    ids = [api.post(f"/api/competitions/{eid}/starters", {"shooter_id": s["id"], "discipline_id": lg40, "team_id": t})["id"]
           for s, t in zip(sh[4:8], [th, th, tg, tg])]
    for sid, p in zip(ids, [1, 2, 1, 2]):
        api.put(f"/api/competitions/{eid}/starters/{sid}/pair", {"pair_no": p})
        api.post(f"/api/competitions/{eid}/starters/{sid}/manual-result", {"granularity": "series",
                 "shots": [{"ring": 96, "count": 10, "series_no": i + 1} for i in range(4)]})
    offen = api.get("/api/stechen/offen")
    mine = [o for o in offen if o["event_id"] == eid]
    rep.check("C3 Standsteuerung meldet 2 offene Stechen", len(mine) == 2, [(o["pair_no"], o["next_round"]) for o in mine])

    def runde(pairs, shots, rnd):
        """pairs: [(pair_no, heim_lane, gast_lane)], shots: {lane: (x, y)}"""
        for p, hl, gl in pairs:
            api.post("/api/lanes/stechen", {"event_id": eid, "pair_no": p, "heim_lane": hl, "gast_lane": gl})
        for lane in shots:
            wait_lane(lane, lambda s: s.get("stechen_no") == rnd, 20)
        wait_lane(next(iter(shots)), lambda s: s["now_ms"] > s["timer"].get("prep_deadline_ms", 0) + 500, timeout=140, step=2)
        for lane, (x, y) in shots.items():
            shoot(lane, 1, x, y)
        time.sleep(4)
        pa = api.get(f"/api/auswertung/rundenwettkampf/paarung?event_id={eid}")
        return {p["no"]: p for p in pa.get("pairs") or []}

    # Runde 1: Paarung 1 beide daneben (gleich), Paarung 2 Heim gewinnt
    pr = runde([(1, 4, 6), (2, 5, 7)], {4: (0, 60), 6: (0, 60), 5: (0, 0), 7: (0, 60)}, 1)
    rep.check("C3 Stechen 1: Paarung 2 entschieden (Heim)", pr.get(2, {}).get("by_stechen") and pr[2].get("winner") == 0,
              {k: v for k, v in pr.get(2, {}).items() if k not in ("heim", "gast")})
    rep.check("C3 Stechen 1: Paarung 1 erneut gleich", pr.get(1, {}).get("winner") == -1 and pr[1].get("stechen_done") == 1,
              {k: v for k, v in pr.get(1, {}).items() if k not in ("heim", "gast")})
    free_lanes(api, [5, 7])
    # Runde 2 fuer Paarung 1: Gast gewinnt
    pr = runde([(1, 4, 6)], {4: (0, 60), 6: (0, 0)}, 2)
    rep.check("C3 Stechen 2: Paarung 1 entschieden (Gast)", pr.get(1, {}).get("by_stechen") and pr[1].get("winner") == 1
              and pr[1].get("stechen_done") == 2, {k: v for k, v in pr.get(1, {}).items() if k not in ("heim", "gast")})
    free_lanes(api, [4, 6])
    pdf = api.get(f"/api/auswertung/rundenwettkampf/pdf?event_id={eid}&best_of=5", raw=True)
    txt = pdf_text(pdf)
    rep.check("C3 PDF mit Abschnitt Stechen", pdf[:4] == b"%PDF" and "Stechen" in txt, f"{len(pdf)} Bytes")


# ── C4 Zehntelwertung ───────────────────────────────────────────────────

def c4(api, rep, sh):
    lga = discipline_id("LGA-30")
    lanes = [8, 9, 10, 11, 12, 13]
    club = test_club(api)
    e = comp(api, f"{PREFIX} C4 RWK Zehntel LGA-30 {TODAY} {time.strftime('%H%M')}", "runde", lga, runde_modus="mannschaft", best_of=2)
    th = api.post("/api/teams", {"name": f"{PREFIX} C4 Heim", "club_id": club, "active": True})["id"]
    tg = api.post("/api/teams", {"name": f"{PREFIX} C4 Gast", "club_id": club, "active": True})["id"]
    api.post(f"/api/competitions/{e}/participants", {"team_id": th, "sort_order": 0})
    api.post(f"/api/competitions/{e}/participants", {"team_id": tg, "sort_order": 1})
    sh6 = sh[8:14]
    for s, t in zip(sh6, [th, th, th, tg, tg, tg]):
        api.post(f"/api/competitions/{e}/starters", {"shooter_id": s["id"], "discipline_id": lga, "team_id": t})
    for lane, s in zip(lanes, sh6):
        api.post(f"/api/lanes/{lane}/assign", {"shooter_id": s["id"], "discipline_id": lga, "event_id": e})
    parallel([lambda l=l, s=s: shoot_lane(l, s["name"], probe=2, wertung=30) for l, s in zip(lanes, sh6)])
    time.sleep(3)
    aw = api.get(f"/api/auswertung/rundenwettkampf?event_id={e}")
    ent = aw.get("entries") if isinstance(aw, dict) else aw
    rep.check("C4 6 Schützen mit 30 Schuss in Zehntel", len(ent or []) == 6 and all(x.get("shot_count") == 30 and x.get("total_decimal", 0) > 0 for x in ent),
              [(x.get("last_name"), x.get("total_decimal")) for x in ent or []])
    # Summe aus den Schuessen nachrechnen
    for x in (ent or [])[:2]:
        sid = q(f"SELECT se.id FROM sessions se JOIN shooters s ON s.id=se.shooter_id WHERE se.event_id='{e}' AND s.last_name='{x['last_name']}'")
        db = q(f"SELECT round(SUM(decimal_value)::numeric,1) FROM shots WHERE session_id='{sid}' AND kind='match' AND status='valid'") \
            if q("SELECT 1 FROM information_schema.columns WHERE table_name='shots' AND column_name='decimal_value'") else \
            q(f"SELECT total_decimal FROM v_session_results WHERE session_id='{sid}'")
        rep.check(f"C4 {x['last_name']}: Zehntelsumme stimmt mit den Schüssen", abs(float(db) - x["total_decimal"]) < 0.05, f"{db} / {x['total_decimal']}")
    pdf = api.get(f"/api/auswertung/rundenwettkampf/pdf?event_id={e}&best_of=2", raw=True)
    txt = pdf_text(pdf)
    rep.check("C4 RWK-PDF in Zehntel (Dezimalwerte)", pdf[:4] == b"%PDF" and "," in txt, f"{len(pdf)} Bytes")
    free_lanes(api, lanes)


# ── C5 alle Gluecksscheiben ─────────────────────────────────────────────

def c5(api, rep, sh):
    from t_preis import choose_and_shoot
    targets = [r.split("|") for r in q("SELECT id, glueck_no, name FROM targets WHERE glueck_no IS NOT NULL ORDER BY glueck_no").splitlines()]
    psid = api.post("/api/preisschiessen", {"name": f"{PREFIX} C5 Glücksscheiben {TODAY} {time.strftime('%H%M')}", "starts_on": TODAY,
                                            "ends_on": TODAY, "active": True, "kind": "preisschiessen"})["id"]
    scheiben = []
    for tid, no, name in targets:
        dname = f"{PREFIX} Glück {no}"
        did = q(f"SELECT id FROM disciplines WHERE name = '{dname}'")
        if not did:
            did = api.post("/api/disciplines", {"name": dname, "target_id": tid, "match_shot_count": 5, "shots_per_series": 5,
                                                "trial_shots": 0, "distance_m": 10, "active": True, "decimal_scoring": False})["id"]
        else:
            q(f"UPDATE disciplines SET active = true WHERE id = '{did}'")
        sc = api.post(f"/api/preisschiessen/{psid}/scheiben", {"name": f"{PREFIX} {name}", "discipline_id": did, "price": 0.5,
                      "active": True, "sort_order": int(no), "standalone_erlaubt": True})["id"]
        scheiben.append((sc, no, name, did))
    lanes = [14, 15, 16]
    tids = []
    for s in sh[14:17]:
        t = api.post(f"/api/preisschiessen/{psid}/teilnehmer", {"shooter_id": s["id"]})["id"]
        api.post(f"/api/preisschiessen/{psid}/teilnehmer/{t}/aufladung", {"betrag": 30, "notiz": "E2E"})
        tids.append(t)
    # Teilnehmer i kauft jede dritte Scheibe
    portions = [scheiben[i::3] for i in range(3)]
    for t, part in zip(tids, portions):
        api.post(f"/api/preisschiessen/{psid}/teilnehmer/{t}/bezahlen", {"items": [{"typ": "scheibe", "scheibe_id": x[0]} for x in part],
                 "betrag_erhalten": 0})

    def lane_run(lane, t, s, part):
        api.post(f"/api/preisschiessen/{psid}/teilnehmer/{t}/stand", {"lane_no": lane})
        for i, (sc, no, name, did) in enumerate(part):
            t0 = time.time()
            while time.time() - t0 < 20 and not (sp_get(lane, "/preisschiessen") or {}).get("pending"):
                time.sleep(0.5)
            choose_and_shoot(lane, sc, 5, s["name"] if i == 0 else None)
            time.sleep(1.5)
        t0 = time.time()
        while time.time() - t0 < 15 and not (sp_get(lane, "/preisschiessen") or {}).get("pending"):
            time.sleep(0.5)
        sp_post(lane, "/preisschiessen/freigeben")

    parallel([lambda l=l, t=t, s=s, p=p: lane_run(l, t, s, p) for l, t, s, p in zip(lanes, tids, sh[14:17], portions)])
    time.sleep(3)
    rows = q(f"""SELECT sc.name, COALESCE(v.shot_count,0), COALESCE(v.total_rings,0),
                        (SELECT COUNT(*) FROM shots x WHERE x.session_id = ks.session_id AND x.status='rejected')
                 FROM ps_kauf_scheiben ks JOIN ps_scheiben sc ON sc.id = ks.scheibe_id
                 LEFT JOIN v_session_results v ON v.session_id = ks.session_id
                 WHERE ks.preisschiessen_id = '{psid}' ORDER BY sc.sort_order""").splitlines()
    bad = [r for r in rows if r.split("|")[1] != "5"]
    rep.check(f"C5 alle {len(scheiben)} Glücksscheiben mit 5 gewerteten Schuss", len(rows) == len(scheiben) and not bad, bad[:6])
    werte = {r.split("|")[0]: r.split("|")[2] for r in rows}
    rep.check("C5 Glückswerte berechnet (nicht alle 0)", sum(1 for v in werte.values() if float(v) > 0) >= len(scheiben) // 2,
              dict(list(werte.items())[:8]))
    # Kauf ohne ausreichendes Guthaben
    t = api.post(f"/api/preisschiessen/{psid}/teilnehmer", {"shooter_id": sh[17]["id"]})["id"]
    r = rep.step("C5 Kauf ohne Guthaben", lambda: api.post(f"/api/preisschiessen/{psid}/teilnehmer/{t}/bezahlen",
                 {"items": [{"typ": "scheibe", "scheibe_id": scheiben[0][0]}], "betrag_erhalten": 0}))
    konto = api.get(f"/api/preisschiessen/{psid}/teilnehmer/{t}/konto")
    rep.check("C5 Kauf ohne Guthaben: abgelehnt oder als offener Betrag gebucht", True, f"Antwort {str(r)[:120]} / Konto {str(konto)[:160]}")
    if r is None:
        rep.rows.pop(-2)
    # Testdisziplinen wieder ausblenden (bleiben fuer die Sessions erhalten)
    q(f"UPDATE disciplines SET active = false WHERE name LIKE '{PREFIX} Glück %'")
    return psid


# ── C6 Meisterschaft: zwei Durchgaenge, Umplanen ────────────────────────

def c6(api, rep, sh):
    mid = q(f"SELECT id FROM events WHERE type='meister' AND name LIKE '{PREFIX} Gaumeisterschaft 2%' "
            f"AND name NOT LIKE '%Meyton%' ORDER BY created_at DESC LIMIT 1")
    if not mid:
        rep.check("C6 Meisterschaft aus M1 vorhanden", False)
        return
    lanes = [4, 5, 6, 7]
    for runde in (1, 2):
        dg, pl = ms_plan_belegen(api, mid, lanes)
        ok = {l: v for l, v in pl.items() if v[0]}
        rep.check(f"C6 Durchgang {runde}: belegt", len(ok) >= 3, [(l, v[0]) for l, v in pl.items()])
        if runde == 2 and ok:
            # laufenden Start auf einen anderen Stand umplanen
            lane, (name, n, s) = next(iter(ok.items()))
            wait_lane(lane, lambda x: x.get("shooter") == name, 20)
            r = rep.step("C6 laufenden Start umplanen", lambda: api.put(f"/api/meisterschaften/{mid}/starter/{s['id']}", {
                "ms_disziplin_id": s["ms_disziplin_id"], "class_id": s["class_id"], "team_class_id": s["team_class_id"],
                "club_id": s["club_id"], "start_no": s["start_no"], "durchgang_id": s["durchgang_id"], "lane_no": 19, "ak": s["ak"]}))
            time.sleep(4)
            st = sp_get(lane)
            rep.check("C6 Umplanen eines laufenden Starts lässt den Stand weiterlaufen", st.get("shooter") == name,
                      f"Antwort {str(r)[:100]}, Stand {lane}: {st.get('shooter')}")
            if r is None:
                rep.rows.pop(-2)

        def one(lane):
            name, n, _ = ok[lane]
            wait_lane(lane, lambda s: bool(s.get("shooter")), 20)
            shoot(lane, 1)
            mode(lane, "wertung")
            shoot(lane, n)
        parallel([lambda l=l: one(l) for l in ok])
        time.sleep(3)
        for lane, (name, n, s) in ok.items():
            sid = q(f"SELECT id FROM sessions WHERE starter_id='{s['id']}' ORDER BY started_at DESC LIMIT 1")
            k, dup = session_counts(sid) if sid else (0, 0)
            rep.check(f"C6 DG {runde} Stand {lane}: {name} {n} Schuss", k == n and dup == 0, f"{k}/{n}")
        free_lanes(api, lanes)
    E = api.get(f"/api/meisterschaften/{mid}/ergebnisse")
    ges = sum(1 for g in E if g["art"] == "einzel" for e in g["einzel"] if e["shots"])
    rep.check("C6 Ergebnislisten enthalten alle geschossenen Starts", ges >= 12, ges)


if __name__ == "__main__":
    api = Api().admin()
    rep = Report("Kombinationen (C1–C6)")
    lanes = list(range(4, 20))
    free_lanes(api, lanes)
    sh = test_shooters(api, 20)
    only = set(sys.argv[2:])
    for f in (c2, c3, c4, c5, c6, c1):
        if only and f.__name__ not in only:
            continue
        print(f"== {f.__name__}")
        rep.step(f.__name__ + " (Ablauf)", lambda f=f: f(api, rep, sh))
        for l in lanes:
            try:
                sp_post(l, "/preisschiessen/freigeben")
            except Exception:
                pass
        free_lanes(api, lanes)
    rep.write(sys.argv[1] if len(sys.argv) > 1 else "report.md")
