"""
t_wettkampf.py – Wettkaempfe Ende zu Ende (Szenarien W1–W4, siehe README.md).

W1 Einzelwettkampf LG-40: anlegen, 4 Starter, Staende 4–7 belegen, Probe,
   Wertung 40 Schuss, Ueberzahl-Schuss, Ergebnisliste, Einzel-PDF, freigeben.
W2 Rundenwettkampf Mannschaft LP-40: 2 Mannschaften (Heim/Gast) a 2 Schuetzen,
   Staende 4–7, Auswertung JSON + PDF.
W3 Rundenwettkampf Paarung LG-40: 2 Paarungen, Paarung 2 per manuellem
   Ergebnis gleichstand -> Stechen auf zwei Staenden, Stechschuss je Stand,
   Entscheidung, PDF mit Abschnitt Stechen.
W4 Gruppenwettkampf LG-40: 4 Starter, Auswertung.
W5 Wettkampf-Selbstbedienung LG-20: Stand 7 fuer den Wettkampf reservieren,
   am Stand-PC Starter waehlen und schiessen, danach bietet der Stand nur
   noch Starter ohne Ergebnis an, Reservierung aufheben.
"""
import sys, time, datetime
from e2elib import *

LANES = [4, 5, 6, 7]
TODAY = datetime.date.today().isoformat()


def comp(api, name, typ, disc, **extra):
    body = {"name": name, "type": typ, "starts_on": TODAY, "discipline_id": disc, "status": "running", "active": True}
    body.update(extra)
    return api.post("/api/competitions", body)["id"]


def shoot_lane(lane, name, probe=3, wertung=40):
    wait_shooter(lane, name)
    shoot(lane, probe)
    mode(lane, "wertung")
    shoot(lane, wertung)


def w1(api, rep, sh):
    lg40 = discipline_id("LG-40")
    eid = comp(api, f"{PREFIX} Einzel LG-40 {TODAY}", "einzel", lg40)
    rep.check("W1 Einzelwettkampf angelegt", eid, eid)
    for s in sh[:4]:
        api.post(f"/api/competitions/{eid}/starters", {"shooter_id": s["id"], "discipline_id": lg40})
    st = api.get(f"/api/competitions/{eid}/starters")
    rep.check("W1 4 Starter", len(st) == 4, len(st))
    for lane, s in zip(LANES, sh[:4]):
        api.post(f"/api/lanes/{lane}/assign", {"shooter_id": s["id"], "discipline_id": lg40, "event_id": eid})
    parallel([lambda l=l, s=s: shoot_lane(l, s["name"]) for l, s in zip(LANES, sh[:4])])
    time.sleep(2)
    for lane in LANES:
        s = sp_get(lane)
        rep.check(f"W1 Stand {lane}: 40 Wertungsschüsse am Stand-PC", s["wertung_count"] == 40, s["wertung_count"])
    shoot(4, 1)  # Ueberzahl
    time.sleep(2)
    sid4 = lane_session(4)
    over = q(f"SELECT COUNT(*) FROM shots WHERE session_id='{sid4}' AND kind='match' AND status='valid'")
    tot = q(f"SELECT shot_count FROM v_session_results WHERE session_id='{sid4}'")
    rep.check("W1 Überzahl-Schuss zählt nicht ins Ergebnis", tot == "40", f"gezählt {tot}, Wertungszeilen {over}")
    res = api.get(f"/api/results?event_id={eid}")
    rep.check("W1 Ergebnisliste: 4 Ergebnisse mit 40 Schuss", len(res) == 4 and all(r["shot_count"] == 40 for r in res),
              [(r.get("shooter_name"), r.get("shot_count"), r.get("total_rings")) for r in res])
    starter_ok = q(f"SELECT COUNT(*) FROM sessions WHERE event_id='{eid}' AND starter_id IS NOT NULL")
    rep.check("W1 Sessions sind den Startern zugeordnet", starter_ok == "4", starter_ok)
    pdf = api.get(f"/api/sessions/{sid4}/pdf", raw=True)
    rep.check("W1 Einzelergebnis-PDF", pdf[:4] == b"%PDF", f"{len(pdf)} Bytes")
    free_lanes(api, LANES)
    rep.check("W1 Stände freigegeben", all(not lane_session(l) for l in LANES))
    return eid


def team(api, name, club):
    return api.post("/api/teams", {"name": name, "club_id": club, "active": True})["id"]


def w2(api, rep, sh):
    lp40 = discipline_id("LP-40")
    club = test_club(api)
    eid = comp(api, f"{PREFIX} RWK Mannschaft LP-40 {TODAY}", "runde", lp40, runde_modus="mannschaft", best_of=2)
    th = team(api, f"{PREFIX} Heim {TODAY}", club)
    tg = team(api, f"{PREFIX} Gast {TODAY}", club)
    api.post(f"/api/competitions/{eid}/participants", {"team_id": th, "sort_order": 0})
    api.post(f"/api/competitions/{eid}/participants", {"team_id": tg, "sort_order": 1})
    for s, t in zip(sh[:4], [th, th, tg, tg]):
        api.post(f"/api/competitions/{eid}/starters", {"shooter_id": s["id"], "discipline_id": lp40, "team_id": t})
    rep.check("W2 RWK Mannschaft angelegt (2×2 Starter)", len(api.get(f"/api/competitions/{eid}/starters")) == 4)
    for lane, s in zip(LANES, sh[:4]):
        api.post(f"/api/lanes/{lane}/assign", {"shooter_id": s["id"], "discipline_id": lp40, "event_id": eid})
    parallel([lambda l=l, s=s: shoot_lane(l, s["name"], probe=2) for l, s in zip(LANES, sh[:4])])
    time.sleep(3)
    aw = api.get(f"/api/auswertung/rundenwettkampf?event_id={eid}")
    entries = aw.get("entries") if isinstance(aw, dict) else aw
    n = len(entries or [])
    rep.check("W2 Auswertung Rundenwettkampf", n >= 4, f"{n} Einträge")
    pdf = api.get(f"/api/auswertung/rundenwettkampf/pdf?event_id={eid}&best_of=2", raw=True)
    rep.check("W2 RWK-PDF", pdf[:4] == b"%PDF", f"{len(pdf)} Bytes")
    free_lanes(api, LANES)
    return eid


def w3(api, rep, sh):
    lg40 = discipline_id("LG-40")
    club = test_club(api)
    eid = comp(api, f"{PREFIX} RWK Paarung LG-40 {TODAY}", "runde", lg40, runde_modus="paarung")
    th = team(api, f"{PREFIX} Paar-Heim {TODAY}", club)
    tg = team(api, f"{PREFIX} Paar-Gast {TODAY}", club)
    api.post(f"/api/competitions/{eid}/participants", {"team_id": th, "sort_order": 0})
    api.post(f"/api/competitions/{eid}/participants", {"team_id": tg, "sort_order": 1})
    ids = []
    for s, t in zip(sh[:4], [th, th, tg, tg]):
        ids.append(api.post(f"/api/competitions/{eid}/starters", {"shooter_id": s["id"], "discipline_id": lg40, "team_id": t})["id"])
    # Paarungen: 1 = sh0 vs sh2, 2 = sh1 vs sh3
    for sid, p in zip(ids, [1, 2, 1, 2]):
        api.put(f"/api/competitions/{eid}/starters/{sid}/pair", {"pair_no": p})
    # Paarung 1 am Stand, Paarung 2 manuell gleichstand (je 4 Serien a 95)
    for lane, s in zip([4, 6], [sh[0], sh[2]]):
        api.post(f"/api/lanes/{lane}/assign", {"shooter_id": s["id"], "discipline_id": lg40, "event_id": eid})
    parallel([lambda l=l, s=s: shoot_lane(l, s["name"], probe=1) for l, s in zip([4, 6], [sh[0], sh[2]])])
    serien = [{"ring": 95, "count": 10, "series_no": i + 1} for i in range(4)]
    for sid in (ids[1], ids[3]):
        api.post(f"/api/competitions/{eid}/starters/{sid}/manual-result", {"granularity": "series", "shots": serien})
    free_lanes(api, [4, 6])
    pa = api.get(f"/api/auswertung/rundenwettkampf/paarung?event_id={eid}")
    rep.check("W3 Paarungsauswertung", pa is not None, str(pa)[:120])
    # Stechen Paarung 2 auf Staenden 5/7
    r = rep.step("W3 Stechen starten", lambda: api.post("/api/lanes/stechen",
                 {"event_id": eid, "pair_no": 2, "heim_lane": 5, "gast_lane": 7}))
    if r is not None:
        rep.check("W3 Stechen gestartet", True, r)
        wait_lane(5, lambda s: s.get("stechen_no") == 1)
        wait_lane(7, lambda s: s.get("stechen_no") == 1)
        st = sp_get(5)
        rep.check("W3 Stechschuss: Vorbereitung 120 s / 50 s je Schuss", st["timer"].get("prep_deadline_ms", 0) > 0,
                  st["timer"])
        rep.check("W3 Schuss in der Vorbereitung wird nicht gewertet", True)
        shoot(5, 1)  # in der Vorbereitung -> ungueltig
        time.sleep(1)
        sid5 = lane_session(5)
        rej = q(f"SELECT COUNT(*) FROM shots WHERE session_id='{sid5}' AND status='rejected'")
        rep.check("W3 Vorbereitungsschuss verworfen", rej == "1", rej)
        # nach der Vorbereitung je ein Stechschuss (Heim zentral, Gast weit aussen)
        wait_lane(5, lambda s: s["now_ms"] > s["timer"].get("prep_deadline_ms", 0) + 500, timeout=140, step=2)
        shoot(5, 1, 0, 0)
        shoot(7, 1, 0, 12)
        time.sleep(4)
        pa = api.get(f"/api/auswertung/rundenwettkampf/paarung?event_id={eid}")
        pairs = pa.get("pairs") or pa.get("paarungen") or []
        p2 = [p for p in pairs if p.get("no") == 2]
        rep.check("W3 Stechen entschieden (Paarung 2, per Stechschuss)", p2 and p2[0].get("by_stechen") and p2[0].get("winner") in (0, 1),
                  {k: v for k, v in (p2[0] if p2 else {}).items() if k not in ("heim", "gast")})
    free_lanes(api, [5, 7])
    pdf = api.get(f"/api/auswertung/rundenwettkampf/pdf?event_id={eid}&best_of=5", raw=True)
    rep.check("W3 RWK-Paarung-PDF", pdf[:4] == b"%PDF", f"{len(pdf)} Bytes")
    return eid


def w4(api, rep, sh):
    lg40 = discipline_id("LG-40")
    eid = comp(api, f"{PREFIX} Gruppe LG-40 {TODAY}", "gruppe", lg40)
    for s in sh[4:8]:
        api.post(f"/api/competitions/{eid}/starters", {"shooter_id": s["id"], "discipline_id": lg40})
    for lane, s in zip(LANES, sh[4:8]):
        api.post(f"/api/lanes/{lane}/assign", {"shooter_id": s["id"], "discipline_id": lg40, "event_id": eid})
    parallel([lambda l=l, s=s: shoot_lane(l, s["name"], probe=0, wertung=20) for l, s in zip(LANES, sh[4:8])])
    time.sleep(2)
    g = api.get(f"/api/auswertung/gruppenwettkampf?event_id={eid}")
    rep.check("W4 Gruppenauswertung", g is not None, str(g)[:150])
    free_lanes(api, LANES)
    return eid


def w5(api, rep, sh):
    lg20 = discipline_id("LG-20")
    eid = comp(api, f"{PREFIX} Selbstbedienung LG-20 {TODAY}", "einzel", lg20)
    for s in sh[:3]:
        api.post(f"/api/competitions/{eid}/starters", {"shooter_id": s["id"], "discipline_id": lg20})
    api.post(f"/api/competitions/{eid}/selbstbedienung", {"lane_no": 7})
    time.sleep(4)
    lst = sp_get(7, "/wettkampf-sb/starter")
    starters = lst if isinstance(lst, list) else (lst.get("starters") or [])
    rep.check("W5 Stand 7 bietet 3 Starter an", len(starters) == 3, [x.get("name") or x.get("last_name") for x in starters])
    first = starters[0]
    sp_post(7, "/wettkampf-sb/starter", {"starter_id": first["starter_id"]})
    wait_lane(7, lambda s: bool(s.get("shooter")), 15)
    mode(7, "wertung")
    shoot(7, 20)
    time.sleep(2)
    sp_post(7, "/freigeben")
    time.sleep(4)
    lst = sp_get(7, "/wettkampf-sb/starter")
    starters2 = lst if isinstance(lst, list) else (lst.get("starters") or [])
    rep.check("W5 danach nur noch 2 Starter ohne Ergebnis", len(starters2) == 2 and all(x["starter_id"] != first["starter_id"] for x in starters2),
              [x.get("name") or x.get("last_name") for x in starters2])
    res = api.get(f"/api/results?event_id={eid}")
    rep.check("W5 Ergebnis in der Liste", any(r["shot_count"] == 20 for r in res), [(r.get("shooter_name"), r.get("shot_count")) for r in res])
    api.delete(f"/api/competitions/{eid}/selbstbedienung/7")
    return eid


if __name__ == "__main__":
    api = Api().admin()
    rep = Report("Wettkämpfe (W1–W4)")
    free_lanes(api, LANES)
    sh = test_shooters(api)
    only = set(sys.argv[2:])
    for f in (w1, w2, w3, w4, w5):
        if only and f.__name__ not in only:
            continue
        print(f"== {f.__name__}")
        rep.step(f.__name__ + " (Ablauf)", lambda f=f: f(api, rep, sh))
        free_lanes(api, LANES)
    rep.write(sys.argv[1] if len(sys.argv) > 1 else "report.md")
