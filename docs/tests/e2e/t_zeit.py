"""
t_zeit.py – Schiesszeit und Umschalten Probe/Wertung (Szenarien Z1–Z4).

Stellt LG-20 und LP-20 VORUEBERGEHEND um (danach zurueck):
  LG-20: Gesamtzeit 30 s          LP-20: getrennt Probe 30 s / Wertung 30 s

Z1 Stand 4: LG-20, Wettkampf hard/individuell: Schuesse in der Zeit gueltig,
   nach Ablauf "Schießzeit abgelaufen" (verworfen).
Z2 Stand 5: LP-20, hard/zentral: vor "Zeit starten" verworfen, dann Probe
   gueltig, nach Probezeit verworfen, nach Wertungsfreigabe gueltig, nach
   Wertungszeit verworfen.
Z3 Stand 6: LP-20, hard/automatisch: nach Ablauf der Probezeit schaltet der
   Stand selbst in die Wertung.
Z4 Stand 7: LG-20, soft: nach Ablauf wird weiter gewertet (nur Anzeige).
"""
import sys, time, datetime
from e2elib import *

TODAY = datetime.date.today().isoformat()


def counts(sid):
    r = q(f"SELECT COALESCE(string_agg(kind||':'||status||':'||n, ' '),'') FROM (SELECT kind, status, COUNT(*) n FROM shots "
          f"WHERE session_id='{sid}' GROUP BY 1,2 ORDER BY 1,2) t")
    return dict((k + ":" + s, int(n)) for k, s, n in (x.split(":") for x in r.split()) ) if r else {}


def wait_ms(lane, key, extra=600, timeout=90):
    return wait_lane(lane, lambda s: s["timer"].get(key, 0) > 0 and s["now_ms"] > s["timer"][key] + extra, timeout, 1)


def event(api, name, disc, tm, sw):
    return api.post("/api/competitions", {"name": name, "type": "einzel", "starts_on": TODAY, "discipline_id": disc,
                                          "status": "running", "active": True, "time_mode": tm, "switch_mode": sw})["id"]


def assign(api, lane, shooter, disc, eid):
    api.post(f"/api/lanes/{lane}/assign", {"shooter_id": shooter["id"], "discipline_id": disc, "event_id": eid})
    return wait_shooter(lane, shooter["name"])


def z1(api, rep, sh, lg20):
    eid = event(api, f"{PREFIX} Zeit hard gesamt {TODAY}", lg20, "hard", "individuell")
    st = assign(api, 4, sh[0], lg20, eid)
    rep.check("Z1 Timer hard, Gesamtzeit 30 s", st["timer"]["mode"] == "hard" and st["timer"].get("total_s") == 30, st["timer"])
    shoot(4, 2); mode(4, "wertung"); shoot(4, 3)
    wait_ms(4, "deadline_ms")
    shoot(4, 2)
    time.sleep(1.5)
    c = counts(lane_session(4))
    rep.check("Z1 in der Zeit gültig, danach verworfen", c.get("match:valid") == 3 and c.get("match:rejected") == 2, c)


def z2(api, rep, sh, lp20):
    eid = event(api, f"{PREFIX} Zeit hard zentral {TODAY}", lp20, "hard", "zentral")
    st = assign(api, 5, sh[1], lp20, eid)
    rep.check("Z2 Timer zentral, getrennte Zeiten", st["timer"]["switch"] == "zentral" and st["timer"]["separate"], st["timer"])
    shoot(5, 1)  # vor Zeit starten
    api.post("/api/lanes/5/time-start")
    wait_lane(5, lambda s: s["timer"].get("started"))
    shoot(5, 2)  # Probe gueltig
    wait_ms(5, "probe_deadline_ms")
    shoot(5, 1)  # Probezeit abgelaufen
    sid = lane_session(5)
    api.post(f"/api/sessions/{sid}/status", {"status": "match"})
    wait_lane(5, lambda s: s["mode"] == "wertung")
    shoot(5, 3)  # Wertung gueltig
    wait_ms(5, "deadline_ms")
    shoot(5, 1)  # Wertungszeit abgelaufen
    time.sleep(1.5)
    c = counts(sid)
    rep.check("Z2 vor Start + nach Probezeit verworfen, Probe 2 gültig",
              c.get("sighting:rejected") == 2 and c.get("sighting:valid") == 2, c)
    rep.check("Z2 Wertung nach Freigabe gültig, nach Wertungszeit verworfen",
              c.get("match:valid") == 3 and c.get("match:rejected") == 1, c)


def z3(api, rep, sh, lp20):
    eid = event(api, f"{PREFIX} Zeit hard automatisch {TODAY}", lp20, "hard", "automatisch")
    assign(api, 6, sh[2], lp20, eid)
    shoot(6, 2)
    st = wait_lane(6, lambda s: s["mode"] == "wertung", timeout=60, step=1)
    rep.check("Z3 nach Probezeit automatisch Wertung", st["mode"] == "wertung", st["timer"])
    shoot(6, 2)
    time.sleep(1.5)
    c = counts(lane_session(6))
    rep.check("Z3 Probe 2 + Wertung 2 gültig", c.get("sighting:valid") == 2 and c.get("match:valid") == 2, c)


def z4(api, rep, sh, lg20):
    eid = event(api, f"{PREFIX} Zeit soft {TODAY}", lg20, "soft", "individuell")
    assign(api, 7, sh[3], lg20, eid)
    mode(7, "wertung"); shoot(7, 2)
    wait_ms(7, "deadline_ms")
    shoot(7, 2)
    time.sleep(1.5)
    c = counts(lane_session(7))
    rep.check("Z4 soft: auch nach Ablauf gewertet", c.get("match:valid") == 4 and not c.get("match:rejected"), c)


if __name__ == "__main__":
    api = Api().admin()
    rep = Report("Schießzeit und Umschalten (Z1–Z4)")
    lanes = [4, 5, 6, 7]
    free_lanes(api, lanes)
    sh = test_shooters(api)
    lg20, lp20 = discipline_id("LG-20"), discipline_id("LP-20")
    orig = q(f"SELECT id||'|'||COALESCE(match_time_s::text,'NULL')||'|'||combined_time||'|'||COALESCE(sighting_time_s::text,'NULL') "
             f"FROM disciplines WHERE id IN ('{lg20}','{lp20}')").split("\n")
    print("Originalwerte:", orig)
    try:
        q(f"UPDATE disciplines SET match_time_s=30, combined_time=TRUE, sighting_time_s=NULL WHERE id='{lg20}'")
        q(f"UPDATE disciplines SET match_time_s=30, combined_time=FALSE, sighting_time_s=30 WHERE id='{lp20}'")
        parallel([lambda: rep.step("Z1 Ablauf", lambda: z1(api, rep, sh, lg20)),
                  lambda: rep.step("Z2 Ablauf", lambda: z2(api, rep, sh, lp20)),
                  lambda: rep.step("Z3 Ablauf", lambda: z3(api, rep, sh, lp20)),
                  lambda: rep.step("Z4 Ablauf", lambda: z4(api, rep, sh, lg20))])
    finally:
        for line in orig:
            i, mt, ct, stt = line.split("|")
            q(f"UPDATE disciplines SET match_time_s={mt}, combined_time={'TRUE' if ct in ('t', 'true') else 'FALSE'}, sighting_time_s={stt} WHERE id='{i}'")
        print("Disziplinen zurückgestellt:", q(f"SELECT name||' '||COALESCE(match_time_s::text,'-')||' '||combined_time||' '||COALESCE(sighting_time_s::text,'-') FROM disciplines WHERE id IN ('{lg20}','{lp20}')"))
        free_lanes(api, lanes)
    rep.write(sys.argv[1] if len(sys.argv) > 1 else "report.md")
