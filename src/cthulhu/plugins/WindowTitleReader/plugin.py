#!/usr/bin/env python3
#
# Copyright (c) 2026 Stormux
#
# This library is free software; you can redistribute it and/or
# modify it under the terms of the GNU Lesser General Public
# License as published by the Free Software Foundation; either
# version 2.1 of the License, or (at your option) any later version.
#
# This library is distributed in the hope that it will be useful,
# but WITHOUT ANY WARRANTY; without even the implied warranty of
# MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the GNU
# Lesser General Public License for more details.
#
# You should have received a copy of the GNU Lesser General Public
# License along with this library; if not, write to the
# Free Software Foundation, Inc., Franklin Street, Fifth Floor,
# Boston MA  02110-1301 USA.
#

"""Window Title Reader plugin for Cthulhu."""

import logging

from gi.repository import GLib

from cthulhu.ax_object import AXObject
from cthulhu import debug
from cthulhu import dbus_service
from cthulhu.plugin import Plugin, cthulhu_hookimpl

xlibAvailable = True
xlibImportError = None
try:
    from Xlib import X
    from Xlib import display as xDisplay
    from Xlib import error as xError
except Exception as error:
    xlibAvailable = False
    xlibImportError = error
    X = None
    xDisplay = None
    xError = None

pluginLogger = logging.getLogger(__name__)


class WindowTitleReader(Plugin):
    """Speak the active window title when toggled on."""

    def __init__(self, *positionalArgs, **keywordArgs):
        super().__init__(*positionalArgs, **keywordArgs)
        self._activated = False
        self._enabled = False
        self._pollSourceId = None
        self._pollIntervalMs = 100
        self._fallbackDelayMs = 250
        self._pendingFallbackSourceId = None
        self._lastActiveWindowId = None
        self._lastTitle = None
        self._display = None
        self._root = None
        self._atoms = {}
        self._wineDesktopLabel = "Wine Desktop"
        self._kbToggleTracking = None
        debug.printMessage(debug.LEVEL_INFO, "WindowTitleReader: Plugin initialized", True)

    @cthulhu_hookimpl
    def activate(self, plugin=None):
        if plugin is not None and plugin is not self:
            return

        if self._activated:
            debug.printMessage(debug.LEVEL_INFO, "WindowTitleReader: Already activated", True)
            return True

        self._register_keybinding()
        self.app.getDynamicApiManager().registerAPI(
            "WindowTitleReader",
            self,
            overwrite=True,
        )
        if xlibAvailable or self._get_i3_title_context() is not None:
            self._start_tracking()
        self._activated = True
        debug.printMessage(debug.LEVEL_INFO, "WindowTitleReader: Activated", True)
        return True

    @cthulhu_hookimpl
    def deactivate(self, plugin=None):
        if plugin is not None and plugin is not self:
            return

        self._stop_tracking()
        if self.app:
            self.app.getDynamicApiManager().unregisterAPI("WindowTitleReader")
        self._activated = False
        debug.printMessage(debug.LEVEL_INFO, "WindowTitleReader: Deactivated", True)
        return True

    def _register_keybinding(self):
        if not self.app:
            debug.printMessage(
                debug.LEVEL_INFO,
                "WindowTitleReader: No app reference; cannot register keybinding",
                True,
            )
            return

        gestureString = "kb:cthulhu+control+shift+w"
        description = "Toggle window title reader"

        self._kbToggleTracking = self.registerGestureByString(
            self._toggle_tracking,
            description,
            gestureString,
        )

        if self._kbToggleTracking:
            debug.printMessage(
                debug.LEVEL_INFO,
                f"WindowTitleReader: Registered keybinding {gestureString}",
                True,
            )
        else:
            debug.printMessage(
                debug.LEVEL_INFO,
                f"WindowTitleReader: Failed to register keybinding {gestureString}",
                True,
            )

    def _toggle_tracking(self, script=None, inputEvent=None):
        if self._enabled:
            self._enabled = False
            self._lastTitle = None
            self._present_message("Window title reader off")
            return True

        if not xlibAvailable and self._get_i3_title_context() is None:
            self._present_message("Window title reader unavailable")
            debug.printMessage(
                debug.LEVEL_INFO,
                f"WindowTitleReader: python-xlib unavailable: {xlibImportError}",
                True,
            )
            return True

        if self._start_tracking():
            self._enabled = True
            self._poll_window_title()
            self._present_message("Window title reader on")
        else:
            self._present_message("Window title reader unavailable")
        return True

    @dbus_service.parameterized_command
    def set_enabled(
        self,
        enabled: bool,
        notify_user: bool = True
    ) -> bool:
        """Enable or disable window title reader tracking."""

        if enabled:
            if self._enabled:
                if notify_user:
                    self._present_message("Window title reader on")
                return True

            if not xlibAvailable and self._get_i3_title_context() is None:
                if notify_user:
                    self._present_message("Window title reader unavailable")
                debug.printMessage(
                    debug.LEVEL_INFO,
                    f"WindowTitleReader: python-xlib unavailable: {xlibImportError}",
                    True,
                )
                return False

            if self._start_tracking():
                self._enabled = True
                self._poll_window_title()
                if notify_user:
                    self._present_message("Window title reader on")
                return True

            if notify_user:
                self._present_message("Window title reader unavailable")
            return False

        if self._enabled:
            self._enabled = False
            self._lastTitle = None

        if notify_user:
            self._present_message("Window title reader off")
        return True

    @dbus_service.getter
    def get_enabled(self) -> bool:
        """Returns True if the window title reader is enabled."""

        return self._enabled

    def _present_message(self, messageText):
        if not self.app:
            return

        try:
            appState = self.app.getDynamicApiManager().getAPI("CthulhuState")
            if appState and appState.activeScript:
                appState.activeScript.presentMessage(messageText, resetStyles=False)
        except Exception:
            pluginLogger.exception("WindowTitleReader: Failed to present message")

    def _start_tracking(self):
        if self._pollSourceId is not None:
            return True

        try:
            if self._get_i3_title_context() is None:
                if not self._ensure_x11_display():
                    return False
            self._pollSourceId = GLib.timeout_add(self._pollIntervalMs, self._poll_window_title)
            self._poll_window_title()
            return True
        except Exception as error:
            debug.printMessage(
                debug.LEVEL_INFO,
                f"WindowTitleReader: Failed to start tracking: {error}",
                True,
            )
            pluginLogger.exception("WindowTitleReader: Failed to start tracking")
            self._stop_tracking()
            return False

    def _stop_tracking(self):
        if self._pendingFallbackSourceId is not None:
            GLib.source_remove(self._pendingFallbackSourceId)
            self._pendingFallbackSourceId = None

        if self._pollSourceId is not None:
            GLib.source_remove(self._pollSourceId)
            self._pollSourceId = None

        self._enabled = False
        self._lastActiveWindowId = None
        self._lastTitle = None
        self._cleanup_display()

    def _cleanup_display(self):
        if self._display is None:
            return

        try:
            self._display.close()
        except Exception:
            pluginLogger.exception("WindowTitleReader: Failed to close display")

        self._display = None
        self._root = None
        self._atoms = {}

    def _init_atoms(self):
        self._atoms = {
            "NET_ACTIVE_WINDOW": self._display.intern_atom("_NET_ACTIVE_WINDOW"),
            "NET_WM_NAME": self._display.intern_atom("_NET_WM_NAME"),
            "WM_NAME": self._display.intern_atom("WM_NAME"),
        }

    def _poll_window_title(self):
        if self._pollSourceId is None:
            return False

        try:
            i3Context = self._get_i3_title_context()
            if i3Context is not None:
                activeWindowId, windowTitle = i3Context
            else:
                if not self._ensure_x11_display():
                    self._lastTitle = None
                    return True
                activeWindow = self._get_active_window()
                if not activeWindow:
                    self._lastTitle = None
                    return True
                activeWindowId = activeWindow.id
                windowTitle = self._get_current_title(activeWindow)

            if activeWindowId is None or not windowTitle:
                self._lastTitle = None
                return True

            if self._lastActiveWindowId is None:
                self._lastActiveWindowId = activeWindowId
            elif activeWindowId != self._lastActiveWindowId:
                self._lastActiveWindowId = activeWindowId
                self._schedule_fallback_title()

            if self._enabled and windowTitle != self._lastTitle:
                self._present_title(windowTitle)
                self._lastTitle = windowTitle
        except Exception as error:
            debug.printMessage(debug.LEVEL_INFO, f"WindowTitleReader: Poll error: {error}", True)
            pluginLogger.exception("WindowTitleReader: Poll failed")

        return True

    def _schedule_fallback_title(self):
        if self._enabled:
            return

        if self._pendingFallbackSourceId is not None:
            GLib.source_remove(self._pendingFallbackSourceId)

        self._pendingFallbackSourceId = GLib.timeout_add(
            self._fallbackDelayMs,
            self._present_pending_fallback_title,
        )

    def _present_pending_fallback_title(self):
        self._pendingFallbackSourceId = None
        titleText = self.get_fallback_title()
        if titleText:
            self._present_title(titleText)
        return False

    def get_fallback_title(self, atspiTitle=None):
        """Returns the X11 title when AT-SPI has not exposed an equivalent title."""

        i3Context = self._get_i3_title_context()
        if i3Context is not None:
            _windowId, titleText = i3Context
            if not titleText:
                return ""
            if atspiTitle is None:
                atspiTitle = self._get_atspi_title()
            if self._titles_match(atspiTitle, titleText):
                return ""
            return titleText

        if not xlibAvailable and self._display is None:
            return ""

        startedTracking = self._pollSourceId is not None
        if not startedTracking and not self._start_tracking():
            return ""
        if not self._ensure_x11_display():
            return ""

        activeWindow = self._get_active_window()
        titleText = self._get_current_title(activeWindow) if activeWindow else ""
        if not titleText:
            return ""

        if atspiTitle is None:
            atspiTitle = self._get_atspi_title()

        if self._titles_match(atspiTitle, titleText):
            return ""

        return titleText

    def _get_i3_title_context(self):
        """Returns authoritative i3 window id/title, or None when i3 is not active."""

        if not self.app:
            return None

        try:
            adapter = self.app.getCompositorStateAdapter()
            snapshot = adapter.get_snapshot() if adapter else None
        except Exception:
            return None

        if snapshot is None or getattr(snapshot, "backend_name", "") != "i3-ipc":
            return None

        if getattr(snapshot, "focused_workspace_empty", None) is True:
            return (None, "")

        windowId = getattr(snapshot, "focused_window_id", None)
        titleText = str(getattr(snapshot, "focused_window_title", "") or "").strip()
        if windowId is None:
            return None

        if not titleText or self._is_wine_desktop_title(titleText):
            if not self._ensure_x11_display():
                return None
            try:
                activeWindow = self._display.create_resource_object("window", windowId)
            except Exception:
                return None
            titleText = self._get_current_title(activeWindow)
            if not titleText:
                return None

        return (windowId, titleText)

    def _ensure_x11_display(self):
        """Lazily opens the generic X11 title source when i3 IPC is unavailable."""

        if self._display is not None:
            return True
        if not xlibAvailable:
            return False

        try:
            self._display = xDisplay.Display()
            self._root = self._display.screen().root
            self._init_atoms()
        except Exception as error:
            debug.printMessage(
                debug.LEVEL_INFO,
                f"WindowTitleReader: Failed to open X11 fallback: {error}",
                True,
            )
            self._cleanup_display()
            return False

        return True

    def _get_atspi_title(self):
        if not self.app:
            return ""

        appState = self.app.getDynamicApiManager().getAPI("CthulhuState")
        if not appState:
            return ""

        return AXObject.get_name(appState.activeWindow) or ""

    def _titles_match(self, atspiTitle, fallbackTitle):
        if not atspiTitle or not fallbackTitle:
            return False

        if self._is_wine_desktop_title(atspiTitle):
            return False

        normalizedAtspiTitle = " ".join(atspiTitle.casefold().split())
        normalizedFallbackTitle = " ".join(fallbackTitle.casefold().split())
        return normalizedAtspiTitle in normalizedFallbackTitle \
            or normalizedFallbackTitle in normalizedAtspiTitle

    def _present_title(self, titleText):
        if not self.app:
            return

        try:
            appState = self.app.getDynamicApiManager().getAPI("CthulhuState")
            if appState and appState.activeScript:
                appState.activeScript.presentMessage(titleText, resetStyles=False)
        except Exception:
            pluginLogger.exception("WindowTitleReader: Failed to present title")

    def _get_current_title(self, activeWindow):
        activeTitle = self._get_window_title(activeWindow)
        if not activeTitle:
            return ""

        if self._is_wine_desktop_title(activeTitle):
            return self._get_wine_desktop_title(activeWindow)

        return activeTitle

    def _get_wine_desktop_title(self, desktopWindow):
        focusWindow = self._get_focus_window()
        if focusWindow \
           and focusWindow.id != desktopWindow.id \
           and self._window_is_descendant_of(focusWindow, desktopWindow):
            focusTitle = self._get_window_title(focusWindow)
            if self._is_usable_wine_child_title(focusWindow, focusTitle):
                return focusTitle

        return self._find_child_title(desktopWindow)

    def _find_child_title(self, rootWindow):
        try:
            childQueue = list(rootWindow.query_tree().children)
        except xError.XError:
            return ""

        checkedCount = 0
        while childQueue and checkedCount < 200:
            window = childQueue.pop(0)
            checkedCount += 1
            titleText = self._get_window_title(window)
            if self._is_usable_wine_child_title(window, titleText):
                return titleText

            try:
                childQueue.extend(window.query_tree().children)
            except xError.XError:
                continue

        return ""

    def _window_is_descendant_of(self, window, ancestor):
        if not window or not ancestor:
            return False

        current = window
        for _hop in range(64):
            if current.id == ancestor.id:
                return True
            try:
                parent = current.query_tree().parent
            except xError.XError:
                return False
            if not parent or parent.id == current.id:
                return False
            current = parent

        return False

    def _is_usable_wine_child_title(self, window, titleText):
        if not titleText or self._is_wine_desktop_title(titleText):
            return False

        normalizedTitle = " ".join(titleText.casefold().split())
        if normalizedTitle in ("default ime", "program manager"):
            return False

        try:
            windowClass = window.get_wm_class() or ()
        except xError.XError:
            windowClass = ()
        normalizedClass = {
            str(value or "").strip().casefold()
            for value in windowClass
        }
        if "cthulhu-wine-access.exe" in normalizedClass:
            return False
        if normalizedTitle == "nvda" and "nvda.exe" in normalizedClass:
            return False

        return True

    def _is_wine_desktop_title(self, titleText):
        return self._wineDesktopLabel.lower() in titleText.lower()

    def _get_window_title(self, window):
        if not window:
            return ""

        netTitle = self._get_text_property(window, "NET_WM_NAME")
        if netTitle:
            return netTitle

        return self._get_text_property(window, "WM_NAME")

    def _get_text_property(self, window, atomName):
        atom = self._atoms.get(atomName)
        if not atom:
            return ""

        try:
            propertyData = window.get_full_property(atom, X.AnyPropertyType)
        except xError.XError:
            return ""

        if not propertyData or propertyData.value is None:
            return ""

        value = propertyData.value
        if isinstance(value, str):
            return value.strip("\x00")

        try:
            rawBytes = bytes(value)
        except Exception:
            return ""

        decodedText = self._decode_property_bytes(rawBytes)
        return decodedText.strip("\x00")

    def _decode_property_bytes(self, rawBytes):
        for encoding in ("utf-8", "latin-1"):
            try:
                return rawBytes.decode(encoding, errors="replace")
            except Exception:
                continue
        return ""

    def _get_active_window(self):
        if not self._root:
            return None

        try:
            propertyData = self._root.get_full_property(
                self._atoms["NET_ACTIVE_WINDOW"],
                X.AnyPropertyType,
            )
        except xError.XError:
            propertyData = None

        if propertyData and propertyData.value:
            try:
                windowId = int(propertyData.value[0])
                return self._display.create_resource_object("window", windowId)
            except Exception:
                pass

        return self._get_focus_window()

    def _get_focus_window(self):
        if not self._display:
            return None

        try:
            focusInfo = self._display.get_input_focus()
            focusWindow = focusInfo.focus
            if not focusWindow or focusWindow.id == 0:
                return None
            if self._root and focusWindow.id == self._root.id:
                return None
            return focusWindow
        except Exception:
            return None
