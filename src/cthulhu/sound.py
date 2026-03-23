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

"""Utilities for playing sounds."""

__id__        = "$Id:$"
__version__   = "$Revision:$"
__date__      = "$Date:$"
__copyright__ = "Copyright (c) 2016 Cthulhu Team"
__license__   = "LGPL"

import gi
from gi.repository import GLib
from typing import Optional, Any

try:
    gi.require_version('Gst', '1.0')
    from gi.repository import Gst
except Exception:
    _gstreamerAvailable: bool = False
else:
    _gstreamerAvailable, args = Gst.init_check(None)

from . import debug
from . import settings
from .sound_generator import Icon, Tone

_soundSystemFailureReason: Optional[str] = None

class Player:
    """Plays Icons and Tones."""

    def __init__(self) -> None:
        self._initialized: bool = False
        self._source: Optional[Any] = None  # Optional[Gst.Element]
        self._volume: Optional[Any] = None  # Optional[Gst.Element]
        self._sink: Optional[Any] = None  # Optional[Gst.Element]
        self._player: Optional[Any] = None  # Optional[Gst.Element]
        self._pipeline: Optional[Any] = None  # Optional[Gst.Pipeline]

        if not _gstreamerAvailable:
            msg = 'SOUND ERROR: Gstreamer is not available'
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return

        self.init()

    def _onPlayerMessage(self, bus: Any, message: Any) -> None:  # bus: Gst.Bus, message: Gst.Message
        if message.type == Gst.MessageType.EOS:
            self._player.set_state(Gst.State.NULL)
        elif message.type == Gst.MessageType.ERROR:
            self._player.set_state(Gst.State.NULL)
            error, info = message.parse_error()
            msg = f'SOUND ERROR: {error}'
            debug.printMessage(debug.LEVEL_INFO, msg, True)

    def _onPipelineMessage(self, bus: Any, message: Any) -> None:  # bus: Gst.Bus, message: Gst.Message
        if message.type == Gst.MessageType.EOS:
            self._pipeline.set_state(Gst.State.NULL)
        elif message.type == Gst.MessageType.ERROR:
            self._pipeline.set_state(Gst.State.NULL)
            error, info = message.parse_error()
            msg = f'SOUND ERROR: {error}'
            debug.printMessage(debug.LEVEL_INFO, msg, True)

    def _onTimeout(self, element: Any) -> bool:  # element: Gst.Element
        element.set_state(Gst.State.NULL)
        return False

    @staticmethod
    def _get_configured_volume() -> float:
        """Returns the configured sound volume with a safe fallback."""

        try:
            from . import cthulhu
            if cthulhu.cthulhuApp is not None:
                volume = cthulhu.cthulhuApp.settingsManager.getSetting('soundVolume')
                return max(0.0, float(volume))
        except Exception:
            pass

        return max(0.0, float(settings.soundVolume))

    def _playIcon(self, icon: Icon, interrupt: bool = True) -> None:
        """Plays a sound icon, interrupting the current play first unless specified."""

        if not self._player:
            return

        if interrupt:
            self._player.set_state(Gst.State.NULL)

        self._player.set_property('volume', self._get_configured_volume())
        self._player.set_property('uri', f'file://{icon.path}')
        self._player.set_state(Gst.State.PLAYING)

    def _playIconAndWait(self, icon: Icon, interrupt: bool = True, timeout_seconds: Optional[int] = 10) -> bool:
        """Plays a sound icon and waits for completion."""

        if not self._player:
            return False

        if interrupt:
            self._player.set_state(Gst.State.NULL)

        self._player.set_property('volume', self._get_configured_volume())
        self._player.set_property('uri', f'file://{icon.path}')
        self._player.set_state(Gst.State.PLAYING)

        bus = self._player.get_bus()
        if not bus:
            return False

        if timeout_seconds is None:
            timeout_ns = Gst.CLOCK_TIME_NONE
        else:
            timeout_ns = int(timeout_seconds * Gst.SECOND)

        message = bus.timed_pop_filtered(
            timeout_ns,
            Gst.MessageType.EOS | Gst.MessageType.ERROR
        )
        if message and message.type == Gst.MessageType.ERROR:
            error, info = message.parse_error()
            msg = f'SOUND ERROR: {error}'
            debug.printMessage(debug.LEVEL_INFO, msg, True)

        self._player.set_state(Gst.State.NULL)
        return message is not None and message.type == Gst.MessageType.EOS

    def _playTone(self, tone: Tone, interrupt: bool = True) -> None:
        """Plays a tone, interrupting the current play first unless specified."""

        if not self._pipeline or not self._source:
            return

        if interrupt:
            self._pipeline.set_state(Gst.State.NULL)

        self._pipeline.set_state(Gst.State.NULL)
        if self._volume is not None:
            self._volume.set_property('volume', tone.volume)
            self._source.set_property('volume', 1.0)
        else:
            self._source.set_property('volume', tone.volume)
        self._source.set_property('freq', tone.frequency)
        self._source.set_property('wave', tone.wave)
        self._pipeline.set_state(Gst.State.PLAYING)
        duration = int(1000 * tone.duration)
        GLib.timeout_add(duration, self._onTimeout, self._pipeline)

    def init(self) -> None:
        """(Re)Initializes the Player."""

        if self._initialized:
            return

        if not _gstreamerAvailable:
            return

        self._player = Gst.ElementFactory.make('playbin', 'player')
        if self._player is None:
            msg = 'SOUND ERROR: Gstreamer is available, but player is None'
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return

        bus = self._player.get_bus()
        bus.add_signal_watch()
        bus.connect("message", self._onPlayerMessage)

        self._pipeline = Gst.Pipeline(name='cthulhu-pipeline')
        bus = self._pipeline.get_bus()
        bus.add_signal_watch()
        bus.connect("message", self._onPipelineMessage)

        self._source = Gst.ElementFactory.make('audiotestsrc', 'src')
        self._volume = Gst.ElementFactory.make('volume', 'volume')
        self._sink = Gst.ElementFactory.make('autoaudiosink', 'output')
        if self._source is None or self._sink is None:
            return

        self._pipeline.add(self._source)
        if self._volume is not None:
            self._pipeline.add(self._volume)
        self._pipeline.add(self._sink)
        if self._volume is not None:
            self._source.link(self._volume)
            self._volume.link(self._sink)
        else:
            self._source.link(self._sink)

        self._initialized = True

    def play(self, item, interrupt=True):
        """Plays a sound, interrupting the current play first unless specified."""

        if isinstance(item, Icon):
            self._playIcon(item, interrupt)
        elif isinstance(item, Tone):
            self._playTone(item, interrupt)
        else:
            tokens = ["SOUND ERROR:", item, "is not an Icon or Tone"]
            debug.printTokens(debug.LEVEL_INFO, tokens, True)

    def playAndWait(self, item, interrupt=True, timeout_seconds=10):
        """Plays a sound and blocks until completion or timeout."""

        if not self._player:
            if _gstreamerAvailable and not self._initialized:
                self.init()
            if not self._player:
                return False

        if isinstance(item, Icon):
            return self._playIconAndWait(
                item,
                interrupt=interrupt,
                timeout_seconds=timeout_seconds
            )

        self.play(item, interrupt)
        return False

    def stop(self, element=None):
        """Stops play."""

        if not _gstreamerAvailable:
            return

        if element:
            element.set_state(Gst.State.NULL)
            return

        if self._player:
            self._player.set_state(Gst.State.NULL)

        if self._pipeline:
            self._pipeline.set_state(Gst.State.NULL)

    def shutdown(self):
        """Shuts down the sound utilities."""

        global _gstreamerAvailable
        if not _gstreamerAvailable:
            return

        self.stop()
        self._initialized = False
        _gstreamerAvailable = False

_player = Player()

def getPlayer():
    return _player

def disableSoundSystem(reason: str) -> None:
    global _soundSystemFailureReason

    if _soundSystemFailureReason == reason:
        return

    _soundSystemFailureReason = reason
    msg = f"SOUND: Disabling sound system. Reason: {reason}"
    debug.printMessage(debug.LEVEL_INFO, msg, True)

def getSoundSystemFailureReason() -> Optional[str]:
    return _soundSystemFailureReason

def isSoundSystemAvailable() -> bool:
    return _soundSystemFailureReason is None
