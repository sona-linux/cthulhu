#!/usr/bin/env python3
# Copyright (c) 2026 Storm Dragon
# Authors: Storm Dragon, Angus Kola
# SPDX-License-Identifier: GPL-3.0-or-later
"""GTK list which clears and refills itself while shown, as FastSMRW 0.6.0 does."""
import os
import sys

import gi

gi.require_version("Atk", "1.0")
gi.require_version("Gtk", "3.0")
gi.require_version("GdkX11", "3.0")
from gi.repository import Atk, GdkX11, GLib, Gtk


window = Gtk.Window(title="Timeline refresh probe")
window.set_default_size(600, 400)
store = Gtk.ListStore(str)
table = Gtk.TreeView(model=store, headers_visible=False)
table.append_column(Gtk.TreeViewColumn("", Gtk.CellRendererText(), text=0))
table.get_accessible().set_name("Posts")
scroll = Gtk.ScrolledWindow()
scroll.add(table)
box = Gtk.Box(orientation=Gtk.Orientation.VERTICAL)
box.pack_start(scroll, True, True, 0)
# Its text arrives after every event of the command before it.
marker = Gtk.Label(label="Marker")
marker.get_accessible().set_role(Atk.Role.ALERT)
box.pack_start(marker, False, False, 0)
other = Gtk.Entry()
other.get_accessible().set_name("Timelines")
box.pack_start(other, False, False, 0)
window.add(box)
pendingInput = ""


def fill(label, count):
    # Removing the selected row makes GTK select the next one, so clearing
    # walks the selection through every remaining row.
    store.clear()
    for index in range(count):
        store.append([f"{label} post {index}"])
    table.set_cursor(0)


def receive_command(_source, _condition):
    global pendingInput
    content = os.read(sys.stdin.fileno(), 4096)
    if not content:
        Gtk.main_quit()
        return False
    pendingInput += content.decode()
    while "\n" in pendingInput:
        command, pendingInput = pendingInput.split("\n", 1)
        words = command.split()
        if words[0] == "fill":
            fill(words[1], int(words[2]))
        elif words[0] == "select":
            table.set_cursor(int(words[1]))
        elif words[0] == "focus":
            (table if words[1] == "list" else other).grab_focus()
        marker.set_text("Done " + command)
    return True


fill("First", 10)
window.show_all()
table.grab_focus()
GLib.io_add_watch(sys.stdin, GLib.IO_IN | GLib.IO_HUP, receive_command)
GLib.idle_add(lambda: print("ready", GdkX11.X11Window.get_xid(window.get_window()), flush=True) or False)
Gtk.main()
