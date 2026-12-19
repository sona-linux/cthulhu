#!/usr/bin/env python3
"""Focus a child window and acknowledge real Tab/Escape delivery to it."""

import select
import sys

from Xlib import X, XK, display


def main() -> None:
    connection = display.Display()
    parent = connection.create_resource_object("window", int(sys.argv[1]))
    child = parent.create_window(
        0, 0, 1, 1, 0, X.CopyFromParent,
        X.InputOutput, X.CopyFromParent,
        event_mask=X.KeyPressMask | X.KeyReleaseMask,
    )
    names = {connection.keysym_to_keycode(XK.string_to_keysym(name)): name
             for name in ("Tab", "Escape")}
    try:
        child.map()
        child.set_input_focus(X.RevertToParent, X.CurrentTime)
        connection.sync()
        # The event mask is installed before readiness is published.
        print(child.id, flush=True)
        while True:
            while connection.pending_events():
                event = connection.next_event()
                if event.type == X.KeyPress and event.detail in names:
                    print(names[event.detail], flush=True)
            ready, _, _ = select.select([sys.stdin, connection], [], [])
            if sys.stdin in ready:
                sys.stdin.readline()
                break
    finally:
        parent.set_input_focus(X.RevertToParent, X.CurrentTime)
        child.destroy()
        connection.sync()
        connection.close()


if __name__ == "__main__":
    main()
