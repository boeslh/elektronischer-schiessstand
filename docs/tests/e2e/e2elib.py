"""
e2elib.py – Hilfsfunktionen fuer die Ende-zu-Ende-Tests (siehe README.md).

Laeuft gegen die ECHTE Installation auf diesem Rechner:
  - Server        http://127.0.0.1:8090   (Admin per /api/role/switch)
  - Stand-PCs     http://127.0.0.1:90NN   (NN = Standnummer, Entwicklermodus:
                  POST /dev/shot erzeugt einen Testschuss)
  - Preisanzeige  http://127.0.0.1:8091
  - Datenbank     DSN aus /etc/schiessstand/*.env (nur lesend fuer Pruefungen)

Testdaten tragen das Praefix "E2E" (Schuetzen, Verein, Wettkaempfe ...).
"""
import json, os, re, subprocess, sys, time, glob, threading, urllib.request, urllib.error, http.cookiejar, uuid

SERVER = os.environ.get("E2E_SERVER", "http://127.0.0.1:8090")
ANZEIGE = os.environ.get("E2E_ANZEIGE", "http://127.0.0.1:8091")
ADMIN_PW = os.environ.get("E2E_ADMIN_PW", "Admin")
PREFIX = "E2E"


def dsn():
    for f in glob.glob("/etc/schiessstand/*.env"):
        m = re.search(r"postgres://[^\" \n]*", open(f).read())
        if m:
            return m.group(0)
    raise SystemExit("kein DSN gefunden")


def q(sql, *args):
    """psql -tA, liefert Text (Zeilen \\n, Spalten |)."""
    if args:
        raise ValueError("keine Parameter – SQL selbst zusammensetzen (nur Testwerte)")
    r = subprocess.run(["psql", dsn(), "-tAc", sql], capture_output=True, text=True)
    if r.returncode != 0:
        raise RuntimeError(r.stderr.strip())
    return r.stdout.strip()


class Api:
    def __init__(self, base=SERVER):
        self.base = base
        self.cj = http.cookiejar.CookieJar()
        self.op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(self.cj))

    def req(self, method, path, body=None, raw=False, ctype="application/json", timeout=60):
        data, h = None, {}
        if body is not None:
            if ctype == "application/json":
                data, h["Content-Type"] = json.dumps(body).encode(), ctype
            else:
                data, h["Content-Type"] = body, ctype
        r = urllib.request.Request(self.base + path, data=data, method=method, headers=h)
        try:
            with self.op.open(r, timeout=timeout) as f:
                d = f.read()
                if raw:
                    return d
                return json.loads(d or b"null")
        except urllib.error.HTTPError as e:
            msg = e.read().decode(errors="replace")[:400]
            raise ApiError(e.code, msg, method, path)

    def get(self, p, **kw): return self.req("GET", p, **kw)
    def post(self, p, b=None, **kw): return self.req("POST", p, b if b is not None else {}, **kw)
    def put(self, p, b, **kw): return self.req("PUT", p, b, **kw)
    def delete(self, p, **kw): return self.req("DELETE", p, **kw)

    def admin(self):
        self.post("/api/role/switch", {"role_key": "admin", "password": ADMIN_PW})
        return self

    def multipart(self, path, fields, filename, data, ctype="text/plain"):
        bnd = "----e2e" + uuid.uuid4().hex
        out = b""
        for k, v in fields.items():
            out += f'--{bnd}\r\nContent-Disposition: form-data; name="{k}"\r\n\r\n{v}\r\n'.encode()
        out += (f'--{bnd}\r\nContent-Disposition: form-data; name="file"; filename="{filename}"\r\n'
                f'Content-Type: {ctype}\r\n\r\n').encode() + data + f"\r\n--{bnd}--\r\n".encode()
        return self.req("POST", path, out, ctype="multipart/form-data; boundary=" + bnd)


class ApiError(Exception):
    def __init__(self, code, msg, method, path):
        super().__init__(f"{method} {path} -> {code}: {msg}")
        self.code, self.msg = code, msg


# ── Stand-PC ────────────────────────────────────────────────────────────

def standpc(lane):
    return f"http://127.0.0.1:{9000 + lane}"


def sp_get(lane, path="/status"):
    with urllib.request.urlopen(standpc(lane) + path, timeout=5) as f:
        return json.loads(f.read())


def sp_post(lane, path, body=None):
    data = json.dumps(body or {}).encode()
    r = urllib.request.Request(standpc(lane) + path, data=data, method="POST",
                               headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(r, timeout=10) as f:
            d = f.read()
            return json.loads(d) if d else None
    except urllib.error.HTTPError as e:
        raise ApiError(e.code, e.read().decode(errors="replace")[:300], "POST", standpc(lane) + path)


def wait_lane(lane, pred, timeout=15, step=0.5):
    """Wartet, bis pred(status) wahr ist (Stand-PC pollt den Server alle 3 s)."""
    t0 = time.time()
    st = None
    while time.time() - t0 < timeout:
        try:
            st = sp_get(lane)
            if pred(st):
                return st
        except Exception:
            pass
        time.sleep(step)
    raise TimeoutError(f"Stand {lane}: Bedingung nicht erreicht, letzter Status {json.dumps(st)[:300] if st else '-'}")


def wait_shooter(lane, name, timeout=15):
    return wait_lane(lane, lambda s: s.get("shooter") == name, timeout)


def wait_free(lane, timeout=15):
    return wait_lane(lane, lambda s: not s.get("shooter"), timeout)


def shoot(lane, n, x=0.0, y=0.0, delay=0.15):
    """n Testschuesse (Entwicklermodus, landen zufaellig um x/y)."""
    for _ in range(n):
        sp_post(lane, "/dev/shot", {"x_mm": x, "y_mm": y})
        time.sleep(delay)


def mode(lane, m):
    return sp_post(lane, "/mode", {"mode": m})


def parallel(fns):
    """Fuehrt Funktionen parallel aus (je Stand), Fehler werden gesammelt."""
    errs = []
    def run(f):
        try:
            f()
        except Exception as e:
            errs.append(e)
    ts = [threading.Thread(target=run, args=(f,)) for f in fns]
    [t.start() for t in ts]
    [t.join() for t in ts]
    if errs:
        raise errs[0]


# ── Protokoll ───────────────────────────────────────────────────────────

class Report:
    def __init__(self, title):
        self.title, self.rows, self.t0 = title, [], time.time()

    def check(self, name, ok, detail=""):
        self.rows.append((name, bool(ok), str(detail)))
        print(("  OK   " if ok else "  FEHL ") + name + (f" – {detail}" if detail else ""), flush=True)
        return ok

    def step(self, name, fn):
        """fn ausfuehren; Ausnahme = Fehler im Protokoll, Rueckgabe None."""
        try:
            v = fn()
            return v
        except Exception as e:
            self.check(name, False, f"{type(e).__name__}: {e}")
            return None

    def write(self, path):
        ok = sum(1 for r in self.rows if r[1])
        lines = [f"## {self.title}", "", f"{ok}/{len(self.rows)} Prüfungen bestanden, Dauer {time.time()-self.t0:.0f} s", "",
                 "| Prüfung | Ergebnis | Detail |", "|---|---|---|"]
        for n, o, d in self.rows:
            lines.append(f"| {n} | {'✔' if o else '✘'} | {d.replace('|', '/')} |")
        with open(path, "a") as f:
            f.write("\n".join(lines) + "\n\n")
        return ok == len(self.rows)


# ── Testdaten ───────────────────────────────────────────────────────────

def test_club(api):
    cid = q(f"SELECT id FROM clubs WHERE name = '{PREFIX} Testverein' LIMIT 1")
    if cid:
        return cid
    r = api.post("/api/clubs", {"name": f"{PREFIX} Testverein", "external_no": "999901"})
    return r["id"]


TEST_SHOOTERS = [
    ("Anna", "W", "1990-03-01"), ("Bernd", "M", "1985-07-12"), ("Clara", "W", "2008-05-20"),
    ("Dieter", "M", "1960-11-02"), ("Eva", "W", "1975-01-30"), ("Franz", "M", "1952-09-09"),
    ("Greta", "W", "2011-02-14"), ("Hans", "M", "1999-12-24"),
]


def test_shooters(api):
    """8 Testschuetzen "E2E-<Vorname>" im Testverein, Passnummern 99000001.."""
    cid = test_club(api)
    out = []
    for i, (fn, g, bd) in enumerate(TEST_SHOOTERS, 1):
        last = f"{PREFIX}-{fn}"
        sid = q(f"SELECT id FROM shooters WHERE last_name = '{last}' AND first_name = 'Test' LIMIT 1")
        if not sid:
            r = api.post("/api/shooters/full", {"last_name": last, "first_name": "Test", "gender": g, "birth_date": bd,
                                                "pass_no": f"990000{i:02d}", "club_id": cid})
            sid = r["id"]
        out.append({"id": sid, "name": f"{last}, Test", "last": last, "pass": f"990000{i:02d}"})
    return out


def discipline_id(name):
    v = q(f"SELECT id FROM disciplines WHERE name = '{name}' LIMIT 1")
    if not v:
        raise RuntimeError(f"Disziplin {name} fehlt")
    return v


def lane_session(lane):
    """aktive Session eines Stands ('' = frei)."""
    return q(f"""SELECT se.id FROM sessions se JOIN lanes l ON l.id = se.lane_id WHERE l.lane_no = {int(lane)}
                AND se.status IN ('assigned','sighting','match','paused') ORDER BY se.started_at DESC NULLS LAST LIMIT 1""")


def finish_lane(api, lane):
    sid = lane_session(lane)
    if sid:
        api.post(f"/api/sessions/{sid}/status", {"status": "finished"})


def free_lanes(api, lanes):
    for l in lanes:
        try:
            finish_lane(api, l)
        except Exception:
            pass
    for l in lanes:
        wait_free(l, 20)


def pdf_text(data):
    """Text eines PDF (pdftotext)."""
    r = subprocess.run(["pdftotext", "-", "-"], input=data, capture_output=True)
    return r.stdout.decode(errors="replace")
