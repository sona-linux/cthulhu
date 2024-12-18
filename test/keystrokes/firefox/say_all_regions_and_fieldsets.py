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
    ["SPEECH OUTPUT: 'Line 1'",
     "SPEECH OUTPUT: 'foo'",
     "SPEECH OUTPUT: 'region'",
     "SPEECH OUTPUT: 'Line 2'",
     "SPEECH OUTPUT: 'leaving region.'",
     "SPEECH OUTPUT: 'form'",
     "SPEECH OUTPUT: 'Line 3'",
     "SPEECH OUTPUT: 'panel'",
     "SPEECH OUTPUT: 'Close'",
     "SPEECH OUTPUT: 'push button'",
     "SPEECH OUTPUT: 'Line 4'",
     "SPEECH OUTPUT: 'leaving panel.'",
     "SPEECH OUTPUT: 'leaving form.'",
     "SPEECH OUTPUT: 'form'",
     "SPEECH OUTPUT: 'Line 5'",
     "SPEECH OUTPUT: 'panel'",
     "SPEECH OUTPUT: 'Line 6'",
     "SPEECH OUTPUT: 'leaving panel.'",
     "SPEECH OUTPUT: 'leaving form.'",
     "SPEECH OUTPUT: 'Line 7'"]))

sequence.append(utils.AssertionSummaryAction())
sequence.start()
