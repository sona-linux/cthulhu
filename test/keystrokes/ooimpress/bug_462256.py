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

"""Test to verify bug #462256 is still fixed.
   Cthulhu doesn't speak/braille anything when going to the 2nd screen in 
   the OOo Presentation startup wizard.
"""

import gi
gi.require_version('Atspi', '2.0')
from gi.repository import Atspi
from macaroon.playback import *

sequence = MacroSequence()

######################################################################
# 1. Start ooimpress. Wait for the first screen of the startup wizard
#    to appear.
#
# BRAILLE LINE:  'soffice Application Presentation Wizard Dialog Presentation Wizard OptionPane Next >> Button'
# VISIBLE:  'Next >> Button', cursor=1
# SPEECH OUTPUT: 'Presentation Wizard'
# SPEECH OUTPUT: 'Next >> button'
#
sequence.append(WaitForWindowActivate("Presentation Wizard", None))
sequence.append(WaitForFocus("Next", acc_role=Atspi.Role.PUSH_BUTTON))

######################################################################
# 2. Press Return to get to the second screen of the startup wizard.
#
# BRAILLE LINE:  'soffice Application Presentation Wizard Dialog Presentation Wizard OptionPane Next >> Button'
# VISIBLE:  'Next >> Button', cursor=1
# SPEECH OUTPUT: 'Next >> button'
#
sequence.append(KeyComboAction("Return"))

######################################################################
# 3. Press Return to get to the final screen of the startup wizard.
#
# BRAILLE LINE:  'soffice Application Presentation Wizard Dialog Presentation Wizard OptionPane Create Button'
# VISIBLE:  'Create Button', cursor=1
# SPEECH OUTPUT: 'Next >> button'
# SPEECH OUTPUT: 'Create button'
#
sequence.append(KeyComboAction("Return"))
sequence.append(WaitForFocus("Create", acc_role=Atspi.Role.PUSH_BUTTON))

######################################################################
# 4. Press Return to start up ooimpress with an empty presentation.
#
# BRAILLE LINE:  'soffice Application Untitled1 - OpenOffice.org Impress Frame Untitled1 - OpenOffice.org Impress RootPane ScrollPane'
# VISIBLE:  'ScrollPane', cursor=1
# SPEECH OUTPUT: 'Untitled1 - OpenOffice.org Impress frame'
# SPEECH OUTPUT: 'panel'
# SPEECH OUTPUT: 'scroll pane'
#
sequence.append(KeyComboAction("Return"))
sequence.append(WaitForWindowActivate("Untitled1 - OpenOffice.org Impress", None))
sequence.append(WaitForFocus("", acc_role=Atspi.Role.SCROLL_PANE))

######################################################################
# 5. Enter Alt-f, Alt-c to close the presentation window.
#
sequence.append(KeyComboAction("<Alt>f"))
sequence.append(WaitForFocus("New", acc_role=Atspi.Role.MENU))

sequence.append(KeyComboAction("<Alt>c"))
sequence.append(WaitForFocus("Save", acc_role=Atspi.Role.PUSH_BUTTON))

######################################################################
# 6. Enter Tab and Return to discard the current changes.
#
sequence.append(KeyComboAction("Tab"))
sequence.append(WaitForFocus("Discard", acc_role=Atspi.Role.PUSH_BUTTON))

sequence.append(KeyComboAction("Return"))

######################################################################
# 7. Wait for things to get back to normal.
#
sequence.append(PauseAction(3000))

sequence.start()
