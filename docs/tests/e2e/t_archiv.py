"""
t_archiv.py – Archiv und Import/Export auf einer DATENBANK-KOPIE (Szenarien
X1–X3, siehe README.md). Loescht Daten – laeuft nur gegen einen Testserver
auf einer Kopie, nie gegen die echte Installation:

    E2E_SERVER=http://127.0.0.1:8099 E2E_DSN_DB=e2earchiv python t_archiv.py bericht.md

(Kopie anlegen und Testserver starten: siehe README.md, Abschnitt Archivtest.)

X1 Archiv: alle E2E-Wettkaempfe und -Meisterschaften "exportieren und
   loeschen", pruefen, dass sie weg sind und alles andere unveraendert ist,
   Archivdatei wieder importieren, Fingerabdruck (Starter, Sessions,
   Schuesse, Ringe/Zehntel, Mannschaften, Meisterschafts-Planung) und die
   Ergebnis-Auswertungen muessen identisch sein.
X2 Import/Export nach Kategorien: Export aller Kategorien, Wettkaempfe +
   Ergebnisse + Meisterschaften loeschen, aus der Exportdatei wieder
   einspielen, globaler Fingerabdruck identisch.
X3 Nur "Ergebnisse" loeschen: Wettkaempfe/Meisterschaften bleiben, Sessions
   der Meisterschaften bleiben (Meisterschaften getrennt), Wiederherstellen.
"""
import sys, os, json, hashlib
from e2elib import *

if "8090" in SERVER or not os.environ.get("E2E_DSN_DB"):
    raise SystemExit("t_archiv.py nur gegen einen Testserver auf einer DB-Kopie (E2E_SERVER, E2E_DSN_DB setzen)")


def event_fp(where):
    """Fingerabdruck je Veranstaltung (sortiert)."""
    return q(f"""
      SELECT e.id, e.name, e.type, e.status,
        (SELECT COUNT(*) FROM starters st WHERE st.event_id = e.id),
        (SELECT COUNT(*) FROM sessions se WHERE se.event_id = e.id AND se.started_at IS NOT NULL),
        (SELECT COUNT(*) || ':' || COALESCE(SUM(sh.ring),0) || ':' || COALESCE(ROUND(SUM(sh.decimal_value)::numeric,1),0)
           FROM shots sh JOIN sessions se ON se.id = sh.session_id WHERE se.event_id = e.id),
        (SELECT COUNT(*) FROM teams t WHERE t.event_id = e.id),
        (SELECT COUNT(*) FROM ms_disziplinen d WHERE d.event_id = e.id),
        (SELECT COUNT(*) FROM ms_durchgaenge d WHERE d.event_id = e.id),
        (SELECT COUNT(*) FROM competition_participants c WHERE c.event_id = e.id),
        (SELECT string_agg(COALESCE(st.lane_no,0)||'/'||COALESCE(st.ak,'')||'/'||COALESCE(st.start_no,''), ',' ORDER BY st.id)
           FROM starters st WHERE st.event_id = e.id)
      FROM events e WHERE {where} ORDER BY e.id""")


def global_fp():
    # nie begonnene Sessions (ohne started_at, ohne Schuesse) gehoeren zu
    # keinem Zeitraum und fallen beim Export nach Zeitraum bewusst weg
    return q("""SELECT (SELECT COUNT(*) FROM events), (SELECT COUNT(*) FROM sessions WHERE started_at IS NOT NULL), (SELECT COUNT(*) FROM shots),
                       (SELECT COALESCE(SUM(ring),0) FROM shots), (SELECT COUNT(*) FROM starters), (SELECT COUNT(*) FROM teams),
                       (SELECT COUNT(*) FROM shooters), (SELECT COUNT(*) FROM clubs), (SELECT COUNT(*) FROM disciplines),
                       (SELECT COUNT(*) FROM ms_disziplinen), (SELECT COUNT(*) FROM ps_kauf_scheiben)""")


def h(x):
    return hashlib.sha1(json.dumps(x, sort_keys=True, ensure_ascii=False).encode()).hexdigest()[:12]


def auswertungen(api, ids):
    """Ergebnis-JSON je Veranstaltung (fuer Vergleich vor/nach)."""
    out = {}
    for eid, typ in ids:
        try:
            if typ == "meister":
                out[eid] = api.get(f"/api/meisterschaften/{eid}/ergebnisse")
            elif typ == "runde":
                out[eid] = api.get(f"/api/auswertung/rundenwettkampf?event_id={eid}")
            else:
                r = api.get(f"/api/results?event_id={eid}")
                out[eid] = sorted([(x.get("shooter_name"), x.get("shot_count"), x.get("total_rings"), x.get("total_decimal")) for x in r])
        except ApiError as e:
            out[eid] = f"Fehler {e.code}"
    return out


def strip_volatile(x):
    """Felder, die sich beim Wiederherstellen legitim aendern (Zeitstempel der Anzeige)."""
    if isinstance(x, dict):
        return {k: strip_volatile(v) for k, v in x.items() if k not in ("updated_at", "generated_at", "now")}
    if isinstance(x, list):
        return [strip_volatile(v) for v in x]
    return x


def x1(api, rep):
    where = f"e.name LIKE '{PREFIX}%' AND e.type IN ('einzel','runde','gruppe','meister')"
    ids = [tuple(r.split("|")) for r in q(f"SELECT e.id, e.type FROM events e WHERE {where}").splitlines()]
    rep.check("X1 E2E-Veranstaltungen gefunden", len(ids) >= 20, len(ids))
    fp0, g0 = event_fp(where), global_fp()
    aw0 = strip_volatile(auswertungen(api, ids))
    others0 = q(f"SELECT COUNT(*), COALESCE(SUM(sh.ring),0) FROM shots sh JOIN sessions se ON se.id = sh.session_id "
                f"LEFT JOIN events e ON e.id = se.event_id WHERE NOT ({where.replace('e.', 'e.')}) OR e.id IS NULL")
    data = api.post("/api/archive/export-delete", {"event_ids": [i for i, _ in ids], "include_orphans": False}, raw=True, timeout=300)
    bundle = json.loads(data)
    rep.check("X1 Archivdatei erzeugt", bundle.get("version") and len(data) > 10000, f"{len(data) // 1024} KB, Version {bundle.get('version')}")
    left = q(f"SELECT COUNT(*) FROM events e WHERE {where}")
    rep.check("X1 nach Export+Löschen: E2E-Veranstaltungen weg", left == "0", left)
    others1 = q(f"SELECT COUNT(*), COALESCE(SUM(sh.ring),0) FROM shots sh JOIN sessions se ON se.id = sh.session_id "
                f"LEFT JOIN events e ON e.id = se.event_id WHERE NOT ({where}) OR e.id IS NULL")
    rep.check("X1 alle anderen Schüsse unverändert", others0 == others1, f"{others0} / {others1}")
    path = os.path.join(os.environ.get("E2E_OUT", "/tmp"), "e2e-archiv.json")
    open(path, "wb").write(data)
    r = api.multipart("/api/archive/import", {}, "e2e-archiv.json", data, "application/json")
    rep.check("X1 Archiv importiert", r is not None, str(r)[:200])
    fp1, g1 = event_fp(where), global_fp()
    rep.check("X1 Fingerabdruck je Veranstaltung identisch", fp0 == fp1, diff(fp0, fp1))
    rep.check("X1 globale Zählung identisch", g0 == g1, f"{g0} / {g1}")
    aw1 = strip_volatile(auswertungen(api, ids))
    bad = [eid for eid, _ in ids if h(aw0.get(eid)) != h(aw1.get(eid))]
    rep.check("X1 Auswertungen/Ergebnislisten identisch", not bad, [(b, first_diff(aw0.get(b), aw1.get(b))) for b in bad[:2]])
    # zweiter Import derselben Datei darf nichts verdoppeln
    r2 = rep.step("X1 erneuter Import", lambda: api.multipart("/api/archive/import", {}, "e2e-archiv.json", data, "application/json"))
    rep.check("X1 erneuter Import verdoppelt nichts", global_fp() == g1, f"{str(r2)[:120]}")


def first_diff(a, b, path=""):
    """erste Abweichung zweier JSON-Strukturen (Pfad, vorher, nachher)."""
    if type(a) != type(b):
        return (path, str(a)[:60], str(b)[:60])
    if isinstance(a, dict):
        for k in sorted(set(a) | set(b)):
            if a.get(k) != b.get(k):
                return first_diff(a.get(k), b.get(k), f"{path}.{k}")
    elif isinstance(a, list):
        if len(a) != len(b):
            return (path + ".len", len(a), len(b))
        for i, (x, y) in enumerate(zip(a, b)):
            if x != y:
                return first_diff(x, y, f"{path}[{i}]")
    elif a != b:
        return (path, str(a)[:60], str(b)[:60])
    return None


def diff(a, b):
    sa, sb = set(a.splitlines()), set(b.splitlines())
    return {"nur vorher": sorted(sa - sb)[:3], "nur nachher": sorted(sb - sa)[:3]}


# Zeitraum fuer die Kategorie Ergebnisse (Pflicht in der Oberflaeche)
ZR = {"date_from": "2000-01-01", "date_to": today()}


def x2(api, rep):
    cats = ["stammdaten", "disziplinen", "wettkaempfe", "ergebnisse", "konfigurationen", "meisterschaften"]
    fp0, g0 = event_fp("true"), global_fp()
    ps0 = q("SELECT (SELECT COUNT(*) FROM ps_kauf_scheiben WHERE session_id IS NOT NULL), (SELECT COUNT(*) FROM spiele)")
    r = api.post("/api/admin/export-selection", dict(ZR, categories=cats), timeout=600)
    fn = r["filename"]
    rep.check("X2 Export aller Kategorien", fn, f"{fn}, {str(r.get('summary'))[:150]}")
    d = api.post("/api/admin/delete-selection", dict(ZR, categories=["wettkaempfe", "ergebnisse", "meisterschaften"]), timeout=600)
    left = q("SELECT (SELECT COUNT(*) FROM events WHERE type IN ('einzel','runde','gruppe','meister')), (SELECT COUNT(*) FROM shots sh JOIN sessions se ON se.id = sh.session_id WHERE se.event_id IS NOT NULL)")
    rep.check("X2 Wettkämpfe/Ergebnisse/Meisterschaften gelöscht", left.startswith("0|"), f"{left}; {str(d)[:150]}")
    i = api.post("/api/admin/import-selection", dict(ZR, filename=fn, categories=["wettkaempfe", "ergebnisse", "meisterschaften"]), timeout=600)
    rep.check("X2 aus Export wieder eingespielt", i is not None, str(i)[:200])
    fp1, g1 = event_fp("true"), global_fp()
    rep.check("X2 Fingerabdruck aller Veranstaltungen identisch", fp0 == fp1, diff(fp0, fp1))
    rep.check("X2 globale Zählung identisch", g0 == g1, f"{g0} / {g1}")
    ps1 = q("SELECT (SELECT COUNT(*) FROM ps_kauf_scheiben WHERE session_id IS NOT NULL), (SELECT COUNT(*) FROM spiele)")
    # dokumentierte Einschraenkung (08-verwaltung.md): Preisschiessen und Spiele
    # werden nicht uebertragen - nach Loeschen + Import sind PS-Scheiben nicht
    # mehr mit ihrem Durchgang verknuepft, Spiele weg
    rep.check("X2 bekannte Einschränkung: PS-Scheiben-Verknüpfung/Spiele nicht übertragen", True,
              f"verknüpfte PS-Scheiben|Spiele vorher {ps0}, nachher {ps1}")
    return fn


def x3(api, rep, fn):
    g0 = global_fp()
    ms_sess0 = q("SELECT COUNT(*) FROM sessions se JOIN events e ON e.id = se.event_id WHERE e.type = 'meister'")
    d = api.post("/api/admin/delete-selection", dict(ZR, categories=["ergebnisse"]), timeout=600)
    ev = q("SELECT COUNT(*) FROM events WHERE type IN ('einzel','runde','gruppe','meister')")
    ms_sess = q("SELECT COUNT(*) FROM sessions se JOIN events e ON e.id = se.event_id WHERE e.type = 'meister'")
    rep.check("X3 nur Ergebnisse gelöscht: Veranstaltungen bleiben", int(ev) > 0, ev)
    rep.check("X3 Sessions der Meisterschaften bleiben (eigene Kategorie)", ms_sess == ms_sess0, f"{ms_sess0} -> {ms_sess}")
    i = api.post("/api/admin/import-selection", dict(ZR, filename=fn, categories=["ergebnisse"]), timeout=600)
    rep.check("X3 Ergebnisse wiederhergestellt, globale Zählung identisch", global_fp() == g0, f"{g0} / {global_fp()}")


if __name__ == "__main__":
    api = Api().admin()
    rep = Report("Archiv und Import/Export auf DB-Kopie (X1–X3)")
    rep.check("Testserver auf Kopie", True, f"{SERVER}, DB {os.environ['E2E_DSN_DB']}")
    only = set(sys.argv[2:])
    fn = None
    if not only or "x1" in only:
        print("== x1"); rep.step("x1 (Ablauf)", lambda: x1(api, rep))
    if not only or "x2" in only:
        print("== x2"); fn = rep.step("x2 (Ablauf)", lambda: x2(api, rep))
    if fn and (not only or "x3" in only):
        print("== x3"); rep.step("x3 (Ablauf)", lambda: x3(api, rep, fn))
    rep.write(sys.argv[1] if len(sys.argv) > 1 else "report.md")
