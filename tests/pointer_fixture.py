# Copyright (c) 2026 Storm Dragon
# Authors: Storm Dragon, Angus Kola
# SPDX-License-Identifier: GPL-3.0-or-later
"""GTK controls that report what real mouse clicks did to them."""
import json
import os
import sys

import gi

gi.require_version('Gtk', '3.0')
gi.require_version('Gdk', '3.0')
gi.require_version('GdkX11', '3.0')
from gi.repository import Gdk, GdkX11, GLib, Gtk
from Xlib import X, Xatom, display


def main():
    events = []

    def fail(*error):
        # GTK callbacks swallow exceptions; end instead of leaving the test waiting.
        sys.__excepthook__(*error)
        os._exit(1)

    sys.excepthook = fail
    window = Gtk.Window(title='Pointer fixture')
    window.set_decorated(False)
    window.set_default_size(400, 260)
    window.move(40, 30)
    box = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=12)
    window.add(box)
    buttons = {}

    def pressed(_widget, event, name):
        # GTK follows the second press of a double click with its own event.
        kind = 'double' if event.type == Gdk.EventType.DOUBLE_BUTTON_PRESS else 'press'
        events.append(f'{kind} {event.button} {name}')
        return False

    for name in ('Cancel', 'Save'):
        button = Gtk.Button(label=name)
        button.connect('button-press-event', pressed, name)
        button.connect('clicked', lambda _widget, name=name: events.append(f'clicked {name}'))
        box.pack_start(button, False, False, 0)
        buttons[name] = button
    text = Gtk.TextView()
    text.get_accessible().set_name('Notes')
    text.get_buffer().set_text('first line\nsecond line\nthird line')
    text.connect('button-press-event', pressed, 'Notes')

    def popup(_widget, menu):
        menu.connect('map', lambda _menu: events.append('menu open'))
        menu.connect('unmap', lambda _menu: events.append('menu closed'))

    text.connect('populate-popup', popup)
    box.pack_start(text, True, True, 0)
    window.show_all()
    Gdk.Display.get_default().sync()

    connection = display.Display()
    root = connection.screen().root
    clientId = GdkX11.X11Window.get_xid(window.get_window())
    client = connection.create_resource_object('window', clientId)
    root.change_property(connection.intern_atom('_NET_ACTIVE_WINDOW'), Xatom.WINDOW, 32, [clientId])
    client.change_property(connection.intern_atom('_NET_WM_PID'), Xatom.CARDINAL, 32, [os.getpid()])
    client.set_input_focus(X.RevertToParent, X.CurrentTime)
    connection.sync()

    def rectangle(widget):
        area = widget.get_allocation()
        if isinstance(widget, Gtk.TextView):
            _ok, x, y = widget.get_window(Gtk.TextWindowType.WIDGET).get_origin()
        else:
            _ok, x, y = widget.get_window().get_origin()
            x, y = x + area.x, y + area.y
        return [x, y, x + area.width, y + area.height]

    def caret():
        buffer = text.get_buffer()
        place = buffer.get_iter_at_mark(buffer.get_insert())
        area = text.get_iter_location(place)
        x, y = text.buffer_to_window_coords(Gtk.TextWindowType.WIDGET, area.x, area.y)
        left, top = rectangle(text)[:2]
        return dict(offset=place.get_offset(), y=[top + y, top + y + area.height], x=left + x)

    def state():
        pointer = root.query_pointer()
        buffer = text.get_buffer()
        reply = dict(events=list(events), pointer=[pointer.root_x, pointer.root_y], caret=caret(),
                     text=buffer.get_text(*buffer.get_bounds(), False),
                     bounds={name: rectangle(button) for name, button in buttons.items()})
        events.clear()
        return reply

    def command_ready(_source, condition):
        line = '' if condition & GLib.IO_HUP else sys.stdin.readline()
        if not line:
            Gtk.main_quit()
            return False
        command = json.loads(line)
        if command['action'] == 'focus':
            buttons.get(command['name'], text).grab_focus()
        elif command['action'] == 'caret':
            text.grab_focus()
            text.get_buffer().place_cursor(text.get_buffer().get_iter_at_offset(command['offset']))
        GLib.idle_add(lambda: print(json.dumps(state()), flush=True))
        return True

    GLib.idle_add(lambda: print(json.dumps(state()), flush=True))
    GLib.io_add_watch(sys.stdin, GLib.IO_IN | GLib.IO_HUP, command_ready)
    Gtk.main()
    connection.close()


if __name__ == '__main__':
    main()
