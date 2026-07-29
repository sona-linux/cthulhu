import os
import sys
import unittest
from pathlib import Path
from unittest import mock

import gi

os.environ.setdefault("GSETTINGS_BACKEND", "memory")

gi.require_version("Gdk", "3.0")
gi.require_version("Gtk", "3.0")
gi.require_version("Atspi", "2.0")

from gi.repository import Atspi

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "src"))

soundGeneratorModule = sys.modules.get("cthulhu.sound_generator")
if soundGeneratorModule is not None and not hasattr(soundGeneratorModule, "SoundGenerator"):
    class _StubSoundGenerator:
        pass

    soundGeneratorModule.SoundGenerator = _StubSoundGenerator

from cthulhu import messages
from cthulhu.ax_utilities_event import AXUtilitiesEvent, TextEventReason
from cthulhu.scripts.web import script as web_script
from cthulhu.scripts.web import script_utilities as web_script_utilities
from cthulhu.scripts.toolkits.Gecko import script_utilities as gecko_script_utilities


class WebKeyGrabRegressionTests(unittest.TestCase):
    def _make_partial_script(self):
        testScript = web_script.Script.__new__(web_script.Script)
        testScript._lastCommandWasCaretNav = True
        testScript._lastCommandWasStructNav = True
        testScript._lastCommandWasMouseButton = True
        testScript._lastMouseButtonContext = ("old", 7)
        testScript._madeFindAnnouncement = True
        testScript._inFocusMode = True
        testScript._focusModeIsSticky = False
        testScript._browseModeIsSticky = False
        testScript._navSuspended = False
        testScript.removeKeyGrabs = mock.Mock()
        testScript.refreshKeyGrabs = mock.Mock()
        testScript._setNavigationSuspended = mock.Mock()
        testScript.presentMessage = mock.Mock()
        testScript.utilities = mock.Mock()
        testScript.utilities.isZombie.return_value = False
        testScript.utilities.isDocument.return_value = False
        testScript.utilities.getTopLevelDocumentForObject.return_value = None
        testScript.utilities.inFindContainer.return_value = False
        testScript.utilities.getCaretContext.return_value = (None, -1)
        testScript.utilities.queryNonEmptyText.return_value = None
        testScript.utilities.isContentEditableWithEmbeddedObjects.return_value = False
        testScript.utilities.isAnchor.return_value = False
        testScript.utilities.lastInputEventWasPageNav.return_value = False
        testScript.utilities.isFocusedWithMathChild.return_value = False
        testScript.utilities.caretMovedToSamePageFragment.return_value = False
        testScript.utilities.lastInputEventWasLineNav.return_value = False
        testScript.utilities.shouldInterruptForLocusOfFocusChange.return_value = False
        testScript.flatReviewPresenter = mock.Mock()
        testScript.flatReviewPresenter.is_active.return_value = False
        testScript.updateBraille = mock.Mock()
        testScript.speechGenerator = mock.Mock()
        testScript.speechGenerator.generateSpeech.return_value = []
        testScript._saveFocusedObjectInfo = mock.Mock()
        return testScript

    def test_window_deactivate_does_not_drop_key_grabs(self):
        testScript = self._make_partial_script()

        result = web_script.Script.onWindowDeactivated(testScript, mock.Mock())

        self.assertFalse(result)
        self.assertFalse(testScript._lastCommandWasCaretNav)
        self.assertFalse(testScript._lastCommandWasStructNav)
        self.assertFalse(testScript._lastCommandWasMouseButton)
        self.assertEqual(testScript._lastMouseButtonContext, (None, -1))
        testScript.removeKeyGrabs.assert_not_called()

    def test_non_document_focus_change_without_prior_document_does_not_refresh_grabs(self):
        testScript = self._make_partial_script()
        oldFocus = object()
        newFocus = object()

        with mock.patch("cthulhu.scripts.web.script.AXObject.is_dead", return_value=False):
            result = web_script.Script.locus_of_focus_changed(testScript, None, oldFocus, newFocus)

        self.assertFalse(result)
        self.assertFalse(testScript._madeFindAnnouncement)
        self.assertFalse(testScript._inFocusMode)
        testScript._setNavigationSuspended.assert_called_once_with(
            True,
            "focus left document content",
        )
        testScript.refreshKeyGrabs.assert_not_called()

    def test_non_document_focus_change_refreshes_grabs_after_leaving_document(self):
        testScript = self._make_partial_script()
        oldFocus = object()
        newFocus = object()
        oldDocument = object()

        testScript.utilities.getTopLevelDocumentForObject.side_effect = (
            lambda obj: oldDocument if obj is oldFocus else None
        )

        with mock.patch("cthulhu.scripts.web.script.AXObject.is_dead", return_value=False):
            result = web_script.Script.locus_of_focus_changed(testScript, None, oldFocus, newFocus)

        self.assertFalse(result)
        testScript.refreshKeyGrabs.assert_called_once_with()

    def test_non_document_focus_change_refreshes_grabs_when_old_focus_missing(self):
        testScript = self._make_partial_script()
        newFocus = object()

        with mock.patch("cthulhu.scripts.web.script.AXObject.is_dead", return_value=False):
            result = web_script.Script.locus_of_focus_changed(testScript, None, None, newFocus)

        self.assertFalse(result)
        testScript.refreshKeyGrabs.assert_called_once_with()

    def test_non_document_focus_preserves_sticky_focus_mode(self):
        testScript = self._make_partial_script()
        testScript._focusModeIsSticky = True
        oldFocus = object()
        newFocus = object()

        with mock.patch("cthulhu.scripts.web.script.AXObject.is_dead", return_value=False):
            result = web_script.Script.locus_of_focus_changed(testScript, None, oldFocus, newFocus)

        self.assertFalse(result)
        self.assertTrue(testScript._inFocusMode)

    def test_document_focus_restores_sticky_focus_after_suspension(self):
        testScript = self._make_partial_script()
        testScript._inFocusMode = False
        testScript._focusModeIsSticky = True
        testScript._navSuspended = True
        oldFocus = object()
        newFocus = object()
        document = object()
        testScript.utilities.getTopLevelDocumentForObject.side_effect = (
            lambda obj: document if obj is newFocus else None
        )

        with (
            mock.patch("cthulhu.scripts.web.script.AXObject.is_dead", return_value=False),
            mock.patch("cthulhu.scripts.web.script.AXUtilities.is_unknown_or_redundant", return_value=False),
            mock.patch("cthulhu.scripts.web.script.AXUtilities.is_heading", return_value=False),
            mock.patch("cthulhu.scripts.web.script.speech.speak"),
            mock.patch("cthulhu.scripts.web.script.cthulhu.emitRegionChanged"),
        ):
            result = web_script.Script.locus_of_focus_changed(testScript, None, oldFocus, newFocus)

        self.assertTrue(result)
        self.assertTrue(testScript._inFocusMode)
        testScript.presentMessage.assert_called_with(messages.MODE_FOCUS_IS_STICKY)
        testScript.refreshKeyGrabs.assert_called_once_with()


class WebActiveWindowRegressionTests(unittest.TestCase):
    def test_sanity_check_recovers_missing_script_app_from_active_window(self):
        testScript = mock.Mock(app=None)
        utilities = web_script_utilities.Utilities.__new__(web_script_utilities.Utilities)
        utilities._script = testScript
        activeWindow = object()
        app = object()

        with (
            mock.patch.object(web_script_utilities.cthulhu_state, "activeWindow", activeWindow),
            mock.patch.object(web_script_utilities.cthulhu_state, "locusOfFocus", None),
            mock.patch.object(
                web_script_utilities.AXObject,
                "get_application",
                side_effect=lambda obj: app if obj is activeWindow else None,
            ),
            mock.patch.object(
                web_script_utilities.AXObject,
                "get_parent",
                side_effect=lambda obj: app if obj is activeWindow else None,
            ),
            mock.patch.object(web_script_utilities.cthulhu, "setActiveWindow") as setActiveWindow,
        ):
            result = web_script_utilities.Utilities.sanityCheckActiveWindow(utilities)

        self.assertTrue(result)
        self.assertIs(testScript.app, app)
        setActiveWindow.assert_not_called()

    def test_sanity_check_preserves_current_window_when_recovery_is_inconclusive(self):
        oldApp = object()
        testScript = mock.Mock(app=oldApp)
        utilities = web_script_utilities.Utilities.__new__(web_script_utilities.Utilities)
        utilities._script = testScript
        activeWindow = object()

        with (
            mock.patch.object(web_script_utilities.cthulhu_state, "activeWindow", activeWindow),
            mock.patch.object(
                web_script_utilities.AXObject,
                "get_parent",
                return_value=object(),
            ),
            mock.patch.object(utilities, "activeWindow", return_value=None),
            mock.patch.object(web_script_utilities.cthulhu, "setActiveWindow") as setActiveWindow,
        ):
            result = web_script_utilities.Utilities.sanityCheckActiveWindow(utilities)

        self.assertTrue(result)
        self.assertIs(testScript.app, oldApp)
        setActiveWindow.assert_not_called()


class WebPresentationModeSpeechRegressionTests(unittest.TestCase):
    def _make_script(self, inFocusMode):
        testScript = web_script.Script.__new__(web_script.Script)
        testScript._inFocusMode = inFocusMode
        testScript._focusModeIsSticky = True
        testScript._browseModeIsSticky = True
        testScript._loadingDocumentContent = False
        testScript._lastCommandWasCaretNav = False
        testScript._lastCommandWasStructNav = False
        testScript.utilities = mock.Mock()
        testScript.utilities.getCaretContext.return_value = ("button", 0)
        testScript.utilities.grabFocusWhenSettingCaret.return_value = True
        testScript.presentMessage = mock.Mock()
        testScript.refreshKeyGrabs = mock.Mock()
        testScript._shouldSuppressBrowseModeSound = mock.Mock(return_value=False)
        return testScript

    def test_automatic_browse_mode_announcement_does_not_interrupt_focus_presentation(self):
        testScript = self._make_script(inFocusMode=True)
        soundManager = mock.Mock()

        with (
            mock.patch.object(web_script.AXObject, "get_parent", return_value=None),
            mock.patch.object(web_script.AXUtilities, "is_list_box", return_value=False),
            mock.patch.object(web_script.AXUtilities, "is_menu", return_value=False),
            mock.patch.object(web_script.sound_theme_manager, "getManager", return_value=soundManager),
        ):
            web_script.Script.togglePresentationMode(testScript, None, "document")

        testScript.presentMessage.assert_called_once_with(messages.MODE_BROWSE)
        soundManager.playBrowseModeSound.assert_called_once_with()
        self.assertFalse(testScript._inFocusMode)
        self.assertFalse(testScript._focusModeIsSticky)
        self.assertFalse(testScript._browseModeIsSticky)
        testScript.refreshKeyGrabs.assert_called_once_with()

    def test_automatic_focus_mode_announcement_does_not_interrupt_focus_presentation(self):
        testScript = self._make_script(inFocusMode=False)
        soundManager = mock.Mock()

        with mock.patch.object(
            web_script.sound_theme_manager,
            "getManager",
            return_value=soundManager,
        ):
            web_script.Script.togglePresentationMode(testScript, None, "document")

        testScript.presentMessage.assert_called_once_with(messages.MODE_FOCUS)
        soundManager.playFocusModeSound.assert_called_once_with()
        self.assertTrue(testScript._inFocusMode)
        self.assertFalse(testScript._focusModeIsSticky)
        self.assertFalse(testScript._browseModeIsSticky)
        testScript.refreshKeyGrabs.assert_called_once_with()

    def test_manual_focus_mode_announcement_does_not_interrupt_after_keyboard_dispatch(self):
        testScript = self._make_script(inFocusMode=False)

        with mock.patch.object(web_script.sound_theme_manager, "getManager", return_value=mock.Mock()):
            web_script.Script.togglePresentationMode(testScript, object(), "document")

        testScript.presentMessage.assert_called_once_with(messages.MODE_FOCUS, interrupt=False)

    def test_manual_browse_mode_announcement_does_not_interrupt_after_keyboard_dispatch(self):
        testScript = self._make_script(inFocusMode=True)

        with (
            mock.patch.object(web_script.AXObject, "get_parent", return_value=None),
            mock.patch.object(web_script.AXUtilities, "is_list_box", return_value=False),
            mock.patch.object(web_script.AXUtilities, "is_menu", return_value=False),
            mock.patch.object(web_script.sound_theme_manager, "getManager", return_value=mock.Mock()),
        ):
            web_script.Script.togglePresentationMode(testScript, object(), "document")

        testScript.presentMessage.assert_called_once_with(messages.MODE_BROWSE, interrupt=False)

    def test_non_keyboard_mode_announcement_keeps_interrupt_request(self):
        testScript = self._make_script(inFocusMode=False)

        result = web_script.Script.should_interrupt_for_mode_announcement(testScript, True)

        self.assertTrue(result)


class WebObjectPresentationInterruptionRegressionTests(unittest.TestCase):
    @staticmethod
    def _make_script():
        testScript = web_script.Script.__new__(web_script.Script)
        testScript._lastCommandWasCaretNav = False
        testScript._loadingDocumentContent = False
        testScript.utilities = mock.Mock()
        testScript.utilities.inDocumentContent.return_value = True
        testScript.utilities.getTable.return_value = None
        testScript.utilities.get_objectContentsAtOffset.return_value = ["target"]
        testScript.displayContents = mock.Mock()
        testScript.speakContents = mock.Mock()
        return testScript

    def test_keyboard_owned_object_presentation_does_not_interrupt_again(self):
        testScript = self._make_script()
        target = object()

        with (
            mock.patch.object(web_script.AXUtilities, "is_document", return_value=False),
            mock.patch.object(web_script.AXUtilities, "is_status_bar", return_value=False),
            mock.patch.object(web_script.AXUtilities, "is_entry", return_value=False),
        ):
            web_script.Script.presentObject(
                testScript,
                target,
                interrupt=True,
                interrupt_already_handled=True,
            )

        testScript.speakContents.assert_called_once_with(["target"], interrupt=False)

    def test_non_keyboard_object_presentation_still_interrupts(self):
        testScript = self._make_script()
        target = object()

        with (
            mock.patch.object(web_script.AXUtilities, "is_document", return_value=False),
            mock.patch.object(web_script.AXUtilities, "is_status_bar", return_value=False),
            mock.patch.object(web_script.AXUtilities, "is_entry", return_value=False),
        ):
            web_script.Script.presentObject(testScript, target, interrupt=True)

        testScript.speakContents.assert_called_once_with(["target"], interrupt=True)

    def test_web_alert_keeps_non_keyboard_interrupt_request(self):
        testScript = self._make_script()
        testScript._lastCommandWasStructNav = False
        testScript._lastMouseButtonContext = (None, -1)
        testScript.lastMouseRoutingTime = 0
        testScript.utilities.eventIsBrowserUINoise.return_value = False
        testScript.utilities.isLiveRegion.return_value = False
        testScript.utilities.getTopLevelDocumentForObject.return_value = "document"
        testScript.utilities.isZombie.return_value = False
        testScript.utilities.handleEventFromContextReplicant.return_value = False
        testScript.utilities.lastQueuedLiveRegion.return_value = None
        testScript.presentObject = mock.Mock()
        alert = object()
        event = mock.Mock(source=object(), any_data=alert)

        with (
            mock.patch.object(web_script.AXObject, "clear_cache_now"),
            mock.patch.object(web_script.AXUtilities, "is_busy", return_value=False),
            mock.patch.object(web_script.AXUtilities, "is_alert", return_value=True),
            mock.patch.object(web_script.AXUtilities, "get_focused_object", return_value=None),
        ):
            result = web_script.Script.onChildrenAdded(testScript, event)

        self.assertTrue(result)
        testScript.presentObject.assert_called_once_with(alert, interrupt=True)


class WebFocusSpeechInterruptionRegressionTests(unittest.TestCase):
    def _make_script(self):
        testScript = web_script.Script.__new__(web_script.Script)
        testScript._navSuspended = False
        testScript._lastCommandWasCaretNav = False
        testScript._lastCommandWasStructNav = False
        testScript._lastCommandWasMouseButton = False
        testScript._inFocusMode = True
        testScript._focusModeIsSticky = True
        testScript._browseModeIsSticky = False
        testScript.flatReviewPresenter = mock.Mock()
        testScript.flatReviewPresenter.is_active.return_value = False
        testScript.utilities = mock.Mock()
        testScript.utilities.isZombie.return_value = False
        testScript.utilities.isDocument.return_value = False
        testScript.utilities.getTopLevelDocumentForObject.return_value = "document"
        testScript.utilities.inFindContainer.return_value = False
        testScript.utilities.queryNonEmptyText.return_value = None
        testScript.utilities.isContentEditableWithEmbeddedObjects.return_value = False
        testScript.utilities.isAnchor.return_value = False
        testScript.utilities.lastInputEventWasPageNav.return_value = False
        testScript.utilities.isFocusedWithMathChild.return_value = False
        testScript.utilities.caretMovedToSamePageFragment.return_value = False
        testScript.utilities.lastInputEventWasLineNav.return_value = False
        testScript.utilities.inDocumentContent.return_value = True
        testScript.utilities.shouldInterruptForLocusOfFocusChange.return_value = True
        testScript.speechGenerator = mock.Mock()
        testScript.speechGenerator.generateSpeech.return_value = ["focus speech"]
        testScript.updateBraille = mock.Mock()
        testScript.presentationInterrupt = mock.Mock()
        testScript._saveFocusedObjectInfo = mock.Mock()
        return testScript

    def test_focus_generated_speech_uses_explicit_interrupt_then_appends(self):
        testScript = self._make_script()
        oldFocus = object()
        newFocus = object()
        event = mock.Mock(type="object:state-changed:focused", source=newFocus)

        with (
            mock.patch.object(web_script.AXObject, "is_dead", return_value=False),
            mock.patch.object(web_script.AXUtilities, "is_unknown_or_redundant", return_value=False),
            mock.patch.object(web_script.AXUtilities, "is_heading", return_value=False),
            mock.patch.object(web_script.speech, "speak") as speak,
            mock.patch.object(web_script.cthulhu, "emitRegionChanged"),
        ):
            result = web_script.Script.locus_of_focus_changed(
                testScript, event, oldFocus, newFocus
            )

        self.assertTrue(result)
        testScript.presentationInterrupt.assert_called_once_with()
        speak.assert_called_once_with(["focus speech"], interrupt=False)

    def test_focus_generated_speech_appends_when_interruption_is_not_needed(self):
        testScript = self._make_script()
        testScript.utilities.shouldInterruptForLocusOfFocusChange.return_value = False
        oldFocus = object()
        newFocus = object()
        event = mock.Mock(type="object:state-changed:focused", source=newFocus)

        with (
            mock.patch.object(web_script.AXObject, "is_dead", return_value=False),
            mock.patch.object(web_script.AXUtilities, "is_unknown_or_redundant", return_value=False),
            mock.patch.object(web_script.AXUtilities, "is_heading", return_value=False),
            mock.patch.object(web_script.speech, "speak") as speak,
            mock.patch.object(web_script.cthulhu, "emitRegionChanged"),
        ):
            result = web_script.Script.locus_of_focus_changed(
                testScript, event, oldFocus, newFocus
            )

        self.assertTrue(result)
        testScript.presentationInterrupt.assert_not_called()
        speak.assert_called_once_with(["focus speech"], interrupt=False)


class WebCaretMovedRegressionTests(unittest.TestCase):
    def _make_script(self):
        testScript = web_script.Script.__new__(web_script.Script)
        testScript._inFocusMode = False
        testScript._lastCommandWasCaretNav = False
        testScript._lastCommandWasStructNav = False
        testScript._lastCommandWasMouseButton = False
        testScript._clearSyntheticWebSelection = mock.Mock()
        testScript.utilities = mock.Mock()
        testScript.utilities.isZombie.return_value = False
        testScript.utilities.getTopLevelDocumentForObject.return_value = "document"
        testScript.utilities.getCaretContext.return_value = ("source", 4)
        testScript.utilities.lastInputEventWasCaretNavWithSelection.return_value = False
        testScript.utilities.lastInputEventWasCharNav.return_value = True
        testScript.utilities.inFindContainer.return_value = False
        testScript.utilities.eventIsFromLocusOfFocusDocument.return_value = True
        testScript.utilities.isItemForEditableComboBox.return_value = False
        testScript.utilities.lastInputEventWasLineBoundaryNav.return_value = False
        testScript.utilities.eventIsAutocompleteNoise.return_value = False
        testScript.utilities.caretMovedOutsideActiveGrid.return_value = False
        testScript.utilities.treatEventAsSpinnerValueChange.return_value = False
        testScript._saveLastCursorPosition = mock.Mock()
        return testScript

    def test_typing_reasons_update_cursor_for_editable_focus(self):
        for reason in (TextEventReason.TYPING, TextEventReason.TYPING_ECHOABLE):
            with self.subTest(reason=reason):
                testScript = self._make_script()
                source = object()
                event = mock.Mock(type="object:text-caret-moved", source=source, detail1=5)
                testScript.utilities.lastInputEventWasCharNav.return_value = False
                testScript.utilities.textEventIsDueToInsertion.return_value = False
                testScript.utilities.textEventIsDueToDeletion.return_value = False

                with (
                    mock.patch.object(
                        AXUtilitiesEvent,
                        "get_text_event_reason",
                        return_value=reason,
                    ),
                    mock.patch.object(web_script.cthulhu_state, "locusOfFocus", source),
                    mock.patch.object(web_script.AXUtilities, "is_editable", return_value=True),
                ):
                    result = web_script.Script.onCaretMoved(testScript, event)

                self.assertTrue(result)
                testScript._saveLastCursorPosition.assert_called_once_with(source, 5)
                testScript.utilities.textEventIsDueToInsertion.assert_not_called()
                testScript.utilities.textEventIsDueToDeletion.assert_not_called()
                testScript.utilities.isItemForEditableComboBox.assert_not_called()

    def test_typing_reason_from_non_focus_source_continues(self):
        testScript = self._make_script()
        source = object()
        event = mock.Mock(type="object:text-caret-moved", source=source, detail1=5)
        testScript.utilities.lastInputEventWasCharNav.return_value = False
        testScript.utilities.textEventIsDueToInsertion.return_value = True
        testScript.utilities.isItemForEditableComboBox.return_value = True

        with (
            mock.patch.object(
                AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.TYPING,
            ),
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", object()),
            mock.patch.object(web_script.AXUtilities, "is_editable", return_value=True),
        ):
            result = web_script.Script.onCaretMoved(testScript, event)

        self.assertTrue(result)
        testScript._saveLastCursorPosition.assert_not_called()
        testScript.utilities.textEventIsDueToInsertion.assert_not_called()
        testScript.utilities.textEventIsDueToDeletion.assert_not_called()
        testScript.utilities.isItemForEditableComboBox.assert_called_once()

    def test_deletion_reasons_update_cursor_for_editable_source(self):
        for reason in (TextEventReason.BACKSPACE, TextEventReason.DELETE):
            with self.subTest(reason=reason):
                testScript = self._make_script()
                source = object()
                event = mock.Mock(type="object:text-caret-moved", source=source, detail1=3)
                testScript.utilities.lastInputEventWasCharNav.return_value = False
                testScript.utilities.textEventIsDueToInsertion.return_value = False
                testScript.utilities.textEventIsDueToDeletion.return_value = False

                with (
                    mock.patch.object(
                        AXUtilitiesEvent,
                        "get_text_event_reason",
                        return_value=reason,
                    ),
                    mock.patch.object(web_script.cthulhu_state, "locusOfFocus", object()),
                    mock.patch.object(web_script.AXUtilities, "is_editable", return_value=True),
                ):
                    result = web_script.Script.onCaretMoved(testScript, event)

                self.assertTrue(result)
                testScript._saveLastCursorPosition.assert_called_once_with(source, 3)
                testScript.utilities.textEventIsDueToInsertion.assert_not_called()
                testScript.utilities.textEventIsDueToDeletion.assert_not_called()
                testScript.utilities.isItemForEditableComboBox.assert_not_called()

    def test_deletion_reason_from_embedded_contenteditable_source_continues(self):
        testScript = self._make_script()
        source = object()
        event = mock.Mock(type="object:text-caret-moved", source=source, detail1=3)
        testScript.utilities.lastInputEventWasCharNav.return_value = False
        testScript.utilities.textEventIsDueToInsertion.return_value = False
        testScript.utilities.textEventIsDueToDeletion.return_value = True
        testScript.utilities.isItemForEditableComboBox.return_value = True

        with (
            mock.patch.object(
                AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.DELETE,
            ),
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", source),
            mock.patch.object(web_script.AXUtilities, "is_editable", return_value=False),
        ):
            result = web_script.Script.onCaretMoved(testScript, event)

        self.assertTrue(result)
        testScript._saveLastCursorPosition.assert_not_called()
        testScript.utilities.textEventIsDueToInsertion.assert_not_called()
        testScript.utilities.textEventIsDueToDeletion.assert_not_called()
        testScript.utilities.isItemForEditableComboBox.assert_called_once()

    def test_matching_char_nav_caret_event_is_consumed_without_duplicate_presentation(self):
        testScript = self._make_script()
        source = "source"
        event = mock.Mock(type="object:text-caret-moved", source=source, detail1=4)

        with (
            mock.patch.object(
                AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.NAVIGATION_BY_CHARACTER,
            ),
            mock.patch.object(web_script.cthulhu, "setLocusOfFocus") as setLocusOfFocus,
        ):
            result = web_script.Script.onCaretMoved(testScript, event)

        self.assertTrue(result)
        testScript.utilities.setCaretContext.assert_not_called()
        setLocusOfFocus.assert_not_called()

    def test_focus_change_caret_event_does_not_replace_real_focus_event(self):
        testScript = self._make_script()
        source = object()
        event = mock.Mock(
            type="object:text-caret-moved",
            source=source,
            detail1=0,
        )
        testScript.utilities.getCaretContext.return_value = ("old-focus", 0)
        testScript.utilities.lastInputEventWasCharNav.return_value = False

        with (
            mock.patch.object(
                AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.FOCUS_CHANGE,
            ) as getReason,
            mock.patch.object(web_script.cthulhu, "setLocusOfFocus") as setLocusOfFocus,
        ):
            result = web_script.Script.onCaretMoved(testScript, event)

        self.assertTrue(result)
        getReason.assert_called_once_with(event)
        testScript.utilities.setCaretContext.assert_not_called()
        setLocusOfFocus.assert_not_called()


class WebMultilineEditorLinePresentationRegressionTests(unittest.TestCase):
    def test_native_multiline_editor_uses_visual_web_line(self):
        testScript = web_script.Script.__new__(web_script.Script)
        testScript._lastCommandWasCaretNav = False
        testScript._lastCommandWasStructNav = False
        testScript.pointOfReference = {}
        testScript.utilities = mock.Mock()
        testScript.utilities.isContentEditableWithEmbeddedObjects.return_value = False
        testScript.utilities.inDocumentContent.return_value = True
        testScript.utilities.getTopLevelDocumentForObject.return_value = "document"
        testScript.utilities.getPriorContext.return_value = ("prior", 20)
        testScript.utilities.getCaretContext.return_value = ("editor", 42)
        visualLine = [["editor", 40, 55, "wrapped line"]]
        testScript.utilities.getLineContentsAtOffset.return_value = visualLine
        testScript.speakContents = mock.Mock()

        with (
            mock.patch.object(web_script.AXUtilities, "is_editable", return_value=True),
            mock.patch.object(web_script.AXUtilities, "is_multi_line", return_value=True),
            mock.patch.object(web_script.default.Script, "sayLine") as defaultSayLine,
        ):
            web_script.Script.sayLine(testScript, "editor")

        defaultSayLine.assert_not_called()
        testScript.utilities.getLineContentsAtOffset.assert_called_once_with(
            "editor",
            42,
            useCache=True,
        )
        testScript.speakContents.assert_called_once_with(
            visualLine,
            priorObj="prior",
            alreadyFocused=True,
        )

    def test_native_multiline_editor_is_visual_line_boundary(self):
        editor = object()
        utilities = web_script_utilities.Utilities.__new__(
            web_script_utilities.Utilities
        )
        utilities.isContentEditableWithEmbeddedObjects = mock.Mock(return_value=False)
        utilities.inDocumentContent = mock.Mock(return_value=True)

        with (
            mock.patch.object(web_script_utilities.AXUtilities, "is_editable", return_value=True),
            mock.patch.object(web_script_utilities.AXUtilities, "is_multi_line", return_value=True),
            mock.patch.object(web_script_utilities.AXObject, "find_ancestor") as findAncestor,
        ):
            boundary = utilities._getEditableLineBoundary(editor)

        self.assertIs(boundary, editor)
        findAncestor.assert_not_called()


class TextEventReasonRegressionTests(unittest.TestCase):
    @staticmethod
    def _make_input_manager():
        manager = mock.Mock()
        methods = (
            "last_event_was_page_switch",
            "last_event_was_backspace",
            "last_event_was_delete",
            "last_event_was_cut",
            "last_event_was_paste",
            "last_event_was_undo",
            "last_event_was_redo",
            "last_event_was_command",
            "last_event_was_space",
            "last_event_was_tab",
            "last_event_was_return",
            "last_event_was_printable_key",
            "last_event_was_middle_click",
            "last_event_was_middle_release",
            "last_event_was_up_or_down",
            "last_event_was_page_up_or_page_down",
            "last_event_was_caret_selection",
            "last_event_was_caret_navigation",
            "last_event_was_line_navigation",
            "last_event_was_word_navigation",
            "last_event_was_character_navigation",
            "last_event_was_page_navigation",
            "last_event_was_line_boundary_navigation",
            "last_event_was_file_boundary_navigation",
            "last_event_was_select_all",
            "last_event_was_primary_click_or_release",
        )
        for method in methods:
            getattr(manager, method).return_value = False
        return manager

    def _classify_selection(
        self,
        event,
        manager,
        *,
        focus=None,
        focusIsSearch=False,
        isEditable=False,
        spinAncestor=None,
    ):
        with (
            mock.patch("cthulhu.input_event_manager.get_manager", return_value=manager),
            mock.patch(
                "cthulhu.ax_utilities_event.focus_manager.get_manager"
            ) as getFocusManager,
            mock.patch(
                "cthulhu.ax_utilities_event.AXUtilitiesRole.is_text_input_search",
                return_value=focusIsSearch,
            ),
            mock.patch(
                "cthulhu.ax_utilities_event.AXUtilitiesState.is_editable",
                return_value=isEditable,
            ),
            mock.patch(
                "cthulhu.ax_utilities_event.AXUtilitiesRole.is_terminal",
                return_value=False,
            ),
            mock.patch(
                "cthulhu.ax_utilities_event.AXUtilitiesRole.is_spin_button",
                return_value=False,
            ),
            mock.patch.object(
                web_script.AXObject,
                "find_ancestor",
                return_value=spinAncestor,
            ),
        ):
            getFocusManager.return_value.get_locus_of_focus.return_value = (
                event.source if focus is None else focus
            )
            return AXUtilitiesEvent._get_text_selection_changed_event_reason(event)

    def _classify_insertion(
        self,
        event,
        manager,
        *,
        role=Atspi.Role.ENTRY,
        isLiveRegion=False,
        isEditable=False,
        spinAncestor=None,
    ):
        with (
            mock.patch("cthulhu.input_event_manager.get_manager", return_value=manager),
            mock.patch.object(
                web_script.AXObject,
                "get_role",
                return_value=role,
            ),
            mock.patch(
                "cthulhu.ax_utilities_event.AXUtilitiesRole.is_live_region",
                return_value=isLiveRegion,
            ),
            mock.patch(
                "cthulhu.ax_utilities_event.AXUtilitiesState.is_editable",
                return_value=isEditable,
            ),
            mock.patch(
                "cthulhu.ax_utilities_event.AXUtilitiesRole.is_terminal",
                return_value=False,
            ),
            mock.patch(
                "cthulhu.ax_utilities_event.AXUtilitiesRole.is_spin_button",
                return_value=False,
            ),
            mock.patch.object(
                web_script.AXObject,
                "find_ancestor",
                return_value=spinAncestor,
            ),
            mock.patch(
                "cthulhu.ax_utilities_event.AXText.get_selected_text",
                return_value=("", 0, 0),
            ),
        ):
            return AXUtilitiesEvent._get_text_insertion_event_reason(event)

    def _classify_deletion(
        self,
        event,
        manager,
        *,
        role=Atspi.Role.ENTRY,
        isLiveRegion=False,
        isEditable=False,
        spinAncestor=None,
        selectedText="",
    ):
        with (
            mock.patch("cthulhu.input_event_manager.get_manager", return_value=manager),
            mock.patch.object(
                web_script.AXObject,
                "get_role",
                return_value=role,
            ),
            mock.patch(
                "cthulhu.ax_utilities_event.AXUtilitiesRole.is_live_region",
                return_value=isLiveRegion,
            ),
            mock.patch(
                "cthulhu.ax_utilities_event.AXUtilitiesState.is_editable",
                return_value=isEditable,
            ),
            mock.patch(
                "cthulhu.ax_utilities_event.AXUtilitiesRole.is_terminal",
                return_value=False,
            ),
            mock.patch(
                "cthulhu.ax_utilities_event.AXUtilitiesRole.is_spin_button",
                return_value=False,
            ),
            mock.patch.object(
                web_script.AXObject,
                "find_ancestor",
                return_value=spinAncestor,
            ),
            mock.patch(
                "cthulhu.ax_utilities_event.AXText.get_cached_selected_text",
                return_value=(selectedText, 0, len(selectedText)),
            ),
        ):
            return AXUtilitiesEvent._get_text_deletion_event_reason(event)

    def test_insertion_classifier_covers_initial_handler_reasons(self):
        cases = (
            ("ui update", TextEventReason.UI_UPDATE, {"role": Atspi.Role.LABEL}, {}),
            (
                "live region",
                TextEventReason.LIVE_REGION_UPDATE,
                {"isLiveRegion": True},
                {},
            ),
            (
                "page switch",
                TextEventReason.PAGE_SWITCH,
                {},
                {"last_event_was_page_switch": True},
            ),
            (
                "children change",
                TextEventReason.CHILDREN_CHANGE,
                {},
                {},
            ),
            (
                "spin button",
                TextEventReason.SPIN_BUTTON_VALUE_CHANGE,
                {"isEditable": True, "spinAncestor": object()},
                {"last_event_was_up_or_down": True},
            ),
            (
                "automatic insertion",
                TextEventReason.AUTO_INSERTION_PRESENTABLE,
                {"isEditable": True},
                {"last_event_was_up_or_down": True},
            ),
        )

        for name, expected, classifierKwargs, managerResults in cases:
            with self.subTest(name=name):
                manager = self._make_input_manager()
                for method, result in managerResults.items():
                    getattr(manager, method).return_value = result
                anyData = "\ufffc" if expected == TextEventReason.CHILDREN_CHANGE else "x"
                event = mock.Mock(
                    type="object:text-changed:insert",
                    source=object(),
                    any_data=anyData,
                )

                reason = self._classify_insertion(
                    event,
                    manager,
                    **classifierKwargs,
                )

                self.assertEqual(reason, expected)

    def test_deletion_classifier_covers_initial_handler_reasons(self):
        cases = (
            ("ui update", TextEventReason.UI_UPDATE, {"role": Atspi.Role.LABEL}, {}),
            (
                "live region",
                TextEventReason.LIVE_REGION_UPDATE,
                {"isLiveRegion": True},
                {},
            ),
            (
                "page switch",
                TextEventReason.PAGE_SWITCH,
                {},
                {"last_event_was_page_switch": True},
            ),
            (
                "backspace",
                TextEventReason.BACKSPACE,
                {"isEditable": True},
                {"last_event_was_backspace": True},
            ),
            (
                "delete",
                TextEventReason.DELETE,
                {"isEditable": True},
                {"last_event_was_delete": True},
            ),
            (
                "typing",
                TextEventReason.TYPING,
                {"isEditable": True},
                {"last_event_was_printable_key": True},
            ),
            (
                "spin button",
                TextEventReason.SPIN_BUTTON_VALUE_CHANGE,
                {"isEditable": True, "spinAncestor": object()},
                {"last_event_was_up_or_down": True},
            ),
            (
                "automatic deletion",
                TextEventReason.AUTO_DELETION,
                {"isEditable": True},
                {"last_event_was_up_or_down": True},
            ),
            (
                "selected text",
                TextEventReason.SELECTED_TEXT_DELETION,
                {"isEditable": True, "selectedText": "selected"},
                {},
            ),
            (
                "children change",
                TextEventReason.CHILDREN_CHANGE,
                {},
                {},
            ),
        )

        for name, expected, classifierKwargs, managerResults in cases:
            with self.subTest(name=name):
                manager = self._make_input_manager()
                for method, result in managerResults.items():
                    getattr(manager, method).return_value = result
                if expected == TextEventReason.CHILDREN_CHANGE:
                    anyData = "\ufffc"
                elif expected == TextEventReason.SELECTED_TEXT_DELETION:
                    anyData = "selected"
                else:
                    anyData = "x"
                event = mock.Mock(
                    type="object:text-changed:delete",
                    source=object(),
                    any_data=anyData,
                )

                reason = self._classify_deletion(
                    event,
                    manager,
                    **classifierKwargs,
                )

                self.assertEqual(reason, expected)

    def test_selection_classifier_covers_handler_reason_families(self):
        source = object()
        cases = (
            (
                "search presentable",
                TextEventReason.SEARCH_PRESENTABLE,
                {"focus": object(), "focusIsSearch": True},
                {},
            ),
            (
                "search unpresentable",
                TextEventReason.SEARCH_UNPRESENTABLE,
                {"focus": object(), "focusIsSearch": True},
                {"last_event_was_backspace": True},
            ),
            (
                "selection by word",
                TextEventReason.SELECTION_BY_WORD,
                {},
                {
                    "last_event_was_caret_selection": True,
                    "last_event_was_word_navigation": True,
                },
            ),
            (
                "unspecified selection",
                TextEventReason.UNSPECIFIED_SELECTION,
                {},
                {"last_event_was_caret_selection": True},
            ),
            (
                "navigation by character",
                TextEventReason.NAVIGATION_BY_CHARACTER,
                {},
                {
                    "last_event_was_caret_navigation": True,
                    "last_event_was_character_navigation": True,
                },
            ),
            (
                "select all",
                TextEventReason.SELECT_ALL,
                {},
                {"last_event_was_select_all": True},
            ),
            (
                "primary mouse",
                TextEventReason.MOUSE_PRIMARY_BUTTON,
                {},
                {"last_event_was_primary_click_or_release": True},
            ),
            (
                "typing",
                TextEventReason.TYPING,
                {"isEditable": True},
                {"last_event_was_printable_key": True},
            ),
            (
                "editing command",
                TextEventReason.PASTE,
                {"isEditable": True},
                {"last_event_was_paste": True},
            ),
            (
                "spin button",
                TextEventReason.SPIN_BUTTON_VALUE_CHANGE,
                {"isEditable": True, "spinAncestor": object()},
                {"last_event_was_up_or_down": True},
            ),
        )

        for name, expected, classifierKwargs, managerResults in cases:
            with self.subTest(name=name):
                manager = self._make_input_manager()
                for method, result in managerResults.items():
                    getattr(manager, method).return_value = result
                event = mock.Mock(type="object:text-selection-changed", source=source)

                reason = self._classify_selection(
                    event,
                    manager,
                    **classifierKwargs,
                )

                self.assertEqual(reason, expected)

    def test_tab_is_classified_as_focus_change_before_editable_state(self):
        oldFocus = object()
        source = object()
        event = mock.Mock(type="object:text-caret-moved", source=source)
        inputManager = mock.Mock()
        inputManager.last_event_was_caret_selection.return_value = False
        inputManager.last_event_was_caret_navigation.return_value = False
        inputManager.last_event_was_select_all.return_value = False
        inputManager.last_event_was_primary_click_or_release.return_value = False
        inputManager.last_event_was_tab_navigation.return_value = True

        with (
            mock.patch(
                "cthulhu.input_event_manager.get_manager",
                return_value=inputManager,
            ),
            mock.patch(
                "cthulhu.ax_utilities_event.focus_manager.get_manager"
            ) as getFocusManager,
            mock.patch(
                "cthulhu.ax_utilities_event.AXUtilitiesRole.is_text_input_search",
                return_value=False,
            ),
            mock.patch(
                "cthulhu.ax_utilities_event.AXUtilitiesState.is_editable",
                return_value=True,
            ) as isEditable,
        ):
            getFocusManager.return_value.get_active_mode_and_object_of_interest.return_value = (
                None,
                oldFocus,
            )
            reason = AXUtilitiesEvent._get_caret_moved_event_reason(event)

        self.assertEqual(reason, TextEventReason.FOCUS_CHANGE)
        isEditable.assert_not_called()


class WebTextInsertedReasonRegressionTests(unittest.TestCase):
    @staticmethod
    def _make_script():
        testScript = web_script.Script.__new__(web_script.Script)
        testScript.utilities = mock.Mock()
        testScript.utilities.isZombie.return_value = False
        testScript.utilities.lastInputEventWasPageSwitch.return_value = False
        testScript.utilities.handleAsLiveRegion.return_value = False
        testScript.utilities.isLiveRegion.return_value = False
        testScript.utilities.eventIsEOCAdded.return_value = False
        testScript.utilities.eventIsBrowserUINoise.return_value = False
        testScript.utilities.inDocumentContent.return_value = True
        testScript.utilities.eventIsSpinnerNoise.return_value = False
        testScript.utilities.eventIsAutocompleteNoise.return_value = False
        testScript.utilities.getTopLevelDocumentForObject.return_value = "document"
        testScript.utilities.queryNonEmptyText.return_value = "text"
        testScript.utilities.isClickableElement.return_value = False
        testScript.liveRegionManager = mock.Mock()
        testScript.structuralNavigation = mock.Mock()
        return testScript

    def test_page_switch_reason_owns_insertion(self):
        testScript = self._make_script()
        event = mock.Mock(type="object:text-changed:insert", source=object(), any_data="x")
        testScript.utilities.eventIsAutocompleteNoise.return_value = True

        with mock.patch.object(
            AXUtilitiesEvent,
            "get_text_event_reason",
            return_value=TextEventReason.PAGE_SWITCH,
        ):
            result = web_script.Script.onTextInserted(testScript, event)

        self.assertTrue(result)
        testScript.utilities.lastInputEventWasPageSwitch.assert_not_called()
        testScript.utilities.clearContentCache.assert_not_called()

    def test_page_switch_fallback_precedes_overlapping_live_region_reason(self):
        testScript = self._make_script()
        event = mock.Mock(type="object:text-changed:insert", source=object(), any_data="x")
        testScript.utilities.lastInputEventWasPageSwitch.return_value = True
        testScript.utilities.handleAsLiveRegion.return_value = True

        with mock.patch.object(
            AXUtilitiesEvent,
            "get_text_event_reason",
            return_value=TextEventReason.LIVE_REGION_UPDATE,
        ):
            result = web_script.Script.onTextInserted(testScript, event)

        self.assertTrue(result)
        testScript.utilities.lastInputEventWasPageSwitch.assert_called_once()
        testScript.utilities.handleAsLiveRegion.assert_not_called()
        testScript.liveRegionManager.handleEvent.assert_not_called()

    def test_live_region_reason_selects_live_region_owner(self):
        testScript = self._make_script()
        event = mock.Mock(type="object:text-changed:insert", source=object(), any_data="x")
        testScript.utilities.handleAsLiveRegion.return_value = True

        with mock.patch.object(
            AXUtilitiesEvent,
            "get_text_event_reason",
            return_value=TextEventReason.LIVE_REGION_UPDATE,
        ):
            result = web_script.Script.onTextInserted(testScript, event)

        self.assertTrue(result)
        testScript.liveRegionManager.handleEvent.assert_called_once_with(event)
        testScript.utilities.isLiveRegion.assert_not_called()
        testScript.utilities.clearContentCache.assert_not_called()

    def test_unpresented_live_region_reason_is_consumed(self):
        testScript = self._make_script()
        event = mock.Mock(type="object:text-changed:insert", source=object(), any_data="x")
        testScript.utilities.isLiveRegion.return_value = True

        with mock.patch.object(
            AXUtilitiesEvent,
            "get_text_event_reason",
            return_value=TextEventReason.LIVE_REGION_UPDATE,
        ):
            result = web_script.Script.onTextInserted(testScript, event)

        self.assertTrue(result)
        testScript.liveRegionManager.handleEvent.assert_not_called()
        testScript.utilities.isLiveRegion.assert_not_called()
        testScript.utilities.clearContentCache.assert_not_called()

    def test_unknown_reason_uses_legacy_live_region_fallback(self):
        testScript = self._make_script()
        event = mock.Mock(type="object:text-changed:insert", source=object(), any_data="x")
        testScript.utilities.handleAsLiveRegion.return_value = True

        with mock.patch.object(
            AXUtilitiesEvent,
            "get_text_event_reason",
            return_value=TextEventReason.UNKNOWN,
        ):
            result = web_script.Script.onTextInserted(testScript, event)

        self.assertTrue(result)
        testScript.liveRegionManager.handleEvent.assert_called_once_with(event)

    def test_children_change_reason_owns_insertion(self):
        testScript = self._make_script()
        event = mock.Mock(type="object:text-changed:insert", source=object(), any_data="\ufffc")
        testScript.utilities.eventIsAutocompleteNoise.return_value = True

        with mock.patch.object(
            AXUtilitiesEvent,
            "get_text_event_reason",
            return_value=TextEventReason.CHILDREN_CHANGE,
        ):
            result = web_script.Script.onTextInserted(testScript, event)

        self.assertTrue(result)
        testScript.utilities.eventIsEOCAdded.assert_not_called()
        testScript.utilities.clearContentCache.assert_not_called()

    def test_unknown_reason_uses_legacy_embedded_object_fallback(self):
        testScript = self._make_script()
        event = mock.Mock(
            type="object:text-changed:insert",
            source=object(),
            any_data=" \ufffc",
        )
        testScript.utilities.eventIsEOCAdded.return_value = True

        with mock.patch.object(
            AXUtilitiesEvent,
            "get_text_event_reason",
            return_value=TextEventReason.UNKNOWN,
        ):
            result = web_script.Script.onTextInserted(testScript, event)

        self.assertTrue(result)
        testScript.utilities.eventIsEOCAdded.assert_called_once_with(event)
        testScript.utilities.clearContentCache.assert_not_called()

    def test_ui_update_reason_owns_insertion_outside_document(self):
        testScript = self._make_script()
        event = mock.Mock(type="object:text-changed:insert", source=object(), any_data="x")
        testScript.utilities.inDocumentContent.return_value = False

        with mock.patch.object(
            AXUtilitiesEvent,
            "get_text_event_reason",
            return_value=TextEventReason.UI_UPDATE,
        ):
            result = web_script.Script.onTextInserted(testScript, event)

        self.assertTrue(result)
        testScript.utilities.eventIsBrowserUINoise.assert_not_called()
        testScript.utilities.clearContentCache.assert_not_called()

    def test_spin_button_reason_owns_insertion(self):
        testScript = self._make_script()
        event = mock.Mock(type="object:text-changed:insert", source=object(), any_data="1")
        testScript.utilities.eventIsAutocompleteNoise.return_value = True

        with mock.patch.object(
            AXUtilitiesEvent,
            "get_text_event_reason",
            return_value=TextEventReason.SPIN_BUTTON_VALUE_CHANGE,
        ):
            result = web_script.Script.onTextInserted(testScript, event)

        self.assertTrue(result)
        testScript.utilities.eventIsSpinnerNoise.assert_not_called()
        testScript.utilities.clearContentCache.assert_not_called()

    def test_presentable_automatic_insertion_reaches_default_owner(self):
        testScript = self._make_script()
        event = mock.Mock(type="object:text-changed:insert", source=object(), any_data="choice")

        with mock.patch.object(
            AXUtilitiesEvent,
            "get_text_event_reason",
            return_value=TextEventReason.AUTO_INSERTION_PRESENTABLE,
        ):
            result = web_script.Script.onTextInserted(testScript, event)

        self.assertFalse(result)
        testScript.utilities.eventIsSpinnerNoise.assert_called_once_with(event)
        testScript.utilities.eventIsAutocompleteNoise.assert_called_once_with(event)
        testScript.utilities.clearContentCache.assert_not_called()

    def test_autocomplete_noise_precedes_presentable_automatic_insertion(self):
        testScript = self._make_script()
        event = mock.Mock(type="object:text-changed:insert", source=object(), any_data="choice")
        testScript.utilities.eventIsAutocompleteNoise.return_value = True

        with mock.patch.object(
            AXUtilitiesEvent,
            "get_text_event_reason",
            return_value=TextEventReason.AUTO_INSERTION_PRESENTABLE,
        ):
            result = web_script.Script.onTextInserted(testScript, event)

        self.assertTrue(result)
        testScript.utilities.eventIsAutocompleteNoise.assert_called_once_with(event)
        testScript.utilities.clearContentCache.assert_not_called()


class WebTextDeletedReasonRegressionTests(unittest.TestCase):
    @staticmethod
    def _make_script():
        testScript = web_script.Script.__new__(web_script.Script)
        testScript.utilities = mock.Mock()
        testScript.utilities.isZombie.return_value = False
        testScript.utilities.lastInputEventWasPageSwitch.return_value = False
        testScript.utilities.isLiveRegion.return_value = False
        testScript.utilities.eventIsBrowserUINoise.return_value = False
        testScript.utilities.inDocumentContent.return_value = True
        testScript.utilities.eventIsSpinnerNoise.return_value = False
        testScript.utilities.eventIsAutocompleteNoise.return_value = False
        testScript.utilities.textEventIsDueToDeletion.return_value = False
        testScript.utilities.textEventIsDueToInsertion.return_value = False
        testScript.utilities.isHidden.return_value = False
        testScript.utilities.getCaretContext.return_value = (None, -1)
        testScript.utilities.getDocumentForObject.return_value = None
        testScript.utilities.isLink.return_value = False
        testScript.utilities.isContentEditableWithEmbeddedObjects.return_value = True
        testScript._inMouseOverObject = False
        testScript._lastMouseOverObject = None
        testScript.restorePreMouseOverContext = mock.Mock()
        testScript.structuralNavigation = mock.Mock()
        return testScript

    def test_page_switch_reason_owns_deletion(self):
        testScript = self._make_script()
        event = mock.Mock(type="object:text-changed:delete", source=object(), any_data="x")
        testScript.utilities.eventIsAutocompleteNoise.return_value = True

        with mock.patch.object(
            AXUtilitiesEvent,
            "get_text_event_reason",
            return_value=TextEventReason.PAGE_SWITCH,
        ):
            result = web_script.Script.onTextDeleted(testScript, event)

        self.assertTrue(result)
        testScript.utilities.lastInputEventWasPageSwitch.assert_not_called()
        testScript.utilities.clearContentCache.assert_not_called()

    def test_page_switch_fallback_precedes_overlapping_live_region_reason(self):
        testScript = self._make_script()
        event = mock.Mock(type="object:text-changed:delete", source=object(), any_data="x")
        testScript.utilities.lastInputEventWasPageSwitch.return_value = True
        testScript.utilities.isLiveRegion.return_value = True

        with mock.patch.object(
            AXUtilitiesEvent,
            "get_text_event_reason",
            return_value=TextEventReason.LIVE_REGION_UPDATE,
        ):
            result = web_script.Script.onTextDeleted(testScript, event)

        self.assertTrue(result)
        testScript.utilities.lastInputEventWasPageSwitch.assert_called_once()
        testScript.utilities.isLiveRegion.assert_not_called()
        testScript.utilities.clearContentCache.assert_not_called()

    def test_live_region_reason_owns_deletion(self):
        testScript = self._make_script()
        event = mock.Mock(type="object:text-changed:delete", source=object(), any_data="x")

        with mock.patch.object(
            AXUtilitiesEvent,
            "get_text_event_reason",
            return_value=TextEventReason.LIVE_REGION_UPDATE,
        ):
            result = web_script.Script.onTextDeleted(testScript, event)

        self.assertTrue(result)
        testScript.utilities.isLiveRegion.assert_not_called()
        testScript.utilities.clearContentCache.assert_not_called()

    def test_unknown_reason_uses_legacy_live_region_fallback(self):
        testScript = self._make_script()
        event = mock.Mock(type="object:text-changed:delete", source=object(), any_data="x")
        testScript.utilities.isLiveRegion.return_value = True

        with mock.patch.object(
            AXUtilitiesEvent,
            "get_text_event_reason",
            return_value=TextEventReason.UNKNOWN,
        ):
            result = web_script.Script.onTextDeleted(testScript, event)

        self.assertTrue(result)
        testScript.utilities.isLiveRegion.assert_called_once_with(event.source)
        testScript.utilities.clearContentCache.assert_not_called()

    def test_ui_update_reason_owns_deletion_outside_document(self):
        testScript = self._make_script()
        event = mock.Mock(type="object:text-changed:delete", source=object(), any_data="x")
        testScript.utilities.inDocumentContent.return_value = False

        with mock.patch.object(
            AXUtilitiesEvent,
            "get_text_event_reason",
            return_value=TextEventReason.UI_UPDATE,
        ):
            result = web_script.Script.onTextDeleted(testScript, event)

        self.assertTrue(result)
        testScript.utilities.eventIsBrowserUINoise.assert_not_called()
        testScript.utilities.clearContentCache.assert_not_called()

    def test_unknown_browser_ui_noise_uses_legacy_fallback(self):
        testScript = self._make_script()
        event = mock.Mock(type="object:text-changed:delete", source=object(), any_data="x")
        testScript.utilities.inDocumentContent.return_value = False
        testScript.utilities.eventIsBrowserUINoise.return_value = True

        with mock.patch.object(
            AXUtilitiesEvent,
            "get_text_event_reason",
            return_value=TextEventReason.UNKNOWN,
        ):
            result = web_script.Script.onTextDeleted(testScript, event)

        self.assertTrue(result)
        testScript.utilities.eventIsBrowserUINoise.assert_called_once_with(event)
        testScript.utilities.clearContentCache.assert_not_called()

    def test_spin_button_reason_owns_deletion(self):
        testScript = self._make_script()
        event = mock.Mock(type="object:text-changed:delete", source=object(), any_data="1")
        testScript.utilities.eventIsAutocompleteNoise.return_value = True

        with mock.patch.object(
            AXUtilitiesEvent,
            "get_text_event_reason",
            return_value=TextEventReason.SPIN_BUTTON_VALUE_CHANGE,
        ):
            result = web_script.Script.onTextDeleted(testScript, event)

        self.assertTrue(result)
        testScript.utilities.eventIsSpinnerNoise.assert_not_called()
        testScript.utilities.eventIsAutocompleteNoise.assert_not_called()
        testScript.utilities.clearContentCache.assert_not_called()

    def test_autocomplete_noise_precedes_automatic_deletion(self):
        testScript = self._make_script()
        event = mock.Mock(type="object:text-changed:delete", source=object(), any_data="choice")
        testScript.utilities.eventIsAutocompleteNoise.return_value = True

        with mock.patch.object(
            AXUtilitiesEvent,
            "get_text_event_reason",
            return_value=TextEventReason.AUTO_DELETION,
        ):
            result = web_script.Script.onTextDeleted(testScript, event)

        self.assertTrue(result)
        testScript.utilities.eventIsSpinnerNoise.assert_called_once_with(event)
        testScript.utilities.eventIsAutocompleteNoise.assert_called_once_with(event)
        testScript.utilities.clearContentCache.assert_not_called()

    def test_unknown_reason_uses_legacy_spinner_fallback(self):
        testScript = self._make_script()
        event = mock.Mock(type="object:text-changed:delete", source=object(), any_data="1")
        testScript.utilities.eventIsSpinnerNoise.return_value = True

        with mock.patch.object(
            AXUtilitiesEvent,
            "get_text_event_reason",
            return_value=TextEventReason.UNKNOWN,
        ):
            result = web_script.Script.onTextDeleted(testScript, event)

        self.assertTrue(result)
        testScript.utilities.eventIsSpinnerNoise.assert_called_once_with(event)
        testScript.utilities.eventIsAutocompleteNoise.assert_not_called()
        testScript.utilities.clearContentCache.assert_not_called()

    def test_automatic_deletion_keeps_legacy_caret_relevance_path(self):
        testScript = self._make_script()
        source = object()
        event = mock.Mock(type="object:text-changed:delete", source=source, any_data="choice")
        testScript.utilities.getCaretContext.return_value = (source, 0)

        with (
            mock.patch.object(
                AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.AUTO_DELETION,
            ),
            mock.patch.object(web_script.AXUtilities, "is_editable", return_value=True),
        ):
            result = web_script.Script.onTextDeleted(testScript, event)

        self.assertFalse(result)
        testScript.utilities.clearContentCache.assert_called_once()
        testScript.utilities.getCaretContext.assert_called_once_with(getZombieReplicant=False)

    def test_editable_deletion_reasons_reach_default_owner(self):
        for reason in (TextEventReason.BACKSPACE, TextEventReason.DELETE):
            with self.subTest(reason=reason):
                testScript = self._make_script()
                source = object()
                event = mock.Mock(
                    type="object:text-changed:delete",
                    source=source,
                    any_data="x",
                )

                with (
                    mock.patch.object(
                        AXUtilitiesEvent,
                        "get_text_event_reason",
                        return_value=reason,
                    ),
                    mock.patch.object(web_script.AXUtilities, "is_editable", return_value=True),
                ):
                    result = web_script.Script.onTextDeleted(testScript, event)

                self.assertFalse(result)
                testScript.utilities.clearContentCache.assert_called_once()
                testScript.utilities.textEventIsDueToDeletion.assert_not_called()
                testScript.utilities.textEventIsDueToInsertion.assert_not_called()
                testScript.utilities.getCaretContext.assert_not_called()

    def test_hidden_backspace_reason_keeps_caret_relevance_path(self):
        testScript = self._make_script()
        source = object()
        event = mock.Mock(type="object:text-changed:delete", source=source, any_data="x")
        testScript.utilities.isHidden.return_value = True
        testScript.utilities.getCaretContext.return_value = (source, 0)

        with (
            mock.patch.object(
                AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.BACKSPACE,
            ),
            mock.patch.object(web_script.AXUtilities, "is_editable", return_value=True),
        ):
            result = web_script.Script.onTextDeleted(testScript, event)

        self.assertFalse(result)
        testScript.utilities.getCaretContext.assert_called_once_with(getZombieReplicant=False)

    def test_hidden_delete_reason_reaches_default_owner(self):
        testScript = self._make_script()
        source = object()
        event = mock.Mock(type="object:text-changed:delete", source=source, any_data="x")
        testScript.utilities.isHidden.return_value = True

        with (
            mock.patch.object(
                AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.DELETE,
            ),
            mock.patch.object(web_script.AXUtilities, "is_editable", return_value=True),
        ):
            result = web_script.Script.onTextDeleted(testScript, event)

        self.assertFalse(result)
        testScript.utilities.getCaretContext.assert_not_called()

    def test_deletion_reason_from_non_editable_source_continues(self):
        testScript = self._make_script()
        source = object()
        event = mock.Mock(type="object:text-changed:delete", source=source, any_data="x")
        testScript.utilities.getCaretContext.return_value = (source, 0)

        with (
            mock.patch.object(
                AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.DELETE,
            ),
            mock.patch.object(web_script.AXUtilities, "is_editable", return_value=False),
        ):
            result = web_script.Script.onTextDeleted(testScript, event)

        self.assertFalse(result)
        testScript.utilities.textEventIsDueToDeletion.assert_not_called()
        testScript.utilities.textEventIsDueToInsertion.assert_not_called()
        testScript.utilities.getCaretContext.assert_called_once_with(getZombieReplicant=False)

    def test_deletion_reason_from_ordinary_non_editable_source_is_consumed_late(self):
        testScript = self._make_script()
        source = object()
        event = mock.Mock(type="object:text-changed:delete", source=source, any_data="x")
        testScript.utilities.getCaretContext.return_value = (source, 0)
        testScript.utilities.isContentEditableWithEmbeddedObjects.return_value = False

        with (
            mock.patch.object(
                AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.DELETE,
            ),
            mock.patch.object(web_script.AXUtilities, "is_editable", return_value=False),
        ):
            result = web_script.Script.onTextDeleted(testScript, event)

        self.assertTrue(result)
        testScript.utilities.getCaretContext.assert_called_once_with(getZombieReplicant=False)

    def test_typing_reason_owns_insertion_caused_deletion_for_editable_focus(self):
        testScript = self._make_script()
        source = object()
        event = mock.Mock(type="object:text-changed:delete", source=source, any_data="x")
        keyboardEvent = mock.Mock(spec=web_script.input_event.KeyboardEvent)
        nonModifierEvent = mock.Mock(modifiers=0)
        nonModifierEvent.is_printable_key.return_value = True

        with (
            mock.patch.object(
                AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.TYPING,
            ),
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", source),
            mock.patch.object(web_script.cthulhu_state, "lastInputEvent", keyboardEvent),
            mock.patch.object(
                web_script.cthulhu_state,
                "lastNonModifierKeyEvent",
                nonModifierEvent,
            ),
            mock.patch.object(web_script.AXUtilities, "is_editable", return_value=True),
        ):
            result = web_script.Script.onTextDeleted(testScript, event)

        self.assertTrue(result)
        testScript.utilities.clearContentCache.assert_called_once()
        testScript.utilities.textEventIsDueToDeletion.assert_not_called()
        testScript.utilities.textEventIsDueToInsertion.assert_not_called()
        testScript.utilities.getCaretContext.assert_not_called()

    def test_modified_typing_reason_keeps_caret_relevance_path(self):
        testScript = self._make_script()
        source = object()
        event = mock.Mock(type="object:text-changed:delete", source=source, any_data="x")
        testScript.utilities.getCaretContext.return_value = (source, 0)
        keyboardEvent = mock.Mock(spec=web_script.input_event.KeyboardEvent)
        nonModifierEvent = mock.Mock(modifiers=Atspi.ModifierType.ALT)
        nonModifierEvent.is_printable_key.return_value = True

        with (
            mock.patch.object(
                AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.TYPING,
            ),
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", source),
            mock.patch.object(web_script.cthulhu_state, "lastInputEvent", keyboardEvent),
            mock.patch.object(
                web_script.cthulhu_state,
                "lastNonModifierKeyEvent",
                nonModifierEvent,
            ),
            mock.patch.object(web_script.AXUtilities, "is_editable", return_value=True),
        ):
            result = web_script.Script.onTextDeleted(testScript, event)

        self.assertFalse(result)
        testScript.utilities.getCaretContext.assert_called_once_with(getZombieReplicant=False)

    def test_typing_reason_from_non_focus_source_continues(self):
        testScript = self._make_script()
        source = object()
        event = mock.Mock(type="object:text-changed:delete", source=source, any_data="x")
        testScript.utilities.getCaretContext.return_value = (source, 0)

        with (
            mock.patch.object(
                AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.TYPING,
            ),
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", object()),
            mock.patch.object(web_script.AXUtilities, "is_editable", return_value=True),
        ):
            result = web_script.Script.onTextDeleted(testScript, event)

        self.assertFalse(result)
        testScript.utilities.textEventIsDueToDeletion.assert_not_called()
        testScript.utilities.textEventIsDueToInsertion.assert_not_called()
        testScript.utilities.getCaretContext.assert_called_once_with(getZombieReplicant=False)

    def test_unknown_reason_preserves_zombie_caret_context_recovery(self):
        testScript = self._make_script()
        source = object()
        zombie = object()
        replacement = object()
        document = object()
        event = mock.Mock(type="object:text-changed:delete", source=source, any_data="x")
        testScript.utilities.isZombie.side_effect = lambda obj: obj is zombie
        testScript.utilities.getCaretContext.side_effect = ((zombie, 2), (replacement, 3))
        testScript.utilities.getDocumentForObject.return_value = document

        with (
            mock.patch.object(
                AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.UNKNOWN,
            ),
            mock.patch.object(web_script.AXObject, "find_ancestor", return_value=source),
            mock.patch.object(web_script.AXUtilities, "is_editable", return_value=True),
            mock.patch.object(web_script.cthulhu, "setLocusOfFocus") as setLocusOfFocus,
        ):
            result = web_script.Script.onTextDeleted(testScript, event)

        self.assertFalse(result)
        testScript.utilities.clearContentCache.assert_called_once()
        testScript.utilities.textEventIsDueToDeletion.assert_not_called()
        testScript.utilities.textEventIsDueToInsertion.assert_not_called()
        self.assertEqual(
            testScript.utilities.getCaretContext.call_args_list,
            [
                mock.call(getZombieReplicant=False),
                mock.call(getZombieReplicant=True),
            ],
        )
        setLocusOfFocus.assert_called_once_with(event, replacement, notifyScript=False)
        testScript.structuralNavigation.clearCache.assert_called_once_with(document)


class WebDescriptionChangeRegressionTests(unittest.TestCase):
    def _make_script(self):
        testScript = web_script.Script.__new__(web_script.Script)
        testScript.pointOfReference = {}
        testScript.utilities = mock.Mock()
        testScript.utilities.eventIsBrowserUINoise.return_value = False
        testScript.utilities.inDocumentContent.return_value = True
        testScript.utilities.stringsAreRedundant.side_effect = (
            lambda first, second: first == second
        )
        testScript.presentMessage = mock.Mock()
        return testScript

    def test_document_description_change_matching_name_is_ignored(self):
        testScript = self._make_script()
        source = object()
        event = mock.Mock(source=source, any_data="More")

        with (
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", source),
            mock.patch.object(web_script.AXObject, "get_name", return_value="More"),
        ):
            result = web_script.Script.onDescriptionChanged(testScript, event)

        self.assertTrue(result)
        testScript.presentMessage.assert_not_called()

    def test_document_description_change_appends_to_focus_presentation(self):
        testScript = self._make_script()
        source = object()
        event = mock.Mock(source=source, any_data="Helpful tooltip")

        with (
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", source),
            mock.patch.object(web_script.AXObject, "get_name", return_value="Button"),
        ):
            result = web_script.Script.onDescriptionChanged(testScript, event)

        self.assertTrue(result)
        testScript.presentMessage.assert_called_once_with("Helpful tooltip")


class WebDynamicContentRecoveryRegressionTests(unittest.TestCase):
    def _make_dynamic_script(self):
        testScript = web_script.Script.__new__(web_script.Script)
        testScript._loadingDocumentContent = False
        testScript._lastCommandWasCaretNav = False
        testScript._lastCommandWasStructNav = False
        testScript._lastMouseButtonContext = (None, -1)
        testScript.lastMouseRoutingTime = 0
        testScript.utilities = mock.Mock()
        testScript.utilities.eventIsBrowserUINoise.return_value = False
        testScript.utilities.isLiveRegion.return_value = False
        testScript.utilities.getTopLevelDocumentForObject.return_value = "document"
        testScript.utilities.isZombie.return_value = False
        testScript.utilities.handleEventFromContextReplicant.return_value = False
        testScript.utilities.handleEventForRemovedChild.return_value = False
        testScript.utilities.inDocumentContent.return_value = True
        testScript.refreshKeyGrabs = mock.Mock()
        return testScript

    def test_children_added_to_live_focus_preserves_caret_context(self):
        testScript = self._make_dynamic_script()
        focus = object()
        event = mock.Mock(source=focus, any_data=object())

        with (
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", focus),
            mock.patch.object(web_script.AXObject, "is_dead", return_value=False),
            mock.patch.object(web_script.AXUtilities, "is_busy", return_value=False),
            mock.patch.object(web_script.AXUtilities, "is_alert", return_value=False),
        ):
            result = web_script.Script.onChildrenAdded(testScript, event)

        self.assertFalse(result)
        testScript.utilities.dumpCache.assert_called_once_with(
            "document",
            preserveContext=True,
        )

    def test_children_removed_from_live_focus_preserves_caret_context(self):
        testScript = self._make_dynamic_script()
        focus = object()
        event = mock.Mock(source=focus, any_data=object())

        with (
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", focus),
            mock.patch.object(web_script.AXObject, "is_dead", return_value=False),
        ):
            result = web_script.Script.onChildrenRemoved(testScript, event)

        self.assertFalse(result)
        testScript.utilities.dumpCache.assert_called_once_with(
            "document",
            preserveContext=True,
        )

    def test_focused_event_source_becomes_context_when_search_fails(self):
        testScript = self._make_dynamic_script()
        source = object()
        oldFocus = object()
        event = mock.Mock(detail1=1, source=source)
        testScript._lastCommandWasCaretNav = True
        testScript.utilities.getDocumentForObject.return_value = "document"
        testScript.utilities.isWebAppDescendant.return_value = False
        testScript.utilities.handleEventFromContextReplicant.return_value = False
        testScript.utilities.getCaretContext.return_value = (None, -1)
        testScript.utilities.searchForCaretContext.return_value = (None, -1)
        testScript.utilities.inFindContainer.return_value = False

        with (
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", oldFocus),
            mock.patch.object(web_script.AXUtilities, "is_editable", return_value=False),
            mock.patch.object(web_script.AXUtilities, "is_dialog_or_alert", return_value=False),
            mock.patch.object(web_script.AXUtilities, "is_focusable", return_value=True),
            mock.patch.object(web_script.AXUtilities, "is_focused", return_value=True),
            mock.patch.object(web_script.cthulhu, "setLocusOfFocus") as setLocusOfFocus,
        ):
            result = web_script.Script.onFocusedChanged(testScript, event)

        self.assertTrue(result)
        setLocusOfFocus.assert_called_once_with(event, source, False)
        testScript.utilities.setCaretContext.assert_called_once_with(source, 0)

    def test_focused_link_replaces_stale_section_context_after_caret_nav(self):
        testScript = self._make_dynamic_script()
        document = object()
        section = object()
        link = object()
        event = mock.Mock(detail1=1, source=link)
        testScript._lastCommandWasCaretNav = True
        testScript.utilities.getDocumentForObject.return_value = document
        testScript.utilities.isWebAppDescendant.return_value = False
        testScript.utilities.handleEventFromContextReplicant.return_value = False
        testScript.utilities.getCaretContext.return_value = (section, 4)
        testScript.utilities.isLink.side_effect = lambda obj: obj is link

        with (
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", section),
            mock.patch.object(web_script.AXUtilities, "is_editable", return_value=False),
            mock.patch.object(web_script.AXUtilities, "is_dialog_or_alert", return_value=False),
            mock.patch.object(web_script.AXUtilities, "is_focusable", return_value=True),
            mock.patch.object(web_script.AXUtilities, "is_focused", return_value=True),
            mock.patch.object(web_script.AXUtilities, "is_section", side_effect=lambda obj: obj is section),
            mock.patch.object(web_script.cthulhu, "setLocusOfFocus") as setLocusOfFocus,
        ):
            result = web_script.Script.onFocusedChanged(testScript, event)

        self.assertTrue(result)
        setLocusOfFocus.assert_called_once_with(event, link, False)
        testScript.utilities.setCaretContext.assert_called_once_with(link, 0)
        testScript.utilities.searchForCaretContext.assert_not_called()
    def test_browse_mode_sticky_blocks_web_app_descendant_focus_claim(self):
        testScript = self._make_dynamic_script()
        source = object()
        event = mock.Mock(detail1=1, source=source)
        testScript._browseModeIsSticky = True
        testScript.utilities.getDocumentForObject.return_value = "document"
        testScript.utilities.isWebAppDescendant.return_value = True

        with (
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", object()),
            mock.patch.object(web_script.cthulhu, "setLocusOfFocus") as setLocusOfFocus,
        ):
            result = web_script.Script.onFocusedChanged(testScript, event)

        self.assertTrue(result)
        setLocusOfFocus.assert_not_called()


class WebContextReplicantRegressionTests(unittest.TestCase):
    def test_same_object_replicant_can_recover_before_old_focus_is_dead(self):
        utilities = web_script_utilities.Utilities.__new__(web_script_utilities.Utilities)
        document = object()
        parent = object()
        oldFocus = object()
        replicant = object()
        event = mock.Mock()
        utilities._caretContexts = {hash(parent): (oldFocus, 0)}
        utilities.getCaretContextPathRoleAndName = mock.Mock(
            return_value=([1, 2, 3], "button", "storm, microphone on")
        )
        utilities.documentFrame = mock.Mock(return_value=document)
        utilities.isSameObject = mock.Mock(return_value=True)
        utilities.setCaretContext = mock.Mock()

        with (
            mock.patch.object(web_script_utilities.cthulhu_state, "locusOfFocus", oldFocus),
            mock.patch.object(web_script_utilities.AXObject, "is_dead", return_value=False),
            mock.patch.object(web_script_utilities.AXObject, "get_path", return_value=[1, 2, 3]),
            mock.patch.object(web_script_utilities.AXObject, "get_role", return_value="button"),
            mock.patch.object(web_script_utilities.AXObject, "get_name", return_value="storm, microphone on"),
            mock.patch.object(web_script_utilities.AXObject, "get_parent", return_value=parent),
            mock.patch.object(web_script_utilities.cthulhu, "setLocusOfFocus") as setLocusOfFocus,
        ):
            result = web_script_utilities.Utilities.handleEventFromContextReplicant(
                utilities,
                event,
                replicant,
            )

        self.assertTrue(result)
        setLocusOfFocus.assert_called_once_with(event, replicant, False)
        utilities.setCaretContext.assert_called_once_with(replicant, 0, document)


if __name__ == "__main__":
    unittest.main()


class WebSelectionRegressionTests(unittest.TestCase):
    def _make_script(self):
        testScript = web_script.Script.__new__(web_script.Script)
        testScript.pointOfReference = {}
        testScript.utilities = mock.Mock()
        testScript.utilities.sanityCheckActiveWindow = mock.Mock()
        testScript.utilities.isZombie.return_value = False
        testScript.utilities.eventIsBrowserUINoise.return_value = False
        testScript.utilities.eventIsBrowserUIAutocompleteNoise.return_value = False
        testScript.utilities.lastInputEventWasTab.return_value = False
        testScript.utilities.inFindContainer.return_value = False
        testScript.utilities.eventIsFromLocusOfFocusDocument.return_value = True
        testScript.utilities.textEventIsDueToInsertion.return_value = False
        testScript.utilities.textEventIsDueToDeletion.return_value = False
        testScript.utilities.isItemForEditableComboBox.return_value = False
        testScript.utilities.eventIsAutocompleteNoise.return_value = False
        testScript.utilities.eventIsSpinnerNoise.return_value = False
        testScript.utilities.caretMovedOutsideActiveGrid.return_value = False
        testScript.utilities.treatEventAsSpinnerValueChange.return_value = False
        testScript.utilities.queryNonEmptyText.return_value = "Darkest Dungeon"
        testScript.utilities.lastInputEventWasCaretNavWithSelection.return_value = True
        testScript.utilities.getCharacterContentsAtOffset.return_value = [[None, 0, 1, "D"]]
        testScript.utilities.pathComparison.return_value = -1
        testScript.updateBraille = mock.Mock()
        testScript.speakContents = mock.Mock()
        testScript.speakMessage = mock.Mock()
        testScript._lastCommandWasCaretNav = True
        testScript._lastCommandWasStructNav = False
        testScript._lastCommandWasMouseButton = False
        testScript._lastMouseButtonContext = (None, -1)
        testScript._inFocusMode = False
        testScript._focusModeIsSticky = False
        testScript._browseModeIsSticky = False
        return testScript

    def test_broken_web_caret_selection_synthesizes_selection_from_caret_context(self):
        testScript = self._make_script()
        document = object()
        section = object()
        event = mock.Mock(
            type="object:text-caret-moved",
            source=section,
            detail1=-1,
        )
        manager = mock.Mock()
        manager.last_event_was_forward_caret_selection.return_value = True
        manager.last_event_was_backward_caret_selection.return_value = False

        testScript.utilities.getTopLevelDocumentForObject.return_value = document
        testScript.utilities.getCaretContext.return_value = (section, 0)
        testScript.utilities.nextContext.return_value = (section, 1)
        testScript.utilities.getCharacterContentsAtOffset.return_value = [[section, 0, 1, "D"]]

        with (
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", section),
            mock.patch.object(web_script.input_event_manager, "get_manager", return_value=manager),
            mock.patch.object(web_script.cthulhu, "setLocusOfFocus") as setLocusOfFocus,
        ):
            result = web_script.Script.onCaretMoved(testScript, event)

        self.assertTrue(result)
        testScript.utilities.setCaretContext.assert_called_once_with(section, 1, document)
        setLocusOfFocus.assert_called_once_with(event, section, False, True)
        testScript.speakContents.assert_called_once_with([[section, 0, 1, "D"]])
        testScript.speakMessage.assert_called_once_with(messages.TEXT_SELECTED)
        self.assertEqual(
            testScript.pointOfReference["syntheticWebSelection"]["string"],
            "D",
        )

    def test_broken_web_text_selection_event_synthesizes_selection_from_event_source(self):
        testScript = self._make_script()
        document = object()
        anchor = object()
        link = object()
        event = mock.Mock(source=link)

        testScript.utilities.getTopLevelDocumentForObject.return_value = document
        testScript.utilities.getCaretContext.return_value = (anchor, 0)
        testScript.utilities.nextContext.side_effect = [(anchor, 0)]
        testScript.utilities.getCharacterContentsAtOffset.side_effect = (
            lambda obj, _offset: [[link, 0, 1, "S"]] if obj is link else []
        )
        testScript.utilities.textEventIsForNonNavigableTextObject.return_value = False
        testScript.utilities.isContentEditableWithEmbeddedObjects.return_value = False
        testScript._compareCaretContexts = mock.Mock(return_value=1)

        with (
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", anchor),
            mock.patch.object(
                web_script.AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.SELECTION_BY_CHARACTER,
            ),
            mock.patch.object(web_script.AXText, "get_caret_offset", return_value=0),
            mock.patch.object(web_script.AXText, "get_selected_ranges", return_value=[]),
            mock.patch.object(web_script.AXText, "get_substring", return_value="S"),
            mock.patch.object(web_script.cthulhu, "setLocusOfFocus") as setLocusOfFocus,
        ):
            result = web_script.Script.onTextSelectionChanged(testScript, event)

        self.assertTrue(result)
        testScript.utilities.setCaretContext.assert_called_once_with(link, 0, document)
        setLocusOfFocus.assert_called_once_with(event, link, False, True)
        testScript.speakContents.assert_called_once_with([[link, 0, 1, "S"]])
        testScript.speakMessage.assert_called_once_with(messages.TEXT_SELECTED)
        self.assertEqual(
            testScript.pointOfReference["syntheticWebSelection"]["string"],
            "S",
        )

    def test_selection_reason_owns_synthetic_selection_recovery(self):
        testScript = self._make_script()
        event = mock.Mock(source=object())
        testScript.utilities.textEventIsForNonNavigableTextObject.return_value = False
        testScript.utilities.lastInputEventWasCaretNavWithSelection.return_value = False
        testScript.utilities.isContentEditableWithEmbeddedObjects.return_value = False
        testScript._presentSyntheticCaretSelection = mock.Mock(return_value=True)
        testScript.utilities.getTopLevelDocumentForObject.return_value = object()
        testScript.utilities.getCaretContext.return_value = (object(), 0)

        with (
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", object()),
            mock.patch.object(
                web_script.AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.SELECTION_BY_CHARACTER,
            ) as getReason,
            mock.patch.object(web_script.AXText, "get_selected_ranges", return_value=[]),
            mock.patch.object(web_script.AXText, "get_caret_offset", return_value=0),
            mock.patch.object(web_script.AXText, "get_substring", return_value="x"),
            mock.patch.object(web_script.AXUtilities, "is_text_input", return_value=False),
        ):
            result = web_script.Script.onTextSelectionChanged(testScript, event)

        self.assertTrue(result)
        getReason.assert_called_once_with(event)
        testScript._presentSyntheticCaretSelection.assert_called_once()

    def test_navigation_reason_does_not_claim_synthetic_selection_recovery(self):
        testScript = self._make_script()
        event = mock.Mock(source=object())
        testScript.utilities.textEventIsForNonNavigableTextObject.return_value = False
        testScript.utilities.lastInputEventWasCaretNavWithSelection.return_value = True
        testScript.utilities.isContentEditableWithEmbeddedObjects.return_value = False
        testScript._presentSyntheticCaretSelection = mock.Mock(return_value=True)
        testScript.utilities.getTopLevelDocumentForObject.return_value = object()
        testScript.utilities.getCaretContext.return_value = (object(), 0)

        with (
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", object()),
            mock.patch.object(
                web_script.AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.NAVIGATION_BY_CHARACTER,
            ) as getReason,
            mock.patch.object(web_script.AXText, "get_selected_ranges", return_value=[]),
            mock.patch.object(web_script.AXText, "get_caret_offset", return_value=0),
            mock.patch.object(web_script.AXText, "get_substring", return_value="x"),
            mock.patch.object(web_script.AXUtilities, "is_text_input", return_value=False),
        ):
            result = web_script.Script.onTextSelectionChanged(testScript, event)

        self.assertFalse(result)
        getReason.assert_called_once_with(event)
        testScript._presentSyntheticCaretSelection.assert_not_called()

    def test_search_reason_preserves_focus_outside_document_suppression(self):
        testScript = self._make_script()
        source = object()
        focus = object()
        event = mock.Mock(source=source)
        testScript.utilities.inDocumentContent.side_effect = lambda obj: obj is source

        with (
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", focus),
            mock.patch.object(
                web_script.AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.SEARCH_PRESENTABLE,
            ) as getReason,
        ):
            result = web_script.Script.onTextSelectionChanged(testScript, event)

        self.assertTrue(result)
        getReason.assert_called_once_with(event)

    def test_editing_reason_preserves_default_selection_owner(self):
        testScript = self._make_script()
        source = object()
        event = mock.Mock(source=source)
        testScript.utilities.textEventIsForNonNavigableTextObject.return_value = False
        testScript.utilities.lastInputEventWasCaretNavWithSelection.return_value = False
        testScript.utilities.isContentEditableWithEmbeddedObjects.return_value = False

        with (
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", source),
            mock.patch.object(
                web_script.AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.PASTE,
            ) as getReason,
            mock.patch.object(web_script.AXText, "get_caret_offset", return_value=0),
            mock.patch.object(web_script.AXText, "get_substring", return_value="x"),
            mock.patch.object(web_script.AXUtilities, "is_text_input", return_value=False),
        ):
            result = web_script.Script.onTextSelectionChanged(testScript, event)

        self.assertFalse(result)
        getReason.assert_called_once_with(event)

    def test_autocomplete_noise_still_precedes_reason_specific_ownership(self):
        testScript = self._make_script()
        event = mock.Mock(source=object())
        testScript.utilities.eventIsAutocompleteNoise.return_value = True

        with (
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", object()),
            mock.patch.object(
                web_script.AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.SELECTION_BY_WORD,
            ) as getReason,
        ):
            result = web_script.Script.onTextSelectionChanged(testScript, event)

        self.assertTrue(result)
        getReason.assert_called_once_with(event)
        testScript.utilities.lastInputEventWasCaretNavWithSelection.assert_not_called()

    def test_spinner_noise_still_precedes_reason_specific_ownership(self):
        testScript = self._make_script()
        event = mock.Mock(source=object())
        testScript.utilities.eventIsSpinnerNoise.return_value = True

        with (
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", object()),
            mock.patch.object(
                web_script.AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.SPIN_BUTTON_VALUE_CHANGE,
            ) as getReason,
        ):
            result = web_script.Script.onTextSelectionChanged(testScript, event)

        self.assertTrue(result)
        getReason.assert_called_once_with(event)
        testScript.utilities.lastInputEventWasCaretNavWithSelection.assert_not_called()

    def test_non_navigable_text_still_suppresses_selection_reason(self):
        testScript = self._make_script()
        event = mock.Mock(source=object())
        testScript.utilities.textEventIsForNonNavigableTextObject.return_value = True

        with (
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", object()),
            mock.patch.object(
                web_script.AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.SELECTION_BY_LINE,
            ) as getReason,
        ):
            result = web_script.Script.onTextSelectionChanged(testScript, event)

        self.assertTrue(result)
        getReason.assert_called_once_with(event)
        testScript.utilities.lastInputEventWasCaretNavWithSelection.assert_not_called()

    def test_selection_reason_at_embedded_object_offset_defers_to_default(self):
        testScript = self._make_script()
        source = object()
        event = mock.Mock(source=source)
        testScript.utilities.textEventIsForNonNavigableTextObject.return_value = False
        testScript.utilities.lastInputEventWasCaretNavWithSelection.return_value = False
        testScript.utilities.isContentEditableWithEmbeddedObjects.return_value = False

        with (
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", source),
            mock.patch.object(
                web_script.AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.SELECTION_BY_WORD,
            ),
            mock.patch.object(web_script.AXText, "get_selected_ranges", return_value=[(0, 1)]),
            mock.patch.object(web_script.AXText, "get_caret_offset", return_value=0),
            mock.patch.object(
                web_script.AXText,
                "get_substring",
                return_value=web_script.Script.EMBEDDED_OBJECT_CHARACTER,
            ),
            mock.patch.object(web_script.AXUtilities, "is_text_input", return_value=False),
        ):
            result = web_script.Script.onTextSelectionChanged(testScript, event)

        self.assertFalse(result)
        testScript.utilities.lastInputEventWasCaretNavWithSelection.assert_not_called()

    def test_contenteditable_embedded_objects_still_defer_to_default(self):
        testScript = self._make_script()
        source = object()
        event = mock.Mock(source=source)
        testScript.utilities.textEventIsForNonNavigableTextObject.return_value = False
        testScript.utilities.lastInputEventWasCaretNavWithSelection.return_value = False
        testScript.utilities.isContentEditableWithEmbeddedObjects.return_value = True

        with (
            mock.patch.object(web_script.cthulhu_state, "locusOfFocus", source),
            mock.patch.object(
                web_script.AXUtilitiesEvent,
                "get_text_event_reason",
                return_value=TextEventReason.TYPING,
            ) as getReason,
            mock.patch.object(web_script.AXUtilities, "is_text_input", return_value=False),
        ):
            result = web_script.Script.onTextSelectionChanged(testScript, event)

        self.assertFalse(result)
        getReason.assert_called_once_with(event)

    def test_web_utilities_all_selected_text_falls_back_to_synthetic_selection(self):
        testScript = mock.Mock(pointOfReference={})
        utilities = web_script_utilities.Utilities.__new__(web_script_utilities.Utilities)
        utilities._script = testScript
        document = object()
        obj = object()
        testScript.pointOfReference["syntheticWebSelection"] = {
            "document": document,
            "string": "Dark",
        }

        with (
            mock.patch.object(
                web_script_utilities.script_utilities.Utilities,
                "allSelectedText",
                return_value=["", 0, 0],
            ),
            mock.patch.object(utilities, "inDocumentContent", return_value=True),
            mock.patch.object(utilities, "getTopLevelDocumentForObject", return_value=document),
        ):
            result = web_script_utilities.Utilities.allSelectedText(utilities, obj)

        self.assertEqual(result, ["Dark", 0, 4])


class WebContentCacheRegressionTests(unittest.TestCase):
    def test_clear_cached_objects_clears_current_line_contents(self):
        utilities = web_script_utilities.Utilities.__new__(web_script_utilities.Utilities)
        utilities._currentObjectContents = ["object"]
        utilities._currentSentenceContents = ["sentence"]
        utilities._currentLineContents = ["line"]
        utilities._currentWordContents = ["word"]
        utilities._currentCharacterContents = ["character"]
        utilities._currentTextAttrs = {"attrs": True}
        utilities._cleanupContexts = mock.Mock()

        web_script_utilities.Utilities.clearCachedObjects(utilities)

        self.assertIsNone(utilities._currentObjectContents)
        self.assertIsNone(utilities._currentSentenceContents)
        self.assertIsNone(utilities._currentLineContents)
        self.assertIsNone(utilities._currentWordContents)
        self.assertIsNone(utilities._currentCharacterContents)
        self.assertEqual(utilities._currentTextAttrs, {})
        utilities._cleanupContexts.assert_called_once_with()


class WebSkipSpaceCaretNavigationRegressionTests(unittest.TestCase):
    def _make_utilities(self):
        utilities = web_script_utilities.Utilities.__new__(web_script_utilities.Utilities)
        utilities.getCaretContext = mock.Mock(return_value=(None, -1))
        utilities.treatAsTextObject = mock.Mock(return_value=True)
        return utilities

    def test_next_context_does_not_skip_named_whole_object_as_space(self):
        utilities = self._make_utilities()
        start = object()
        wholeObject = object()
        after = object()
        utilities.treatAsTextObject.return_value = False
        utilities.findNextCaretInOrder = mock.Mock(
            side_effect=[(wholeObject, 0), (after, 0)]
        )

        with mock.patch.object(
            web_script_utilities.AXText,
            "get_character_at_offset",
            return_value=(" ", 0, 1),
        ) as getCharacter:
            result = web_script_utilities.Utilities.nextContext(
                utilities,
                start,
                0,
                skipSpace=True,
            )

        self.assertEqual(result, (wholeObject, 0))
        utilities.treatAsTextObject.assert_called_once_with(wholeObject)
        getCharacter.assert_not_called()
        utilities.findNextCaretInOrder.assert_called_once_with(start, 0)

    def test_previous_context_does_not_skip_named_whole_object_as_space(self):
        utilities = self._make_utilities()
        start = object()
        wholeObject = object()
        before = object()
        utilities.treatAsTextObject.return_value = False
        utilities.findPreviousCaretInOrder = mock.Mock(
            side_effect=[(wholeObject, 0), (before, 0)]
        )

        with mock.patch.object(
            web_script_utilities.AXText,
            "get_character_at_offset",
            return_value=(" ", 0, 1),
        ) as getCharacter:
            result = web_script_utilities.Utilities.previousContext(
                utilities,
                start,
                0,
                skipSpace=True,
            )

        self.assertEqual(result, (wholeObject, 0))
        utilities.treatAsTextObject.assert_called_once_with(wholeObject)
        getCharacter.assert_not_called()
        utilities.findPreviousCaretInOrder.assert_called_once_with(start, 0)

    def test_next_context_breaks_skip_space_cycles(self):
        utilities = self._make_utilities()
        start = object()
        first = object()
        second = object()
        utilities.findNextCaretInOrder = mock.Mock(
            side_effect=[(first, 0), (second, 0), (first, 0)]
        )

        with mock.patch.object(
            web_script_utilities.AXText,
            "get_character_at_offset",
            return_value=(" ", 0, 1),
        ):
            result = web_script_utilities.Utilities.nextContext(
                utilities,
                start,
                0,
                skipSpace=True,
            )

        self.assertEqual(result, (first, 0))
        self.assertEqual(utilities.findNextCaretInOrder.call_args_list, [
            mock.call(start, 0),
            mock.call(first, 0),
            mock.call(second, 0),
        ])

    def test_previous_context_breaks_skip_space_cycles(self):
        utilities = self._make_utilities()
        start = object()
        first = object()
        second = object()
        utilities.findPreviousCaretInOrder = mock.Mock(
            side_effect=[(first, 0), (second, 0), (first, 0)]
        )

        with mock.patch.object(
            web_script_utilities.AXText,
            "get_character_at_offset",
            return_value=(" ", 0, 1),
        ):
            result = web_script_utilities.Utilities.previousContext(
                utilities,
                start,
                0,
                skipSpace=True,
            )

        self.assertEqual(result, (first, 0))
        self.assertEqual(utilities.findPreviousCaretInOrder.call_args_list, [
            mock.call(start, 0),
            mock.call(first, 0),
            mock.call(second, 0),
        ])


class WebSplitLinkLineNavigationRegressionTests(unittest.TestCase):
    def _make_utilities(self, link):
        utilities = web_script_utilities.Utilities.__new__(web_script_utilities.Utilities)
        utilities.isZombie = mock.Mock(return_value=False)
        utilities.getMathAncestor = mock.Mock(return_value=None)
        utilities.isLink = mock.Mock(side_effect=lambda obj: obj is link)
        utilities.clearCachedObjects = mock.Mock()
        return utilities

    def test_next_line_uses_non_layout_contents_for_split_link(self):
        link = object()
        utilities = self._make_utilities(link)
        currentLine = [[link, 0, 20, "https://stormux.org/"]]
        nextLine = [[link, 20, 29, "downloads"]]
        utilities.nextContext = mock.Mock(return_value=(link, 20))
        utilities.getLineContentsAtOffset = mock.Mock(side_effect=[currentLine, nextLine])

        manager = mock.Mock()
        manager.get_speak_blank_lines.return_value = False
        with mock.patch.object(
            web_script_utilities.speech_and_verbosity_manager,
            "getManager",
            return_value=manager,
        ):
            result = web_script_utilities.Utilities.getNextLineContents(utilities, link, 0)

        self.assertEqual(result, nextLine)
        utilities.nextContext.assert_called_once_with(link, 19, True)
        self.assertEqual(
            utilities.getLineContentsAtOffset.call_args_list,
            [
                mock.call(link, 0, None, True),
                mock.call(link, 20, layoutMode=False, useCache=False),
            ],
        )

    def test_previous_line_uses_non_layout_contents_for_split_link(self):
        link = object()
        utilities = self._make_utilities(link)
        previousLine = [[link, 0, 20, "https://stormux.org/"]]
        currentLine = [[link, 20, 29, "downloads"]]
        utilities.previousContext = mock.Mock(return_value=(link, 19))
        utilities.getLineContentsAtOffset = mock.Mock(side_effect=[currentLine, previousLine])

        manager = mock.Mock()
        manager.get_speak_blank_lines.return_value = False
        with mock.patch.object(
            web_script_utilities.speech_and_verbosity_manager,
            "getManager",
            return_value=manager,
        ):
            result = web_script_utilities.Utilities.getPreviousLineContents(utilities, link, 20)

        self.assertEqual(result, previousLine)
        utilities.previousContext.assert_called_once_with(link, 20, True)
        self.assertEqual(
            utilities.getLineContentsAtOffset.call_args_list,
            [
                mock.call(link, 20, None, True),
                mock.call(link, 19, layoutMode=False, useCache=False),
            ],
        )

    def test_current_line_on_wrapped_link_continuation_does_not_expand_to_parent(self):
        link = object()
        utilities = self._make_utilities(link)
        utilities._currentLineContents = None
        utilities._debugContentsInfo = mock.Mock()
        utilities.findObjectInContents = mock.Mock(return_value=-1)
        utilities.treatAsEndOfLine = mock.Mock(return_value=False)
        utilities.getExtents = mock.Mock(return_value=[321, 763, 86, 19])
        utilities.isInlineListDescendant = mock.Mock(return_value=False)
        utilities._getContentsForObj = mock.Mock(
            return_value=[[link, 20, 29, "downloads"]]
        )
        utilities.getDocumentForObject = mock.Mock()

        with (
            mock.patch.object(web_script_utilities.AXObject, "is_dead", return_value=False),
            mock.patch.object(web_script_utilities.AXObject, "find_ancestor", return_value=None),
            mock.patch.object(web_script_utilities.AXUtilities, "is_tool_bar", return_value=False),
            mock.patch.object(web_script_utilities.AXUtilities, "is_menu_bar", return_value=False),
        ):
            result = web_script_utilities.Utilities._getLineContentsAtOffset(
                utilities,
                link,
                23,
                layoutMode=True,
            )

        self.assertEqual(result, [[link, 20, 29, "downloads"]])
        utilities.getDocumentForObject.assert_not_called()
        utilities._debugContentsInfo.assert_called_once_with(
            link,
            23,
            [[link, 20, 29, "downloads"]],
            "Line (wrapped link)",
        )

    def test_next_line_after_split_link_uses_parent_line_after_embedded_marker(self):
        link = object()
        paragraph = object()
        utilities = self._make_utilities(link)
        currentLine = [[link, 20, 29, "downloads"]]
        paragraphLine = [[paragraph, 95, 191, "[OBJ]. On first boot"]]
        expectedLine = [[paragraph, 96, 191, ". On first boot"]]
        utilities.nextContext = mock.Mock(return_value=(paragraph, 96))
        utilities.getLineContentsAtOffset = mock.Mock(
            side_effect=[currentLine, paragraphLine]
        )
        utilities.getHyperlinkRange = mock.Mock(return_value=(95, 96))

        manager = mock.Mock()
        manager.get_speak_blank_lines.return_value = False
        with (
            mock.patch.object(
                web_script_utilities.speech_and_verbosity_manager,
                "getManager",
                return_value=manager,
            ),
            mock.patch.object(
                web_script_utilities.AXObject,
                "get_parent",
                return_value=paragraph,
            ),
            mock.patch.object(
                web_script_utilities.AXText,
                "get_character_at_offset",
                return_value=(utilities.EMBEDDED_OBJECT_CHARACTER, 95, 96),
            ),
            mock.patch.object(
                web_script_utilities.AXText,
                "get_substring",
                return_value=". On first boot",
            ),
        ):
            result = web_script_utilities.Utilities.getNextLineContents(
                utilities,
                link,
                23,
            )

        self.assertEqual(result, expectedLine)
        utilities.nextContext.assert_called_once_with(link, 28, True)
        self.assertEqual(
            utilities.getLineContentsAtOffset.call_args_list,
            [
                mock.call(link, 23, None, True),
                mock.call(paragraph, 96, layoutMode=False, useCache=False),
            ],
        )


class WebGeckoBrokenTextRecoveryRegressionTests(unittest.TestCase):
    def test_gecko_limits_broken_text_recovery_to_sentences(self):
        utilities = gecko_script_utilities.Utilities.__new__(gecko_script_utilities.Utilities)
        utilities.isContentEditableWithEmbeddedObjects = mock.Mock(return_value=True)
        obj = object()

        self.assertTrue(
            gecko_script_utilities.Utilities._attemptBrokenTextRecovery(
                utilities,
                obj,
                boundary=Atspi.TextBoundaryType.SENTENCE_START,
            )
        )
        self.assertFalse(
            gecko_script_utilities.Utilities._attemptBrokenTextRecovery(
                utilities,
                obj,
                boundary=Atspi.TextBoundaryType.LINE_START,
            )
        )
        self.assertFalse(
            gecko_script_utilities.Utilities._attemptBrokenTextRecovery(
                utilities,
                obj,
                boundary=Atspi.TextBoundaryType.WORD_START,
            )
        )
