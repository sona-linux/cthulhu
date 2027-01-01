#!/usr/bin/env python3
# Copyright (c) 2026 Storm Dragon
# Authors: Storm Dragon, Angus Kola
# SPDX-License-Identifier: GPL-3.0-or-later
"""Ignored applications receive Cthulhu's keys on a private i3/X11 session.

One fixture is an accessible GTK window, ignored by its AT-SPI name. The other
is a window without AT-SPI, ignored by its window class, like many games.
"""
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time

sys.dont_write_bytecode = True
from native_test_session import run_private_session
from native_x11 import count_records, wait_for

SETTINGS = '''schema-version = 3
active-profile = "default"

[applications]
"Example Ignored" = "ignored"
"ExampleGame" = "ignored"

[profiles.default.speech]
enabled = false
[profiles.default.sound]
enabled = false
[profiles.default.keyboard]
layout = 1
screen-reader-keys = ["Insert"]

[profiles.ignored]
ignore = true
'''


def gtk_window(name, log):
    import gi
    gi.require_version("Gtk", "3.0")
    from gi.repository import GLib, Gtk
    GLib.set_prgname(name)
    GLib.set_application_name(name)
    window = Gtk.Window(title=name + " Window")

    def pressed(widget, event):
        with open(log, "a", encoding="utf-8") as output:
            output.write(Gtk.accelerator_name(event.keyval, 0) + "\n")
        return False

    window.connect("key-press-event", pressed)
    window.add(Gtk.Button(label=name + " button"))
    window.show_all()
    Gtk.main()


def run_inside(directory):
    root = Path(directory)
    settings = root / "settings.toml"
    settings.write_text(SETTINGS)
    log = root / "cthulhu.log"
    log.touch()
    processes = []

    def launch(*command):
        process = subprocess.Popen(command, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        processes.append(process)
        return process

    def window_id(title):
        def search():
            result = subprocess.run(["xdotool", "search", "--onlyvisible", "--name", "^" + title + "$"],
                                    capture_output=True, text=True)
            return result.stdout.split()[0] if result.stdout.split() else None
        return wait_for(search, title + " missing")

    def focus(title):
        subprocess.run(["i3-msg", f'[title="^{title}$"] focus'], check=True, stdout=subprocess.DEVNULL)

    def commands():
        # A quick second press reports the date instead of the time.
        return count_records(log, '"keyboard command received"', '"command":"present-')

    def press():
        subprocess.run(["xdotool", "keydown", "Insert", "key", "t", "keyup", "Insert"], check=True)

    def keys(name):
        path = root / name
        return path.read_text() if path.exists() else ""

    try:
        i3Config = root / "i3.config"
        i3Config.write_text("font pango:monospace 8\nfocus_on_window_activation focus\n")
        launch("i3", "-c", str(i3Config))
        wait_for(lambda: subprocess.run(["i3-msg", "-t", "get_version"], capture_output=True).returncode == 0, "i3 missing")
        for name in ("Example Ordinary", "Example Ignored"):
            launch(sys.executable, __file__, "--window", name, str(root / (name + ".keys")))
            window_id(name + " Window")
        gameKeys = root / "game.keys"
        launch("xterm", "-class", "ExampleGame", "-name", "ExampleGame", "-title", "Example Game Window", "-e",
               sys.executable, "-c",
               "import sys, termios, tty\n"
               "tty.setraw(sys.stdin)\n"
               f"output = open({str(gameKeys)!r}, 'ab', buffering=0)\n"
               "while True: output.write(sys.stdin.buffer.raw.read(1))\n")
        window_id("Example Game Window")
        wait_for(gameKeys.exists, "game fixture not reading keys")
        reader = launch(os.environ["CTHULHU_BINARY"], "--config", str(settings), "--debug-file", str(log))
        focus("Example Ordinary Window")

        def command_works():
            before = commands()
            press()
            try:
                wait_for(lambda: commands() > before, "no command", timeout=0.5)
                return True
            except (AssertionError, RuntimeError, TimeoutError):
                return False

        wait_for(command_works, "reader commands never became available")

        def ordinary_keys():
            return keys("Example Ordinary.keys").splitlines().count("t")

        def ignored_keys():
            return keys("Example Ignored.keys").splitlines().count("t")

        def game_keys():
            return gameKeys.read_bytes().count(b"t")

        # Presses before the reader was ready reached the window. None may now.
        time.sleep(0.3)
        before = ordinary_keys()
        assert command_works() and ordinary_keys() == before, "ordinary window received a reader command"

        def handed_off(title, received):
            before = received()
            focus(title)

            def delivered():
                press()
                return received() > before

            wait_for(delivered, title + " never received the reader shortcut")
            # A press can race the focus change. Once handed off, the window
            # gets every one and the reader none.
            time.sleep(0.3)
            before, count = received(), commands()
            for _ in range(5):
                press()
            wait_for(lambda: received() == before + 5, title + " lost a reader shortcut")
            time.sleep(0.2)
            assert commands() == count, title + ": reader still handled its shortcut"
            assert reader.poll() is None, "reader exited"

        def resumed():
            focus("Example Ordinary Window")
            wait_for(command_works, "reader did not resume in the ordinary window")

        handed_off("Example Ignored Window", ignored_keys)
        print("PASS: application ignored by accessible name receives the reader shortcut", flush=True)
        resumed()
        handed_off("Example Game Window", game_keys)
        print("PASS: window without AT-SPI is ignored by window class", flush=True)
        # Straight from one ignored application to the other, then out again.
        handed_off("Example Ignored Window", ignored_keys)
        resumed()
        print("PASS: reader commands resume after leaving ignored applications", flush=True)
    except BaseException:
        print("\n".join(line for line in log.read_text().splitlines() if "ignored" in line or "suspended" in line)[-4000:],
              file=sys.stderr)
        raise
    finally:
        for process in reversed(processes):
            if process.poll() is None:
                process.terminate()
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait(timeout=5)


def main():
    if len(sys.argv) == 4 and sys.argv[1] == "--window":
        gtk_window(sys.argv[2], sys.argv[3])
        return
    if len(sys.argv) == 3 and sys.argv[1] == "--inside":
        run_inside(sys.argv[2])
        return
    with tempfile.TemporaryDirectory(prefix="cthulhu-ignored-") as directory:
        readFd, writeFd = os.pipe()
        server = subprocess.Popen(["Xvfb", "-displayfd", str(writeFd), "-screen", "0", "800x600x24", "-nolisten", "tcp"],
                                  pass_fds=(writeFd,), stderr=subprocess.DEVNULL)
        os.close(writeFd)
        try:
            with os.fdopen(readFd) as output:
                display = output.readline().strip()
            assert display, "Xvfb failed"
            environment = dict(os.environ, DISPLAY=":" + display, GDK_BACKEND="x11",
                               GTK_MODULES="gail:atk-bridge", XDG_SESSION_TYPE="x11")
            environment.pop("I3SOCK", None)
            run_private_session(["dbus-run-session", "--", sys.executable, str(Path(__file__).resolve()),
                                 "--inside", directory], env=environment, check=True, timeout=90)
        finally:
            server.terminate()
            server.wait(timeout=5)


if __name__ == "__main__":
    main()
