#!/usr/bin/env python3
#
# Copyright (c) 2025 Stormux
# Copyright (c) 2025 Igalia, S.L.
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

"""Enhanced speech settings management for D-Bus remote controller."""

__id__        = "$Id$"
__version__   = "$Revision$"
__date__      = "$Date$"
__copyright__ = "Copyright (c) 2025 Stormux"
__license__   = "LGPL"

from . import cthulhu_state
from . import debug
from . import dbus_service
from . import messages
from . import settings
from . import settings_manager

class SpeechDBusManager:
    """Enhanced speech settings for D-Bus remote control."""

    def __init__(self):
        """Initialize the speech D-Bus manager."""
        self._settings_manager = settings_manager.getManager()

    @dbus_service.getter
    def get_verbosity_level(self) -> str:
        """Returns the current speech verbosity level."""

        level = self._settings_manager.getSetting("speechVerbosityLevel")
        if level == settings.VERBOSITY_LEVEL_BRIEF:
            return "brief"
        else:
            return "verbose"

    @dbus_service.setter
    def set_verbosity_level(self, value: str) -> bool:
        """Sets the speech verbosity level."""

        if value.lower() == "brief":
            setting_value = settings.VERBOSITY_LEVEL_BRIEF
        elif value.lower() == "verbose":
            setting_value = settings.VERBOSITY_LEVEL_VERBOSE
        else:
            msg = f"SPEECH DBUS MANAGER: Invalid verbosity level: {value}"
            debug.printMessage(debug.LEVEL_WARNING, msg, True)
            return False

        msg = f"SPEECH DBUS MANAGER: Setting verbosity level to {value}."
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        self._settings_manager.setSetting("speechVerbosityLevel", setting_value)
        return True

    @dbus_service.getter
    def get_capitalization_style(self) -> str:
        """Returns the current capitalization style."""

        style = self._settings_manager.getSetting("capitalizationStyle")
        if style == settings.CAPITALIZATION_STYLE_NONE:
            return "none"
        elif style == settings.CAPITALIZATION_STYLE_SPELL:
            return "spell"
        elif style == settings.CAPITALIZATION_STYLE_ICON:
            return "icon"
        else:
            return "none"

    @dbus_service.setter
    def set_capitalization_style(self, value: str) -> bool:
        """Sets the capitalization style."""

        value_lower = value.lower()
        if value_lower == "none":
            setting_value = settings.CAPITALIZATION_STYLE_NONE
        elif value_lower == "spell":
            setting_value = settings.CAPITALIZATION_STYLE_SPELL
        elif value_lower == "icon":
            setting_value = settings.CAPITALIZATION_STYLE_ICON
        else:
            msg = f"SPEECH DBUS MANAGER: Invalid capitalization style: {value}"
            debug.printMessage(debug.LEVEL_WARNING, msg, True)
            return False

        msg = f"SPEECH DBUS MANAGER: Setting capitalization style to {value}."
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        self._settings_manager.setSetting("capitalizationStyle", setting_value)
        return True

    @dbus_service.getter
    def get_punctuation_level(self) -> str:
        """Returns the current punctuation level."""

        level = self._settings_manager.getSetting("verbalizePunctuationStyle")
        if level == settings.PUNCTUATION_STYLE_NONE:
            return "none"
        elif level == settings.PUNCTUATION_STYLE_SOME:
            return "some"
        elif level == settings.PUNCTUATION_STYLE_MOST:
            return "most"
        elif level == settings.PUNCTUATION_STYLE_ALL:
            return "all"
        else:
            return "some"

    @dbus_service.setter
    def set_punctuation_level(self, value: str) -> bool:
        """Sets the punctuation level."""

        value_lower = value.lower()
        if value_lower == "none":
            setting_value = settings.PUNCTUATION_STYLE_NONE
        elif value_lower == "some":
            setting_value = settings.PUNCTUATION_STYLE_SOME
        elif value_lower == "most":
            setting_value = settings.PUNCTUATION_STYLE_MOST
        elif value_lower == "all":
            setting_value = settings.PUNCTUATION_STYLE_ALL
        else:
            msg = f"SPEECH DBUS MANAGER: Invalid punctuation level: {value}"
            debug.printMessage(debug.LEVEL_WARNING, msg, True)
            return False

        msg = f"SPEECH DBUS MANAGER: Setting punctuation level to {value}."
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        self._settings_manager.setSetting("verbalizePunctuationStyle", setting_value)
        return True

    @dbus_service.getter
    def get_speak_numbers_as_digits(self) -> bool:
        """Returns whether numbers are spoken as digits."""

        return self._settings_manager.getSetting("speakNumbersAsDigits")

    @dbus_service.setter
    def set_speak_numbers_as_digits(self, value: bool) -> bool:
        """Sets whether numbers are spoken as digits."""

        msg = f"SPEECH DBUS MANAGER: Setting speak numbers as digits to {value}."
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        self._settings_manager.setSetting("speakNumbersAsDigits", value)
        return True

    @dbus_service.getter
    def get_speech_is_muted(self) -> bool:
        """Returns whether speech output is temporarily muted."""

        return self._settings_manager.getSetting("silenceSpeech")

    @dbus_service.setter
    def set_speech_is_muted(self, value: bool) -> bool:
        """Sets whether speech output is temporarily muted."""

        msg = f"SPEECH DBUS MANAGER: Setting speech muted to {value}."
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        self._settings_manager.setSetting("silenceSpeech", value)
        return True

    @dbus_service.getter
    def get_only_speak_displayed_text(self) -> bool:
        """Returns whether only displayed text should be spoken."""

        return self._settings_manager.getSetting("onlySpeakDisplayedText")

    @dbus_service.setter
    def set_only_speak_displayed_text(self, value: bool) -> bool:
        """Sets whether only displayed text should be spoken."""

        msg = f"SPEECH DBUS MANAGER: Setting only speak displayed text to {value}."
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        self._settings_manager.setSetting("onlySpeakDisplayedText", value)
        return True

    @dbus_service.getter
    def get_speak_indentation_and_justification(self) -> bool:
        """Returns whether speaking of indentation and justification is enabled."""

        return self._settings_manager.getSetting("enableSpeechIndentation")

    def _sync_indentation_presentation_mode(self, enable_speech):
        mode = self._settings_manager.getSetting("indentationPresentationMode") \
            or settings.indentationPresentationMode
        if enable_speech:
            if mode == settings.INDENTATION_PRESENTATION_OFF:
                mode = settings.INDENTATION_PRESENTATION_SPEECH
            elif mode == settings.INDENTATION_PRESENTATION_BEEPS:
                mode = settings.INDENTATION_PRESENTATION_SPEECH_AND_BEEPS
        else:
            if mode == settings.INDENTATION_PRESENTATION_SPEECH:
                mode = settings.INDENTATION_PRESENTATION_OFF
            elif mode == settings.INDENTATION_PRESENTATION_SPEECH_AND_BEEPS:
                mode = settings.INDENTATION_PRESENTATION_BEEPS

        self._settings_manager.setSetting("indentationPresentationMode", mode)

    @dbus_service.setter
    def set_speak_indentation_and_justification(self, value: bool) -> bool:
        """Sets whether speaking of indentation and justification is enabled."""

        msg = f"SPEECH DBUS MANAGER: Setting speak indentation and justification to {value}."
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        self._settings_manager.setSetting("enableSpeechIndentation", value)
        self._sync_indentation_presentation_mode(value)
        return True

    @dbus_service.command
    def toggle_speech(self, script=None, event=None):
        """Toggles speech on and off."""

        tokens = ["SPEECH DBUS MANAGER: toggle_speech. Script:", script, "Event:", event]
        debug.printTokens(debug.LEVEL_INFO, tokens, True)

        if script is not None:
            script.presentationInterrupt()

        if self.get_speech_is_muted():
            self.set_speech_is_muted(False)
            if script is not None:
                script.presentMessage(messages.SPEECH_ENABLED)
        elif not self._settings_manager.getSetting("enableSpeech"):
            self._settings_manager.setSetting("enableSpeech", True)
            if script is not None:
                script.presentMessage(messages.SPEECH_ENABLED)
        else:
            if script is not None:
                script.presentMessage(messages.SPEECH_DISABLED)
            self.set_speech_is_muted(True)

    @dbus_service.command
    def toggle_verbosity(self, script=None, event=None):
        """Toggles speech verbosity level between verbose and brief."""

        tokens = ["SPEECH DBUS MANAGER: toggle_verbosity. Script:", script, "Event:", event]
        debug.printTokens(debug.LEVEL_INFO, tokens, True)

        current_level = self._settings_manager.getSetting("speechVerbosityLevel")
        if current_level == settings.VERBOSITY_LEVEL_BRIEF:
            if script is not None:
                script.presentMessage(messages.SPEECH_VERBOSITY_VERBOSE)
            self._settings_manager.setSetting("speechVerbosityLevel", settings.VERBOSITY_LEVEL_VERBOSE)
        else:
            if script is not None:
                script.presentMessage(messages.SPEECH_VERBOSITY_BRIEF)
            self._settings_manager.setSetting("speechVerbosityLevel", settings.VERBOSITY_LEVEL_BRIEF)

    @dbus_service.command
    def change_number_style(self, script=None, event=None):
        """Changes spoken number style between digits and words."""

        tokens = ["SPEECH DBUS MANAGER: change_number_style. Script:", script, "Event:", event]
        debug.printTokens(debug.LEVEL_INFO, tokens, True)

        speak_digits = self.get_speak_numbers_as_digits()
        if speak_digits:
            brief = messages.NUMBER_STYLE_WORDS_BRIEF
            full = messages.NUMBER_STYLE_WORDS_FULL
        else:
            brief = messages.NUMBER_STYLE_DIGITS_BRIEF
            full = messages.NUMBER_STYLE_DIGITS_FULL

        self.set_speak_numbers_as_digits(not speak_digits)
        if script is not None:
            script.presentMessage(full, brief)

    @dbus_service.command
    def say_all(self, script=None, event=None):
        """Speaks the entire document or text, starting from the current position."""

        tokens = ["SPEECH DBUS MANAGER: say_all. Script:", script, "Event:", event]
        debug.printTokens(debug.LEVEL_INFO, tokens, True)

        # Use the current active script if not provided
        if script is None:
            script = cthulhu_state.activeScript

        if script is None:
            msg = "SPEECH DBUS MANAGER: No active script available for Say All"
            debug.printMessage(debug.LEVEL_WARNING, msg, True)
            return False

        # Call the script's Say All method
        try:
            script.sayAll(event, notify_user=False)
            return True
        except Exception as e:
            msg = f"SPEECH DBUS MANAGER: Error during Say All: {e}"
            debug.printMessage(debug.LEVEL_SEVERE, msg, True)
            return False

    # Key Echo Controls
    @dbus_service.getter
    def get_key_echo_enabled(self) -> bool:
        """Returns whether echo of key presses is enabled."""

        return self._settings_manager.getSetting("enableKeyEcho")

    @dbus_service.setter
    def set_key_echo_enabled(self, value: bool) -> bool:
        """Sets whether echo of key presses is enabled."""

        msg = f"SPEECH DBUS MANAGER: Setting enable key echo to {value}."
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        self._settings_manager.setSetting("enableKeyEcho", value)
        return True

    @dbus_service.getter
    def get_character_echo_enabled(self) -> bool:
        """Returns whether echo of inserted characters is enabled."""

        return self._settings_manager.getSetting("enableEchoByCharacter")

    @dbus_service.setter
    def set_character_echo_enabled(self, value: bool) -> bool:
        """Sets whether echo of inserted characters is enabled."""

        msg = f"SPEECH DBUS MANAGER: Setting enable character echo to {value}."
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        self._settings_manager.setSetting("enableEchoByCharacter", value)
        return True

    @dbus_service.getter
    def get_word_echo_enabled(self) -> bool:
        """Returns whether word echo is enabled."""

        return self._settings_manager.getSetting("enableEchoByWord")

    @dbus_service.setter
    def set_word_echo_enabled(self, value: bool) -> bool:
        """Sets whether word echo is enabled."""

        msg = f"SPEECH DBUS MANAGER: Setting enable word echo to {value}."
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        self._settings_manager.setSetting("enableEchoByWord", value)
        return True

    @dbus_service.getter
    def get_sentence_echo_enabled(self) -> bool:
        """Returns whether sentence echo is enabled."""

        return self._settings_manager.getSetting("enableEchoBySentence")

    @dbus_service.setter
    def set_sentence_echo_enabled(self, value: bool) -> bool:
        """Sets whether sentence echo is enabled."""

        msg = f"SPEECH DBUS MANAGER: Setting enable sentence echo to {value}."
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        self._settings_manager.setSetting("enableEchoBySentence", value)
        return True

    @dbus_service.getter
    def get_alphabetic_keys_enabled(self) -> bool:
        """Returns whether alphabetic keys will be echoed when key echo is enabled."""

        return self._settings_manager.getSetting("enableAlphabeticKeys")

    @dbus_service.setter
    def set_alphabetic_keys_enabled(self, value: bool) -> bool:
        """Sets whether alphabetic keys will be echoed when key echo is enabled."""

        msg = f"SPEECH DBUS MANAGER: Setting enable alphabetic keys to {value}."
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        self._settings_manager.setSetting("enableAlphabeticKeys", value)
        return True

    @dbus_service.getter
    def get_numeric_keys_enabled(self) -> bool:
        """Returns whether numeric keys will be echoed when key echo is enabled."""

        return self._settings_manager.getSetting("enableNumericKeys")

    @dbus_service.setter
    def set_numeric_keys_enabled(self, value: bool) -> bool:
        """Sets whether numeric keys will be echoed when key echo is enabled."""

        msg = f"SPEECH DBUS MANAGER: Setting enable numeric keys to {value}."
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        self._settings_manager.setSetting("enableNumericKeys", value)
        return True

    @dbus_service.getter
    def get_punctuation_keys_enabled(self) -> bool:
        """Returns whether punctuation keys will be echoed when key echo is enabled."""

        return self._settings_manager.getSetting("enablePunctuationKeys")

    @dbus_service.setter
    def set_punctuation_keys_enabled(self, value: bool) -> bool:
        """Sets whether punctuation keys will be echoed when key echo is enabled."""

        msg = f"SPEECH DBUS MANAGER: Setting enable punctuation keys to {value}."
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        self._settings_manager.setSetting("enablePunctuationKeys", value)
        return True

    @dbus_service.getter
    def get_space_enabled(self) -> bool:
        """Returns whether space key will be echoed when key echo is enabled."""

        return self._settings_manager.getSetting("enableSpace")

    @dbus_service.setter
    def set_space_enabled(self, value: bool) -> bool:
        """Sets whether space key will be echoed when key echo is enabled."""

        msg = f"SPEECH DBUS MANAGER: Setting enable space to {value}."
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        self._settings_manager.setSetting("enableSpace", value)
        return True

    @dbus_service.getter
    def get_modifier_keys_enabled(self) -> bool:
        """Returns whether modifier keys will be echoed when key echo is enabled."""

        return self._settings_manager.getSetting("enableModifierKeys")

    @dbus_service.setter
    def set_modifier_keys_enabled(self, value: bool) -> bool:
        """Sets whether modifier keys will be echoed when key echo is enabled."""

        msg = f"SPEECH DBUS MANAGER: Setting enable modifier keys to {value}."
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        self._settings_manager.setSetting("enableModifierKeys", value)
        return True

    @dbus_service.getter
    def get_function_keys_enabled(self) -> bool:
        """Returns whether function keys will be echoed when key echo is enabled."""

        return self._settings_manager.getSetting("enableFunctionKeys")

    @dbus_service.setter
    def set_function_keys_enabled(self, value: bool) -> bool:
        """Sets whether function keys will be echoed when key echo is enabled."""

        msg = f"SPEECH DBUS MANAGER: Setting enable function keys to {value}."
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        self._settings_manager.setSetting("enableFunctionKeys", value)
        return True

    @dbus_service.getter
    def get_action_keys_enabled(self) -> bool:
        """Returns whether action keys will be echoed when key echo is enabled."""

        return self._settings_manager.getSetting("enableActionKeys")

    @dbus_service.setter
    def set_action_keys_enabled(self, value: bool) -> bool:
        """Sets whether action keys will be echoed when key echo is enabled."""

        msg = f"SPEECH DBUS MANAGER: Setting enable action keys to {value}."
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        self._settings_manager.setSetting("enableActionKeys", value)
        return True

    @dbus_service.getter
    def get_navigation_keys_enabled(self) -> bool:
        """Returns whether navigation keys will be echoed when key echo is enabled."""

        return self._settings_manager.getSetting("enableNavigationKeys")

    @dbus_service.setter
    def set_navigation_keys_enabled(self, value: bool) -> bool:
        """Sets whether navigation keys will be echoed when key echo is enabled."""

        msg = f"SPEECH DBUS MANAGER: Setting enable navigation keys to {value}."
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        self._settings_manager.setSetting("enableNavigationKeys", value)
        return True

    @dbus_service.command
    def cycle_key_echo(self, script=None, event=None):
        """Cycle through the key echo levels."""

        tokens = ["SPEECH DBUS MANAGER: cycle_key_echo. Script:", script, "Event:", event]
        debug.printTokens(debug.LEVEL_INFO, tokens, True)

        # Get current settings
        key = self._settings_manager.getSetting("enableKeyEcho")
        word = self._settings_manager.getSetting("enableEchoByWord")
        sentence = self._settings_manager.getSetting("enableEchoBySentence")

        # Cycle through the combinations: none -> key -> word -> sentence -> all -> none
        if not key and not word and not sentence:
            # None -> Key only
            new_key, new_word, new_sentence = True, False, False
            brief = messages.KEY_ECHO_KEY_BRIEF
            full = messages.KEY_ECHO_KEY_FULL
        elif key and not word and not sentence:
            # Key -> Word
            new_key, new_word, new_sentence = False, True, False
            brief = messages.KEY_ECHO_WORD_BRIEF
            full = messages.KEY_ECHO_WORD_FULL
        elif not key and word and not sentence:
            # Word -> Sentence
            new_key, new_word, new_sentence = False, False, True
            brief = messages.KEY_ECHO_SENTENCE_BRIEF
            full = messages.KEY_ECHO_SENTENCE_FULL
        elif not key and not word and sentence:
            # Sentence -> All
            new_key, new_word, new_sentence = True, True, True
            brief = messages.KEY_ECHO_KEY_AND_WORD_BRIEF
            full = messages.KEY_ECHO_KEY_AND_WORD_FULL
        else:
            # All -> None
            new_key, new_word, new_sentence = False, False, False
            brief = messages.KEY_ECHO_NONE_BRIEF
            full = messages.KEY_ECHO_NONE_FULL

        # Apply new settings
        self._settings_manager.setSetting("enableKeyEcho", new_key)
        self._settings_manager.setSetting("enableEchoByWord", new_word)
        self._settings_manager.setSetting("enableEchoBySentence", new_sentence)

        if script is not None:
            script.presentMessage(full, brief)
