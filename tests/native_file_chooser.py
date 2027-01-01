#!/usr/bin/env python3
# Copyright (c) 2026 Storm Dragon
# Authors: Storm Dragon, Angus Kola
# SPDX-License-Identifier: GPL-3.0-or-later
"""Upload and download dialogs of a Chromium browser through a private reader.

Chromium asks the desktop portal for file dialogs, so they belong to another
process than the browser. Without a portal it opens its own GTK dialog.
"""
import argparse
import json
import os
from pathlib import Path
import shutil
import signal
import subprocess
import sys
import tempfile
import time

sys.dont_write_bytecode = True
from native_browser import start_atspi_bus, stop_atspi_bus
from native_echo_preview import PreviewSpeechServer
from native_test_session import run_private_session
from native_x11 import wait_for

DIALOGS = ("portal", "gtk")
PORTAL = "xdg-desktop-portal-gtk"
CONTENTS = "Synthetic download contents."
PAGE = ("<!DOCTYPE html><meta charset=utf-8><title>File dialogs</title><h1>File dialogs</h1>"
        "<p><input type=file aria-label='Upload file' "
        "onchange=\"result.textContent = 'Received ' + this.files[0].name\"></p>"
        f"<p><a download=example-download.txt href='data:text/plain,{CONTENTS}'>Download example</a></p>"
        "<p id=result>Nothing received</p>")
# A session bus that cannot start a portal, as on a system without one.
BUS_WITHOUT_SERVICES = ('<busconfig><type>session</type><listen>unix:tmpdir=/tmp</listen><policy context="default">'
                        '<allow send_destination="*" eavesdrop="true"/><allow eavesdrop="true"/><allow own="*"/>'
                        '</policy></busconfig>')


def key(chord):
    subprocess.run(["xdotool", "key", chord], check=True)


def run_inside(kind):
    directory = Path(os.environ["CTHULHU_FILE_CHOOSER_EVIDENCE"])
    home = directory / "home"
    (home / "browser" / "Default").mkdir(parents=True)
    (home / "browser" / "Default" / "Preferences").write_text(json.dumps(
        {"download": {"prompt_for_download": True}}))
    for name in ("alpha-upload.txt", "beta-upload.txt"):
        (home / name).write_text("Synthetic upload contents.\n")
    page = directory / "page.html"
    page.write_text(PAGE)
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
    server = PreviewSpeechServer(directory / "speech.sock")
    log = directory / "reader.log"
    browserWindow = None
    atspi = start_atspi_bus()
    processes = []

    def dialog():
        """Title and owning program of the focused window, unless it is the browser's own.

        Chromium does not list its GTK dialogs under its accessible
        application, so ask the window manager instead of AT-SPI.
        """
        active = subprocess.run(["xdotool", "getactivewindow"], capture_output=True, text=True).stdout.strip()
        if not active or active == browserWindow:
            return None
        title, owner = (subprocess.run(["xdotool", query, active], capture_output=True, text=True).stdout.strip()
                        for query in ("getwindowname", "getwindowpid"))
        try:
            return title, os.readlink(f"/proc/{owner}/exe")
        except OSError:
            return None  # The dialog is opening or closing.

    def step(action, chord, *expected):
        offset = len(server.snapshot())

        def spoken():
            return " ".join(row["text"] for row in server.snapshot()[offset:])
        key(chord)
        deadline = time.monotonic() + 8
        while time.monotonic() < deadline and not all(text in spoken() for text in expected):
            time.sleep(0.02)
        time.sleep(0.6)  # Let trailing speech belong to this step.
        text = spoken()
        print(f"{kind}: {action}: {text!r}", flush=True)
        missing = [want for want in expected if want not in text]
        if missing:
            failures.append((action, missing))
        return text

    failures = []
    try:
        processes.append(subprocess.Popen(["i3", "-a", "-c", str(directory / "i3.config")],
                                          stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL))
        wait_for(lambda: "0x" in subprocess.check_output(
            ["xprop", "-root", "_NET_SUPPORTING_WM_CHECK"], text=True), "private WM missing")
        reader = subprocess.Popen(
            [os.environ["CTHULHU_BINARY"], "--config", str(directory / "settings.toml"), "--no-tentacles",
             "--speech-socket", str(directory / "speech.sock"), "--debug-file", str(log)],
            stdout=subprocess.DEVNULL, stderr=(directory / "reader-stderr.log").open("w"))
        processes.append(reader)
        wait_for(lambda: log.exists() and "remote D-Bus service ready" in log.read_text(), "private reader missing")
        browser = os.environ.get("CTHULHU_BROWSER") or shutil.which("brave") or "chromium"
        processes.append(subprocess.Popen(
            [browser, "--user-data-dir=" + str(home / "browser"), "--no-first-run", "--no-default-browser-check",
             "--disable-background-networking", "--disable-component-update", "--disable-sync",
             "--password-store=basic", "--force-renderer-accessibility", "--ozone-platform=x11",
             "--new-window", page.as_uri()],
            start_new_session=True, stdout=subprocess.DEVNULL, stderr=(directory / "browser.log").open("w")))

        def window():
            result = subprocess.run(["xdotool", "search", "--onlyvisible", "--name", "File dialogs"],
                                    capture_output=True, text=True)
            return result.stdout.split()[-1] if result.stdout.strip() else None
        browserWindow = wait_for(window, "browser window missing", timeout=30)
        subprocess.run(["xdotool", "windowactivate", "--sync", browserWindow], check=True)

        def page_ready():
            key("ctrl+Home")
            time.sleep(0.5)
            return any("File dialogs heading" in row["text"] or row["text"] == "heading level 1"
                       for row in server.snapshot())
        wait_for(page_ready, "page never answered", timeout=20)

        def open_dialog(action, *expected):
            offset = len(server.snapshot())
            step(action, "Return", *expected)
            title, owner = wait_for(dialog, f"{action}: no dialog", timeout=8)
            assert (Path(owner).name == PORTAL) == (kind == "portal"), (action, "dialog belongs to", owner)
            assert any(title in row["text"] for row in server.snapshot()[offset:]), (action, "title not spoken", title)

        def closed(action):
            wait_for(lambda: dialog() is None, f"{action}: dialog stayed open", timeout=8)

        step("upload button", "Tab", "Upload file", "No file chosen", "button")
        open_dialog("open upload dialog", "file chooser", "alpha-upload.txt")
        step("next file", "Down", "beta-upload.txt")
        step("previous file", "Up", "alpha-upload.txt")
        # A portal adds its own check box before the buttons.
        for _ in range(4):
            if "Cancel button" in step("next control", "Tab"):
                break
        else:
            failures.append(("dialog buttons", "Cancel button"))
        step("previous control", "shift+Tab")
        step("cancel upload", "Escape", "Upload file", "No file chosen")
        closed("cancel upload")

        open_dialog("open upload dialog again", "alpha-upload.txt")
        step("choose from the list", "Down", "beta-upload.txt")
        step("accept listed file", "Return", "Upload file", "beta-upload.txt")
        closed("accept listed file")

        open_dialog("open upload dialog for a path", "file chooser")
        step("location field", "ctrl+l", "text")
        subprocess.run(["xdotool", "type", "--delay", "35", str(home / "alpha-upload.txt")], check=True)
        step("accept typed path", "Return", "Upload file", "alpha-upload.txt")
        closed("accept typed path")

        step("download link", "Tab", "Download example", "link")
        open_dialog("open save dialog", "file chooser", "Name:", "example-download.txt")
        step("save", "Return", "Download example")
        closed("save")
        wait_for(lambda: any(path.read_text() == CONTENTS for path in home.rglob("example-download.txt")),
                 "download was not saved")
        assert reader.poll() is None, "the reader stopped"
        assert not failures, (kind, failures)
        print(f"PASS: {kind} file dialogs", flush=True)
    finally:
        (directory / "speech.json").write_text(json.dumps(server.snapshot(), indent=2))
        for process in reversed(processes):
            if process.poll() is None:
                try:
                    os.killpg(process.pid, signal.SIGTERM)
                except ProcessLookupError:
                    process.terminate()
        for process in processes:
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                process.kill()
        stop_atspi_bus(atspi)
        server.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("dialogs", nargs="*", default=[], help="portal, gtk; default: both")
    parser.add_argument("--inside")
    options = parser.parse_args()
    if options.inside:
        run_inside(options.inside)
        return
    if unknown := set(options.dialogs) - set(DIALOGS):
        parser.error("unknown dialogs: " + ", ".join(sorted(unknown)))
    for kind in options.dialogs or DIALOGS:
        with tempfile.TemporaryDirectory(prefix="cth-file-", dir="/tmp", ignore_cleanup_errors=True) as name:
            directory = Path(name)
            home = directory / "home"
            home.mkdir()
            # Services activated on the private bus inherit this environment.
            environment = dict(os.environ, XDG_SESSION_TYPE="x11", CTHULHU_FILE_CHOOSER_EVIDENCE=name, HOME=str(home),
                               XDG_CONFIG_HOME=str(home / ".config"), XDG_CACHE_HOME=str(home / ".cache"),
                               XDG_DATA_HOME=str(home / ".local/share"), GDK_BACKEND="x11",
                               GTK_MODULES="gail:atk-bridge", LC_ALL="C.UTF-8")
            environment.pop("I3SOCK", None)
            environment.setdefault("CTHULHU_BINARY", str(Path(__file__).resolve().parents[1] / "cthulhu"))
            bus = ["dbus-run-session"]
            if kind == "gtk":
                (directory / "bus.conf").write_text(BUS_WITHOUT_SERVICES)
                bus.append("--config-file=" + str(directory / "bus.conf"))
            try:
                run_private_session(["xvfb-run", "-a", "-s", "-screen 0 1280x900x24", *bus, "--", sys.executable,
                                     str(Path(__file__).resolve()), "--inside", kind],
                                    env=environment, check=True, timeout=120)
            finally:
                if keep := os.environ.get("CTHULHU_FILE_CHOOSER_LOG"):
                    for source in ("reader.log", "speech.json", "browser.log"):
                        if (directory / source).exists():
                            shutil.copyfile(directory / source, f"{keep}-{kind}-{source}")


if __name__ == "__main__":
    main()
