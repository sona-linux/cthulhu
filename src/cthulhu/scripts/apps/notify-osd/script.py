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

""" Custom script for The notify-osd"""

__id__        = ""
__version__   = ""
__date__      = ""
__copyright__ = "Copyright (c) 2009 Eitan Isaacson"
__license__   = "LGPL"

import cthulhu.messages as messages
import cthulhu.scripts.default as default
import cthulhu.settings as settings
import cthulhu.settings_manager as settings_manager
from cthulhu.ax_object import AXObject
from cthulhu.ax_value import AXValue

_settingsManager = None  # Removed - use cthulhuApp.settingsManager

########################################################################
#                                                                      #
# The notify-osd script class.                                         #
#                                                                      #
########################################################################

class Script(default.Script):
    def onValueChanged(self, event):
        if AXObject.supports_value(event.source):
            value = int(AXValue.get_current_value(event.source))
        else:
            value = -1

        if value >= 0:
            string = str(value)
            voice = self.speechGenerator.voice(obj=event.source, string=string)
            self.speakMessage(string, voice=voice)
            self.displayBrailleMessage(string,
                                       flashTime=settings.brailleFlashTime)

    def onNameChanged(self, event):
        """Callback for object:property-change:accessible-name events."""

        if AXObject.supports_value(event.source):
            value = AXValue.get_current_value(event.source)
        else:
            value = -1

        message = ""
        if value < 0:
            self.speakMessage(messages.NOTIFICATION)
            message = '%s %s' % (AXObject.get_name(event.source),
                                 AXObject.get_description(event.source))
        else:
            # A gauge notification, e.g. the Ubuntu volume notification that
            # appears when you press the multimedia keys.
            #
            message = '%s %d' % (AXObject.get_name(event.source), value)
            self.speakMessage(message)

        voice = self.speechGenerator.voice(obj=event.source, string=message)
        self.speakMessage(message, voice=voice)
        self.displayBrailleMessage(message, flashTime=settings.brailleFlashTime)
        self.notificationPresenter.save_notification(message)
