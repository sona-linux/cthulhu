#!/usr/bin/env python3
#
# Copyright (c) 2024 Stormux
# Copyright (c) 2023 Igalia, S.L.
# Author: Joanmarie Diggs <jdiggs@igalia.com>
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

"""Braille Generator for Sleep Mode. Does nothing."""

__id__        = "$Id$"
__version__   = "$Revision$"
__date__      = "$Date$"
__copyright__ = "Copyright (c) 2024 Stormux"
__license__   = "LGPL"

import cthulhu.debug as debug
import cthulhu.braille_generator as braille_generator

class BrailleGenerator(braille_generator.BrailleGenerator):
    """Braille Generator for Sleep Mode. Does nothing."""

    def generateBraille(self, obj, **args):
        """Generates braille for the given object. Returns empty list in sleep mode."""
        msg = "SLEEP MODE BRAILLE GENERATOR: Generating nothing."
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        return []