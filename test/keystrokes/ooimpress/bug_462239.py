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

"""Test to verify bug #462239 is still fixed.
   OpenOffice OOo-dev 2.3.0 Presentation application crashes when trying 
   to open an existing presentation.
"""

import gi
gi.require_version('Atspi', '2.0')
from gi.repository import Atspi
from macaroon.playback import *

sequence = MacroSequence()

######################################################################
# 1. Start ooimpress. There is a bug_462239.params file that will
#    automatically load subtlewave.ods.
#
# BRAILLE LINE:  'soffice Application subtlewaves - OpenOffice.org Impress Frame subtlewaves - OpenOffice.org Impress RootPane ScrollPane'
# VISIBLE:  'ScrollPane', cursor=1
# SPEECH OUTPUT: 'frame'
# SPEECH OUTPUT: 'root pane'
# SPEECH OUTPUT: 'scroll pane'
#
sequence.append(WaitForWindowActivate("subtlewaves - OpenOffice.org Impress", None))

######################################################################
# 2. Enter Alt-f, Alt-c to close the presentation window.
#
sequence.append(KeyComboAction("<Alt>f"))
sequence.append(WaitForFocus("New", acc_role=Atspi.Role.MENU))

sequence.append(KeyComboAction("<Alt>c"))
sequence.append(WaitAction("object:property-change:accessible-name",
                           None,
                           None,
                           Atspi.Role.ROOT_PANE,
                           30000))

######################################################################
# 3. Wait for things to get back to normal.
#
sequence.append(PauseAction(3000))

sequence.start()
