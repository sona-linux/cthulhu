#!/usr/bin/env python3
# Copyright (c) 2026 Storm Dragon
# Authors: Storm Dragon, Angus Kola
# SPDX-License-Identifier: GPL-3.0-or-later
"""Run the whole reader against a list which refills itself many times.

Each refresh must be answered, and arrowing afterwards must work. This caught
an endless loop in event delivery which the adapter test alone did not reach.
Set CTHULHU_BINARY, and optionally CTHULHU_TIMELINE_ROUNDS.
"""
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time

sys.dont_write_bytecode = True
from native_test_session import run_private_session
from native_x11 import wait_for


def inside(directory):
    root = Path(directory)
    rounds = int(os.environ.get("CTHULHU_TIMELINE_ROUNDS", "30"))
    log = root / "cthulhu.log"
    processes = []
    try:
        (root / "i3.conf").write_text("font pango:monospace 10\n")
        processes.append(subprocess.Popen(["i3", "-c", str(root / "i3.conf")], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL))
        wait_for(lambda: subprocess.run(["i3-msg", "-t", "get_workspaces"], capture_output=True).returncode == 0, "i3 startup")
        (root / "settings.toml").write_text('schema-version = 2\nactive-profile = "default"\n'
                                            "[profiles.default.speech]\nenabled = false\n"
                                            "[profiles.default.sound]\nenabled = false\n")
        processes.append(subprocess.Popen([os.environ["CTHULHU_BINARY"], "--config", str(root / "settings.toml"), "--debug-file", str(log)],
                                          stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL))
        wait_for(log.exists, "reader log")
        fixture = subprocess.Popen(["/usr/bin/python3", str(Path(__file__).with_name("gtk_timeline_refresh.py"))],
                                   stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
        processes.append(fixture)
        window = fixture.stdout.readline().split()[1]
        subprocess.check_call(["xdotool", "windowactivate", "--sync", window])
        reading = log.open()

        def answered(command):
            """Return how long the reader took to reach the event which ends a command."""
            reading.read()
            started = time.monotonic()
            fixture.stdin.write(command + "\n")
            fixture.stdin.flush()
            pending = ""
            while time.monotonic() - started < 15:
                pending += reading.read()
                *lines, pending = pending.split("\n")
                if any('"received accessibility event"' in line and "text-changed:insert" in line for line in lines):
                    return time.monotonic() - started
                time.sleep(0.005)
            raise AssertionError("the reader stopped answering at: " + command)

        wait_for(lambda: "gtk_timeline_refresh" in log.read_text(), "fixture focus")
        time.sleep(0.5)
        slowest = 0
        for number in range(rounds):
            slowest = max(slowest, answered(f"fill Round{number} 800"))
            time.sleep(0.05)
            answered("select 1")
            time.sleep(0.05)
        print(f"PASS: {rounds} refreshes of 800 rows, slowest {slowest:.2f} s")
    finally:
        for process in reversed(processes):
            process.kill()
            process.wait()


def main():
    if len(sys.argv) == 3 and sys.argv[1] == "--inside":
        inside(sys.argv[2])
        return
    with tempfile.TemporaryDirectory(prefix="cthulhu-timeline-") as directory:
        environment = dict(os.environ, XDG_SESSION_TYPE="x11")
        for name in ("DBUS_SESSION_BUS_ADDRESS", "AT_SPI_BUS_ADDRESS", "WAYLAND_DISPLAY", "I3SOCK"):
            environment.pop(name, None)
        run_private_session(["xvfb-run", "-a", "-s", "-screen 0 1280x1024x24", "dbus-run-session", "--",
                             sys.executable, str(Path(__file__).resolve()), "--inside", directory],
                            env=environment, check=True, timeout=100)


if __name__ == "__main__":
    main()
