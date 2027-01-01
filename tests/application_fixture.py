"""Private X11 client for application matching and mouse tests."""
import json
import sys
from Xlib import X, XK, Xatom, display
connection = display.Display()
screen = connection.screen()
root = screen.root
window = root.create_window(20, 20, 240, 140, 0, screen.root_depth,
    X.InputOutput, X.CopyFromParent,
    event_mask=X.ButtonPressMask | X.ButtonReleaseMask | X.KeyPressMask | X.KeyReleaseMask)
window.set_wm_class("example-app", "example-app")
window.map()
activeAtom = connection.intern_atom("_NET_ACTIVE_WINDOW")
oldActive = root.get_full_property(activeAtom, X.AnyPropertyType)
root.change_property(activeAtom, Xatom.WINDOW, 32, [window.id])
window.set_input_focus(X.RevertToParent, X.CurrentTime)
connection.sync()
print(json.dumps({"window": window.id}), flush=True)
for line in sys.stdin:
    if line.strip() == "focus-other":
        other = root.create_window(300, 20, 240, 140, 0, screen.root_depth,
            X.InputOutput, X.CopyFromParent, event_mask=X.KeyPressMask | X.KeyReleaseMask)
        other.set_wm_class("other", "other")
        other.map()
        root.change_property(activeAtom, Xatom.WINDOW, 32, [other.id])
        other.set_input_focus(X.RevertToParent, X.CurrentTime)
        connection.sync()
        print(json.dumps({"focused": other.id}), flush=True)
        continue
    if line.strip() == "destroy":
        window.destroy()
        root.change_property(activeAtom, Xatom.WINDOW, 32, [0])
        root.set_input_focus(X.RevertToParent, X.CurrentTime)
        connection.sync()
        print(json.dumps({"destroyed": True}), flush=True)
        continue
    if line.strip() == "ungrab-client":
        window.ungrab_key(connection.keysym_to_keycode(XK.string_to_keysym("d")), X.ControlMask)
        connection.sync()
        print(json.dumps({"ungrabbed": True}), flush=True)
        continue
    if line.strip() in ("grab-root", "grab-client"):
        target = root if line.strip() == "grab-root" else window
        target.grab_key(connection.keysym_to_keycode(XK.string_to_keysym("d")), X.ControlMask,
                      False, X.GrabModeAsync, X.GrabModeAsync)
        connection.sync()
        print(json.dumps({"grabbed": True}), flush=True)
        continue
    if line.strip() == "wait-press":
        while True:
            event = connection.next_event()
            if event.type == X.ButtonPress:
                print(json.dumps({"pressed": True}), flush=True)
                break
        continue
    if line.strip() in ("other", "example-app"):
        window.set_wm_class(line.strip(), line.strip())
        connection.sync()
        print(json.dumps({"class": line.strip()}), flush=True)
        continue
    if line.strip() != "events":
        break
    connection.sync()
    events = []
    keys = []
    while connection.pending_events():
        event = connection.next_event()
        if event.type in (X.ButtonPress, X.ButtonRelease):
            events.append({"pressed": event.type == X.ButtonPress, "button": event.detail,
                           "x": event.root_x, "y": event.root_y, "state": event.state})
        if event.type in (X.KeyPress, X.KeyRelease):
            keys.append({"symbol": connection.keycode_to_keysym(event.detail, 0), "pressed": event.type == X.KeyPress})
    pointer = root.query_pointer()
    print(json.dumps({"events": events, "keys": keys, "mask": pointer.mask, "pointer": [pointer.root_x, pointer.root_y]}), flush=True)
# A stale active window misroutes keys and focus in later tests on this display.
if oldActive is None:
    root.delete_property(activeAtom)
else:
    root.change_property(activeAtom, oldActive.property_type, oldActive.format, oldActive.value)
connection.sync()
connection.close()
