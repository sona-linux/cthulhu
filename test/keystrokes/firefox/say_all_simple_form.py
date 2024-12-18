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

"""Test of sayAll."""

from macaroon.playback import *
import utils

sequence = MacroSequence()

#sequence.append(WaitForDocLoad())
sequence.append(PauseAction(5000))

sequence.append(utils.StartRecordingAction())
sequence.append(KeyComboAction("KP_Add"))
sequence.append(utils.AssertPresentationAction(
    "1. KP_Add to do a SayAll",
    ["SPEECH OUTPUT: 'Type something here:'",
     "SPEECH OUTPUT: 'entry'",
     "SPEECH OUTPUT: 'Magic disappearing text trick:'",
     "SPEECH OUTPUT: 'entry'",
     "SPEECH OUTPUT: 'tab to me and I disappear'",
     "SPEECH OUTPUT: 'Tell me a secret:'",
     "SPEECH OUTPUT: 'password text'",
     "SPEECH OUTPUT: 'Tell me a little more about yourself:'",
     "SPEECH OUTPUT: 'entry'",
     "SPEECH OUTPUT: 'I am a monkey with a long tail. '",
     "SPEECH OUTPUT: '  I like to swing from trees and eat bananas. '",
     "SPEECH OUTPUT: '  I've recently taken up typing and plan to write my memoirs.",
     "'",
     "SPEECH OUTPUT: '",
     "     '",
     "SPEECH OUTPUT: 'Check one or more:'",
     "SPEECH OUTPUT: 'Red'",
     "SPEECH OUTPUT: 'check box'",
     "SPEECH OUTPUT: 'not checked'",
     "SPEECH OUTPUT: 'Red'",
     "SPEECH OUTPUT: 'clickable'",
     "SPEECH OUTPUT: 'Blue'",
     "SPEECH OUTPUT: 'check box'",
     "SPEECH OUTPUT: 'not checked'",
     "SPEECH OUTPUT: 'Blue'",
     "SPEECH OUTPUT: 'clickable'",
     "SPEECH OUTPUT: 'Green'",
     "SPEECH OUTPUT: 'check box'",
     "SPEECH OUTPUT: 'not checked'",
     "SPEECH OUTPUT: 'Green'",
     "SPEECH OUTPUT: 'clickable'",
     "SPEECH OUTPUT: 'Make a selection:'",
     "SPEECH OUTPUT: 'Water'",
     "SPEECH OUTPUT: 'combo box'",
     "SPEECH OUTPUT: 'Which sports do you like?'",
     "SPEECH OUTPUT: 'multi-select'",
     "SPEECH OUTPUT: 'List with 4 items'",
     "SPEECH OUTPUT: 'Dashing picture of Willie Walker'",
     "SPEECH OUTPUT: 'image'",
     "SPEECH OUTPUT: 'Ain't he handsome (please say yes)?'",
     "SPEECH OUTPUT: 'not selected'",
     "SPEECH OUTPUT: 'radio button'",
     "SPEECH OUTPUT: 'Yes'",
     "SPEECH OUTPUT: 'not selected'",
     "SPEECH OUTPUT: 'radio button'",
     "SPEECH OUTPUT: 'No'"]))

sequence.append(utils.AssertionSummaryAction())
sequence.start()
