#!/usr/bin/env python3
# Copyright (c) 2026 Storm Dragon
# Authors: Storm Dragon, Angus Kola
# SPDX-License-Identifier: GPL-3.0-or-later
"""Table cells outside browse mode, through a private reader and real programs."""
import argparse
import os
from pathlib import Path
import shutil
import signal
import subprocess
import sys
import tempfile
import time

sys.dont_write_bytecode = True
from native_echo_preview import PreviewSpeechServer
from native_mozilla import write_profile
from native_test_session import run_private_session
from native_x11 import wait_for

APPLICATIONS = ("gtk", "writer", "calc", "chromium", "firefox")
TABLE = ("<html><body><p>Before</p><table border=1>"
         "<tr><td>Name</td><td>Age</td><td>City</td></tr>"
         "<tr><td>Ann</td><td>30</td><td></td></tr>"
         "<tr><td colspan=2>Wide</td><td>Rome</td></tr></table><p>After</p></body></html>")
# One table of ordinary cells around a button, and one that can be edited.
PAGE = ("<!DOCTYPE html><meta charset=utf-8><title>Example tables</title><p>Before</p>"
        "<table><tr><th>Person</th><th>Years</th></tr><tr><td><button>Ann</button></td><td>30</td></tr></table>"
        "<div contenteditable=true role=textbox aria-multiline=true aria-label=Editor><p>Start</p>"
        "<table border=1><tr><td>One</td><td>Two</td></tr><tr><td>Three</td><td>Four</td></tr></table></div>")


def key(chord):
    # Cthulhu's own modifier is an ordinary key to xdotool.
    held = chord.startswith("Insert+")
    if held:
        subprocess.run(["xdotool", "keydown", "Insert"], check=True)
    subprocess.run(["xdotool", "key", *chord.removeprefix("Insert+").split()], check=True)
    if held:
        subprocess.run(["xdotool", "keyup", "Insert"], check=True)


def activate(name):
    def find():
        result = subprocess.run(["xdotool", "search", "--onlyvisible", "--name", name], capture_output=True, text=True)
        return result.stdout.split()[-1] if result.stdout.strip() else None
    window = wait_for(find, f"window missing: {name}", timeout=30)
    subprocess.run(["xdotool", "windowactivate", "--sync", window], check=True)


def office(directory, environment, *arguments):
    profile = directory / "profile" / "user"
    if not profile.exists():
        profile.mkdir(parents=True)
        (profile / "registrymodifications.xcu").write_text(
            '<oor:items xmlns:oor="http://openoffice.org/2001/registry">'
            '<item oor:path="/org.openoffice.Office.Common/Misc">'
            '<prop oor:name="FirstRun" oor:op="fuse"><value>false</value></prop>'
            '<prop oor:name="ShowTipOfTheDay" oor:op="fuse"><value>false</value></prop>'
            '</item><item oor:path="/org.openoffice.Setup/Product">'
            '<prop oor:name="ooSetupLastVersion" oor:op="fuse"><value>99.9</value></prop>'
            '</item></oor:items>', encoding="utf-8")
    environment.update(SAL_USE_VCLPLUGIN="gtk3", GDK_BACKEND="x11", GTK_MODULES="gail:atk-bridge")
    return ["libreoffice", "-env:UserInstallation=" + (directory / "profile").as_uri(), "--norestore",
            "--nofirststartwizard", *arguments]


def start(name, directory, environment):
    if name == "gtk":
        command, title = [sys.executable, str(Path(__file__).with_name("gtk_table.py"))], "Table presentation probe"
        environment["GTK_MODULES"] = "gail:atk-bridge"
    elif name == "writer":
        (directory / "example.html").write_text(TABLE)
        subprocess.run(office(directory, environment, "--headless", "--infilter=HTML (StarWriter)", "--convert-to",
                              "odt", "--outdir", str(directory), str(directory / "example.html")),
                       env=environment, check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=60)
        command, title = office(directory, environment, "--writer", str(directory / "example.odt")), "example.odt"
    elif name in ("chromium", "firefox"):
        page, title = directory / "example.html", "Example tables"
        page.write_text(PAGE)
        environment["GDK_BACKEND"] = "x11"
        if name == "firefox":
            write_profile(directory / "browser", "firefox")
            environment["MOZ_ACCESSIBILITY_ENABLED"] = "1"
            command = ["firefox", "--no-remote", "--profile", str(directory / "browser"), page.as_uri()]
        else:
            command = [os.environ.get("CTHULHU_BROWSER") or shutil.which("brave") or "chromium",
                       "--user-data-dir=" + str(directory / "browser"), "--no-first-run", "--no-default-browser-check",
                       "--disable-background-networking", "--disable-component-update", "--disable-sync",
                       "--password-store=basic", "--force-renderer-accessibility", "--ozone-platform=x11",
                       "--new-window", page.as_uri()]
    else:
        shutil.copyfile(Path(__file__).with_name("libreoffice.fods"), directory / "example.fods")
        command, title = office(directory, environment, "--calc", str(directory / "example.fods")), "example.fods"
    process = subprocess.Popen(command, env=environment, start_new_session=True,
                               stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    activate(title)
    return process


BROWSER = [
    # Browse mode uses the same keys, and now has the row and column commands.
    ("ctrl+Home", "", None),
    ("t", "able", None),
    ("alt+shift+Home", "Person Row 1, column 1.", None),
    ("Insert+alt+shift+Right", "Years", None),
    ("Insert+alt+shift+Down", "30", None),
    ("Insert+alt+r", "Ann, 30. Row 2.", None),
    ("Insert+alt+c", "Years, 30. Column 2.", None),
    # Outside browse mode, reading leaves the button focused. A second press
    # keeps focus mode while moving between controls.
    ("Insert+a a", "ocus mode", None),
    ("Tab", "Editor", None),
    ("shift+Tab", "Ann", None),
    ("alt+shift+Right", "30 Row 2, column 2.", None),
    ("alt+shift+Up", "Years Row 1, column 2.", None),
    ("Insert+alt+r", "Person, Years, Row 1.", None),
    # The editor's caret follows, and typing lands there.
    ("Tab", "Editor", None),
    ("Down", "", None),
    # Chromium can stay silent for the first caret move after a page loads.
    ("alt+shift+Right", "Two Row 1, column 2.", None),
    ("alt+shift+Down", "Four Row 2, column 2.", None),
    ("x", "x", None),
    ("alt+shift+Left", "Three Row 2, column 1.", None),
    ("alt+shift+Right", "xFour Row 2, column 2.", None),
]

# Keys to repeat until the document answers, however long the program loads.
READY = {
    "writer": (("ctrl+Home", "Down"), "Name"),
    "calc": (("Right", "Left"), "A1"),
}

# Each step is a key, the speech it must cause, and text it must not cause.
STEPS = {
    "chromium": BROWSER,
    # Firefox reports typing in a table cell inside an editor by its caret only.
    "firefox": [(chord, "" if chord == "x" else expected, unwanted) for chord, expected, unwanted in BROWSER],
    # The window manager owns Alt+Shift+Up here, so it keeps that key.
    "gtk": [
        ("Down", "Beta", None),
        ("alt+shift+Right", "Shortcut Row 2, column 2.", "Beta"),
        ("alt+shift+Right", "End of row.", None),
        ("alt+shift+Home", "Alpha Row 1, column 1.", None),
        ("alt+shift+Down", "Beta Row 2, column 1.", None),
        ("alt+shift+Down", "Bottom of column.", None),
        ("Insert+alt+shift+Up", "Alpha Row 1, column 1.", None),
        ("Insert+alt+shift+Right", "Document Row 1, column 2.", None),
        ("Insert+alt+r", "Alpha, Document, Row 1.", None),
        ("Insert+alt+c", "Document, Shortcut, Column 2.", None),
        # The selection never moved, so an arrow continues from Beta.
        ("Up", "Alpha", None),
        # Clicking uses the reviewed cell, not the selected row.
        ("Insert+alt+shift+Down", "Beta Row 2, column 1.", None),
        ("KP_Divide", "Beta, Shortcut", None),
    ],
    "writer": [
        ("ctrl+Home", "", None),
        ("Down", "Name", None),
        ("alt+shift+Right", "Age B1", None),
        ("alt+shift+Down", "30 B2", None),
        ("alt+shift+Right", "blank C2", None),
        ("alt+shift+Right", "End of row.", None),
        ("alt+shift+End", "Rome B3", None),
        ("alt+shift+Left", "Wide", None),
        ("alt+shift+Up", "30 B2", None),
        ("Insert+alt+shift+Right", "blank C2", None),
        ("Insert+alt+r", "Ann, 30, blank, Row 2.", None),
        ("Insert+alt+c", "City, blank, Rome, Column 3.", None),
        # The caret really followed: typing lands in C2.
        ("x", "x", None),
        ("alt+shift+Left", "30 B2", None),
        ("alt+shift+Right", "x C2", None),
    ],
    "calc": [
        ("Right", "B1", None),
        ("Left", "A1", None),
        ("Insert+alt+r", "Row 1.", None),
        # The sheet keeps its own keys.
        ("alt+shift+Right", "alt", "arrow keys"),
        ("Insert+alt+c", "Column A.", None),
        ("Insert+alt+shift+Right", "Use the arrow keys to move between cells.", None),
        ("Insert+shift+s", "No selected text.", None),
        ("shift+Right", "selected", None),
        ("Insert+shift+s", "Cells A1 to B1 selected.", None),
        ("shift+ctrl+space", "selected", None),
        ("Insert+shift+s", "All cells selected.", None),
    ],
}


def run_inside(name):
    directory = Path(os.environ["CTHULHU_TABLES_EVIDENCE"])
    (directory / "settings.toml").write_text('''schema-version = 2
active-profile = "default"
[profiles.default.speech]
output-module = "main"
[profiles.default.braille]
enabled = false
[profiles.default.sound]
enabled = false
''')
    binding = "bindsym Mod1+Shift+Up nop\n" if name == "gtk" else ""
    (directory / "i3.config").write_text(
        f"font pango:monospace 10\nipc-socket {directory / 'i3.sock'}\n{binding}")
    server = PreviewSpeechServer(directory / "speech.sock")
    log = directory / "reader.log"
    processes = [subprocess.Popen(["i3", "-a", "-c", str(directory / "i3.config")],
                                  stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)]
    failures = []
    try:
        wait_for(lambda: "0x" in subprocess.check_output(
            ["xprop", "-root", "_NET_SUPPORTING_WM_CHECK"], text=True), "private WM missing")
        reader = subprocess.Popen(
            [os.environ["CTHULHU_BINARY"], "--config", str(directory / "settings.toml"), "--no-tentacles",
             "--speech-socket", str(directory / "speech.sock"), "--debug-file", str(log)],
            stdout=subprocess.DEVNULL, stderr=(directory / "reader-stderr.log").open("w"))
        processes.append(reader)
        wait_for(lambda: log.exists() and "remote D-Bus service ready" in log.read_text(), "private reader missing")
        environment = dict(os.environ, HOME=str(directory), XDG_CONFIG_HOME=str(directory / "config"),
                           XDG_CACHE_HOME=str(directory / "cache"), XDG_DATA_HOME=str(directory / "data"), LC_ALL="C.UTF-8")
        processes.append(start(name, directory, environment))
        time.sleep(2)
        if name in READY:
            chords, answer = READY[name]

            def answered():
                for chord in chords:
                    key(chord)
                # Keys sent to a busy program queue up and arrive much later.
                quiet = time.monotonic()
                spoken = len(server.snapshot())
                while time.monotonic() - quiet < 2:
                    if len(server.snapshot()) != spoken:
                        spoken, quiet = len(server.snapshot()), time.monotonic()
                    time.sleep(0.05)
                return any(answer in row["text"] for row in server.snapshot())
            wait_for(answered, f"{name} document never answered", timeout=40)
        for chord, expected, unwanted in STEPS[name]:
            offset = len(server.snapshot())

            def spoken():
                # Chunks of one announcement arrive as separate rows.
                return " ".join(row["text"] for row in server.snapshot()[offset:])
            key(chord)
            deadline = time.monotonic() + 3
            while time.monotonic() < deadline and expected not in spoken():
                time.sleep(0.02)
            time.sleep(0.6)  # Catch the same cell being spoken twice.
            text = spoken()
            wrong = expected not in text or unwanted and unwanted in text or (
                # Nothing but a merged cell's span follows the cell.
                chord.startswith("alt+shift") and expected != "Wide" and not text.endswith(expected))
            print(f"{name}: {chord}: {text!r}{'  WRONG, expected ' + repr(expected) if wrong else ''}", flush=True)
            if wrong:
                failures.append(chord)
        assert reader.poll() is None, "the reader stopped"
        assert not failures, (name, failures)
        print(f"PASS: {name} table cells", flush=True)
    finally:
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


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("applications", nargs="*", default=[], help="default: every program")
    parser.add_argument("--inside")
    options = parser.parse_args()
    if options.inside:
        run_inside(options.inside)
        return
    if unknown := set(options.applications) - set(APPLICATIONS):
        parser.error("unknown applications: " + ", ".join(sorted(unknown)))
    for name in options.applications or APPLICATIONS:
        with tempfile.TemporaryDirectory(prefix="cthulhu-tables-", dir="/tmp", ignore_cleanup_errors=True) as directory:
            environment = dict(os.environ, XDG_SESSION_TYPE="x11", CTHULHU_TABLES_EVIDENCE=directory)
            environment.pop("I3SOCK", None)
            environment.setdefault("CTHULHU_BINARY", str(Path(__file__).resolve().parents[1] / "cthulhu"))
            try:
                run_private_session(["xvfb-run", "-a", "-s", "-screen 0 1280x900x24", "dbus-run-session", "--", sys.executable,
                                     str(Path(__file__).resolve()), "--inside", name], env=environment, check=True, timeout=120)
            finally:
                if keep := os.environ.get("CTHULHU_TABLES_LOG"):
                    log = Path(directory) / "reader.log"
                    if log.exists():
                        shutil.copyfile(log, f"{keep}-{name}.log")


if __name__ == "__main__":
    main()
