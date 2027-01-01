"""Checks a robot install zip (developer/develop-tools-hbetterbot.zip on the stick) before it may be signed or copied.

The robot's stock hook copies develop_tools/ over its root file system with `cp -ar`, so a wrong mode on a
folder like etc/ or a CR in the boot hook can break the robot. Everything outside the install folder must
have exactly the kinds and modes listed in FIXED (the ones a real robot is known to take from a stick), with the
pinned unit and sudoers bytes; inside it, only the expected kinds of files.
Usage: python H_VerifyRobotZip.py <zip>
Exit 0 = good, 1 = problems (printed one per line).
"""

import json
import stat
import struct
import sys
import zipfile

INSTALL = "develop_tools/opt/wlab/sweepbot/hbetterbot/"

# name -> (kind, mode) for every entry outside INSTALL. D = folder, F = file, L = symlink.
FIXED = {
    "develop_tools/": ("D", 0o755),
    "develop_tools/develop_version": ("F", 0o644),
    "develop_tools/opt/": ("D", 0o755),
    "develop_tools/opt/wlab/": ("D", 0o755),
    "develop_tools/opt/wlab/sweepbot/": ("D", 0o755),
    INSTALL: ("D", 0o755),
    "develop_tools/etc/": ("D", 0o755),
    "develop_tools/etc/sudoers.d/": ("D", 0o755),
    "develop_tools/etc/sudoers.d/wlab-nopasswd": ("F", 0o440),
    "develop_tools/etc/systemd/": ("D", 0o755),
    "develop_tools/etc/systemd/system/": ("D", 0o755),
    "develop_tools/etc/systemd/system/hbetterbot.service": ("F", 0o644),
    "develop_tools/etc/systemd/system/multi-user.target.wants/": ("D", 0o755),
    "develop_tools/etc/systemd/system/multi-user.target.wants/hbetterbot.service": ("L", 0o777),
    "develop_tools/etc/init.d/": ("D", 0o755),
    "develop_tools/etc/init.d/S99hbetterbot": ("F", 0o755),
}

# Byte for byte: a broken sudoers file can stop sudo from working at all.
SUDOERS = b"wlab ALL=(ALL) NOPASSWD:ALL\n"
UNIT = (b"[Unit]\nDescription=H Better Bot\nAfter=app.service network.target\nWants=network.target\n\n"
        b"[Service]\nType=oneshot\nRemainAfterExit=yes\nUser=root\nExecStart=/etc/init.d/S99hbetterbot\n\n"
        b"[Install]\nWantedBy=multi-user.target\n")
LINK_TARGET = b"../hbetterbot.service"

TEXT_ENDINGS = (".html", ".js", ".mjs", ".css", ".json", ".svg", ".txt", ".map", ".webmanifest", ".service", ".sh")
TEXT_NAMES = {"develop_version", "S99hbetterbot", "wlab-nopasswd"}

MAX_ENTRIES = 2000
MAX_TOTAL = 200 << 20        # unpacked, all entries
BINARY_SIZE = (2 << 20, 80 << 20)

EM_AARCH64 = 0xB7
PT_INTERP = 3


def kind_of(info):
    mode = info.external_attr >> 16
    if stat.S_ISLNK(mode):
        return "L"
    if info.filename.endswith("/") or stat.S_ISDIR(mode):
        return "D"
    return "F"


def elf_problems(data):
    """A static 64-bit little-endian ARM program, which is what the robot runs."""
    if data[:4] != b"\x7fELF":
        return ["the robot program is not an ELF file"]
    if data[4] != 2 or data[5] != 1:
        return ["the robot program is not 64-bit little-endian"]
    e_type, e_machine = struct.unpack_from("<HH", data, 16)
    if e_machine != EM_AARCH64:
        return [f"the robot program is built for machine {e_machine:#x}, not ARM64 ({EM_AARCH64:#x})"]
    if e_type not in (2, 3):
        return [f"the robot program has ELF type {e_type}, not a program"]
    e_phoff, = struct.unpack_from("<Q", data, 32)
    e_phentsize, e_phnum = struct.unpack_from("<HH", data, 54)
    for i in range(e_phnum):
        off = e_phoff + i * e_phentsize
        if off + 4 > len(data):
            return ["the robot program's headers are cut off"]
        if struct.unpack_from("<I", data, off)[0] == PT_INTERP:
            return ["the robot program is linked dynamically (it needs a loader the robot may not have)"]
    return []


def problems(path):
    out = []
    try:
        z = zipfile.ZipFile(path)
    except (OSError, zipfile.BadZipFile) as e:
        return [f"not a zip: {e}"]
    infos = z.infolist()
    names = [i.filename for i in infos]
    if len(infos) > MAX_ENTRIES:
        out.append(f"{len(infos)} entries, more than {MAX_ENTRIES}")
    if sum(i.file_size for i in infos) > MAX_TOTAL:
        out.append(f"unpacked size over {MAX_TOTAL >> 20} MB")
    dupes = sorted({n for n in names if names.count(n) > 1})
    if dupes:
        out.append(f"entries twice: {dupes}")

    for i in infos:
        n = i.filename
        if not n.startswith("develop_tools/") or n.startswith("/") or "\\" in n or ".." in n.split("/"):
            out.append(f"{n}: outside develop_tools/")
            continue
        if i.create_system != 3:
            out.append(f"{n}: not made on Unix, so unzip ignores its mode")
        if i.compress_type not in (zipfile.ZIP_STORED, zipfile.ZIP_DEFLATED):
            out.append(f"{n}: compression {i.compress_type} the robot may not read")
        kind, mode = kind_of(i), (i.external_attr >> 16) & 0o7777
        if n in FIXED:
            want_kind, want_mode = FIXED[n]
            if kind != want_kind or mode != want_mode:
                out.append(f"{n}: {kind} {mode:04o}, must be {want_kind} {want_mode:04o}")
        elif n.startswith(INSTALL):
            if kind == "L":
                out.append(f"{n}: a symlink inside the install folder")
            elif kind == "D" and mode != 0o755:
                out.append(f"{n}: folder {mode:04o}, must be 0755")
            elif kind == "F" and n != INSTALL + "hbetterbot" and mode != 0o644:
                out.append(f"{n}: file {mode:04o}, must be 0644")
        else:
            out.append(f"{n}: not in the robot layout (system folders take nothing else)")

        base = n.rsplit("/", 1)[-1]
        if kind == "F" and (base in TEXT_NAMES or base.endswith(TEXT_ENDINGS)):
            data = z.read(i)
            if b"\r" in data:
                out.append(f"{n}: has CR line endings")
            if data.startswith(b"\xef\xbb\xbf"):
                out.append(f"{n}: starts with a BOM")

    if names and names[-1] != "develop_tools/develop_version":
        out.append("develop_version must be the last entry (a power cut while the robot unpacks the zip must never leave "
                   "it marked as installed without the boot hook)")
    missing = [n for n in FIXED if n not in names]
    if missing:
        out.append(f"missing: {missing}")
    for n, want in ((INSTALL + "hbetterbot", ("F", 0o755)), (INSTALL + "hbetterbot.json", ("F", 0o644)),
                    (INSTALL + "web/", ("D", 0o755)), (INSTALL + "web/index.html", ("F", 0o644))):
        if n not in names:
            out.append(f"missing: {n}")
        elif n == INSTALL + "hbetterbot":
            i = z.getinfo(n)
            if kind_of(i) != "F" or (i.external_attr >> 16) & 0o7777 != 0o755:
                out.append(f"{n}: must be a file with mode 0755")

    if out:
        return out

    if z.read("develop_tools/etc/sudoers.d/wlab-nopasswd") != SUDOERS:
        out.append("wlab-nopasswd differs from the pinned one (sudo can refuse to run with a bad file)")
    if z.read("develop_tools/etc/systemd/system/hbetterbot.service") != UNIT:
        out.append("hbetterbot.service differs from the pinned unit")
    if z.read("develop_tools/etc/systemd/system/multi-user.target.wants/hbetterbot.service") != LINK_TARGET:
        out.append("the .wants link must point at ../hbetterbot.service")
    hook = z.read("develop_tools/etc/init.d/S99hbetterbot")
    if not hook.startswith(b"#!/bin/sh\n"):
        out.append("S99hbetterbot must start with #!/bin/sh")
    version = z.read("develop_tools/develop_version").decode("utf-8", "replace")
    if not version.startswith("hbetterbot-installer\nversion=") or "\nbuilt=" not in version or not version.endswith("\n"):
        out.append("develop_version must read hbetterbot-installer / version=... / built=...")
    try:
        cfg = json.loads(z.read(INSTALL + "hbetterbot.json"))
        for key in ("webStatic", "runtimePath"):
            if not str(cfg.get(key, "")).startswith("/opt/wlab/sweepbot/hbetterbot/"):
                out.append(f"hbetterbot.json: {key} must be under /opt/wlab/sweepbot/hbetterbot/")
        if not cfg.get("mapDir"):
            out.append("hbetterbot.json: mapDir missing")
        snake = sorted(k for k in cfg if "_" in k)
        if snake:
            out.append(f"hbetterbot.json: {snake} (the program reads camelCase keys and refuses any other)")
        if "baseTopic" in cfg:
            out.append("hbetterbot.json: no baseTopic (a new install takes the program's own, hbetterbot)")
        if cfg.get("mqttBroker", None) != "":
            out.append('hbetterbot.json: mqttBroker must be "" (MQTT stays off until it is set up on the page)')
    except ValueError as e:
        out.append(f"hbetterbot.json: {e}")

    binary = z.getinfo(INSTALL + "hbetterbot")
    if not BINARY_SIZE[0] <= binary.file_size <= BINARY_SIZE[1]:
        out.append(f"the robot program is {binary.file_size} bytes, outside {BINARY_SIZE}")
    with z.open(binary) as f:
        head = f.read(64 * 1024)
    out += elf_problems(head)
    return out


def main(argv):
    if not argv or argv[0] in ("-h", "--help"):
        print(__doc__)
        return 0 if argv else 1
    found = problems(argv[0])
    for p in found:
        print("PROBLEM " + p)
    print(f"{argv[0]}: {'good' if not found else f'{len(found)} problem(s)'}")
    return 1 if found else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
