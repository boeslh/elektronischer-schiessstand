"""
t_negativ.py – Negativtests: Aktionen, die abgelehnt werden müssen
(Szenarien N1–N5), Stände 16–19.

N1 Doppelte Belegung: belegter Stand, gleichzeitige Zuweisungen auf
   denselben Stand, derselbe Schütze auf zwei Ständen, Übertragung auf
   einen belegten / nicht vorhandenen Stand, Starter doppelt im Wettkampf,
   Schüsse nach dem Freigeben.
N2 Rechte am Server: eine Testrolle ohne Kacheln und die Grundrolle
   „Anwender“ rufen geschützte Funktionen auf. Erwartet: 403. Die Aufrufe
   tragen absichtlich ungültige Daten / nicht vorhandene IDs – fehlt die
   Prüfung, scheitert der Aufruf erst im Handler (anderer Code als 403),
   ohne etwas zu verändern. Gegenprobe mit einem echten E2E-Wettkampf.
N3 Anmeldung: falsches Passwort, unbekannte Rolle, gefälschtes Cookie.
N4 Stand-PC: Admin-Oberfläche ohne/mit falschem Passwort/gefälschtem
   Cookie, Server-Funktionen ohne Signatur, Bedienung bei Sperre aus der
   Standsteuerung; Server-Funktionen der Stand-PCs ohne Signatur.
N5 Ungültige Eingaben: kaputtes JSON, falsche IDs, unbekannte Stände –
   Antwort 4xx statt Serverfehler (5xx).

Jede Prüfung beschreibt die ERWARTETE Ablehnung; ✘ heißt, die Aktion ging
durch (oder lieferte einen Serverfehler).
"""
import sys, json, time, threading, urllib.request, urllib.error
from e2elib import *

LANES = [16, 17, 18, 19]
NIL = "00000000-0000-0000-0000-000000000000"


def call(api, method, path, body=None, raw=None, headers=None, base=None):
    """(status, text) ohne Ausnahme; api=None -> ohne Cookie."""
    url = (base or (api.base if api else SERVER)) + path
    data = raw if raw is not None else (json.dumps(body).encode() if body is not None else None)
    h = {"Content-Type": "application/json"} if data is not None else {}
    h.update(headers or {})
    r = urllib.request.Request(url, data=data, method=method, headers=h)
    op = api.op if api else urllib.request.build_opener()
    try:
        with op.open(r, timeout=20) as f:
            return f.status, f.read().decode(errors="replace").strip()
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode(errors="replace").strip()


def active_on(lane):
    return int(q(f"""SELECT COUNT(*) FROM sessions se JOIN lanes l ON l.id = se.lane_id WHERE l.lane_no = {lane}
                     AND se.status IN ('assigned','sighting','match','paused')""") or 0)


# ── N1 Doppelte Belegung ───────────────────────────────────────────────

def n1(api, rep, sh, lg40):
    try:
        _n1(api, rep, sh, lg40)
    finally:
        free_lanes(api, LANES)


def _n1(api, rep, sh, lg40):
    a, b, c, d = sh[15], sh[16], sh[17], sh[18]
    api.post("/api/lanes/17/assign", {"shooter_id": a["id"], "discipline_id": lg40})
    wait_shooter(17, a["name"], 20)
    st, txt = call(api, "POST", "/api/lanes/17/assign", {"shooter_id": b["id"], "discipline_id": lg40})
    rep.check("N1 zweiter Schütze auf belegtem Stand abgelehnt", st == 409 and active_on(17) == 1, f"{st} {txt[:80]}")

    # gleichzeitig zwei Zuweisungen auf den freien Stand 18
    res = []
    def go(s):
        res.append(call(api, "POST", "/api/lanes/18/assign", {"shooter_id": s["id"], "discipline_id": lg40})[0])
    ts = [threading.Thread(target=go, args=(s,)) for s in (c, d)]
    [t.start() for t in ts]
    [t.join() for t in ts]
    rep.check("N1 gleichzeitige Zuweisung: genau eine gewinnt", sorted(res) == [200, 409] and active_on(18) == 1,
              f"Antworten {sorted(res)}, aktive Sessions {active_on(18)}")

    st, txt = call(api, "POST", "/api/lanes/19/assign", {"shooter_id": a["id"], "discipline_id": lg40})
    rep.check("N1 derselbe Schütze gleichzeitig auf zweitem Stand abgelehnt", st >= 400 and active_on(19) == 0,
              f"{st} {txt[:80]}" + (" – Schütze steht jetzt auf 17 UND 19" if st < 400 else ""))
    finish_lane(api, 19)

    sid17 = lane_session(17)
    st, txt = call(api, "POST", "/api/transfer", {"session_id": sid17, "to_lane_no": 18})
    rep.check("N1 Übertragung auf belegten Stand abgelehnt", st >= 400 and st < 500 and lane_session(17) == sid17, f"{st} {txt[:80]}")
    st, txt = call(api, "POST", "/api/transfer", {"session_id": sid17, "to_lane_no": 99})
    rep.check("N1 Übertragung auf nicht vorhandenen Stand abgelehnt", 400 <= st < 500, f"{st} {txt[:80]}")
    st, txt = call(api, "POST", "/api/transfer", {"session_id": sid17, "to_lane_no": 17})
    rep.check("N1 Übertragung auf denselben Stand abgelehnt", 400 <= st < 500, f"{st} {txt[:80]}")

    # Starter doppelt im Wettkampf
    e = comp(api, f"{PREFIX} Negativtest {today()} {time.strftime('%H%M%S')}", "einzel", lg40)
    api.post(f"/api/competitions/{e}/starters", {"shooter_id": a["id"], "discipline_id": lg40})
    st, txt = call(api, "POST", f"/api/competitions/{e}/starters", {"shooter_id": a["id"], "discipline_id": lg40})
    n = int(q(f"SELECT COUNT(*) FROM starters WHERE event_id='{e}' AND shooter_id='{a['id']}'") or 0)
    rep.check("N1 Starter doppelt im Wettkampf abgelehnt (oder ignoriert)", n == 1, f"{st}, {n} Einträge")
    st, txt = call(api, "DELETE", f"/api/competitions/{e}")
    rep.check("N1 Wettkampf mit Startern löschen: verständliche Antwort statt Serverfehler", st < 500,
              f"{st} {txt[:90]}")
    if st >= 400:  # Starter entfernen, dann löschen
        for s_ in api.get(f"/api/competitions/{e}/starters"):
            call(api, "DELETE", f"/api/competitions/{e}/starters/{s_['id']}")
        call(api, "DELETE", f"/api/competitions/{e}")

    # Schüsse nach dem Freigeben zählen nicht für die beendete Session
    shoot(17, 2)
    time.sleep(1.5)
    n_vor = int(q(f"SELECT COUNT(*) FROM shots WHERE session_id='{sid17}'"))
    finish_lane(api, 17)
    wait_free(17, 20)
    shoot(17, 3)
    time.sleep(2)
    n_nach = int(q(f"SELECT COUNT(*) FROM shots WHERE session_id='{sid17}'"))
    rep.check("N1 Schüsse nach dem Freigeben landen nicht in der alten Session", n_vor == n_nach == 2, f"vorher {n_vor}, nachher {n_nach}")


# ── N2 Rechte am Server ────────────────────────────────────────────────

# (Bereich, Methode, Pfad, Body) – Body ungültig bzw. IDs nicht vorhanden
PROBES = [
    ("Stammdaten", "POST", "/api/clubs", {}),
    ("Stammdaten", "DELETE", f"/api/clubs/{NIL}", None),
    ("Stammdaten", "POST", "/api/shooters/full", {}),
    ("Stammdaten", "PUT", f"/api/shooters/{NIL}", {}),
    ("Stammdaten", "DELETE", f"/api/shooters/{NIL}", None),
    ("Stammdaten", "POST", "/api/gaue", {}),
    ("Stammdaten (lesen)", "GET", "/api/shooters", None),
    ("Wettkampf", "POST", "/api/competitions", {}),
    ("Wettkampf", "DELETE", f"/api/competitions/{NIL}", None),
    ("Standsteuerung", "POST", "/api/lanes/17/assign", {"shooter_id": NIL, "discipline_id": NIL}),
    ("Standsteuerung", "POST", f"/api/sessions/{NIL}/status", {"status": "finished"}),
    ("Standsteuerung", "PUT", "/api/lanes/99/ui-lock", {"locked": False}),
    ("Standaktion", "POST", "/api/transfer", {"session_id": NIL, "to_lane_no": 99}),
    ("Preisschießen", "POST", f"/api/preisschiessen/{NIL}/teilnehmer", {}),
    ("Preisschießen", "POST", f"/api/preisschiessen/{NIL}/teilnehmer/{NIL}/aufladung", {}),
    ("Preisschießen anlegen", "POST", "/api/preisschiessen", {}),
    ("Spiele", "POST", "/api/spiele", {}),
    ("Archiv", "POST", "/api/archive/export-delete", {}),
    ("Archiv", "POST", "/api/archive/import", {}),
    ("Simulator", "PUT", "/api/lanes/99/calibration-transfer", {"params": "x"}),
    ("Disziplinen", "POST", "/api/disciplines", {}),
    ("Anzeigen", "POST", "/api/anzeige-config", {}),
    ("Einstellungen", "PUT", "/api/settings/standpc-dev-mode", "kaputt"),
    ("Admin", "POST", "/api/roles", {"display_name": ""}),
    ("Admin", "GET", "/api/admin/backups", None),
    ("Admin", "POST", "/api/admin/delete-selection", "kaputt"),
    ("Admin", "POST", "/api/tls/auftrag", {"action": "ungueltig"}),
    ("Admin", "GET", "/api/protokoll", None),
    ("Admin", "GET", "/api/standpc-auth", None),
]
# Bereiche, die die Grundrolle „Anwender“ laut Kacheln NICHT hat
NICHT_ANWENDER = {"Simulator", "Disziplinen", "Anzeigen", "Einstellungen", "Admin"}


def probe(api, p):
    _, m, path, body = p
    if isinstance(body, str):
        return call(api, m, path, raw=body.encode())
    return call(api, m, path, body)


def role_api(key):
    r = Api()
    r.post("/api/role/switch", {"role_key": key, "password": ""})
    return r


def n2(api, rep, sh, lg40):
    # Testrolle ohne Kacheln
    key = next((r["role_key"] for r in api.get("/api/roles")["roles"] if r.get("display_name") == f"{PREFIX} Ohne Rechte"), None)
    if not key:
        key = api.post("/api/roles", {"display_name": f"{PREFIX} Ohne Rechte"})["role_key"]
    api.put(f"/api/roles/{key}/tiles", {"tile_keys": []})
    ohne = role_api(key)
    who = ohne.get("/api/role")
    rep.check("N2 Testrolle ohne Kacheln angemeldet", who.get("role_key") == key and not who.get("tiles"), f"{key}, Kacheln {who.get('tiles')}")
    offen = {}
    for p in PROBES:
        st, txt = probe(ohne, p)
        if st != 403:
            offen.setdefault(p[0], []).append(f"{p[1]} {p[2].replace(NIL, '…')} → {st}")
    bereiche = sorted({p[0] for p in PROBES})
    for b in bereiche:
        rep.check(f"N2 Rolle ohne Kacheln: {b} gesperrt", b not in offen, "; ".join(offen.get(b, [])) or "403")

    # Gegenprobe mit echten Daten: E2E-Wettkampf löschen
    e = comp(api, f"{PREFIX} Rechtetest {today()} {time.strftime('%H%M%S')}", "einzel", lg40)
    st, _ = call(ohne, "DELETE", f"/api/competitions/{e}")
    da = q(f"SELECT COUNT(*) FROM events WHERE id='{e}'") == "1"
    rep.check("N2 Rolle ohne Kacheln kann echten Wettkampf nicht löschen", st == 403 and da,
              f"{st}, Wettkampf {'noch da' if da else 'GELÖSCHT'}")
    if da:
        api.delete(f"/api/competitions/{e}")

    # Grundrolle Anwender: nur Bereiche ohne Kachel müssen gesperrt sein
    anw = role_api("anwender")
    offen = []
    for p in PROBES:
        if p[0] in NICHT_ANWENDER:
            st, _ = probe(anw, p)
            if st != 403:
                offen.append(f"{p[0]}: {p[1]} {p[2]} → {st}")
    rep.check("N2 Anwender: Admin, Einstellungen, Disziplinen, Anzeigen, Simulator gesperrt", not offen, "; ".join(offen) or "alle 403")
    st, _ = call(anw, "GET", "/zertifikate")
    st2, txt2 = call(anw, "GET", "/settings")
    rep.check("N2 Anwender: Admin-Seiten zeigen nur Hinweis", st in (200, 403) and "Zertifizierungsstelle" not in call(anw, "GET", "/zertifikate")[1],
              f"/zertifikate {st}, /settings {st2}")
    # Gegenkontrolle: erlaubte Bereiche funktionieren für Anwender
    st, _ = call(anw, "GET", "/api/lanes")
    rep.check("N2 Gegenkontrolle: Anwender darf Stände lesen", st == 200, st)
    api.delete(f"/api/roles/{key}")


# ── N3 Anmeldung ───────────────────────────────────────────────────────

def n3(api, rep):
    st, _ = call(None, "POST", "/api/role/switch", {"role_key": "admin", "password": "falsch"})
    rep.check("N3 Admin mit falschem Passwort abgelehnt", st == 401, st)
    st, _ = call(None, "POST", "/api/role/switch", {"role_key": "admin", "password": ""})
    rep.check("N3 Admin ohne Passwort abgelehnt", st == 401, st)
    st, _ = call(None, "POST", "/api/role/switch", {"role_key": "gibtsnicht", "password": ""})
    rep.check("N3 unbekannte Rolle abgelehnt", 400 <= st < 500, st)
    st, txt = call(None, "GET", "/api/role", headers={"Cookie": "ss_role=" + "a" * 64})
    role = json.loads(txt).get("role_key") if st == 200 else None
    st2, _ = call(None, "GET", "/api/admin/backups", headers={"Cookie": "ss_role=" + "a" * 64})
    rep.check("N3 gefälschtes Rollen-Cookie gibt keine Admin-Rechte", role != "admin" and st2 == 403, f"Rolle {role}, Backups {st2}")
    # Anmeldeversuche in Folge: werden sie gebremst? (nur Information)
    t0 = time.time()
    codes = [call(None, "POST", "/api/role/switch", {"role_key": "admin", "password": f"x{i}"})[0] for i in range(20)]
    dt = time.time() - t0
    rep.check("N3 20 falsche Passwörter: alle abgelehnt", all(c in (401, 429) for c in codes),
              f"{dt:.1f} s, {sum(c == 429 for c in codes)}× gebremst (429)")


# ── N4 Stand-PC ────────────────────────────────────────────────────────

def n4(api, rep):
    lane = 17
    base = standpc(lane)
    st, _ = call(None, "GET", "/admin/api/status", base=base)
    rep.check("N4 Stand-PC-Admin ohne Anmeldung gesperrt", st == 401, st)
    st, _ = call(None, "POST", "/admin/login", {"password": "falsch"}, base=base)
    rep.check("N4 Stand-PC-Admin mit falschem Passwort abgelehnt", st == 401, st)
    st, _ = call(None, "GET", "/admin/api/status", base=base, headers={"Cookie": "standpc_admin_session=" + "b" * 64})
    rep.check("N4 gefälschtes Admin-Cookie abgelehnt", st == 401, st)
    st, _ = call(None, "POST", "/admin/api/action", {"cmd": "REBOOT"}, base=base)
    rep.check("N4 Befehl an die Messplatine ohne Anmeldung abgelehnt", st == 401, st)
    for m, p, b in [("PUT", "/api/admin-password-hash", {"hash": "x"}), ("PUT", "/api/font-sizes", {}),
                    ("GET", "/api/local-sessions", None), ("PUT", "/api/disciplines/config", {})]:
        st, txt = call(None, m, p, b, base=base)
        rep.check(f"N4 Stand-PC {m} {p} ohne Server-Signatur abgelehnt", st in (401, 403), f"{st} {txt[:60]}")
    # Server-Funktionen für Stand-PCs ohne Signatur
    auth = api.get("/api/standpc-auth")
    for m, p, b in [("PUT", f"/api/lanes/{lane}/livestate", {}), ("GET", f"/api/lanes/{lane}/ota-job", None)]:
        st, txt = call(None, m, p, b)
        ok = st == 401 or (auth.get("optional") and st != 500)
        rep.check(f"N4 Server {m} {p} ohne Stand-PC-Signatur abgelehnt", st == 401,
                  f"{st} {txt[:60]}" + (" (Signatur auf optional gestellt)" if auth.get("optional") else ""))
    # Sperre aus der Standsteuerung
    api.put(f"/api/lanes/{lane}/ui-lock", {"locked": True})
    time.sleep(4)
    st, _ = call(None, "POST", "/mode", {"mode": "wertung"}, base=base)
    st2, _ = call(None, "POST", "/freigeben", {}, base=base)
    api.put(f"/api/lanes/{lane}/ui-lock", {"locked": False})
    rep.check("N4 Bedienung am Stand bei Sperre abgelehnt (Modus, Freigeben)", st == 423 and st2 == 423, f"Modus {st}, Freigeben {st2}")


# ── N5 Ungültige Eingaben ──────────────────────────────────────────────

def n5(api, rep):
    free_lanes(api, LANES)
    kaputt = b'{"shooter_id": '
    fehler = []
    for m, p in [("POST", "/api/lanes/17/assign"), ("POST", "/api/clubs"), ("POST", "/api/shooters/full"),
                 ("POST", "/api/competitions"), ("POST", "/api/transfer"), ("POST", f"/api/sessions/{NIL}/status"),
                 ("POST", "/api/role/switch"), ("POST", "/api/spiele"), ("POST", "/api/anzeige-config"),
                 ("PUT", "/api/lanes/17/ui-lock"), ("POST", "/api/tls/auftrag"), ("POST", "/api/archive/export")]:
        st, txt = call(api, m, p, raw=kaputt)
        if not 400 <= st < 500:
            fehler.append(f"{m} {p} → {st} {txt[:50]}")
    rep.check("N5 kaputtes JSON → 4xx (kein Serverfehler)", not fehler, "; ".join(fehler) or "12 Aufrufe 4xx")
    fehler = []
    for m, p, b in [("POST", "/api/lanes/99/assign", {"shooter_id": NIL, "discipline_id": NIL}),
                    ("POST", "/api/lanes/abc/assign", {}),
                    ("POST", "/api/lanes/17/assign", {"shooter_id": NIL, "discipline_id": NIL}),
                    ("POST", "/api/lanes/17/assign", {"shooter_id": "kein-uuid", "discipline_id": "x"}),
                    ("GET", "/api/competitions/kein-uuid", None), ("GET", f"/api/competitions/{NIL}", None),
                    ("GET", "/api/sessions/kein-uuid/shots", None), ("GET", f"/api/preisschiessen/{NIL}", None),
                    ("GET", "/api/spiele/kein-uuid", None), ("POST", f"/api/sessions/{NIL}/status", {"status": "quatsch"}),
                    ("GET", "/api/lanes/-1/session", None), ("GET", "/api/lanes/99999999999999999999/session", None)]:
        st, txt = call(api, m, p, b)
        if not 400 <= st < 500:
            fehler.append(f"{m} {p.replace(NIL, '0…0')} → {st} {txt[:50]}")
    rep.check("N5 falsche IDs / unbekannte Stände → 4xx (kein Serverfehler)", not fehler, "; ".join(fehler) or "12 Aufrufe 4xx")
    n17 = active_on(17)
    rep.check("N5 nach ungültigen Zuweisungen ist Stand 17 weiterhin frei", n17 == 0, f"{n17} aktive Sessions")
    st, _ = call(None, "POST", "/dev/shot", raw=b"kaputt", base=standpc(17))
    st2, _ = call(None, "POST", "/discipline", {"name": "gibt es nicht"}, base=standpc(17))
    rep.check("N5 Stand-PC: kaputte Eingaben → 4xx", 400 <= st < 500 and 400 <= st2 < 500, f"/dev/shot {st}, /discipline {st2}")


if __name__ == "__main__":
    out = sys.argv[1] if len(sys.argv) > 1 else "bericht.md"
    api = Api().admin()
    rep = Report("Negativtests (N1–N5)")
    sh = test_shooters(api, 20)
    lg40 = discipline_id("LG-40")
    free_lanes(api, LANES)
    only = set(a.lower() for a in sys.argv[2:])
    for name, fn in [("n1", lambda: n1(api, rep, sh, lg40)), ("n2", lambda: n2(api, rep, sh, lg40)),
                     ("n3", lambda: n3(api, rep)), ("n4", lambda: n4(api, rep)), ("n5", lambda: n5(api, rep))]:
        if not only or name in only:
            rep.step(name.upper(), fn)
    free_lanes(api, LANES)
    sys.exit(0 if rep.write(out) else 1)
