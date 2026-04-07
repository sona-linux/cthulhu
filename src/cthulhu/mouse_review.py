#!/usr/bin/env python3
#
# Copyright (c) 2024 Stormux
# Copyright (c) 2010-2012 The Orca Team
# Copyright (c) 2012 Igalia, S.L.
# Copyright (c) 2005-2010 Sun Microsystems Inc.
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
# Forked from Orca screen reader.
# Cthulhu project: https://git.stormux.org/storm/cthulhu

"""Mouse review mode."""

__id__        = "$Id$"
__version__   = "$Revision$"
__date__      = "$Date$"
__copyright__ = "Copyright (c) 2008 Eitan Isaacson" \
                "Copyright (c) 2016 Igalia, S.L."
__license__   = "LGPL"

from collections import deque

import gi
gi.require_version("Atspi", "2.0")
from gi.repository import Atspi, GLib

import math
import time

from gi.repository import Gdk
from .wnck_support import load_wnck

Wnck = load_wnck()

from . import cmdnames
from . import debug
from . import keybindings
from . import input_event
from . import input_event_manager
from . import messages
from . import cthulhu
from . import cthulhu_state
from . import script_manager
from . import settings_manager
from .ax_component import AXComponent
from .ax_object import AXObject
from .ax_text import AXText
from .ax_utilities import AXUtilities

# Removed global cthulhu.cthulhuApp.scriptManager and cthulhu.cthulhuApp.settingsManager

class _StringContext:
    """The textual information associated with an _ItemContext."""

    def __init__(self, obj, script=None, string="", start=0, end=0):
        """Initialize the _StringContext.

        Arguments:
        - string: The human-consumable string
        - obj: The accessible object associated with this string
        - start: The start offset with respect to entire text, if one exists
        - end: The end offset with respect to the entire text, if one exists
        - script: The script associated with the accessible object
        """

        self._obj = obj
        self._script = script
        self._string = string
        self._start = start
        self._end = end
        self._boundingBox = 0, 0, 0, 0
        if AXObject.supports_text(obj):
            rect = AXText.get_range_rect(obj, start, end)
            self._boundingBox = rect.x, rect.y, rect.width, rect.height

    def __eq__(self, other):
        return other is not None \
            and self._obj == other._obj \
            and self._string == other._string \
            and self._start == other._start \
            and self._end == other._end

    def isSubstringOf(self, other):
        """Returns True if this is a substring of other."""

        if other is None:
            return False

        if not (self._obj and other._obj):
            return False

        thisBox = self.getBoundingBox()
        if thisBox == (0, 0, 0, 0):
            return False

        otherBox = other.getBoundingBox()
        if otherBox == (0, 0, 0, 0):
            return False

        # We get various and sundry results for the bounding box if the implementor
        # included newline characters as part of the word or line at offset. Try to
        # detect this and adjust the bounding boxes before getting the intersection.
        if thisBox[3] != otherBox[3] and self._obj == other._obj:
            thisNewLineCount = self._string.count("\n")
            if thisNewLineCount and thisBox[3] / thisNewLineCount == otherBox[3]:
                thisBox = *thisBox[0:3], otherBox[3]

        if self._script.utilities.intersection(thisBox, otherBox) != thisBox:
            return False

        if not (self._string and self._string.strip() in other._string):
            return False

        tokens = ["MOUSE REVIEW: '", self._string, "' is substring of '", other._string, "'"]
        debug.printTokens(debug.LEVEL_INFO, tokens, True)
        return True

    def getBoundingBox(self):
        """Returns the bounding box associated with this context's range."""

        return self._boundingBox

    def getString(self):
        """Returns the string associated with this context."""

        return self._string

    def present(self):
        """Presents this context to the user."""

        if not self._script:
            msg = "MOUSE REVIEW: Not presenting due to lack of script"
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return False

        if not self._string:
            msg = "MOUSE REVIEW: Not presenting due to lack of string"
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return False

        voice = self._script.speechGenerator.voice(obj=self._obj, string=self._string)
        string = self._script.utilities.adjustForRepeats(self._string)

        cthulhu.emitRegionChanged(self._obj, self._start, self._end, cthulhu.MOUSE_REVIEW)
        self._script.speakMessage(string, voice=voice, interrupt=False)
        self._script.displayBrailleMessage(self._string, -1)
        return True


class _ItemContext:
    """Holds all the information of the item at a specified point."""

    def __init__(self, x=0, y=0, obj=None, boundary=None, frame=None, script=None):
        """Initialize the _ItemContext.

        Arguments:
        - x: The X coordinate
        - y: The Y coordinate
        - obj: The accessible object of interest at that coordinate
        - boundary: The accessible-text boundary type
        - frame: The containing accessible object (often a top-level window)
        - script: The script associated with the accessible object
        """

        self._x = x
        self._y = y
        self._obj = obj
        self._boundary = boundary
        self._frame = frame
        self._script = script
        self._string = self._getStringContext()
        self._time = time.time()
        self._boundingBox = 0, 0, 0, 0
        if AXObject.supports_component(obj):
            rect = AXComponent.get_rect(obj)
            self._boundingBox = rect.x, rect.y, rect.width, rect.height

    def __eq__(self, other):
        return other is not None \
            and self._frame == other._frame \
            and self._obj == other._obj \
            and self._string == other._string

    def _treatAsDuplicate(self, prior):
        if self._obj != prior._obj or self._frame != prior._frame:
            msg = "MOUSE REVIEW: Not a duplicate: different objects"
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return False

        if self.getString() and prior.getString() and not self._isSubstringOf(prior):
            msg = "MOUSE REVIEW: Not a duplicate: not a substring of"
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return False

        if self._x == prior._x and self._y == prior._y:
            msg = "MOUSE REVIEW: Treating as duplicate: mouse didn't move"
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return True

        interval = self._time - prior._time
        if interval > 0.5:
            msg = f"MOUSE REVIEW: Not a duplicate: was {interval:.2f}s ago"
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return False

        msg = "MOUSE REVIEW: Treating as duplicate"
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        return True

    def _treatAsSingleObject(self):
        if not AXObject.supports_text(self._obj):
            return True

        if not AXText.get_character_count(self._obj):
            return True

        return False

    def _getStringContext(self):
        """Returns the _StringContext associated with the specified point."""

        if not (self._script and self._obj):
            return _StringContext(self._obj)

        if self._treatAsSingleObject():
            return _StringContext(self._obj, self._script)

        string, start, end = self._script.utilities.textAtPoint(
            self._obj,
            self._x,
            self._y,
            coordType=Atspi.CoordType.WINDOW,
            boundary=self._boundary,
        )
        if string:
            string = self._script.utilities.expandEOCs(self._obj, start, end)

        return _StringContext(self._obj, self._script, string, start, end)

    def _getContainer(self):
        roles = [Atspi.Role.DIALOG,
                 Atspi.Role.FRAME,
                 Atspi.Role.LAYERED_PANE,
                 Atspi.Role.MENU,
                 Atspi.Role.PAGE_TAB,
                 Atspi.Role.TOOL_BAR,
                 Atspi.Role.WINDOW]
        return AXObject.find_ancestor(self._obj, lambda x: AXObject.get_role(x) in roles)

    def _isSubstringOf(self, other):
        """Returns True if this is a substring of other."""

        return self._string.isSubstringOf(other._string)

    def get_object(self):
        """Returns the accessible object associated with this context."""

        return self._obj

    def getBoundingBox(self):
        """Returns the bounding box associated with this context."""

        x, y, width, height = self._string.getBoundingBox()
        if not (width or height):
            return self._boundingBox

        return x, y, width, height

    def getString(self):
        """Returns the string associated with this context."""

        return self._string.getString()

    def getTime(self):
        """Returns the time associated with this context."""

        return self._time

    def _isInlineChild(self, prior):
        if not self._obj or not prior._obj:
            return False

        if AXObject.get_parent(prior._obj) != self._obj:
            return False

        if self._treatAsSingleObject():
            return False

        return AXUtilities.is_link(prior._obj)

    def present(self, prior):
        """Presents this context to the user."""

        if self == prior or self._treatAsDuplicate(prior):
            msg = "MOUSE REVIEW: Not presenting due to no change"
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return False

        interrupt = self._obj and self._obj != prior._obj \
            or math.sqrt((self._x - prior._x)**2 + (self._y - prior._y)**2) > 25

        if interrupt:
            self._script.presentationInterrupt()

        if self._frame and self._frame != prior._frame:
            self._script.presentObject(self._frame,
                                        alreadyFocused=True,
                                        inMouseReview=True,
                                        interrupt=True)

        if self._script.utilities.containsOnlyEOCs(self._obj):
            msg = "MOUSE REVIEW: Not presenting object which contains only EOCs"
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return False

        if self._obj and self._obj != prior._obj and not self._isInlineChild(prior):
            priorObj = prior._obj or self._getContainer()
            cthulhu.emitRegionChanged(self._obj, mode=cthulhu.MOUSE_REVIEW)
            self._script.presentObject(self._obj, priorObj=priorObj, inMouseReview=True)
            if self._string.getString() == AXObject.get_name(self._obj):
                return True
            if not self._script.utilities.isEditableTextArea(self._obj):
                return True
            if AXUtilities.is_table_cell(self._obj) \
               and self._string.getString() == self._script.utilities.displayedText(self._obj):
                return True

        if self._string != prior._string and self._string.present():
            return True

        return True


class MouseReviewer:
    """Main class for the mouse-review feature."""

    def __init__(self, app):
        self.app = app
        self._active = self.app.getSettingsManager().getSetting("enableMouseReview")
        self._currentMouseOver = _ItemContext()
        self._pointer = None
        self._workspace = None
        self._windows = []
        self._all_windows = []
        self._handlerIds = {}
        self._eventListener = Atspi.EventListener.new(self._listener)
        self.inMouseEvent = False
        self._eventQueue = deque()
        self._mouseReviewCapable = False
        self._useAtspi = False
        self._handlers = self._setup_handlers()
        self._bindings = self._setup_bindings()

        atspiVersion = Atspi.get_version()
        capabilityEnum = getattr(Atspi, "DeviceCapability", None)
        pointerMonitor = getattr(capabilityEnum, "POINTER_MONITOR", 0) if capabilityEnum else 0
        atspiSupported = pointerMonitor and (
            atspiVersion[0] > 2
            or atspiVersion[1] >= 60
            or (atspiVersion[0] == 2 and atspiVersion[1] == 59 and atspiVersion[2] >= 90)
        )

        try:
            if atspiSupported:
                manager = input_event_manager.get_manager()
                manager.activate_device()
                if manager.enable_pointer_monitoring():
                    self._useAtspi = True
                    self._mouseReviewCapable = True
                else:
                    self._mouseReviewCapable = Wnck is not None
            else:
                self._mouseReviewCapable = Wnck is not None
        except Exception:
            self._mouseReviewCapable = False

        if not self._mouseReviewCapable:
            msg = (
                "MOUSE REVIEW ERROR: Not supported by AT-SPI device"
                if atspiSupported
                else "MOUSE REVIEW ERROR: Wnck or at-spi2-core >= 2.60 required"
            )
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return

        if not self._useAtspi:
            display = Gdk.Display.get_default()
            try:
                seat = Gdk.Display.get_default_seat(display)
                self._pointer = seat.get_pointer()
            except AttributeError:
                msg = "MOUSE REVIEW ERROR: Gtk+ 3.20 is not available"
                debug.printMessage(debug.LEVEL_INFO, msg, True)
                self._mouseReviewCapable = False
                return
            except Exception:
                msg = "MOUSE REVIEW ERROR: Exception getting pointer for default seat."
                debug.printMessage(debug.LEVEL_INFO, msg, True)
                self._mouseReviewCapable = False
                return

            if not self._pointer:
                msg = "MOUSE REVIEW ERROR: No pointer for default seat."
                debug.printMessage(debug.LEVEL_INFO, msg, True)
                self._mouseReviewCapable = False
                return

        if not self._active:
            return

        self.activate()

    def get_bindings(self):
        """Returns the mouse-review keybindings."""

        return self._bindings

    def get_handlers(self):
        """Returns the mouse-review handlers."""

        return self._handlers

    def _setup_handlers(self):
        """Sets up and returns the mouse-review input event handlers."""

        handlers = {}

        handlers["toggleMouseReviewHandler"] = \
            input_event.InputEventHandler(
                self.toggle,
                cmdnames.MOUSE_REVIEW_TOGGLE)

        return handlers

    def _setup_bindings(self):
        """Sets up and returns the mouse-review key bindings."""

        bindings = keybindings.KeyBindings()

        bindings.add(
            keybindings.KeyBinding(
                "",
                keybindings.defaultModifierMask,
                keybindings.NO_MODIFIER_MASK,
                self._handlers.get("toggleMouseReviewHandler")))

        return bindings

    def activate(self):
        """Activates mouse review."""

        if not self._mouseReviewCapable:
            msg = (
                "MOUSE REVIEW ERROR: Not supported by AT-SPI device"
                if self._useAtspi
                else "MOUSE REVIEW ERROR: Wnck or at-spi2-core >= 2.60 required"
            )
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            self._active = False
            return

        # Set up the initial object as the one with the focus to avoid
        # presenting irrelevant info the first time.
        obj = cthulhu_state.locusOfFocus
        script = None
        frame = None
        if obj:
            script = self.app.getScriptManager().get_script(AXObject.get_application(obj), obj)
        if script:
            frame = script.utilities.topLevelObject(obj)
        self._currentMouseOver = _ItemContext(obj=obj, frame=frame, script=script)

        if self._useAtspi:
            input_event_manager.get_manager().start_pointer_watcher(self._on_pointer_moved)
            self._active = True
            return

        self._eventListener.register("mouse:abs")
        screen = Wnck.Screen.get_default()
        if screen:
            # On first startup windows and workspace are likely to be None,
            # but the signals we connect to will get emitted when proper values
            # become available;  but in case we got disabled and re-enabled we
            # have to get the initial values manually.
            stacked = screen.get_windows_stacked()
            if stacked:
                stacked.reverse()
                self._all_windows = stacked
            self._workspace = screen.get_active_workspace()
            if self._workspace:
                self._update_workspace_windows()

            i = screen.connect("window-stacking-changed", self._on_stacking_changed)
            self._handlerIds[i] = screen
            i = screen.connect("active-workspace-changed", self._on_workspace_changed)
            self._handlerIds[i] = screen

        self._active = True

    def deactivate(self):
        """Deactivates mouse review."""

        if self._useAtspi:
            input_event_manager.get_manager().stop_pointer_watcher()
        else:
            try:
                self._eventListener.deregister("mouse:abs")
            except GLib.GError as error:
                msg = f"MOUSE REVIEW: Exception deregistering 'mouse:abs' listener: {error}"
                debug.printMessage(debug.LEVEL_INFO, msg, True)

            for key, value in self._handlerIds.items():
                value.disconnect(key)
            self._handlerIds = {}
            self._workspace = None
            self._windows = []
            self._all_windows = []

        self._eventQueue.clear()
        self._active = False

    def getCurrentItem(self):
        """Returns the accessible object being reviewed."""

        if not self._mouseReviewCapable:
            return None

        if not self._active:
            return None

        obj = self._currentMouseOver.get_object()

        if time.time() - self._currentMouseOver.getTime() > 0.1:
            tokens = ["MOUSE REVIEW: Treating", obj, "as stale"]
            debug.printTokens(debug.LEVEL_INFO, tokens, True)
            return None

        return obj

    def toggle(self, script=None, event=None):
        """Toggle mouse reviewing on or off."""

        if not self._mouseReviewCapable:
            return

        self._active = not self._active
        self.app.getSettingsManager().setSetting("enableMouseReview", self._active)

        if not self._active:
            self.deactivate()
            msg = messages.MOUSE_REVIEW_DISABLED
        else:
            self.activate()
            msg = messages.MOUSE_REVIEW_ENABLED

        if cthulhu_state.activeScript:
            cthulhu_state.activeScript.presentMessage(msg)

    def _update_workspace_windows(self):
        """Refresh cached windows for the current workspace."""

        if not self._workspace:
            self._windows = []
            return

        windows = []
        for w in self._all_windows:
            try:
                if w and w.is_on_workspace(self._workspace):
                    windows.append(w)
            except TypeError:
                # Seen when Wnck hands us None/invalid workspace references mid-switch.
                continue

        self._windows = windows

    def _on_stacking_changed(self, screen):
        """Callback for Wnck's window-stacking-changed signal."""

        stacked = screen.get_windows_stacked()
        stacked.reverse()
        self._all_windows = stacked
        if self._workspace:
            self._update_workspace_windows()

    def _on_workspace_changed(self, screen, prev_ws=None):
        """Callback for Wnck's active-workspace-changed signal."""

        self._workspace = screen.get_active_workspace()
        self._update_workspace_windows()

    def _contains_point(self, obj, x, y, coordType=None):
        if coordType is None:
            coordType = Atspi.CoordType.SCREEN

        if not AXObject.supports_component(obj):
            return False

        try:
            return Atspi.Component.contains(obj, x, y, coordType)
        except Exception:
            return False

    def _has_bounds(self, obj, bounds, coordType=None):
        """Returns True if the bounding box of obj is bounds."""

        if coordType is None:
            coordType = Atspi.CoordType.SCREEN

        if not AXObject.supports_component(obj):
            return False

        try:
            extents = Atspi.Component.get_extents(obj, coordType)
        except Exception:
            return False

        return [extents.x, extents.y, extents.width, extents.height] == list(bounds)

    def _accessible_window_at_point_deprecated(self, pX, pY):
        """Returns the accessible window and local coordinates for screen coordinates."""

        window = None
        for w in self._windows:
            if w.is_minimized():
                continue

            x, y, width, height = w.get_client_window_geometry()
            if x <= pX <= x + width and y <= pY <= y + height:
                window = w
                break

        if not window:
            return None, -1, -1

        windowApp = window.get_application()
        app = AXUtilities.get_application_with_pid(windowApp.get_pid()) if windowApp else None
        if not app:
            return None, -1, -1

        windowX = pX - x
        windowY = pY - y

        candidates = [o for o in AXObject.iter_children(
            app, lambda obj: self._contains_point(obj, windowX, windowY, Atspi.CoordType.WINDOW))]
        if len(candidates) == 1:
            return candidates[0], windowX, windowY

        name = window.get_name()
        matches = [o for o in candidates if AXObject.get_name(o) == name]
        if len(matches) == 1:
            return matches[0], windowX, windowY

        matches = [o for o in candidates if AXUtilities.is_active(o)]
        if len(matches) == 1:
            return matches[0], windowX, windowY

        return None, -1, -1

    def _accessible_window_at_point(self, app, pX, pY):
        """Returns the accessible window and local coordinates for pointer-moved events."""

        def getTuple(obj, x, y):
            rect = AXComponent.get_rect(obj)
            return obj, x - rect.x, y - rect.y

        candidates = [o for o in AXObject.iter_children(
            app, lambda obj: self._contains_point(obj, pX, pY, Atspi.CoordType.WINDOW))]
        if len(candidates) == 1:
            return getTuple(candidates[0], pX, pY)

        matches = [o for o in candidates if AXUtilities.is_active(o)]
        if len(matches) == 1:
            return getTuple(matches[0], pX, pY)

        return None, -1, -1

    def _mouse_moved_common(self, window, pX, pY):
        tokens = [f"MOUSE REVIEW: Window at ({pX}, {pY}) is", window]
        debug.printTokens(debug.LEVEL_INFO, tokens, True)
        if not window:
            return

        script = self.app.getScriptManager().get_script(AXObject.get_application(window))
        if not script:
            return

        if AXObject.is_dead(cthulhu_state.locusOfFocus):
            menu = None
        elif AXUtilities.is_menu(cthulhu_state.locusOfFocus):
            menu = cthulhu_state.locusOfFocus
        else:
            menu = AXObject.find_ancestor(cthulhu_state.locusOfFocus, AXUtilities.is_menu)

        obj = None
        if menu:
            obj = script.utilities.descendantAtPoint(menu, pX, pY, Atspi.CoordType.WINDOW)
            tokens = ["MOUSE REVIEW: Object in", menu, f"at ({pX}, {pY}) is", obj]
            debug.printTokens(debug.LEVEL_INFO, tokens, True)

        if obj is None:
            obj = script.utilities.descendantAtPoint(window, pX, pY, Atspi.CoordType.WINDOW)
            tokens = ["MOUSE REVIEW: Object in", window, f"at ({pX}, {pY}) is", obj]
            debug.printTokens(debug.LEVEL_INFO, tokens, True)

        script = self.app.getScriptManager().get_script(AXObject.get_application(window), obj)
        if menu and obj and not AXObject.find_ancestor(obj, AXUtilities.is_menu):
            if script.utilities.intersectingRegion(obj, menu) != (0, 0, 0, 0):
                tokens = ["MOUSE REVIEW:", obj, "believed to be under", menu]
                debug.printTokens(debug.LEVEL_INFO, tokens, True)
                return

        objDocument = script.utilities.getTopLevelDocumentForObject(obj)
        if objDocument and script.utilities.inDocumentContent():
            document = script.utilities.activeDocument()
            if document != objDocument:
                tokens = ["MOUSE REVIEW:", obj, "is not in active document", document]
                debug.printTokens(debug.LEVEL_INFO, tokens, True)
                return

        if len(self._eventQueue):
            msg = "MOUSE REVIEW: Mouse moved again."
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return

        boundary = None
        x, y, width, height = self._currentMouseOver.getBoundingBox()
        if y <= pY <= y + height and self._currentMouseOver.getString():
            boundary = Atspi.TextBoundaryType.WORD_START
        elif obj == self._currentMouseOver.get_object():
            boundary = Atspi.TextBoundaryType.LINE_START
        elif AXUtilities.is_selectable(obj):
            boundary = Atspi.TextBoundaryType.LINE_START
        elif script.utilities.isMultiParagraphObject(obj):
            boundary = Atspi.TextBoundaryType.LINE_START

        new = _ItemContext(pX, pY, obj, boundary, window, script)
        if new.present(self._currentMouseOver):
            self._currentMouseOver = new

    def _on_mouse_moved_deprecated(self, event):
        """Callback for mouse:abs events."""

        pX, pY = event.detail1, event.detail2
        window, windowX, windowY = self._accessible_window_at_point_deprecated(pX, pY)
        self._mouse_moved_common(window, windowX, windowY)

    def _on_mouse_moved(self, obj, pX, pY):
        """Callback for pointer-moved events."""

        if AXObject.get_role(obj) == Atspi.Role.APPLICATION:
            window, windowX, windowY = self._accessible_window_at_point(obj, pX, pY)
            self._mouse_moved_common(window, windowX, windowY)
            return

        self._mouse_moved_common(obj, pX, pY)

    def _process_event_deprecated(self):
        if not self._eventQueue:
            return

        event = self._eventQueue.popleft()
        if len(self._eventQueue):
            return

        startTime = time.time()
        tokens = ["\nvvvvv PROCESS OBJECT EVENT", event.type, "vvvvv"]
        debug.printTokens(debug.LEVEL_INFO, tokens, False)

        self.inMouseEvent = True
        self._on_mouse_moved_deprecated(event)
        self.inMouseEvent = False

        msg = f"TOTAL PROCESSING TIME: {time.time() - startTime:.4f}\n"
        msg += f"^^^^^ PROCESS OBJECT EVENT {event.type} ^^^^^\n"
        debug.printMessage(debug.LEVEL_INFO, msg, False)

    def _process_pointer_event(self):
        if not self._eventQueue:
            return

        obj, x, y = self._eventQueue.popleft()
        if len(self._eventQueue):
            return

        startTime = time.time()
        tokens = ["\nvvvvv PROCESS POINTER-MOVED EVENT", "vvvvv"]
        debug.printTokens(debug.LEVEL_INFO, tokens, False)

        self.inMouseEvent = True
        self._on_mouse_moved(obj, x, y)
        self.inMouseEvent = False

        msg = f"TOTAL PROCESSING TIME: {time.time() - startTime:.4f}\n"
        msg += "^^^^^ PROCESS POINTER-MOVED EVENT ^^^^^\n"
        debug.printMessage(debug.LEVEL_INFO, msg, False)

    def _listener(self, event):
        """Generic listener, mainly to output debugging info."""

        if event.type.startswith("mouse:abs"):
            self._eventQueue.append(event)
            GLib.timeout_add(50, self._process_event_deprecated)

    def _on_pointer_moved(self, _device, obj, x, y):
        """Listener for pointer-moved events from devices."""

        self._eventQueue.append([obj, x, y])
        GLib.timeout_add(50, self._process_pointer_event)

_reviewer = None
def getReviewer():
    """Returns the Mouse Reviewer"""

    global _reviewer
    if _reviewer is None:
        from . import cthulhu
        _reviewer = MouseReviewer(cthulhu.cthulhuApp)
    return _reviewer
