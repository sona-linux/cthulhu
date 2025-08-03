#!/usr/bin/env python3
#
# Copyright (c) 2025 Stormux
#
# This library is free software; you can redistribute it and/or
# modify it under the terms of the GNU Lesser General Public
# License as published by the Free Software Foundation; either
# version 2.1 of the License, or (at your option) any later version.

"""AI Assistant plugin for Cthulhu screen reader."""

import logging
import os
import json
import base64
from io import BytesIO

import gi
gi.require_version('Gdk', '3.0')
gi.require_version('GdkPixbuf', '2.0')
gi.require_version('Atspi', '2.0')
gi.require_version('Gtk', '3.0')
from gi.repository import Gdk, GdkPixbuf, Atspi, Gtk

from cthulhu.plugin import Plugin, cthulhu_hookimpl
from cthulhu import settings
from cthulhu import settings_manager
from cthulhu import cthulhu_state
from cthulhu import ax_object
from cthulhu import ax_utilities
from cthulhu.ax_utilities_state import AXUtilitiesState
from cthulhu.plugins.AIAssistant.ai_providers import create_provider

logger = logging.getLogger(__name__)

class AIAssistant(Plugin):
    """AI-powered accessibility assistant plugin.
    
    Provides AI-enhanced accessibility features including:
    - Screen analysis using screenshots and AT-SPI data
    - Natural language queries about UI elements
    - Safe action assistance with user confirmation
    - Multi-provider AI support (Claude, ChatGPT, Gemini, Ollama)
    """
    
    def __init__(self, *args, **kwargs):
        """Initialize the AI Assistant plugin."""
        super().__init__(*args, **kwargs)
        logger.info("AI Assistant plugin initialized")
        print("DEBUG: AI Assistant plugin __init__ called")
        
        # Write to a debug file so we can see if the plugin is being loaded
        try:
            with open('/tmp/ai_assistant_debug.log', 'a') as f:
                f.write("AI Assistant plugin __init__ called\n")
        except:
            pass
        
        # Keybinding storage
        self._kb_binding_activate = None
        self._kb_binding_question = None
        self._kb_binding_describe = None
        
        # AI provider and settings
        self._provider_type = None
        self._ai_provider = None
        self._api_key = None
        self._ollama_model = None
        self._settings_manager = settings_manager.getManager()
        
        # Plugin enabled state
        self._enabled = False
        
        # Pre-captured screen data (to avoid capturing dialog itself)
        self._current_screen_data = None
        
    @cthulhu_hookimpl
    def activate(self, plugin=None):
        """Activate the AI Assistant plugin."""
        if plugin is not None and plugin is not self:
            return
            
        try:
            logger.info("=== AI Assistant plugin activation starting ===")
            print("DEBUG: AI Assistant plugin activation starting")
            
            # Check if AI Assistant is enabled in settings
            enabled = self._settings_manager.getSetting('aiAssistantEnabled')
            print(f"DEBUG: AI Assistant enabled setting: {enabled}")
            if not enabled:
                logger.info("AI Assistant is disabled in settings, skipping activation")
                print("DEBUG: AI Assistant is disabled in settings, skipping activation")
                return
                
            # Load AI settings
            self._load_ai_settings()
            
            # Check if we have valid configuration
            if not self._validate_configuration():
                logger.warning("AI Assistant configuration invalid, skipping activation")
                return
                
            # Initialize AI provider
            self._initialize_ai_provider()
                
            # Register keybindings only if configuration is valid
            self._register_keybindings()
            
            self._enabled = True
            logger.info("AI Assistant plugin activated successfully")
            print("DEBUG: AI Assistant plugin activated successfully")
            
        except Exception as e:
            logger.error(f"Error activating AI Assistant plugin: {e}")
            import traceback
            logger.error(traceback.format_exc())
    
    @cthulhu_hookimpl
    def deactivate(self, plugin=None):
        """Deactivate the AI Assistant plugin."""
        if plugin is not None and plugin is not self:
            return
            
        logger.info("Deactivating AI Assistant plugin")
        
        # Unregister keybindings
        self._unregister_keybindings()
        
        self._enabled = False
        
    def _load_ai_settings(self):
        """Load AI Assistant settings from Cthulhu configuration."""
        try:
            # Get provider
            provider = self._settings_manager.getSetting('aiProvider')
            self._provider_type = provider or settings.AI_PROVIDER_CLAUDE
            
            # Load API key from file
            api_key_file = self._settings_manager.getSetting('aiApiKeyFile')
            if api_key_file and os.path.isfile(api_key_file):
                with open(api_key_file, 'r') as f:
                    self._api_key = f.read().strip()
            else:
                self._api_key = None
                
            # Load Ollama model
            self._ollama_model = self._settings_manager.getSetting('aiOllamaModel')
            if not self._ollama_model:
                self._ollama_model = settings.aiOllamaModel
                
            logger.info(f"AI settings loaded: provider={self._provider_type}, "
                       f"api_key_configured={bool(self._api_key)}, "
                       f"ollama_model={self._ollama_model}")
                       
        except Exception as e:
            logger.error(f"Error loading AI settings: {e}")
            
    def _validate_configuration(self):
        """Validate AI Assistant configuration."""
        if not self._provider_type:
            logger.warning("No AI provider configured")
            return False
            
        # Ollama doesn't need an API key
        if self._provider_type == settings.AI_PROVIDER_OLLAMA:
            return self._check_ollama_availability()
            
        # Other providers need API keys
        if not self._api_key:
            logger.warning(f"No API key configured for provider {self._provider_type}")
            return False
            
        return True
        
    def _check_ollama_availability(self):
        """Check if Ollama is available and has vision models."""
        try:
            import requests
            # Check if Ollama is running
            response = requests.get('http://localhost:11434/api/version', timeout=5)
            if response.status_code == 200:
                logger.info("Ollama service is available")
                return True
            else:
                logger.warning("Ollama service not responding")
                return False
        except Exception as e:
            logger.warning(f"Ollama not available: {e}")
            return False
            
    def _initialize_ai_provider(self):
        """Initialize the AI provider based on settings."""
        try:
            if self._provider_type == settings.AI_PROVIDER_CLAUDE:
                self._ai_provider = create_provider("claude", api_key=self._api_key)
            elif self._provider_type == settings.AI_PROVIDER_OLLAMA:
                self._ai_provider = create_provider("ollama", model=self._ollama_model)
            else:
                logger.error(f"Unsupported provider type: {self._provider_type}")
                return False
                
            logger.info(f"AI provider initialized: {self._provider_type}")
            return True
            
        except Exception as e:
            logger.error(f"Error initializing AI provider: {e}")
            return False
            
    def _register_keybindings(self):
        """Register AI Assistant keybindings."""
        try:
            # Main AI Assistant activation - avoid conflict with Actions
            self._kb_binding_activate = self.registerGestureByString(
                self._handle_ai_activate,
                "Activate AI Assistant",
                'kb:cthulhu+control+shift+a'
            )
            
            # Ask question about current focus
            self._kb_binding_question = self.registerGestureByString(
                self._handle_ai_question,
                "Ask AI about current focus",
                'kb:cthulhu+control+shift+q'
            )
            
            # Describe current screen
            self._kb_binding_describe = self.registerGestureByString(
                self._handle_ai_describe,
                "AI describe current screen",
                'kb:cthulhu+control+shift+d'
            )
            
            logger.info("AI Assistant keybindings registered")
            print(f"DEBUG: AI Assistant keybindings registered - activate: {self._kb_binding_activate}, question: {self._kb_binding_question}, describe: {self._kb_binding_describe}")
            
        except Exception as e:
            logger.error(f"Error registering AI keybindings: {e}")
            
    def _unregister_keybindings(self):
        """Unregister AI Assistant keybindings."""
        # Keybindings are automatically cleaned up when plugin deactivates
        self._kb_binding_activate = None
        self._kb_binding_question = None
        self._kb_binding_describe = None
        
    def _handle_ai_activate(self, script=None, inputEvent=None):
        """Handle main AI Assistant activation."""
        try:
            logger.info("AI Assistant activation requested")
            print("DEBUG: AI Assistant activation keybinding triggered!")
            
            if not self._enabled:
                print("DEBUG: AI Assistant not enabled, presenting message")
                self._present_message("AI Assistant is not enabled")
                return True
                
            # For now, just show status until Phase 5 adds the action interface
            if self._ai_provider:
                provider_name = self._provider_type.title()
                self._present_message(f"AI Assistant ready using {provider_name}. Press D to describe screen, Q to ask questions.")
            else:
                self._present_message("AI Assistant not properly configured. Check settings.")
                
            return True
            
        except Exception as e:
            logger.error(f"Error in AI activate handler: {e}")
            return False
            
    def _handle_ai_question(self, script=None, inputEvent=None):
        """Handle AI question request."""
        try:
            logger.info("AI question requested")
            
            if not self._enabled:
                self._present_message("AI Assistant is not enabled")
                return True
                
            if not self._ai_provider:
                self._present_message("AI provider not available. Check configuration.")
                return True
                
            # IMPORTANT: Collect screen data BEFORE opening dialog
            # This captures the actual window the user is asking about
            self._present_message("AI Assistant capturing screen data...")
            self._current_screen_data = self._collect_ai_data()
            
            if not self._current_screen_data:
                self._present_message("Could not collect screen data for analysis")
                return True
                
            # Now show question dialog
            self._show_question_dialog()
                
            return True
            
        except Exception as e:
            logger.error(f"Error in AI question handler: {e}")
            return False
            
    def _handle_ai_describe(self, script=None, inputEvent=None):
        """Handle AI screen description request."""
        try:
            logger.info("AI screen description requested")
            
            if not self._enabled:
                self._present_message("AI Assistant is not enabled")
                return True
                
            # Use AI to describe the current screen
            if not self._ai_provider:
                self._present_message("AI provider not available. Check configuration.")
                return True
                
            self._present_message("AI Assistant analyzing screen...")
            
            # Collect data and get AI description
            data = self._collect_ai_data()
            if data:
                try:
                    response = self._ai_provider.describe_screen(
                        data.get('screenshot'), 
                        data.get('accessibility')
                    )
                    self._present_message(response)
                except Exception as e:
                    logger.error(f"Error getting AI screen description: {e}")
                    self._present_message(f"Error getting AI screen description: {e}")
            else:
                self._present_message("Could not collect screen data for analysis")
                
            return True
            
        except Exception as e:
            logger.error(f"Error in AI describe handler: {e}")
            return False
            
    def _present_message(self, message):
        """Present a message to the user via speech."""
        try:
            if self.app:
                state = self.app.getDynamicApiManager().getAPI('CthulhuState')
                if state and state.activeScript:
                    state.activeScript.presentMessage(message, resetStyles=False)
                else:
                    logger.warning("No active script available for message presentation")
            else:
                logger.warning("No app reference available for message presentation")
        except Exception as e:
            logger.error(f"Error presenting message: {e}")
            
    def _capture_screenshot(self):
        """Capture a screenshot of the current display."""
        try:
            # Get the default display and root window
            display = Gdk.Display.get_default()
            if not display:
                logger.error("No display available for screenshot")
                return None
                
            screen = display.get_default_screen()
            root_window = screen.get_root_window()
            
            # Get screen dimensions
            width = screen.get_width()
            height = screen.get_height()
            
            # Capture the screenshot
            pixbuf = Gdk.pixbuf_get_from_window(root_window, 0, 0, width, height)
            
            if not pixbuf:
                logger.error("Failed to capture screenshot")
                return None
                
            # Convert to base64 for AI transmission
            success, buffer = pixbuf.save_to_bufferv("png", [], [])
            if not success:
                logger.error("Failed to save pixbuf to buffer")
                return None
            image_data = base64.b64encode(buffer).decode('utf-8')
            
            logger.info(f"Screenshot captured: {width}x{height}")
            return {
                'format': 'png',
                'width': width,
                'height': height,
                'data': image_data
            }
            
        except Exception as e:
            logger.error(f"Error capturing screenshot: {e}")
            return None
            
    def _get_accessibility_tree(self):
        """Get accessibility tree information for the current focus."""
        try:
            # Get the current focus object
            focus_obj = cthulhu_state.locusOfFocus
            if not focus_obj:
                logger.warning("No focus object available")
                return None
                
            # Collect accessibility information
            tree_data = {
                'focus': self._serialize_ax_object(focus_obj),
                'context': []
            }
            
            # Get parent context (up to 3 levels)
            parent = ax_object.AXObject.get_parent(focus_obj)
            level = 0
            while parent and level < 3:
                tree_data['context'].append(self._serialize_ax_object(parent))
                parent = ax_object.AXObject.get_parent(parent)
                level += 1
                
            # Get children of focus (if any) 
            child_count = ax_object.AXObject.get_child_count(focus_obj)
            if child_count > 0:
                children = []
                for i in range(min(child_count, 10)):  # Limit to first 10
                    child = ax_object.AXObject.get_child(focus_obj, i)
                    if child:
                        children.append(self._serialize_ax_object(child))
                if children:
                    tree_data['children'] = children
                
            logger.info(f"Accessibility tree collected for {ax_object.AXObject.get_name(focus_obj) or 'unnamed object'}")
            return tree_data
            
        except Exception as e:
            logger.error(f"Error getting accessibility tree: {e}")
            return None
            
    def _serialize_ax_object(self, obj):
        """Serialize an accessibility object to JSON-compatible format."""
        try:
            if not obj:
                return None
                
            return {
                'name': ax_object.AXObject.get_name(obj) or '',
                'role': ax_object.AXObject.get_role_name(obj) or '',
                'description': ax_object.AXObject.get_description(obj) or '',
                'text': self._get_object_text(obj),
                'value': self._get_object_value(obj),
                'states': self._get_object_states(obj),
                'attributes': self._get_object_attributes(obj),
                'position': self._get_object_position(obj)
            }
            
        except Exception as e:
            logger.error(f"Error serializing accessibility object: {e}")
            return None
            
    def _get_object_text(self, obj):
        """Get text content from an accessibility object."""
        try:
            # Use script utilities to get displayed text if available
            if cthulhu_state.activeScript and hasattr(cthulhu_state.activeScript, 'utilities'):
                try:
                    text = cthulhu_state.activeScript.utilities.displayedText(obj)
                    if text:
                        return text.strip()
                except:
                    pass
                    
            # Fallback: try direct AT-SPI text interface
            try:
                if ax_object.AXObject.supports_text(obj):
                    text_iface = obj.queryText()
                    if text_iface:
                        text = text_iface.getText(0, -1)
                        if text:
                            return text.strip()
            except:
                pass
                
            return ""
            
        except Exception as e:
            logger.error(f"Error getting object text: {e}")
            return ""
            
    def _get_object_value(self, obj):
        """Get value from an accessibility object."""
        try:
            if ax_object.AXObject.supports_value(obj):
                try:
                    value_iface = obj.queryValue()
                    if value_iface:
                        return str(value_iface.currentValue) or ""
                except:
                    pass
            return ""
            
        except Exception as e:
            logger.error(f"Error getting object value: {e}")
            return ""
            
    def _get_object_states(self, obj):
        """Get state information from an accessibility object."""
        try:
            states = []
            if AXUtilitiesState.is_focused(obj):
                states.append("focused")
            if AXUtilitiesState.is_selected(obj):
                states.append("selected")
            if AXUtilitiesState.is_expanded(obj):
                states.append("expanded")
            if AXUtilitiesState.is_checked(obj):
                states.append("checked")
            if AXUtilitiesState.is_sensitive(obj):
                states.append("sensitive")
            if AXUtilitiesState.is_showing(obj):
                states.append("showing")
            if AXUtilitiesState.is_visible(obj):
                states.append("visible")
                
            return states
            
        except Exception as e:
            logger.error(f"Error getting object states: {e}")
            return []
            
    def _get_object_attributes(self, obj):
        """Get attributes from an accessibility object."""
        try:
            attrs = {}
            
            # Get object attributes from AT-SPI
            try:
                if hasattr(obj, 'get_attributes'):
                    obj_attrs = obj.get_attributes()
                    if obj_attrs:
                        attrs['object_attributes'] = dict(obj_attrs)
            except:
                pass
                
            return attrs
            
        except Exception as e:
            logger.error(f"Error getting object attributes: {e}")
            return {}
            
    def _get_object_position(self, obj):
        """Get position and size information from an accessibility object."""
        try:
            if hasattr(obj, 'queryComponent'):
                component = obj.queryComponent()
                if component:
                    extents = component.getExtents(Atspi.CoordType.SCREEN)
                    return {
                        'x': extents.x,
                        'y': extents.y,
                        'width': extents.width,
                        'height': extents.height
                    }
            return None
            
        except Exception as e:
            logger.error(f"Error getting object position: {e}")
            return None
            
    def _collect_ai_data(self):
        """Collect both screenshot and accessibility data for AI analysis."""
        try:
            logger.info("Collecting AI data (screenshot + accessibility tree)")
            
            # Collect both types of data
            screenshot = self._capture_screenshot()
            accessibility_tree = self._get_accessibility_tree()
            
            data = {
                'timestamp': __import__('time').time(),
                'screenshot': screenshot,
                'accessibility': accessibility_tree
            }
            
            # Add current application context
            if cthulhu_state.activeScript:
                app_name = getattr(cthulhu_state.activeScript, 'name', 'unknown')
                data['application'] = app_name
                
            logger.info("AI data collection completed")
            return data
            
        except Exception as e:
            logger.error(f"Error collecting AI data: {e}")
            return None
            
    def _show_question_dialog(self):
        """Show a dialog for the user to enter their question."""
        try:
            dialog = Gtk.Dialog(
                title="AI Assistant Question",
                parent=None,
                flags=Gtk.DialogFlags.MODAL,
                buttons=(
                    Gtk.STOCK_CANCEL, Gtk.ResponseType.CANCEL,
                    Gtk.STOCK_OK, Gtk.ResponseType.OK
                )
            )
            
            dialog.set_default_size(500, 200)
            
            # Create the question entry
            content_area = dialog.get_content_area()
            
            label = Gtk.Label(label="Enter your question about the current screen:")
            label.set_halign(Gtk.Align.START)
            content_area.pack_start(label, False, False, 10)
            
            entry = Gtk.Entry()
            entry.set_placeholder_text("What would you like to know?")
            entry.set_activates_default(True)
            content_area.pack_start(entry, False, False, 10)
            
            dialog.set_default_response(Gtk.ResponseType.OK)
            dialog.show_all()
            
            # Set focus to the entry
            entry.grab_focus()
            
            response = dialog.run()
            
            if response == Gtk.ResponseType.OK:
                question = entry.get_text().strip()
                if question:
                    # Transform dialog to show processing and response
                    self._transform_dialog_for_response(dialog, question)
                else:
                    dialog.destroy()
                    self._present_message("No question entered")
            else:
                dialog.destroy()
                self._present_message("Question cancelled")
                
        except Exception as e:
            logger.error(f"Error showing question dialog: {e}")
            self._present_message(f"Error showing question dialog: {e}")
            
    def _transform_dialog_for_response(self, dialog, question):
        """Transform the question dialog to show AI processing and response."""
        try:
            # Clear existing content
            content_area = dialog.get_content_area()
            for child in content_area.get_children():
                content_area.remove(child)
                
            # Remove existing buttons
            for child in dialog.get_action_area().get_children():
                dialog.get_action_area().remove(child)
                
            # Change title
            dialog.set_title("AI Assistant Response")
            
            # Show question and processing message
            question_label = Gtk.Label()
            question_label.set_markup(f"<b>Question:</b> {question}")
            question_label.set_line_wrap(True)
            question_label.set_halign(Gtk.Align.START)
            content_area.pack_start(question_label, False, False, 10)
            
            # Processing label (will be updated with response)
            self._response_label = Gtk.Label(label="Processing your question...")
            self._response_label.set_line_wrap(True)
            self._response_label.set_halign(Gtk.Align.START)
            self._response_label.set_selectable(True)  # Allow text selection
            content_area.pack_start(self._response_label, True, True, 10)
            
            # Add close button
            close_button = dialog.add_button(Gtk.STOCK_CLOSE, Gtk.ResponseType.CLOSE)
            dialog.set_default_response(Gtk.ResponseType.CLOSE)
            
            # Resize for response content
            dialog.set_default_size(600, 400)
            dialog.show_all()
            
            # Focus the response label so screen reader announces it
            self._response_label.grab_focus()
            
            # Process question asynchronously
            self._process_user_question_async(dialog, question)
            
        except Exception as e:
            logger.error(f"Error transforming dialog: {e}")
            dialog.destroy()
            self._present_message(f"Error showing response: {e}")
            
    def _process_user_question_async(self, dialog, question):
        """Process the user's question and update dialog with response."""
        try:
            # Use the pre-captured screen data (captured before dialog opened)
            data = self._current_screen_data
            if data:
                try:
                    response = self._ai_provider.answer_question(
                        question, 
                        data.get('screenshot'), 
                        data.get('accessibility')
                    )
                    
                    # Update the response label
                    self._response_label.set_markup(f"<b>Response:</b>\n{response}")
                    
                    # Also speak the response
                    self._present_message(response)
                    
                    # Set up dialog close handler
                    def on_response(dialog, response_id):
                        dialog.destroy()
                        
                    dialog.connect("response", on_response)
                    
                except Exception as e:
                    logger.error(f"Error getting AI response: {e}")
                    self._response_label.set_markup(f"<b>Error:</b> {e}")
                    self._present_message(f"Error getting AI response: {e}")
            else:
                self._response_label.set_markup("<b>Error:</b> No screen data available")
                self._present_message("No screen data available")
                
        except Exception as e:
            logger.error(f"Error processing user question: {e}")
            self._response_label.set_markup(f"<b>Error:</b> {e}")
            self._present_message(f"Error processing question: {e}")
