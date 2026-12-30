#!/usr/bin/env python3
# Copyright (c) 2026 Storm Dragon
# Authors: Storm Dragon, Angus Kola
# SPDX-License-Identifier: GPL-3.0-or-later
"""Arrow keys speak in an editor whose page has just filled in its own text."""
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import time

sys.dont_write_bytecode = True
from native_echo_preview import PreviewSpeechServer
from native_test_session import run_private_session
from native_x11 import wait_for

PAGE = """<!DOCTYPE html><meta charset=utf-8><title>Page text probe</title>
<button>Before</button>
<div id=editor contenteditable=true role=textbox aria-multiline=true aria-label=Editor><p>First line</p><p>Second line</p><p>Third line</p></div>
<script>
const editor = document.getElementById('editor');
editor.addEventListener('focus', () => setTimeout(() => {
  for (const line of editor.children) line.firstChild.data += ' ready';
}, 300), {once: true});
</script>"""


def run_inside(directory):
    server = PreviewSpeechServer(directory / "speech.sock")
    log = directory / "reader.log"
    (directory / "settings.toml").write_text('''schema-version = 2
active-profile = "default"
[profiles.default.speech]
output-module = "main"
[profiles.default.braille]
enabled = false
[profiles.default.sound]
enabled = false
''')
    (directory / "i3.config").write_text(f"font pango:monospace 10\nipc-socket {directory / 'i3.sock'}\n")
    (directory / "page.html").write_text(PAGE)
    processes = []

    def start(*command):
        processes.append(subprocess.Popen(command, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL))

    def press(chord, expected):
        offset = len(server.snapshot())
        subprocess.run(["xdotool", "key", chord], check=True)
        wait_for(lambda: any(expected in row["text"] for row in server.snapshot()[offset:]),
                 f"{chord} did not speak {expected!r}", timeout=5)

    try:
        start("i3", "-a", "-c", str(directory / "i3.config"))
        wait_for(lambda: "0x" in subprocess.check_output(
            ["xprop", "-root", "_NET_SUPPORTING_WM_CHECK"], text=True), "private WM missing")
        start(os.environ["CTHULHU_BINARY"], "--config", str(directory / "settings.toml"), "--no-tentacles",
              "--speech-socket", str(directory / "speech.sock"), "--debug-file", str(log))
        wait_for(lambda: log.exists() and "remote D-Bus service ready" in log.read_text(), "private reader missing")
        start(os.environ.get("CTHULHU_BROWSER") or shutil.which("brave") or "chromium",
              f"--user-data-dir={directory / 'browser'}", "--no-first-run", "--no-default-browser-check",
              "--disable-background-networking", "--disable-component-update", "--disable-sync",
              "--password-store=basic", "--force-renderer-accessibility", "--ozone-platform=x11",
              "--new-window", (directory / "page.html").as_uri())
        wait_for(lambda: log.read_text().count('"type":"document:load-complete"'), "page did not load", timeout=30)
        press("Tab", "Before")
        press("Tab", "Focus mode")
        wait_for(lambda: log.read_text().count('"type":"object:text-changed:insert"') >= 3, "page did not fill its text")
        time.sleep(0.5)  # Let the page's own events drain before the first key.
        press("Down", "Second line ready")
        press("Down", "Third line ready")
        press("Up", "Second line ready")
        print("PASS: arrow keys after the page filled its own text", flush=True)
    finally:
        for process in reversed(processes):
            process.terminate()
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait(timeout=5)
        server.close()


def main():
    if sys.argv[1:2] == ["--inside"]:
        run_inside(Path(sys.argv[2]))
        return
    environment = dict(os.environ, XDG_SESSION_TYPE="x11")
    environment.pop("I3SOCK", None)
    environment.setdefault("CTHULHU_BINARY", str(Path(__file__).resolve().parents[1] / "cthulhu"))
    with tempfile.TemporaryDirectory(prefix="cthulhu-page-text-", dir="/tmp", ignore_cleanup_errors=True) as directory:
        run_private_session(["xvfb-run", "-a", "-s", "-screen 0 1280x900x24", "dbus-run-session", "--", sys.executable,
                             str(Path(__file__).resolve()), "--inside", directory], env=environment, check=True, timeout=120)


if __name__ == "__main__":
    main()
