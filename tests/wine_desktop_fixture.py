"""Drive two real Wine Access publishers on a synthetic X11 virtual desktop."""
import json
import os
from pathlib import Path
import subprocess
import sys


def worker(name, desktop, window, fifo):
    states = ["visible", "showing", "enabled", "sensitive"]
    root = {"id": 1, "role": "application", "children": [
        {"id": 2, "role": "frame", "name": name, "states": states,
         "x11Window": int(window), "x11Desktop": int(desktop), "children": [
             {"id": 3, "role": "button", "name": name + " control", "children": [],
              "states": states + ["focusable"], "location": [120, 120, 50, 30]}]}]}
    print(json.dumps({"type": "hello", "protocol": 1, "toolkit": "wine"}), flush=True)
    print(json.dumps({"type": "tree", "generation": 1, "focusedId": 0, "root": root}), flush=True)
    with open(fifo) as commands:
        for line in commands:
            print(line, end="", flush=True)


def owner(publisher, directory):
    # The test launches this process from a copy of Python named wine, to
    # exercise the real /proc executable and same-prefix identity checks.
    from Xlib import X, Xatom, display

    connection = display.Display()
    screen = connection.screen()
    root = screen.root
    desktop = root.create_window(50, 50, 800, 600, 0, screen.root_depth, X.InputOutput, X.CopyFromParent)
    desktop.change_property(connection.intern_atom("_NET_WM_PID"), Xatom.CARDINAL, 32, [os.getpid()])
    desktop.map()
    root.change_property(connection.intern_atom("_NET_ACTIVE_WINDOW"), Xatom.WINDOW, 32, [desktop.id])
    processes = []
    commands = {}
    try:
        for name in ("First", "Second"):
            window = desktop.create_window(40, 40, 400, 300, 0, screen.root_depth, X.InputOutput, X.CopyFromParent)
            window.map()
            connection.sync()
            fifo = Path(directory) / name
            os.mkfifo(fifo)
            process = subprocess.Popen([publisher, "--app-name", name, "--worker", sys.executable, __file__,
                                        "--worker", name, str(desktop.id), str(window.id), str(fifo)],
                                       stdout=subprocess.PIPE, text=True)
            processes.append(process)
            commands[name] = open(fifo, "w", buffering=1)
            if process.stdout.readline().strip() != "published":
                raise RuntimeError("publisher did not expose its tree")
        print("ready", flush=True)
        for line in sys.stdin:
            name, kind, rawId = line.split()
            commands[name].write(json.dumps({"type": kind, "id": int(rawId)}) + "\n")
    finally:
        for output in commands.values():
            output.close()
        for process in processes:
            process.terminate()
            try:
                process.wait(timeout=3)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait()
        connection.close()


if sys.argv[1] == "--worker":
    worker(*sys.argv[2:])
else:
    owner(*sys.argv[1:])
