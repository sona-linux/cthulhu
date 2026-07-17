#!/usr/bin/env python3
#
# Copyright (c) 2026 Stormux
#
# This library is free software; you can redistribute it and/or
# modify it under the terms of the GNU Lesser General Public
# License as published by the Free Software Foundation; either
# version 2.1 of the License, or (at your option) any later version.

"""Tracks the lifetime of I38Lock's secure accessibility-feedback worker."""

from __future__ import annotations

import os
from typing import Any, Optional

from gi.repository import Gio, GLib

from . import debug


class ScreenLockMonitor:
    """Enters secure screen-reader mode while I38Lock owns its session-bus name."""

    BUS_NAME = "org.stormux.I38Lock1"
    TRUSTED_EXECUTABLE = "i38lock"

    def __init__(self, app: Any) -> None:
        self._app = app
        self._connection: Optional[Gio.DBusConnection] = None
        self._watch_id: int = 0
        self._is_running: bool = False
        self._is_active: bool = False

    def start(self) -> None:
        """Starts watching the session bus for I38Lock."""

        if self._is_running:
            return

        try:
            self._connection = Gio.bus_get_sync(Gio.BusType.SESSION, None)
        except Exception as error:
            msg = f"SCREEN LOCK MONITOR: Failed to connect to session bus: {error}"
            debug.printMessage(debug.LEVEL_WARNING, msg, True)
            return

        self._watch_id = Gio.bus_watch_name_on_connection(
            self._connection,
            self.BUS_NAME,
            Gio.BusNameWatcherFlags.NONE,
            self._on_name_appeared,
            self._on_name_vanished,
        )
        self._is_running = True
        debug.printMessage(debug.LEVEL_INFO, "SCREEN LOCK MONITOR: Started", True)

    def stop(self) -> None:
        """Stops watching I38Lock and releases any active secure state."""

        if self._watch_id:
            Gio.bus_unwatch_name(self._watch_id)
            self._watch_id = 0

        if self._is_active:
            self._set_active(False, schedule_focus_resync=False)

        self._connection = None
        self._is_running = False
        debug.printMessage(debug.LEVEL_INFO, "SCREEN LOCK MONITOR: Stopped", True)

    def is_running(self) -> bool:
        """Returns whether the D-Bus name watcher is running."""

        return self._is_running

    def is_active(self) -> bool:
        """Returns whether I38Lock currently owns its secure-state bus name."""

        return self._is_active

    def _set_active(self, active: bool, schedule_focus_resync: bool = True) -> None:
        if self._is_active == active:
            return

        self._is_active = active
        self._app.eventManager.set_screen_lock_active(
            active,
            schedule_focus_resync=schedule_focus_resync,
        )

    def _get_name_owner_pid(
        self,
        connection: Gio.DBusConnection,
        name_owner: str,
    ) -> Optional[int]:
        try:
            result = connection.call_sync(
                "org.freedesktop.DBus",
                "/org/freedesktop/DBus",
                "org.freedesktop.DBus",
                "GetConnectionUnixProcessID",
                GLib.Variant("(s)", (name_owner,)),
                GLib.VariantType("(u)"),
                Gio.DBusCallFlags.NONE,
                500,
                None,
            )
            return result.unpack()[0]
        except Exception as error:
            msg = f"SCREEN LOCK MONITOR: Failed to get owner PID for {name_owner}: {error}"
            debug.printMessage(debug.LEVEL_WARNING, msg, True)
            return None

    def _is_trusted_owner(self, connection: Gio.DBusConnection, name_owner: str) -> bool:
        pid = self._get_name_owner_pid(connection, name_owner)
        if pid is None:
            return False

        try:
            executable = os.path.basename(os.readlink(f"/proc/{pid}/exe"))
        except OSError as error:
            msg = f"SCREEN LOCK MONITOR: Failed to inspect owner PID {pid}: {error}"
            debug.printMessage(debug.LEVEL_WARNING, msg, True)
            return False

        if executable != self.TRUSTED_EXECUTABLE:
            msg = f"SCREEN LOCK MONITOR: Ignoring untrusted owner executable {executable}"
            debug.printMessage(debug.LEVEL_WARNING, msg, True)
            return False

        return True

    def _on_name_appeared(
        self,
        connection: Gio.DBusConnection,
        name: str,
        name_owner: str,
        _user_data: Optional[Any] = None,
    ) -> None:
        msg = f"SCREEN LOCK MONITOR: {name} appeared as {name_owner}"
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        if not self._is_trusted_owner(connection, name_owner):
            return
        self._set_active(True)

    def _on_name_vanished(
        self,
        _connection: Gio.DBusConnection,
        name: str,
        _user_data: Optional[Any] = None,
    ) -> None:
        msg = f"SCREEN LOCK MONITOR: {name} vanished"
        debug.printMessage(debug.LEVEL_INFO, msg, True)
        self._set_active(False)
