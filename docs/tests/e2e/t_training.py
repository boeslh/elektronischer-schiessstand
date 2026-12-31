"""
t_training.py – Trainingswettkampf mit virtuellen Gegnern (server/training.go).

T1 Einzel: Gegner Olympia/sehr schnell, Neuling/zu langsam und ein
   vorhandenes E2E-Ergebnis als Wiedergabe; Start mit dem Wertungsbeginn des
   echten Schützen, Ergebnisbereich, Zeitplan, Wiedergabe identisch,
   Rangliste/Live-Daten, Anzeige am Stand (training.json), PDF, Ausblenden
   in Stammdaten/Selbstbedienung, Zurücksetzen.
T2 Runde (Paarung): virtuelle Mannschaft so groß wie die Heim-Mannschaft,
   Paarungen gleich nummeriert, Mannschaftswerte in den Live-Daten.
T3 Regeln/Löschen: kein Training bei Gruppenwettkampf, Anwender darf keine
   Gegner anlegen, Löschen entfernt virtuelle Schützen, Mannschaft, Sessions.

Wertungszeit der Gegner 60 s, damit der Test schnell bleibt.
"""
import sys, time
from e2elib import *

LANES = [16, 17, 18]
TODAY = today()


def gegner(api, eid):
    return api.get(f"/api/competitions/{eid}/training")["gegner"]


def warte_gegner(api, eid, pred, timeout=90):
    t0 = time.time()
    while time.time() - t0 < timeout:
        g = gegner(api, eid)
        if pred(g):
            return g
        time.sleep(1)
    return gegner(api, eid)


def t1(api, rep, sh):
    disc = discipline_id("LG-40")
    eid = comp(api, f"{PREFIX} Training Einzel {TODAY}", "einzel", disc, training=True, training_zeit_s=60)
    rep.check("T1 Trainingswettkampf angelegt", api.get(f"/api/competitions/{eid}")["training"] is True)
    api.post(f"/api/competitions/{eid}/training/gegner", {"art": "stufe", "stufe": "olympia", "tempo": "sehr_schnell"})
    api.post(f"/api/competitions/{eid}/training/gegner", {"art": "stufe", "stufe": "neuling", "tempo": "zu_langsam"})
    quellen = api.get(f"/api/competitions/{eid}/training/quellen?q=E2E")
    rep.check("T1 vorhandene E2E-Ergebnisse als Gegner wählbar", len(quellen) > 0, len(quellen))
    quelle = quellen[0]["session_id"] if quellen else ""
    if quelle:
        api.post(f"/api/competitions/{eid}/training/gegner", {"art": "ergebnis", "quelle_session_id": quelle})
    g = gegner(api, eid)
    rep.check("T1 drei Gegner, alle warten", len(g) == 3 and all(x["status"] == "wartet" for x in g), [(x["name"], x["status"]) for x in g])
    namen = [x["name"] for x in g]
    # ungültige Eingaben
    try:
        api.post(f"/api/competitions/{eid}/training/gegner", {"art": "stufe", "stufe": "weltraum", "tempo": "mittel"})
        rep.check("T1 unbekannte Stufe abgelehnt", False)
    except ApiError as e:
        rep.check("T1 unbekannte Stufe abgelehnt", e.code == 400, e.code)
    # virtuelle Schützen nicht in Stammdaten / Suche
    vn, nn = namen[0].rsplit(" ", 1)
    such = api.get("/api/shooters?q=" + urllib.request.quote(nn)) or []
    rep.check("T1 virtueller Schütze nicht in der Schützensuche", not any(s.get("last_name") == nn and s.get("first_name") == vn for s in such),
              [(s.get("first_name"), s.get("last_name")) for s in such][:5])
    voll = api.get("/api/shooters/list?q=" + urllib.request.quote(namen[1].split()[-1]))
    lst = voll.get("shooters") if isinstance(voll, dict) else voll
    rep.check("T1 virtueller Schütze nicht in den Stammdaten", not any(s.get("last_name") == namen[1].split()[-1] for s in (lst or [])))
    st = api.get(f"/api/competitions/{eid}/starters")
    rep.check("T1 Starterliste kennzeichnet virtuelle Gegner", sum(1 for s in st if s.get("virtual")) == 3, len(st))

    # echter Schütze
    real = sh[0]
    api.post(f"/api/competitions/{eid}/starters", {"shooter_id": real["id"], "discipline_id": disc})
    api.post(f"/api/lanes/17/assign", {"shooter_id": real["id"], "discipline_id": disc, "event_id": eid})
    wait_shooter(17, real["name"], 20)
    time.sleep(2)
    rep.check("T1 Gegner warten während der Probe", all(x["status"] == "wartet" for x in gegner(api, eid)))
    lt = api.get("/api/lanes/17/training")
    rep.check("T1 Stand 17 meldet den Trainingswettkampf", (lt or {}).get("event_id") == eid, lt)
    shoot(17, 3)
    mode(17, "wertung")
    t_wertung = time.time()
    g = warte_gegner(api, eid, lambda g: all(x["status"] != "wartet" for x in g), 10)
    rep.check("T1 Gegner starten mit dem Wertungsbeginn", all(x["status"] != "wartet" for x in g), [(x["name"], x["status"]) for x in g])
    shoot(17, 40, delay=0.2)
    time.sleep(4)
    # Anzeige am Stand: Stand-PC holt die Live-Daten beim Server
    try:
        d = sp_get(17, "/training.json")
        hier = [t for t in d["teilnehmer"] if t.get("hier")]
        rep.check("T1 Anzeige am Stand: Live-Daten mit 4 Teilnehmern, eigener markiert",
                  len(d["teilnehmer"]) == 4 and len(hier) == 1 and hier[0]["schuesse"] == 40 and d.get("scheibe"),
                  [(t["name"], t["schuesse"], t.get("hier")) for t in d["teilnehmer"]])
    except Exception as e:
        rep.check("T1 Anzeige am Stand: Live-Daten", False, e)
    # Zwischenstand: der schnelle Gegner ist nach ~30 s fertig, der Bummler nicht
    g = warte_gegner(api, eid, lambda g: any(x["name"] == namen[0] and x["status"] == "fertig" for x in g), 45)
    oly = next(x for x in g if x["name"] == namen[0])
    neu = next(x for x in g if x["name"] == namen[1])
    rep.check("T1 Olympia (sehr schnell) nach ~30 s fertig, Neuling (zu langsam) noch dabei",
              oly["status"] == "fertig" and neu["status"] == "laeuft" and 0 < neu["schuesse"] < 40,
              f"Olympia {oly['status']} {oly['schuesse']}, Neuling {neu['status']} {neu['schuesse']} nach {time.time()-t_wertung:.0f} s")
    g = warte_gegner(api, eid, lambda g: all(x["status"] == "fertig" for x in g), 120)
    rep.check("T1 alle Gegner fertig", all(x["status"] == "fertig" for x in g), [(x["name"], x["status"], x["schuesse"]) for x in g])
    oly = next(x for x in g if x["name"] == namen[0])
    neu = next(x for x in g if x["name"] == namen[1])
    live = api.get(f"/api/trainings/{eid}/live")
    zt = {t["name"]: t for t in live["teilnehmer"]}
    zo, zn = zt[namen[0]], zt[namen[1]]
    rep.check("T1 Olympia: Zehntel im Bereich 4×(104,0 ± 2) ± Würfelung", 404 <= zo["zehntel"] <= 428, zo["zehntel"])
    rep.check("T1 Neuling: Zehntel im Bereich 4×(60,0 ± 15) ± Würfelung", 176 <= zn["zehntel"] <= 304, zn["zehntel"])
    rep.check("T1 Ganzring rund 5 Ringe je 10 Schuss unter Zehntel", 12 <= zo["zehntel"] - zo["ringe"] <= 28 and 12 <= zn["zehntel"] - zn["ringe"] <= 28,
              (zo["zehntel"], zo["ringe"], zn["zehntel"], zn["ringe"]))
    # Zeitplan
    def zeiten(sid):
        r = q(f"""SELECT string_agg(round(EXTRACT(EPOCH FROM s.fired_at - se.match_started_at)::numeric, 1)::text, ' ' ORDER BY s.shot_no)
                 FROM shots s JOIN sessions se ON se.id = s.session_id WHERE s.session_id = '{sid}' AND s.kind = 'match'""")
        return [float(v) for v in r.split()]
    zo, zn = zeiten(oly["session_id"]), zeiten(neu["session_id"])
    rep.check("T1 sehr schnell: letzter Schuss bei 50 % der Zeit (30 s)", len(zo) == 40 and abs(zo[-1] - 30) < 0.6, zo[-1] if zo else None)
    rep.check("T1 zu langsam: Schuss 20 bei 70 % (42 s), letzter bei 99 % (59,4 s)",
              len(zn) == 40 and abs(zn[19] - 42) < 0.6 and abs(zn[-1] - 59.4) < 0.6, (zn[19], zn[-1]) if len(zn) == 40 else len(zn))
    src = q(f"SELECT count(*) FROM shots WHERE entry_source='virtuell' AND session_id='{oly['session_id']}'")
    rep.check("T1 Schüsse als 'virtuell' auf der virtuellen Bahn", src == "40" and
              q(f"SELECT l.virtual FROM sessions se JOIN lanes l ON l.id=se.lane_id WHERE se.id='{oly['session_id']}'") == "t", src)
    if quelle:
        wg = next(x for x in g if x["name"] == namen[2])
        a = q(f"SELECT string_agg(COALESCE(corrected_decimal_value, decimal_value)::text, ',' ORDER BY fired_at, shot_no) FROM v_scoring_shots WHERE effective_session_id='{quelle}'")
        b = q(f"SELECT string_agg(decimal_value::text, ',' ORDER BY shot_no) FROM shots WHERE session_id='{wg['session_id']}'")
        rep.check("T1 Wiedergabe: Werte identisch mit dem Original", a == b and a, f"{a[:40]} …")
        da = q(f"""SELECT round(EXTRACT(EPOCH FROM max(fired_at)-min(fired_at))::numeric,1) FROM shots WHERE session_id='{quelle}' AND kind='match'""")
        db = q(f"""SELECT round(EXTRACT(EPOCH FROM max(fired_at)-min(fired_at))::numeric,1) FROM shots WHERE session_id='{wg['session_id']}'""")
        rep.check("T1 Wiedergabe: zeitlicher Ablauf wie geschossen", abs(float(da) - float(db)) < 1.5, (da, db))
    live = api.get(f"/api/trainings/{eid}/live")
    pl = sorted(live["teilnehmer"], key=lambda t: t.get("platz") or 99)
    w = (lambda t: t["zehntel"]) if live["zehntel"] else (lambda t: t["ringe"])
    rep.check("T1 Rangliste nach Ergebnis (Wertungsart der Disziplin)", all(w(pl[i]) >= w(pl[i + 1]) for i in range(len(pl) - 1)),
              [(t["name"], w(t), t["platz"]) for t in pl])
    rep.check("T1 Live: Treffer der Gegner mit Lage", all(len(t["treffer"]) == 40 for t in live["teilnehmer"] if t["virtuell"] and t["name"] != namen[2]))
    pdf = api.get(f"/api/sessions/{oly['session_id']}/pdf", raw=True)
    rep.check("T1 PDF des virtuellen Gegners", pdf[:4] == b"%PDF" and namen[0].split()[0] in pdf_text(pdf))
    res = api.get(f"/api/results?event_id={eid}")
    rep.check("T1 Ergebnisliste des Wettkampfs enthält die Gegner", len(res) >= 4, len(res))
    # Selbstbedienung: virtuelle Starter nicht wählbar
    api.post(f"/api/competitions/{eid}/selbstbedienung", {"lane_no": 18})
    time.sleep(4)
    lst = sp_get(18, "/wettkampf-sb/starter")
    lst = lst if isinstance(lst, list) else (lst.get("starters") or [])
    rep.check("T1 Selbstbedienung zeigt keine virtuellen Gegner", not any(x.get("name") in namen for x in lst), [x.get("name") for x in lst])
    api.delete(f"/api/competitions/{eid}/selbstbedienung/18")
    # Ändern gesperrt, Zurücksetzen
    try:
        api.put(f"/api/competitions/{eid}/training/gegner/{oly['id']}", {"name": "X", "art": "stufe", "stufe": "gut", "tempo": "mittel"})
        rep.check("T1 Ändern nach dem Start gesperrt", False)
    except ApiError as e:
        rep.check("T1 Ändern nach dem Start gesperrt (409)", e.code == 409, e.code)
    api.post(f"/api/competitions/{eid}/training/reset")
    g = gegner(api, eid)
    rep.check("T1 Zurücksetzen: Sessions weg, Gegner warten wieder",
              all(x["status"] == "wartet" for x in g) and q(f"SELECT count(*) FROM sessions WHERE id='{oly['session_id']}'") == "0")
    free_lanes(api, [17])
    return eid


def t2(api, rep, sh):
    disc = discipline_id("LG-40")
    club = test_club(api)
    eid = comp(api, f"{PREFIX} Training Runde {TODAY}", "runde", disc, runde_modus="paarung", training=True, training_zeit_s=40)
    th = api.post("/api/teams", {"name": f"{PREFIX} Training Heim", "club_id": club, "active": True})["id"]
    api.post(f"/api/competitions/{eid}/participants", {"team_id": th, "sort_order": 0})
    heim = sh[1:4]
    for i, s in enumerate(heim, 1):
        sid = api.post(f"/api/competitions/{eid}/starters", {"shooter_id": s["id"], "discipline_id": disc, "team_id": th})["id"]
        api.put(f"/api/competitions/{eid}/starters/{sid}/pair", {"pair_no": i})
    api.post(f"/api/competitions/{eid}/training/mannschaft", {"stufe": "gut", "tempo": "sehr_schnell"})
    g = gegner(api, eid)
    rep.check("T2 virtuelle Mannschaft mit 3 Gegnern (wie Heim)", len(g) == 3, len(g))
    rep.check("T2 Paarungen 1–3 wie die Heim-Mannschaft", sorted(x.get("pair_no") or 0 for x in g) == [1, 2, 3], [x.get("pair_no") for x in g])
    parts = api.get(f"/api/competitions/{eid}/participants")
    rep.check("T2 Gast = virtuelle Mannschaft", len(parts) == 2 and parts[1].get("virtual") and not parts[0].get("virtual"),
              [(p["label"], p.get("virtual")) for p in parts])
    # Heim um einen Starter verkleinern -> Abgleich entfernt einen Gegner
    st = [s for s in api.get(f"/api/competitions/{eid}/starters") if not s.get("virtual")]
    api.delete(f"/api/competitions/{eid}/starters/{st[-1]['id']}")
    api.post(f"/api/competitions/{eid}/training/mannschaft", {"stufe": "gut", "tempo": "sehr_schnell"})
    g = gegner(api, eid)
    rep.check("T2 Abgleich: 2 Gegner nach Entfernen eines Heim-Starters", len(g) == 2, len(g))
    try:
        api.post(f"/api/competitions/{eid}/training/gegner", {"art": "stufe", "stufe": "gut", "tempo": "mittel"})
        rep.check("T2 einzelner Gegner beim Rundenwettkampf abgelehnt", False)
    except ApiError as e:
        rep.check("T2 einzelner Gegner beim Rundenwettkampf abgelehnt", e.code == 400, e.code)
    for lane, s in zip([16, 17], heim[:2]):
        api.post(f"/api/lanes/{lane}/assign", {"shooter_id": s["id"], "discipline_id": disc, "event_id": eid})
    for lane, s in zip([16, 17], heim[:2]):
        wait_shooter(lane, s["name"], 20)
        mode(lane, "wertung")
    parallel([lambda l=l: shoot(l, 40, delay=0.1) for l in [16, 17]])
    g = warte_gegner(api, eid, lambda g: all(x["status"] == "fertig" for x in g), 60)
    rep.check("T2 Gegner fertig", all(x["status"] == "fertig" for x in g), [(x["name"], x["status"]) for x in g])
    time.sleep(2)
    live = api.get(f"/api/trainings/{eid}/live")
    m = live.get("mannschaften") or []
    rep.check("T2 Live: Heim und virtuelle Mannschaft mit Wert und Punkten",
              len(m) == 2 and m[1]["virtuell"] and m[0]["wert"] > 0 and m[1]["wert"] > 0 and m[0].get("punkte", 0) + m[1].get("punkte", 0) <= 2,
              [(x["name"], x["wert"], x.get("punkte", 0)) for x in m])
    aw = api.get(f"/api/auswertung/rundenwettkampf?event_id={eid}")
    rep.check("T2 Rundenwettkampf-Auswertung rechnet die virtuelle Mannschaft mit", "Virtuelle Mannschaft" in json.dumps(aw, ensure_ascii=False))
    free_lanes(api, [16, 17])
    return eid


def t3(api, rep, sh):
    disc = discipline_id("LG-40")
    try:
        comp(api, f"{PREFIX} Training Gruppe {TODAY}", "gruppe", disc, training=True)
        rep.check("T3 Training als Gruppenwettkampf abgelehnt", False)
    except ApiError as e:
        rep.check("T3 Training als Gruppenwettkampf abgelehnt", e.code == 400, e.code)
    eid = comp(api, f"{PREFIX} Training Löschen {TODAY}", "einzel", disc, training=True)
    gid = api.post(f"/api/competitions/{eid}/training/gegner", {"art": "stufe", "stufe": "gut", "tempo": "mittel"})["id"]
    # Gegner anlegen nur mit Kachel "Wettkämpfe" (wie Wettkämpfe selbst)
    anw = Api()
    darf = q("SELECT count(*) FROM ui_role_tiles WHERE role_key='anwender' AND tile_key='wettkampf'") == "1"
    try:
        anw.post(f"/api/competitions/{eid}/training/gegner", {"art": "stufe", "stufe": "gut", "tempo": "mittel"})
        rep.check("T3 Anwender: Gegner anlegen nur mit Kachel Wettkämpfe", darf, "erlaubt, Kachel " + ("vorhanden" if darf else "fehlt"))
    except ApiError as e:
        rep.check("T3 Anwender: Gegner anlegen nur mit Kachel Wettkämpfe", not darf and e.code == 403, e.code)
    try:
        api.put(f"/api/competitions/{eid}", {"name": "x", "type": "einzel", "status": "planned", "active": True, "training": False})
        rep.check("T3 Training abschalten mit Gegnern abgelehnt", False)
    except ApiError as e:
        rep.check("T3 Training abschalten mit Gegnern abgelehnt (409)", e.code == 409, e.code)
    shooter = q(f"SELECT shooter_id FROM training_gegner WHERE id='{gid}'")
    n_vorher = len(gegner(api, eid))
    # mit echtem Starter scheitert das Löschen - die Gegner bleiben erhalten
    stid = api.post(f"/api/competitions/{eid}/starters", {"shooter_id": sh[0]["id"], "discipline_id": disc})["id"]
    try:
        api.delete(f"/api/competitions/{eid}")
        rep.check("T3 Löschen mit echtem Starter abgelehnt", False)
    except ApiError as e:
        rep.check("T3 Löschen mit echtem Starter abgelehnt, Gegner bleiben erhalten",
                  e.code == 409 and len(gegner(api, eid)) == n_vorher and q(f"SELECT count(*) FROM shooters WHERE id='{shooter}'") == "1", e.code)
    api.delete(f"/api/competitions/{eid}/starters/{stid}")
    api.delete(f"/api/competitions/{eid}")
    rep.check("T3 Löschen entfernt Gegner und virtuellen Schützen",
              q(f"SELECT count(*) FROM shooters WHERE id='{shooter}'") == "0" and q(f"SELECT count(*) FROM events WHERE id='{eid}'") == "0")


if __name__ == "__main__":
    api = Api().admin()
    rep = Report("Trainingswettkampf (T1–T3)")
    free_lanes(api, LANES)
    sh = test_shooters(api, 4)
    only = set(sys.argv[2:])
    for f in (t1, t2, t3):
        if only and f.__name__ not in only:
            continue
        print(f"== {f.__name__}")
        rep.step(f.__name__ + " (Ablauf)", lambda f=f: f(api, rep, sh))
        free_lanes(api, LANES)
    rep.write(sys.argv[1] if len(sys.argv) > 1 else "report.md")
