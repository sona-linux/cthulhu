#!/usr/bin/env python3

import logging
from collections import deque
from cthulhu.plugin import Plugin, cthulhu_hookimpl
from cthulhu import settings_manager
from cthulhu import debug

logger = logging.getLogger(__name__)

class SpeechHistory(Plugin):
    """Speech History plugin - SAFE manual-only version (no automatic capture)."""
    
    def __init__(self, *args, **kwargs):
        super().__init__(*args, **kwargs)
        debug.printMessage(debug.LEVEL_INFO, "SpeechHistory SAFE plugin initialized", True)
        
        # History storage - start with some sample items
        self._max_history_size = 50
        self._history = deque([
            "Welcome to safe speech history",
            "This version doesn't auto-capture to prevent crashes", 
            "Use add_to_history() method to manually add items",
            "Navigate with Cthulhu+Control+Shift+H (previous)",
            "Navigate with Cthulhu+Control+H (next)",
            "Copy with Cthulhu+Control+Y"
        ], maxlen=self._max_history_size)
        self._current_history_index = -1
        
        # Keybinding storage
        self._kb_nav_prev = None
        self._kb_nav_next = None
        self._kb_copy_last = None
        
        # Settings integration
        self._settings_manager = settings_manager.getManager()
        
    @cthulhu_hookimpl
    def activate(self, plugin=None):
        """Activate the plugin."""
        if plugin is not None and plugin is not self:
            return
            
        try:
            debug.printMessage(debug.LEVEL_INFO, "=== SpeechHistory SAFE activation starting ===", True)
            
            # Load settings
            self._load_settings()
            
            # Register keybindings only - NO speech capture
            self._register_keybindings()
            
            debug.printMessage(debug.LEVEL_INFO, "SpeechHistory SAFE plugin activated successfully", True)
            return True
            
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"Error activating SpeechHistory SAFE: {e}", True)
            return False
    
    @cthulhu_hookimpl
    def deactivate(self, plugin=None):
        """Deactivate the plugin."""
        if plugin is not None and plugin is not self:
            return
            
        debug.printMessage(debug.LEVEL_INFO, "Deactivating SpeechHistory SAFE plugin", True)
        
        # Clear keybindings
        self._kb_nav_prev = None
        self._kb_nav_next = None
        self._kb_copy_last = None
        
        return True
    
    def _load_settings(self):
        """Load plugin settings."""
        try:
            self._max_history_size = self._settings_manager.getSetting('speechHistorySize') or 50
            # Update deque maxlen if needed
            if self._history.maxlen != self._max_history_size:
                old_history = list(self._history)
                self._history = deque(old_history[-self._max_history_size:], maxlen=self._max_history_size)
            debug.printMessage(debug.LEVEL_INFO, f"Speech history size: {self._max_history_size}", True)
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"Error loading settings: {e}", True)
            self._max_history_size = 50
    
    def _register_keybindings(self):
        """Register plugin keybindings."""
        try:
            # Cthulhu+Control+Shift+H (History previous)
            self._kb_nav_prev = self.registerGestureByString(
                self._navigate_history_prev,
                "Speech history previous",
                'kb:cthulhu+control+shift+h'
            )
            
            # Cthulhu+Control+H (History next) 
            self._kb_nav_next = self.registerGestureByString(
                self._navigate_history_next,
                "Speech history next",
                'kb:cthulhu+control+h'
            )
            
            # Cthulhu+Control+Y (Copy history)
            self._kb_copy_last = self.registerGestureByString(
                self._copy_last_spoken,
                "Copy speech history item to clipboard",
                'kb:cthulhu+control+y'
            )
            
            debug.printMessage(debug.LEVEL_INFO, f"Registered keybindings: {bool(self._kb_nav_prev)}, {bool(self._kb_nav_next)}, {bool(self._kb_copy_last)}", True)
                
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"Error registering keybindings: {e}", True)
    
    def _navigate_history_prev(self, script=None, inputEvent=None):
        """Navigate to previous item in speech history."""
        try:
            if not self._history:
                self._present_message("Speech history is empty")
                return True
            
            # Move backward in history (to older items)
            if self._current_history_index == -1:
                self._current_history_index = len(self._history) - 1
            elif self._current_history_index > 0:
                self._current_history_index -= 1
            else:
                self._current_history_index = len(self._history) - 1
            
            # Present the history item
            history_item = self._history[self._current_history_index]
            position = self._current_history_index + 1
            self._present_message(f"History {position} of {len(self._history)}: {history_item}")
            
            return True
            
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"Error navigating to previous: {e}", True)
            return False
    
    def _navigate_history_next(self, script=None, inputEvent=None):
        """Navigate to next item in speech history.""" 
        try:
            if not self._history:
                self._present_message("Speech history is empty")
                return True
            
            # Move forward in history (to newer items)
            if self._current_history_index == -1:
                self._current_history_index = 0
            elif self._current_history_index < len(self._history) - 1:
                self._current_history_index += 1
            else:
                self._current_history_index = 0
            
            # Present the history item
            history_item = self._history[self._current_history_index]
            position = self._current_history_index + 1
            self._present_message(f"History {position} of {len(self._history)}: {history_item}")
            
            return True
            
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"Error navigating to next: {e}", True)
            return False
    
    def _copy_last_spoken(self, script=None, inputEvent=None):
        """Copy the last spoken text to clipboard."""
        try:
            if not self._history:
                self._present_message("No speech history to copy")
                return True
            
            # Copy the most recent speech
            last_spoken = self._history[-1]
            
            try:
                import gi
                gi.require_version("Gtk", "3.0")
                from gi.repository import Gtk, Gdk
                
                clipboard = Gtk.Clipboard.get(Gdk.SELECTION_CLIPBOARD)
                clipboard.set_text(last_spoken, -1)
                clipboard.store()
                
                # Show confirmation
                preview = last_spoken[:50] + ('...' if len(last_spoken) > 50 else '')
                self._present_message(f"Copied to clipboard: {preview}")
                
            except Exception as clipboard_error:
                debug.printMessage(debug.LEVEL_INFO, f"Clipboard error: {clipboard_error}", True)
                self._present_message("Error copying to clipboard")
            
            return True
            
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"Error copying: {e}", True)
            return False
    
    def _present_message(self, message):
        """Present a message to the user via speech."""
        try:
            if self.app:
                state = self.app.getDynamicApiManager().getAPI('CthulhuState')
                if state and state.activeScript:
                    state.activeScript.presentMessage(message, resetStyles=False)
            else:
                debug.printMessage(debug.LEVEL_INFO, f"Message: {message}", True)
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"Error presenting message: {e}", True)
    
    def add_to_history(self, text):
        """Public method to safely add items to history."""
        try:
            if not text or not text.strip():
                return
                
            clean_text = text.strip()
            if len(clean_text) < 2:
                return
            
            # Simple duplicate prevention
            if self._history and self._history[-1] == clean_text:
                return
            
            # Add to history
            self._history.append(clean_text)
            self._current_history_index = -1
            
            debug.printMessage(debug.LEVEL_INFO, f"Manually added to history: {clean_text[:50]}{'...' if len(clean_text) > 50 else ''}", True)
            
        except Exception as e:
            debug.printMessage(debug.LEVEL_INFO, f"Error adding to history: {e}", True)