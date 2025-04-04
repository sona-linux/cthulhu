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

"""Hello Cthulhu plugin for Cthulhu."""

import logging
from cthulhu.plugin import Plugin, cthulhu_hookimpl

logger = logging.getLogger(__name__)

class HelloCthulhu(Plugin):
    """Plugin that speaks a welcome message when Cthulhu starts up."""
    
    def __init__(self, *args, **kwargs):
        """Initialize the plugin."""
        super().__init__(*args, **kwargs)
        logger.info("HelloCthulhu plugin initialized")
        self._signal_handler_id = None
        
    @cthulhu_hookimpl
    def activate(self, plugin=None):
        """Activate the plugin."""
        # Skip if this activation call isn't for us
        if plugin is not None and plugin is not self:
            return
            
        logger.info("Activating HelloCthulhu plugin")
        try:
            # Connect to the start-application-completed signal
            signal_manager = self.app.getSignalManager()
            self._signal_handler_id = signal_manager.connectSignal(
                "start-application-completed",
                self.process,
                "default"  # Add profile parameter
            )
        except Exception as e:
            logger.error(f"Error activating HelloCthulhu plugin: {e}")
            
    @cthulhu_hookimpl
    def deactivate(self, plugin=None):
        """Deactivate the plugin."""
        # Skip if this deactivation call isn't for us
        if plugin is not None and plugin is not self:
            return
            
        logger.info("Deactivating HelloCthulhu plugin")
        try:
            # Disconnect signal if we have an ID
            if self._signal_handler_id is not None:
                signal_manager = self.app.getSignalManager()
                # Use disconnectSignalByFunction instead since disconnectSignal doesn't exist
                signal_manager.disconnectSignalByFunction(
                    self.process
                )
                self._signal_handler_id = None
        except Exception as e:
            logger.error(f"Error deactivating HelloCthulhu plugin: {e}")
            
    def process(self, app):
        """Process the start-application-completed signal."""
        try:
            messages = app.getDynamicApiManager().getAPI('Messages')
            state = app.getDynamicApiManager().getAPI('CthulhuState')
            if state.activeScript:
                state.activeScript.presentMessage(messages.START_CTHULHU, resetStyles=False)
        except Exception as e:
            logger.error(f"Error in HelloCthulhu process: {e}")
