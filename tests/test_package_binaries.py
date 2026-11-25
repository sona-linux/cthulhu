#!/usr/bin/env python3
"""Check package contents for sources before and after Remote input support."""

import os
from pathlib import Path
import subprocess
import tempfile
import unittest


MOCK_GO = '''#!/usr/bin/env python3
import os
from pathlib import Path
import sys
args = sys.argv[1:]
assert args[0] == "build"
assert os.environ.get("GOWORK") == "off", "build() must export GOWORK=off"
assert os.environ.get("GOTOOLCHAIN") == "local", "build() must export GOTOOLCHAIN=local"
assert Path(args[-1]).is_dir(), "build target is absent from this source version"
if args[-1] == os.environ.get("FAIL_BUILD_TARGET"):
    sys.exit(2)
target = Path(args[args.index("-o") + 1])
target.parent.mkdir(parents=True, exist_ok=True)
target.write_text("#!/bin/sh\\nexit 0\\n")
target.chmod(0o755)
'''


class PackageBinaryTests(unittest.TestCase):
    def test_checks_use_private_session_and_preserve_failure_status(self):
        root = Path(__file__).resolve().parents[1]
        recipes = sorted((root / "distro-packages").rglob("PKGBUILD"))
        for recipe in recipes:
            for exit_code in (0, 7):
                with self.subTest(recipe=recipe.parent.name, exit_code=exit_code), \
                        tempfile.TemporaryDirectory() as tmp:
                    work = Path(tmp)
                    (work / "cthulhu").mkdir()
                    desktop_runtime = work / "desktop-runtime"
                    desktop_runtime.mkdir()
                    canary = desktop_runtime / "canary"
                    canary.write_text("preserve\n")
                    runtime_record = work / "test-runtime"
                    tools = work / "tools"
                    tools.mkdir()
                    go = tools / "go"
                    go.write_text('''#!/usr/bin/env python3
import os
from pathlib import Path
import stat
import sys
assert sys.argv[1:] == ["test", "-tags", "brlapi", "./...", "-count=1"]
assert os.environ["GOWORK"] == "off"
for name in ("DISPLAY", "WAYLAND_DISPLAY", "AT_SPI_BUS_ADDRESS",
             "DBUS_STARTER_ADDRESS", "DBUS_STARTER_BUS_TYPE"):
    assert name not in os.environ, name
assert os.environ["DBUS_SESSION_BUS_ADDRESS"] != "unix:path=/nonexistent-desktop-bus"
runtime = Path(os.environ["XDG_RUNTIME_DIR"])
assert runtime != Path(os.environ["DESKTOP_RUNTIME"])
assert stat.S_IMODE(runtime.stat().st_mode) == 0o700
Path(os.environ["RUNTIME_RECORD"]).write_text(str(runtime))
sys.exit(int(os.environ["CHECK_EXIT_CODE"]))
''')
                    go.chmod(0o755)
                    environment = dict(
                        os.environ, PATH=f"{tools}:{os.environ['PATH']}", srcdir=str(work),
                        XDG_RUNTIME_DIR=str(desktop_runtime), DESKTOP_RUNTIME=str(desktop_runtime),
                        DISPLAY=":9999", WAYLAND_DISPLAY="wayland-fixture",
                        AT_SPI_BUS_ADDRESS="unix:path=/nonexistent-atspi-bus",
                        DBUS_SESSION_BUS_ADDRESS="unix:path=/nonexistent-desktop-bus",
                        DBUS_STARTER_ADDRESS="unix:path=/nonexistent-starter-bus",
                        DBUS_STARTER_BUS_TYPE="session", GOWORK="/nonexistent/go.work",
                        RUNTIME_RECORD=str(runtime_record), CHECK_EXIT_CODE=str(exit_code))
                    result = subprocess.run(
                        ["bash", "-ec", 'source "$1"\ncheck', "package-test", str(recipe)],
                        cwd=work, env=environment, capture_output=True, text=True, check=False)
                    self.assertEqual(result.returncode, exit_code, result.stderr)
                    self.assertFalse(Path(runtime_record.read_text()).exists())
                    self.assertEqual(canary.read_text(), "preserve\n")

    def test_build_and_install_source_supported_helpers(self):
        root = Path(__file__).resolve().parents[1]
        recipes = sorted((root / "distro-packages").rglob("PKGBUILD"))
        self.assertTrue(recipes)
        for recipe in recipes:
            for has_input, fail_input in ((False, False), (True, False), (True, True)):
                with self.subTest(recipe=recipe.parent.name, has_input=has_input,
                                  fail_input=fail_input), tempfile.TemporaryDirectory() as tmp:
                    work = Path(tmp)
                    source = work / "cthulhu"
                    binaries = ["cthulhu", "cthulhu-braille"]
                    if has_input:
                        binaries.append("cthulhu-input-helper")
                    for binary in binaries:
                        (source / "cmd" / binary).mkdir(parents=True)
                    for name in ("LICENSE", "AUTHORS"):
                        (source / name).write_text("fixture\n")
                    # A stale artifact must not enter an older source's package.
                    (source / "build").mkdir()
                    (source / "build" / "cthulhu-input-helper").write_text("stale")
                    tools = work / "tools"
                    tools.mkdir()
                    go = tools / "go"
                    go.write_text(MOCK_GO)
                    go.chmod(0o755)
                    stage = work / "package"
                    environment = dict(os.environ, PATH=f"{tools}:{os.environ['PATH']}",
                                       srcdir=str(work), pkgdir=str(stage))
                    if fail_input:
                        environment["FAIL_BUILD_TARGET"] = "./cmd/cthulhu-input-helper"
                    result = subprocess.run(
                        ["bash", "-ec", 'source "$1"\nbuild\ncd "$srcdir"\npackage',
                         "package-test", str(recipe)], cwd=work, env=environment,
                        capture_output=True, text=True, check=False)
                    if fail_input:
                        self.assertNotEqual(result.returncode, 0)
                        self.assertFalse(stage.exists())
                        continue
                    self.assertEqual(result.returncode, 0, result.stderr)
                    installed = stage / "usr/bin"
                    self.assertEqual(sorted(p.name for p in installed.iterdir()), sorted(binaries))
                    for binary in binaries:
                        self.assertTrue(os.access(installed / binary, os.X_OK))

    def test_patches_referenced_and_srcinfo_present(self):
        import re
        root = Path(__file__).resolve().parents[1]
        recipes = sorted((root / "distro-packages").rglob("PKGBUILD"))
        self.assertTrue(recipes)
        for recipe in recipes:
            with self.subTest(recipe=recipe.parent.name):
                text = recipe.read_text()
                source_block = re.search(r"^source=\((.*?)\)", text, re.S | re.M)
                self.assertIsNotNone(source_block)
                for patch in recipe.parent.glob("*.patch"):
                    self.assertIn(patch.name, source_block.group(1),
                                  f"unreferenced patch {patch.name}")
                srcinfo = recipe.parent / ".SRCINFO"
                self.assertTrue(srcinfo.is_file(), ".SRCINFO missing; run makepkg --printsrcinfo")
                content = srcinfo.read_text()
                pkgbase = re.search(r"^pkgbase=(\S+)", text, re.M)
                srcinfo_base = re.search(r"^pkgbase = (\S+)", content, re.M)
                self.assertIsNotNone(srcinfo_base)
                if pkgbase:
                    self.assertEqual(srcinfo_base.group(1), pkgbase.group(1).strip("'\""))
                self.assertRegex(content, r"(?m)^pkgname = \S+")


if __name__ == "__main__":
    unittest.main()
