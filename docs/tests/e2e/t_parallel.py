"""
t_parallel.py – mehrere Veranstaltungen gleichzeitig (Szenarien K1–K4,
siehe README.md). Hoechstens drei Veranstaltungen laufen parallel.

K1 Einzelwettkampf LG-40 (Staende 8–11) + Rundenwettkampf Mannschaft LP-40
   (12–15) + Preisschiessen (16–18) gleichzeitig.
K2 Meisterschafts-Durchgang (4–7) + Vereinsabend (8–10) +
   Wettkampf-Selbstbedienung LG-20 (15–16, 4 Starter in zwei Runden).
K3 Zwei Preisschiessen gleichzeitig (PS-A zugewiesen 17–18, PS-B in
   Selbstbedienung 19) + Gruppenwettkampf LG-20 (11–14).
K4 Last: ein Einzelwettkampf LG-40 mit 16 Startern auf den Staenden 4–19,
   schnelle Schussfolge.

Geprueft wird jeweils: jede Session gehoert zur richtigen Veranstaltung und
zum richtigen Schuetzen, alle Schuesse kommen an (keine doppelten
Schussnummern), Ergebnislisten/Wertungen enthalten genau die eigenen
Teilnehmer.
"""
import sys, time, json
from e2elib import *

ALL = list(range(4, 20))
TODAY = today()


def check_sessions(rep, tag, eid, lanes_names, shots):
    """Sessions der Veranstaltung: richtiger Schuetze, Schusszahl, keine Doppel."""
    rows = q(f"""SELECT l.lane_no, sh.last_name, se.id FROM sessions se JOIN lanes l ON l.id=se.lane_id
                 JOIN shooters sh ON sh.id=se.shooter_id WHERE se.event_id='{eid}' ORDER BY l.lane_no""")
    got = {}
    for r in rows.splitlines():
        lane, last, sid = r.split("|")
        got.setdefault(int(lane), []).append((last, sid))
    for lane, last in lanes_names.items():
        ss = got.get(lane, [])
        mine = [sid for l, sid in ss if l == last]
        n, dup = session_counts(mine[-1]) if mine else (0, 0)
        rep.check(f"{tag} Stand {lane}: {last} – {shots} Wertungsschüsse, keine Doppel",
                  mine and n == shots and dup == 0, f"{n} Schuss, {dup} doppelt, Sessions {[(l) for l, _ in ss]}")
    fremd = [lane for lane in got if lane not in lanes_names]
    rep.check(f"{tag} keine Sessions auf fremden Ständen", not fremd, fremd)


# ── Bausteine ───────────────────────────────────────────────────────────

def ps_anlegen(api, name, sh, s_list=(("Meister LG-20", "LG-20", 4.0), ("Teiler LG", "LG-1-W", 1.0))):
    psid = api.post("/api/preisschiessen", {"name": name, "starts_on": TODAY, "ends_on": TODAY, "active": True,
                                            "kind": "preisschiessen"})["id"]
    sc = []
    for i, (n, d, p) in enumerate(s_list):
        sc.append(api.post(f"/api/preisschiessen/{psid}/scheiben", {"name": f"{PREFIX} {n}", "discipline_id": discipline_id(d),
                  "price": p, "active": True, "sort_order": i + 1, "standalone_erlaubt": True})["id"])
    w = api.post(f"/api/preisschiessen/{psid}/wertungen", {"typ": "meister", "wertungsfeld": "ring",
                 "short_desc": f"{PREFIX} Meister", "visible": True, "anz_summe": 1, "scheiben": [{"scheibe_id": sc[0], "faktor": 1}]})
    tids = []
    for s in sh:
        t = api.post(f"/api/preisschiessen/{psid}/teilnehmer", {"shooter_id": s["id"]})["id"]
        api.post(f"/api/preisschiessen/{psid}/teilnehmer/{t}/aufladung", {"betrag": 30, "notiz": "E2E"})
        api.post(f"/api/preisschiessen/{psid}/teilnehmer/{t}/bezahlen", {"items": [{"typ": "scheibe", "scheibe_id": x} for x in sc],
                 "betrag_erhalten": 0})
        tids.append(t)
    return psid, sc, w["id"], tids


def ps_stand(api, psid, tid, lane, name, scheiben_shots):
    """Teilnehmer auf den Stand, nacheinander Scheiben waehlen und schiessen."""
    from t_preis import choose_and_shoot
    api.post(f"/api/preisschiessen/{psid}/teilnehmer/{tid}/stand", {"lane_no": lane})
    for i, (sid, n) in enumerate(scheiben_shots):
        t0 = time.time()
        while time.time() - t0 < 20 and not (sp_get(lane, "/preisschiessen") or {}).get("pending"):
            time.sleep(0.7)
        choose_and_shoot(lane, sid, n, name if i == 0 else None)
        time.sleep(2)
    t0 = time.time()
    while time.time() - t0 < 15 and not (sp_get(lane, "/preisschiessen") or {}).get("pending"):
        time.sleep(0.7)
    sp_post(lane, "/preisschiessen/freigeben")


def ps_check(api, rep, tag, psid, w, tids, n_scheiben):
    n = q(f"""SELECT COUNT(*) FROM ps_kauf_scheiben ks JOIN v_session_results v ON v.session_id = ks.session_id
              WHERE ks.preisschiessen_id = '{psid}' AND v.shot_count > 0""")
    rep.check(f"{tag} {n_scheiben} Scheiben beschossen", n == str(n_scheiben), n)
    fremd = q(f"""SELECT COUNT(*) FROM ps_kauf_scheiben ks JOIN ps_kaeufe k ON k.id = ks.kauf_id
                  JOIN ps_teilnehmer t ON t.id = k.teilnehmer_id JOIN sessions se ON se.id = ks.session_id
                  WHERE ks.preisschiessen_id = '{psid}' AND (t.preisschiessen_id <> '{psid}' OR se.shooter_id <> t.shooter_id)""")
    rep.check(f"{tag} jede Scheibe vom eigenen Teilnehmer beschossen", fremd == "0", fremd)
    api.post(f"/api/preisschiessen/{psid}/auswertung-recompute")
    time.sleep(2)
    e = api.get(f"/api/preisschiessen/{psid}/wertungen/{w}/ergebnis")
    rows = e if isinstance(e, list) else (e.get("rows") or [])
    rep.check(f"{tag} Wertung Meister: {len(tids)} Teilnehmer", len(rows) == len(tids),
              [(r.get("nachname"), r.get("summe")) for r in rows])


def va_anlegen(api, rep, tag, sh):
    """Vereinsabend: Saison klonen, Teilnehmer mit Einlage aus dem eigenen Angebot."""
    src = q("SELECT id FROM preisschiessen WHERE name = 'Saison 2026-27' LIMIT 1")
    psid = api.post(f"/api/preisschiessen/{src}/clone", {"name": f"{PREFIX} Vereinsabend parallel {TODAY} {time.strftime('%H%M')}"})
    psid = psid.get("id") if isinstance(psid, dict) else psid
    scheiben = api.get(f"/api/preisschiessen/{psid}/scheiben")
    el = [x for x in scheiben if x.get("scoring_mode") == "elektronisch"]
    plan = []
    for s in sh:
        t = api.post(f"/api/preisschiessen/{psid}/teilnehmer", {"shooter_id": s["id"]})["id"]
        api.post(f"/api/preisschiessen/{psid}/teilnehmer/{t}/aufladung", {"betrag": 30, "notiz": "E2E"})
        ang = api.get(f"/api/preisschiessen/{psid}/teilnehmer/{t}/angebot")
        wahl = next(((st, x) for st in ang.get("sets") or [] for it in st.get("items") or []
                     for x in el if x["id"] == it.get("scheibe_id")), None)
        if not wahl:
            rep.check(f"{tag} {s['last']}: Einlage im Angebot", False)
            continue
        st, sc = wahl
        api.post(f"/api/preisschiessen/{psid}/teilnehmer/{t}/bezahlen", {"items": [{"typ": "set", "set_id": st["id"]}], "betrag_erhalten": 0})
        n = int(q(f"SELECT match_shot_count FROM disciplines WHERE id='{sc['discipline_id']}'"))
        plan.append((t, s, sc["id"], n))
    return psid, plan


# ── Szenarien ───────────────────────────────────────────────────────────

def k1(api, rep, sh):
    lg40, lp40 = discipline_id("LG-40"), discipline_id("LP-40")
    club = test_club(api)
    # A Einzel
    ea = comp(api, f"{PREFIX} K1 Einzel LG-40 {TODAY}", "einzel", lg40)
    la, sa = [8, 9, 10, 11], sh[0:4]
    # B RWK Mannschaft
    eb = comp(api, f"{PREFIX} K1 RWK Mannschaft LP-40 {TODAY}", "runde", lp40, runde_modus="mannschaft", best_of=2)
    th = api.post("/api/teams", {"name": f"{PREFIX} K1 Heim {TODAY}", "club_id": club, "active": True})["id"]
    tg = api.post("/api/teams", {"name": f"{PREFIX} K1 Gast {TODAY}", "club_id": club, "active": True})["id"]
    api.post(f"/api/competitions/{eb}/participants", {"team_id": th, "sort_order": 0})
    api.post(f"/api/competitions/{eb}/participants", {"team_id": tg, "sort_order": 1})
    lb, sb = [12, 13, 14, 15], sh[4:8]
    for s, t in zip(sb, [th, th, tg, tg]):
        api.post(f"/api/competitions/{eb}/starters", {"shooter_id": s["id"], "discipline_id": lp40, "team_id": t})
    # C Preisschiessen
    lc, scc = [16, 17, 18], sh[8:11]
    psid, sc, w, tids = ps_anlegen(api, f"{PREFIX} K1 Preisschießen {TODAY}", scc)
    rep.check("K1 drei Veranstaltungen angelegt", ea and eb and psid)

    def run_a():
        einzel_belegen(api, ea, lg40, la, sa)
        parallel([lambda l=l, s=s: shoot_lane(l, s["name"]) for l, s in zip(la, sa)])

    def run_b():
        for lane, s in zip(lb, sb):
            api.post(f"/api/lanes/{lane}/assign", {"shooter_id": s["id"], "discipline_id": lp40, "event_id": eb})
        parallel([lambda l=l, s=s: shoot_lane(l, s["name"], probe=2) for l, s in zip(lb, sb)])

    def run_c():
        parallel([lambda l=l, t=t, s=s: ps_stand(api, psid, t, l, s["name"], [(sc[0], 20), (sc[1], 1)])
                  for l, t, s in zip(lc, tids, scc)])

    t0 = time.time()
    parallel([run_a, run_b, run_c])
    rep.check("K1 parallel durchgelaufen", True, f"{time.time() - t0:.0f} s")
    time.sleep(3)
    check_sessions(rep, "K1-A", ea, {l: s["last"] for l, s in zip(la, sa)}, 40)
    check_sessions(rep, "K1-B", eb, {l: s["last"] for l, s in zip(lb, sb)}, 40)
    res = api.get(f"/api/results?event_id={ea}")
    rep.check("K1-A Ergebnisliste: genau die 4 eigenen Starter", sorted(r["shooter_name"].split(",")[0] for r in res) ==
              sorted(s["last"] for s in sa), [r["shooter_name"] for r in res])
    aw = api.get(f"/api/auswertung/rundenwettkampf?event_id={eb}")
    ent = aw.get("entries") if isinstance(aw, dict) else aw
    rep.check("K1-B RWK-Auswertung: 4 Einträge", len(ent or []) == 4, len(ent or []))
    ps_check(api, rep, "K1-C", psid, w, tids, 6)
    free_lanes(api, la + lb)


def k2(api, rep, sh):
    mid = q(f"SELECT id FROM events WHERE type='meister' AND name LIKE '{PREFIX} Gaumeisterschaft 2%' "
            f"AND name NOT LIKE '%Meyton%' ORDER BY created_at DESC LIMIT 1")
    if not mid:
        rep.check("K2 Meisterschaft aus M1 vorhanden", False, "erst t_meister.py m1 laufen lassen")
        return
    lg20 = discipline_id("LG-20")
    la = [4, 5, 6, 7]
    lb, sb = [8, 9, 10], sh[11:14]
    lc, sc = [15, 16], sh[14:18]
    psid, plan = va_anlegen(api, rep, "K2-B", sb)
    ec = comp(api, f"{PREFIX} K2 Selbstbedienung LG-20 {TODAY}", "einzel", lg20)
    for s in sc:
        api.post(f"/api/competitions/{ec}/starters", {"shooter_id": s["id"], "discipline_id": lg20})
    info = {}

    def run_a():
        dg, pl = ms_plan_belegen(api, mid, la)
        info["dg"], info["pl"] = dg, pl
        def one(lane):
            name, n, _ = pl[lane]
            wait_lane(lane, lambda s: bool(s.get("shooter")), 20)
            shoot(lane, 2)
            mode(lane, "wertung")
            shoot(lane, n)
        parallel([lambda l=l: one(l) for l in pl if pl[l][0]])

    def run_b():
        parallel([lambda l=l, p=p: ps_stand(api, psid, p[0], l, p[1]["name"], [(p[2], p[3])]) for l, p in zip(lb, plan)])

    def run_c():
        for lane in lc:
            api.post(f"/api/competitions/{ec}/selbstbedienung", {"lane_no": lane})
        time.sleep(4)
        for runde in range(2):
            def one(lane, k):
                lst = sp_get(lane, "/wettkampf-sb/starter")
                st = lst if isinstance(lst, list) else (lst.get("starters") or [])
                # Stand 15 nimmt den ersten, Stand 16 den letzten freien Starter
                pick = st[0] if k == 0 else st[-1]
                sp_post(lane, "/wettkampf-sb/starter", {"starter_id": pick["starter_id"]})
                wait_lane(lane, lambda s: bool(s.get("shooter")), 15)
                time.sleep(3)
                mode(lane, "wertung")
                shoot(lane, 20)
                time.sleep(2)
                sp_post(lane, "/freigeben")
            # nacheinander waehlen (sonst greifen beide nach demselben Starter), dann parallel schiessen
            ts = []
            for k, lane in enumerate(lc):
                import threading
                t = threading.Thread(target=one, args=(lane, k)); t.start(); ts.append(t)
                time.sleep(5)
            [t.join() for t in ts]
            time.sleep(4)

    t0 = time.time()
    parallel([run_a, run_b, run_c])
    rep.check("K2 parallel durchgelaufen", True, f"{time.time() - t0:.0f} s")
    time.sleep(3)
    pl = info.get("pl", {})
    rep.check("K2-A Meisterschafts-Durchgang belegt", sum(1 for v in pl.values() if v[0]) >= 3,
              [(l, v[0]) for l, v in pl.items()])
    for lane, (name, n, s) in pl.items():
        if not name:
            continue
        sid = q(f"SELECT id FROM sessions WHERE starter_id='{s['id']}' ORDER BY started_at DESC LIMIT 1")
        k, dup = session_counts(sid) if sid else (0, 0)
        rep.check(f"K2-A Stand {lane}: {name} {n} Schuss", k == n and dup == 0, f"{k}/{n}, doppelt {dup}")
    tw = api.get(f"/api/preisschiessen/{psid}/vereinsabend/tagesergebnisse?datum={TODAY}")
    namen = json.dumps(tw, ensure_ascii=False)
    rep.check("K2-B Vereinsabend: Tagesergebnisse der 3 Teilnehmer", all(s["last"] in namen for s in sb), namen[:200])
    res = api.get(f"/api/results?event_id={ec}")
    rep.check("K2-C Selbstbedienung: 4 Starter mit 20 Schuss", len(res) == 4 and all(r["shot_count"] == 20 for r in res),
              [(r["shooter_name"], r["shot_count"]) for r in res])
    rep.check("K2-C jede Session mit Starter verknüpft",
              q(f"SELECT COUNT(*) FROM sessions WHERE event_id='{ec}' AND starter_id IS NULL") == "0")
    for lane in lc:
        try:
            api.delete(f"/api/competitions/{ec}/selbstbedienung/{lane}")
        except ApiError:
            pass
    free_lanes(api, la + lb + lc)


def k3(api, rep, sh):
    lg20 = discipline_id("LG-20")
    psa, sca, wa, ta = ps_anlegen(api, f"{PREFIX} K3 PS-A {TODAY}", sh[0:2])
    psb, scb, wb, tb = ps_anlegen(api, f"{PREFIX} K3 PS-B {TODAY}", sh[2:3], s_list=(("B-Meister LG-20", "LG-20", 3.0),))
    eg = comp(api, f"{PREFIX} K3 Gruppe LG-20 {TODAY}", "gruppe", lg20)
    lg_, sg = [11, 12, 13, 14], sh[4:8]

    def run_a():
        parallel([lambda l=l, t=t, s=s: ps_stand(api, psa, t, l, s["name"], [(sca[0], 20), (sca[1], 1)])
                  for l, t, s in zip([17, 18], ta, sh[0:2])])

    def run_b():
        lane = 19
        api.post(f"/api/preisschiessen/{psb}/selbstbedienung-alle", {"aktiv": True, "lanes": [lane]})
        time.sleep(4)
        hits = sp_get(lane, f"/preisschiessen/teilnehmer-suche?q={sh[2]['last']}")
        hits = hits if isinstance(hits, list) else (hits.get("teilnehmer") or hits.get("treffer") or [])
        # Teilnehmer aus PS-A darf in PS-B nicht gefunden werden
        fremd = sp_get(lane, f"/preisschiessen/teilnehmer-suche?q={sh[0]['last']}")
        fremd = fremd if isinstance(fremd, list) else (fremd.get("teilnehmer") or fremd.get("treffer") or [])
        rep.check("K3-B Suche am Stand findet nur Teilnehmer von PS-B", hits and not fremd,
                  {"eigen": len(hits or []), "fremd": len(fremd or [])})
        if not hits:
            return
        sp_post(lane, "/preisschiessen/teilnehmer", {"teilnehmer_id": hits[0].get("teilnehmer_id") or hits[0].get("id")})
        time.sleep(4)
        info = sp_get(lane, "/preisschiessen")
        ang = [x["name"] for x in (info.get("angebot") or {}).get("scheiben") or []]
        rep.check("K3-B Angebot am Stand nur aus PS-B", ang and all("B-Meister" in n for n in ang), ang)
        from t_preis import choose_and_shoot
        choose_and_shoot(lane, scb[0], 20, None)
        time.sleep(3)
        sp_post(lane, "/preisschiessen/freigeben")
        time.sleep(3)
        sp_post(lane, "/preisschiessen/verlassen")

    def run_c():
        einzel_belegen(api, eg, lg20, lg_, sg)
        parallel([lambda l=l, s=s: shoot_lane(l, s["name"], probe=1, wertung=20) for l, s in zip(lg_, sg)])

    t0 = time.time()
    parallel([run_a, run_b, run_c])
    rep.check("K3 parallel durchgelaufen", True, f"{time.time() - t0:.0f} s")
    time.sleep(3)
    ps_check(api, rep, "K3-A", psa, wa, ta, 4)
    ps_check(api, rep, "K3-B", psb, wb, tb, 1)
    check_sessions(rep, "K3-C", eg, {l: s["last"] for l, s in zip(lg_, sg)}, 20)
    g = api.get(f"/api/auswertung/gruppenwettkampf?event_id={eg}")
    rep.check("K3-C Gruppenauswertung", g is not None, str(g)[:120])
    free_lanes(api, lg_)


def k4(api, rep, sh):
    lg40 = discipline_id("LG-40")
    e = comp(api, f"{PREFIX} K4 Last 16 Stände LG-40 {TODAY}", "einzel", lg40)
    sh16 = sh[:16]
    einzel_belegen(api, e, lg40, ALL, sh16)
    t0 = time.time()
    parallel([lambda l=l, s=s: shoot_lane(l, s["name"], probe=5, wertung=40, delay=0.05) for l, s in zip(ALL, sh16)])
    dt = time.time() - t0
    time.sleep(5)
    rep.check("K4 16 Stände × 45 Schuss abgegeben", True, f"{dt:.0f} s")
    check_sessions(rep, "K4", e, {l: s["last"] for l, s in zip(ALL, sh16)}, 40)
    res = api.get(f"/api/results?event_id={e}")
    rep.check("K4 Ergebnisliste: 16 × 40", len(res) == 16 and all(r["shot_count"] == 40 for r in res), len(res))
    # Anzeigen unter Last: Standanzeige mit allen 16 Staenden
    name = f"{PREFIX} 16 Stände"
    body = {"type": "stand", "name": name, "params": {"lane_nos": ALL, "grid_size": "auto", "reload_seconds": 8}}
    slot = next((s["id"] for s in api.get("/api/anzeige-config") if s["name"] == name), None)
    if slot:
        api.put(f"/api/anzeige-config/{slot}", body)
    else:
        slot = api.post("/api/anzeige-config", body)["id"]
    html = urllib.request.urlopen(f"{ANZEIGE}/anzeige/{slot}", timeout=10).read().decode()
    rep.check("K4 Standanzeige 16 Stände liefert Seite", "<html" in html.lower() and "nicht verfügbar" not in html,
              f"Anzeige {slot}, {sum(html.count(f'E2E-{fn}') for fn in ('Anna', 'Bernd', 'Ida'))} Namen gefunden")
    free_lanes(api, ALL)


if __name__ == "__main__":
    api = Api().admin()
    rep = Report("Parallelbetrieb (K1–K4)")
    free_lanes(api, ALL)
    sh = test_shooters(api, 20)
    only = set(sys.argv[2:])
    for f in (k1, k2, k3, k4):
        if only and f.__name__ not in only:
            continue
        print(f"== {f.__name__}")
        rep.step(f.__name__ + " (Ablauf)", lambda f=f: f(api, rep, sh))
        for l in ALL:
            try:
                sp_post(l, "/preisschiessen/freigeben")
            except Exception:
                pass
        free_lanes(api, ALL)
    rep.write(sys.argv[1] if len(sys.argv) > 1 else "report.md")
