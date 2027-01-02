"""A stand-in for the robot's web API, for testing the H Better Bot apps and page without the real S20.

It follows the same rules as the robot program (auth, one camera viewer, the drive WebSocket with its
650 ms dead-man and 16-byte limit, one drive session) and logs what a client does, especially how fast a
released button turns into "idle".

    python -I mock_robot.py [--port 18090] [--password test] [--camera-cut SECONDS]

--camera-cut ends every camera stream after that many seconds (to watch the app reconnect).
POST /mock/restart drops every token, like a restart of the robot program does.
"""
import argparse
import base64
import hashlib
import importlib.util
import io
import json
import math
import os
import random
import secrets
import shutil
import socket
import struct
import subprocess
import tempfile
import threading
import time
from email import message_from_bytes
from email.policy import HTTP
from pathlib import Path
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from PIL import Image, ImageDraw

HERE = os.path.dirname(os.path.abspath(__file__))
LOG_PATH = os.path.join(HERE, "mock_robot.log")
# HBB_SHOWCASE=<dir with light_on.jpg + light_off.jpg>: pictures for the README. The camera sends those two frames
# (by the headlight), the robot is plain "S20" and nothing on screen says test.
SHOWCASE = os.environ.get("HBB_SHOWCASE", "")
# HBB_SHOWCASE_MAP=<dir from Tools/H_ReadMapFromRobot.py>: a real robot's map, last path and runs instead of the made-up ones
SHOWCASE_MAP = os.environ.get("HBB_SHOWCASE_MAP", "")
WS_GUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

args = None
lock = threading.Lock()
tokens = set()
camera_busy = threading.Lock()
drive_busy = threading.Lock()
camera_sessions = 0
# A relay in front of the robot, like the relay kit on the user's own server: the robot's API under /relay, opened
# with the relay key (X-Relay-Key header or the robot_relay cookie); a wrong key gets an empty 404, like the kit.
# /mock/relay-key {"key": ".."} changes the key the relay accepts, /mock/offline {"on": true} cuts the robot's
# tunnel (the relay answers 502), /mock/remote-options {"camera": bool, "drive": bool} are the robot's switches.
RELAY = "/relay"
RELAY_KEY = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
relay_state = {"offline": False, "key": RELAY_KEY, "gate": False}
# /mock/gate {"on": true}: the relay's own sign-in stands in front of the robot (like the VPS relay): the API answers 401
# marked X-HWorks-Gate and a page load gets the relay's form, until the browser signs in there
remote_options = {"camera": True, "drive": True}
# test switches: answer as the robot does when its away switch is off (403) or another device holds it (409), even at home
forced = {"camera_off": False, "drive_off": False, "camera_busy": False, "drive_busy": False,
          # no_save = the robot can't write its settings files: every System change answers 500 with words
          "no_save": False,
          # no_mode = the robot refuses a new clean mode (503), as it does while its own program isn't up yet
          "no_mode": False,
          # the map: no_map = a robot that never cleaned; map_slow = the map takes 4 s; runs_fail = the history can't be read
          "no_map": False, "map_slow": False, "runs_fail": False,
          # the driver's voice: no_talk = a robot without it; talk_busy = its speaker can't be used right now;
          # talk_deaf = no answer to the sound any more, like a line that died
          "no_talk": False, "talk_busy": False, "talk_deaf": False}
# /mock/home {"off": true}: the robot's own address (no /relay) stops answering - the phone left
# the home Wi-Fi. /mock/drop-drive cuts the running RC connection (no close frame), like a dying phone line.
home_state = {"off": False}
drive_state = {"sock": None, "held_until": 0.0, "last_drive": 0.0, "idle_ended": 0.0}
# Like the robot (H_Remote.go): a fresh start is refused on the dock under 20 % and for a while after an idle end;
# a session with no drive word for "idle" seconds ends with "ended: <words>". /mock/drive-limits shortens both.
drive_limits = {"idle": 900.0, "cooldown": 16.0}
IDLE_END_TEXT = "Stopped: 15 minutes without a move."
room_order = []  # PUT /api/rooms/order, like the robot's room_order.json


def ordered_rooms():
    by_id = {r["id"]: {"id": r["id"], "name": r["name"]} for r in rooms}
    first = [by_id[i] for i in dict.fromkeys(room_order) if i in by_id]
    seen = {r["id"] for r in first}
    return first + [by_id[r["id"]] for r in rooms if r["id"] not in seen]


LAN_ONLY = ("/api/home",)  # the robot refuses all of /api/home from the relay
# The robot's own online updates (robot 1.0.3+, internal/update): --robot-update VERSION is the release on GitHub the
# robot sees, --robot-update-outcome what an install does (ok, rollback = the hook went back to the old build, gone =
# never answers again, error = the download failed, refuse = a reason before it starts, busy = one already runs,
# nointernet = checks get no answer).
robot_update = {"state": "idle", "error": "", "checkError": ""}
# /mock/camera-lag: the running camera session's frames claim to be this much older (a backed-up slow line).
camera_lag = {"session": 0, "ms": 0}
# /api/home/away (the fork's VPS tunnel agent); /mock/remote-state changes it.
remote_status = {"state": "connected", "since": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()), "server": "relay.example.org:443",
                 "runsSynced": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()), "runsSent": 2}
# the System page's settings, kept while the mock runs; changed through the same calls as on the robot
def iso(at):
    return time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(at))


using = {"camera": None, "driving": None}  # who has it right now: {"away": bool, "since": iso}
system_state = {"cloud": True, "ssh": False, "ssh_until": 0.0, "keys": [],
                "mqtt": {"broker": "", "username": "", "hasPassword": False, "baseTopic": "hbetterbot", "discoveryPrefix": "homeassistant"}}
# the robot's own settings: name, kind, value, options (a number: its most). Locked while the cloud is on.
robot_settings = {
    "auto_empty": ["Auto-Empty Dust", "toggle", 1, None], "auto_dry_after_wash": ["Auto-Dry After Wash", "toggle", 1, None],
    "dampen_mop": ["Dampen Mop First", "toggle", 0, None], "auto_resume": ["Auto-Resume After Charge", "toggle", 1, None],
    "carpet_boost": ["Carpet Boost", "toggle", 1, None], "ai_obstacle": ["AI Obstacle Avoidance", "toggle", 0, None],
    "child_lock": ["Child Lock", "toggle", 0, None],
    "smart_dust": ["Smart Dust Collection", "choice", 0, {"Normal": 0, "Fast": 1, "Super": 2}],
    "dust_freq": ["Dust Collection Frequency", "choice", 1, {"90 min": 0, "75 min": 1, "60 min": 2}],
    "dry_duration": ["Drying Duration", "choice", 4, {"2 h": 2, "3 h": 3, "4 h": 4}],
    "carpet_clean": ["Carpet Behavior", "choice", 0, {"Adapt": 0, "Avoid": 1, "Mop too": 2}],
    "ai_mode": ["AI Avoidance Mode", "choice", 1, {"Standard": 0, "Agile": 1}],
    "volume": ["Volume", "number", 60, 100]}


def shown_setting(key):
    name, kind, value, extra = robot_settings[key]
    s = {"key": key, "name": name, "kind": kind, "on": value != 0, "value": "", "number": value, "locked": system_state["cloud"]}
    if kind == "choice":
        s["options"] = [{"label": label, "value": v} for label, v in extra.items()]
        s["value"] = next(label for label, v in extra.items() if v == value)
    elif kind == "number":
        s["max"] = extra
    return s


# --- the simulated robot ---
robot = {
    "state": "docked", "battery": 87, "charging": True, "docked": True, "errorCode": 0,
    "x": 0.4, "y": 0.4, "heading": 0.0, "command": "idle", "quiet": False,
}
mode = {"type": "sweep_mop", "suction": 2, "water": 1, "passes": 1, "passesMax": 5}
# Custom passes (3 - 5) like the robot: the plan of a clean in progress as /api/status reports it, and the note about
# one that stopped early. /mock/passes {"plan": {...} or null, "note": ".."} sets what the state shows (the mock never runs the passes itself).
passes_state = {"plan": None, "note": ""}
# The robot's pump table as the real fork reports it (tuned = the extra levels installed: Very high + Custom).
# --stock-pump = the vendor table. PUMP_TUNED[5] is the Custom level and changes with PUT /api/water/custom.
PUMP_TUNED = [(0, 0), (200, 40000), (200, 30000), (200, 10000), (200, 8000), (200, 6000)]
PUMP_STOCK = [(0, 0), (200, 40000), (200, 30000), (200, 50000), (200, 40000), (1200, 6000)]
pump = {"tuned": True}
WATER_LABELS = {1: "Low", 2: "Medium", 3: "High", 4: "Very high", 5: "Custom"}
WATER_MODEL = {"squirtUnits": 1.0, "openUnitsPerSecond": 0.84, "tankUnits": 77.0}


def tank_minutes(on, off):
    per_minute = 60000 / (on + off) * (WATER_MODEL["squirtUnits"] + WATER_MODEL["openUnitsPerSecond"] * on / 1000)
    return WATER_MODEL["tankUnits"] / per_minute


CUSTOM_LIMITS = {**WATER_MODEL, "minOnMs": 100, "maxOnMs": 1000, "minOffMs": 6000, "maxOffMs": 60000,
                 "minTankMinutes": tank_minutes(200, 6000)}


def water_json():
    table = PUMP_TUNED if pump["tuned"] else PUMP_STOCK
    top = 5 if pump["tuned"] else 3
    custom = {**CUSTOM_LIMITS, "level": 5 if pump["tuned"] else 0,
              "onMs": PUMP_TUNED[5][0] if pump["tuned"] else 0, "offMs": PUMP_TUNED[5][1] if pump["tuned"] else 0}
    return {"tuned": pump["tuned"], "custom": custom, "levels": [
        {"level": i, "label": WATER_LABELS[i], "onMs": table[i][0], "offMs": table[i][1]} for i in range(1, top + 1)]}


def water_refusal():
    """The real robot changes its pump table only while it rests on the dock."""
    if not (robot["docked"] and robot["state"] == "docked"):
        return {"title": "Dock the robot first: the water settings can only change while it rests on the dock.", "status": 409}
    return None
# test switch for the area lock: "ok" starts a run, "refuse" answers 400, "ignore" answers ok and never starts
area_mode = "ok"
track = []
track_actions = []  # one per point, like the robot: 2 = cleaning lines, 5 = heading home
task = {"started": 0}


def sample_run(start_ms, x0, y0, w, h, minutes, water):
    # An area run like the real robot's: drive there (3), edge lap (1), back-and-forth lines (2), home (5).
    pts, acts = [0.4, 0.4, x0, y0], [3, 3]
    for cx, cy in ((x0 + w, y0), (x0 + w, y0 + h), (x0, y0 + h), (x0, y0)):
        pts += [cx, cy]; acts.append(1)
    y, left = y0 + 0.15, True
    while y < y0 + h - 0.1:
        pts += [x0 + 0.15 if left else x0 + w - 0.15, y, x0 + w - 0.15 if left else x0 + 0.15, y]; acts += [2, 2]
        y += 0.25; left = not left
    pts += [0.4, 0.4]; acts.append(5)
    return {"id": f"switchbot_s20-{start_ms}", "device": "switchbot_s20", "mapId": "mock-map-1", "started": start_ms,
            "ended": start_ms + minutes * 60000, "seconds": minutes * 60, "areaM2": round(w * h * 1.15, 1),
            "mode": {"type": "sweep_mop", "suction": 4, "water": water, "times": 1}, "points": pts, "actions": acts}


_now = int(time.time() * 1000)
runs = [sample_run(_now - 2 * 3600_000, 1.0, 1.0, 1.8, 1.0, 3, 5), sample_run(_now - 26 * 3600_000, 5.4, 0.6, 2.0, 2.5, 9, 3)]
rooms = [
    {"id": "1", "name": "Living room", "colorType": 0, "graph": [], "geometry": [0.0, 0.0, 5.0, 0.0, 5.0, 4.0, 0.0, 4.0], "floor": "wood_floor_h"},
    {"id": "2", "name": "Kitchen", "colorType": 1, "graph": [], "geometry": [5.0, 0.0, 8.0, 0.0, 8.0, 4.0, 5.0, 4.0], "floor": "ceramic"},
    {"id": "3", "name": "Bedroom", "colorType": 2, "graph": [], "geometry": [0.0, 4.0, 4.0, 4.0, 4.0, 7.0, 0.0, 7.0], "floor": "wood_floor_v"},
    {"id": "4", "name": "Bathroom", "colorType": 3, "graph": [], "geometry": [4.0, 4.0, 8.0, 4.0, 8.0, 7.0, 4.0, 7.0], "floor": "tatami"},
]
zones = [
    {"id": "z1", "name": "", "kind": "no_go", "geometry": [6.5, 2.8, 7.6, 2.8, 7.6, 3.7, 6.5, 3.7]},
    {"id": "z2", "name": "Carpet", "kind": "carpet", "geometry": [1.5, 1.2, 3.2, 1.2, 3.2, 2.6, 1.5, 2.6]},
    {"id": "z3", "name": "", "kind": "base", "geometry": [0.4, 0.4, 0.0]},
    # A rotated no-mop zone, like one drawn in the official app: the app must not reshape it.
    {"id": "z4", "name": "", "kind": "no_mop", "geometry": [6.0, 5.0, 7.0, 5.5, 6.6, 6.4, 5.6, 5.9]},
]
RES, OX, OY, W, H = 0.05, -0.5, -0.5, 180, 160


def log(line):
    stamp = time.strftime("%H:%M:%S") + ".%03d" % (int(time.time() * 1000) % 1000)
    text = f"{stamp} {line}"
    print(text, flush=True)
    with open(LOG_PATH, "a", encoding="utf-8") as f:
        f.write(text + "\n")


def map_png():
    # Occupancy grid in the usual values: 254 free, 0 wall, 205 unknown.
    img = Image.new("L", (W, H), 205)
    d = ImageDraw.Draw(img)

    def px(x, y):
        return (x - OX) / RES, H - (y - OY) / RES

    d.rectangle([px(0, 7)[0], px(0, 7)[1], px(8, 0)[0], px(8, 0)[1]], fill=254)
    for a, b in [((0, 0), (8, 0)), ((8, 0), (8, 7)), ((8, 7), (0, 7)), ((0, 7), (0, 0)),
                 ((5, 0), (5, 2.8)), ((0, 4), (1.6, 4)), ((2.6, 4), (6, 4)), ((7, 4), (8, 4)), ((4, 4), (4, 7))]:
        d.line([px(*a), px(*b)], fill=0, width=3)
    buf = io.BytesIO()
    img.save(buf, "PNG")
    return "data:image/png;base64," + base64.b64encode(buf.getvalue()).decode()


MAP_PNG = None


def simulate():
    # Moves the robot: cleaning wanders, driving follows the commands, returning heads for the dock.
    last = time.time()
    while True:
        time.sleep(0.1)
        now = time.time()
        dt, last = now - last, now
        with lock:
            st = robot["state"]
            cmd = robot["command"]
            if cmd == "forward":
                robot["x"] += math.cos(robot["heading"]) * 0.25 * dt
                robot["y"] += math.sin(robot["heading"]) * 0.25 * dt
            elif cmd == "left":
                robot["heading"] += 1.2 * dt
            elif cmd == "right":
                robot["heading"] -= 1.2 * dt
            elif st == "cleaning":
                robot["heading"] += random.uniform(-0.6, 0.6) * dt
                nx = robot["x"] + math.cos(robot["heading"]) * 0.3 * dt
                ny = robot["y"] + math.sin(robot["heading"]) * 0.3 * dt
                if 0.3 < nx < 7.7 and 0.3 < ny < 6.7:
                    robot["x"], robot["y"] = nx, ny
                else:
                    robot["heading"] += math.pi * 0.7
                robot["battery"] = max(5, robot["battery"] - 0.02)
            elif st == "returning":
                dx, dy = 0.4 - robot["x"], 0.4 - robot["y"]
                dist = math.hypot(dx, dy)
                if dist < 0.05:
                    robot.update(state="docked", docked=True, charging=True)
                else:
                    step = min(dist, 0.35 * dt)
                    robot["x"] += dx / dist * step
                    robot["y"] += dy / dist * step
            if robot["charging"]:
                robot["battery"] = min(100, robot["battery"] + 0.05)
            if st in ("cleaning", "returning") or cmd != "idle":
                if not track or math.hypot(track[-2] - robot["x"], track[-1] - robot["y"]) > 0.05:
                    track.extend([round(robot["x"], 3), round(robot["y"], 3)])
                    track_actions.append(5 if st == "returning" else 2)


def camera_frame(n, started):
    if SHOWCASE:
        with lock:
            on = bool(robot.get("light"))
        return Path(SHOWCASE, "light_on.jpg" if on else "light_off.jpg").read_bytes()
    img = Image.new("RGB", (640, 480), (24, 30, 38))
    d = ImageDraw.Draw(img)
    for i in range(12):  # a floor grid in perspective, sliding when the robot drives
        with lock:
            phase = (robot["x"] + robot["y"]) * 40 % 40
        y = 260 + i * i * 2 + phase * (i / 12)
        d.line([(0, y), (640, y)], fill=(48, 60, 74), width=2)
    with lock:
        shift = int((robot["heading"] * 180 / math.pi) * 4) % 640
        cmd, st = robot["command"], robot["state"]
    for k in range(-1, 9):
        x = (k * 80 + shift) % 720 - 40
        d.line([(320, 240), (x, 480)], fill=(40, 52, 66), width=2)
    d.rectangle([0, 0, 640, 40], fill=(0, 0, 0))
    d.text((12, 12), f"MOCK S20 CAMERA   frame {n}   {time.time() - started:6.1f} s   {time.strftime('%H:%M:%S')}", fill=(230, 237, 243))
    d.text((12, 440), f"state: {st}   drive: {cmd}", fill=(76, 141, 255))
    buf = io.BytesIO()
    img.save(buf, "JPEG", quality=70)
    return buf.getvalue()


# The robot's signature rule (server/internal/software/H_Signature.go), with its sentences: only a program its release's
# signed SHA256SUMS names, never older than its own version.
RELEASE_KEY = Path(__file__).resolve().parents[2] / "H_BetterBotWindows" / "Assets" / "H_ReleaseSigning.pub.pem"


def form_parts(raw, content_type):
    msg = message_from_bytes(b"Content-Type: " + content_type.encode() + b"\r\n\r\n" + raw, policy=HTTP)
    return {p.get_param("name", header="content-disposition"): p.get_payload(decode=True) or b"" for p in msg.iter_parts()}


def version_numbers(v):
    try:
        return [int(x) for x in v.strip().lstrip("v").split("-")[0].split(".")]
    except ValueError:
        return None


def signed_refusal(parts, running):
    sums, sig, binary, web = (parts.get(k, b"") for k in ("sums", "sig", "binary", "web"))
    if not sums or not sig:
        return "This build isn't signed by H Better Bot, so the robot doesn't install it. Use the files of a release.", ""
    ossl = shutil.which("openssl") or "C:/Program Files/Git/mingw64/bin/openssl.exe"
    with tempfile.TemporaryDirectory() as d:
        Path(d, "SHA256SUMS").write_bytes(sums)
        Path(d, "SHA256SUMS.sig").write_bytes(sig)
        r = subprocess.run([ossl, "dgst", "-sha256", "-verify", str(RELEASE_KEY), "-signature", str(Path(d, "SHA256SUMS.sig")),
                            str(Path(d, "SHA256SUMS"))], capture_output=True, text=True)
    if r.returncode != 0:
        return "The signature doesn't match H Better Bot's key, so the robot doesn't install this build.", ""
    listed = {}
    for line in sums.decode("utf-8", "replace").splitlines():
        f = line.split()
        if len(f) == 2:
            listed[f[1].lstrip("*")] = f[0].lower()
    have = hashlib.sha256(binary).hexdigest()
    found = {n[len("H_BetterBotRobot-"):-len("-linux-arm64")] for n, h in listed.items()
             if n.startswith("H_BetterBotRobot-") and n.endswith("-linux-arm64") and h == have}
    if not found:
        return "This program isn't the one the signed release lists, so the robot doesn't install it.", ""
    if len(found) > 1:
        return "The signed release lists this program under two versions, so the robot doesn't install it.", ""
    version = found.pop()
    if version_numbers(version) is None:
        return f"The signed release has no version number the robot can read ({version!r}).", ""
    if web and listed.get(f"H_BetterBotRobot-{version}-web.tar.gz") != hashlib.sha256(web).hexdigest():
        return "The page files aren't the ones the signed release lists, so the robot doesn't install them.", ""
    a, b = version_numbers(running), version_numbers(version)
    if a is not None:
        a, b = a + [0] * (len(b) - len(a)), b + [0] * (len(a) - len(b))
    if a is not None and a > b:
        return f"This robot runs {running}, which is newer than {version}. It doesn't go back to an older version.", ""
    return "", version


def update_status():
    # GET /api/software as the robot answers it (internal/update.Status)
    online = bool(args.robot_update)
    latest = ("v" + args.robot_update.lstrip("v")) if online else ""
    a, b = version_numbers(latest or "0"), version_numbers(robot_build["version"])
    newer = bool(a and b) and a + [0] * (len(b) - len(a)) > b + [0] * (len(a) - len(b))
    out = {"current": robot_build["version"], "latest": latest, "available": online and newer,
           "state": robot_update["state"], "error": robot_update["error"],
           "lastChecked": "2026-12-30T18:00:00Z" if online else "0001-01-01T00:00:00Z", "online": online,
           "checkError": robot_update["checkError"], "releaseUrl": f"https://github.com/owner/repo/releases/tag/{latest}" if online else ""}
    # the robot leaves empty texts out (omitempty), it never sends null
    return {k: v for k, v in out.items() if v is not None and not (k in ("error", "checkError", "releaseUrl") and v == "")}


# what the mock pretends to run; an upload changes it (see /api/home/software/upload)
robot_build = {"other": False, "version": "1.0.0-mock", "fresh": False, "id": "0123456789abcdef0123456789abcdef"}
# requests that carried a token or a password to the robot's own address (not through the relay): GET /mock/secrets
secrets_seen = {"home": 0}


# The robot's openapi.json: every request body and every 200 answer of /api is checked against it, so the stand-in
# can't drift from the robot. HBB_MOCK_SPEC=off turns it off, HBB_MOCK_SPEC=<file> points at another spec.
class SpecRefusal(Exception):
    pass


def load_spec():
    choice = os.environ.get("HBB_MOCK_SPEC", "")
    if choice == "off":
        return None
    here = Path(__file__).resolve().parent
    loader = importlib.util.spec_from_file_location("H_ApiSpec", here / "H_ApiSpec.py")
    module = importlib.util.module_from_spec(loader)
    loader.loader.exec_module(module)
    for f in ([Path(choice)] if choice else [here.parents[1] / "robot" / "server" / "openapi.json",
                                             here.parents[1] / "H_BetterBotRobot" / "server" / "openapi.json"]):
        if f.is_file():
            return module.ApiSpec(f)
    return None


SPEC = None
spec_problems = []
OUTSIDE_SPEC = ("/api/camera/live", "/api/drive", "/api/drive/talk", "/api/home/software/upload")


spec_lock = threading.Lock()  # its own: answers are often sent while the state lock is held


def spec_problem(line):
    log("SPEC " + line)
    with spec_lock:
        spec_problems.append(line)


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    server_version = "MockRobot/1.0"

    def log_message(self, fmt, *a):
        path = self.path.split("?")[0]
        if path not in ("/api/status", "/api/map/trail"):
            log(f"HTTP {self.command} {path} -> {a[1] if len(a) > 1 else ''}")

    # --- helpers ---
    def send_token(self, token):
        # like the robot's signIn: the token in the answer for the apps, and the session cookie for the page
        body = json.dumps({"token": token}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Set-Cookie", f"hbb_session={token}; Path=/; HttpOnly; SameSite=Strict")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def send_json(self, obj, status=200):
        path = self.path.split("?")[0]
        op = SPEC.find(self.command, path) if SPEC and status == 200 and path.startswith("/api/") else None
        if op and op.answer_schema:
            wrong = SPEC.problems(op.answer_schema, obj)
            if wrong:
                spec_problem(f"answer {self.command} {path}: {'; '.join(wrong[:5])}")
                obj, status = {"error": "the stand-in's answer breaks the spec: " + "; ".join(wrong[:5])}, 500
        body = json.dumps(obj).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def send_text(self, text, status):
        body = text.encode()
        self.send_response(status)
        self.send_header("Content-Type", "text/plain; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def body(self):
        n = int(self.headers.get("Content-Length") or 0)
        raw = self.rfile.read(n) if n else b""
        value = json.loads(raw) if raw.strip() else {}
        path = self.path.split("?")[0]
        if SPEC and path.startswith("/api/") and not path.startswith(OUTSIDE_SPEC):
            op = SPEC.find(self.command, path)
            if op is None:
                spec_problem(f"request {self.command} {path}: not in the spec")
                raise SpecRefusal(f"{self.command} {path} is not in the robot's API")
            if op.request_schema and raw.strip():
                wrong = SPEC.problems(op.request_schema, value)
                if wrong:
                    spec_problem(f"request {self.command} {path}: {'; '.join(wrong[:5])}")
                    raise SpecRefusal("cannot decode request body: " + "; ".join(wrong[:5]))
        return value

    def guarded(self, handler):
        if robot_build["other"] and self.path.startswith("/api/"):
            # a robot with other software on :8080: none of our routes is there (a password or token sent here still counts)
            if self.headers.get("Authorization") or "/session/" in self.path or "/password" in self.path:
                secrets_seen["home"] += 1
            return self.send_text("404 page not found", 404)
        try:
            handler()
        except SpecRefusal as e:
            self.send_json({"error": str(e)}, 400)

    def site_file(self, path):
        # the robot's real web page (a vite build): /remote -> remote.html, unknown paths -> index.html like the robot
        root = Path(args.site).resolve()
        name = path.lstrip("/") or "index.html"
        f = (root / name).resolve()
        if f.is_dir() or not f.exists():
            f = (root / (name + ".html")).resolve()
        if root not in f.parents or not f.is_file():
            f = root / "index.html"
        body = f.read_bytes()
        kind = {".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".json": "application/json",
                ".png": "image/png", ".woff2": "font/woff2"}.get(f.suffix, "application/octet-stream")
        self.send_response(200)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def authed(self):
        auth = self.headers.get("Authorization", "")
        token = auth[7:] if auth.startswith("Bearer ") else ""
        cookie = "; " + self.headers.get("Cookie", "")
        if not token and "; hbb_session=" in cookie:
            token = cookie.split("; hbb_session=", 1)[1].split(";")[0]
        with lock:
            ok = token in tokens
            if token and not self.via_relay:
                secrets_seen["home"] += 1
        if not ok:
            self.send_text('{"error":"authentication required"}' if not token else '{"error":"invalid or expired token"}', 401)
        return ok

    def relay(self):
        """The relay: True = answered here; otherwise self.path is the robot's own path."""
        self.via_relay = False  # one handler serves a whole keep-alive connection
        path = self.path.split("?")[0]
        if not path.startswith(RELAY + "/"):
            if home_state["off"] and path.startswith("/api/"):
                self.close_connection = True
                try:
                    self.connection.shutdown(socket.SHUT_RDWR)
                except OSError:
                    pass
                return True
            return False
        rest = path[len(RELAY):]
        cookie = "; " + self.headers.get("Cookie", "")
        key = self.headers.get("X-Relay-Key", "") or (cookie.split("; robot_relay=", 1)[1].split(";")[0] if "; robot_relay=" in cookie else "")
        if key != relay_state["key"]:
            log("RELAY key refused")
            self.send_response(404)
            self.send_header("Content-Length", "0")
            self.end_headers()
            return True
        if relay_state["gate"]:
            if rest.startswith("/api/"):
                body = b'{"error": "sign in to the relay first"}'
                self.send_response(401)
                self.send_header("X-HWorks-Gate", "1")
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)
                return True
            return self.send_text("relay sign-in", 200) or True
        if relay_state["offline"]:
            self.send_response(502)
            self.send_header("Content-Length", "0")
            self.end_headers()
            return True
        # like the robot's own guard: /api/home answers only at home, camera and driving follow the System switches
        if any(rest == p or rest.startswith(p + "/") for p in LAN_ONLY):
            log(f"RELAY refused {rest}: home only")
            return self.send_json({"error": "only on the home network"}, 403) or True
        if rest.startswith("/api/camera") and not remote_options["camera"]:
            return self.send_json({"error": "the camera is off for access from outside the home (System page, at home)"}, 403) or True
        if (rest == "/api/drive" or rest.startswith("/api/drive/")) and not remote_options["drive"]:
            return self.send_json({"error": "driving is off for access from outside the home (System page, at home)"}, 403) or True
        self.path = self.path[len(RELAY):]
        self.via_relay = True
        return False

    def github(self, path):
        # a stand-in for GitHub releases (--gh-release): the latest release with the app's APK and SHA256SUMS,
        # links built from the Host the client used (10.0.2.2 on the emulator)
        v = args.gh_release
        apk_name = f"H_BetterBot-{v}.apk"
        apk = open(args.gh_apk, "rb").read() if args.gh_apk else b"not a real apk"
        # --gh-bad-sum: the checksum of something else, the app must refuse the download
        digest = hashlib.sha256(apk + b"not it" if args.gh_bad_sum else apk).hexdigest()
        sums = f"{digest}  {apk_name}\n".encode()
        base = f"http://{self.headers.get('Host')}/gh"
        if path.endswith("/releases/latest"):
            log(f"GITHUB latest -> v{v}")
            return self.send_json({
                "tag_name": f"v{v}", "html_url": f"{base}/release", "published_at": "2026-12-29T20:00:00Z",
                "body": "- Custom water: set how long the pump runs and how often\n- The map shows the cleaned path live\n- Fixes for signing in through a relay",
                "assets": [{"name": apk_name, "size": len(apk), "browser_download_url": f"{base}/{apk_name}"},
                           {"name": "SHA256SUMS", "size": len(sums), "browser_download_url": f"{base}/SHA256SUMS"}]})
        body = apk if path == f"/gh/{apk_name}" else sums if path == "/gh/SHA256SUMS" else None
        if body is None:
            return self.send_text("not found", 404)
        log(f"GITHUB download {path} ({len(body)} bytes)")
        self.send_response(200)
        self.send_header("Content-Type", "application/octet-stream")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        if args.gh_slow and body is apk:
            # --gh-slow: the APK in 40 parts over that many seconds, so the download screens can be looked at
            step = max(1, len(body) // 40)
            for i in range(0, len(body), step):
                try:
                    self.wfile.write(body[i:i + step])
                    self.wfile.flush()
                except (BrokenPipeError, ConnectionResetError, ConnectionAbortedError):
                    log(f"GITHUB download cut off by the app after {i} bytes")
                    return
                time.sleep(args.gh_slow / 40)
        else:
            self.wfile.write(body)

    # --- routes ---
    def do_GET(self):
        self.guarded(self.on_get)

    def do_POST(self):
        self.guarded(self.on_post)

    def do_PUT(self):
        self.guarded(self.on_put)

    def on_get(self):
        if self.relay():
            return
        path = self.path.split("?")[0]
        if args.gh_release and (path.endswith("/releases/latest") or path.startswith("/gh/")):
            return self.github(path)
        if path == "/api/robot":
            status = {"needsPassword": robot_build["fresh"], "product": "H Better Bot", "version": robot_build["version"],
                      "ready": True}
            if robot_build["id"]:
                status["robotId"] = robot_build["id"]
            return self.send_json(status)
        if path == "/mock/secrets":
            return self.send_json(secrets_seen)
        if path == "/mock/spec-problems":
            with lock:
                return self.send_json(list(spec_problems))
        if not path.startswith("/api/"):
            if args.site:
                return self.site_file(path)
            return self.send_text("mock robot", 200)
        if not self.authed():
            return
        if path == "/api/session":
            return self.send_json({"signedIn": True})
        if path == "/api/status":
            with lock:
                return self.send_json({
                    "robotName": "S20" if SHOWCASE else "S20 (mock)", "state": robot["state"], "battery": int(robot["battery"]),
                    "suction": ["Quiet", "Standard", "Strong", "Max"][mode["suction"] - 1], "workingStatus": 0, "errorCode": robot["errorCode"],
                    "charging": robot["charging"], "docked": robot["docked"], "cloudConnected": system_state["cloud"], "canBypass": True, "canTalk": not forced["no_talk"],
                    **({"problems": robot["problems"]} if robot.get("problems") else {}),
                    "runState": {"docked": "Charging", "cleaning": "Cleaning", "paused": "Paused", "returning": "GoHome", "idle": "Sleeping", "error": "Error"}[robot["state"]],
                    **({"passes": passes_state["plan"]} if passes_state["plan"] else {}),
                    **({"passesNote": passes_state["note"]} if passes_state["note"] and not passes_state["plan"] else {}),
                })
        if path == "/api/rooms":
            return self.send_json(ordered_rooms())
        if path == "/api/mode":
            with lock:
                return self.send_json(dict(mode))
        if path == "/api/water":
            return self.send_json(water_json())
        if path == "/api/map":
            if forced["map_slow"]:
                time.sleep(4)
            if forced["no_map"]:
                return self.send_json({"title": "No map yet", "status": 404, "detail": "No map yet. The robot makes it on its first clean."}, 404)
            return self.send_json({"uuid": "mock-map-1", "resolution": RES, "originX": OX, "originY": OY, "width": W, "height": H,
                                   "imagePng": MAP_PNG, "rooms": rooms, "zones": zones})
        if path == "/api/map/trail":
            with lock:
                running = robot["state"] in ("cleaning", "returning", "paused")
                # a run that just started has no points yet but is running all the same
                if track or running:
                    return self.send_json({"points": list(track), "actions": list(track_actions), "running": running,
                                           "runId": f"switchbot_s20-{task['started']}", "started": task["started"],
                                           "seconds": int((time.time() * 1000 - task["started"]) / 1000) if task["started"] else 0})
                last = runs[0] if runs else None
                if last:
                    return self.send_json({"points": last["points"], "actions": last["actions"], "running": False,
                                           "runId": last["id"], "started": last["started"], "seconds": last["seconds"]})
                return self.send_json({"points": [], "actions": [], "running": False})
        if path == "/api/robot/settings":
            return self.send_json([shown_setting(k) for k in robot_settings])
        if path == "/api/software":
            return self.send_json(update_status())
        if path == "/api/home/away/link":
            # like the robot: the home address is the one this request came in on; the relay only when one is set up
            from urllib.parse import urlencode
            home = "http://" + ("192.168.1.50:8080" if SHOWCASE else self.headers.get("Host", f"127.0.0.1:{args.port}"))
            q = {"v": "1", "name": "S20", "home": home}
            if relay_state.get("linked", True):
                q.update({"remote": "https://relay.example.org" if SHOWCASE else home + RELAY, "key": relay_state["key"]})
            return self.send_json({"link": "hbetterbot://connect?" + urlencode(q), "name": "S20", "home": home,
                                   "remote": q.get("remote", "")})
        if path == "/api/home/away/options":
            return self.send_json(dict(remote_options))
        if path == "/api/home/away":
            with lock:
                return self.send_json(dict(remote_status))
        if path == "/api/home/cloud":
            return self.send_json({"enabled": system_state["cloud"], "connected": True, "bound": True})
        if path == "/api/home/ssh":
            until = {"until": iso(system_state["ssh_until"])} if system_state["ssh"] else {}
            return self.send_json({"enabled": system_state["ssh"], "keys": list(system_state["keys"])} | until)
        if path == "/api/home/in-use":
            return self.send_json({k: v for k, v in using.items() if v})
        if path == "/api/home/mqtt":
            return self.send_json({**system_state["mqtt"], "connected": bool(system_state["mqtt"]["broker"])})
        if path == "/api/history":
            if forced["runs_fail"]:
                return self.send_json({"title": "Internal Server Error", "status": 500, "detail": "read runs: input/output error"}, 500)
            # the list is summaries: the robot sends the path keys empty (null), GET /api/history/{id} has them
            return self.send_json([{**r, "points": None, "actions": None} for r in runs])
        if path.startswith("/api/history/"):
            rid = path.rsplit("/", 1)[1]
            for r in runs:
                if r["id"] == rid:
                    return self.send_json(r)
            return self.send_json({"title": "no such run", "status": 404}, 404)
        if path == "/api/camera/live":
            return self.camera()
        if path == "/api/drive":
            return self.drive()
        if path == "/api/drive/talk":
            return self.talk()
        self.send_text("404 page not found", 404)

    def on_post(self):
        if self.relay():
            return
        path = self.path.split("?")[0]
        if path == "/api/home/password/first":
            # a robot fresh from the USB install: the first password, once, at least 8 characters (like the robot)
            pw = self.body().get("password") or ""
            if not robot_build["fresh"]:
                return self.send_json({"title": "already configured", "status": 400}, 400)
            if len(pw) < 8:
                return self.send_json({"title": "password must be at least 8 characters", "status": 400}, 400)
            args.password = pw
            robot_build["fresh"] = False
            log("SETUP first password set")
            token = secrets.token_urlsafe(24)
            with lock:
                tokens.add(token)
            return self.send_token(token)
        if path == "/api/session/start":
            if not self.via_relay:
                with lock:
                    secrets_seen["home"] += 1
            if self.body().get("password") != args.password:
                log("LOGIN refused (wrong password)")
                return self.send_json({"title": "incorrect password", "status": 401}, 401)
            token = secrets.token_urlsafe(24)
            with lock:
                tokens.add(token)
            log("LOGIN ok")
            return self.send_token(token)
        anywhere = path in ("/api/software/check", "/api/software/install")
        if anywhere and (version_numbers(robot_build["version"]) or [0]) < [1, 7]:
            return self.send_text("404 page not found", 404)  # a robot before 1.7.0 takes its updates at home only
        if anywhere or path in ("/api/home/software/check", "/api/home/software/install"):
            if not self.authed():
                return
            online = update_status()["online"]
            if not online:
                t = "This robot's H Better Bot doesn't update online. Install updates from the Windows app."
                return self.send_json({"title": t, "detail": t, "status": 403}, 403)
            outcome = args.robot_update_outcome
            if path.endswith("/check"):
                robot_update["checkError"] = "The robot couldn't reach GitHub to look for updates." if outcome == "nointernet" else ""
                log(f"UPDATE check -> {update_status()['latest']} available={update_status()['available']}")
                return self.send_json(update_status())
            why = ""
            if robot_update["state"] == "applying" or outcome == "busy":
                why = "An update is already being installed. Wait a minute, then look again."
            elif robot["state"] in ("cleaning", "returning", "paused"):
                why = "The robot is cleaning. Update when it is back on its dock."
            elif not robot["docked"]:
                why = "Put the robot on its dock first: H Better Bot restarts during the update."
            elif robot["battery"] < 20 or outcome == "refuse":
                b = int(robot["battery"]) if robot["battery"] < 20 else 12
                why = f"The battery is at {b}%. Let it charge to 20% first."
            if why:
                log(f"UPDATE apply refused: {why}")
                return self.send_json({"title": why, "detail": why, "status": 409}, 409)
            robot_update.update(state="applying", error="")
            log(f"UPDATE apply -> installing {update_status()['latest']} (outcome {outcome})")
            self.send_json(update_status())

            def install():
                time.sleep(3)  # the download
                if outcome == "error":
                    robot_update.update(state="error", error="The robot couldn't download the update. Check its internet and try again.")
                    log("UPDATE failed before the switch (download)")
                    return
                home_state["off"] = relay_state["offline"] = True
                log("UPDATE restarting")
                time.sleep(8)
                if outcome == "gone":
                    log("UPDATE the robot never came back (mock: stays off)")
                    return
                if outcome == "ok":
                    robot_build.update(version=args.robot_update.lstrip("v"))
                # the real robot signs its tokens with a key made at every start: the restart ends every sign-in
                with lock:
                    tokens.clear()
                robot_update.update(state="idle", error="")
                home_state["off"] = relay_state["offline"] = False
                log(f"UPDATE back as H Better Bot {robot_build['version']}" + (" (rolled back)" if outcome == "rollback" else ""))
            threading.Thread(target=install, daemon=True).start()
            return
        if path == "/api/home/software/upload":
            # like the robot's manual upload: multipart "binary" (+ optional "web"); then it restarts into the new build
            if not self.authed():
                return
            n = int(self.headers.get("Content-Length") or 0)
            raw = self.rfile.read(n) if n else b""
            parts = form_parts(raw, self.headers.get("Content-Type") or "")
            if "binary" not in parts:
                return self.send_text("the upload has no 'binary' file", 400)
            sent = "yes" if parts.get("sums") and parts.get("sig") else "no"
            why, signed = signed_refusal(parts, robot_build["version"])
            if why:
                log(f"UPLOAD refused (signed list sent: {sent}): {why}")
                return self.send_text(why + "\n", 403)
            log(f"UPLOAD signature ok: H Better Bot {signed}")
            bad = args.upload_fails
            log(f"UPLOAD {n} bytes, signed list sent: {sent} -> restarting ({'comes back on the OLD build' if bad else 'new build'})")
            self.send_json({"ok": True})
            def restart():
                home_state["off"] = True
                time.sleep(6)
                if not bad:
                    robot_build.update(version=args.upload_version)
                with lock:
                    tokens.clear()
                home_state["off"] = False
                log(f"RESTARTED as H Better Bot {robot_build['version']}")
            threading.Thread(target=restart, daemon=True).start()
            return
        if path == "/api/session/end":
            return self.send_json({"ok": True})
        if path in ("/api/water/extra-levels", "/api/water/original"):
            if not self.authed():
                return
            refusal = water_refusal()
            if refusal:
                return self.send_json(refusal, 409)
            time.sleep(2)  # the robot restarts its motor driver to load the table
            with lock:
                pump["tuned"] = path.endswith("extra-levels")
                if pump["tuned"]:
                    PUMP_TUNED[5] = (200, 6000)
                elif mode["water"] > 3:
                    mode["water"] = 3
            log(f"WATER {'extra levels installed' if pump['tuned'] else 'original table back'}")
            return self.send_json(water_json())
        if path == "/mock/home":
            home_state["off"] = bool(self.body().get("off"))
            log(f"MOCK home address off = {home_state['off']}")
            return self.send_json({"ok": True})
        if path == "/mock/drop-drive":
            sock = drive_state["sock"]
            if sock:
                try:
                    sock.shutdown(socket.SHUT_RDWR)
                except OSError:
                    pass
            log("MOCK RC connection cut" if sock else "MOCK no RC connection to cut")
            return self.send_json({"ok": bool(sock)})
        if path == "/mock/relay-key":
            relay_state["key"] = self.body().get("key", RELAY_KEY)
            log("MOCK relay key changed")
            return self.send_json({"ok": True})
        if path == "/mock/remote-options":
            remote_options.update({k: bool(v) for k, v in self.body().items() if k in remote_options})
            log(f"MOCK remote options = {remote_options}")
            return self.send_json({"ok": True})
        if path == "/mock/force":
            wanted = self.body()
            forced.update({k: bool(v) for k, v in wanted.items() if k in forced})
            system_state["cloud"] = bool(wanted.get("cloud", system_state["cloud"]))  # as if switched on the robot's page
            log(f"MOCK forced = {forced}")
            return self.send_json({"ok": True})
        if path == "/mock/drive-limits":
            b = self.body()
            drive_limits.update({k: float(v) for k, v in b.items() if k in drive_limits})
            drive_state["idle_ended"] = 0.0
            log(f"MOCK drive limits = {drive_limits}")
            return self.send_json({"ok": True})
        if path == "/mock/battery":
            b = self.body()
            with lock:
                robot["battery"] = float(b.get("level", robot["battery"]))
                if b.get("docked"):
                    robot.update(state="docked", docked=True, charging=True)
                if "charging" in b:
                    robot["charging"] = bool(b["charging"])
                    if not robot["charging"] and robot["state"] == "docked":
                        robot.update(state="idle", docked=False)
            log(f"MOCK battery = {robot['battery']:.0f} %, charging = {robot['charging']}")
            return self.send_json({"ok": True})
        if path == "/mock/mqtt":
            # {"baseTopic": "house"}: a robot whose Home Assistant link uses a topic of its own
            system_state["mqtt"].update(self.body())
            log(f"MOCK mqtt = {system_state['mqtt']}")
            return self.send_json({"ok": True})
        if path == "/mock/gate":
            relay_state["gate"] = bool(self.body().get("on"))
            log(f"MOCK relay gate = {relay_state['gate']}")
            return self.send_json({"ok": True})
        if path == "/mock/offline":
            relay_state["offline"] = bool(self.body().get("on"))
            log(f"MOCK robot tunnel down = {relay_state['offline']}")
            return self.send_json({"ok": True})
        if path == "/mock/remote-state":
            b = self.body()
            with lock:
                # the robot always sends since and the sent count, zero until it has connected once
                remote_status.clear()
                remote_status.update({"since": "0001-01-01T00:00:00Z", "runsSent": 0}, **b)
            log(f"MOCK remote state = {b}")
            return self.send_json({"ok": True})
        if path == "/mock/camera-lag":
            with lock:
                camera_lag["session"], camera_lag["ms"] = camera_sessions, int(self.body().get("ms", 0))
            log(f"MOCK camera #{camera_lag['session']} frames now {camera_lag['ms']} ms late")
            return self.send_json({"ok": True, **camera_lag})
        if path == "/mock/passes":
            b = self.body()
            with lock:
                for k in ("plan", "note"):
                    if k in b:
                        passes_state[k] = b[k]
            log(f"MOCK passes = {passes_state}")
            return self.send_json({"ok": True})
        if path == "/mock/area-mode":
            global area_mode
            area_mode = self.body().get("mode", "ok")
            log(f"MOCK area mode = {area_mode}")
            return self.send_json({"ok": True, "mode": area_mode})
        if path == "/mock/error":
            # {"code": 12} = the robot reports a problem; {"code": 0} = cleared, back on the dock;
            # {"state": "paused", "problems": [{"says": .., "help": ..}]} = it stands somewhere and says why
            # (with "docked": true it says so on the dock)
            b = self.body()
            code = int(b.get("code", 0))
            with lock:
                robot["problems"] = b.get("problems") or []
                if robot["problems"]:
                    robot.update(state=b.get("state", "paused"), errorCode=0, docked=bool(b.get("docked")), charging=bool(b.get("docked")))
                elif code:
                    robot.update(state="error", errorCode=code)
                else:
                    robot.update(state="docked", docked=True, charging=True, errorCode=0)
            log(f"MOCK error code = {code}, problems = {[p['says'] for p in robot['problems']]}")
            return self.send_json({"ok": True, "code": code})
        if path == "/mock/robot-id":
            # another robot at this address (or this one reset): a new id, or none (a build from before ids);
            # drop_tokens = it doesn't know this phone's sign-in, like a different robot
            body = self.body()
            robot_build["id"] = body.get("id") or ""
            if body.get("drop_tokens"):
                with lock:
                    tokens.clear()
            log(f"MOCK robot id = {robot_build['id'] or 'none'}{' (tokens dropped)' if body.get('drop_tokens') else ''}")
            return self.send_json({"ok": True})
        if path == "/mock/restart":
            with lock:
                tokens.clear()
            log("MOCK RESTART: every token is now invalid")
            return self.send_json({"ok": True})
        if not self.authed():
            return
        if path in ("/api/home/away/setup", "/api/home/away/off", "/api/home/ssh/keys", "/api/home/ssh/keys/remove", "/api/home/password"):
            return self.system_change(path, self.body())
        data = self.body()
        with lock:
            if path == "/api/cleaning/rooms":
                robot.update(state="cleaning", docked=False, charging=False)
                track.clear(); track_actions.clear(); task["started"] = int(time.time() * 1000)
                n = (data.get("mode") or {}).get("passes") or mode["passes"]
                passes_state["note"] = ""
                passes_state["plan"] = {"total": n, "done": 0, "running": 2} if n > 2 else None
                log(f"CLEAN rooms={data.get('rooms') or 'all'} passes={n}")
            elif path == "/api/cleaning/passes/cancel":
                passes_state["plan"] = None
                log("PASSES CANCEL: the other passes won't run")
            elif path == "/api/cleaning/pause":
                if robot["state"] in ("cleaning", "returning"):
                    robot["state"] = "paused"
            elif path == "/api/cleaning/resume":
                if robot["state"] == "paused":
                    robot["state"] = "cleaning"
            elif path == "/api/cleaning/stop":
                robot["state"] = "idle"
                passes_state["plan"] = None
            elif path == "/api/robot/dock":
                robot.update(state="returning", docked=False, charging=False)
                passes_state["plan"] = None
                log("DOCK: going back to the dock")
            elif path == "/api/robot/locate":
                log("LOCATE: 'I am here!'")
            elif path == "/api/station":
                log(f"SELF-CLEAN action={data.get('action')}")
            elif path == "/api/cleaning/areas":
                areas = data.get("areas") or []
                if not areas or any(len(a) < 6 or len(a) % 2 for a in areas):
                    return self.send_json({"title": "need at least 3 [x,y] points per area", "status": 400}, 400)
                if area_mode == "refuse":
                    return self.send_json({"title": "water level 5 needs the extra water levels installed on the robot", "status": 400}, 400)
                if area_mode == "ignore":
                    log("CLEAN AREAS accepted but the mock robot does not start (area mode ignore)")
                    return self.send_json({"ok": True})
                robot.update(state="cleaning", docked=False, charging=False)
                track.clear(); track_actions.clear(); task["started"] = int(time.time() * 1000)
                log(f"CLEAN AREAS {len(areas)}: " + "; ".join(",".join(f"{v:.2f}" for v in a) for a in areas))
            elif path == "/api/map/zones":
                if len(data.get("geometry") or []) < 6:
                    return self.send_json({"title": "zone needs at least 3 points", "status": 400}, 400)
                zid = "z%d" % (len(zones) + 10 + random.randint(0, 9999))
                zones.append({"id": zid, "name": data.get("name") or "", "kind": data.get("kind"), "geometry": data["geometry"]})
                log(f"ZONE ADD {data.get('kind')} {zid}")
            elif path == "/api/map/zones/change":
                z = next((z for z in zones if z["id"] == data.get("id")), None)
                if not z:
                    return self.send_json({"title": f"zone {data.get('id')!r} not found", "status": 400}, 400)
                if len(data.get("geometry") or []) >= 6:
                    z["geometry"] = data["geometry"]
                log(f"ZONE UPDATE {z['id']}")
            elif path == "/api/map/zones/remove":
                before = len(zones)
                zones[:] = [z for z in zones if z["id"] != data.get("id")]
                if len(zones) == before:
                    return self.send_json({"title": f"zone {data.get('id')!r} not found", "status": 400}, 400)
                log(f"ZONE DELETE {data.get('id')}")
            elif path == "/api/map/rooms/merge":
                ids = data.get("ids") or []
                keep = next((r for r in rooms if r["id"] == ids[0]), None) if ids else None
                drop = next((r for r in rooms if len(ids) > 1 and r["id"] == ids[1]), None)
                if not keep or not drop:
                    return self.send_json({"title": "rooms not found", "status": 400}, 400)
                xs = keep["geometry"][0::2] + drop["geometry"][0::2]; ys = keep["geometry"][1::2] + drop["geometry"][1::2]
                keep["geometry"] = [min(xs), min(ys), max(xs), min(ys), max(xs), max(ys), min(xs), max(ys)]
                keep["name"] = data.get("name") or keep["name"]
                rooms.remove(drop)
                log(f"MERGE {ids} -> {keep['name']}")
            elif path == "/api/map/rooms/split":
                r = next((r for r in rooms if r["id"] == data.get("id")), None)
                line = data.get("line") or []
                if not r or len(line) != 4:
                    return self.send_json({"title": "bad split", "status": 400}, 400)
                xs, ys = r["geometry"][0::2], r["geometry"][1::2]
                mid = (line[0] + line[2]) / 2
                if not min(xs) < mid < max(xs):
                    return self.send_json({"title": "the line does not cross the room", "status": 400}, 400)
                new_id = str(max(int(x["id"]) for x in rooms) + 1)
                r["geometry"] = [min(xs), min(ys), mid, min(ys), mid, max(ys), min(xs), max(ys)]
                rooms.append({"id": new_id, "name": data.get("newName") or "New room", "colorType": 4, "graph": [],
                              "geometry": [mid, min(ys), max(xs), min(ys), max(xs), max(ys), mid, max(ys)]})
                log(f"SPLIT {r['id']} at x={mid:.2f} -> {new_id}")
            else:
                return self.send_text("404 page not found", 404)
        self.send_json({"ok": True})

    def system_change(self, path, b):
        """The System page's changes, answered as the robot's web API answers them (H_System.go, H_Robot.go, H_Auth.go)."""
        ok = {"ok": True}
        if forced["no_save"]:
            log(f"REFUSED {path}")
            return self.send_json({"title": "Internal Server Error", "detail": "no space left on the robot", "status": 500}, 500)
        if path == "/api/home/mqtt":
            m = system_state["mqtt"]
            m.update({k: b.get(k, "") for k in ("broker", "username")})
            # like the robot (cmp.Or): a blank topic or prefix keeps the one in use
            m.update({k: b.get(k) or m[k] for k in ("baseTopic", "discoveryPrefix")})
            m["hasPassword"] = m["hasPassword"] or bool(b.get("password"))
            log(f"MQTT saved broker={m['broker']!r}")
            return self.send_json({**m, "connected": bool(m["broker"])})
        if path.startswith("/api/robot/settings/"):
            key, value = path.rsplit("/", 1)[1], b.get("value")
            words, status = None, 400
            if key not in robot_settings:
                words, status = "The robot has no such setting.", 404
            elif system_state["cloud"]:
                words, status = "The robot's settings are locked while the SwitchBot cloud is on. Change them in the SwitchBot app.", 409
            elif robot_settings[key][1] == "choice" and value not in robot_settings[key][3].values():
                words = f"{key}: {value} is not an option here"
            elif robot_settings[key][1] == "number" and not 0 <= value <= robot_settings[key][3]:
                words = f"{key}: {value} is not within 0-{robot_settings[key][3]}"
            if words:
                log(f"REFUSED setting {key}: {words}")
                return self.send_json({"title": words, "detail": words, "status": status}, status)
            robot_settings[key][2] = value
            log(f"SETTING {key} = {value}")
            return self.send_json(shown_setting(key))
        if path == "/api/home/cloud":
            system_state["cloud"] = bool(b.get("enabled"))
            log(f"CLOUD enabled={system_state['cloud']}")
            return self.send_json(ok)
        if path == "/api/home/ssh":
            system_state["ssh"] = bool(b.get("enabled"))
            system_state["ssh_until"] = time.time() + 24 * 3600
            log(f"SSH enabled={system_state['ssh']}")
            return self.send_json(ok)
        if path == "/api/home/ssh/keys":
            parts = (b.get("key") or "").split()
            if len(parts) < 2 or not parts[0].startswith(("ssh-", "ecdsa-")):
                return self.send_json({"title": "not an ssh public key", "status": 400}, 400)
            system_state["keys"].append({"type": parts[0], "key": " ".join(parts[:2]), "comment": " ".join(parts[2:])})
            log("SSH key added")
            return self.send_json(ok)
        if path == "/api/home/ssh/keys/remove":
            system_state["keys"] = [k for k in system_state["keys"] if k["key"] != b.get("key")]
            log("SSH key removed")
            return self.send_json(ok)
        if path == "/api/home/away/options":
            remote_options.update(camera=bool(b.get("camera")), drive=bool(b.get("drive")))
            log(f"REMOTE OPTIONS {remote_options}")
            return self.send_json(dict(remote_options))
        if path == "/api/home/away/setup":
            if not (b.get("text") or "").startswith("HBB1."):
                return self.send_json({"title": "that is not a relay setup text (it starts with HBB1.)", "status": 400}, 400)
            if len(b["text"]) < 24:
                return self.send_json({"title": "the setup text is damaged: copy it again in one piece", "status": 400}, 400)
            with lock:
                relay_state["linked"] = True
                remote_status.clear()
                remote_status.update(state="connecting", server="relay.example.org:443")
                out = dict(remote_status)
            log("RELAY set up")
            return self.send_json(out)
        if path == "/api/home/away/off":
            with lock:
                relay_state["linked"] = False
                remote_status.clear()
                remote_status.update(state="off", since="0001-01-01T00:00:00Z", runsSent=0)
                out = dict(remote_status)
            log("RELAY off")
            return self.send_json(out)
        if path == "/api/home/password":
            if b.get("currentPassword") != args.password:
                return self.send_json({"title": "current password is incorrect", "status": 400}, 400)
            if len(b.get("newPassword") or "") < 8:
                return self.send_json({"title": "password must be at least 8 characters", "status": 400}, 400)
            args.password = b["newPassword"]
            token = secrets.token_urlsafe(24)
            with lock:
                # like the robot: a new password signs every other session out
                tokens.clear()
                tokens.add(token)
            log("PASSWORD changed")
            body = json.dumps({"token": token}).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Set-Cookie", f"hbb_session={token}; Path=/; HttpOnly; SameSite=Strict")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
            return

    def on_put(self):
        if self.relay():
            return
        path = self.path.split("?")[0]
        if path in ("/api/home/cloud", "/api/home/ssh", "/api/home/away/options", "/api/home/mqtt") or path.startswith("/api/robot/settings/"):
            if not self.authed():
                return
            return self.system_change(path, self.body())
        if path == "/api/rooms/order":
            if not self.authed():
                return
            ids = self.body().get("ids") or []
            if len(set(ids)) != len(ids) or any(not isinstance(i, str) or not i for i in ids):
                return self.send_json({"title": "bad room list", "status": 400}, 400)
            room_order[:] = ids
            log(f"ROOMS order = {ids}")
            return self.send_json(ordered_rooms())
        if not self.authed():
            return
        if path == "/api/map/rooms/name":
            data = self.body()
            r = next((r for r in rooms if r["id"] == data.get("id")), None)
            if not r:
                return self.send_json({"title": f"room {data.get('id')!r} not found", "status": 400}, 400)
            with lock:
                r["name"] = data.get("name") or r["name"]
            log(f"RENAME {r['id']} -> {r['name']}")
            return self.send_json({"ok": True})
        if path == "/api/map/rooms/floor":
            data = self.body()
            if data.get("floor") not in ("wood_floor_h", "wood_floor_v", "ceramic", "tatami"):
                return self.send_json({"title": f"unknown floor {data.get('floor')!r}", "status": 400}, 400)
            r = next((r for r in rooms if r["id"] == data.get("id")), None)
            if not r:
                return self.send_json({"title": f"room {data.get('id')!r} not found", "status": 400}, 400)
            with lock:
                r["floor"] = data["floor"]
            log(f"FLOOR {r['id']} -> {r['floor']}")
            return self.send_json({"ok": True})
        if path == "/api/water/custom":
            if not self.authed():
                return
            b = self.body()
            on, off = b.get("onMs", 0), b.get("offMs", 0)
            lim = CUSTOM_LIMITS
            if not (lim["minOnMs"] <= on <= lim["maxOnMs"]) or not (lim["minOffMs"] <= off <= lim["maxOffMs"]):
                return self.send_json({"title": "squirt or pause out of range", "status": 400}, 400)
            if tank_minutes(on, off) < lim["minTankMinutes"] - 1e-9:
                return self.send_json({"title": f"too wet: a full tank would last about {tank_minutes(on, off):.1f} min of mopping, the limit is {lim['minTankMinutes']:.1f} min", "status": 400}, 400)
            if not pump["tuned"]:
                return self.send_json({"title": "Install the extra water levels first.", "status": 409}, 409)
            refusal = water_refusal()
            if refusal:
                return self.send_json(refusal, 409)
            time.sleep(2)
            with lock:
                PUMP_TUNED[5] = (on, off)
            log(f"WATER custom = {on} ms every {off} ms")
            return self.send_json(water_json())
        if path == "/api/mode":
            m = self.body()
            if forced["no_mode"]:
                return self.send_json({"title": "The robot didn't take the new mode.", "status": 503}, 503)
            # the robot's web server refuses a field it doesn't know (fuego)
            unknown = sorted(set(m) - {"type", "suction", "water", "passes", "passesMax"})
            if unknown:
                log(f"CLEAN MODE REFUSED unknown field {unknown}")
                return self.send_json({"title": f'json: unknown field "{unknown[0]}"', "status": 400}, 400)
            if m.get("type") not in ("sweep", "mop", "sweep_mop", "first_sweep_then_mop"):
                return self.send_json({"title": f"unknown clean type {m.get('type')!r}", "status": 400}, 400)
            n = m.get("passes", 0)
            if not 1 <= m.get("suction", 0) <= 4 or not 1 <= m.get("water", 0) <= 5 or not 1 <= n <= 5:
                return self.send_json({"title": "value out of range", "status": 400}, 400)
            if m["water"] > 3 and not pump["tuned"]:
                return self.send_json({"title": f"water level {m['water']} needs the extra water levels installed on the robot", "status": 400}, 400)
            with lock:
                mode.update({k: m[k] for k in ("type", "suction", "water", "passes")})
                out = dict(mode)
            log(f"CLEAN MODE {mode}")
            return self.send_json(out)
        self.send_text("404 page not found", 404)

    # --- camera: multipart JPEG, one viewer ---
    def camera(self):
        global camera_sessions
        if forced["camera_off"]:
            return self.send_json({"error": "the camera is off for access from outside the home (System page, at home)"}, 403)
        if forced["camera_busy"] or not camera_busy.acquire(blocking=False):
            return self.send_text("Somebody else is watching the camera right now.", 409)
        using["camera"] = {"away": getattr(self, "via_relay", False), "since": iso(time.time())}
        camera_sessions += 1
        session = camera_sessions
        started = time.time()
        frames = 0
        reason = "closed"
        try:
            boundary = secrets.token_hex(16)
            self.send_response(200)
            self.send_header("Content-Type", f"multipart/x-mixed-replace; boundary={boundary}")
            self.send_header("Cache-Control", "no-store")
            self.send_header("X-Camera-Session", str(session))
            self.send_header("Connection", "close")
            self.end_headers()
            self.close_connection = True
            log(f"CAMERA #{session} start")
            while True:
                # an open stream to the robot's own address dies with the phone's Wi-Fi, like the real one
                if home_state["off"] and not getattr(self, "via_relay", False):
                    reason = "home address off"
                    break
                if args.camera_cut and time.time() - started > args.camera_cut:
                    reason = f"mock cut after {args.camera_cut} s"
                    break
                jpeg = camera_frame(frames, started)
                with lock:
                    lag = camera_lag["ms"] if camera_lag["session"] == session else 0
                taken = int(time.time() * 1000) - lag
                head = ("\r\n" if frames else "") + f"--{boundary}\r\nContent-Length: {len(jpeg)}\r\nContent-Type: image/jpeg\r\nX-Frame-Time: {taken}\r\n\r\n"
                self.wfile.write(head.encode() + jpeg)
                self.wfile.flush()
                frames += 1
                time.sleep(0.125)
        except (BrokenPipeError, ConnectionResetError, ConnectionAbortedError, OSError) as e:
            reason = f"client disconnected ({e.__class__.__name__})"
        finally:
            using["camera"] = None
            camera_busy.release()
            log(f"CAMERA #{session} ended: {reason}, {frames} frames, {time.time() - started:.1f} s")

    # --- drive: WebSocket with the robot's rules ---
    def drive(self):
        if self.headers.get("Upgrade", "").lower() != "websocket":
            return self.send_text("expected a websocket", 400)
        if forced["drive_off"]:
            log("DRIVE refused: driving from away is off (403)")
            return self.send_json({"error": "driving is off for access from outside the home (System page, at home)"}, 403)
        if forced["drive_busy"] or not drive_busy.acquire(blocking=False):
            log("DRIVE refused: another remote session is active (409)")
            return self.send_text("Somebody else is driving the robot right now.", 409)
        try:
            if time.time() >= drive_state["held_until"]:  # a resume is never refused
                refusal = None
                if time.time() - drive_state["idle_ended"] < drive_limits["cooldown"]:
                    refusal = IDLE_END_TEXT + " Start again in a few seconds."
                elif robot["docked"] and 0 <= robot["battery"] < 20:
                    refusal = f"The battery is at {int(robot['battery'])}%. Driving off the dock waits until it has charged to 20%."
                if refusal:
                    log(f"DRIVE refused (403): {refusal}")
                    return self.send_json({"error": refusal}, 403)
            self.ws_accept()
            self.ws_session()
        finally:
            with lock:
                robot["command"] = "idle"
            using["driving"] = None
            drive_busy.release()

    def ws_accept(self):
        key = self.headers.get("Sec-WebSocket-Key", "")
        accept = base64.b64encode(hashlib.sha1((key + WS_GUID).encode()).digest()).decode()
        self.send_response(101, "Switching Protocols")
        self.send_header("Upgrade", "websocket")
        self.send_header("Connection", "Upgrade")
        self.send_header("Sec-WebSocket-Accept", accept)
        self.end_headers()
        self.wfile.flush()
        self.close_connection = True

    def talk(self):
        """The driver's voice: 16-bit mono sound at 16 kHz in binary messages, only while somebody drives."""
        if self.headers.get("Upgrade", "").lower() != "websocket":
            return self.send_text("expected a websocket", 400)
        if not drive_state["sock"]:
            log("TALK refused: nobody drives (403)")
            return self.send_json({"error": "Turn on Arm controls first."}, 403)
        self.ws_accept()
        sock = self.connection
        if forced["talk_busy"]:
            log("TALK refused: the speaker is busy")
            return self.ws_send(sock, "ended: The robot's speaker can't be used right now. Try again, or disarm the controls and arm them again.")
        reason, size, loudest, started = "?", 0, 0, time.time()
        try:
            self.ws_send(sock, "talking")
            log("TALK on")
            while True:
                sock.settimeout(10)
                sound = self.ws_read(sock, most=16 << 10)
                if not isinstance(sound, bytes):
                    reason = f"a word instead of sound: {sound!r}"
                    return
                if not drive_state["sock"]:
                    self.ws_send(sock, "ended: The robot stopped playing your voice. Turn on Talk again.")
                    reason = "driving has stopped"
                    return
                if not size:
                    log(f"TALK the first sound is here, {len(sound)} bytes")
                if not forced["talk_deaf"]:
                    self.ws_send(sock, "heard")
                size += len(sound)
                loudest = max(loudest, max(map(abs, struct.unpack(f"<{len(sound) // 2}h", sound[:len(sound) // 2 * 2])), default=0))
        except socket.timeout:
            reason = "no sound for 10 s"
        except (ConnectionError, OSError, ValueError) as e:
            reason = str(e)
        finally:
            log(f"TALK off: {reason}, {size / 32000:.1f} s of sound in {time.time() - started:.1f} s, loudest {loudest}")

    def ws_read(self, sock, most=16):
        def exact(n):
            out = b""
            while len(out) < n:
                chunk = sock.recv(n - len(out))
                if not chunk:
                    raise ConnectionError("socket closed")
                out += chunk
            return out
        while True:
            b0, b1 = exact(2)
            opcode, masked, length = b0 & 0x0F, b1 & 0x80, b1 & 0x7F
            if length == 126:
                length = struct.unpack(">H", exact(2))[0]
            elif length == 127:
                length = struct.unpack(">Q", exact(8))[0]
            if length > most:
                raise ValueError(f"message of {length} bytes is over the {most}-byte read limit")
            mask = exact(4) if masked else b"\0\0\0\0"
            payload = bytes(c ^ mask[i % 4] for i, c in enumerate(exact(length)))
            if opcode == 8:
                raise ConnectionError("client sent close")
            if opcode == 9:
                sock.sendall(bytes([0x8A, len(payload)]) + payload)
                continue
            if opcode == 1:
                return payload.decode()
            if opcode == 2 and most > 16:
                return payload

    def ws_send(self, sock, text):
        data = text.encode()
        sock.sendall(bytes([0x81, len(data)]) + data)

    def ws_session(self):
        sock = self.connection
        reason = "?"
        words = 0
        last_move_at = None
        dropped = False
        try:
            sock.settimeout(5)  # the arm word may take a while over the VPS
            first = self.ws_read(sock)
            if first not in ("arm", "arm-quiet"):
                reason = f"first message was {first!r}, not arm"
                return
            with lock:
                robot["quiet"] = first == "arm-quiet"
            resumed = time.time() < drive_state["held_until"]
            drive_state["held_until"] = 0.0
            if not resumed:
                drive_state["last_drive"] = time.time()  # the idle clock carries over a resume
            drive_state["sock"] = sock
            self.ws_send(sock, "armed")
            using["driving"] = {"away": getattr(self, "via_relay", False), "since": iso(time.time())}
            log(f"DRIVE armed ({first})" + (" (resumed, no start_remote)" if resumed else ""))
            moving = False
            light = False
            silent = 0.0
            while True:
                if home_state["off"] and not getattr(self, "via_relay", False):
                    raise ConnectionError("home address off")
                if time.time() - drive_state["last_drive"] > drive_limits["idle"]:
                    self.ws_send(sock, "ended: " + IDLE_END_TEXT)
                    sock.sendall(bytes([0x88, 2, 0x03, 0xE8]))  # a clean close
                    drive_state["idle_ended"] = time.time()
                    reason = "idle limit"
                    return
                sock.settimeout(0.65)
                try:
                    word = self.ws_read(sock)  # 650 ms without a word = the dead-man stops the wheels
                except socket.timeout:
                    silent += 0.65
                    if moving:
                        moving = False
                        with lock:
                            robot["command"] = "idle"
                        log("DRIVE words late, wheels stopped")
                    if silent > 15:
                        raise ConnectionError("no word for 15 s")
                    continue
                silent = 0.0
                words += 1
                now = time.time()
                if word == "disarm":
                    reason = "disarmed"
                    return
                if word in ("light-on", "light-off"):
                    light = word == "light-on"
                    with lock:
                        robot["light"] = light
                    log(f"DRIVE headlight {'ON' if light else 'off'}")
                    continue
                if word in ("bypass-on", "bypass-off"):
                    log(f"DRIVE bypass sensors {'ON' if word == 'bypass-on' else 'off'}")
                    continue
                if word == "idle":
                    if moving:
                        latency = (now - last_move_at) * 1000 if last_move_at else 0
                        log(f"DRIVE idle (stop) - {latency:.0f} ms after the last move word")
                    moving = False
                    with lock:
                        robot["command"] = "idle"
                    continue
                if word not in ("forward", "left", "right"):
                    reason = f"unknown word {word!r}"
                    return
                if not moving or robot["command"] != word:
                    log(f"DRIVE {word}")
                moving = True
                last_move_at = now
                drive_state["last_drive"] = now
                with lock:
                    robot["command"] = word
        except socket.timeout:
            reason = "no arm word within 5 s"
        except (ConnectionError, OSError, ValueError) as e:
            reason = str(e)
            dropped = "client sent close" not in reason and not isinstance(e, ValueError)
        finally:
            drive_state["sock"] = None
            if dropped:
                drive_state["held_until"] = time.time() + 20
                reason += " -> manual mode HELD 20 s"
            with lock:
                robot["command"] = "idle"
                if robot.get("light"):
                    robot["light"] = False
                    log("DRIVE headlight off (session ended)")
            log(f"DRIVE session ended: {reason} ({words} words)" + ("" if dropped else " -> remote_cmd 0 + stop_remote"))
            # like the robot: no close frame, the connection just ends


def lan_ip():
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    try:
        s.connect(("192.0.2.1", 9))  # no packet is sent: this only picks the LAN interface
        return s.getsockname()[0]
    except OSError:
        return "127.0.0.1"
    finally:
        s.close()


def main():
    global args, MAP_PNG, RES, OX, OY, W, H
    p = argparse.ArgumentParser()
    p.add_argument("--port", type=int, default=18090)
    p.add_argument("--password", default="test")
    p.add_argument("--camera-cut", type=float, default=0)
    p.add_argument("--host", default="0.0.0.0")
    p.add_argument("--stock-pump", action="store_true", help="report the vendor pump table (Low - High only)")
    p.add_argument("--other-software", action="store_true", help="a robot that runs other software: no /api route of ours answers")
    p.add_argument("--ours", metavar="VERSION", default="", help="run H Better Bot VERSION (default 1.0.0-mock): uploads need a signed release")
    p.add_argument("--fresh", action="store_true", help="no password yet, as right after the USB install (POST /api/home/password/first sets it)")
    p.add_argument("--upload-version", default="1.0.0", help="the version an uploaded build comes back as")
    p.add_argument("--upload-fails", action="store_true", help="an upload restarts but comes back on the old build")
    p.add_argument("--gh-release", metavar="VERSION", default="", help="also stand in for GitHub: the latest app release is VERSION")
    p.add_argument("--gh-apk", metavar="FILE", default="", help="the file served as that release's APK")
    p.add_argument("--gh-bad-sum", action="store_true", help="that release's SHA256SUMS lists a wrong checksum for the APK")
    p.add_argument("--gh-slow", metavar="SECONDS", type=float, default=0, help="send the APK slowly, over about SECONDS")
    p.add_argument("--long-names", action="store_true", help="a 25-letter room name (the app's long-name check)")
    p.add_argument("--no-robot-id", action="store_true", help="a robot build from before robot ids (H Better Bot 1.0.0): no robot_id in the status")
    p.add_argument("--still", action="store_true", help="the simulated robot never moves, charges or drains (two pages compared click by click)")
    p.add_argument("--site", metavar="DIR", default="", help="serve the robot's built web page from DIR (non-/api paths)")
    p.add_argument("--robot-update", metavar="VERSION", default="", help="the robot updates online (robot 1.0.3+) and GitHub has VERSION for it")
    p.add_argument("--robot-update-outcome", default="ok", choices=["ok", "rollback", "gone", "error", "refuse", "busy", "nointernet"],
                   help="what installing that update does")
    args = p.parse_args()
    global SPEC
    SPEC = load_spec()
    if args.other_software:
        robot_build["other"] = True
    elif args.ours:
        robot_build["version"] = args.ours
    elif SHOWCASE:
        robot_build["version"] = "1.7.2"
    robot_build["fresh"] = args.fresh
    if args.no_robot_id:
        robot_build["id"] = ""
    pump["tuned"] = not args.stock_pump
    if args.long_names:
        rooms[0]["name"] = "Upstairs Children Bedroom"
    MAP_PNG = map_png()
    if SHOWCASE_MAP:
        real = json.loads(Path(SHOWCASE_MAP, "map.json").read_text(encoding="utf-8"))
        RES, OX, OY, W, H = real["resolution"], real["originX"], real["originY"], real["width"], real["height"]
        MAP_PNG, rooms[:], zones[:] = real["imagePng"], real["rooms"], real["zones"]
        runs[:] = json.loads(Path(SHOWCASE_MAP, "runs.json").read_text(encoding="utf-8"))
        if runs and Path(SHOWCASE_MAP, "run0.json").exists():
            runs[0] = json.loads(Path(SHOWCASE_MAP, "run0.json").read_text(encoding="utf-8"))
        base = next((z["geometry"] for z in zones if z["kind"] == "base"), None)
        if base:
            robot["x"], robot["y"] = base[0], base[1]
        log(f"showcase map: {len(rooms)} rooms, {len(zones)} zones, {len(runs)} runs")
    if SHOWCASE:
        mode.update({"type": "sweep_mop", "suction": 4, "water": 4})  # the README pictures show the strongest clean
        robot["battery"] = 100  # the same on every picture
    if not args.still:
        threading.Thread(target=simulate, daemon=True).start()
    server = ThreadingHTTPServer((args.host, args.port), Handler)
    server.daemon_threads = True
    log(f"mock robot on http://{lan_ip()}:{args.port}  (password '{args.password}'), spec checks {'on' if SPEC else 'OFF'}")
    server.serve_forever()


if __name__ == "__main__":
    main()
