#!/usr/bin/env python3
# Copyright (c) 2026 Storm Dragon
# Authors: Storm Dragon, Angus Kola
# SPDX-License-Identifier: GPL-3.0-or-later
"""GTK window with selectable text and a status bar for native reading tests."""
import gi

gi.require_version("Gdk", "3.0")
gi.require_version("Gtk", "3.0")
from gi.repository import Gdk, Gtk

window = Gtk.Window(title="Window text probe")
window.set_default_size(500, 300)
window.connect("destroy", Gtk.main_quit)
box = Gtk.Box(orientation=Gtk.Orientation.VERTICAL)
view = Gtk.TextView()
view.set_accepts_tab(False)
view.get_accessible().set_name("Document")
text = view.get_buffer()
text.set_text("First line\nSecond line")
statusBar = Gtk.Statusbar()
statusBar.push(0, "Line 1, Column 1")
box.pack_start(view, True, True, 0)
box.pack_start(statusBar, False, False, 0)
window.add(box)


def on_key(_window, event):
    if event.keyval == Gdk.KEY_F6:
        text.select_range(text.get_iter_at_offset(6), text.get_iter_at_offset(17))
        return True
    return False


window.connect("key-press-event", on_key)
window.show_all()
view.grab_focus()
Gtk.main()
