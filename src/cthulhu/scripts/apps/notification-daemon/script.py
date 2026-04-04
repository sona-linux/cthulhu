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

""" Custom script for The notification daemon."""

__id__        = ""
__version__   = ""
__date__      = ""
__copyright__ = "Copyright (c) 2005-2008 Sun Microsystems Inc."
__license__   = "LGPL"

import cthulhu.messages as messages
import cthulhu.scripts.default as default
import cthulhu.settings as settings
from cthulhu.ax_object import AXObject
from cthulhu.ax_utilities import AXUtilities


########################################################################
#                                                                      #
# The notification-daemon script class.                                #
#                                                                      #
########################################################################

class Script(default.Script):

    def onWindowCreated(self, event):
        """Callback for window:create accessibility events."""

        allLabels = AXUtilities.find_all_labels(event.source)
        texts = []
        for acc in allLabels:
            text = self.utilities.displayedText(acc) or AXObject.get_name(acc)
            if text:
                texts.append(text)

        text = messages.NOTIFICATION
        if texts:
            text = f"{text} {' '.join(texts)}"

        voice = self.speechGenerator.voice(obj=event.source, string=text)
        self.speakMessage(text, voice=voice)
        self.displayBrailleMessage(text, flashTime=settings.brailleFlashTime)
        self.notificationPresenter.save_notification(text)
