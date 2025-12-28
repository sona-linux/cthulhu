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

"""Test of check menu items in Java's SwingSet2.
"""

import gi
gi.require_version('Atspi', '2.0')
from gi.repository import Atspi
from macaroon.playback import *
import utils

sequence = MacroSequence()

##########################################################################
# We wait for the demo to come up and for focus to be on the toggle button
#
#sequence.append(WaitForWindowActivate("SwingSet2",None))
sequence.append(WaitForFocus("", acc_role=Atspi.Role.TOGGLE_BUTTON))

sequence.append(PauseAction(5000))

sequence.append(KeyComboAction("F10"))
sequence.append(WaitForFocus("File", acc_role=Atspi.Role.MENU))
sequence.append(KeyComboAction("Right"))
sequence.append(WaitForFocus("Look & Feel", acc_role=Atspi.Role.MENU))
sequence.append(KeyComboAction("Right"))
sequence.append(WaitForFocus("Themes", acc_role=Atspi.Role.MENU))
sequence.append(KeyComboAction("Right"))
sequence.append(WaitForFocus("Options", acc_role=Atspi.Role.MENU))

########################################################################
# Go Down to the Enable Tool Tips menu item
#
sequence.append(utils.StartRecordingAction())
sequence.append(KeyComboAction("Down"))
sequence.append(WaitForFocus("Enable Tool Tips", 
                             acc_role=Atspi.Role.CHECK_BOX))
sequence.append(utils.AssertPresentationAction(
    "Enable Tool Tips checked check menu item",
    ["BRAILLE LINE:  'SwingSet2 Application SwingSet2 Frame RootPane LayeredPane Swing demo menu bar MenuBar <x> Enable Tool Tips CheckBox'",
     "     VISIBLE:  '<x> Enable Tool Tips CheckBox', cursor=1",
     "SPEECH OUTPUT: 'Enable Tool Tips check box checked'"]))

########################################################################
# Go Down to the Enable Drag Support menu item
#
sequence.append(utils.StartRecordingAction())
sequence.append(KeyComboAction("Down"))
sequence.append(WaitForFocus("Enable Drag Support", 
                             acc_role=Atspi.Role.CHECK_BOX))
sequence.append(utils.AssertPresentationAction(
    "Enable Drag Support unchecked menu item",
    ["BRAILLE LINE:  'SwingSet2 Application SwingSet2 Frame RootPane LayeredPane Swing demo menu bar MenuBar < > Enable Drag Support CheckBox'",
     "     VISIBLE:  '< > Enable Drag Support CheckBox', cursor=1",
     "SPEECH OUTPUT: 'Enable Drag Support check box not checked'"]))

########################################################################
# Do a basic "Where Am I" via KP_Enter.
#
sequence.append(utils.StartRecordingAction())
sequence.append(KeyComboAction("KP_Enter"))
sequence.append(PauseAction(3000))
sequence.append(utils.AssertPresentationAction(
    "Enable Drag Support unchecked menu item Where Am I",
    ["BRAILLE LINE:  'SwingSet2 Application SwingSet2 Frame RootPane LayeredPane Swing demo menu bar MenuBar < > Enable Drag Support CheckBox'",
     "     VISIBLE:  '< > Enable Drag Support CheckBox', cursor=1",
     "SPEECH OUTPUT: 'Enable Drag Support check box not checked.'",
     "SPEECH OUTPUT: 'D'",
     "SPEECH OUTPUT: 'Enable or disable drag support'"]))

########################################################################
# Check the menu item.
# 
sequence.append(TypeAction(" "))
sequence.append(WaitAction("object:state-changed:checked", None,
                           None, Atspi.Role.CHECK_BOX, 5000))

########################################################################
# Go directly back to the checked menu item.
#
sequence.append(KeyComboAction("<Alt>p"))
sequence.append(WaitForFocus("", acc_role=Atspi.Role.TOGGLE_BUTTON))

sequence.append(utils.StartRecordingAction())
sequence.append(KeyComboAction("Down"))
sequence.append(WaitForFocus("Enable Drag Support", 
                             acc_role=Atspi.Role.CHECK_BOX))
sequence.append(utils.AssertPresentationAction(
    "Enable Drag Support checked menu item",
    ["BRAILLE LINE:  'SwingSet2 Application SwingSet2 Frame RootPane LayeredPane Swing demo menu bar MenuBar <x> Enable Drag Support CheckBox'",
     "     VISIBLE:  '<x> Enable Drag Support CheckBox', cursor=1",
     "SPEECH OUTPUT: 'Enable Drag Support check box checked'"]))

########################################################################
# Do a basic "Where Am I" via KP_Enter.
#
sequence.append(utils.StartRecordingAction())
sequence.append(KeyComboAction("KP_Enter"))
sequence.append(PauseAction(3000))
sequence.append(utils.AssertPresentationAction(
    "Enable Drag Support checked menu item Where Am I",
    ["BRAILLE LINE:  'SwingSet2 Application SwingSet2 Frame RootPane LayeredPane Swing demo menu bar MenuBar <x> Enable Drag Support CheckBox'",
     "     VISIBLE:  '<x> Enable Drag Support CheckBox', cursor=1",
     "SPEECH OUTPUT: 'Enable Drag Support check box checked.'",
     "SPEECH OUTPUT: 'D'",
     "SPEECH OUTPUT: 'Enable or disable drag support'"]))

########################################################################
# Uncheck the menu item.
#
sequence.append(TypeAction(" "))

# Just a little extra wait to let some events get through.
#
sequence.append(PauseAction(3000))

sequence.append(utils.AssertionSummaryAction())

sequence.start()
