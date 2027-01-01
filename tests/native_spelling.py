#!/usr/bin/env python3
# Copyright (c) 2026 Storm Dragon
# Authors: Storm Dragon, Angus Kola
# SPDX-License-Identifier: GPL-3.0-or-later
"""Real spelling dialogs through a private reader, checking what it speaks."""
import argparse
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import time

sys.dont_write_bytecode = True
from native_echo_preview import PreviewSpeechServer
from native_mozilla import write_profile
from native_test_session import run_private_session
from native_x11 import wait_for

APPLICATIONS = ("pluma", "libreoffice", "thunderbird")
# A repeated word must be announced again: only its position changes.
SENTENCE = "Ths is a tset tset tset qqxzvwjkqzxvqj here."
TEXT = f"Good line. {SENTENCE} Last bit."


def key(chord):
    subprocess.run(["xdotool", "key", "--clearmodifiers", chord], check=True)


def activate(name):
    def find():
        result = subprocess.run(["xdotool", "search", "--onlyvisible", "--name", name], capture_output=True, text=True)
        return result.stdout.split()[-1] if result.stdout.strip() else None
    window = wait_for(find, f"window missing: {name}", timeout=30)
    subprocess.run(["xdotool", "windowactivate", "--sync", window], check=True)
    return window


def start_pluma(directory, environment):
    settings = directory / "config" / "glib-2.0" / "settings"
    settings.mkdir(parents=True)
    (settings / "keyfile").write_text("[org/mate/pluma]\nactive-plugins=['spell']\n")
    document = directory / "example.txt"
    document.write_text(TEXT + "\n")
    environment.update(GSETTINGS_BACKEND="keyfile", GDK_BACKEND="x11")
    process = subprocess.Popen(["pluma", str(document)], env=environment, start_new_session=True,
                               stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    activate("example.txt")
    return process, "shift+F7", "alt+i"


def start_libreoffice(directory, environment):
    profile = directory / "profile" / "user"
    profile.mkdir(parents=True)
    (profile / "registrymodifications.xcu").write_text(
        '<oor:items xmlns:oor="http://openoffice.org/2001/registry">'
        '<item oor:path="/org.openoffice.Office.Common/Misc">'
        '<prop oor:name="FirstRun" oor:op="fuse"><value>false</value></prop>'
        '<prop oor:name="ShowTipOfTheDay" oor:op="fuse"><value>false</value></prop>'
        '</item><item oor:path="/org.openoffice.Setup/Product">'
        '<prop oor:name="ooSetupLastVersion" oor:op="fuse"><value>99.9</value></prop>'
        '</item></oor:items>', encoding="utf-8")
    document = directory / "example.txt"
    document.write_text(TEXT + "\n")
    environment.update(SAL_USE_VCLPLUGIN="gtk3", GDK_BACKEND="x11", GTK_MODULES="gail:atk-bridge")
    process = subprocess.Popen(
        ["libreoffice", "-env:UserInstallation=" + (directory / "profile").as_uri(), "--norestore",
         "--nofirststartwizard", "--writer", str(document)], env=environment, start_new_session=True,
        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    activate("example.txt")
    return process, "F7", "alt+i"


def start_thunderbird(directory, environment):
    write_profile(directory / "profile", "thunderbird")
    environment["MOZ_ACCESSIBILITY_ENABLED"] = "1"
    process = subprocess.Popen(["thunderbird", "--no-remote", "--profile", str(directory / "profile")],
                               env=environment, start_new_session=True,
                               stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    activate("Mozilla Thunderbird")
    time.sleep(2)
    key("ctrl+n")
    activate("Write")
    time.sleep(2)
    for text in ("username@example.invalid", None, "Example", TEXT):
        if text:
            subprocess.run(["xdotool", "type", "--clearmodifiers", "--delay", "25", text], check=True)
        if text != TEXT:
            key("Tab")
            time.sleep(0.4)
    return process, "ctrl+shift+p", "alt+i"


def run_inside(name):
    directory = Path(os.environ["CTHULHU_SPELLING_EVIDENCE"])
    (directory / "settings.toml").write_text('''schema-version = 2
active-profile = "default"
[profiles.default.speech]
output-module = "main"
[profiles.default.braille]
enabled = false
[profiles.default.sound]
enabled = false
[profiles.default.presentation.reading]
speak-misspelled-sentence = true
''')
    (directory / "i3.config").write_text(f"font pango:monospace 10\nipc-socket {directory / 'i3.sock'}\n")
    server = PreviewSpeechServer(directory / "speech.sock")
    log = directory / "reader.log"
    processes = [subprocess.Popen(["i3", "-a", "-c", str(directory / "i3.config")],
                                  stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)]

    def spoken(action, expected):
        offset = len(server.snapshot())
        action()
        # A first dialog can load dictionaries for several seconds. Then wait
        # for speech to settle, so a repeated announcement is caught too.
        deadline = time.monotonic() + 15
        while time.monotonic() < deadline and not any(
                expected in row["text"] for row in server.snapshot()[offset:]):
            time.sleep(0.05)
        time.sleep(1.5)
        return [row["text"] + (" [cut off]" if row["canceled"] else "") for row in server.snapshot()[offset:]]

    try:
        wait_for(lambda: "0x" in subprocess.check_output(
            ["xprop", "-root", "_NET_SUPPORTING_WM_CHECK"], text=True), "private WM missing")
        processes.append(subprocess.Popen(
            [os.environ["CTHULHU_BINARY"], "--config", str(directory / "settings.toml"), "--no-tentacles",
             "--speech-socket", str(directory / "speech.sock"), "--debug-file", str(log)],
            stdout=subprocess.DEVNULL, stderr=(directory / "reader-stderr.log").open("w")))
        wait_for(lambda: log.exists() and "remote D-Bus service ready" in log.read_text(), "private reader missing")
        environment = dict(os.environ, HOME=str(directory), XDG_CONFIG_HOME=str(directory / "config"),
                           XDG_CACHE_HOME=str(directory / "cache"), XDG_DATA_HOME=str(directory / "data"), LC_ALL="C.UTF-8")
        application, openDialog, ignore = {"pluma": start_pluma, "libreoffice": start_libreoffice,
                                           "thunderbird": start_thunderbird}[name](directory, environment)
        processes.append(application)
        time.sleep(1.5)
        key("ctrl+Home")
        time.sleep(1)
        steps = [("open", spoken(lambda: key(openDialog), "Misspelled word: "))]
        for label in ("second word", "same word again"):
            steps.append((label, spoken(lambda: key(ignore), "Misspelled word: ")))
        # Moving around the dialog must not repeat the word, and a button which
        # keeps or moves focus must still announce the same word again.
        offset = len(server.snapshot())
        for _ in range(14):
            key("Tab")
            time.sleep(0.4)
            if any(row["text"].startswith("Ignore") for row in server.snapshot()[offset:]):
                break
        moving = [row["text"] for row in server.snapshot()[offset:]]
        print(f"{name}: moving to Ignore: {moving}", flush=True)
        steps.append(("same word from button", spoken(lambda: key("space"), "Misspelled word: ")))
        steps.append(("no suggestions", spoken(lambda: key(ignore), "Misspelled word: ")))
        steps.append(("finished", spoken(lambda: key(ignore), "omplete")))
        for label, rows in steps:
            print(f"{name}: {label}: {rows}", flush=True)
        for (label, rows), word in zip(steps, ("Ths", "tset", "tset", "tset", "qqxzvwjkqzxvqj")):
            announced = [row for row in rows if "Misspelled word: " in row]
            assert announced == [f"Misspelled word: {word}"], (name, label, rows)
            # Letters are on by default and follow the word.
            following = rows[rows.index(announced[0]) + 1:]
            assert following[:len(word)] == list(word), (name, label, rows)
            sentences = [row for row in rows if row.startswith("Sentence: ")]
            # Thunderbird hides the message while it is being checked.
            expected = [] if name == "thunderbird" else [f"Sentence: {SENTENCE}"]
            assert sentences == expected, (name, label, rows)
        assert not any("Misspelled word: " in row for row in moving), (name, moving)
        assert "No suggestions." in steps[4][1], (name, steps[4])
        finished = steps[5][1]
        assert not any("Misspelled word: " in row for row in finished), (name, finished)
        assert any("omplete" in row for row in finished), (name, finished)
        print(f"PASS: {name} spelling dialog", flush=True)
    finally:
        for process in reversed(processes):
            process.terminate()
        for process in processes:
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                process.kill()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("applications", nargs="*", default=[], help="default: every installed application")
    parser.add_argument("--inside")
    options = parser.parse_args()
    if options.inside:
        run_inside(options.inside)
        return
    if unknown := set(options.applications) - set(APPLICATIONS):
        parser.error("unknown applications: " + ", ".join(sorted(unknown)))
    for name in options.applications or [name for name in APPLICATIONS if shutil.which(name)]:
        with tempfile.TemporaryDirectory(prefix="cthulhu-spelling-", dir="/tmp", ignore_cleanup_errors=True) as directory:
            environment = dict(os.environ, XDG_SESSION_TYPE="x11", CTHULHU_SPELLING_EVIDENCE=directory)
            environment.setdefault("CTHULHU_BINARY", str(Path(__file__).resolve().parents[1] / "cthulhu"))
            try:
                run_private_session(["xvfb-run", "-a", "-s", "-screen 0 1280x900x24", "dbus-run-session", "--", sys.executable,
                                     str(Path(__file__).resolve()), "--inside", name], env=environment, check=True, timeout=90)
            finally:
                if keep := os.environ.get("CTHULHU_SPELLING_LOG"):
                    log = Path(directory) / "reader.log"
                    if log.exists():
                        shutil.copyfile(log, f"{keep}-{name}.log")


if __name__ == "__main__":
    main()
