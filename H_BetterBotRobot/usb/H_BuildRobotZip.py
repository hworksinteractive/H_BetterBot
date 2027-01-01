"""Builds the robot install zip (on the stick: developer/develop-tools-hbetterbot.zip) on any system, Windows included.

Writes every entry itself: Unix modes, the systemd symlink and LF text never come from the file system, which on
Windows gets all three wrong. The boot hook, the unit, hbetterbot.json and the sudoers line are the files in robot/.
The result is checked with H_VerifyRobotZip before it is kept.

Usage: python H_BuildRobotZip.py --bin <arm64 robot program> --web <built web folder> --out <zip> --version 1.7.0
       [--built 2026-12-30T02:00:00Z]
"""

import argparse
import datetime
import os
import sys
import zipfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import H_VerifyRobotZip as verify  # noqa: E402

ROOT = "develop_tools/"
INSTALL = verify.INSTALL


def robot_files(folder):
    """The files in robot/ with LF line endings (a Windows checkout may have given them CRLF)."""
    def read(name):
        return (folder / name).read_bytes().removeprefix(b"\xef\xbb\xbf").replace(b"\r\n", b"\n")
    return {"json": read("hbetterbot.json"), "hook": read("S99hbetterbot"), "unit": read("hbetterbot.service"),
            "sudoers": read("wlab-nopasswd")}


def build(binary, web, out, version, built, files=HERE / "robot"):
    texts = robot_files(files)
    stamp = datetime.datetime.strptime(built, "%Y-%m-%dT%H:%M:%SZ")
    when = (max(stamp.year, 1980),) + stamp.timetuple()[1:6]
    if not (Path(web) / "index.html").is_file():
        raise SystemExit(f"{web}: no index.html (build the web page first)")

    def entry(z, name, mode, data=b"", kind="F"):
        info = zipfile.ZipInfo(name, date_time=when)
        info.create_system = 3
        type_bits = {"D": 0o040000, "F": 0o100000, "L": 0o120000}[kind]
        info.external_attr = ((type_bits | mode) << 16) | (0x10 if kind == "D" else 0)
        info.compress_type = zipfile.ZIP_DEFLATED if kind == "F" and data else zipfile.ZIP_STORED
        z.writestr(info, data)

    tmp = Path(str(out) + ".part")
    tmp.parent.mkdir(parents=True, exist_ok=True)
    with zipfile.ZipFile(tmp, "w") as z:
        entry(z, ROOT, 0o755, kind="D")
        for d in ("opt/", "opt/wlab/", "opt/wlab/sweepbot/"):
            entry(z, ROOT + d, 0o755, kind="D")
        entry(z, INSTALL, 0o755, kind="D")
        entry(z, INSTALL + "hbetterbot", 0o755, Path(binary).read_bytes())
        entry(z, INSTALL + "hbetterbot.json", 0o644, texts["json"])
        entry(z, INSTALL + "web/", 0o755, kind="D")
        for folder, dirs, files in os.walk(web):
            dirs.sort()
            rel = Path(folder).relative_to(web).as_posix()
            prefix = INSTALL + "web/" + ("" if rel == "." else rel + "/")
            if rel != ".":
                entry(z, prefix, 0o755, kind="D")
            for f in sorted(files):
                data = (Path(folder) / f).read_bytes()
                if f in verify.TEXT_NAMES or f.endswith(verify.TEXT_ENDINGS):
                    # a page built on Windows: same text, Unix line ends (a lone CR still fails the check)
                    data = data.removeprefix(b"\xef\xbb\xbf").replace(b"\r\n", b"\n")
                entry(z, prefix + f, 0o644, data)
        entry(z, ROOT + "etc/", 0o755, kind="D")
        entry(z, ROOT + "etc/sudoers.d/", 0o755, kind="D")
        entry(z, ROOT + "etc/sudoers.d/wlab-nopasswd", 0o440, texts["sudoers"])
        entry(z, ROOT + "etc/systemd/", 0o755, kind="D")
        entry(z, ROOT + "etc/systemd/system/", 0o755, kind="D")
        entry(z, ROOT + "etc/systemd/system/hbetterbot.service", 0o644, texts["unit"])
        entry(z, ROOT + "etc/systemd/system/multi-user.target.wants/", 0o755, kind="D")
        entry(z, ROOT + "etc/systemd/system/multi-user.target.wants/hbetterbot.service", 0o777, verify.LINK_TARGET,
              kind="L")
        entry(z, ROOT + "etc/init.d/", 0o755, kind="D")
        entry(z, ROOT + "etc/init.d/S99hbetterbot", 0o755, texts["hook"])
        # last: the robot's unzip writes entries in this order, so a power cut before the end leaves no
        # develop_version, and the stick simply runs again (first, a cut could leave the robot marked as installed
        # without the boot hook, and the stick refused until a factory reset). The robot only checks that it exists.
        entry(z, ROOT + "develop_version", 0o644, f"hbetterbot-installer\nversion={version}\nbuilt={built}\n".encode())

    found = verify.problems(tmp)
    if found:
        tmp.unlink()
        raise SystemExit("the zip failed its check, nothing kept:\n" + "\n".join("  " + p for p in found))
    os.replace(tmp, out)
    return out


def main():
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--bin", required=True, help="the robot program (static arm64)")
    ap.add_argument("--web", required=True, help="the built web folder (holds index.html)")
    ap.add_argument("--out", required=True, help="where the zip goes")
    ap.add_argument("--version", required=True, help="the H Better Bot version inside, written into develop_version")
    ap.add_argument("--built", default=datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
                    help="the build time written into develop_version and every entry (same input = same zip)")
    a = ap.parse_args()
    out = build(a.bin, a.web, a.out, a.version, a.built)
    print(f"built {out} ({Path(out).stat().st_size >> 10} KB), checked: good")


if __name__ == "__main__":
    main()
