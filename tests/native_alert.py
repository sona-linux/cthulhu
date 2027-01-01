#!/usr/bin/env python3
"""Private Xvfb/AT-SPI proof for GTK alert message capture."""
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time

sys.dont_write_bytecode = True
from native_test_session import run_private_session

ROOT = Path(__file__).resolve().parents[1]


def inside():
    with tempfile.TemporaryDirectory(prefix="cthulhu-alert-i3-") as temporary:
        # Without a window manager, a window focused as soon as it is mapped
        # can lose its activation event, which no desktop does.
        config = Path(temporary) / "i3.config"
        config.write_text(f"font pango:monospace 10\nfocus_follows_mouse no\nipc-socket {temporary}/i3.sock\n")
        manager = subprocess.Popen(["i3", "-a", "-c", str(config)], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        try:
            deadline = time.monotonic() + 10
            while "0x" not in subprocess.check_output(["xprop", "-root", "_NET_SUPPORTING_WM_CHECK"], text=True):
                if time.monotonic() > deadline:
                    raise RuntimeError("private i3 window manager missing")
                time.sleep(0.02)
            run_tests()
        finally:
            manager.terminate()
            manager.wait(timeout=3)


def build_tests(directory, environment):
    """Compile first, so a slow build cannot use up a test's own time."""
    environment = dict(environment)
    environment.setdefault("GOCACHE", "/tmp/cthulhu-cache")
    for package in ("atspi", "review"):
        subprocess.run(["go", "test", "-c", "-o", str(Path(directory) / f"{package}.test"), f"./internal/{package}"],
                       cwd=ROOT, env=environment, check=True, timeout=300)


def run_test(package, name, environment):
    result = subprocess.run(
        [str(Path(environment["CTHULHU_ALERT_TESTS"]) / f"{package}.test"), "-test.run", f"^{name}$",
         "-test.count=1", "-test.timeout=20s", "-test.v"],
        cwd=ROOT / "internal" / package, env=environment, capture_output=True, text=True, timeout=25,
    )
    print(result.stdout, end="", flush=True)
    if result.returncode or f"--- PASS: {name}" not in result.stdout:
        raise RuntimeError(f"{name} failed or did not run: {result.stderr}")


def run_tests():
    fixture = subprocess.Popen([sys.executable, str(Path(__file__).with_name("gtk_alert.py"))])
    try:
        deadline = time.monotonic() + 10
        window = ""
        while time.monotonic() < deadline:
            result = subprocess.run(
                ["xdotool", "search", "--onlyvisible", "--name", "^Cthulhu Alert Probe$"],
                capture_output=True, text=True,
            )
            if result.returncode == 0:
                window = result.stdout.splitlines()[0]
                break
            time.sleep(0.02)
        if not window:
            raise RuntimeError("GTK alert probe window missing")
        environment = dict(os.environ, CTHULHU_ALERT_WINDOW=window)
        run_test("atspi", "TestNativeGTKAlertMessage", environment)
        environment["CTHULHU_NATIVE_YAD"] = "1"
        for name in ("TestNativeYADQuestionMessage", "TestNativeYADListMessage", "TestNativeYADPowerListMessage", "TestNativeYADListInitialRow"):
            run_test("atspi", name, environment)
        # Keep the radio fixture in the same private X11/AT-SPI session.
        environment["CTHULHU_NATIVE_RADIO"] = "1"
        run_test("atspi", "TestNativeGTKRadioGroupName", environment)
        environment["CTHULHU_NATIVE_WINDOW_TEXT"] = "1"
        run_test("review", "TestNativeGTKWindowStatusBarAndSelection", environment)
    finally:
        fixture.terminate()
        fixture.wait(timeout=3)


def main():
    if len(sys.argv) == 2 and sys.argv[1] == "--inside":
        inside()
        return
    with tempfile.TemporaryDirectory(prefix="cthulhu-alert-") as directory:
        build_tests(directory, os.environ)
        read_fd, write_fd = os.pipe()
        server = subprocess.Popen(
            ["Xvfb", "-displayfd", str(write_fd), "-screen", "0", "800x600x24", "-nolisten", "tcp"],
            pass_fds=(write_fd,), stderr=subprocess.DEVNULL,
        )
        os.close(write_fd)
        try:
            with os.fdopen(read_fd) as reader:
                display = reader.readline().strip()
            if not display:
                raise RuntimeError("Xvfb failed to start")
            environment = dict(os.environ, DISPLAY=":" + display, XDG_SESSION_TYPE="x11", CTHULHU_ALERT_TESTS=directory)
            environment.pop("DBUS_SESSION_BUS_ADDRESS", None)
            environment.pop("AT_SPI_BUS_ADDRESS", None)
            environment.pop("WAYLAND_DISPLAY", None)
            environment.pop("I3SOCK", None)
            run_private_session(
                ["dbus-run-session", "--", sys.executable, str(Path(__file__).resolve()), "--inside"],
                env=environment, check=True, timeout=50,
            )
        finally:
            server.terminate()
            server.wait(timeout=3)


if __name__ == "__main__":
    main()
