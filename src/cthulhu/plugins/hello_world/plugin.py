#!/usr/bin/env python3
#
# Copyright (c) 2025 Stormux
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

"""Hello World plugin for Cthulhu using pluggy."""

import os
import logging

# Import from cthulhu
from cthulhu.plugin import Plugin, cthulhu_hookimpl

logger = logging.getLogger(__name__)

class HelloWorld(Plugin):
    """Hello World plugin for Cthulhu."""
    
    def __init__(self, *args, **kwargs):
        """Initialize the plugin."""
        super().__init__(*args, **kwargs)
        print("HelloWorld plugin initialized")
    
    @cthulhu_hookimpl
    def activate(self):
        """Activate the plugin."""
        try:
            print("Activate Hello World plugin")
            
            # Register our keyboard shortcut, same as the original (cthulhu+z)
            self.registerGestureByString(
                self.speakTest, 
                "hello world", 
                "kb:cthulhu+z",
                learnModeEnabled=True
            )
            
            return True
        except Exception as e:
            print(f"Error activating Hello World plugin: {e}")
            return False
    
    @cthulhu_hookimpl
    def deactivate(self):
        """Deactivate the plugin."""
        try:
            print("Deactivate Hello World plugin")
            return True
        except Exception as e:
            print(f"Error deactivating Hello World plugin: {e}")
            return False
    
    def speakTest(self, script=None, inputEvent=None):
        """Speak a test message."""
        try:
            if self.app:
                # Use the same API call as in the original plugin
                self.app.getDynamicApiManager().getAPI('CthulhuState').activeScript.presentMessage(
                    'hello world', 
                    resetStyles=False
                )
            
            return True
        except Exception as e:
            print(f"Error in speakTest: {e}")
            return False
