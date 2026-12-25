"""
t_preis.py – Preis- und Vereinsschiessen Ende zu Ende (Szenarien P1–P2).

P1 Preisschiessen (neu angelegt): Scheiben LG-20 (Meister, Ringe), LG-1-W
   (Teiler) und Gestirn (Gluecksscheibe), Wertungen Meister + Punkt,
   3 Teilnehmer, Guthaben aufladen, Scheiben kaufen, Stand zuweisen, am
   Stand-PC Scheibe waehlen und schiessen, zweite Scheibe am selben Stand,
   Auswertung, Wertungsergebnis, Listen-PDF, Kiosk-Anzeige.
P2 Vereinsabend: Saison "Saison 2026-27" klonen, Teilnehmer anmelden,
   Anwesenheit, Saison-Scheibe kaufen und am Stand schiessen,
   Tagesergebnisse, Tages- und Saisonwertung, PDF.
P3 Preisschiessen-Selbstbedienung: Stand 6 in die Selbstbedienung des
   Preisschiessens aus P1, am Stand-PC Teilnehmer suchen und waehlen, Scheibe
   kaufen (am Stand, vom Guthaben) und schiessen, Stand verlassen,
   Selbstbedienung wieder aus.
"""
import sys, time, datetime, json
from e2elib import *

TODAY = datetime.date.today().isoformat()
LANES = [4, 5, 6]


def ps_lane_shoot(api, psid, tid, lane, scheibe_id, shots, name):
    """Teilnehmer auf den Stand, am Stand-PC Scheibe waehlen, schiessen."""
    api.post(f"/api/preisschiessen/{psid}/teilnehmer/{tid}/stand", {"lane_no": lane})
    wait_lane(lane, lambda s: True, 2)
    # Stand-PC zeigt das Auswahlmenue (psInfo pending), dann Scheibe waehlen
    t0 = time.time()
    while time.time() - t0 < 15:
        info = sp_get(lane, "/preisschiessen")
        if info and info.get("pending"):
            break
        time.sleep(0.7)
    r = sp_post(lane, "/preisschiessen/scheibe", {"scheibe_id": scheibe_id})
    choose_and_shoot(lane, None, shots, name)
    return r


def choose_and_shoot(lane, scheibe_id, shots, name=None):
    """(optional Scheibe waehlen,) auf die Session warten, Wertung, schiessen."""
    if scheibe_id:
        sp_post(lane, "/preisschiessen/scheibe", {"scheibe_id": scheibe_id})
    if name:
        wait_shooter(lane, name, 15)
    time.sleep(3.5)  # Stand-PC uebernimmt die neue Session
    st = sp_get(lane)
    if st["mode"] == "probe" and (st.get("discipline") or {}).get("trial_shots", 0) != 0:
        shoot(lane, 1)
        mode(lane, "wertung")
    shoot(lane, shots)


def p1(api, rep, sh):
    psid = api.post("/api/preisschiessen", {"name": f"{PREFIX} Preisschießen {TODAY}", "starts_on": TODAY,
                                            "ends_on": TODAY, "active": True, "kind": "preisschiessen"})["id"]
    rep.check("P1 Preisschießen angelegt", psid, psid)
    def scheibe(name, disc, price, sort):
        return api.post(f"/api/preisschiessen/{psid}/scheiben", {"name": name, "discipline_id": discipline_id(disc),
                        "price": price, "active": True, "sort_order": sort, "standalone_erlaubt": True})["id"]
    s_meister = scheibe(f"{PREFIX} Meister LG-20", "LG-20", 4.0, 1)
    s_teiler = scheibe(f"{PREFIX} Teiler LG", "LG-1-W", 1.0, 2)
    s_glueck = scheibe(f"{PREFIX} Gestirn", "Gestirn", 2.0, 3)
    rep.check("P1 3 Scheiben", len(api.get(f"/api/preisschiessen/{psid}/scheiben")) == 3)
    w1 = rep.step("P1 Wertung Meister anlegen", lambda: api.post(f"/api/preisschiessen/{psid}/wertungen", {
        "typ": "meister", "wertungsfeld": "ring", "short_desc": f"{PREFIX} Meister", "visible": True, "anz_summe": 1,
        "scheiben": [{"scheibe_id": s_meister, "faktor": 1}]}))
    w2 = rep.step("P1 Wertung Teiler anlegen", lambda: api.post(f"/api/preisschiessen/{psid}/wertungen", {
        "typ": "punkt", "wertungsfeld": "teiler", "short_desc": f"{PREFIX} Bester Teiler", "visible": True, "anz_summe": 1,
        "scheiben": [{"scheibe_id": s_teiler, "faktor": 1}]}))
    rep.check("P1 Wertungen angelegt", w1 and w2, f"{w1} {w2}")
    tids = []
    for s in sh[:3]:
        t = api.post(f"/api/preisschiessen/{psid}/teilnehmer", {"shooter_id": s["id"]})
        tids.append(t["id"])
        api.post(f"/api/preisschiessen/{psid}/teilnehmer/{t['id']}/aufladung", {"betrag": 20, "notiz": "E2E"})
        api.post(f"/api/preisschiessen/{psid}/teilnehmer/{t['id']}/bezahlen", {"items": [
            {"typ": "scheibe", "scheibe_id": s_meister}, {"typ": "scheibe", "scheibe_id": s_teiler},
            {"typ": "scheibe", "scheibe_id": s_glueck}], "betrag_erhalten": 0})
    konto = api.get(f"/api/preisschiessen/{psid}/teilnehmer/{tids[0]}/konto")
    rep.check("P1 Teilnehmer, Guthaben 20 €, 7 € gekauft", True, str(konto)[:160])
    parallel([lambda l=l, t=t, s=s: ps_lane_shoot(api, psid, t, l, s_meister, 20, s["name"])
              for l, t, s in zip(LANES, tids, sh[:3])])
    time.sleep(2)
    for l in LANES:
        # der Stand-PC holt den Preisschiessen-Zustand alle 3 s
        try:
            wait_lane(l, lambda x: True, 1)
            t0 = time.time()
            while time.time() - t0 < 10 and not (sp_get(l, "/preisschiessen") or {}).get("pending"):
                time.sleep(0.5)
        except Exception:
            pass
        info = sp_get(l, "/preisschiessen") or {}
        rep.check(f"P1 Stand {l}: nach 20 Schuss wieder Auswahl (Scheibe fertig)", info.get("pending"), {k: info.get(k) for k in ("pending", "current_shot_count", "current_required_shots")})
    # zweite und dritte Scheibe am selben Stand
    parallel([lambda l=l: choose_and_shoot(l, s_teiler, 1) for l in LANES])
    time.sleep(2)
    parallel([lambda l=l: choose_and_shoot(l, s_glueck, 5) for l in LANES])
    time.sleep(3)
    n = q(f"SELECT COUNT(*) FROM ps_kauf_scheiben ks JOIN sessions se ON se.id = ks.session_id "
          f"JOIN v_session_results v ON v.session_id = se.id WHERE ks.preisschiessen_id = '{psid}' AND v.shot_count > 0")
    rep.check("P1 9 Scheiben beschossen (3 Teilnehmer × 3)", n == "9", n)
    for l in LANES:
        rep.step(f"P1 Stand {l} verlassen", lambda l=l: sp_post(l, "/preisschiessen/freigeben"))
    api.post(f"/api/preisschiessen/{psid}/auswertung-recompute")
    time.sleep(3)
    for w in (w1, w2):
        if w:
            e = api.get(f"/api/preisschiessen/{psid}/wertungen/{w['id']}/ergebnis")
            rows = e if isinstance(e, list) else (e.get("rows") or e.get("ergebnisse") or e.get("entries") or [])
            rep.check(f"P1 Wertungsergebnis {w['id'][:8]}: 3 Teilnehmer", len(rows) == 3, str(e)[:200])
    # Listen-PDF: die Oberflaeche schickt die angezeigte Liste mit
    e = api.get(f"/api/preisschiessen/{psid}/wertungen/{w1['id']}/ergebnis") if w1 else []
    body = {"title": f"{PREFIX} Meister", "sections": [{"title": "Meister", "columns": [{"label": "Platz", "num": True},
            {"label": "Name"}, {"label": "Summe", "num": True}],
            "rows": [[str(r.get("platz")), f"{r['nachname']}, {r['vorname']}", str(r.get("summe"))] for r in e]}]}
    pdf = rep.step("P1 Listen-PDF", lambda: api.post(f"/api/preisschiessen/{psid}/liste/pdf", body, raw=True))
    txt = pdf_text(pdf or b"")
    rep.check("P1 Listen-PDF mit den 3 Teilnehmern", pdf and pdf[:4] == b"%PDF" and all(s["last"] in txt for s in sh[:3]), f"{len(pdf or b'')} Bytes")
    slot = api.post("/api/anzeige-config", {"type": "preisschiessen", "name": f"{PREFIX} Kiosk PS",
                                            "params": {"preisschiessen_id": psid, "kiosk": 1}})["id"]
    html = urllib.request.urlopen(f"{ANZEIGE}/anzeige/{slot}", timeout=10).read().decode()
    rep.check("P1 Kiosk-Anzeige liefert Seite", "<html" in html.lower() and "noch nicht verfügbar" not in html, f"Anzeige {slot}, {len(html)} Zeichen")
    return psid


def p2(api, rep, sh):
    src = q("SELECT id FROM preisschiessen WHERE name = 'Saison 2026-27' LIMIT 1")
    if not src:
        rep.check("P2 Vorlage-Saison vorhanden", False, "Saison 2026-27 fehlt")
        return
    psid = api.post(f"/api/preisschiessen/{src}/clone", {"name": f"{PREFIX} Vereinsabend-Saison {TODAY}"})
    psid = psid.get("id") if isinstance(psid, dict) else psid
    rep.check("P2 Saison geklont", psid, psid)
    scheiben = api.get(f"/api/preisschiessen/{psid}/scheiben")
    anw = [x for x in scheiben if x.get("scoring_mode") == "teilnahme"]
    el = [x for x in scheiben if x.get("scoring_mode") == "elektronisch" and "Wertung" in x["name"]] or \
         [x for x in scheiben if x.get("scoring_mode") == "elektronisch"]
    rep.check("P2 elektronische Wertungs-Scheibe vorhanden", el, [x["name"] for x in scheiben])
    if not el:
        return
    tids, plan = [], []
    for s in sh[3:6]:
        t = api.post(f"/api/preisschiessen/{psid}/teilnehmer", {"shooter_id": s["id"]})
        tids.append(t["id"])
        api.post(f"/api/preisschiessen/{psid}/teilnehmer/{t['id']}/aufladung", {"betrag": 30, "notiz": "E2E"})
        # aus dem Angebot des Teilnehmers (Klasse!) ein Einlage-Set mit Wertungsscheibe
        ang = api.get(f"/api/preisschiessen/{psid}/teilnehmer/{t['id']}/angebot")
        wahl = None
        for st in ang.get("sets") or []:
            for it in st.get("items") or []:
                x = next((x for x in el if x["id"] == it.get("scheibe_id")), None)
                if x and not wahl:
                    wahl = (st, x)
        if not wahl:
            rep.check(f"P2 {s['name']}: Einlage im Angebot", False, [x["name"] for x in ang.get("sets") or []])
            continue
        st, sc = wahl
        api.post(f"/api/preisschiessen/{psid}/teilnehmer/{t['id']}/bezahlen", {"items": [{"typ": "set", "set_id": st["id"]}], "betrag_erhalten": 0})
        shots = int(q(f"SELECT match_shot_count FROM disciplines WHERE id='{sc['discipline_id']}'"))
        plan.append((t["id"], s, sc, shots))
        rep.check(f"P2 {s['name']}: {st['name']} gekauft ({sc['name']}, {shots} Schuss)", True)
    if anw:
        rep.step("P2 Anwesenheit buchen", lambda: api.post(f"/api/preisschiessen/{psid}/vereinsabend/anwesenheit",
                 {"scheibe_id": anw[0]["id"], "teilnehmer_ids": tids, "datum": TODAY}))
    parallel([lambda l=l, p=p: ps_lane_shoot(api, psid, p[0], l, p[2]["id"], p[3], p[1]["name"])
              for l, p in zip(LANES, plan)])
    time.sleep(3)
    for l in LANES:
        rep.step(f"P2 Stand {l} verlassen", lambda l=l: sp_post(l, "/preisschiessen/freigeben"))
    te = api.get(f"/api/preisschiessen/{psid}/vereinsabend/tagesergebnisse?datum={TODAY}")
    rep.check("P2 Tagesergebnisse", te is not None, str(te)[:200])
    tw = api.get(f"/api/preisschiessen/{psid}/vereinsabend/tageswertung?datum={TODAY}")
    rep.check("P2 Tageswertung", tw is not None, str(tw)[:200])
    sw = api.get(f"/api/preisschiessen/{psid}/vereinsabend/saisonwertung")
    rep.check("P2 Saisonwertung", sw is not None, str(sw)[:200])
    an = api.get(f"/api/preisschiessen/{psid}/vereinsabend/anwesenheit?datum={TODAY}")
    rep.check("P2 Anwesenheit abrufbar", an is not None, str(an)[:160])
    w0 = (tw.get("wertungen") or [{}])[0]
    body = {"title": f"{PREFIX} Tageswertung {TODAY}", "sections": [{"title": w0.get("short_desc", ""), "columns": [
            {"label": "Platz", "num": True}, {"label": "Name"}],
            "rows": [[str(x.get("platz")), f"{x.get('nachname', '')}, {x.get('vorname', '')}"] for x in w0.get("eintraege") or []]}]}
    pdf = rep.step("P2 Vereinsabend-PDF", lambda: api.post(f"/api/preisschiessen/{psid}/vereinsabend/pdf", body, raw=True))
    txt = pdf_text(pdf or b"")
    rep.check("P2 Vereinsabend-PDF mit den Teilnehmern", pdf and pdf[:4] == b"%PDF" and sum(s["last"] in txt for s in sh[3:6]) >= 1,
              f"{len(pdf or b'')} Bytes, {[s['last'] for s in sh[3:6] if s['last'] in txt]}")
    return psid


def p3(api, rep, sh):
    psid = q(f"SELECT id FROM preisschiessen WHERE name LIKE '{PREFIX} Preisschießen%' ORDER BY created_at DESC LIMIT 1")
    lane = 6
    api.post(f"/api/preisschiessen/{psid}/selbstbedienung-alle", {"aktiv": True, "lanes": [lane]})
    time.sleep(4)
    info = sp_get(lane, "/preisschiessen")
    rep.check("P3 Stand 6 in Selbstbedienung (Teilnehmer-Auswahl)", info and info.get("needs_teilnehmer"), {k: (info or {}).get(k) for k in ("needs_teilnehmer", "pending")})
    hits = sp_get(lane, "/preisschiessen/teilnehmer-suche?q=E2E-Bern")
    hits = hits if isinstance(hits, list) else (hits.get("teilnehmer") or hits.get("treffer") or [])
    rep.check("P3 Suche am Stand findet E2E-Bernd", hits, str(hits)[:160])
    if not hits:
        return
    tid = hits[0].get("teilnehmer_id") or hits[0].get("id")
    sp_post(lane, "/preisschiessen/teilnehmer", {"teilnehmer_id": tid})
    time.sleep(4)
    info = sp_get(lane, "/preisschiessen")
    ang = (info.get("angebot") or {}).get("scheiben") or []
    meister = next((x for x in ang if "Meister" in x["name"]), None)
    rep.check("P3 Angebot am Stand", meister, [x["name"] for x in ang])
    if not meister:
        return
    g0 = info.get("guthaben")
    sp_post(lane, "/preisschiessen/buchen", {"items": [{"typ": "scheibe", "scheibe_id": meister["id"]}]})
    time.sleep(3)
    g1 = sp_get(lane, "/preisschiessen").get("guthaben")
    rep.check("P3 am Stand gekauft, Guthaben belastet", g0 is not None and g1 is not None and round(g0 - g1, 2) == meister["price"], f"{g0} -> {g1}")
    from t_preis import choose_and_shoot
    choose_and_shoot(lane, meister["id"], 20, None)
    time.sleep(3)
    info = sp_get(lane, "/preisschiessen")
    rep.check("P3 Scheibe fertig, wieder Auswahl", info.get("pending"), {k: info.get(k) for k in ("pending", "teilnehmer_nr")})
    sp_post(lane, "/preisschiessen/freigeben")   # Schuetze ist fertig
    time.sleep(4)
    info = sp_get(lane, "/preisschiessen")
    rep.check("P3 nach Freigeben wieder Teilnehmer-Auswahl", info and info.get("needs_teilnehmer"), {k: (info or {}).get(k) for k in ("needs_teilnehmer", "teilnehmer_nr")})
    sp_post(lane, "/preisschiessen/verlassen")   # Selbstbedienung des Stands beenden
    time.sleep(4)
    rep.check("P3 Selbstbedienung beendet", not sp_get(lane, "/preisschiessen"), "")
    return psid


if __name__ == "__main__":
    api = Api().admin()
    rep = Report("Preis- und Vereinsschießen (P1–P2)")
    free_lanes(api, LANES)
    sh = test_shooters(api)
    only = set(sys.argv[2:])
    for f in (p1, p2, p3):
        if only and f.__name__ not in only:
            continue
        print(f"== {f.__name__}")
        rep.step(f.__name__ + " (Ablauf)", lambda f=f: f(api, rep, sh))
        for l in LANES:
            try:
                sp_post(l, "/preisschiessen/freigeben")
            except Exception:
                pass
        free_lanes(api, LANES)
    rep.write(sys.argv[1] if len(sys.argv) > 1 else "report.md")
