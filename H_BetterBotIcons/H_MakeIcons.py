"""H Better Bot icons: icons/src/*.svg -> the web page (Svelte), the phone (Compose), the Windows app and a contact sheet.

    python -X utf8 -I H_MakeIcons.py          check every source, write out/ and the copies the page kit, the phone and the Windows shell build from
    python -X utf8 -I H_MakeIcons.py --png    the same, then render out/sheet.html to out/sheet.png with headless Edge

The run fails (exit 1, every problem listed) when a source breaks the spec: viewBox 0 0 24 24, the root carries only the
stroke style below, children are only <path d>, no fill, absolute commands, every coordinate on the 0.25 grid, every line
inside the 20 x 20 live area (2..22). A dot is the one exception to the grid: "M x y H x+0.01" (a 0.01 long round stroke).
Two strokes either touch or keep a visible gap of at least 2 (NEAR_OK names the few icons that may come closer).
It also fails when usage-map.md names an icon that has no source, or a source that usage-map.md never mentions.
"""
import math
import re
import shutil
import subprocess
import sys
import tempfile
import xml.etree.ElementTree as ET
from pathlib import Path

HERE = Path(__file__).resolve().parent
SRC = HERE / "src"
OUT = HERE / "out"
USAGE = HERE / "usage-map.md"
# the page kit, the phone and the Windows app keep their own copies, so each builds without reaching outside its
# project; the folders are named one way in the public repository and another in ours
def first_dir(*names):
    return next((HERE.parent / n for n in names if (HERE.parent / n).is_dir()), HERE.parent / names[0])
PAGE_KIT = first_dir("H_BetterBotRobot", "robot") / "web" / "src" / "lib" / "kit"
PHONE_UI = first_dir("H_BetterBotAndroid", "app") / "mobile" / "src" / "main" / "java" / "com" / "hworks" / "hbetterbot" / "ui"
WINDOWS = HERE.parent / "H_BetterBotWindows"
EDGE = Path(r"C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe")

STROKE = 1.75
ROOT_ATTRS = {
    "viewBox": "0 0 24 24", "fill": "none", "stroke": "currentColor",
    "stroke-width": "1.75", "stroke-linecap": "round", "stroke-linejoin": "round",
}
LIVE = (2.0, 22.0)
DOT = 0.01
GAP = 2.0
# measured centerline to centerline, sampled every 0.5, so allow a little under 2
GAP_SLACK = 0.05
NEAR_OK = {
    "target-area": "the dashes of the dashed square",
    "run-start": "the sharp corners of the play triangle",
    "run-resume": "the sharp corners of the play triangle",
    "battery-charging": "a glyph inside the battery body cannot keep 2 on both sides",
    "battery-alert": "a glyph inside the battery body cannot keep 2 on both sides",
    "battery-unknown": "a glyph inside the battery body cannot keep 2 on both sides",
}

# contact sheet order; a name lands in the first group whose rule matches, the rest in General
GROUPS = [
    ("Modes", lambda n: n.startswith("mode-")),
    ("Water", lambda n: n.startswith("water-")),
    ("Suction", lambda n: n.startswith("suction-")),
    ("Passes", lambda n: n.startswith("passes-")),
    ("Target", lambda n: n.startswith("target-")),
    ("Robot", lambda n: n in ("robot", "dock") or n.startswith("robot-")),
    ("Station", lambda n: n.startswith(("station-", "tank-"))),
    ("Map", lambda n: n == "map" or n.startswith(("map-", "floor-", "room-", "zone-"))),
    ("Run", lambda n: n.startswith("run-")),
    ("Drive", lambda n: n in ("drive", "photo", "photo-off", "record", "vacuum-off", "forward")
        or n.startswith(("light-", "camera-", "turn-"))),
    ("Link", lambda n: n.startswith("link-") or n in ("cloud", "cloud-off", "home-only", "scan", "wifi", "router")),
    ("Battery", lambda n: n.startswith("battery-")),
    ("System", lambda n: n in ("settings", "update", "key", "terminal", "plug", "sign-out", "shield-check")),
]

NUM = r"-?(?:0|[1-9]\d*)(?:\.\d+)?"
TOKEN = re.compile(rf"\s*(?:([MLHVCSQTAZ])|({NUM}))\s*")
ARGS = {"M": 2, "L": 2, "H": 1, "V": 1, "C": 6, "S": 4, "Q": 4, "T": 2, "A": 7, "Z": 0}


def write(path, text):
    # LF endings on every machine (Path.write_text has no newline= before Python 3.10)
    with open(path, "w", encoding="utf-8", newline="\n") as fh:
        fh.write(text)


def on_grid(v):
    return abs(v * 4 - round(v * 4)) < 1e-9


def tokens(d, problems):
    pos, out = 0, []
    while pos < len(d):
        m = TOKEN.match(d, pos)
        if not m or m.end() == pos:
            problems.append(f"cannot read the path at '{d[pos:pos + 12]}' (absolute commands, plain numbers with a leading zero)")
            return []
        out.append(m.group(1) or float(m.group(2)))
        pos = m.end()
    return out


def arc_points(x1, y1, rx, ry, large, sweep, x2, y2, steps=48):
    # SVG arc endpoint form -> center form (rotation is always 0 here), then sample it
    if (x1, y1) == (x2, y2) or rx == 0 or ry == 0:
        return [(x2, y2)]
    dx, dy = (x1 - x2) / 2, (y1 - y2) / 2
    lam = (dx * dx) / (rx * rx) + (dy * dy) / (ry * ry)
    if lam > 1:
        rx, ry = rx * math.sqrt(lam), ry * math.sqrt(lam)
    num = rx * rx * ry * ry - rx * rx * dy * dy - ry * ry * dx * dx
    den = rx * rx * dy * dy + ry * ry * dx * dx
    co = math.sqrt(max(0.0, num / den)) * (-1 if large == sweep else 1)
    cxp, cyp = co * rx * dy / ry, -co * ry * dx / rx
    cx, cy = cxp + (x1 + x2) / 2, cyp + (y1 + y2) / 2
    a1 = math.atan2((dy - cyp) / ry, (dx - cxp) / rx)
    a2 = math.atan2((-dy - cyp) / ry, (-dx - cxp) / rx)
    da = a2 - a1
    if sweep and da < 0:
        da += 2 * math.pi
    elif not sweep and da > 0:
        da -= 2 * math.pi
    return [(cx + rx * math.cos(a1 + da * i / steps), cy + ry * math.sin(a1 + da * i / steps)) for i in range(steps + 1)]


def bezier(pts, steps=32):
    out = []
    for i in range(steps + 1):
        t = i / steps
        q = list(pts)
        while len(q) > 1:
            q = [((1 - t) * a[0] + t * b[0], (1 - t) * a[1] + t * b[1]) for a, b in zip(q, q[1:])]
        out.append(q[0])
    return out


def check_path(d, problems):
    """Walks one d string; adds a line per problem. Returns the sampled points (for the bounds check)."""
    toks = tokens(d, problems)
    if not toks:
        return []
    if toks[0] != "M":
        problems.append("a path must start with M")
        return []
    pts, cur, start, prev_ctrl, i, cmd = [], (0.0, 0.0), (0.0, 0.0), None, 0, None
    while i < len(toks):
        if isinstance(toks[i], str):
            cmd = toks[i]
            i += 1
        elif cmd in (None, "Z"):
            problems.append("numbers after Z without a command")
            return pts
        n = ARGS[cmd]
        args = toks[i:i + n]
        if len(args) < n or any(isinstance(a, str) for a in args):
            problems.append(f"{cmd} needs {n} numbers")
            return pts
        i += n
        ctrl = None
        if cmd == "M":
            grid = args
            cur = start = (args[0], args[1])
            pts.append(cur)
            cmd = "L"  # numbers after M continue as lines
        elif cmd in ("L", "H", "V"):
            nxt = (args[0], args[1]) if cmd == "L" else (args[0], cur[1]) if cmd == "H" else (cur[0], args[0])
            step = (round(abs(nxt[0] - cur[0]), 6), round(abs(nxt[1] - cur[1]), 6))
            if step in ((DOT, 0), (0, DOT)):
                grid = []  # the dot: its start was already checked
            else:
                grid = list(nxt)
            cur = nxt
            pts.append(cur)
        elif cmd in ("C", "S", "Q", "T"):
            if cmd == "C":
                c = [(args[0], args[1]), (args[2], args[3]), (args[4], args[5])]
            elif cmd == "Q":
                c = [(args[0], args[1]), (args[2], args[3])]
            elif cmd == "S":
                r = (2 * cur[0] - prev_ctrl[0], 2 * cur[1] - prev_ctrl[1]) if prev_ctrl else cur
                c = [r, (args[0], args[1]), (args[2], args[3])]
            else:
                r = (2 * cur[0] - prev_ctrl[0], 2 * cur[1] - prev_ctrl[1]) if prev_ctrl else cur
                c = [r, (args[0], args[1])]
            grid = list(args)
            pts += bezier([cur] + c)
            ctrl = c[-2]
            cur = c[-1]
        elif cmd == "A":
            rx, ry, rot, large, sweep, x, y = args
            if rot != 0:
                problems.append("arcs must not be rotated")
            if large not in (0, 1) or sweep not in (0, 1):
                problems.append("arc flags must be 0 or 1, written apart")
            grid = [rx, ry, x, y]
            pts += arc_points(cur[0], cur[1], rx, ry, int(large), int(sweep), x, y)
            cur = (x, y)
        else:  # Z
            grid = []
            cur = start
        prev_ctrl = ctrl
        bad = [v for v in grid if not on_grid(v)]
        if bad:
            problems.append(f"{cmd}: off the 0.25 grid: {', '.join(str(v) for v in bad)}")
    return pts


def dense(pts):
    out = []
    for a, b in zip(pts, pts[1:]):
        n = max(1, int(math.dist(a, b) / 0.25))
        out += [(a[0] + (b[0] - a[0]) * i / n, a[1] + (b[1] - a[1]) * i / n) for i in range(n)]
    return out + pts[-1:]


def near_misses(ds):
    """Strokes closer than GAP without touching: between two subpaths (each pair on its own, so a join somewhere
    does not hide a near miss elsewhere), and inside one subpath between parts more than 7 apart along it."""
    subs = [dense(check_path(s, [])) for d in ds for s in re.split(r"(?=M)", d) if s.strip()]
    lo, hi = STROKE, STROKE + GAP - GAP_SLACK
    found = []
    for i, a_pts in enumerate(subs):
        for b_pts in subs[i + 1:]:
            m, at = min((math.dist(a, b), a) for a in a_pts[::2] for b in b_pts[::2])
            if lo < m < hi:
                found.append((m - STROKE, at))
        length = [0.0]
        for a, b in zip(a_pts, a_pts[1:]):
            length.append(length[-1] + math.dist(a, b))
        best = (99.0, None)
        for p in range(0, len(a_pts), 2):
            for q in range(p + 2, len(a_pts), 2):
                if length[q] - length[p] > 7 and length[-1] - length[q] + length[p] > 7:
                    best = min(best, (math.dist(a_pts[p], a_pts[q]), a_pts[p]))
        if lo < best[0] < hi:
            found.append((best[0] - STROKE, best[1]))
    return found


def load_icons():
    icons, problems = {}, {}
    for f in sorted(SRC.glob("*.svg")):
        name, errs = f.stem, []
        if not re.fullmatch(r"[a-z0-9]+(?:-[a-z0-9]+)*", name):
            errs.append("the file name must be kebab-case")
        try:
            root = ET.parse(f).getroot()
        except ET.ParseError as e:
            problems[name] = [f"not valid XML: {e}"]
            continue
        if root.tag != "{http://www.w3.org/2000/svg}svg":
            errs.append("the root must be <svg xmlns=\"http://www.w3.org/2000/svg\">")
        if dict(root.attrib) != ROOT_ATTRS:
            errs.append(f"root attributes must be exactly {ROOT_ATTRS}")
        ds = []
        for el in root.iter():
            if el is root:
                continue
            if el.tag != "{http://www.w3.org/2000/svg}path":
                errs.append(f"only <path> is allowed, found <{el.tag.split('}')[-1]}>")
            elif set(el.attrib) != {"d"}:
                errs.append(f"a path carries only d, found {sorted(el.attrib)}")
            elif len(el):
                errs.append("a path has no children")
            else:
                ds.append(" ".join(el.attrib["d"].split()))
            if (el.text or "").strip():
                errs.append("no text inside the svg")
        if (root.text or "").strip():
            errs.append("no text inside the svg")
        if not ds:
            errs.append("no path")
        pts = []
        for d in ds:
            pts += check_path(d, errs)
        out = [p for p in pts if not (LIVE[0] - 1e-6 <= p[0] <= LIVE[1] + 1e-6 and LIVE[0] - 1e-6 <= p[1] <= LIVE[1] + 1e-6)]
        if out:
            x, y = out[0]
            errs.append(f"leaves the live area 2..22 ({len(out)} sampled points, first at {x:.2f}, {y:.2f})")
        if not errs and name not in NEAR_OK:
            for gap, (x, y) in near_misses(ds):
                errs.append(f"two strokes only {gap:.2f} apart near {x:.2f}, {y:.2f} (touch, or keep {GAP:g})")
        if errs:
            problems[name] = errs
        icons[name] = ds
    return icons, problems


def usage_names():
    """Icon names usage-map.md uses (the 'Ours' column) and the ones it keeps for later with a reason ('Icon' column)."""
    used, kept = set(), set()
    if not USAGE.exists():
        return None, None
    header = None
    for line in USAGE.read_text(encoding="utf-8").splitlines():
        if not line.startswith("|"):
            header = None
            continue
        cells = [c.strip() for c in line.strip().strip("|").split("|")]
        if header is None:
            header = cells
            continue
        if set("".join(cells)) <= set("-: "):
            continue
        for col, cell in zip(header, cells):
            names = set(re.findall(r"`([a-z0-9]+(?:-[a-z0-9]+)*)`", cell))
            if col == "Ours":
                used |= names
            elif col == "Icon":
                kept |= names
    return used, kept


def kotlin_name(name):
    return "".join(p.capitalize() for p in name.split("-"))


def svelte_files(icons):
    table = ["// Generated by H_MakeIcons.py from icons/src/*.svg. Change the SVG, run it again.",
             "export const ICONS = {"]
    table += [f"\t'{n}': '{' '.join(ds)}'," for n, ds in icons.items()]
    table += ["} as const;", "", "export type IconName = keyof typeof ICONS;", ""]
    component = """<!-- Generated by H_MakeIcons.py. One outline icon of ours: white (currentColor) strokes, 24 x 24. -->
<script lang="ts">
	import type { SVGAttributes } from 'svelte/elements';
	import { ICONS, type IconName } from './icons';

	// size sets width + height; a class like size-4 wins over it. label makes the icon speak, else screen readers skip it.
	let { name, size = 24, label, class: cls = '', ...rest }: { name: IconName; size?: number | string; label?: string; class?: string } &
		Omit<SVGAttributes<SVGSVGElement>, 'name'> = $props();
</script>

<svg
	xmlns="http://www.w3.org/2000/svg"
	viewBox="0 0 24 24"
	width={size}
	height={size}
	fill="none"
	stroke="currentColor"
	stroke-width="1.75"
	stroke-linecap="round"
	stroke-linejoin="round"
	class="hb-icon {cls}"
	data-icon={name}
	role={label ? 'img' : undefined}
	aria-label={label}
	aria-hidden={label ? undefined : 'true'}
	{...rest}><path d={ICONS[name]} /></svg>
"""
    return "\n".join(table), component


def kotlin_file(icons):
    lines = [
        "// Generated by H_MakeIcons.py from icons/src/*.svg. Change the SVG, run it again.",
        "package com.hworks.hbetterbot.ui",
        "",
        "import androidx.compose.ui.graphics.Color",
        "import androidx.compose.ui.graphics.SolidColor",
        "import androidx.compose.ui.graphics.StrokeCap",
        "import androidx.compose.ui.graphics.StrokeJoin",
        "import androidx.compose.ui.graphics.vector.ImageVector",
        "import androidx.compose.ui.graphics.vector.addPathNodes",
        "import androidx.compose.ui.unit.dp",
        "",
        "/** Our outline icons. White strokes, so Icon(H_Icons.X, tint = ...) colors them; each is built on first use. */",
        "object H_Icons {",
        "    private fun icon(name: String, d: String): ImageVector =",
        "        ImageVector.Builder(name = name, defaultWidth = 24.dp, defaultHeight = 24.dp, viewportWidth = 24f, viewportHeight = 24f)",
        "            .addPath(",
        "                pathData = addPathNodes(d),",
        "                fill = null,",
        "                stroke = SolidColor(Color.White),",
        f"                strokeLineWidth = {STROKE}f,",
        "                strokeLineCap = StrokeCap.Round,",
        "                strokeLineJoin = StrokeJoin.Round,",
        "            )",
        "            .build()",
        "",
    ]
    for n, ds in icons.items():
        lines.append(f"    val {kotlin_name(n)}: ImageVector by lazy {{ icon(\"{n}\", \"{' '.join(ds)}\") }}")
    lines += ["", "    /** Every icon by its file name, for the sheet and the name check. */",
              "    val all: Map<String, () -> ImageVector> = mapOf("]
    lines += [f"        \"{n}\" to {{ {kotlin_name(n)} }}," for n in icons]
    lines += ["    )", "}", ""]
    return "\n".join(lines)


def windows_file(icons):
    lines = ["// Generated by H_MakeIcons.py from icons/src/*.svg. Change the SVG, run it again.",
             "// A plain script (the shell loads app.js without modules): H_ICONS = name -> svg markup, sized by the font (1em).",
             '"use strict";',
             "const H_ICONS = Object.freeze({"]
    for n, ds in icons.items():
        svg = (f'<svg class="hb-icon" data-icon="{n}" viewBox="0 0 24 24" width="1em" height="1em" fill="none" stroke="currentColor" '
               f'stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="{" ".join(ds)}"/></svg>')
        lines.append(f"\t\"{n}\": '{svg}',")
    lines += ["});", "", "/** The icon's markup; throws on a name we do not have, so a typo shows at once. */",
              "function hIcon(name) {", "\tconst svg = H_ICONS[name];",
              "\tif (!svg) throw new Error(\"no icon named \" + name);", "\treturn svg;", "}", ""]
    return "\n".join(lines)


def curves(d):
    """The same path with only M, L, C and Z: Windows' GDI+ has no SVG arcs."""
    toks, out, cur, start, i, cmd = tokens(d, []), [], (0.0, 0.0), (0.0, 0.0), 0, None
    def put(letter, *pts):
        out.append(letter + " ".join(f"{v:.3f}".rstrip("0").rstrip(".") for p in pts for v in p))
    while i < len(toks):
        if isinstance(toks[i], str):
            cmd = toks[i]
            i += 1
        a = toks[i:i + ARGS[cmd]]
        i += ARGS[cmd]
        if cmd == "M":
            cur = start = (a[0], a[1])
            put("M", cur)
            cmd = "L"
        elif cmd in ("L", "H", "V"):
            cur = (a[0], a[1]) if cmd == "L" else (a[0], cur[1]) if cmd == "H" else (cur[0], a[0])
            put("L", cur)
        elif cmd == "C":
            put("C", (a[0], a[1]), (a[2], a[3]), (a[4], a[5]))
            cur = (a[4], a[5])
        elif cmd == "Q":
            q, end = (a[0], a[1]), (a[2], a[3])
            put("C", *[tuple(p + (c - p) * 2 / 3 for p, c in zip(at, q)) for at in (cur, end)], end)
            cur = end
        elif cmd == "A":
            # a cubic through a quarter of an ellipse at most is off by less than a thousandth of its radius
            quarters = 4
            pts = arc_points(cur[0], cur[1], a[0], a[1], int(a[3]), int(a[4]), a[5], a[6], quarters * 3)
            for k in range(0, len(pts) - 1, 3):
                p0, p1, p2, p3 = pts[k:k + 4]
                put("C", *[tuple((-5 * w + 18 * x - 9 * y + 2 * z) / 6 for w, x, y, z in zip(*s)) for s in ((p0, p1, p2, p3), (p3, p2, p1, p0))], p3)
            cur = (a[5], a[6])
        elif cmd == "Z":
            out.append("Z")
            cur = start
        else:
            sys.exit(f"curves(): {cmd} is not handled yet")
    return " ".join(out)


def windows_code(icons):
    lines = ["// Generated by H_MakeIcons.py from icons/src/*.svg. Change the SVG, run it again.",
             "namespace H_BetterBot;", "",
             "/// <summary>Our outline icons as paths of M, L, C and Z on a 24 x 24 grid, for the controls H_IconPainter draws.</summary>",
             "public static class H_Icons", "{",
             "    public static readonly IReadOnlyDictionary<string, string> Paths = new Dictionary<string, string>", "    {"]
    lines += [f'        ["{n}"] = "{" ".join(curves(d) for d in ds)}",' for n, ds in icons.items()]
    return "\n".join(lines + ["    };", "}", ""])


def grouped(icons):
    groups = {g: [] for g, _ in GROUPS}
    groups["General"] = []
    for n in icons:
        g = next((g for g, rule in GROUPS if rule(n)), "General")
        groups[g].append(n)
    return {g: ns for g, ns in groups.items() if ns}


def sheet_html(icons):
    def svg(ds, px):
        return (f'<svg viewBox="0 0 24 24" width="{px}" height="{px}" fill="none" stroke="currentColor" stroke-width="1.75" '
                f'stroke-linecap="round" stroke-linejoin="round"><path d="{" ".join(ds)}"/></svg>')
    parts = []
    for g, names in grouped(icons).items():
        cells = []
        for n in names:
            rows = "".join(f'<div class="row" style="background:{bg}">{svg(icons[n], 20)}{svg(icons[n], 24)}{svg(icons[n], 32)}</div>'
                           for bg in ("#1c1c1c", "#2a2a2a"))
            cells.append(f'<div class="cell">{rows}<div class="name">{n}</div></div>')
        parts.append(f'<h2>{g} <span>{len(names)}</span></h2><div class="grid">{"".join(cells)}</div>')
    return f"""<!doctype html>
<html><head><meta charset="utf-8"><title>H Better Bot icons</title><style>
body {{ margin: 0; padding: 20px 24px 28px; background: #121212; color: #f5f5f5; font: 12px/1.3 system-ui, "Segoe UI", sans-serif; }}
h1 {{ font-size: 18px; font-weight: 600; margin: 0 0 4px; }}
p {{ margin: 0 0 8px; color: #a3a3a3; }}
h2 {{ font-size: 13px; font-weight: 600; margin: 18px 0 8px; letter-spacing: .02em; }}
h2 span {{ color: #a3a3a3; font-weight: 400; }}
.grid {{ display: grid; grid-template-columns: repeat(8, 1fr); gap: 8px; }}
.cell {{ border-radius: 8px; overflow: hidden; border: 1px solid #3a3a3a; }}
.row {{ display: flex; align-items: center; justify-content: space-evenly; height: 46px; color: #ffffff; }}
.name {{ padding: 4px 6px 5px; color: #d4d4d4; background: #1e1e1e; font-size: 11px; text-align: center; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }}
</style></head><body>
<h1>H Better Bot icons <span style="color:#a3a3a3;font-weight:400">{len(icons)}</span></h1>
<p>Each icon at 20, 24 and 32 px, white on #1c1c1c (top) and #2a2a2a (bottom). Stroke 1.75 on a 24 grid.</p>
{"".join(parts)}
</body></html>
"""


def render_png(html_path, png_path, height):
    if not EDGE.exists():
        sys.exit(f"Edge not found at {EDGE}")
    profile = tempfile.mkdtemp(prefix="hbb_icons_edge_")
    try:
        subprocess.run([str(EDGE), "--headless=new", "--disable-gpu", "--hide-scrollbars", f"--user-data-dir={profile}",
                        f"--screenshot={png_path}", f"--window-size=1400,{height}", html_path.as_uri()],
                       check=True, timeout=120, capture_output=True)
    finally:
        shutil.rmtree(profile, ignore_errors=True)
    if not png_path.exists():
        sys.exit("Edge wrote no picture")


def main():
    icons, problems = load_icons()
    used, kept = usage_names()
    if used is None:
        problems["usage-map.md"] = ["missing"]
    else:
        missing = sorted(used - icons.keys())
        if missing:
            problems["usage-map.md"] = [f"names icons that have no source: {', '.join(missing)}"]
        orphans = sorted(icons.keys() - used - kept)
        if orphans:
            problems.setdefault("usage-map.md", []).append(f"never mentions (give each a use or a reason): {', '.join(orphans)}")
        both = sorted(used & kept)
        if both:
            problems.setdefault("usage-map.md", []).append(f"both used and kept for later: {', '.join(both)}")
    if not icons:
        problems["src"] = ["no icons in src/"]
    if problems:
        print(f"FAIL: {sum(len(v) for v in problems.values())} problems")
        for name, errs in sorted(problems.items()):
            for e in errs:
                print(f"  {name}: {e}")
        sys.exit(1)

    table, component = svelte_files(icons)
    for folder in (OUT / "svelte", PAGE_KIT):
        folder.mkdir(parents=True, exist_ok=True)
        write(folder / "icons.ts", table)
        write(folder / "Icon.svelte", component)
    for folder in (OUT / "kotlin", PHONE_UI):
        folder.mkdir(parents=True, exist_ok=True)
        write(folder / "H_Icons.kt", kotlin_file(icons))
    for folder, code in ((OUT / "windows", OUT / "windows"), (WINDOWS / "wwwroot", WINDOWS)):
        folder.mkdir(parents=True, exist_ok=True)
        write(folder / "icons.js", windows_file(icons))
        write(code / "H_Icons.cs", windows_code(icons))
    html = OUT / "sheet.html"
    write(html, sheet_html(icons))
    print(f"OK: {len(icons)} icons, {len(used)} in use, {len(kept)} kept for later -> {OUT}")

    if "--png" in sys.argv:
        groups = grouped(icons)
        rows = sum(math.ceil(len(ns) / 8) for ns in groups.values())
        # a cell is about 117 px plus the 8 px row gap; a group title about 43 px; some room to spare at the bottom
        height = 110 + len(groups) * 45 + rows * 125
        render_png(html, OUT / "sheet.png", height)
        print(f"sheet: {OUT / 'sheet.png'} (1400 x {height})")


if __name__ == "__main__":
    main()
