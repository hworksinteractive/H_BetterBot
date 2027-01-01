"""Tests for H_BuildRobotZip + H_VerifyRobotZip: a good zip passes, and every rule catches its own broken zip.

Run: python -m unittest H_RobotZip_test   (from this folder)
"""

import json
import struct
import sys
import tempfile
import unittest
import zipfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import H_BuildRobotZip as builder  # noqa: E402
import H_VerifyRobotZip as verify  # noqa: E402

BUILT = "2026-12-30T02:00:00Z"
VERSION = "1.6.7"


def fake_elf(machine=0xB7, interp=False, size=3 << 20):
    phnum = 2 if interp else 1
    head = b"\x7fELF" + bytes([2, 1, 1, 0]) + bytes(8)
    head += struct.pack("<HHIQQQIHHHHHH", 2, machine, 1, 0, 64, 0, 0, 64, 56, phnum, 64, 0, 0)
    ph = struct.pack("<IIQQQQQQ", 1, 5, 0, 0, 0, 0, 0, 0x1000)
    if interp:
        ph += struct.pack("<IIQQQQQQ", 3, 4, 0, 0, 0, 0, 0, 1)
    data = head + ph
    return data + bytes(size - len(data))


class RobotZip(unittest.TestCase):
    def setUp(self):
        self.dir = Path(tempfile.mkdtemp())
        self.web = self.dir / "web"
        (self.web / "assets").mkdir(parents=True)
        (self.web / "index.html").write_bytes(b"<!doctype html><title>H Better Bot</title>\n")
        (self.web / "assets" / "app.js").write_bytes(b"console.log('hi')\n")
        (self.web / "assets" / "logo.png").write_bytes(b"\x89PNG\r\n\x1a\n" + bytes(32))
        self.bin = self.dir / "hbetterbot"
        self.bin.write_bytes(fake_elf())
        self.good = builder.build(self.bin, self.web, self.dir / "good.zip", VERSION, BUILT)

    def broken(self, change):
        """The good zip again with change(name, info, data) -> list of (name, mode, kind, data, system) or None to keep it."""
        out = self.dir / "broken.zip"
        with zipfile.ZipFile(self.good) as src, zipfile.ZipFile(out, "w") as dst:
            for info in src.infolist():
                data = src.read(info)
                kind = verify.kind_of(info)
                mode = (info.external_attr >> 16) & 0o7777
                got = change(info.filename, kind, mode, data)
                for name, m, k, d, system in (got if got is not None else [(info.filename, mode, kind, data, 3)]):
                    z = zipfile.ZipInfo(name, date_time=info.date_time)
                    z.create_system = system
                    z.external_attr = (({"D": 0o040000, "F": 0o100000, "L": 0o120000}[k] | m) << 16)
                    z.compress_type = zipfile.ZIP_DEFLATED if k == "F" else zipfile.ZIP_STORED
                    dst.writestr(z, d)
        return verify.problems(out)

    def expect(self, change, words):
        found = self.broken(change)
        self.assertTrue(any(words in p for p in found), f"wanted a problem with {words!r}, got {found}")

    def test_good_zip_passes(self):
        self.assertEqual(verify.problems(self.good), [])

    def test_same_input_same_zip(self):
        again = builder.build(self.bin, self.web, self.dir / "again.zip", VERSION, BUILT)
        self.assertEqual(Path(self.good).read_bytes(), Path(again).read_bytes())

    def test_texts_match_the_pinned_ones(self):
        with zipfile.ZipFile(self.good) as z:
            self.assertEqual(z.read("develop_tools/etc/sudoers.d/wlab-nopasswd"), verify.SUDOERS)
            self.assertEqual(z.read("develop_tools/etc/systemd/system/hbetterbot.service"), verify.UNIT)
            self.assertNotIn(b"\r", z.read("develop_tools/etc/init.d/S99hbetterbot"))

    def test_web_without_index_is_refused(self):
        (self.web / "index.html").unlink()
        with self.assertRaises(SystemExit):
            builder.build(self.bin, self.web, self.dir / "x.zip", VERSION, BUILT)

    def test_windows_web_build_is_made_unix(self):
        (self.web / "index.html").write_bytes(b"\xef\xbb\xbf<!doctype html>\r\n<title>H</title>\r\n")
        out = builder.build(self.bin, self.web, self.dir / "win.zip", VERSION, BUILT)
        self.assertEqual(verify.problems(out), [])
        with zipfile.ZipFile(out) as z:
            self.assertEqual(z.read(builder.INSTALL + "web/index.html"), b"<!doctype html>\n<title>H</title>\n")
            self.assertEqual(z.read(builder.INSTALL + "web/assets/logo.png"), b"\x89PNG\r\n\x1a\n" + bytes(32))

    def test_lone_cr_in_the_web_build_is_refused(self):
        (self.web / "index.html").write_bytes(b"<!doctype html>\r<title>H</title>\n")
        with self.assertRaises(SystemExit):
            builder.build(self.bin, self.web, self.dir / "x.zip", VERSION, BUILT)

    def test_x86_program_is_refused(self):
        self.bin.write_bytes(fake_elf(machine=0x3E))
        with self.assertRaises(SystemExit):
            builder.build(self.bin, self.web, self.dir / "x.zip", VERSION, BUILT)
        self.assertFalse((self.dir / "x.zip").exists())

    # one broken zip per rule
    def test_folder_mode(self):
        self.expect(lambda n, k, m, d: [(n, 0o700, k, d, 3)] if n == "develop_tools/etc/" else None, "develop_tools/etc/: D 0700")

    def test_link_as_file(self):
        self.expect(lambda n, k, m, d: [(n, 0o644, "F", d, 3)] if k == "L" else None, "must be L 0777")

    def test_link_target(self):
        self.expect(lambda n, k, m, d: [(n, m, k, b"/etc/hbetterbot.service", 3)] if k == "L" else None, "../hbetterbot.service")

    def test_crlf_hook(self):
        self.expect(lambda n, k, m, d: [(n, m, k, d.replace(b"\n", b"\r\n"), 3)] if n.endswith("S99hbetterbot") else None, "CR line endings")

    def test_bom(self):
        self.expect(lambda n, k, m, d: [(n, m, k, b"\xef\xbb\xbf" + d, 3)] if n.endswith("hbetterbot.json") else None, "BOM")

    def test_sudoers_changed(self):
        self.expect(lambda n, k, m, d: [(n, m, k, b"wlab ALL=(ALL) ALL\n", 3)] if n.endswith("wlab-nopasswd") else None, "wlab-nopasswd differs")

    def test_unit_changed(self):
        self.expect(lambda n, k, m, d: [(n, m, k, d.replace(b"oneshot", b"simple"), 3)] if n.endswith("system/hbetterbot.service") else None,
                    "hbetterbot.service differs")

    def test_entry_outside(self):
        self.expect(lambda n, k, m, d: [(n, m, k, d, 3), ("evil.sh", 0o755, "F", b"#!/bin/sh\n", 3)] if n == "develop_tools/" else None, "evil.sh: outside")

    def test_dotdot(self):
        self.expect(lambda n, k, m, d: [(n, m, k, d, 3), ("develop_tools/../x", 0o644, "F", b"x", 3)] if n == "develop_tools/" else None, "outside")

    def test_extra_system_file(self):
        self.expect(lambda n, k, m, d: [(n, m, k, d, 3), ("develop_tools/etc/hosts", 0o644, "F", b"1.2.3.4 x\n", 3)] if n == "develop_tools/etc/" else None, "not in the robot layout")

    def test_dynamic_program(self):
        self.expect(lambda n, k, m, d: [(n, m, k, fake_elf(interp=True), 3)] if n.endswith("hbetterbot/hbetterbot") else None, "dynamically")

    def test_wrong_machine(self):
        self.expect(lambda n, k, m, d: [(n, m, k, fake_elf(machine=0x3E), 3)] if n.endswith("hbetterbot/hbetterbot") else None, "not ARM64")

    def test_tiny_program(self):
        self.expect(lambda n, k, m, d: [(n, m, k, fake_elf(size=4096), 3)] if n.endswith("hbetterbot/hbetterbot") else None, "outside")

    def test_dos_entries(self):
        self.expect(lambda n, k, m, d: [(n, m, k, d, 0)] if n.endswith("S99hbetterbot") else None, "not made on Unix")

    def test_no_index(self):
        self.expect(lambda n, k, m, d: [] if n.endswith("web/index.html") else None, "web/index.html")

    def test_version_file(self):
        self.expect(lambda n, k, m, d: [(n, m, k, b"h-better-bot\n", 3)] if n.endswith("develop_version") else None, "develop_version")

    def test_version_file_names_us(self):
        with zipfile.ZipFile(self.good) as z:
            self.assertEqual(z.read("develop_tools/develop_version"), f"hbetterbot-installer\nversion={VERSION}\nbuilt={BUILT}\n".encode())
        old = b"other-installer\nbuilt=" + BUILT.encode() + b"\n"
        self.expect(lambda n, k, m, d: [(n, m, k, old, 3)] if n.endswith("develop_version") else None, "develop_version")

    def config(self, change):
        def swap(n, k, m, d):
            if n.endswith("hbetterbot.json"):
                cfg = json.loads(d)
                change(cfg)
                return [(n, m, k, json.dumps(cfg).encode(), 3)]
        return swap

    def test_new_installs_take_the_programs_topic(self):
        with zipfile.ZipFile(self.good) as z:
            cfg = json.loads(z.read(verify.INSTALL + "hbetterbot.json"))
        self.assertNotIn("baseTopic", cfg)
        self.assertEqual(cfg["mqttBroker"], "")
        self.expect(self.config(lambda c: c.update(baseTopic="other")), "baseTopic")

    def test_mqtt_stays_off_until_set_up(self):
        self.expect(self.config(lambda c: c.pop("mqttBroker")), "mqttBroker")

    def test_snake_case_keys_are_refused(self):
        self.expect(self.config(lambda c: c.update(web_static="/opt/wlab/sweepbot/hbetterbot/web")), "camelCase")

    def test_hook_rolls_back_only_to_a_slot(self):
        with zipfile.ZipFile(self.good) as z:
            hook = z.read("develop_tools/etc/init.d/S99hbetterbot")
        self.assertIn(b".a | .b)", hook)
        self.assertNotIn(b"\r", hook)

    def test_version_file_last(self):
        # moved to the front
        out = self.dir / "early.zip"
        with zipfile.ZipFile(self.good) as src, zipfile.ZipFile(out, "w") as dst:
            infos = src.infolist()
            last = [i for i in infos if i.filename.endswith("develop_version")]
            for info in infos[:1] + last + [i for i in infos[1:] if i not in last]:
                dst.writestr(info, src.read(info))
        self.assertTrue(any("last entry" in p for p in verify.problems(out)), verify.problems(out))
        with zipfile.ZipFile(self.good) as z:
            self.assertEqual(z.namelist()[-1], "develop_tools/develop_version")

    def test_twice(self):
        self.expect(lambda n, k, m, d: [(n, m, k, d, 3), (n, m, k, d, 3)] if n.endswith("hbetterbot.json") else None, "entries twice")

    def test_symlink_in_install(self):
        self.expect(lambda n, k, m, d: [(n, m, k, d, 3), (verify.INSTALL + "web/link", 0o777, "L", b"/etc/shadow", 3)] if n.endswith("web/") else None, "a symlink inside")

    def test_install_file_mode(self):
        self.expect(lambda n, k, m, d: [(n, 0o666, k, d, 3)] if n.endswith("assets/app.js") else None, "must be 0644")


if __name__ == "__main__":
    unittest.main()
