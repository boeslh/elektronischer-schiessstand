"""
t_https.py – https-Zugang über nginx (Szenarien H1–H7), Stände 17–19.

H1 Erreichbarkeit und Zertifikat: alle Pfade (Server, /standNN/,
   /preisanzeige/, /wertmaschine/) über https mit Prüfung gegen die
   Anlagen-CA und über http (Port 80); ohne CA lehnt der Client ab;
   Zertifikat gilt für Rechnername, localhost und alle IPv4-Adressen und
   ist von der CA signiert; Umleitungen /stand18 und /stand9/; Download
   /ca.crt; die alten Ports 10001 ff./8443/8444 sind zu.
H2 Ablauf am Stand über nginx: Schütze per Server-API (https) zuweisen,
   Status, Probe/Wertung und Testschüsse über https://…/stand18/,
   Ergebnis in der Datenbank.
H3 Live-Daten (SSE) über nginx: ein Schuss kommt sofort im Ereignisstrom
   an (keine Pufferung), Keepalive-Ping innerhalb von 20 s.
H4 Stand-PC-Anzeige im Browser über /stand18/: "live", Schüsse erscheinen,
   alle Anfragen bleiben unter /stand18/; Admin-Anmeldung gilt nur für den
   eigenen Stand (Cookie-Pfad), Abmelden; Neustart des Stand-PC-Dienstes
   -> Anzeige verbindet sich selbst wieder.
H5 Preisanzeige über /preisanzeige/: Links mit Präfix, Unterseiten,
   E2E-Anzeigen ohne JavaScript-Fehler; ein gefälschter
   X-Forwarded-Prefix von außen (nicht localhost) wird ignoriert.
H6 Server über https: Admin-Anmeldung, Seiten im Browser ohne Fehler,
   Zertifikatsverwaltung, Protokoll zeigt die Adresse des Geräts
   (X-Real-IP) und ein gefälschter X-Real-IP von außen wird ignoriert.
H7 Wertmaschine über /wertmaschine/: Seite und Status.

Läuft unabhängig von E2E_ZUGANG immer gegen nginx; ohne eingerichteten
https-Zugang wird das Szenario übersprungen.
"""
import socket, ssl, subprocess, sys, time, threading, json, os
os.environ["E2E_ZUGANG"] = "https"  # dieses Szenario immer über nginx
from urllib.parse import urlparse
from e2elib import *
from playwright.sync_api import sync_playwright

LANES = [17, 18, 19]
HOST = os.environ.get("E2E_HTTPS_HOST", "127.0.0.1")
B = f"https://{HOST}"
CTX = ssl.create_default_context(cafile=TLS_CA)
SITE = "/etc/nginx/sites-enabled/schiessstand"


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *a, **k):
        return None


def fetch(url, ctx=CTX, headers=None, method="GET", body=None, follow=True, timeout=10):
    """(status, headers, body) – HTTP-Fehler werden nicht geworfen."""
    hs = [urllib.request.HTTPSHandler(context=ctx)]
    if not follow:
        hs.append(NoRedirect())
    op = urllib.request.build_opener(*hs)
    r = urllib.request.Request(url, data=body, method=method, headers=headers or {})
    try:
        with op.open(r, timeout=timeout) as f:
            return f.status, f.headers, f.read()
    except urllib.error.HTTPError as e:
        return e.code, e.headers, e.read()


def lan_ip():
    out = subprocess.run(["ip", "-4", "-o", "addr", "show"], capture_output=True, text=True).stdout
    ips = [l.split()[3].split("/")[0] for l in out.splitlines() if " lo " not in l]
    for ip in ips:
        if ip.startswith("192.168.9."):
            return ip
    return ips[0] if ips else None


def port_open(port):
    try:
        socket.create_connection(("127.0.0.1", port), timeout=1).close()
        return True
    except OSError:
        return False


def h1(rep):
    paths = ["/", "/api/lanes", "/stand17/", "/stand18/status", "/stand19/status",
             "/preisanzeige/", "/wertmaschine/", "/wertmaschine/status", "/ca.crt"]
    bad = [f"{p}:{fetch(B + p)[0]}" for p in paths if fetch(B + p)[0] != 200]
    rep.check("H1 alle Pfade über https (CA geprüft)", not bad, ", ".join(bad) or f"{len(paths)} Pfade 200")
    badh = [p for p in paths if fetch(f"http://{HOST}" + p)[0] != 200]
    rep.check("H1 dieselben Pfade über http (Port 80)", not badh, ", ".join(badh) or "alle 200")
    try:
        fetch(B + "/", ctx=ssl.create_default_context())
        rep.check("H1 ohne Anlagen-CA abgelehnt", False, "Verbindung wurde akzeptiert")
    except Exception as e:
        rep.check("H1 ohne Anlagen-CA abgelehnt", "CERTIFICATE_VERIFY_FAILED" in str(e), type(e).__name__)
    # Zertifikat: SAN und Kette
    der = ssl.get_server_certificate((HOST, 443))
    tmp = os.path.join(os.environ.get("E2E_OUT", "/tmp"), "e2e-server.pem")
    open(tmp, "w").write(der)
    txt = subprocess.run(["openssl", "x509", "-in", tmp, "-noout", "-ext", "subjectAltName", "-enddate"],
                         capture_output=True, text=True).stdout
    host = socket.gethostname()
    want = [host, "localhost", "127.0.0.1"] + [l.split()[3].split("/")[0] for l in
            subprocess.run(["ip", "-4", "-o", "addr", "show"], capture_output=True, text=True).stdout.splitlines()
            if " lo " not in l]
    miss = [w for w in want if w not in txt]
    rep.check("H1 Zertifikat gilt für Name, localhost, alle IPv4", not miss, f"fehlt: {miss}" if miss else ", ".join(want))
    v = subprocess.run(["openssl", "verify", "-CAfile", TLS_CA, tmp], capture_output=True, text=True)
    days = subprocess.run(["openssl", "x509", "-in", tmp, "-noout", "-checkend", str(60 * 86400)], capture_output=True)
    rep.check("H1 Zertifikat von der CA signiert, > 60 Tage gültig", v.returncode == 0 and days.returncode == 0,
              (v.stdout + v.stderr).strip() + " / " + txt.strip().splitlines()[-1])
    # Umleitungen
    red = []
    for src, dst in [("/stand18", "/stand18/"), ("/stand9/", "/stand09/"), ("/stand9", "/stand09"),
                     ("/preisanzeige", "/preisanzeige/"), ("/wertmaschine", "/wertmaschine/")]:
        st, hd, _ = fetch(B + src, follow=False)
        loc = urlparse(hd.get("Location", "")).path
        if st != 301 or loc != dst:
            red.append(f"{src}→{st} {loc}")
    rep.check("H1 Umleitungen /standN, /standNN, /preisanzeige", not red, ", ".join(red) or "301 wie erwartet")
    st, hd, body = fetch(B + "/ca.crt")
    rep.check("H1 Download /ca.crt", st == 200 and b"BEGIN CERTIFICATE" in body and "attachment" in hd.get("Content-Disposition", "")
              and body.strip() == open(TLS_CA, "rb").read().strip(), f"{st} {hd.get('Content-Type')}")
    old = [p for p in (10001, 10017, 10018, 8443, 8444) if port_open(p)]
    rep.check("H1 nur 80/443 – alte https-Ports zu", not old, f"offen: {old}" if old else "10001 ff., 8443, 8444 geschlossen")


def h2(api, rep, s, lg40):
    lane = 18
    api.post(f"/api/lanes/{lane}/assign", {"shooter_id": s["id"], "discipline_id": lg40})
    st = wait_shooter(lane, s["name"], 20)
    rep.check("H2 Zuweisung über https sichtbar am Stand (über /stand18/)", st.get("shooter") == s["name"], standpc(lane))
    shoot(lane, 3)
    mode(lane, "wertung")
    shoot(lane, 10)
    time.sleep(2)
    sid = lane_session(lane)
    n, dup = session_counts(sid)
    rep.check("H2 Testschüsse über nginx: 10 Wertungsschüsse in der DB", n == 10 and dup == 0, f"{n} Schuss, {dup} doppelt")
    st = sp_get(lane)
    rep.check("H2 Stand-PC-Status über nginx", st.get("wertung_count") == 10 and st.get("mode") == "wertung",
              f"wertung_count={st.get('wertung_count')} mode={st.get('mode')}")


def h3(rep):
    lane = 18
    got, ping, err = [], [], []
    stop = threading.Event()

    def reader():
        try:
            op = urllib.request.build_opener(urllib.request.HTTPSHandler(context=CTX))
            with op.open(f"{B}/stand{lane:02d}/events", timeout=40) as f:
                t0 = time.time()
                ev = None
                while not stop.is_set() and time.time() - t0 < 30:
                    line = f.readline().decode().strip()
                    if line.startswith("event:"):
                        ev = line[6:].strip()
                        if ev == "ping":
                            ping.append(time.time() - t0)
                    elif line.startswith("data:") and ev == "shot":
                        got.append(time.time())
        except Exception as e:
            err.append(e)

    t = threading.Thread(target=reader, daemon=True)
    t.start()
    time.sleep(2)
    t_shot = time.time()
    shoot(lane, 1)
    deadline = time.time() + 5
    while not got and time.time() < deadline:
        time.sleep(0.05)
    lat = (got[0] - t_shot) if got else None
    rep.check("H3 Schuss kommt sofort im Ereignisstrom (SSE) an", lat is not None and lat < 2,
              f"{lat:.2f} s" if lat is not None else f"kein Schuss-Ereignis {err}")
    deadline = time.time() + 20
    while not ping and time.time() < deadline:
        time.sleep(0.2)
    stop.set()
    rep.check("H3 Keepalive-Ping über nginx", bool(ping), f"nach {ping[0]:.1f} s" if ping else f"kein Ping {err}")


def unit(lane):
    return "schiessstand-standpc" if lane == 1 else f"schiessstand-standpc-lane{lane:02d}"


def h4(rep, browser):
    lane = 18
    pre = f"/stand{lane:02d}/"
    ctx = browser.new_context(ignore_https_errors=True, viewport={"width": 1400, "height": 900})
    pg = ctx.new_page()
    errs, bad, fremd = [], [], []
    pg.on("pageerror", lambda e: errs.append(str(e)))
    pg.on("response", lambda r: r.status >= 400 and "/admin/api/" not in r.url and bad.append(f"{r.status} {r.url}"))
    pg.on("request", lambda r: r.url.startswith(B) and not urlparse(r.url).path.startswith(pre) and fremd.append(r.url))
    pg.goto(B + pre)
    pg.wait_for_function("document.getElementById('connStatus').textContent.includes('live')", timeout=15000)
    n0 = pg.evaluate("shots.length")
    shoot(lane, 2)
    try:
        pg.wait_for_function(f"shots.length >= {n0 + 2}", timeout=8000)
        ok = True
    except Exception:
        ok = False
    rep.check("H4 Anzeige über /stand18/ live, Schüsse erscheinen", ok, f"{n0} → {pg.evaluate('shots.length')} Schüsse")
    rep.check("H4 alle Anfragen bleiben unter /stand18/", not fremd, ", ".join(fremd[:3]) or "keine Anfrage außerhalb")
    pg.screenshot(path=os.path.join(os.environ.get("E2E_OUT", "/tmp"), "e2e-https-stand18.png"))
    # Admin-Anmeldung je Stand
    pg.goto(B + pre + "admin")
    pg.fill("input[type=password]", ADMIN_PW)
    pg.keyboard.press("Enter")
    pg.wait_for_timeout(2000)
    a18 = pg.evaluate("fetch('admin/api/status').then(r => r.status)")
    cookies = [(c["name"], c["path"]) for c in ctx.cookies()]
    pg.goto(B + "/stand19/admin")
    pg.wait_for_timeout(800)
    a19 = pg.evaluate("fetch('admin/api/status').then(r => r.status)")
    rep.check("H4 Admin-Anmeldung gilt nur für den eigenen Stand", a18 == 200 and a19 == 401
              and cookies and all(p == pre + "admin" for _, p in cookies), f"Stand 18: {a18}, Stand 19: {a19}, Cookie {cookies}")
    pg.goto(B + pre + "admin")
    pg.wait_for_timeout(800)
    pg.evaluate("fetch('admin/logout', {method: 'POST'})")
    a18b = pg.evaluate("fetch('admin/api/status').then(r => r.status)")
    rep.check("H4 Abmelden über nginx", a18b == 401, f"danach {a18b}")
    # Neustart des Stand-PC-Dienstes: Anzeige verbindet sich selbst wieder
    pg.goto(B + pre)
    pg.wait_for_function("document.getElementById('connStatus').textContent.includes('live')", timeout=15000)
    subprocess.run(["sudo", "-n", "systemctl", "restart", unit(lane)], check=True)
    wait_lane(lane, lambda s: True, 30)
    time.sleep(1)
    try:
        pg.wait_for_function("document.getElementById('connStatus').textContent.includes('live')", timeout=30000)
        n1 = pg.evaluate("shots.length")
        shoot(lane, 1)
        pg.wait_for_function(f"shots.length >= {n1 + 1}", timeout=8000)
        ok = True
    except Exception as e:
        ok = False
    rep.check("H4 nach Neustart des Stand-PC wieder live (über nginx)", ok,
              pg.evaluate("document.getElementById('connStatus').textContent"))
    rep.check("H4 keine JavaScript-/HTTP-Fehler", not errs and not bad, "; ".join(errs + bad)[:250] or "keine")
    ctx.close()


def h5(rep, browser):
    st, _, body = fetch(B + "/preisanzeige/")
    html = body.decode(errors="replace")
    import re as _re
    links = _re.findall(r'href="(/[^"]*)"', html)
    rep.check("H5 Preisanzeige: Links mit Präfix /preisanzeige/", st == 200 and links and all(l.startswith("/preisanzeige/") for l in links),
              f"{len(links)} Links, z. B. {links[:1]}")
    ctx = browser.new_context(ignore_https_errors=True, viewport={"width": 1600, "height": 1000})
    pg = ctx.new_page()
    errs, bad = [], []
    pg.on("pageerror", lambda e: errs.append(str(e)))
    pg.on("response", lambda r: r.status >= 400 and bad.append(f"{r.status} {r.url}"))
    ps = q(f"SELECT id FROM preisschiessen WHERE name LIKE '{PREFIX} Preisschießen%' ORDER BY created_at DESC LIMIT 1")
    if ps:
        pg.goto(f"{B}/preisanzeige/ps/{ps}/")
        side = pg.eval_on_selector_all(".sidebar a", "els => els.map(e => e.getAttribute('href'))")
        pg.click(".sidebar a >> nth=1")
        pg.wait_for_load_state()
        u1 = urlparse(pg.url).path
        pg.click(".header a")
        pg.wait_for_load_state()
        u2 = urlparse(pg.url).path
        rep.check("H5 Unterseiten und Zurück-Link bleiben unter /preisanzeige/",
                  side and all(s.startswith("/preisanzeige/ps/") for s in side) and u1.startswith("/preisanzeige/ps/") and u2 == "/preisanzeige/",
                  f"{u1} → {u2}")
    else:
        rep.check("H5 Unterseiten (E2E-Preisschießen fehlt)", False, "t_preis.py vorher laufen lassen")
    slots = [(s["id"], s["type"]) for s in Api(B).admin().get("/api/anzeige-config") if s["name"].startswith(PREFIX)]
    fails = []
    for sid, typ in slots:
        e0, b0 = len(errs), len(bad)
        pg.goto(f"{B}/preisanzeige/anzeige/{sid}")
        pg.wait_for_timeout(4000)
        txt = pg.inner_text("body")
        if len(errs) > e0 or len(bad) > b0 or "noch nicht verfügbar" in txt:
            fails.append(f"{sid} {typ}")
    rep.check("H5 E2E-Anzeigen über /preisanzeige/anzeige/… ohne Fehler", slots and not fails,
              f"{len(slots)} Anzeigen" + (f", fehlerhaft: {fails}" if fails else ""))
    ctx.close()
    ip = lan_ip()
    st, _, body = fetch(f"http://{ip}:8091/", headers={"X-Forwarded-Prefix": "/boese"})
    rep.check("H5 gefälschter X-Forwarded-Prefix von außen ignoriert", st == 200 and b"/boese" not in body, f"von {ip}")


def h6(rep, browser):
    ip = lan_ip()
    api = Api(f"https://{ip}").admin()
    time.sleep(0.5)
    row = q("SELECT ip FROM audit_log WHERE action='role_switched' ORDER BY id DESC LIMIT 1")
    rep.check("H6 Admin-Anmeldung über https, Protokoll mit Geräte-Adresse", row.split("/")[0] == ip, f"Protokoll-IP {row} (erwartet {ip})")
    # gefälschter X-Real-IP direkt am Server-Port von außen
    r = urllib.request.Request(f"http://{ip}:8090/api/role/switch", method="POST",
                               data=json.dumps({"role_key": "admin", "password": ADMIN_PW}).encode(),
                               headers={"Content-Type": "application/json", "X-Real-IP": "10.99.99.99"})
    urllib.request.urlopen(r, timeout=10).read()
    time.sleep(0.5)
    row = q("SELECT ip FROM audit_log WHERE action='role_switched' ORDER BY id DESC LIMIT 1")
    rep.check("H6 gefälschter X-Real-IP von außen ignoriert", "10.99.99.99" not in row, f"Protokoll-IP {row}")
    stt = api.get("/api/tls/status")
    rep.check("H6 Zertifikatsverwaltung: Status über https", stt.get("aktiv") and stt.get("ca", {}).get("tage", 0) > 365,
              f"CA noch {stt.get('ca', {}).get('tage')} Tage, Hilfsdienst {stt.get('hilfsdienst')}")
    w = api.get("/api/tls/warnung")
    rep.check("H6 keine Ablaufwarnung (CA > 365 Tage)", w.get("aktiv") and not w.get("warnen"), json.dumps(w))
    ctx = browser.new_context(ignore_https_errors=True, viewport={"width": 1400, "height": 1000})
    pg = ctx.new_page()
    errs, bad = [], []
    pg.on("pageerror", lambda e: errs.append(str(e)))
    pg.on("response", lambda r: r.status >= 500 and bad.append(f"{r.status} {r.url}"))
    pg.goto(B + "/")
    pg.evaluate(f"fetch('/api/role/switch', {{method: 'POST', headers: {{'Content-Type': 'application/json'}}, body: JSON.stringify({{role_key: 'admin', password: '{ADMIN_PW}'}})}})")
    fails = []
    for path in ["/", "/lanes", "/spiele", "/stammdaten", "/preisschiessen", "/settings", "/zertifikate", "/standaktion", "/protokoll"]:
        e0, b0 = len(errs), len(bad)
        pg.goto(B + path, timeout=30000)
        pg.wait_for_timeout(1500)
        if len(errs) > e0 or len(bad) > b0:
            fails.append(path)
    pg.goto(B + "/zertifikate")
    pg.wait_for_timeout(1500)
    ztxt = pg.inner_text("body")
    rep.check("H6 Server-Seiten über https ohne Fehler", not fails, f"fehlerhaft: {fails} {(errs + bad)[:2]}" if fails else "9 Seiten")
    rep.check("H6 Kachel Zertifikatsverwaltung zeigt CA und Server-Zertifikat", "Zertifizierungsstelle" in ztxt and "SHA-256" in ztxt,
              f"{len(ztxt)} Zeichen")
    ctx.close()


def h7(rep, browser):
    st, _, body = fetch(B + "/wertmaschine/status")
    try:
        js = json.loads(body)
    except Exception:
        js = None
    rep.check("H7 Wertmaschine-Status über /wertmaschine/", st == 200 and isinstance(js, dict), f"{st} {list(js)[:4] if js else body[:80]}")
    ctx = browser.new_context(ignore_https_errors=True)
    pg = ctx.new_page()
    errs, bad = [], []
    pg.on("pageerror", lambda e: errs.append(str(e)))
    pg.on("response", lambda r: r.status >= 400 and bad.append(f"{r.status} {r.url}"))
    pg.goto(B + "/wertmaschine/")
    pg.wait_for_timeout(3000)
    rep.check("H7 Wertmaschinen-Seite über nginx ohne Fehler", not errs and not bad, "; ".join(errs + bad)[:200] or "keine")
    ctx.close()


if __name__ == "__main__":
    out = sys.argv[1] if len(sys.argv) > 1 else "bericht.md"
    rep = Report("https-Zugang (H1–H7)")
    if not os.path.exists(SITE) or not os.path.exists(TLS_CA):
        rep.check("https-Zugang eingerichtet", False, "übersprungen – nginx-einrichten.sh nicht ausgeführt")
        rep.write(out)
        sys.exit(0)
    api = Api(B).admin()
    sh = test_shooters(api, 20)
    lg40 = discipline_id("LG-40")
    free_lanes(api, LANES)
    rep.step("H1", lambda: h1(rep))
    rep.step("H2", lambda: h2(api, rep, sh[17], lg40))
    rep.step("H3", lambda: h3(rep))
    with sync_playwright() as p:
        b = p.chromium.launch()
        rep.step("H4", lambda: h4(rep, b))
        rep.step("H5", lambda: h5(rep, b))
        rep.step("H6", lambda: h6(rep, b))
        rep.step("H7", lambda: h7(rep, b))
        b.close()
    free_lanes(api, LANES)
    sys.exit(0 if rep.write(out) else 1)
