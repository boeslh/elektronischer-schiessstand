"""
t_robust.py – Robustheit im laufenden Betrieb (Szenarien R1–R8, siehe
README.md). Startet Dienste neu und haelt die Datenbank kurz an – nur auf
einer Anlage ohne Live-Betrieb ausfuehren!

R1 Stand-PC-Neustart in der Wertung (Stand 8)
R2 Stand-PC hart beendet (SIGKILL) direkt nach schnellen Schuessen (Stand 9)
R3 Server-Neustart, waehrend drei Staende schiessen (10–12)
R4 Datenbank 20 s angehalten, waehrend drei Staende schiessen (13–15)
R5 Stand-PC-Neustart mitten in einer Preisschiessen-Scheibe (Stand 16)
R6 Stand-PC-Neustart im Mehrkampf: in laufender Praezisionsserie und
   zwischen den Teilen (Stand 17)
R7 Stand-PC-Neustart in der Stechen-Vorbereitung (Staende 18/19)
R8 Server weg, Stand-PC startet ohne Server neu, es wird weitergeschossen
   (Stand 4)
R9 Weckruf-Verbindung (Push): alle Staende verbunden, Belegen kommt sofort an;
   nach Server-Neustart und nach Datenbank-Neustart verbinden sich die
   Stand-PCs neu bzw. der Server hoert wieder zu
"""
import sys, time, subprocess, threading, json
from e2elib import *

TODAY = today()
LANES = [4] + list(range(8, 20))


def unit(lane):
    return "schiessstand-standpc" if lane == 1 else f"schiessstand-standpc-lane{lane:02d}"


def systemctl(*a):
    subprocess.run(["sudo", "-n", "systemctl", *a], check=True)


def restart_sp(lane, kill=False):
    if kill:
        systemctl("kill", "-s", "SIGKILL", unit(lane))
        time.sleep(1)
        systemctl("restart", unit(lane))  # nicht auf RestartSec warten
    else:
        systemctl("restart", unit(lane))
    return wait_lane(lane, lambda s: True, 30)


def wait_server(timeout=30):
    t0 = time.time()
    while time.time() - t0 < timeout:
        try:
            urllib.request.urlopen(SERVER + "/api/lanes", timeout=2).read()
            return True
        except Exception:
            time.sleep(0.5)
    return False


def einzel(api, tag, disc, lanes, shooters):
    e = comp(api, f"{PREFIX} {tag} {TODAY} {time.strftime('%H%M%S')}", "einzel", disc)
    einzel_belegen(api, e, disc, lanes, shooters)
    for l, s in zip(lanes, shooters):
        wait_shooter(l, s["name"], 20)
    return e


def lane_counts(lane):
    sid = lane_session(lane)
    return (sid,) + session_counts(sid) if sid else ("", 0, 0)


def r1(api, rep, sh):
    lg40 = discipline_id("LG-40")
    einzel(api, "R1 Neustart Wertung", lg40, [8], sh[:1])
    shoot(8, 3); mode(8, "wertung"); shoot(8, 15)
    time.sleep(2)
    st = restart_sp(8)
    st = wait_lane(8, lambda s: s.get("shooter") == sh[0]["name"], 20)
    rep.check("R1 nach Neustart: Schütze, Wertung, 15 Schuss am Stand-PC", st["mode"] == "wertung" and st["wertung_count"] == 15,
              {k: st.get(k) for k in ("shooter", "mode", "wertung_count")})
    shoot(8, 25)
    time.sleep(2)
    sid, n, dup = lane_counts(8)
    rep.check("R1 40 Wertungsschüsse in der DB, keine Doppel", n == 40 and dup == 0, f"{n}, doppelt {dup}")
    free_lanes(api, [8])


def r2(api, rep, sh):
    lg40 = discipline_id("LG-40")
    einzel(api, "R2 SIGKILL", lg40, [9], sh[1:2])
    mode(9, "wertung")
    shoot(9, 10, delay=0)
    time.sleep(0.5)  # verarbeitet (im Protokoll), DB-Eintrag kann noch ausstehen
    restart_sp(9, kill=True)
    st = wait_lane(9, lambda s: s.get("shooter") == sh[1]["name"], 30)
    t0 = time.time()
    while time.time() - t0 < 15 and lane_counts(9)[1] < 10:
        time.sleep(0.5)
    sid, n, dup = lane_counts(9)
    rep.check("R2 nach SIGKILL: alle 10 Schüsse gespeichert", n == 10 and dup == 0 and st["wertung_count"] == 10,
              f"DB {n}, Stand-PC {st['wertung_count']}, doppelt {dup}")
    shoot(9, 30)
    time.sleep(2)
    sid, n, dup = lane_counts(9)
    rep.check("R2 danach weitergeschossen: 40, keine Doppel", n == 40 and dup == 0, f"{n}, doppelt {dup}")
    free_lanes(api, [9])


def r3(api, rep, sh):
    lg40 = discipline_id("LG-40")
    lanes = [10, 11, 12]
    einzel(api, "R3 Server-Neustart", lg40, lanes, sh[2:5])
    for l in lanes:
        mode(l, "wertung")
    th = threading.Thread(target=lambda: parallel([lambda l=l: shoot(l, 40, delay=0.3) for l in lanes]))
    th.start()
    time.sleep(3)
    systemctl("restart", "schiessstand-server")
    up = wait_server()
    th.join()
    rep.check("R3 Server nach Neustart erreichbar", up)
    time.sleep(4)
    for l in lanes:
        sid, n, dup = lane_counts(l)
        rep.check(f"R3 Stand {l}: 40 Schuss trotz Server-Neustart", n == 40 and dup == 0, f"{n}, doppelt {dup}")
    api.admin()  # Sitzung nach Neustart ggf. neu
    free_lanes(api, lanes)


def r4(api, rep, sh):
    lg40 = discipline_id("LG-40")
    lanes = [13, 14, 15]
    einzel(api, "R4 DB-Ausfall", lg40, lanes, sh[5:8])
    for l in lanes:
        mode(l, "wertung")
        shoot(l, 5)
    time.sleep(2)
    systemctl("stop", "postgresql@15-main")
    try:
        t0 = time.time()
        parallel([lambda l=l: shoot(l, 15, delay=0.3) for l in lanes])
        st = {l: sp_get(l)["wertung_count"] for l in lanes}
        rep.check("R4 Stand-PCs zählen während des DB-Ausfalls weiter (20)", all(v == 20 for v in st.values()), st)
        time.sleep(max(0, 20 - (time.time() - t0)))
    finally:
        systemctl("start", "postgresql@15-main")
    time.sleep(3)
    parallel([lambda l=l: shoot(l, 20, delay=0.2) for l in lanes])
    # Warteschlange wird nachgeschrieben
    t0 = time.time()
    res = {}
    while time.time() - t0 < 60:
        res = {l: lane_counts(l)[1:] for l in lanes}
        if all(v[0] == 40 for v in res.values()):
            break
        time.sleep(2)
    for l in lanes:
        n, dup = res[l]
        rep.check(f"R4 Stand {l}: alle 40 Schuss nach DB-Ausfall nachgeschrieben", n == 40 and dup == 0, f"{n}, doppelt {dup}, {time.time() - t0:.0f} s")
    rep.check("R4 Server nach DB-Ausfall wieder bedienbar", rep.step("R4 Server-API", lambda: api.admin().get("/api/lanes")) is not None)
    html = rep.step("R4 Preisanzeige", lambda: urllib.request.urlopen(f"{ANZEIGE}/anzeige/1", timeout=10).read())
    rep.check("R4 Preisanzeige nach DB-Ausfall wieder da", html is not None)
    free_lanes(api, lanes)


def r5(api, rep, sh):
    from t_parallel import ps_anlegen
    from t_preis import choose_and_shoot
    psid, sc, w, tids = ps_anlegen(api, f"{PREFIX} R5 PS-Neustart {TODAY} {time.strftime('%H%M')}", sh[8:9])
    lane = 16
    api.post(f"/api/preisschiessen/{psid}/teilnehmer/{tids[0]}/stand", {"lane_no": lane})
    t0 = time.time()
    while time.time() - t0 < 20 and not (sp_get(lane, "/preisschiessen") or {}).get("pending"):
        time.sleep(0.7)
    sp_post(lane, "/preisschiessen/scheibe", {"scheibe_id": sc[0]})
    wait_shooter(lane, sh[8]["name"], 15)
    time.sleep(3.5)
    shoot(lane, 1); mode(lane, "wertung"); shoot(lane, 10)
    time.sleep(2)
    restart_sp(lane)
    st = wait_lane(lane, lambda s: s.get("shooter") == sh[8]["name"], 20)
    rep.check("R5 nach Neustart: PS-Scheibe läuft weiter (10 Wertungsschüsse)", st["wertung_count"] == 10 and st["mode"] == "wertung",
              {k: st.get(k) for k in ("mode", "wertung_count", "discipline_name")})
    shoot(lane, 10)
    t0 = time.time()
    while time.time() - t0 < 15 and not (sp_get(lane, "/preisschiessen") or {}).get("pending"):
        time.sleep(0.7)
    info = sp_get(lane, "/preisschiessen") or {}
    rep.check("R5 Scheibe nach 20 Schuss fertig, wieder Auswahl", info.get("pending"), {k: info.get(k) for k in ("pending", "current_shot_count")})
    n = q(f"""SELECT v.shot_count FROM ps_kauf_scheiben ks JOIN v_session_results v ON v.session_id = ks.session_id
              WHERE ks.preisschiessen_id='{psid}' AND ks.scheibe_id='{sc[0]}'""")
    rep.check("R5 Scheibe hat 20 Schuss", n == "20", n)
    sp_post(lane, "/preisschiessen/freigeben")


def r6(api, rep, sh):
    lane = 17
    mk = q(f"SELECT id FROM disciplines WHERE name = '{PREFIX} LP-Mehrkampf'")
    if not mk:
        rep.check("R6 Disziplin E2E LP-Mehrkampf (aus M2) vorhanden", False)
        return
    e = comp(api, f"{PREFIX} R6 Mehrkampf-Neustart {TODAY} {time.strftime('%H%M')}", "einzel", mk, time_mode="hard")
    einzel_belegen(api, e, mk, [lane], sh[12:13])
    wait_lane(lane, lambda x: (x.get("discipline") or {}).get("part_count") == 2, 20)
    sp_post(lane, "/series/start"); shoot(lane, 5)          # Probe
    time.sleep(1)
    sp_post(lane, "/series/start"); shoot(lane, 3)          # Wertungsserie 1, 3 von 5
    time.sleep(1)
    before = sp_get(lane)["timer"].get("series") or {}
    restart_sp(lane)
    st = wait_lane(lane, lambda x: (x.get("discipline") or {}).get("part_count") == 2 and x.get("shooter"), 20)
    ser = st["timer"].get("series") or {}
    keys = ("no", "start_ms", "shots", "len", "done")
    rep.check("R6 nach Neustart: Präzisionsserie läuft weiter (Serie 1, 3 von 5)",
              ser.get("start_ms") and ser.get("start_ms") == before.get("start_ms") and ser.get("shots") == 3 and not ser.get("done")
              and st["wertung_count"] == 3,
              {"vorher": {k: before.get(k) for k in keys}, "nachher": {k: ser.get(k) for k in keys}, "wertung": st["wertung_count"]})
    shoot(lane, 2)
    for _ in range(3):
        sp_post(lane, "/series/start"); shoot(lane, 5)
    st = wait_lane(lane, lambda x: x["discipline"]["part_no"] == 2, 10)
    restart_sp(lane)
    st = wait_lane(lane, lambda x: (x.get("discipline") or {}).get("part_count") == 2 and x.get("shooter"), 20)
    rep.check("R6 nach Neustart zwischen den Teilen: Teil 2 Schnellfeuer, Scheibe 8", st["discipline"]["part_no"] == 2 and st["discipline"]["target_no"] == 8,
              st["discipline"])
    # eine Schnellfeuer-Probeserie nach dem Neustart: alle 5 Fenster treffen
    sp_post(lane, "/series/start")
    t0 = time.time()
    for j in range(5):
        time.sleep(max(0, 7.5 + j * 10 - (time.time() - t0)))
        shoot(lane, 1, delay=0)
    time.sleep(max(0, 51 - (time.time() - t0)))
    sid = lane_session(lane)
    p2 = q(f"SELECT COUNT(*) FROM shots WHERE session_id='{sid}' AND part_no=2 AND status='valid' AND x_mm IS NOT NULL")
    rep.check("R6 Schnellfeuer-Serie nach Neustart: 5 gültige Treffer", p2 == "5", p2)
    n1 = q(f"SELECT COUNT(*) FROM shots WHERE session_id='{sid}' AND part_no=1 AND kind='match' AND status='valid'")
    rep.check("R6 Teil 1: 20 Wertungsschüsse trotz zweier Neustarts", n1 == "20", n1)
    free_lanes(api, [lane])


def r7(api, rep, sh):
    lg40 = discipline_id("LG-40")
    club = test_club(api)
    eid = comp(api, f"{PREFIX} R7 Stechen-Neustart {TODAY} {time.strftime('%H%M')}", "runde", lg40, runde_modus="paarung")
    th = api.post("/api/teams", {"name": f"{PREFIX} R7 Heim", "club_id": club, "active": True})["id"]
    tg = api.post("/api/teams", {"name": f"{PREFIX} R7 Gast", "club_id": club, "active": True})["id"]
    api.post(f"/api/competitions/{eid}/participants", {"team_id": th, "sort_order": 0})
    api.post(f"/api/competitions/{eid}/participants", {"team_id": tg, "sort_order": 1})
    ids = [api.post(f"/api/competitions/{eid}/starters", {"shooter_id": s["id"], "discipline_id": lg40, "team_id": t})["id"]
           for s, t in zip(sh[9:11], [th, tg])]
    for sid in ids:
        api.put(f"/api/competitions/{eid}/starters/{sid}/pair", {"pair_no": 1})
        api.post(f"/api/competitions/{eid}/starters/{sid}/manual-result", {"granularity": "series",
                 "shots": [{"ring": 95, "count": 10, "series_no": i + 1} for i in range(4)]})
    api.post("/api/lanes/stechen", {"event_id": eid, "pair_no": 1, "heim_lane": 18, "gast_lane": 19})
    st0 = wait_lane(18, lambda s: s.get("stechen_no") == 1, 20)
    prep0 = st0["timer"].get("prep_deadline_ms", 0)
    restart_sp(18)
    st = wait_lane(18, lambda s: s.get("stechen_no") == 1, 20)
    prep = st["timer"].get("prep_deadline_ms", 0)
    rep.check("R7 nach Neustart: Stechen und Vorbereitungszeit erhalten", prep and abs(prep - prep0) < 2000,
              f"vorher {prep0}, nachher {prep}")
    wait_lane(18, lambda s: s["now_ms"] > s["timer"].get("prep_deadline_ms", 0) + 500, timeout=140, step=2)
    shoot(18, 1, 0, 0)
    shoot(19, 1, 0, 60)   # daneben (Ring 0) - Streuung der Testschuesse darf keinen Gleichstand erzeugen
    time.sleep(4)
    pa = api.get(f"/api/auswertung/rundenwettkampf/paarung?event_id={eid}")
    p = next((p for p in pa.get("pairs") or [] if p.get("no") == 1), {})
    rep.check("R7 Stechen nach Neustart entschieden", p.get("by_stechen") and p.get("winner") in (0, 1),
              {k: v for k, v in p.items() if k not in ("heim", "gast")})
    free_lanes(api, [18, 19])


CFG4 = "/home/myshoot/standpc/config-lane04.json"


def r8(api, rep, sh):
    lg40 = discipline_id("LG-40")
    lane = 4
    einzel(api, "R8 ohne Server", lg40, [lane], sh[11:12])
    mode(lane, "wertung"); shoot(lane, 10)
    time.sleep(2)
    # Testschuesse ohne Server: Entwicklermodus kurz in der Stand-Konfiguration
    orig = open(CFG4).read()
    cfg = json.loads(orig)
    cfg["dev_mode"] = True
    open(CFG4, "w").write(json.dumps(cfg, indent=2, ensure_ascii=False))
    systemctl("stop", "schiessstand-server")
    try:
        restart_sp(lane)
        st = wait_lane(lane, lambda s: True, 20)
        rep.check("R8 Stand-PC startet ohne Server mit der laufenden Sitzung", st.get("shooter") == sh[11]["name"] and st["wertung_count"] == 10,
                  {k: st.get(k) for k in ("shooter", "mode", "wertung_count")})
        shoot(lane, 10)
    finally:
        systemctl("start", "schiessstand-server")
        open(CFG4, "w").write(orig)
    wait_server()
    api.admin()
    time.sleep(4)
    st = sp_get(lane)
    rep.check("R8 nach Server-Rückkehr: gleiche Sitzung, 20 Schuss", st.get("shooter") == sh[11]["name"] and st["wertung_count"] == 20,
              {k: st.get(k) for k in ("shooter", "wertung_count")})
    shoot(lane, 20)
    time.sleep(3)
    sid, n, dup = lane_counts(lane)
    rep.check("R8 40 Schuss nach Server-Rückkehr, keine Doppel", n == 40 and dup == 0, f"{n}, doppelt {dup}")
    free_lanes(api, [lane])
    restart_sp(lane)  # ohne lokalen Entwicklermodus


def assign_latency(api, e, lg40, lane, s):
    api.post(f"/api/competitions/{e}/starters", {"shooter_id": s["id"], "discipline_id": lg40})
    t0 = time.time()
    api.post(f"/api/lanes/{lane}/assign", {"shooter_id": s["id"], "discipline_id": lg40, "event_id": e})
    wait_lane(lane, lambda x: x.get("shooter") == s["name"], 10, 0.01)
    ms = round((time.time() - t0) * 1000)
    finish_lane(api, lane)
    wait_free(lane, 10)
    return ms


def r9(api, rep, sh):
    lg40 = discipline_id("LG-40")
    st = {l: sp_get(l).get("push") for l in range(4, 20)}
    rep.check("R9 alle Stände 4–19 mit stehender Verbindung", all(st.values()), [l for l, v in st.items() if not v])
    e = comp(api, f"{PREFIX} R9 Push {TODAY} {time.strftime('%H%M%S')}", "einzel", lg40)
    ms = assign_latency(api, e, lg40, 4, sh[13])
    rep.check("R9 Belegen kommt per Push sofort an (< 500 ms)", ms < 500, f"{ms} ms")
    systemctl("restart", "schiessstand-server")
    wait_server()
    api.admin()
    t0 = time.time()
    wait_lane(4, lambda x: x.get("push"), 40, 0.5)
    rep.check("R9 nach Server-Neustart wieder verbunden", True, f"{time.time() - t0:.0f} s")
    ms = assign_latency(api, e, lg40, 4, sh[14])
    rep.check("R9 danach wieder sofort (< 500 ms)", ms < 500, f"{ms} ms")
    systemctl("restart", "postgresql@15-main")
    time.sleep(6)  # Server hoert nach 3 s wieder zu
    api.admin()
    ms = assign_latency(api, e, lg40, 4, sh[15])
    rep.check("R9 nach Datenbank-Neustart wieder sofort (< 500 ms)", ms < 500, f"{ms} ms")


if __name__ == "__main__":
    api = Api().admin()
    rep = Report("Robustheit (R1–R9)")
    free_lanes(api, LANES)
    sh = test_shooters(api, 20)
    only = set(sys.argv[2:])
    for f in (r1, r2, r3, r4, r5, r6, r7, r8, r9):
        if only and f.__name__ not in only:
            continue
        print(f"== {f.__name__}")
        rep.step(f.__name__ + " (Ablauf)", lambda f=f: f(api, rep, sh))
        try:
            api.admin()
            free_lanes(api, LANES)
        except Exception as e:
            print("Aufräumen:", e)
    rep.write(sys.argv[1] if len(sys.argv) > 1 else "report.md")
