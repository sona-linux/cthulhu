#!/usr/bin/env python3
#
# Copyright (c) 2026 Stormux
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

"""Minimal sound playback helper used to isolate startup sound crashes."""

from __future__ import annotations

import argparse
import pathlib
import sys

import gi

gi.require_version('Gst', '1.0')
from gi.repository import Gst


def play_file(soundPath: str, timeoutSeconds: int = 10) -> int:
    available, _args = Gst.init_check(None)
    if not available:
        return 1

    player = Gst.ElementFactory.make('playbin', 'cthulhu-sound-helper')
    if player is None:
        return 1

    player.set_property('uri', pathlib.Path(soundPath).resolve().as_uri())
    player.set_state(Gst.State.PLAYING)

    bus = player.get_bus()
    if bus is None:
        player.set_state(Gst.State.NULL)
        return 1

    timeoutNs = int(timeoutSeconds * Gst.SECOND)
    try:
        message = bus.timed_pop_filtered(
            timeoutNs,
            Gst.MessageType.EOS | Gst.MessageType.ERROR
        )
        if message is None:
            return 1
        if message.type == Gst.MessageType.ERROR:
            return 1
        return 0
    finally:
        player.set_state(Gst.State.NULL)


def main() -> int:
    parser = argparse.ArgumentParser(add_help=False)
    parser.add_argument("--play-file")
    parser.add_argument("--timeout-seconds", type=int, default=10)
    args, _unknown = parser.parse_known_args()

    if args.play_file:
        return play_file(args.play_file, args.timeout_seconds)

    return 0


if __name__ == "__main__":
    raise SystemExit(main())
