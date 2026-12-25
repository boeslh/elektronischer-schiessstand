"""
t_testshoot.py – Testschuesse der Firmware (TESTSHOOT, Feld "synthetic"),
Szenarien T1–T4, siehe README.md.

Ein nachgebauter Messrahmen (FakeESP32) meldet sich wie die Firmware per TCP
am Stand-PC von Stand 4 an (mit dem PSK aus standpc/config-lane04.json) und
beantwortet TESTSHOOT wie Firmware 4.27: ok mit Lage, danach ein shot-
Telegramm mit "synthetic":1.

T1 Entwicklermodus an: POST /dev/testshoot liefert Lage und ausgewerteten
   Schuss, Schuesse zaehlen und sind in der DB als synthetic markiert;
   Klick-Schuesse (/dev/shot) ebenfalls markiert
T2 Entwicklermodus aus: /dev/testshoot gesperrt; ein trotzdem gemeldeter
   Testschuss wird als verworfen gespeichert und zaehlt nicht
T3 echter Schuss (ohne synthetic) zaehlt normal, synthetic=false
T4 Fehler der Firmware (debounce active) kommt als 409 an

Papiervorschub bei der Wartungsbelegung (Fotokalibrierung):
V1 Wartungsbelegung mit "Papiervorschub abschalten": erst Vorschub auf
   frisches Papier (ACTION TARGETCHANGE), dann SET PAPERAUTO=0; Standsteuerung
   zeigt paper_feed_off
V2 waehrend der Wartung umschalten (ein/aus), Schuesse aendern nichts
V3 Freigeben schaltet den Vorschub wieder ein
V4 Umschalten nur als Admin und nur bei Wartungsbelegung
V5 Wartungsbelegung ohne Option laesst PAPERAUTO unberuehrt
"""
import sys, time, json, socket, threading, hmac, hashlib, os
from e2elib import *

LANE = 4
CFG = os.path.join(os.path.dirname(__file__), "../../../standpc/config-lane04.json")


class FakeESP32:
    """Minimaler Firmware-Nachbau: status beim Verbinden, TESTSHOOT, PING."""

    def __init__(self, port, psk):
        self.port, self.psk = port, psk
        self.seq, self.fail, self.sock = 100, "", None
        self.paper_auto, self.raw_log, self.log = 1, 0, []
        self.lock = threading.Lock()
        self.stop = False

    def sign(self, line):
        if not self.psk:
            return line
        tag = hmac.new(self.psk, line.encode(), hashlib.sha256).hexdigest()[:16]
        return tag + " " + line

    def send(self, obj):
        line = json.dumps(obj, separators=(",", ":"))
        with self.lock:
            self.sock.sendall((self.sign(line) + "\n").encode())

    def shot(self, x_um, y_um, synthetic):
        self.seq += 1
        t = {"type": "shot", "seq": self.seq, "air_ns": [[0], [1000], [2000], [3000], [4000], [5000]],
             "x_um": x_um, "y_um": y_um, "pos_res_um": 10, "precision_um": 10, "cluster_hits": 6,
             "pos_valid": 1, "piezo_ns": 700000, "piezo_ok": 1, "clean": 1, "hits": 6, "ts": self.seq * 1000}
        if synthetic:
            t["synthetic"] = 1
        self.send(t)

    def start(self):
        self.sock = socket.create_connection(("127.0.0.1", self.port), timeout=5)
        self.sock.settimeout(0.5)
        self.send({"type": "status", "version": "4.27.0", "board": "1.0", "mac": "E2:E0:00:00:00:04",
                   "lane": LANE, "uptime_s": 10, "shots": 0, "mics": 6, "buffered": 0, "test_mode": 0})
        threading.Thread(target=self.loop, daemon=True).start()

    def loop(self):
        buf = b""
        while not self.stop:
            try:
                d = self.sock.recv(4096)
                if not d:
                    return
                buf += d
            except socket.timeout:
                continue
            except OSError:
                return
            while b"\n" in buf:
                line, buf = buf.split(b"\n", 1)
                self.handle(line.decode(errors="replace").strip())

    def handle(self, line):
        if self.psk and len(line) > 17 and line[16] == " ":
            line = line[17:]
        cmd, _, corr = line.partition(" #")
        c = {"corr": int(corr)} if corr.isdigit() else {}
        self.log.append(cmd)
        if cmd == "SHOW":  # ohne mac: der Stand-PC legt keine Konfigurationssicherung an
            self.send({"type": "config", "lane": LANE, "paper_auto": self.paper_auto, "paper_feed_mm": 50.0,
                       "raw_log": self.raw_log, **c})
        elif cmd.startswith("SET PAPERAUTO=") or cmd.startswith("SET RAWLOG="):
            k, v = cmd[4:].split("=")
            setattr(self, "paper_auto" if k == "PAPERAUTO" else "raw_log", int(v))
            self.send({"type": "ok", "set": k.lower(), "value": int(v), **c})
        elif cmd == "ACTION TARGETCHANGE":
            self.send({"type": "ok", "action": "targetchange", "state": "started" if self.paper_auto else "skipped", **c})
        elif cmd.startswith("TESTSHOOT"):
            if self.fail:
                self.send({"type": "error", "msg": self.fail, **c})
                return
            parts = cmd.split()
            z = float(parts[1]) if len(parts) > 1 else 25.0
            import random
            tx, ty = random.randint(-int(z * 1000), int(z * 1000)), random.randint(-int(z * 1000), int(z * 1000))
            self.send({"type": "ok", "cmd": "testshoot", "z_mm": z, "target_x_um": tx, "target_y_um": ty, **c})
            time.sleep(0.01)  # Sammelfenster
            self.shot(tx, ty, True)
        elif cmd == "PING":
            self.send({"type": "pong", **c})
        elif cmd == "STATUS":
            self.send({"type": "status", "version": "4.27.0", "mac": "E2:E0:00:00:00:04", "lane": LANE, **c})
        else:
            self.send({"type": "error", "msg": "e2e-nachbau: " + cmd.split(" ")[0], **c})

    def close(self):
        self.stop = True
        try:
            self.sock.close()
        except OSError:
            pass


def counts(sid):
    r = q(f"""SELECT COUNT(*) FILTER (WHERE status='valid' AND synthetic),
                     COUNT(*) FILTER (WHERE status='valid' AND NOT synthetic),
                     COUNT(*) FILTER (WHERE status='rejected' AND synthetic AND reject_reason LIKE '%Entwicklermodus%')
              FROM shots WHERE session_id='{sid}'""")
    return tuple(int(x) for x in r.split("|"))


def dev_mode(api, on):
    api.put("/api/settings/standpc-dev-mode", {"enabled": on})
    wait_lane(LANE, lambda s: bool(s.get("dev_mode")) == on, 15)


def run(api, rep, sh, fake):
    disc = discipline_id("LG-20")
    api.post(f"/api/lanes/{LANE}/assign", {"shooter_id": sh[0]["id"], "discipline_id": disc})
    wait_shooter(LANE, sh[0]["name"], 20)
    sid = lane_session(LANE)

    # T1
    dev_mode(api, True)
    ok = 0
    for _ in range(3):
        r = sp_post(LANE, "/dev/testshoot", {"z_mm": 5})
        s = r.get("shot") or {}
        if (s.get("synthetic") and not s.get("rejected")
                and abs(s.get("x_mm", 99) * 1000 - r["target_x_um"]) < 1 and s.get("ring", 0) > 0):
            ok += 1
        time.sleep(0.15)
    rep.check("T1 /dev/testshoot liefert Lage und Schuss", ok == 3, f"{ok}/3")
    shoot(LANE, 1)
    time.sleep(1.5)
    c = counts(sid)
    rep.check("T1 Testschuesse zaehlen, in der DB als synthetic markiert (inkl. Klick-Schuss)", c[0] == 4 and c[1] == 0, f"synthetic gueltig={c[0]}, echt={c[1]}")

    # T2
    dev_mode(api, False)
    try:
        sp_post(LANE, "/dev/testshoot", {})
        rep.check("T2 /dev/testshoot ohne Entwicklermodus gesperrt", False, "keine Sperre")
    except ApiError as e:
        rep.check("T2 /dev/testshoot ohne Entwicklermodus gesperrt", e.code == 403, str(e.code))
    fake.shot(1000, 1000, True)  # z.B. TESTSHOOT von der USB-Konsole
    time.sleep(1.5)
    c2 = counts(sid)
    rep.check("T2 Testschuss ohne Entwicklermodus verworfen gespeichert", c2[0] == 4 and c2[2] == 1, f"verworfen={c2[2]}, gueltig={c2[0]}")

    # T3
    fake.shot(-500, 300, False)
    time.sleep(1.5)
    c3 = counts(sid)
    rep.check("T3 echter Schuss zaehlt, synthetic=false", c3[1] == 1, f"echt gueltig={c3[1]}")

    # T4
    dev_mode(api, True)
    fake.fail = "debounce active"
    try:
        sp_post(LANE, "/dev/testshoot", {})
        rep.check("T4 Firmware-Fehler wird durchgereicht", False, "kein Fehler")
    except ApiError as e:
        rep.check("T4 Firmware-Fehler wird durchgereicht", e.code == 409 and "debounce" in e.msg, f"{e.code} {e.msg[:60]}")
    fake.fail = ""


def wait_for(pred, timeout=8):
    t0 = time.time()
    while time.time() - t0 < timeout:
        if pred():
            return True
        time.sleep(0.2)
    return False


def lane_info(api):
    return next(l for l in api.get("/api/lanes") if l["lane_no"] == LANE)


def run_paper(api, rep, fake):
    disc = discipline_id("LG-20")
    # V5 zuerst: ohne Option
    fake.log.clear()
    api.post(f"/api/lanes/{LANE}/assign-maintenance", {"discipline_id": disc})
    wait_lane(LANE, lambda s: bool(s.get("shooter")), 15)
    time.sleep(4)
    rep.check("V5 Wartung ohne Option: PAPERAUTO unberuehrt", fake.paper_auto == 1 and not any(c.startswith("SET PAPERAUTO") for c in fake.log),
              f"paper_auto={fake.paper_auto}")
    try:
        api.put(f"/api/lanes/{LANE}/maintenance-paper-feed", {"paper_feed_off": True})
        api.put(f"/api/lanes/{LANE}/maintenance-paper-feed", {"paper_feed_off": False})
    except ApiError as e:
        rep.check("V5 Umschalten", False, str(e))
    fake.shot(0, 0, False)  # sonst gilt das Papier noch als frisch (kein Vorschub bei V1)
    time.sleep(1)
    free_lanes(api, [LANE])
    wait_for(lambda: fake.paper_auto == 1)

    # V1
    fake.log.clear()
    api.post(f"/api/lanes/{LANE}/assign-maintenance", {"discipline_id": disc, "paper_feed_off": True})
    ok = wait_for(lambda: fake.paper_auto == 0)
    order = [c for c in fake.log if c in ("ACTION TARGETCHANGE", "SET PAPERAUTO=0")]
    rep.check("V1 Papiervorschub abgeschaltet", ok, f"paper_auto={fake.paper_auto}")
    rep.check("V1 vorher Vorschub auf frisches Papier", order[:2] == ["ACTION TARGETCHANGE", "SET PAPERAUTO=0"], " → ".join(order))
    rep.check("V1 Standsteuerung zeigt paper_feed_off", lane_info(api).get("paper_feed_off") is True)
    rep.check("V1 Rohdaten (RAWLOG) wie bisher eingeschaltet", wait_for(lambda: fake.raw_log == 1), f"raw_log={fake.raw_log}")

    # V2
    for i in range(3):
        fake.shot(100 * i, -100 * i, False)
        time.sleep(0.2)
    time.sleep(4)
    rep.check("V2 Schuesse aendern nichts", fake.paper_auto == 0, f"paper_auto={fake.paper_auto}")
    api.put(f"/api/lanes/{LANE}/maintenance-paper-feed", {"paper_feed_off": False})
    on = wait_for(lambda: fake.paper_auto == 1, 5)
    api.put(f"/api/lanes/{LANE}/maintenance-paper-feed", {"paper_feed_off": True})
    off = wait_for(lambda: fake.paper_auto == 0, 5)
    rep.check("V2 waehrend der Wartung ein- und wieder ausgeschaltet", on and off, f"ein={on}, aus={off}")

    # V4
    try:
        Api().put(f"/api/lanes/{LANE}/maintenance-paper-feed", {"paper_feed_off": False})
        rep.check("V4 nur Admin", False, "ohne Anmeldung erlaubt")
    except ApiError as e:
        rep.check("V4 nur Admin", e.code in (401, 403), str(e.code))

    # V3
    free_lanes(api, [LANE])
    rep.check("V3 Freigeben schaltet den Vorschub wieder ein", wait_for(lambda: fake.paper_auto == 1), f"paper_auto={fake.paper_auto}")
    rep.check("V3 Rohdaten wieder aus", wait_for(lambda: fake.raw_log == 0), f"raw_log={fake.raw_log}")
    try:
        api.put(f"/api/lanes/{LANE}/maintenance-paper-feed", {"paper_feed_off": True})
        rep.check("V4 nur bei Wartungsbelegung", False, "ohne Wartung erlaubt")
    except ApiError as e:
        rep.check("V4 nur bei Wartungsbelegung", e.code == 409, str(e.code))


if __name__ == "__main__":
    api = Api().admin()
    rep = Report("Messrahmen-Nachbau: Testschüsse (T1–T4), Papiervorschub bei Wartung (V1–V5)")
    was_dev = api.get("/api/settings/standpc-dev-mode").get("enabled", False)
    free_lanes(api, [LANE])
    sh = test_shooters(api, 1)
    cfg = json.load(open(CFG))
    psk = bytes.fromhex(cfg.get("esp32_psk_hex") or "")
    port = int(cfg["tcp_listen"].rsplit(":", 1)[1])
    fake = FakeESP32(port, psk)
    try:
        fake.start()
        wait_lane(LANE, lambda s: True, 5)
        time.sleep(1)
        rep.step("Ablauf", lambda: run(api, rep, sh, fake))
        free_lanes(api, [LANE])
        rep.step("Ablauf Papiervorschub", lambda: run_paper(api, rep, fake))
    finally:
        fake.close()
        try:
            api.put("/api/settings/standpc-dev-mode", {"enabled": was_dev})
            free_lanes(api, [LANE])
        except Exception as e:
            print("Aufräumen:", e)
    rep.write(sys.argv[1] if len(sys.argv) > 1 else "report.md")
