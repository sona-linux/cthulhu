#!/usr/bin/env python3
#
# Copyright (c) 2025 Stormux
#
# This library is free software; you can redistribute it and/or
# modify it under the terms of the GNU Lesser General Public
# License as published by the Free Software Foundation; either
# version 2.1 of the License, or (at your option) any later version.

"""IndentationAudio plugin for Cthulhu - Provides audio feedback for indentation level changes."""

import logging
import math
import re
from gi.repository import GLib, Gtk

from cthulhu.plugin import Plugin, cthulhu_hookimpl
from cthulhu import debug
from cthulhu import settings
from cthulhu import settings_manager
from cthulhu.ax_object import AXObject
from cthulhu.ax_utilities import AXUtilities
from cthulhu.ax_text import AXText

# Import Cthulhu's sound system
try:
    from cthulhu import sound
    from cthulhu.sound_generator import Tone
    SOUND_AVAILABLE = True
except ImportError as e:
    SOUND_AVAILABLE = False
    debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: Sound import failed: {e}", True)

logger = logging.getLogger(__name__)
_settingsManager = settings_manager.getManager()


class IndentationAudio(Plugin):
    """Plugin that provides audio cues for indentation level changes."""
    
    def __init__(self, *args, **kwargs):
        """Initialize the IndentationAudio plugin."""
        super().__init__(*args, **kwargs)
        self._enabled = True  # Start enabled by default
        self._last_indentation_data = {}  # Track per-object indentation
        self._event_listener_id = None
        self._kb_binding = None
        # Audio settings
        self._base_frequency = settings.indentationAudioBaseFrequency
        self._frequency_step = settings.indentationAudioStepFrequency
        self._tone_duration = settings.indentationAudioDuration
        self._max_frequency = settings.indentationAudioMaxFrequency
        self._volume_multiplier = settings.indentationAudioVolume
        self._alerts_suspended = False
        self._saved_presentation_mode = None
        self._saved_speech_indentation = None
        
        self._activated = False
        self._prefs_grid = None
        self._prefs_widgets = {}
        debug.printMessage(debug.LEVEL_INFO, "IndentationAudio: Plugin initialized", True)
    
    @cthulhu_hookimpl
    def activate(self, plugin=None):
        """Activate the IndentationAudio plugin."""
        if plugin is not None and plugin is not self:
            return
            
        # Prevent duplicate activation
        if self._activated:
            debug.printMessage(debug.LEVEL_INFO, "IndentationAudio: Already activated, skipping", True)
            return
            
        try:
            debug.printMessage(debug.LEVEL_INFO, "IndentationAudio: Plugin activation starting", True)
            
            # Initialize sound player
            if SOUND_AVAILABLE:
                self._player = sound.getPlayer()
                debug.printMessage(debug.LEVEL_INFO, "IndentationAudio: Sound player initialized", True)
            else:
                self._player = None
                debug.printMessage(debug.LEVEL_INFO, "IndentationAudio: Sound not available", True)
            
            # Register keybinding for toggle (Cthulhu+I)
            self._register_keybinding()
            
            # Connect to text caret movement events
            self._connect_to_events()
            
            self._enabled = True
            self._activated = True
            debug.printMessage(debug.LEVEL_INFO, "IndentationAudio: Plugin activated successfully", True)
            return True
            
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: ERROR activating plugin: {e}", True)
            return False
    
    @cthulhu_hookimpl  
    def deactivate(self, plugin=None):
        """Deactivate the IndentationAudio plugin."""
        if plugin is not None and plugin is not self:
            return
            
        try:
            debug.printMessage(debug.LEVEL_INFO, "IndentationAudio: Plugin deactivation starting", True)
            
            # Disconnect from events
            self._disconnect_from_events()
            
            # Clear tracking data
            self._last_indentation_data.clear()
            
            self._enabled = False
            self._activated = False
            debug.printMessage(debug.LEVEL_INFO, "IndentationAudio: Plugin deactivated successfully", True)
            return True
            
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: ERROR deactivating plugin: {e}", True)
            return False

    def getPreferencesGUI(self):
        if not self._prefs_grid:
            self._prefs_grid = self._build_preferences_gui()
        self._load_preferences_into_widgets()
        return self._prefs_grid, "Indentation Audio"

    def getPreferencesFromGUI(self):
        if not self._prefs_widgets:
            return {}

        audio_unit = settings.INDENTATION_UNIT_COLUMNS
        if self._prefs_widgets["audio_unit_levels"].get_active():
            audio_unit = settings.INDENTATION_UNIT_LEVELS

        return {
            "indentationAudioUnit": audio_unit,
            "indentationAudioBaseFrequency": self._prefs_widgets["base_frequency_spin"].get_value_as_int(),
            "indentationAudioStepFrequency": self._prefs_widgets["step_frequency_spin"].get_value_as_int(),
            "indentationAudioMaxFrequency": self._prefs_widgets["max_frequency_spin"].get_value_as_int(),
            "indentationAudioDuration": float(self._prefs_widgets["duration_spin"].get_value()),
            "indentationAudioVolume": float(self._prefs_widgets["volume_spin"].get_value()),
        }

    def _build_preferences_gui(self):
        grid = Gtk.Grid(
            row_spacing=6,
            column_spacing=12,
            margin_left=12,
            margin_right=12,
            margin_top=12,
            margin_bottom=12,
        )

        row = 0

        description = Gtk.Label(label="Configure audio feedback for indentation changes.")
        description.set_line_wrap(True)
        description.set_halign(Gtk.Align.START)
        grid.attach(description, 0, row, 2, 1)
        row += 1

        audio_unit_label = Gtk.Label(label="Audio _Unit:")
        audio_unit_label.set_use_underline(True)
        audio_unit_label.set_halign(Gtk.Align.START)

        audio_unit_box = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=4)
        audio_unit_levels = Gtk.RadioButton(label="Levels")
        audio_unit_columns = Gtk.RadioButton.new_with_label_from_widget(audio_unit_levels, "Columns")
        audio_unit_box.pack_start(audio_unit_levels, False, False, 0)
        audio_unit_box.pack_start(audio_unit_columns, False, False, 0)

        audio_unit_label.set_mnemonic_widget(audio_unit_levels)
        grid.attach(audio_unit_label, 0, row, 1, 1)
        grid.attach(audio_unit_box, 1, row, 1, 1)
        row += 1

        base_adjust = Gtk.Adjustment(200, 50, 2000, 10, 50, 0)
        step_adjust = Gtk.Adjustment(80, 1, 500, 5, 20, 0)
        max_adjust = Gtk.Adjustment(1200, 200, 5000, 50, 100, 0)
        duration_adjust = Gtk.Adjustment(0.15, 0.01, 2, 0.01, 0.1, 0)
        volume_adjust = Gtk.Adjustment(0.7, 0, 1, 0.05, 0.1, 0)

        base_frequency_spin, row = self._add_spin_row(
            grid,
            row,
            "Base _Frequency (Hz):",
            base_adjust,
            0,
        )
        step_frequency_spin, row = self._add_spin_row(
            grid,
            row,
            "_Step per Unit (Hz):",
            step_adjust,
            0,
        )
        max_frequency_spin, row = self._add_spin_row(
            grid,
            row,
            "_Maximum Frequency (Hz):",
            max_adjust,
            0,
        )
        duration_spin, row = self._add_spin_row(
            grid,
            row,
            "Tone _Duration (sec):",
            duration_adjust,
            2,
        )
        volume_spin, row = self._add_spin_row(
            grid,
            row,
            "_Volume Multiplier:",
            volume_adjust,
            2,
        )

        self._prefs_widgets = {
            "audio_unit_levels": audio_unit_levels,
            "audio_unit_columns": audio_unit_columns,
            "base_frequency_spin": base_frequency_spin,
            "step_frequency_spin": step_frequency_spin,
            "max_frequency_spin": max_frequency_spin,
            "duration_spin": duration_spin,
            "volume_spin": volume_spin,
        }

        return grid

    def _add_spin_row(self, grid, row, label_text, adjustment, digits):
        label = Gtk.Label(label=label_text)
        label.set_use_underline(True)
        label.set_halign(Gtk.Align.START)
        spin = Gtk.SpinButton(adjustment=adjustment, climb_rate=1, numeric=True)
        if digits:
            spin.set_digits(digits)
        label.set_mnemonic_widget(spin)

        grid.attach(label, 0, row, 1, 1)
        grid.attach(spin, 1, row, 1, 1)
        return spin, row + 1

    def _load_preferences_into_widgets(self):
        if not self._prefs_widgets:
            return

        audio_unit = _settingsManager.getSetting("indentationAudioUnit") or settings.indentationAudioUnit
        if audio_unit == settings.INDENTATION_UNIT_LEVELS:
            self._prefs_widgets["audio_unit_levels"].set_active(True)
        else:
            self._prefs_widgets["audio_unit_columns"].set_active(True)

        base_frequency = _settingsManager.getSetting("indentationAudioBaseFrequency")
        if base_frequency is None:
            base_frequency = settings.indentationAudioBaseFrequency
        self._prefs_widgets["base_frequency_spin"].set_value(base_frequency)

        step_frequency = _settingsManager.getSetting("indentationAudioStepFrequency")
        if step_frequency is None:
            step_frequency = settings.indentationAudioStepFrequency
        self._prefs_widgets["step_frequency_spin"].set_value(step_frequency)

        max_frequency = _settingsManager.getSetting("indentationAudioMaxFrequency")
        if max_frequency is None:
            max_frequency = settings.indentationAudioMaxFrequency
        self._prefs_widgets["max_frequency_spin"].set_value(max_frequency)

        duration_value = _settingsManager.getSetting("indentationAudioDuration")
        if duration_value is None:
            duration_value = settings.indentationAudioDuration
        self._prefs_widgets["duration_spin"].set_value(duration_value)

        volume_value = _settingsManager.getSetting("indentationAudioVolume")
        if volume_value is None:
            volume_value = settings.indentationAudioVolume
        self._prefs_widgets["volume_spin"].set_value(volume_value)
    
    def _register_keybinding(self):
        """Register the Cthulhu+I keybinding for toggling the plugin."""
        try:
            if not self.app:
                logger.error("IndentationAudio: No app reference available for keybinding")
                return
            
            # Register Cthulhu+I keybinding using the plugin's registerGestureByString method
            gesture_string = "kb:cthulhu+i"
            description = "Toggle indentation alerts"
            
            self._kb_binding = self.registerGestureByString(
                self._toggle_indentation_audio, 
                description, 
                gesture_string
            )
            
            if self._kb_binding:
                logger.info(f"IndentationAudio: Registered keybinding {gesture_string}")
                logger.info(f"Binding keysymstring: {self._kb_binding.keysymstring}")
                logger.info(f"Binding modifiers: {self._kb_binding.modifiers}")
            else:
                logger.error(f"IndentationAudio: Failed to register keybinding {gesture_string}")
                
        except Exception as e:
            logger.error(f"IndentationAudio: Error registering keybinding: {e}")
    
    def _connect_to_events(self):
        """Connect to text navigation events."""
        try:
            # Hook into the dynamic API to make ourselves available to scripts
            if self.app:
                api_manager = self.app.getDynamicApiManager()
                api_manager.registerAPI('IndentationAudioPlugin', self)
                debug.printMessage(debug.LEVEL_INFO, "IndentationAudio: Registered with dynamic API manager", True)
            
            # Try to connect to ATSPI events directly
            self._connect_to_atspi_events()
            
        except Exception as e:
            logger.error(f"IndentationAudio: Error connecting to events: {e}")
            debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: Error connecting to events: {e}", True)
    
    def _connect_to_atspi_events(self):
        """Connect to ATSPI caret movement events."""
        try:
            # Import ATSPI event system
            from gi.repository import Atspi
            
            # Register for text caret movement events
            self._event_listener = Atspi.EventListener.new(self._on_caret_moved)
            Atspi.EventListener.register(self._event_listener, "object:text-caret-moved")
            
            debug.printMessage(debug.LEVEL_INFO, "IndentationAudio: Registered for text-caret-moved events", True)
            
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: ATSPI connection error: {e}", True)
    
    def _on_caret_moved(self, event):
        """Handle caret movement events."""
        try:
            # Check if plugin is activated first (prevents race conditions during deactivation)
            if not self._activated or not self._enabled:
                return

            if not self._beeps_enabled():
                return
                
            debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: Caret moved in {event.source}", True)
            
            # Use Cthulhu's script system to get line text
            try:
                from cthulhu import cthulhu_state
                
                # Get current active script
                if cthulhu_state.activeScript:
                    script = cthulhu_state.activeScript
                    obj = event.source
                    
                    # Use script's getTextLineAtCaret method
                    if hasattr(script, 'getTextLineAtCaret'):
                        line, caret_offset, start_offset = script.getTextLineAtCaret(obj)
                        if line is not None:
                            debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: Line navigation - line: '{line}'", True)
                            self.check_indentation_change(obj, line)
                        else:
                            debug.printMessage(debug.LEVEL_INFO, "IndentationAudio: getTextLineAtCaret returned None", True)
                    else:
                        debug.printMessage(debug.LEVEL_INFO, "IndentationAudio: script has no getTextLineAtCaret method", True)
                else:
                    debug.printMessage(debug.LEVEL_INFO, "IndentationAudio: No active script available", True)
                    
            except Exception as script_e:
                debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: Error using script method: {script_e}", True)
                
                # Fallback to direct AT-SPI access
                try:
                    obj = event.source
                    if AXObject.supports_text(obj):
                        # Get all text and find current line
                        full_text = AXText.get_all_text(obj)
                        caret_pos = AXText.get_caret_offset(obj)
                        if full_text:
                            lines = full_text.split('\n')
                            char_count = 0
                            for line in lines:
                                if char_count <= caret_pos <= char_count + len(line):
                                    debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: Fallback line: '{line}'", True)
                                    self.check_indentation_change(obj, line)
                                    break
                                char_count += len(line) + 1  # +1 for newline
                                    
                except Exception as fallback_e:
                    debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: Fallback also failed: {fallback_e}", True)
            
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: Error in caret moved handler: {e}", True)
    
    def _disconnect_from_events(self):
        """Disconnect from text navigation events."""
        try:
            # Unregister ATSPI event listener
            if hasattr(self, '_event_listener') and self._event_listener:
                from gi.repository import Atspi
                Atspi.EventListener.deregister(self._event_listener, "object:text-caret-moved")
                self._event_listener = None
                debug.printMessage(debug.LEVEL_INFO, "IndentationAudio: Unregistered ATSPI events", True)
            
            # Unregister from dynamic API
            if self.app:
                api_manager = self.app.getDynamicApiManager()
                api_manager.unregisterAPI('IndentationAudioPlugin')
                
        except Exception as e:
            logger.error(f"IndentationAudio: Error disconnecting from events: {e}")
            debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: Error disconnecting: {e}", True)
    
    def _monkey_patch_script_methods(self):
        """Monkey-patch the default script's line navigation methods."""
        try:
            # Get the current active script
            if self.app:
                state = self.app.getDynamicApiManager().getAPI('CthulhuState')
                if state and hasattr(state, 'activeScript') and state.activeScript:
                    script = state.activeScript
                    
                    # Store original method
                    if hasattr(script, 'sayLine'):
                        self._original_sayLine = script.sayLine
                        
                        # Create wrapped version
                        def wrapped_sayLine(obj):
                            # Call original method first
                            result = self._original_sayLine(obj)
                            
                            # Add our indentation audio check
                            try:
                                line, caretOffset, startOffset = script.getTextLineAtCaret(obj)
                                self.check_indentation_change(obj, line)
                            except Exception as e:
                                logger.error(f"IndentationAudio: Error in wrapped_sayLine: {e}")
                            
                            return result
                        
                        # Replace the method
                        script.sayLine = wrapped_sayLine
                        logger.info("IndentationAudio: Successfully monkey-patched sayLine method")
                    
        except Exception as e:
            logger.error(f"IndentationAudio: Error monkey-patching script methods: {e}")
    
    def _restore_script_methods(self):
        """Restore original script methods."""
        try:
            if self.app and hasattr(self, '_original_sayLine'):
                state = self.app.getDynamicApiManager().getAPI('CthulhuState')
                if state and hasattr(state, 'activeScript') and state.activeScript:
                    script = state.activeScript
                    if hasattr(script, 'sayLine'):
                        script.sayLine = self._original_sayLine
                        logger.info("IndentationAudio: Restored original sayLine method")
                        
        except Exception as e:
            logger.error(f"IndentationAudio: Error restoring script methods: {e}")
    
    def _toggle_indentation_audio(self, script, inputEvent=None):
        """Toggle the indentation audio feedback on/off."""
        try:
            current_mode = _settingsManager.getSetting('indentationPresentationMode') \
                or settings.indentationPresentationMode
            current_speech = _settingsManager.getSetting('enableSpeechIndentation')

            if self._alerts_suspended:
                new_mode = self._saved_presentation_mode
                if new_mode is None:
                    new_mode = current_mode
                _settingsManager.setSetting('indentationPresentationMode', new_mode)
                if self._saved_speech_indentation is None:
                    self._sync_speech_setting(new_mode)
                else:
                    _settingsManager.setSetting('enableSpeechIndentation', self._saved_speech_indentation)
                self._alerts_suspended = False
                state = "enabled"
            else:
                self._saved_presentation_mode = current_mode
                self._saved_speech_indentation = current_speech
                _settingsManager.setSetting(
                    'indentationPresentationMode',
                    settings.INDENTATION_PRESENTATION_OFF,
                )
                _settingsManager.setSetting('enableSpeechIndentation', False)
                self._alerts_suspended = True
                state = "disabled"

            # Announce the state change
            message = f"Indentation alerts {state}"
            if hasattr(script, 'speakMessage'):
                script.speakMessage(message)

            debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: Alerts toggled to {state}", True)

            # Test the indentation detection on current line when enabled
            if state == "enabled" and script:
                try:
                    # Try to get current focus object and line text
                    from cthulhu import cthulhu_state
                    obj = cthulhu_state.locusOfFocus
                    if obj and hasattr(script, 'getTextLineAtCaret'):
                        line, caretOffset, startOffset = script.getTextLineAtCaret(obj)
                        debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: Testing with current line: '{line}'", True)
                        self.check_indentation_change(obj, line)
                    else:
                        debug.printMessage(debug.LEVEL_INFO, "IndentationAudio: Could not get focus object or getTextLineAtCaret method", True)
                except Exception as test_e:
                    debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: Test failed: {test_e}", True)
            
            logger.info(f"IndentationAudio: Toggled to {state}")
            return True
            
        except Exception as e:
            logger.error(f"IndentationAudio: Error toggling state: {e}")
            debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: Error toggling: {e}", True)
            return False

    def _sync_speech_setting(self, presentation_mode):
        enable_speech = presentation_mode in (
            settings.INDENTATION_PRESENTATION_SPEECH,
            settings.INDENTATION_PRESENTATION_SPEECH_AND_BEEPS,
        )
        _settingsManager.setSetting('enableSpeechIndentation', enable_speech)

    def _beeps_enabled(self):
        if not self._enabled:
            return False
        presentation_mode = _settingsManager.getSetting('indentationPresentationMode') \
            or settings.indentationPresentationMode
        return presentation_mode in (
            settings.INDENTATION_PRESENTATION_BEEPS,
            settings.INDENTATION_PRESENTATION_SPEECH_AND_BEEPS,
        )

    @staticmethod
    def _extract_indentation(line_text):
        if not line_text:
            return ""

        line = line_text.replace("\u00a0", " ")
        match = re.search(r"[^ \t]", line)
        if not match:
            return line

        return line[:match.start()]

    @staticmethod
    def _count_columns(indentation, tab_width):
        columns = 0
        tab_width = max(1, tab_width)
        for char in indentation:
            if char == "\t":
                columns += tab_width - (columns % tab_width)
            else:
                columns += 1

        return columns

    @staticmethod
    def _count_levels(columns, spaces_per_level):
        spaces_per_level = max(1, spaces_per_level)
        if columns <= 0:
            return 0

        return int(math.ceil(columns / spaces_per_level))

    def _get_indentation_data(self, line_text):
        indentation = self._extract_indentation(line_text)
        tab_width = _settingsManager.getSetting('indentationTabWidth') \
            or settings.indentationTabWidth
        spaces_per_level = _settingsManager.getSetting('indentationSpacesPerLevel') \
            or settings.indentationSpacesPerLevel
        columns = self._count_columns(indentation, tab_width)
        levels = self._count_levels(columns, spaces_per_level)
        return indentation, columns, levels
    
    def _generate_indentation_tone(self, new_units, old_units):
        """Generate an audio tone for indentation change."""
        if not self._beeps_enabled():
            return

        base_frequency = _settingsManager.getSetting('indentationAudioBaseFrequency') \
            or self._base_frequency
        frequency_step = _settingsManager.getSetting('indentationAudioStepFrequency') \
            or self._frequency_step
        max_frequency = _settingsManager.getSetting('indentationAudioMaxFrequency') \
            or self._max_frequency
        tone_duration = _settingsManager.getSetting('indentationAudioDuration') \
            or self._tone_duration
        volume_multiplier = _settingsManager.getSetting('indentationAudioVolume') \
            or self._volume_multiplier
            
        # Calculate frequency based on new indentation units
        base_frequency = min(
            base_frequency + (new_units * frequency_step),
            max_frequency
        )
        
        # Add directional audio cues
        if new_units > old_units:
            # Indentation increased - higher pitch
            frequency = base_frequency + 50
        elif new_units < old_units:
            # Indentation decreased - lower pitch
            frequency = max(base_frequency - 50, 100)
        else:
            # Same level (shouldn't happen but just in case)
            frequency = base_frequency
        
        try:
            debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: About to generate tone for units {new_units} (freq: {frequency}Hz)", True)
            
            if not SOUND_AVAILABLE or not self._player:
                debug.printMessage(debug.LEVEL_INFO, "IndentationAudio: Sound player not available, using fallback", True)
                # Fallback to ASCII bell
                if new_units > 0:
                    beeps = min(new_units, 5)
                    for i in range(beeps):
                        print("\a", end="", flush=True)
                    debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: Sent {beeps} ASCII bell beeps", True)
                return
            
            # Use Cthulhu's proper sound system
            try:
                # Create a tone based on indentation level
                duration = tone_duration
                
                tone = Tone(
                    duration=duration,
                    frequency=frequency,
                    volumeMultiplier=volume_multiplier,
                    wave=Tone.SINE_WAVE
                )
                
                # Play the tone
                self._player.play(tone, interrupt=False)
                debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: Played Cthulhu tone - Units: {new_units}, Freq: {frequency}Hz", True)
                
            except Exception as sound_e:
                debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: Cthulhu sound failed: {sound_e}", True)
                # Fallback to ASCII bell
                if new_units > 0:
                    beeps = min(new_units, 5)
                    for i in range(beeps):
                        print("\a", end="", flush=True)
                    debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: Used fallback ASCII bell ({beeps} beeps)", True)
            
        except Exception as e:
            logger.error(f"IndentationAudio: Error generating tone: {e}")
            debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: Exception in _generate_indentation_tone: {e}", True)

    @staticmethod
    def _get_indentation_key(obj):
        if obj is None:
            return "global"

        document = None
        try:
            document = AXObject.find_ancestor(obj, AXUtilities.is_document)
        except Exception:
            document = None

        if document is None:
            document = obj

        try:
            return f"{id(document)}"
        except Exception:
            return str(document)
    
    def check_indentation_change(self, obj, line_text):
        """Check if indentation has changed and play audio cue if needed.

        This method is intended to be called by scripts during line navigation.
        """
        debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: check_indentation_change called: line='{line_text}'", True)

        # Check if plugin is activated and enabled
        if not self._activated or not self._enabled:
            return

        if not line_text or not self._beeps_enabled():
            return
            
        try:
            # Get object identifier for tracking
            obj_id = self._get_indentation_key(obj)
            
            # Calculate current indentation data
            indentation, columns, levels = self._get_indentation_data(line_text)
            audio_unit = _settingsManager.getSetting('indentationAudioUnit') \
                or settings.indentationAudioUnit
            current_units = columns if audio_unit == settings.INDENTATION_UNIT_COLUMNS else levels

            previous_data = self._last_indentation_data.get(obj_id)
            previous_units = previous_data.get("units") if previous_data else current_units

            self._last_indentation_data[obj_id] = {
                "signature": indentation,
                "levels": levels,
                "columns": columns,
                "units": current_units,
            }

            change_mode = _settingsManager.getSetting('indentationChangeMode') \
                or settings.indentationChangeMode
            only_if_changed = _settingsManager.getSetting('speakIndentationOnlyIfChanged')
            if only_if_changed is None:
                only_if_changed = settings.speakIndentationOnlyIfChanged

            if not only_if_changed:
                changed = True
            elif previous_data is None:
                changed = True
            elif change_mode == settings.INDENTATION_CHANGE_ANY:
                changed = previous_data.get("signature") != indentation
            elif change_mode == settings.INDENTATION_CHANGE_LEVEL:
                changed = previous_data.get("levels") != levels
            else:
                changed = True

            debug.printMessage(
                debug.LEVEL_INFO,
                f"IndentationAudio: Units - previous: {previous_units}, current: {current_units}, changed={changed}",
                True,
            )

            # Play audio cue if indentation changed
            if changed:
                indent_debug = indentation.replace("\t", "\\t").replace(" ", ".")
                debug.printMessage(
                    debug.LEVEL_INFO,
                    (
                        f"IndentationAudio: Reporting indentation key={obj_id} "
                        f"units={current_units} levels={levels} columns={columns} "
                        f"mode={change_mode} onlyIfChanged={only_if_changed} "
                        f"indent='{indent_debug}'"
                    ),
                    True,
                )
                self._generate_indentation_tone(current_units, previous_units)
                
                debug_msg = f"IndentationAudio: Indentation units changed from {previous_units} to {current_units}"
                debug.printMessage(debug.LEVEL_INFO, debug_msg, True)
            else:
                debug.printMessage(
                    debug.LEVEL_INFO,
                    (
                        "IndentationAudio: No indentation change; skipping tone "
                        f"key={obj_id} units={current_units} levels={levels} columns={columns}"
                    ),
                    True,
                )
            
        except Exception as e:
            logger.error(f"IndentationAudio: Error checking indentation change: {e}")
            debug.printMessage(debug.LEVEL_INFO, f"IndentationAudio: Exception in check_indentation_change: {e}", True)
    
    def is_enabled(self):
        """Return whether the plugin is currently enabled."""
        return self._enabled
    
    def set_enabled(self, enabled):
        """Set the enabled state of the plugin."""
        self._enabled = enabled
    
    def on_script_change(self, new_script):
        """Handle when the active script changes."""
        try:
            # Restore previous script if it was patched
            self._restore_script_methods()
            
            # Re-apply patches to new script
            self._monkey_patch_script_methods()
            
            # Clear tracking data for new context
            self._last_indentation_data.clear()
            
            logger.info("IndentationAudio: Handled script change")
            
        except Exception as e:
            logger.error(f"IndentationAudio: Error handling script change: {e}")
