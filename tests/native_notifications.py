#!/usr/bin/env python3
"""Private Xvfb/AT-SPI proof for the Go notification-list helper."""
import json
import os
from pathlib import Path
import select
import subprocess
import sys

sys.dont_write_bytecode = True
from native_x11 import wait_for
from native_test_session import run_private_session


def inside():
    import pyatspi
    import gi
    gi.require_version("Gtk", "3.0")
    gi.require_version("Gdk", "3.0")
    from gi.repository import Gdk, Gtk

    binary = os.environ.get("CTHULHU_BINARY", str(Path(__file__).resolve().parents[1] / "cthulhu"))
    process = subprocess.Popen(
        [binary, "--notification-list-ui"], stdin=subprocess.PIPE,
        stdout=subprocess.PIPE, text=True,
    )

    def send(value):
        process.stdin.write(json.dumps(value) + "\n")
        process.stdin.flush()

    def request():
        assert select.select([process.stdout], [], [], 5)[0], "no notification-list request"
        return json.loads(process.stdout.readline())

    def walk(node):
        yield node
        for child in node:
            if child is not None:
                yield from walk(child)

    def find_window():
        for application in pyatspi.Registry.getDesktop(0):
            for node in application:
                if node and node.name == "2 notifications":
                    return node
        return None

    def press(node):
        assert node.queryComponent().grabFocus(), ("cannot focus", node.name)
        subprocess.run(["xdotool", "key", "--clearmodifiers", "space"], check=True)

    def refresh_controls():
        controls.clear()
        for node in walk(window):
            if node.name:
                controls.setdefault(node.name, node)

    def entry(identifier, message, received, can_control=False, actions=None):
        return {"id": identifier, "message": message, "received": received,
                "canControl": can_control, "actions": actions or []}

    initial = {
        "title": "2 notifications",
        "selected": "1",
        "entries": [
            entry("1", "Live message", "0 seconds ago", True, [
                {"key": "default", "label": "View"},
                {"key": "reply", "label": "Reply"},
            ]),
            entry("0", "Older\n\nmessage\t", "1 minute ago"),
        ],
    }
    try:
        send(initial)
        window = wait_for(find_window, "notification accessible window missing")
        nodes = list(walk(window))
        controls = {}
        for node in nodes:
            if node.name:
                controls.setdefault(node.name, node)

        table = next(node for node in nodes if node.getRole() == pyatspi.ROLE_TABLE)
        assert table.name == "2 notifications", table.name
        names = {node.name for node in nodes}
        assert table.queryTable().nColumns == 1, "notification split into multiple cells"
        assert table.queryTable().nRows == 2
        original_cells = [table.queryTable().getAccessibleAt(row, 0) for row in range(2)]
        for name in ("Live message, 0 seconds ago", "Older message, 1 minute ago",
                      "Copy", "Dismiss Notification", "Clear", "Close", "View", "Reply"):
            assert name in names, ("missing accessible name", name)
        interactive_roles = {
            pyatspi.ROLE_PUSH_BUTTON, pyatspi.ROLE_TABLE, pyatspi.ROLE_TABLE_CELL,
        }
        unnamed = sorted(node.getRoleName() for node in nodes
                         if node.getRole() in interactive_roles and not node.name)
        assert not unnamed, ("unnamed interactive controls", unnamed)
        assert "Dismiss Notification" in controls
        assert controls["Dismiss Notification"].getState().contains(pyatspi.STATE_SENSITIVE)

        xid = subprocess.check_output(
            ["xdotool", "search", "--onlyvisible", "--name", "^2 notifications$"], text=True,
        ).splitlines()[0]
        subprocess.run(["xdotool", "windowfocus", xid], check=True)
        assert table.queryComponent().grabFocus(), "cannot focus notification table"
        subprocess.run(["xdotool", "key", "--clearmodifiers", "Down"], check=True)
        wait_for(lambda: table.querySelection().getSelectedChild(0).name ==
                 "Older message, 1 minute ago", "Down did not move exactly one notification")
        assert not select.select([process.stdout], [], [], 0.1)[0], "navigation requested a host refresh"

        wait_for(lambda: "Notification is no longer available" in {
            node.name for node in walk(window)
        }, "unavailable action status missing")
        assert not controls["Dismiss Notification"].getState().contains(pyatspi.STATE_SENSITIVE)
        assert "View" not in {node.name for node in walk(window)}
        assert "Reply" not in {node.name for node in walk(window)}

        subprocess.run(["xdotool", "key", "--clearmodifiers", "Up"], check=True)
        wait_for(lambda: controls["Dismiss Notification"].getState().contains(pyatspi.STATE_SENSITIVE),
                 "live selection did not restore controls")
        assert original_cells == [table.queryTable().getAccessibleAt(row, 0) for row in range(2)], \
            "arrow navigation replaced accessible rows"
        refresh_controls()
        press(controls["Reply"])
        invoked = request()
        assert invoked == {"action": "reply", "selection": "1", "row": 0}, invoked
        send(dict(initial, selected="1"))
        refresh_controls()

        press(controls["Copy"])
        copied = request()
        assert copied == {"copy": True, "selection": "1"}, copied

        press(controls["Dismiss Notification"])
        dismissed = request()
        assert dismissed == {"dismiss": True, "selection": "1", "row": 0}, dismissed
        send({"title": "1 notification", "selected": "0",
              "entries": [entry("0", "Older\n\nmessage\t", "1 minute ago")]})
        refresh_controls()

        # Fill the history and navigate every row in both directions. No blank
        # stops, detached cells, or IPC requests should result from navigation.
        history = [entry(str(index), f"Message {index}\nbody", "1 minute ago")
                   for index in range(55)]
        send({"title": "55 notifications", "selected": "0", "entries": history})
        wait_for(lambda: table.queryTable().nRows == 55, "full history missing")
        assert table.queryComponent().grabFocus()
        cells = [table.queryTable().getAccessibleAt(row, 0) for row in range(55)]
        for key, rows in (("Down", range(1, 55)), ("Up", range(53, -1, -1))):
            for row in rows:
                subprocess.run(["xdotool", "key", "--clearmodifiers", key], check=True)
                expected = f"Message {row} body, 1 minute ago"
                wait_for(lambda: table.querySelection().getSelectedChild(0).name == expected,
                         f"{key} failed to select {expected}")
        assert cells == [table.queryTable().getAccessibleAt(row, 0) for row in range(55)], \
            "history navigation replaced accessible rows"
        assert not select.select([process.stdout], [], [], 0.1)[0], "history navigation used IPC"
        subprocess.run(["xdotool", "key", "--clearmodifiers", "End"], check=True)
        wait_for(lambda: table.querySelection().getSelectedChild(0).name ==
                 "Message 54 body, 1 minute ago", "End did not select the oldest notification")
        refresh_controls()
        press(controls["Copy"])
        assert request() == {"copy": True, "selection": "54"}, "copy lost the selected row"
        clipboard = Gtk.Clipboard.get(Gdk.SELECTION_CLIPBOARD).wait_for_text()
        assert clipboard == "Message 54\nbody\t1 minute ago", ("copy changed original text", clipboard)
        press(controls["Clear"])
        cleared = request()
        assert cleared == {"clear": True}, cleared
        send({"close": True})
        assert process.wait(timeout=5) == 0
        assert process.stdout.read() == "", "clear submitted extra requests"
        print("PASS: single-line notifications, stable full-history navigation, actions, original clipboard text, dismiss, clear")
    finally:
        if process.poll() is None:
            process.kill()
        process.wait(timeout=5)


def main():
    if "--inside" in sys.argv:
        inside()
        environment = dict(os.environ, CTHULHU_NATIVE_NOTIFICATIONS="1")
        environment.setdefault("CTHULHU_BINARY", str(Path(__file__).resolve().parents[1] / "cthulhu"))
        subprocess.run(["go", "test", "./internal/app", "-run", "^TestNativeNotificationListOutput$",
                        "-count=1", "-v"], cwd=Path(__file__).resolve().parents[1],
                       env=environment, check=True)
        return
    read_fd, write_fd = os.pipe()
    server = subprocess.Popen(
        ["Xvfb", "-displayfd", str(write_fd), "-screen", "0", "1024x768x24", "-nolisten", "tcp"],
        pass_fds=(write_fd,), stderr=subprocess.DEVNULL,
    )
    os.close(write_fd)
    try:
        with os.fdopen(read_fd) as reader:
            display = reader.readline().strip()
        assert display, "Xvfb failed"
        environment = dict(
            os.environ, DISPLAY=":" + display, GDK_BACKEND="x11",
            GTK_MODULES="gail:atk-bridge", GIO_USE_VFS="local", G_DEBUG="fatal-criticals",
        )
        for key in ("DBUS_SESSION_BUS_ADDRESS", "AT_SPI_BUS_ADDRESS", "WAYLAND_DISPLAY"):
            environment.pop(key, None)
        run_private_session(
            ["dbus-run-session", "--", sys.executable, str(Path(__file__).resolve()), "--inside"],
            env=environment, check=True, timeout=60,
        )
    finally:
        server.terminate()
        server.wait(timeout=5)


if __name__ == "__main__":
    main()
