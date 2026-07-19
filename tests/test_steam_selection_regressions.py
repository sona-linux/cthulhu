import sys
import unittest
from pathlib import Path
from unittest import mock

import gi

gi.require_version("Gdk", "3.0")
gi.require_version("Gtk", "3.0")

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "src"))

soundGeneratorModule = sys.modules.get("cthulhu.sound_generator")
if soundGeneratorModule is not None and not hasattr(soundGeneratorModule, "SoundGenerator"):
    class _StubSoundGenerator:
        pass

    soundGeneratorModule.SoundGenerator = _StubSoundGenerator

from cthulhu.scripts.apps.steamwebhelper import script as steam_script
from cthulhu.scripts.apps.steamwebhelper import script_utilities as steam_script_utilities


class SteamSelectionChangedTests(unittest.TestCase):
    def test_selection_changed_tolerates_scalar_any_data(self):
        testScript = steam_script.Script.__new__(steam_script.Script)
        source = object()
        event = mock.Mock(source=source, any_data=0)
        chromiumCalls = []

        def displayedText(obj):
            if obj is source:
                return ""
            raise TypeError("argument self: Expected Atspi.Accessible, but got int")

        def get_name(obj):
            if obj is source:
                return "Notifications"
            raise TypeError("argument self: Expected Atspi.Accessible, but got int")

        testScript.utilities = mock.Mock()
        testScript.utilities.displayedText.side_effect = displayedText

        def chromiumOnSelectionChanged(self, selectionEvent):
            chromiumCalls.append((self, selectionEvent))
            return True

        with (
            mock.patch.object(steam_script.AXObject, "get_name", side_effect=get_name),
            mock.patch.object(steam_script.AXObject, "get_description", return_value=""),
            mock.patch.object(steam_script.AXObject, "get_role_name", return_value="page tab list"),
            mock.patch.object(steam_script.AXObject, "get_path", return_value=[1, 2, 3]),
            mock.patch.object(
                steam_script.Chromium.Script,
                "onSelectionChanged",
                new=chromiumOnSelectionChanged,
            ),
        ):
            self.assertTrue(testScript.onSelectionChanged(event))

        self.assertEqual(chromiumCalls, [(testScript, event)])


class SteamOverlaySelectionPresentationTests(unittest.TestCase):
    def test_selected_changed_presents_quick_access_item_over_steam_game(self):
        testScript = steam_script.Script.__new__(steam_script.Script)
        source = object()
        lastEvent = mock.Mock(event_string="Down", modifiers=0)
        event = mock.Mock(
            type="object:state-changed:selected",
            source=source,
            detail1=1,
            any_data=None,
        )

        testScript.utilities = mock.Mock()
        testScript.utilities.inDocumentContent.return_value = True
        testScript.utilities.displayedText.return_value = ""
        testScript.presentMessage = mock.Mock()
        testScript._lastSteamOverlaySelection = ("", 0.0)

        chromiumCalls = []

        def chromiumOnSelectedChanged(self, selectedEvent):
            chromiumCalls.append((self, selectedEvent))
            return False

        with (
            mock.patch.object(
                steam_script.Script,
                "_activeX11WindowIsSteamSelectionContext",
                return_value=True,
            ),
            mock.patch.object(steam_script.Script, "_hasSteamQuickAccessMarker", return_value=True),
            mock.patch.object(steam_script.cthulhu_state, "lastNonModifierKeyEvent", lastEvent),
            mock.patch.object(steam_script.cthulhu_state, "lastInputEvent", None),
            mock.patch.object(steam_script.AXObject, "get_name", return_value="Quick Settings"),
            mock.patch.object(steam_script.AXUtilities, "is_page_tab", return_value=True),
            mock.patch.object(steam_script.AXUtilities, "is_list_item", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_menu_item", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_button", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_push_button", return_value=False),
            mock.patch.object(
                steam_script.Chromium.Script,
                "onSelectedChanged",
                new=chromiumOnSelectedChanged,
            ),
        ):
            self.assertTrue(testScript.onSelectedChanged(event))

        testScript.presentMessage.assert_called_once_with(
            "Quick Settings",
            force=True,
            interrupt=True,
        )
        self.assertEqual(chromiumCalls, [])

    def test_selected_changed_presents_inferred_quick_access_friends_tab_label(self):
        testScript = steam_script.Script.__new__(steam_script.Script)
        source = object()
        lastEvent = mock.Mock(event_string="Down", modifiers=0)
        event = mock.Mock(
            type="object:state-changed:selected",
            source=source,
            detail1=1,
            any_data=None,
        )

        testScript.utilities = mock.Mock()
        testScript.utilities.inDocumentContent.return_value = True
        testScript.utilities.displayedText.return_value = ""
        testScript.presentMessage = mock.Mock()
        testScript._lastSteamOverlaySelection = ("", 0.0)

        chromiumCalls = []

        def chromiumOnSelectedChanged(self, selectedEvent):
            chromiumCalls.append((self, selectedEvent))
            return False

        with (
            mock.patch.object(
                steam_script.Script,
                "_activeX11WindowIsSteamSelectionContext",
                return_value=True,
            ),
            mock.patch.object(steam_script.Script, "_hasSteamQuickAccessMarker", return_value=True),
            mock.patch.object(steam_script.cthulhu_state, "lastNonModifierKeyEvent", lastEvent),
            mock.patch.object(steam_script.cthulhu_state, "lastInputEvent", None),
            mock.patch.object(steam_script.AXObject, "get_name", return_value=""),
            mock.patch.object(
                steam_script.AXObject,
                "get_attribute",
                side_effect=lambda obj, name: "quickaccess_tab_3" if name == "id" else "",
            ),
            mock.patch.object(steam_script.AXUtilities, "is_page_tab", return_value=True),
            mock.patch.object(steam_script.AXUtilities, "is_list_item", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_menu_item", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_button", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_push_button", return_value=False),
            mock.patch.object(
                steam_script.Chromium.Script,
                "onSelectedChanged",
                new=chromiumOnSelectedChanged,
            ),
        ):
            self.assertTrue(testScript.onSelectedChanged(event))

        testScript.presentMessage.assert_called_once_with(
            "Friends",
            force=True,
            interrupt=True,
        )
        self.assertEqual(chromiumCalls, [])
        self.assertEqual(testScript._steamActiveQuickAccessTab, "Friends")

    def test_selected_changed_defers_unknown_unnamed_quick_access_tab(self):
        testScript = steam_script.Script.__new__(steam_script.Script)
        source = object()
        lastEvent = mock.Mock(event_string="Down", modifiers=0)
        event = mock.Mock(
            type="object:state-changed:selected",
            source=source,
            detail1=1,
            any_data=None,
        )

        testScript.utilities = mock.Mock()
        testScript.utilities.inDocumentContent.return_value = True
        testScript.utilities.displayedText.return_value = ""
        testScript.presentMessage = mock.Mock()

        chromiumCalls = []

        def chromiumOnSelectedChanged(self, selectedEvent):
            chromiumCalls.append((self, selectedEvent))
            return "handled"

        with (
            mock.patch.object(
                steam_script.Script,
                "_activeX11WindowIsSteamSelectionContext",
                return_value=True,
            ),
            mock.patch.object(steam_script.Script, "_hasSteamQuickAccessMarker", return_value=True),
            mock.patch.object(steam_script.cthulhu_state, "lastNonModifierKeyEvent", lastEvent),
            mock.patch.object(steam_script.cthulhu_state, "lastInputEvent", None),
            mock.patch.object(steam_script.AXObject, "get_name", return_value=""),
            mock.patch.object(
                steam_script.AXObject,
                "get_attribute",
                side_effect=lambda obj, name: "quickaccess_tab_unknown" if name == "id" else "",
            ),
            mock.patch.object(steam_script.AXUtilities, "is_page_tab", return_value=True),
            mock.patch.object(steam_script.AXUtilities, "is_list_item", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_menu_item", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_button", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_push_button", return_value=False),
            mock.patch.object(
                steam_script.Chromium.Script,
                "onSelectedChanged",
                new=chromiumOnSelectedChanged,
            ),
        ):
            self.assertEqual(testScript.onSelectedChanged(event), "handled")

        testScript.presentMessage.assert_not_called()
        self.assertEqual(chromiumCalls, [(testScript, event)])

    def test_selected_changed_defers_when_foreground_is_not_steam_game(self):
        testScript = steam_script.Script.__new__(steam_script.Script)
        source = object()
        lastEvent = mock.Mock(event_string="Down", modifiers=0)
        event = mock.Mock(
            type="object:state-changed:selected",
            source=source,
            detail1=1,
            any_data=None,
        )

        testScript.utilities = mock.Mock()
        testScript.utilities.inDocumentContent.return_value = True
        testScript.utilities.displayedText.return_value = ""
        testScript.presentMessage = mock.Mock()

        chromiumCalls = []

        def chromiumOnSelectedChanged(self, selectedEvent):
            chromiumCalls.append((self, selectedEvent))
            return "handled"

        with (
            mock.patch.object(
                steam_script.Script,
                "_activeX11WindowIsSteamSelectionContext",
                return_value=False,
            ),
            mock.patch.object(steam_script.cthulhu_state, "lastNonModifierKeyEvent", lastEvent),
            mock.patch.object(
                steam_script.Chromium.Script,
                "onSelectedChanged",
                new=chromiumOnSelectedChanged,
            ),
        ):
            self.assertEqual(testScript.onSelectedChanged(event), "handled")

        testScript.presentMessage.assert_not_called()
        self.assertEqual(chromiumCalls, [(testScript, event)])

    def test_selection_changed_uses_selected_child_from_quick_access_container(self):
        testScript = steam_script.Script.__new__(steam_script.Script)
        source = object()
        child = object()
        lastEvent = mock.Mock(event_string=" ", modifiers=0)
        event = mock.Mock(
            type="object:selection-changed",
            source=source,
            detail1=0,
            any_data=0,
        )

        testScript.utilities = mock.Mock()
        testScript.utilities.inDocumentContent.return_value = True
        testScript.utilities.displayedText.return_value = ""
        testScript.presentMessage = mock.Mock()
        testScript._lastSteamOverlaySelection = ("", 0.0)

        with (
            mock.patch.object(
                steam_script.Script,
                "_activeX11WindowIsSteamSelectionContext",
                return_value=True,
            ),
            mock.patch.object(steam_script.Script, "_hasSteamQuickAccessMarker", return_value=True),
            mock.patch.object(steam_script.cthulhu_state, "lastNonModifierKeyEvent", lastEvent),
            mock.patch.object(steam_script.cthulhu_state, "lastInputEvent", None),
            mock.patch.object(steam_script.AXSelection, "get_selected_children", return_value=[child]),
            mock.patch.object(steam_script.AXObject, "get_name", side_effect=lambda obj: "Friends" if obj is child else ""),
            mock.patch.object(steam_script.AXUtilities, "is_page_tab", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_list_item", side_effect=lambda obj: obj is child),
            mock.patch.object(steam_script.AXUtilities, "is_menu_item", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_button", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_push_button", return_value=False),
        ):
            self.assertTrue(testScript.onSelectionChanged(event))

        testScript.presentMessage.assert_called_once_with(
            "Friends",
            force=True,
            interrupt=True,
        )

    def test_selected_changed_presents_steam_big_picture_tab_when_steam_is_foreground(self):
        testScript = steam_script.Script.__new__(steam_script.Script)
        source = object()
        document = object()
        lastEvent = mock.Mock(event_string="Right", modifiers=0)
        event = mock.Mock(
            type="object:state-changed:selected",
            source=source,
            detail1=1,
            any_data=0,
        )

        testScript.utilities = mock.Mock()
        testScript.utilities.inDocumentContent.return_value = True
        testScript.utilities.displayedText.return_value = "ACTIVITY"
        testScript.utilities.getTopLevelDocumentForObject.return_value = document
        testScript.utilities.documentFrameURI.return_value = "https://steamloopback.host/index.html"
        testScript.presentMessage = mock.Mock()
        testScript._lastSteamOverlaySelection = ("", 0.0)

        chromiumCalls = []

        def chromiumOnSelectedChanged(self, selectedEvent):
            chromiumCalls.append((self, selectedEvent))
            return False

        with (
            mock.patch.object(
                steam_script.Script,
                "_activeX11WindowIsSteamSelectionContext",
                return_value=True,
            ),
            mock.patch.object(steam_script.Script, "_hasSteamQuickAccessMarker", return_value=False),
            mock.patch.object(steam_script.cthulhu_state, "lastNonModifierKeyEvent", lastEvent),
            mock.patch.object(steam_script.cthulhu_state, "lastInputEvent", None),
            mock.patch.object(steam_script.AXObject, "get_name", return_value="ACTIVITY"),
            mock.patch.object(steam_script.AXUtilities, "is_page_tab", return_value=True),
            mock.patch.object(steam_script.AXUtilities, "is_list_item", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_menu_item", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_button", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_push_button", return_value=False),
            mock.patch.object(
                steam_script.Chromium.Script,
                "onSelectedChanged",
                new=chromiumOnSelectedChanged,
            ),
        ):
            self.assertTrue(testScript.onSelectedChanged(event))

        testScript.presentMessage.assert_called_once_with(
            "ACTIVITY",
            force=True,
            interrupt=True,
        )
        self.assertEqual(chromiumCalls, [])

    def test_selected_changed_defers_steam_tab_outside_steam_big_picture_document(self):
        testScript = steam_script.Script.__new__(steam_script.Script)
        source = object()
        document = object()
        lastEvent = mock.Mock(event_string="Right", modifiers=0)
        event = mock.Mock(
            type="object:state-changed:selected",
            source=source,
            detail1=1,
            any_data=0,
        )

        testScript.utilities = mock.Mock()
        testScript.utilities.inDocumentContent.return_value = True
        testScript.utilities.displayedText.return_value = "ACTIVITY"
        testScript.utilities.getTopLevelDocumentForObject.return_value = document
        testScript.utilities.documentFrameURI.return_value = "https://store.steampowered.com/"
        testScript.presentMessage = mock.Mock()

        chromiumCalls = []

        def chromiumOnSelectedChanged(self, selectedEvent):
            chromiumCalls.append((self, selectedEvent))
            return "handled"

        with (
            mock.patch.object(
                steam_script.Script,
                "_activeX11WindowIsSteamSelectionContext",
                return_value=True,
            ),
            mock.patch.object(steam_script.Script, "_hasSteamQuickAccessMarker", return_value=False),
            mock.patch.object(steam_script.cthulhu_state, "lastNonModifierKeyEvent", lastEvent),
            mock.patch.object(steam_script.cthulhu_state, "lastInputEvent", None),
            mock.patch.object(steam_script.AXObject, "get_name", return_value="ACTIVITY"),
            mock.patch.object(steam_script.AXUtilities, "is_page_tab", return_value=True),
            mock.patch.object(steam_script.AXUtilities, "is_list_item", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_menu_item", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_button", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_push_button", return_value=False),
            mock.patch.object(
                steam_script.Chromium.Script,
                "onSelectedChanged",
                new=chromiumOnSelectedChanged,
            ),
        ):
            self.assertEqual(testScript.onSelectedChanged(event), "handled")

        testScript.presentMessage.assert_not_called()
        self.assertEqual(chromiumCalls, [(testScript, event)])

    def test_x11_steam_game_class_detects_steam_app_identifier(self):
        classGroup = mock.Mock()
        classGroup.get_name.return_value = "steam_app_1281930"
        classGroup.get_res_class.return_value = "steam_app_1281930"
        window = mock.Mock()
        window.get_class_group_name.return_value = ""
        window.get_class_instance_name.return_value = ""
        window.get_class_group.return_value = classGroup

        self.assertTrue(steam_script.Script._x11WindowHasSteamGameClass(window))

    def test_x11_steam_game_class_rejects_plain_chromium_window(self):
        classGroup = mock.Mock()
        classGroup.get_name.return_value = "chromium"
        classGroup.get_res_class.return_value = "Chromium"
        window = mock.Mock()
        window.get_class_group_name.return_value = "Chromium"
        window.get_class_instance_name.return_value = "chromium"
        window.get_class_group.return_value = classGroup

        self.assertFalse(steam_script.Script._x11WindowHasSteamGameClass(window))

    def test_x11_steam_big_picture_window_is_selection_context(self):
        classGroup = mock.Mock()
        classGroup.get_name.return_value = "steam"
        classGroup.get_res_class.return_value = "steam"
        window = mock.Mock()
        window.get_name.return_value = "Steam Big Picture Mode"
        window.get_class_group_name.return_value = "steam"
        window.get_class_instance_name.return_value = "steamwebhelper"
        window.get_class_group.return_value = classGroup

        self.assertTrue(steam_script.Script._x11WindowIsSteamBigPicture(window))

    def test_x11_plain_steam_window_is_not_big_picture_selection_context(self):
        classGroup = mock.Mock()
        classGroup.get_name.return_value = "steam"
        classGroup.get_res_class.return_value = "steam"
        window = mock.Mock()
        window.get_name.return_value = "Steam"
        window.get_class_group_name.return_value = "steam"
        window.get_class_instance_name.return_value = "steamwebhelper"
        window.get_class_group.return_value = classGroup

        self.assertFalse(steam_script.Script._x11WindowIsSteamBigPicture(window))


class SteamReturnActivationTests(unittest.TestCase):
    def test_return_activates_focused_steam_button(self):
        testScript = steam_script.Script.__new__(steam_script.Script)
        button = object()
        keyboardEvent = mock.Mock(event_string="Return", modifiers=0)
        keyboardEvent.is_pressed_key.return_value = True

        testScript.utilities = mock.Mock()
        testScript.utilities.inDocumentContent.return_value = True
        testScript.inFocusMode = mock.Mock(return_value=True)
        testScript.presentMessage = mock.Mock()
        testScript._presentDelayedMessage = mock.Mock()
        testScript._restoreFocusAfterClick = mock.Mock()

        def has_action(obj, action_name):
            return obj is button and action_name == "press"

        with (
            mock.patch.object(steam_script.cthulhu_state, "locusOfFocus", button),
            mock.patch.object(steam_script.AXUtilities, "is_entry", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_text", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_password_text", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_combo_box", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_button", return_value=True),
            mock.patch.object(steam_script.AXUtilities, "is_push_button", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_link", return_value=False),
            mock.patch.object(steam_script.AXObject, "has_action", side_effect=has_action),
            mock.patch.object(steam_script.Script, "_performClickableAction", return_value=True) as performAction,
        ):
            self.assertTrue(testScript.shouldConsumeKeyboardEvent(keyboardEvent, None))

        performAction.assert_called_once_with(button)

    def test_return_activates_last_spoken_friends_panel_button(self):
        testScript = steam_script.Script.__new__(steam_script.Script)
        button = object()
        keyboardEvent = mock.Mock(event_string="Return", modifiers=0)
        keyboardEvent.is_pressed_key.return_value = True

        testScript.utilities = mock.Mock()
        testScript.utilities.inDocumentContent.return_value = True
        testScript._steamActiveQuickAccessTab = "Friends"
        testScript._steamFriendsPanelActivationTarget = (
            button,
            "Username Playing Terraria",
            100.0,
        )
        testScript._steamFriendsPanelActivationTargetMaxAge = 10.0

        def has_action(obj, action_name):
            return obj is button and action_name == "press"

        with (
            mock.patch.object(steam_script.time, "monotonic", return_value=105.0),
            mock.patch.object(
                steam_script.Script,
                "_activeX11WindowIsSteamSelectionContext",
                return_value=True,
            ),
            mock.patch.object(steam_script.Script, "_hasSteamQuickAccessMarker", return_value=True),
            mock.patch.object(testScript, "_getClickableActivationTarget", return_value=None),
            mock.patch.object(steam_script.AXObject, "is_dead", return_value=False),
            mock.patch.object(steam_script.AXObject, "find_ancestor_inclusive", return_value=None),
            mock.patch.object(steam_script.AXUtilities, "is_page_tab", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_page_tab_list", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_list_item", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_button", return_value=True),
            mock.patch.object(steam_script.AXUtilities, "is_push_button", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_table_row", return_value=False),
            mock.patch.object(steam_script.AXObject, "has_action", side_effect=has_action),
            mock.patch.object(steam_script.Script, "_performClickableAction", return_value=True) as performAction,
        ):
            self.assertTrue(testScript.shouldConsumeKeyboardEvent(keyboardEvent, None))

        performAction.assert_called_once_with(button)

    def test_return_defers_stale_friends_panel_activation_target(self):
        testScript = steam_script.Script.__new__(steam_script.Script)
        button = object()
        keyboardEvent = mock.Mock(event_string="Return", modifiers=0)
        keyboardEvent.is_pressed_key.return_value = True

        testScript.utilities = mock.Mock()
        testScript._steamActiveQuickAccessTab = "Friends"
        testScript._steamFriendsPanelActivationTarget = (
            button,
            "Username Playing Terraria",
            100.0,
        )
        testScript._steamFriendsPanelActivationTargetMaxAge = 10.0

        with (
            mock.patch.object(steam_script.time, "monotonic", return_value=111.0),
            mock.patch.object(steam_script.debug, "printMessage"),
            mock.patch.object(
                steam_script.Script,
                "_activeX11WindowIsSteamSelectionContext",
                return_value=True,
            ),
            mock.patch.object(testScript, "_getClickableActivationTarget", return_value=None),
        ):
            self.assertFalse(testScript.shouldConsumeKeyboardEvent(keyboardEvent, None))

        self.assertEqual(testScript._steamFriendsPanelActivationTarget, (None, "", 0.0))

    def test_return_rejects_friends_target_after_nonsteam_x11_handoff(self):
        testScript = steam_script.Script.__new__(steam_script.Script)
        button = object()
        keyboardEvent = mock.Mock(event_string="Return", modifiers=0)
        keyboardEvent.is_pressed_key.return_value = True

        testScript.utilities = mock.Mock()
        testScript._steamActiveQuickAccessTab = "Friends"
        testScript._steamFriendsPanelActivationTarget = (
            button,
            "Username Playing Terraria",
            100.0,
        )
        testScript._steamFriendsPanelActivationTargetMaxAge = 10.0

        with (
            mock.patch.object(steam_script.time, "monotonic", return_value=105.0),
            mock.patch.object(
                steam_script.Script,
                "_activeX11WindowIsSteamSelectionContext",
                return_value=False,
            ),
            mock.patch.object(testScript, "_getClickableActivationTarget", return_value=None),
            mock.patch.object(
                steam_script.Script,
                "_performClickableAction",
            ) as performAction,
        ):
            self.assertFalse(testScript.shouldConsumeKeyboardEvent(keyboardEvent, None))

        performAction.assert_not_called()


class SteamVirtualizedListMutationTests(unittest.TestCase):
    def test_name_changed_presents_friends_panel_item_after_friends_tab_activation(self):
        testScript = steam_script.Script.__new__(steam_script.Script)
        row = object()
        lastEvent = mock.Mock(event_string="Down", modifiers=0)
        event = mock.Mock(
            type="object:property-change:accessible-name",
            source=row,
            any_data="Username Playing Terraria",
            detail1=0,
        )

        testScript.utilities = mock.Mock()
        testScript.utilities.displayedText.side_effect = (
            lambda obj: "Username Playing Terraria" if obj is row else ""
        )
        testScript.presentMessage = mock.Mock()
        testScript._lastSteamOverlaySelection = ("", 0.0)
        testScript._steamActiveQuickAccessTab = "Friends"

        chromiumCalls = []

        def chromiumOnNameChanged(self, nameEvent):
            chromiumCalls.append((self, nameEvent))
            return False

        with (
            mock.patch.object(
                steam_script.Script,
                "_activeX11WindowIsSteamSelectionContext",
                return_value=True,
            ),
            mock.patch.object(steam_script.Script, "_hasSteamQuickAccessMarker", return_value=True),
            mock.patch.object(steam_script.cthulhu_state, "lastNonModifierKeyEvent", lastEvent),
            mock.patch.object(steam_script.cthulhu_state, "lastInputEvent", None),
            mock.patch.object(steam_script.AXUtilities, "is_page_tab", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_page_tab_list", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_list_item", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_button", return_value=True),
            mock.patch.object(steam_script.AXUtilities, "is_push_button", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_table_row", return_value=False),
            mock.patch.object(steam_script.AXObject, "find_ancestor_inclusive", return_value=None),
            mock.patch.object(
                steam_script.Chromium.Script,
                "onNameChanged",
                new=chromiumOnNameChanged,
            ),
        ):
            self.assertTrue(testScript.onNameChanged(event))

        testScript.presentMessage.assert_called_once_with(
            "Username Playing Terraria",
            force=True,
            interrupt=True,
        )
        self.assertEqual(
            testScript._steamFriendsPanelActivationTarget[:2],
            (row, "Username Playing Terraria"),
        )
        self.assertEqual(chromiumCalls, [])

    def test_children_added_defers_friends_panel_load_artifact(self):
        testScript = steam_script.Script.__new__(steam_script.Script)
        source = object()
        row = object()
        lastEvent = mock.Mock(event_string="Down", modifiers=0)
        event = mock.Mock(
            type="object:children-changed:add",
            source=source,
            any_data=row,
            detail1=0,
        )

        testScript.utilities = mock.Mock()
        testScript.utilities.isSteamVirtualizedList.return_value = False
        testScript.presentMessage = mock.Mock()
        testScript._steamActiveQuickAccessTab = "Friends"

        chromiumCalls = []

        def chromiumOnChildrenAdded(self, addedEvent):
            chromiumCalls.append((self, addedEvent))
            return False

        with (
            mock.patch.object(steam_script.Script, "_isSteamNotification", return_value=False),
            mock.patch.object(
                steam_script.Script,
                "_activeX11WindowIsSteamSelectionContext",
                return_value=True,
            ),
            mock.patch.object(steam_script.cthulhu_state, "lastNonModifierKeyEvent", lastEvent),
            mock.patch.object(steam_script.cthulhu_state, "lastInputEvent", None),
            mock.patch.object(
                steam_script.Chromium.Script,
                "onChildrenAdded",
                new=chromiumOnChildrenAdded,
            ),
        ):
            testScript.onChildrenAdded(event)

        testScript.presentMessage.assert_not_called()
        self.assertEqual(chromiumCalls, [(testScript, event)])

    def test_name_changed_ignores_add_friend_panel_button(self):
        testScript = steam_script.Script.__new__(steam_script.Script)
        button = object()
        lastEvent = mock.Mock(event_string="Down", modifiers=0)
        event = mock.Mock(
            type="object:property-change:accessible-name",
            source=button,
            any_data="Add Friend",
            detail1=0,
        )

        testScript.utilities = mock.Mock()
        testScript.utilities.displayedText.return_value = "Add Friend"
        testScript.presentMessage = mock.Mock()
        testScript._steamActiveQuickAccessTab = "Friends"

        chromiumCalls = []

        def chromiumOnNameChanged(self, nameEvent):
            chromiumCalls.append((self, nameEvent))
            return "handled"

        with (
            mock.patch.object(
                steam_script.Script,
                "_activeX11WindowIsSteamSelectionContext",
                return_value=True,
            ),
            mock.patch.object(steam_script.Script, "_hasSteamQuickAccessMarker", return_value=True),
            mock.patch.object(steam_script.cthulhu_state, "lastNonModifierKeyEvent", lastEvent),
            mock.patch.object(steam_script.cthulhu_state, "lastInputEvent", None),
            mock.patch.object(steam_script.AXUtilities, "is_page_tab", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_page_tab_list", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_list_item", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_button", return_value=True),
            mock.patch.object(steam_script.AXUtilities, "is_push_button", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_table_row", return_value=False),
            mock.patch.object(steam_script.AXObject, "find_ancestor_inclusive", return_value=None),
            mock.patch.object(
                steam_script.Chromium.Script,
                "onNameChanged",
                new=chromiumOnNameChanged,
            ),
        ):
            self.assertEqual(testScript.onNameChanged(event), "handled")

        testScript.presentMessage.assert_not_called()
        self.assertEqual(chromiumCalls, [(testScript, event)])

    def test_name_changed_ignores_friends_panel_chat_history_button(self):
        testScript = steam_script.Script.__new__(steam_script.Script)
        button = object()
        lastEvent = mock.Mock(event_string="Down", modifiers=0)
        event = mock.Mock(
            type="object:property-change:accessible-name",
            source=button,
            any_data="LOADING OLDER MESSAGES... Username is typing a message...",
            detail1=0,
        )

        testScript.utilities = mock.Mock()
        testScript.utilities.displayedText.return_value = (
            "LOADING OLDER MESSAGES... Username is typing a message..."
        )
        testScript.presentMessage = mock.Mock()
        testScript._steamActiveQuickAccessTab = "Friends"

        chromiumCalls = []

        def chromiumOnNameChanged(self, nameEvent):
            chromiumCalls.append((self, nameEvent))
            return "handled"

        with (
            mock.patch.object(
                steam_script.Script,
                "_activeX11WindowIsSteamSelectionContext",
                return_value=True,
            ),
            mock.patch.object(steam_script.Script, "_hasSteamQuickAccessMarker", return_value=True),
            mock.patch.object(steam_script.cthulhu_state, "lastNonModifierKeyEvent", lastEvent),
            mock.patch.object(steam_script.cthulhu_state, "lastInputEvent", None),
            mock.patch.object(steam_script.AXUtilities, "is_page_tab", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_page_tab_list", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_list_item", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_button", return_value=True),
            mock.patch.object(steam_script.AXUtilities, "is_push_button", return_value=False),
            mock.patch.object(steam_script.AXUtilities, "is_table_row", return_value=False),
            mock.patch.object(steam_script.AXObject, "find_ancestor_inclusive", return_value=None),
            mock.patch.object(
                steam_script.Chromium.Script,
                "onNameChanged",
                new=chromiumOnNameChanged,
            ),
        ):
            self.assertEqual(testScript.onNameChanged(event), "handled")

        testScript.presentMessage.assert_not_called()
        self.assertEqual(chromiumCalls, [(testScript, event)])

    def test_caret_moved_ignores_transient_loading_spinner(self):
        testScript = steam_script.Script.__new__(steam_script.Script)
        source = object()
        spinner = object()
        event = mock.Mock(type="object:text-caret-moved", source=source)

        testScript.utilities = mock.Mock()
        testScript.utilities.inDocumentContent.return_value = True

        with (
            mock.patch.object(steam_script.AXObject, "get_name", side_effect=["", "Steam Spinner"]),
            mock.patch.object(steam_script.AXObject, "iter_children", return_value=iter([spinner])),
            mock.patch.object(steam_script.AXUtilities, "is_image_or_canvas", return_value=True),
            mock.patch.object(steam_script.debug, "printMessage"),
            mock.patch.object(steam_script.Chromium.Script, "onCaretMoved") as chromiumCaretMoved,
        ):
            self.assertTrue(testScript.onCaretMoved(event))

        chromiumCaretMoved.assert_not_called()

    def test_caret_moved_defers_to_chromium_without_loading_spinner(self):
        testScript = steam_script.Script.__new__(steam_script.Script)
        source = object()
        child = object()
        event = mock.Mock(type="object:text-caret-moved", source=source)

        testScript.utilities = mock.Mock()
        testScript.utilities.inDocumentContent.return_value = True

        with (
            mock.patch.object(steam_script.AXObject, "get_name", side_effect=["", "Not A Spinner"]),
            mock.patch.object(steam_script.AXObject, "iter_children", return_value=iter([child])),
            mock.patch.object(steam_script.AXUtilities, "is_image_or_canvas", return_value=True),
            mock.patch.object(steam_script.Chromium.Script, "onCaretMoved", return_value="handled") as chromiumCaretMoved,
        ):
            self.assertEqual(testScript.onCaretMoved(event), "handled")

        chromiumCaretMoved.assert_called_once_with(event)

    def test_children_added_skips_generic_web_cache_dump_for_virtualized_list_churn(self):
        testScript = steam_script.Script.__new__(steam_script.Script)
        source = object()
        focus = object()
        event = mock.Mock(
            type="object:children-changed:add",
            source=source,
            any_data=object(),
            detail1=0,
        )
        chromiumCalls = []

        testScript.utilities = mock.Mock()
        testScript.utilities.isSteamVirtualizedList.return_value = True
        testScript.utilities.clearSteamVirtualizedListCaches = mock.Mock()

        def chromiumOnChildrenAdded(self, addedEvent):
            chromiumCalls.append((self, addedEvent))
            return False

        with (
            mock.patch.object(steam_script.cthulhu_state, "locusOfFocus", focus),
            mock.patch.object(steam_script.AXObject, "is_dead", return_value=False),
            mock.patch.object(steam_script.AXObject, "find_ancestor", return_value=source),
            mock.patch.object(steam_script.AXObject, "clear_cache_now") as clearCache,
            mock.patch.object(steam_script.Script, "_isSteamNotification", return_value=False),
            mock.patch.object(
                steam_script.Chromium.Script,
                "onChildrenAdded",
                new=chromiumOnChildrenAdded,
            ),
        ):
            self.assertTrue(testScript.onChildrenAdded(event))

        clearCache.assert_called_once_with("children-changed event.")
        testScript.utilities.clearSteamVirtualizedListCaches.assert_called_once_with()
        self.assertEqual(chromiumCalls, [])

    def test_children_removed_skips_generic_web_cache_dump_for_virtualized_list_churn(self):
        testScript = steam_script.Script.__new__(steam_script.Script)
        source = object()
        focus = object()
        event = mock.Mock(
            type="object:children-changed:remove",
            source=source,
            any_data=object(),
            detail1=0,
        )
        chromiumCalls = []

        testScript.utilities = mock.Mock()
        testScript.utilities.isSteamVirtualizedList.return_value = True
        testScript.utilities.clearSteamVirtualizedListCaches = mock.Mock()

        def chromiumOnChildrenRemoved(self, removedEvent):
            chromiumCalls.append((self, removedEvent))
            return False

        with (
            mock.patch.object(steam_script.cthulhu_state, "locusOfFocus", focus),
            mock.patch.object(steam_script.AXObject, "is_dead", return_value=False),
            mock.patch.object(steam_script.AXObject, "find_ancestor", return_value=source),
            mock.patch.object(steam_script.AXObject, "clear_cache_now") as clearCache,
            mock.patch.object(
                steam_script.Chromium.Script,
                "onChildrenRemoved",
                new=chromiumOnChildrenRemoved,
            ),
        ):
            self.assertTrue(testScript.onChildrenRemoved(event))

        clearCache.assert_called_once_with("children-changed event.")
        testScript.utilities.clearSteamVirtualizedListCaches.assert_called_once_with()
        self.assertEqual(chromiumCalls, [])

    def test_children_removed_defers_to_generic_handler_when_focus_is_dead(self):
        testScript = steam_script.Script.__new__(steam_script.Script)
        source = object()
        focus = object()
        event = mock.Mock(
            type="object:children-changed:remove",
            source=source,
            any_data=object(),
            detail1=0,
        )
        chromiumCalls = []

        testScript.utilities = mock.Mock()
        testScript.utilities.isSteamVirtualizedList.return_value = True

        def chromiumOnChildrenRemoved(self, removedEvent):
            chromiumCalls.append((self, removedEvent))
            return False

        with (
            mock.patch.object(steam_script.cthulhu_state, "locusOfFocus", focus),
            mock.patch.object(steam_script.AXObject, "is_dead", return_value=True),
            mock.patch.object(
                steam_script.Chromium.Script,
                "onChildrenRemoved",
                new=chromiumOnChildrenRemoved,
            ),
        ):
            self.assertFalse(testScript.onChildrenRemoved(event))

        self.assertEqual(chromiumCalls, [(testScript, event)])
        testScript.utilities.clearSteamVirtualizedListCaches.assert_not_called()


class SteamLabelRecoveryTests(unittest.TestCase):
    def test_displayed_label_recovers_friends_list_tab_text_from_parent_context(self):
        testScript = mock.Mock(generatorCache={})
        utilities = steam_script_utilities.Utilities(testScript)
        button = object()
        parent = object()
        textSibling = object()

        utilities.inDocumentContent = mock.Mock(return_value=True)

        def get_attribute(obj, name):
            if obj is button and name == "class":
                return "FriendsListTab Active Panel Focusable gpfocus"
            return None

        def get_name(obj):
            if obj is textSibling:
                return "Friends"
            return ""

        def iter_children(obj, pred=None):
            children = [textSibling, button]
            if obj is not parent:
                children = []
            if pred is not None:
                children = [child for child in children if pred(child)]
            return iter(children)

        with (
            mock.patch.object(steam_script_utilities.ChromiumUtilities, "displayedLabel", return_value=""),
            mock.patch.object(steam_script_utilities.AXObject, "get_parent", side_effect=lambda obj: parent if obj is button else None),
            mock.patch.object(steam_script_utilities.AXObject, "get_attribute", side_effect=get_attribute),
            mock.patch.object(steam_script_utilities.AXObject, "get_name", side_effect=get_name),
            mock.patch.object(steam_script_utilities.AXObject, "supports_text", return_value=False),
            mock.patch.object(steam_script_utilities.AXObject, "iter_children", side_effect=iter_children),
            mock.patch.object(steam_script_utilities.AXUtilities, "is_button", side_effect=lambda obj: obj is button),
            mock.patch.object(steam_script_utilities.AXUtilities, "is_push_button", return_value=False),
        ):
            self.assertEqual(utilities.displayedLabel(button), "Friends")

    def test_displayed_label_maps_add_friend_button_class_to_fallback_name(self):
        testScript = mock.Mock(generatorCache={})
        utilities = steam_script_utilities.Utilities(testScript)
        button = object()

        utilities.inDocumentContent = mock.Mock(return_value=True)

        def get_attribute(obj, name):
            if obj is button and name == "class":
                return "friendListButton AddFriendButton Panel Focusable"
            return None

        with (
            mock.patch.object(steam_script_utilities.ChromiumUtilities, "displayedLabel", return_value=""),
            mock.patch.object(steam_script_utilities.AXObject, "get_attribute", side_effect=get_attribute),
            mock.patch.object(steam_script_utilities.AXObject, "get_name", return_value=""),
            mock.patch.object(steam_script_utilities.AXUtilities, "is_button", side_effect=lambda obj: obj is button),
            mock.patch.object(steam_script_utilities.AXUtilities, "is_push_button", return_value=False),
        ):
            self.assertEqual(utilities.displayedLabel(button), "Add Friend")


class SteamRedundantImageTests(unittest.TestCase):
    def test_is_useless_image_treats_unlabeled_click_ancestor_image_with_nearby_text_as_useless(self):
        testScript = mock.Mock(generatorCache={})
        utilities = steam_script_utilities.Utilities(testScript)
        image = object()
        parent = object()
        entry = object()

        utilities.inDocumentContent = mock.Mock(return_value=True)

        def get_parent(obj):
            if obj in (image, entry):
                return parent
            return None

        def get_name(obj):
            if obj is entry:
                return "Search for games or profiles..."
            return ""

        def get_child_count(obj):
            if obj is parent:
                return 2
            return 0

        def has_action(obj, actionName):
            return obj is image and actionName == "click-ancestor"

        def iter_children(obj, pred=None):
            children = [image, entry] if obj is parent else []
            if pred is not None:
                children = [child for child in children if pred(child)]
            return iter(children)

        with (
            mock.patch.object(steam_script_utilities.ChromiumUtilities, "isUselessImage", return_value=False),
            mock.patch.object(steam_script_utilities.AXObject, "get_parent", side_effect=get_parent),
            mock.patch.object(steam_script_utilities.AXObject, "get_name", side_effect=get_name),
            mock.patch.object(steam_script_utilities.AXObject, "get_description", return_value=""),
            mock.patch.object(steam_script_utilities.AXObject, "get_child_count", side_effect=get_child_count),
            mock.patch.object(steam_script_utilities.AXObject, "has_action", side_effect=has_action),
            mock.patch.object(steam_script_utilities.AXObject, "iter_children", side_effect=iter_children),
            mock.patch.object(steam_script_utilities.AXObject, "supports_text", return_value=False),
            mock.patch.object(
                steam_script_utilities.AXObject,
                "get_role_description",
                side_effect=lambda obj: "Unlabeled image" if obj is image else "",
            ),
            mock.patch.object(
                steam_script_utilities.AXUtilities,
                "is_image_or_canvas",
                side_effect=lambda obj: obj is image,
            ),
            mock.patch.object(steam_script_utilities.AXUtilities, "is_focusable", return_value=False),
            mock.patch.object(steam_script_utilities.AXUtilities, "is_button", return_value=False),
            mock.patch.object(steam_script_utilities.AXUtilities, "is_push_button", return_value=False),
        ):
            self.assertTrue(utilities.isUselessImage(image))

    def test_is_useless_image_defers_to_generic_logic_without_nearby_text(self):
        testScript = mock.Mock(generatorCache={})
        utilities = steam_script_utilities.Utilities(testScript)
        image = object()

        utilities.inDocumentContent = mock.Mock(return_value=True)

        with (
            mock.patch.object(steam_script_utilities.ChromiumUtilities, "isUselessImage", return_value=False),
            mock.patch.object(steam_script_utilities.AXObject, "get_parent", return_value=None),
            mock.patch.object(steam_script_utilities.AXObject, "get_name", return_value=""),
            mock.patch.object(steam_script_utilities.AXObject, "get_description", return_value=""),
            mock.patch.object(steam_script_utilities.AXObject, "get_child_count", return_value=0),
            mock.patch.object(steam_script_utilities.AXObject, "has_action", return_value=True),
            mock.patch.object(steam_script_utilities.AXObject, "supports_text", return_value=False),
            mock.patch.object(steam_script_utilities.AXObject, "get_role_description", return_value=""),
            mock.patch.object(
                steam_script_utilities.AXUtilities,
                "is_image_or_canvas",
                side_effect=lambda obj: obj is image,
            ),
            mock.patch.object(steam_script_utilities.AXUtilities, "is_focusable", return_value=False),
        ):
            self.assertFalse(utilities.isUselessImage(image))


if __name__ == "__main__":
    unittest.main()
