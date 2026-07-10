#!/usr/bin/env python3
#
# Copyright (c) 2024 Stormux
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
# Cthulhu project: https://git.stormux.org/storm/cthulhu

"""Custom script for Steam Web Helper (Steam client UI)."""

__id__ = "$Id$"
__version__ = "$Revision$"
__date__ = "$Date$"
__copyright__ = "Copyright (c) 2024 Stormux"
__license__ = "LGPL"

import time
import re
from typing import Any

from gi.repository import GLib

from cthulhu import debug
from cthulhu import input_event_manager
from cthulhu import settings
from cthulhu import cthulhu_state
from cthulhu import settings_manager
from cthulhu import structural_navigation
from cthulhu.ax_object import AXObject
from cthulhu.ax_selection import AXSelection
from cthulhu.ax_text import AXText
from cthulhu.ax_utilities import AXUtilities
from cthulhu.ax_utilities_relation import AXUtilitiesRelation
from cthulhu.ax_utilities_role import AXUtilitiesRole
from cthulhu.scripts.toolkits import Chromium
from .script_utilities import Utilities

settingsManager = settings_manager.getManager()


class SteamStructuralNavigation(structural_navigation.StructuralNavigation):
    def _headingGetter(self, document, arg=None):
        def isUsefulHeading(candidate):
            if not self._script.utilities.inDocumentContent(candidate):
                return False

            text = self._script.utilities.displayedText(candidate) or AXObject.get_name(candidate)
            if not text:
                return False

            return not text.strip().isdigit()

        if arg is None:
            return super()._headingGetter(document, arg)

        headings = super()._headingGetter(document, None)
        headings = [heading for heading in headings if isUsefulHeading(heading)]
        return [heading for heading in headings if self._script.utilities.headingLevel(heading) == arg]


class Script(Chromium.Script):
    """Script for Steam Web Helper with background notification support."""

    def __init__(self, app):
        """Creates a new script for the Steam Web Helper application.

        Arguments:
        - app: the application to create a script for.
        """
        super().__init__(app)
        # CRITICAL: Enable background event processing for notifications
        # This allows Steam notifications to be spoken even when Steam
        # is not the focused application.
        self.presentIfInactive = True
        self._lastSteamNotification = ("", 0.0)
        self._steamPendingNotification = None
        self._steamNotificationDelayMs = 500
        self._lastSteamOverlaySelection = ("", 0.0)
        self._steamActiveQuickAccessTab = ""
        self._steamFriendsPanelActivationTarget = (None, "", 0.0)
        self._steamFriendsPanelActivationTargetMaxAge = 10.0
        self._steamRelativeTimePattern = re.compile(
            r"^(?:just now|now|\d+\s+(?:second|minute|hour|day|week|month|year)s?\s+ago)$",
            re.IGNORECASE
        )

    def shouldConsumeKeyboardEvent(self, keyboardEvent, handler) -> bool:
        consumes = super().shouldConsumeKeyboardEvent(keyboardEvent, handler)
        if consumes:
            return True

        return self._trySteamButtonActivation(keyboardEvent)

    def onShowingChanged(self, event):
        """Callback for object:state-changed:showing accessibility events."""

        # Check if this is a Steam notification/alert becoming visible
        if event.detail1 and self._isSteamNotification(event.source):
            self._presentSteamNotification(event.source)
            return

        # Fall through to Chromium/web handling
        super().onShowingChanged(event)

    def getUtilities(self):
        return Utilities(self)

    def onChildrenAdded(self, event):
        """Callback for object:children-changed:add accessibility events."""

        # Check if a notification element was added
        if self._isSteamNotification(event.any_data):
            self._presentSteamNotification(event.any_data)
            return

        if self._presentSteamFriendsPanelNavigation(event):
            return True

        if self._handleSteamVirtualizedListMutation(event):
            return True

        super().onChildrenAdded(event)

    def onChildrenRemoved(self, event):
        """Callback for object:children-changed:removed accessibility events."""

        if self._handleSteamVirtualizedListMutation(event):
            return True

        return super().onChildrenRemoved(event)

    def getStructuralNavigation(self):
        types = self.getEnabledStructuralNavigationTypes()
        enable = settingsManager.getSetting('structuralNavigationEnabled')
        return SteamStructuralNavigation(self, types, enable)

    def onFocusedChanged(self, event):
        """Callback for object:state-changed:focused accessibility events."""

        if event.detail1 and AXUtilities.is_document_web(event.source):
            prevDocument = self.utilities.getDocumentForObject(cthulhu_state.locusOfFocus)
            if prevDocument and AXUtilities.is_embedded(prevDocument) \
               and self.utilities.inDocumentContent(cthulhu_state.locusOfFocus):
                msg = "STEAM: Ignoring focus event for top-level document while in embedded content"
                debug.printMessage(debug.LEVEL_INFO, msg, True)
                return True

        if event.detail1 \
           and AXUtilitiesRole.is_button(event.source) \
           and cthulhu_state.locusOfFocus in AXUtilitiesRelation.get_is_labelled_by(event.source):
            msg = "STEAM: Ignoring focus event for labelled button"
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return True

        return super().onFocusedChanged(event)

    def onNameChanged(self, event):
        """Callback for object:property-change:accessible-name events."""

        self._logSteamNavigationEvent("name-changed", event)
        if self._presentSteamFriendsPanelNavigation(event):
            return True

        return super().onNameChanged(event)

    def onTextInserted(self, event):
        """Callback for object:text-changed:insert accessibility events."""

        if self._presentSteamLiveRegionText(event):
            return

        if self._presentSteamFriendsPanelNavigation(event):
            return True

        super().onTextInserted(event)

    def onCaretMoved(self, event):
        """Callback for object:text-caret-moved accessibility events."""

        if self._isSteamLoadingSpinnerCaretEvent(event):
            msg = "STEAM: Ignoring caret event from transient loading spinner"
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return True

        return super().onCaretMoved(event)

    def onSelectionChanged(self, event):
        """Callback for object:selection-changed accessibility events."""

        self._logSteamNavigationEvent("selection-changed", event)
        if self._presentSteamOverlaySelection(event):
            return True
        return super().onSelectionChanged(event)

    def onSelectedChanged(self, event):
        """Callback for object:state-changed:selected accessibility events."""

        self._logSteamNavigationEvent("selected-changed", event)
        if self._presentSteamOverlaySelection(event):
            return True
        return super().onSelectedChanged(event)

    def onActiveDescendantChanged(self, event):
        """Callback for object:active-descendant-changed accessibility events."""

        self._logSteamNavigationEvent("active-descendant-changed", event)
        return super().onActiveDescendantChanged(event)

    def _handleSteamVirtualizedListMutation(self, event):
        if not event or not self.utilities.isSteamVirtualizedList(event.source):
            return False

        focus = cthulhu_state.locusOfFocus
        if not focus or AXObject.is_dead(focus):
            return False

        if not AXObject.find_ancestor(focus, lambda x: x == event.source):
            return False

        AXObject.clear_cache_now("children-changed event.")
        self.utilities.clearSteamVirtualizedListCaches()
        msg = "STEAM: Skipping generic web cache dump for virtualized list churn near focus"
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        return True

    def _presentSteamOverlaySelection(self, event) -> bool:
        if not event:
            return False

        eventType = getattr(event, "type", "")
        if not isinstance(eventType, str) or not (
            eventType.startswith("object:selection-changed")
            or eventType.startswith("object:state-changed:selected")
        ):
            return False

        if not self._activeX11WindowIsSteamSelectionContext():
            return False

        if not self._steamOverlaySelectionWasUserInitiated():
            return False

        obj = self._getSteamOverlaySelectionObject(event)
        if not obj or not self._isSteamOverlaySelectionObject(obj):
            return False

        text = self._getSteamOverlaySelectionText(obj)
        if not text:
            return False

        if AXUtilities.is_page_tab(obj):
            self._steamActiveQuickAccessTab = text
            self._clearSteamFriendsPanelActivationTarget()

        if self._isDuplicateSteamOverlaySelection(text):
            msg = f"STEAM: Suppressing duplicate overlay selection: {text}"
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return True

        self.presentMessage(text, force=True, interrupt=True)
        msg = f"STEAM: Presented overlay selection: {text}"
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        return True

    def _getSteamOverlaySelectionObject(self, event):
        if event.type.startswith("object:state-changed:selected"):
            if not event.detail1:
                return None
            return event.source

        if not event.type.startswith("object:selection-changed"):
            return None

        for child in AXSelection.get_selected_children(event.source):
            if child:
                return child

        anyData = event.any_data
        if anyData is not None and not isinstance(anyData, (bool, int, float, str)):
            return anyData

        return event.source

    def _isSteamOverlaySelectionObject(self, obj) -> bool:
        if not obj:
            return False

        try:
            if not self.utilities.inDocumentContent(obj):
                return False
        except Exception:
            return False

        if not self._hasSteamOverlaySelectionContext(obj):
            return False

        if not (
            AXUtilities.is_page_tab(obj)
            or AXUtilities.is_list_item(obj)
            or AXUtilities.is_menu_item(obj)
            or AXUtilities.is_button(obj)
            or AXUtilities.is_push_button(obj)
        ):
            return False

        return bool(self._getSteamOverlaySelectionText(obj))

    def _getSteamOverlaySelectionText(self, obj) -> str:
        text = self.utilities.displayedText(obj) or AXObject.get_name(obj) or ""
        text = self._normalizeSteamNotificationText(text)
        if text:
            return text

        return self._getSteamQuickAccessTabLabel(obj)

    def _getSteamQuickAccessTabLabel(self, obj) -> str:
        if not AXUtilities.is_page_tab(obj):
            return ""

        if not self._hasSteamQuickAccessMarker(obj):
            return ""

        tabId = AXObject.get_attribute(obj, "id") or ""
        quickAccessTabLabels = {
            "quickaccess_tab_3": "Friends",
        }
        label = quickAccessTabLabels.get(tabId, "")
        if label:
            msg = f"STEAM: Inferred QuickAccess tab label: {label}"
            debug.printMessage(debug.LEVEL_INFO, msg, True)

        return label

    def _presentSteamFriendsPanelNavigation(self, event) -> bool:
        if not self._steamFriendsPanelNavigationIsExpected(event):
            return False

        obj = self._getSteamFriendsPanelNavigationObject(event)
        if not obj or not self._isSteamFriendsPanelNavigationObject(obj):
            return False

        text = self._getSteamFriendsPanelNavigationText(obj)
        if not text:
            return False

        self._rememberSteamFriendsPanelActivationTarget(obj, text)
        if self._isDuplicateSteamOverlaySelection(text):
            msg = f"STEAM: Suppressing duplicate Friends panel item: {text}"
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return True

        self.presentMessage(text, force=True, interrupt=True)
        msg = f"STEAM: Presented Friends panel item: {text}"
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        return True

    def _steamFriendsPanelNavigationIsExpected(self, event) -> bool:
        if not event:
            return False

        eventType = getattr(event, "type", "")
        if not isinstance(eventType, str) or not eventType.startswith((
            "object:property-change:accessible-name",
            "object:active-descendant-changed",
        )):
            return False

        if getattr(self, "_steamActiveQuickAccessTab", "") != "Friends":
            return False

        if not self._activeX11WindowIsSteamSelectionContext():
            return False

        return self._steamOverlaySelectionWasUserInitiated()

    @staticmethod
    def _getSteamFriendsPanelNavigationObject(event):
        anyData = getattr(event, "any_data", None)
        if anyData is not None and not isinstance(anyData, (bool, int, float, str, bytes)):
            return anyData

        return getattr(event, "source", None)

    def _isSteamFriendsPanelNavigationObject(self, obj) -> bool:
        try:
            if not self._hasSteamQuickAccessMarker(obj):
                return False
        except Exception:
            return False

        if AXUtilities.is_page_tab(obj) or AXUtilities.is_page_tab_list(obj):
            return False

        if self._isIgnoredSteamFriendsPanelObject(obj):
            return False

        return (
            AXUtilities.is_list_item(obj)
            or AXUtilities.is_button(obj)
            or AXUtilities.is_push_button(obj)
            or AXUtilities.is_table_row(obj)
        )

    def _isIgnoredSteamFriendsPanelObject(self, obj) -> bool:
        def isIgnored(candidate) -> bool:
            if candidate is None:
                return False

            className = AXObject.get_attribute(candidate, "class") or ""
            accessibleId = AXObject.get_attribute(candidate, "id") or ""
            searchable = f"{className} {accessibleId}".casefold()
            ignoredMarkers = (
                "addfriendbutton",
                "chathistorycontainer",
                "chatdialogs",
                "chatwindow",
                "chatentry",
                "chatmessage",
                "messagelist",
                "messageinput",
                "textarea",
            )
            return any(marker in searchable for marker in ignoredMarkers)

        try:
            return AXObject.find_ancestor_inclusive(obj, isIgnored) is not None
        except Exception:
            return False

    def _getSteamFriendsPanelNavigationText(self, obj) -> str:
        text = self._getSteamFriendsPanelReadableText(obj)
        if self._isUsefulSteamFriendsPanelText(text):
            return text

        return ""

    def _rememberSteamFriendsPanelActivationTarget(self, obj: Any, text: str) -> None:
        self._steamFriendsPanelActivationTarget = (obj, text, time.monotonic())

    def _clearSteamFriendsPanelActivationTarget(self) -> None:
        self._steamFriendsPanelActivationTarget = (None, "", 0.0)

    def _getSteamFriendsPanelActivationTarget(self) -> Any:
        if getattr(self, "_steamActiveQuickAccessTab", "") != "Friends":
            return None

        if not self._activeX11WindowIsSteamSelectionContext():
            return None

        obj, text, timestamp = getattr(
            self,
            "_steamFriendsPanelActivationTarget",
            (None, "", 0.0),
        )
        if not obj or not text:
            return None

        maxAge = getattr(self, "_steamFriendsPanelActivationTargetMaxAge", 10.0)
        if time.monotonic() - timestamp > maxAge:
            msg = f"STEAM: Clearing stale Friends panel activation target: {text}"
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            self._clearSteamFriendsPanelActivationTarget()
            return None

        try:
            if AXObject.is_dead(obj):
                self._clearSteamFriendsPanelActivationTarget()
                return None
        except Exception:
            self._clearSteamFriendsPanelActivationTarget()
            return None

        if not self._isSteamFriendsPanelNavigationObject(obj):
            self._clearSteamFriendsPanelActivationTarget()
            return None

        return obj

    def _getSteamFriendsPanelReadableText(self, obj) -> str:
        text = ""
        try:
            text = self.utilities.displayedText(obj) or AXObject.get_name(obj) or ""
        except Exception:
            try:
                text = AXObject.get_name(obj) or ""
            except Exception:
                text = ""

        text = self._normalizeSteamFriendsPanelText(text)
        if text:
            return text

        try:
            if AXObject.supports_text(obj):
                text = AXText.get_all_text(obj) or ""
        except Exception:
            text = ""

        return self._normalizeSteamFriendsPanelText(text)

    def _normalizeSteamFriendsPanelText(self, text: str) -> str:
        if not text:
            return ""

        text = text.replace(self.EMBEDDED_OBJECT_CHARACTER, " ")
        text = text.replace("[OBJ]", " ")
        return " ".join(text.split())

    @staticmethod
    def _isUsefulSteamFriendsPanelText(text: str) -> bool:
        if not text:
            return False

        textLower = text.casefold()
        if textLower in {"friends", "add friend", "unlabeled image"}:
            return False

        ignoredFragments = (
            "loading older messages",
            "hold to send a quick message",
            "is typing a message",
        )
        if any(fragment in textLower for fragment in ignoredFragments):
            return False

        return not text.isdigit()

    def _hasSteamQuickAccessMarker(self, obj) -> bool:
        def hasMarker(candidate) -> bool:
            if candidate is None:
                return False

            name = AXObject.get_name(candidate) or ""
            if name.startswith("QuickAccess_uid"):
                return True

            accessibleId = AXObject.get_attribute(candidate, "id") or ""
            if accessibleId.startswith("quickaccess_"):
                return True

            className = AXObject.get_attribute(candidate, "class") or ""
            return "quickaccess" in className.casefold()

        return AXObject.find_ancestor_inclusive(obj, hasMarker) is not None

    def _hasSteamOverlaySelectionContext(self, obj) -> bool:
        if self._hasSteamQuickAccessMarker(obj):
            return True

        return self._isSteamBigPictureDocumentObject(obj)

    def _isSteamBigPictureDocumentObject(self, obj) -> bool:
        try:
            document = self.utilities.getTopLevelDocumentForObject(obj)
            if not document:
                document = self.utilities.getDocumentForObject(obj)
        except Exception:
            return False

        if not document:
            return False

        try:
            uri = self.utilities.documentFrameURI(document) or ""
        except Exception:
            uri = ""

        if "steamloopback.host" in uri.casefold():
            return True

        name = AXObject.get_name(document) or ""
        return name.strip() == "Steam Big Picture Mode"

    def _steamOverlaySelectionWasUserInitiated(self) -> bool:
        event = cthulhu_state.lastNonModifierKeyEvent or cthulhu_state.lastInputEvent
        if event is None:
            return False

        modifiers = getattr(event, "modifiers", 0) or 0
        if modifiers:
            return False

        key = getattr(event, "event_string", None) or getattr(event, "keyval_name", "")
        return key in {"Left", "Right", "Up", "Down", "Return", "KP_Enter", "space", " "}

    def _activeX11WindowIsSteamGame(self) -> bool:
        window = input_event_manager.get_manager()._get_active_x11_window()
        return self._x11WindowHasSteamGameClass(window)

    def _activeX11WindowIsSteamSelectionContext(self) -> bool:
        window = input_event_manager.get_manager()._get_active_x11_window()
        return self._x11WindowHasSteamGameClass(window) or self._x11WindowIsSteamBigPicture(window)

    @classmethod
    def _x11WindowHasSteamGameClass(cls, window) -> bool:
        if window is None:
            return False

        identifiers = [
            cls._safeSteamWindowCall(window, "get_class_group_name"),
            cls._safeSteamWindowCall(window, "get_class_instance_name"),
        ]
        classGroup = cls._safeSteamWindowCall(window, "get_class_group")
        if classGroup is not None:
            identifiers.extend([
                cls._safeSteamWindowCall(classGroup, "get_name"),
                cls._safeSteamWindowCall(classGroup, "get_res_class"),
            ])

        return any(cls._isSteamGameWindowIdentifier(identifier) for identifier in identifiers)

    @classmethod
    def _x11WindowIsSteamBigPicture(cls, window) -> bool:
        if window is None:
            return False

        name = cls._safeSteamWindowCall(window, "get_name")
        if not isinstance(name, str) or name.strip() != "Steam Big Picture Mode":
            return False

        identifiers = [
            cls._safeSteamWindowCall(window, "get_class_group_name"),
            cls._safeSteamWindowCall(window, "get_class_instance_name"),
        ]
        classGroup = cls._safeSteamWindowCall(window, "get_class_group")
        if classGroup is not None:
            identifiers.extend([
                cls._safeSteamWindowCall(classGroup, "get_name"),
                cls._safeSteamWindowCall(classGroup, "get_res_class"),
            ])

        normalized = {
            identifier.strip().casefold()
            for identifier in identifiers
            if isinstance(identifier, str)
        }
        return bool(normalized.intersection({"steam", "steamwebhelper"}))

    @staticmethod
    def _safeSteamWindowCall(window: Any, attrName: str):
        attr = getattr(window, attrName, None)
        if not callable(attr):
            return None

        try:
            return attr()
        except Exception:
            return None

    @staticmethod
    def _isSteamGameWindowIdentifier(identifier) -> bool:
        if not isinstance(identifier, str):
            return False
        return identifier.strip().casefold().startswith("steam_app_")

    def _isDuplicateSteamOverlaySelection(self, text: str) -> bool:
        lastText, lastTime = getattr(self, "_lastSteamOverlaySelection", ("", 0.0))
        now = time.monotonic()
        if text == lastText and now - lastTime < 0.75:
            return True

        self._lastSteamOverlaySelection = (text, now)
        return False

    def _isSteamLoadingSpinnerCaretEvent(self, event) -> bool:
        if not (event and event.type.startswith("object:text-caret-moved")):
            return False

        source = getattr(event, "source", None)
        if not source or not self.utilities.inDocumentContent(source):
            return False

        if AXObject.get_name(source):
            return False

        try:
            children = list(AXObject.iter_children(source))
        except Exception:
            return False

        if not children:
            return False

        for child in children:
            if not AXUtilities.is_image_or_canvas(child):
                continue
            name = AXObject.get_name(child) or ""
            if name.strip().casefold() == "steam spinner":
                return True

        return False

    def _trySteamButtonActivation(self, keyboardEvent) -> bool:
        if keyboardEvent.event_string not in ["Return", "KP_Enter"]:
            return False

        if not keyboardEvent.is_pressed_key():
            return False

        if getattr(keyboardEvent, "modifiers", 0):
            return False

        friendsPanelTarget = self._getSteamFriendsPanelActivationTarget()
        obj = friendsPanelTarget or self._getClickableActivationTarget()
        if not obj:
            return False

        try:
            if not self.utilities.inDocumentContent(obj):
                return False
        except Exception:
            return False

        if not (AXUtilities.is_button(obj) or AXUtilities.is_push_button(obj)):
            return False

        if not any(
            AXObject.has_action(obj, actionName)
            for actionName in ["press", "click", "click-ancestor", "activate", "open", "jump"]
        ):
            return False

        if self._performClickableAction(obj):
            self._logSteamFriendsPanelActivation(friendsPanelTarget)
            return True

        from cthulhu import ax_event_synthesizer
        result = ax_event_synthesizer.AXEventSynthesizer.click_object(obj)
        if result:
            self._logSteamFriendsPanelActivation(friendsPanelTarget)
            self._restoreFocusAfterClick(obj)
            return True

        return False

    def _logSteamFriendsPanelActivation(self, obj: Any) -> None:
        if obj is None:
            return

        target, text, _timestamp = getattr(
            self,
            "_steamFriendsPanelActivationTarget",
            (None, "", 0.0),
        )
        if obj is not target or not text:
            return

        msg = f"STEAM: Activated Friends panel item: {text}"
        debug.printMessage(debug.LEVEL_INFO, msg, True)

    def _isSteamNotification(self, obj):
        """Detect if object is a Steam notification.

        Arguments:
        - obj: the accessible object to check

        Returns True if obj appears to be a notification element.
        """
        if obj is None:
            return False

        # Check for NOTIFICATION or ALERT roles
        if AXUtilities.is_notification(obj) or AXUtilities.is_alert(obj):
            msg = "STEAM: Found notification/alert role"
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return True

        # Check for live region with assertive/polite politeness
        # (Steam may use ARIA live regions for toasts)
        liveAttr = AXObject.get_attribute(obj, 'live')
        containerLive = AXObject.get_attribute(obj, 'container-live')
        if liveAttr in ['assertive', 'polite'] or containerLive in ['assertive', 'polite']:
            politeness = liveAttr or containerLive
            msg = f"STEAM: Found live region with politeness: {politeness}"
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return True

        def isNotificationCandidate(candidate):
            if AXUtilities.is_notification(candidate) or AXUtilities.is_alert(candidate):
                return True
            candidateLive = AXObject.get_attribute(candidate, 'live')
            candidateContainerLive = AXObject.get_attribute(candidate, 'container-live')
            return candidateLive in ['assertive', 'polite'] or candidateContainerLive in ['assertive', 'polite']

        ancestor = AXObject.find_ancestor(obj, isNotificationCandidate)
        if ancestor:
            msg = "STEAM: Found notification ancestor"
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return True

        return False

    def _findSteamNotificationRoot(self, obj):
        if obj is None:
            return None

        if AXUtilities.is_notification(obj) or AXUtilities.is_alert(obj):
            return obj

        def isNotificationRole(candidate):
            return AXUtilities.is_notification(candidate) or AXUtilities.is_alert(candidate)

        ancestorNotification = AXObject.find_ancestor(obj, isNotificationRole)
        if ancestorNotification:
            return ancestorNotification

        liveAttr = AXObject.get_attribute(obj, 'live')
        containerLive = AXObject.get_attribute(obj, 'container-live')
        if liveAttr in ['assertive', 'polite'] or containerLive in ['assertive', 'polite']:
            return obj

        def isLiveRegionCandidate(candidate):
            candidateLive = AXObject.get_attribute(candidate, 'live')
            candidateContainerLive = AXObject.get_attribute(candidate, 'container-live')
            return candidateLive in ['assertive', 'polite'] or candidateContainerLive in ['assertive', 'polite']

        return AXObject.find_ancestor(obj, isLiveRegionCandidate)

    def _presentSteamNotification(self, obj):
        """Speak and save the notification.

        Arguments:
        - obj: the notification accessible object
        """
        text = self._getNotificationText(obj)
        if not text:
            msg = "STEAM: Notification had no text content"
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return

        self._presentSteamNotificationText(text, obj)

    def _logSteamNavigationEvent(self, label, event):
        if not event:
            return

        sourceInfo = self._describeSteamObject(event.source)
        anyDataInfo = self._describeSteamEventAnyData(event.any_data)
        msg = f"STEAM: {label}: source={sourceInfo}; any_data={anyDataInfo}"
        debug.printMessage(debug.LEVEL_INFO, msg, True)

    def _describeSteamEventAnyData(self, anyData):
        if isinstance(anyData, str):
            text = self._normalizeSteamNotificationText(anyData)
            if not text:
                return "string('')"
            return f"string('{text}')"
        if anyData is None:
            return "None"
        if isinstance(anyData, (bool, int, float)):
            return repr(anyData)
        return self._describeSteamObject(anyData)

    def _describeSteamObject(self, obj):
        if obj is None:
            return "None"

        try:
            name = AXObject.get_name(obj) or ""
            description = AXObject.get_description(obj) or ""
            roleName = AXObject.get_role_name(obj) or ""
            text = self.utilities.displayedText(obj) or ""
            path = AXObject.get_path(obj)

            name = self._normalizeSteamNotificationText(name)
            description = self._normalizeSteamNotificationText(description)
            text = self._normalizeSteamNotificationText(text)

            return (
                f"role='{roleName}' "
                f"name='{name}' "
                f"description='{description}' "
                f"text='{text}' "
                f"path={path}"
            )
        except Exception as error:
            return (
                f"uninspectable(type={type(obj).__name__}, "
                f"value={obj!r}, error={error})"
            )

    def _presentSteamLiveRegionText(self, event):
        if not isinstance(event.any_data, str):
            return False

        text = event.any_data.strip()
        if not text:
            return False

        if not self._isSteamLiveRegion(event.source):
            return False

        notificationRoot = self._findSteamNotificationRoot(event.source)
        sourceObj = notificationRoot or event.source
        if notificationRoot:
            fullText = self._getNotificationText(notificationRoot)
            if fullText:
                text = fullText

        msg = f"STEAM: Live region text inserted: {text}"
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        self._presentSteamNotificationText(text, sourceObj)
        return True

    def _isSteamLiveRegion(self, obj):
        if not obj:
            return False

        liveAttr = AXObject.get_attribute(obj, 'live')
        containerLive = AXObject.get_attribute(obj, 'container-live')
        if liveAttr in ['assertive', 'polite'] or containerLive in ['assertive', 'polite']:
            return True

        def isLiveRegion(candidate):
            candidateLive = AXObject.get_attribute(candidate, 'live')
            candidateContainerLive = AXObject.get_attribute(candidate, 'container-live')
            return candidateLive in ['assertive', 'polite'] \
                or candidateContainerLive in ['assertive', 'polite']

        return AXObject.find_ancestor(obj, isLiveRegion) is not None

    def _presentSteamNotificationText(self, text, obj):
        self._queueSteamNotification(text, obj)

    def _isDuplicateSteamNotification(self, text):
        lastText, lastTime = self._lastSteamNotification
        now = time.monotonic()
        if text == lastText and (now - lastTime) < 1.0:
            return True

        self._lastSteamNotification = (text, now)
        return False

    def _presentSteamNotificationTextNow(self, text, obj):
        if self._isDuplicateSteamNotification(text):
            msg = "STEAM: Suppressing duplicate notification"
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return

        notificationMsg = f"Steam: {text}"

        # Speak the notification
        voice = self.speechGenerator.voice(obj=obj, string=notificationMsg)
        self.speakMessage(notificationMsg, voice=voice)

        # Display on braille
        self.displayBrailleMessage(notificationMsg, flashTime=settings.brailleFlashTime)

        # Save to notification history
        self.notificationPresenter.save_notification(notificationMsg)

        msg = f"STEAM: Presented notification: {text}"
        debug.printMessage(debug.LEVEL_INFO, msg, True)

    def _normalizeSteamNotificationText(self, text):
        if not text:
            return ""
        return " ".join(text.split())

    def _isSteamRelativeTimestamp(self, text):
        text = self._normalizeSteamNotificationText(text)
        if not text:
            return False
        return self._steamRelativeTimePattern.match(text) is not None

    def _appendSteamTimestamp(self, baseText, timestampText):
        if not baseText:
            return timestampText
        if baseText[-1] in ".!?":
            return f"{baseText} {timestampText}"
        return f"{baseText}. {timestampText}"

    def _getSteamNotificationIdentity(self, obj):
        if obj is None:
            return None

        try:
            path = AXObject.get_path(obj)
        except Exception:
            path = None

        if path is not None:
            return tuple(path)

        try:
            return hash(obj)
        except TypeError:
            return id(obj)

    def _combineSteamNotificationFragments(self, firstText, secondText):
        combined = f"{firstText} {secondText}"
        return self._normalizeSteamNotificationText(combined)

    def _steamTextContains(self, text, other):
        textNorm = self._normalizeSteamNotificationText(text).lower()
        otherNorm = self._normalizeSteamNotificationText(other).lower()
        if not textNorm or not otherNorm:
            return False
        if len(otherNorm) < 4:
            return textNorm == otherNorm
        return otherNorm in textNorm

    def _queueSteamNotification(self, text, obj):
        text = self._normalizeSteamNotificationText(text)
        if not text:
            return
        sourceKey = self._getSteamNotificationIdentity(obj)

        pending = self._steamPendingNotification
        if self._isSteamRelativeTimestamp(text):
            if pending:
                if pending.get("timestampOnly"):
                    pending["text"] = text
                else:
                    pending["text"] = self._appendSteamTimestamp(pending["text"], text)
                if obj:
                    pending["obj"] = obj
                pending["sourceKey"] = sourceKey
                self._resetSteamPendingTimer()
                return

            self._steamPendingNotification = {
                "text": text,
                "obj": obj,
                "timerId": None,
                "timestampOnly": True,
                "sourceKey": sourceKey
            }
            self._resetSteamPendingTimer()
            return

        if pending:
            pendingText = pending["text"]
            if pending.get("timestampOnly"):
                pending["text"] = self._appendSteamTimestamp(text, pendingText)
                pending["timestampOnly"] = False
                if obj:
                    pending["obj"] = obj
                pending["sourceKey"] = sourceKey
                self._resetSteamPendingTimer()
                return

            if text == pendingText:
                if obj:
                    pending["obj"] = obj
                pending["sourceKey"] = sourceKey
                return

            if self._steamTextContains(text, pendingText):
                pending["text"] = text
                if obj:
                    pending["obj"] = obj
                pending["sourceKey"] = sourceKey
                self._resetSteamPendingTimer()
                return

            if self._steamTextContains(pendingText, text):
                if obj:
                    pending["obj"] = obj
                pending["sourceKey"] = sourceKey
                return

            # Steam often emits multi-line toasts as separate live-region fragments.
            # Keep fragments from the same toast together instead of speaking the first
            # line immediately and the complete toast later.
            if sourceKey is not None and sourceKey == pending.get("sourceKey"):
                pending["text"] = self._combineSteamNotificationFragments(pendingText, text)
                if obj:
                    pending["obj"] = obj
                pending["sourceKey"] = sourceKey
                self._resetSteamPendingTimer()
                return

            self._flushSteamPendingNotification(fromTimer=False)

        self._steamPendingNotification = {
            "text": text,
            "obj": obj,
            "timerId": None,
            "timestampOnly": False,
            "sourceKey": sourceKey
        }
        self._resetSteamPendingTimer()

    def _resetSteamPendingTimer(self):
        pending = self._steamPendingNotification
        if not pending:
            return
        timerId = pending.get("timerId")
        if timerId is not None:
            GLib.source_remove(timerId)
        pending["timerId"] = GLib.timeout_add(
            self._steamNotificationDelayMs,
            self._onSteamPendingTimeout
        )

    def _onSteamPendingTimeout(self):
        self._flushSteamPendingNotification(fromTimer=True)
        return False

    def _flushSteamPendingNotification(self, fromTimer):
        pending = self._steamPendingNotification
        if not pending:
            return
        timerId = pending.get("timerId")
        if not fromTimer and timerId is not None:
            GLib.source_remove(timerId)
        self._steamPendingNotification = None
        if pending.get("timestampOnly"):
            msg = "STEAM: Dropping timestamp-only notification"
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return
        self._presentSteamNotificationTextNow(pending["text"], pending["obj"])

    def _getNotificationText(self, obj):
        """Extract text from notification element.

        Arguments:
        - obj: the notification accessible object

        Returns the text content of the notification, or empty string if none found.
        """
        def getText(candidate):
            name = AXObject.get_name(candidate)
            if name:
                return name
            return self.utilities.displayedText(candidate)

        # Try getting name directly
        text = getText(obj)
        if text:
            return text

        # Try getting all text from labels/text elements
        texts = []
        for label in AXUtilities.find_all_labels(obj):
            text = getText(label)
            if text:
                texts.append(text)

        if texts:
            return ' '.join(texts)

        def isNamedButton(candidate):
            if not AXUtilitiesRole.is_button(candidate):
                return False
            return bool(getText(candidate))

        descendantButton = AXObject.find_descendant(obj, isNamedButton)
        if descendantButton:
            return getText(descendantButton)

        ancestorButton = AXObject.find_ancestor(obj, isNamedButton)
        if ancestorButton:
            return getText(ancestorButton)

        def hasReadableText(candidate):
            return bool(getText(candidate))

        descendantText = AXObject.find_descendant(obj, hasReadableText)
        if descendantText:
            return getText(descendantText)

        # Fall back to displayed text of the object itself
        return ""
