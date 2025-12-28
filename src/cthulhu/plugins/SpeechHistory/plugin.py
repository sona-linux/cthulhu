#!/usr/bin/env python3
#
# Copyright (c) 2025 Stormux
#
# This library is free software; you can redistribute it and/or
# modify it under the terms of the GNU Lesser General Public
# License as published by the Free Software Foundation; either
# version 2.1 of the License, or (at your option) any later version.

"""Speech History plugin for Cthulhu."""

import logging

import gi
gi.require_version("Gtk", "3.0")
from gi.repository import Gtk, Gdk

from cthulhu.plugin import Plugin, cthulhu_hookimpl
from cthulhu import debug
from cthulhu import speech_history

logger = logging.getLogger(__name__)


class SpeechHistory(Plugin):
    """Plugin that displays a window containing recent spoken output."""

    def __init__(self, *args, **kwargs):
        super().__init__(*args, **kwargs)
        self._activated = False
        self._kbOpenWindow = None

        self._window = None
        self._filterEntry = None
        self._filterText = ""
        self._listStore = None
        self._filterModel = None
        self._treeView = None

        self._capturePaused = False

        debug.printMessage(debug.LEVEL_INFO, "SpeechHistory: Plugin initialized", True)

    @cthulhu_hookimpl
    def activate(self, plugin=None):
        if plugin is not None and plugin is not self:
            return

        if self._activated:
            debug.printMessage(debug.LEVEL_INFO, "SpeechHistory: Already activated, skipping", True)
            return True

        try:
            debug.printMessage(debug.LEVEL_INFO, "SpeechHistory: Activating plugin", True)
            self._register_keybinding()
            self._activated = True
            debug.printMessage(debug.LEVEL_INFO, "SpeechHistory: Activated successfully", True)
            return True
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"SpeechHistory: ERROR during activate: {e}", True)
            logger.exception("Error activating SpeechHistory plugin")
            return False

    @cthulhu_hookimpl
    def deactivate(self, plugin=None):
        if plugin is not None and plugin is not self:
            return

        try:
            debug.printMessage(debug.LEVEL_INFO, "SpeechHistory: Deactivating plugin", True)
            self._close_window()
            self._kbOpenWindow = None
            self._activated = False
            debug.printMessage(debug.LEVEL_INFO, "SpeechHistory: Deactivated successfully", True)
            return True
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"SpeechHistory: ERROR during deactivate: {e}", True)
            logger.exception("Error deactivating SpeechHistory plugin")
            return False

    def _register_keybinding(self):
        try:
            if not self.app:
                debug.printMessage(debug.LEVEL_INFO, "SpeechHistory: No app reference; cannot register keybinding", True)
                return

            gestureString = "kb:cthulhu+control+h"
            description = "Open speech history"

            self._kbOpenWindow = self.registerGestureByString(
                self._open_window,
                description,
                gestureString,
            )

            if self._kbOpenWindow:
                debug.printMessage(debug.LEVEL_INFO, f"SpeechHistory: Registered keybinding {gestureString}", True)
            else:
                debug.printMessage(debug.LEVEL_INFO, f"SpeechHistory: Failed to register keybinding {gestureString}", True)
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"SpeechHistory: ERROR registering keybinding: {e}", True)
            logger.exception("Error registering keybinding for SpeechHistory")

    def _open_window(self, script=None, inputEvent=None):
        try:
            debug.printMessage(debug.LEVEL_INFO, "SpeechHistory: Open window requested", True)

            if self._window:
                debug.printMessage(debug.LEVEL_INFO, "SpeechHistory: Window already open; presenting", True)
                self._window.present()
                return True

            self._pause_capture()

            self._create_window()
            self._window.show_all()
            if self._treeView and len(self._filterModel) > 0:
                self._treeView.grab_focus()
                self._treeView.set_cursor(Gtk.TreePath.new_first())
            elif self._filterEntry:
                self._filterEntry.grab_focus()

            debug.printMessage(debug.LEVEL_INFO, "SpeechHistory: Window shown", True)
            return True
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"SpeechHistory: ERROR opening window: {e}", True)
            logger.exception("Error opening SpeechHistory window")
            self._resume_capture()
            return False

    def _create_window(self):
        self._window = Gtk.Window(title="Speech History - Cthulhu")
        self._window.set_default_size(700, 420)
        self._window.set_modal(True)
        self._window.set_border_width(10)

        self._window.connect("destroy", self._on_window_destroy)
        self._window.connect("key-press-event", self._on_window_key_press)

        mainBox = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=10)

        self._filterText = ""

        # Filter row
        filterRow = Gtk.Box(orientation=Gtk.Orientation.HORIZONTAL, spacing=10)
        filterLabel = Gtk.Label(label="_Filter:")
        filterLabel.set_use_underline(True)
        filterLabel.set_halign(Gtk.Align.START)

        self._filterEntry = Gtk.Entry()
        self._filterEntry.set_hexpand(True)
        filterLabel.set_mnemonic_widget(self._filterEntry)
        self._filterEntry.connect("changed", self._on_filter_changed)

        filterRow.pack_start(filterLabel, False, False, 0)
        filterRow.pack_start(self._filterEntry, True, True, 0)
        mainBox.pack_start(filterRow, False, False, 0)

        # List
        self._listStore = Gtk.ListStore(str)
        self._filterModel = self._listStore.filter_new()
        self._filterModel.set_visible_func(self._filter_visible_func)

        self._treeView = Gtk.TreeView(model=self._filterModel)
        self._treeView.set_headers_visible(True)

        selection = self._treeView.get_selection()
        selection.set_mode(Gtk.SelectionMode.SINGLE)

        textRenderer = Gtk.CellRendererText()
        textRenderer.set_property("wrap-width", 640)
        textRenderer.set_property("wrap-mode", 2)  # Pango.WrapMode.WORD_CHAR
        textColumn = Gtk.TreeViewColumn("Spoken Text", textRenderer, text=0)
        textColumn.set_resizable(True)
        textColumn.set_expand(True)
        self._treeView.append_column(textColumn)

        scrolled = Gtk.ScrolledWindow()
        scrolled.set_policy(Gtk.PolicyType.NEVER, Gtk.PolicyType.AUTOMATIC)
        scrolled.add(self._treeView)
        mainBox.pack_start(scrolled, True, True, 0)

        # Buttons
        buttonRow = Gtk.Box(orientation=Gtk.Orientation.HORIZONTAL, spacing=10)
        buttonRow.set_halign(Gtk.Align.END)

        copyButton = Gtk.Button(label="Copy to clipboard")
        removeButton = Gtk.Button(label="Remove from history")
        closeButton = Gtk.Button(label="Close")

        copyButton.connect("clicked", self._on_copy_clicked)
        removeButton.connect("clicked", self._on_remove_clicked)
        closeButton.connect("clicked", self._on_close_clicked)

        buttonRow.pack_start(copyButton, False, False, 0)
        buttonRow.pack_start(removeButton, False, False, 0)
        buttonRow.pack_start(closeButton, False, False, 0)
        mainBox.pack_start(buttonRow, False, False, 0)

        self._window.add(mainBox)

        self._refresh_list(selectFirst=True)

        debug.printMessage(debug.LEVEL_INFO, "SpeechHistory: Window created", True)

    def _on_filter_changed(self, entry):
        try:
            self._filterText = entry.get_text() or ""
            debug.printMessage(debug.LEVEL_INFO, f"SpeechHistory: Filter changed '{self._filterText}'", True)
            if self._filterModel:
                self._filterModel.refilter()
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"SpeechHistory: ERROR filtering: {e}", True)
            logger.exception("Error updating speech history filter")

    def _filter_visible_func(self, model, treeIter, data=None):
        try:
            filterText = (self._filterText or "").strip().lower()
            if not filterText:
                return True

            spokenText = model[treeIter][0] or ""
            return spokenText.lower().startswith(filterText)
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"SpeechHistory: ERROR in filter func: {e}", True)
            return True

    def _refresh_list(self, selectFirst=False):
        try:
            if not self._listStore:
                return

            debug.printMessage(debug.LEVEL_INFO, "SpeechHistory: Refreshing list", True)
            self._listStore.clear()

            items = speech_history.get_items()
            debug.printMessage(
                debug.LEVEL_INFO,
                f"SpeechHistory: Retrieved {len(items)} items (paused={speech_history.is_capture_paused()})",
                True,
            )
            for item in items:
                self._listStore.append([item])

            if self._filterModel:
                self._filterModel.refilter()
                debug.printMessage(
                    debug.LEVEL_INFO,
                    f"SpeechHistory: Filtered items visible={len(self._filterModel)} filter='{self._filterText}'",
                    True,
                )

            if selectFirst and self._treeView and len(self._filterModel) > 0:
                selection = self._treeView.get_selection()
                selection.select_path(Gtk.TreePath.new_first())
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"SpeechHistory: ERROR refreshing list: {e}", True)
            logger.exception("Error refreshing speech history list")

    def _get_selected_text(self):
        try:
            if not self._treeView:
                return None

            selection = self._treeView.get_selection()
            model, treeIter = selection.get_selected()
            if not treeIter:
                return None

            return model[treeIter][0]
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"SpeechHistory: ERROR getting selection: {e}", True)
            logger.exception("Error getting selected speech history item")
            return None

    def _on_copy_clicked(self, button):
        try:
            selectedText = self._get_selected_text()
            if not selectedText:
                self._present_message("No speech history item selected.")
                return

            clipboard = Gtk.Clipboard.get(Gdk.SELECTION_CLIPBOARD)
            clipboard.set_text(selectedText, -1)
            clipboard.store()

            preview = selectedText[:60] + ("..." if len(selectedText) > 60 else "")
            debug.printMessage(debug.LEVEL_INFO, f"SpeechHistory: Copied to clipboard '{preview}'", True)
            self._present_message("Copied to clipboard.")
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"SpeechHistory: ERROR copying: {e}", True)
            logger.exception("Error copying speech history item to clipboard")
            self._present_message("Error copying to clipboard.")

    def _on_remove_clicked(self, button):
        try:
            selectedText = self._get_selected_text()
            if not selectedText:
                self._present_message("No speech history item selected.")
                return

            removed = speech_history.remove(selectedText)
            debug.printMessage(debug.LEVEL_INFO, f"SpeechHistory: Remove requested removed={removed}", True)
            if removed:
                self._refresh_list(selectFirst=True)
                self._present_message("Removed from history.")
            else:
                self._present_message("Item not found in history.")
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"SpeechHistory: ERROR removing: {e}", True)
            logger.exception("Error removing speech history item")
            self._present_message("Error removing item from history.")

    def _on_close_clicked(self, button):
        debug.printMessage(debug.LEVEL_INFO, "SpeechHistory: Close button clicked", True)
        self._close_window()

    def _close_window(self):
        try:
            if self._window:
                debug.printMessage(debug.LEVEL_INFO, "SpeechHistory: Closing window", True)
                self._window.destroy()
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"SpeechHistory: ERROR closing window: {e}", True)
            logger.exception("Error closing SpeechHistory window")
            self._resume_capture()

    def _on_window_destroy(self, widget):
        debug.printMessage(debug.LEVEL_INFO, "SpeechHistory: Window destroyed", True)
        self._window = None
        self._filterEntry = None
        self._listStore = None
        self._filterModel = None
        self._treeView = None
        self._filterText = ""
        self._resume_capture()

    def _on_window_key_press(self, widget, event):
        try:
            if event.keyval == Gdk.KEY_Escape:
                debug.printMessage(debug.LEVEL_INFO, "SpeechHistory: Escape pressed; closing window", True)
                self._close_window()
                return True

            if not self._filterEntry or self._filterEntry.is_focus():
                return False

            # If user starts typing anywhere, move focus to filter and update it.
            if event.keyval == Gdk.KEY_BackSpace:
                currentText = self._filterEntry.get_text() or ""
                if currentText:
                    self._filterEntry.set_text(currentText[:-1])
                    self._filterEntry.set_position(-1)
                    return True
                return False

            modifierMask = (
                Gdk.ModifierType.CONTROL_MASK
                | Gdk.ModifierType.MOD1_MASK
                | Gdk.ModifierType.SUPER_MASK
                | Gdk.ModifierType.META_MASK
            )
            if event.state & modifierMask:
                return False

            keyUnicode = Gdk.keyval_to_unicode(event.keyval)
            if not keyUnicode:
                return False

            charTyped = chr(keyUnicode)
            if not charTyped.isprintable():
                return False

            self._filterEntry.grab_focus()
            currentText = self._filterEntry.get_text() or ""
            self._filterEntry.set_text(currentText + charTyped)
            self._filterEntry.set_position(-1)
            return True
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"SpeechHistory: ERROR in key handler: {e}", True)
            logger.exception("Error handling key press in SpeechHistory window")
            return False

    def _pause_capture(self):
        if self._capturePaused:
            return

        debug.printMessage(debug.LEVEL_INFO, "SpeechHistory: Pausing capture while window is open", True)
        speech_history.pause_capture(reason="SpeechHistory window open")
        self._capturePaused = True

    def _resume_capture(self):
        if not self._capturePaused:
            return

        debug.printMessage(debug.LEVEL_INFO, "SpeechHistory: Resuming capture (window closed)", True)
        speech_history.resume_capture(reason="SpeechHistory window closed")
        self._capturePaused = False

    def _present_message(self, message):
        try:
            if not self.app:
                debug.printMessage(debug.LEVEL_INFO, f"SpeechHistory: {message}", True)
                return

            state = self.app.getDynamicApiManager().getAPI("CthulhuState")
            if state and state.activeScript:
                state.activeScript.presentMessage(message, resetStyles=False)
            else:
                debug.printMessage(debug.LEVEL_INFO, f"SpeechHistory: {message}", True)
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"SpeechHistory: ERROR presenting message: {e}", True)
            logger.exception("Error presenting message from SpeechHistory")
