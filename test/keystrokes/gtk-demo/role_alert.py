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
# Fork of Orca Screen Reader (GNOME)
# Original source: https://gitlab.gnome.org/GNOME/orca

"""Test of presentation of dialogs and alerts."""

from macaroon.playback import *
import utils

sequence = MacroSequence()

sequence.append(KeyComboAction("<Control>f"))
sequence.append(TypeAction("Dialog and Message Boxes"))
sequence.append(KeyComboAction("Return"))

sequence.append(utils.StartRecordingAction())
sequence.append(KeyComboAction("space"))
sequence.append(utils.AssertPresentationAction(
    "1. Information alert",
    ["BRAILLE LINE:  'gtk-demo application Information alert'",
     "     VISIBLE:  'Information alert', cursor=1",
     "BRAILLE LINE:  'gtk-demo application Information alert OK push button'",
     "     VISIBLE:  'OK push button', cursor=1",
     "SPEECH OUTPUT: 'Information alert.'",
     "SPEECH OUTPUT: 'This message box has been popped up the following",
     "number of times: 1'",
     "SPEECH OUTPUT: 'OK push button'"]))

sequence.append(KeyComboAction("Return"))
sequence.append(KeyComboAction("Down"))

sequence.append(KeyComboAction("Tab"))
sequence.append(TypeAction("Testing"))

sequence.append(KeyComboAction("Tab"))
sequence.append(TypeAction("Again"))

sequence.append(utils.StartRecordingAction())
sequence.append(KeyComboAction("<Alt>i"))
sequence.append(utils.AssertPresentationAction(
    "2. Entry 1",
    ["BRAILLE LINE:  'gtk-demo application Interactive Dialog dialog'",
     "     VISIBLE:  'Interactive Dialog dialog', cursor=1",
     "BRAILLE LINE:  'gtk-demo application Interactive Dialog dialog Entry 1 Testing $l'",
     "     VISIBLE:  'Entry 1 Testing $l', cursor=16",
     "SPEECH OUTPUT: 'Interactive Dialog'",
     "SPEECH OUTPUT: 'Entry 1 text.'",
     "SPEECH OUTPUT: 'Testing selected'"]))

sequence.append(utils.StartRecordingAction())
sequence.append(KeyComboAction("Tab"))
sequence.append(utils.AssertPresentationAction(
    "3. Entry 2",
    ["BRAILLE LINE:  'gtk-demo application Interactive Dialog dialog Entry 2 Again $l'",
     "     VISIBLE:  'Entry 2 Again $l', cursor=14",
     "BRAILLE LINE:  'gtk-demo application Interactive Dialog dialog Entry 2 Again $l'",
     "     VISIBLE:  'Entry 2 Again $l', cursor=14",
     "SPEECH OUTPUT: 'Entry 2 text.'",
     "SPEECH OUTPUT: 'Again selected'"]))

sequence.append(utils.StartRecordingAction())
sequence.append(KeyPressAction(0, None, "KP_Insert"))
sequence.append(KeyComboAction("KP_Enter"))
sequence.append(KeyReleaseAction(0, None, "KP_Insert"))
sequence.append(utils.AssertPresentationAction(
    "4. Title bar",
    ["BRAILLE LINE:  'Interactive Dialog'",
     "     VISIBLE:  'Interactive Dialog', cursor=0",
     "SPEECH OUTPUT: 'Interactive Dialog'"]))

sequence.append(utils.AssertionSummaryAction())
sequence.start()
