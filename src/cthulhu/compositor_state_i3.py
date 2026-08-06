#!/usr/bin/env python3
#
# Copyright (c) 2026 Stormux
#
# This library is free software; you can redistribute it and/or
# modify it under the terms of the GNU Lesser General Public
# License as published by the Free Software Foundation; either
# version 2.1 of the License, or (at your option) any later version.

"""Optional i3 IPC backend for authoritative X11 workspace and focus state."""

from __future__ import annotations

import importlib
import threading
from collections.abc import Mapping
from typing import Any, Optional

from gi.repository import GLib

from . import debug
from .compositor_state_types import (
    DESKTOP_TRANSITION_FINISHED,
    DESKTOP_TRANSITION_STARTED,
    WORKSPACE_STATE_CHANGED,
)
from .wnck_support import get_session_type


class I3WorkspaceBackend:
    """Tracks the focused i3 workspace and its real foreground X11 window."""

    name = "i3-ipc"

    def __init__(self, *, i3ipc_module: Any = None) -> None:
        self._i3ipc = i3ipc_module
        self._connection: Any = None
        self._emitSignal: Any = None
        self._eventThread: Optional[threading.Thread] = None
        self._active = False
        self._lastContext: Optional[tuple[Any, ...]] = None

    def is_available(self, session_type: str | None = None) -> bool:
        effectiveSessionType = (session_type or get_session_type()).strip().lower()
        if effectiveSessionType != "x11":
            return False

        if self._i3ipc is None:
            try:
                self._i3ipc = importlib.import_module("i3ipc")
            except ImportError:
                return False

        return self._ensure_connection()

    def activate(self, emit_signal: Any = None) -> None:
        self.deactivate()
        self._emitSignal = emit_signal
        if emit_signal is None or not self.is_available():
            return

        self._active = True
        self._subscribe()
        self._refresh_context("activate", transition=False)
        self._eventThread = threading.Thread(
            target=self._run_event_loop,
            name="cthulhu-i3-ipc",
            daemon=True,
        )
        self._eventThread.start()

    def deactivate(self, emit_signal: Any = None) -> None:
        self._active = False
        connection = self._connection
        if connection is not None:
            quitLoop = getattr(connection, "main_quit", None)
            if callable(quitLoop):
                try:
                    quitLoop()
                except Exception:
                    pass

            commandSocket = getattr(connection, "_cmd_socket", None)
            if commandSocket is not None:
                try:
                    commandSocket.close()
                except Exception:
                    pass

        self._connection = None
        self._eventThread = None
        self._emitSignal = None
        self._lastContext = None

    def refresh_context(self, reason: str) -> None:
        """Refreshes the cached i3 focus context without emitting a transition."""

        self._refresh_context(reason, transition=False)

    def _ensure_connection(self) -> bool:
        if self._connection is not None:
            return True
        if self._i3ipc is None:
            return False

        connectionClass = getattr(self._i3ipc, "Connection", None)
        if not callable(connectionClass):
            return False

        try:
            try:
                self._connection = connectionClass(auto_reconnect=True)
            except TypeError:
                self._connection = connectionClass()
            self._connection.get_workspaces()
        except Exception as error:
            self._connection = None
            msg = f"COMPOSITOR STATE: i3 IPC unavailable: {error}"
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            return False

        return True

    def _subscribe(self) -> None:
        if self._connection is None or self._i3ipc is None:
            return

        onEvent = getattr(self._connection, "on", None)
        eventType = getattr(self._i3ipc, "Event", None)
        if not callable(onEvent) or eventType is None:
            return

        onEvent(eventType.WORKSPACE, self._handle_ipc_event)
        onEvent(eventType.WINDOW, self._handle_ipc_event)

    def _run_event_loop(self) -> None:
        connection = self._connection
        runLoop = getattr(connection, "main", None)
        if not callable(runLoop):
            return

        try:
            runLoop()
        except Exception as error:
            if self._active:
                msg = f"COMPOSITOR STATE: i3 IPC event loop stopped: {error}"
                debug.printMessage(debug.LEVEL_WARNING, msg, True)

    def _handle_ipc_event(self, _connection: Any, event: Any) -> None:
        if not self._active:
            return

        change = str(getattr(event, "change", "") or "changed")
        GLib.idle_add(self._refresh_context, f"i3-{change}", True)

    def _query_context(self) -> tuple[set[str], dict[str, Any]]:
        if self._connection is None:
            raise RuntimeError("i3 IPC is not connected")

        workspaceReplies = self._connection.get_workspaces()
        focusedReply = next(
            (workspace for workspace in workspaceReplies if bool(getattr(workspace, "focused", False))),
            None,
        )
        if focusedReply is None:
            raise RuntimeError("i3 did not report a focused workspace")

        workspaceName = str(getattr(focusedReply, "name", "") or "").strip()
        if not workspaceName:
            raise RuntimeError("i3 focused workspace has no name")

        tree = self._connection.get_tree()
        focusedWorkspace = next(
            (
                workspace
                for workspace in tree.workspaces()
                if str(getattr(workspace, "name", "") or "") == workspaceName
            ),
            None,
        )
        if focusedWorkspace is None:
            raise RuntimeError(f"i3 tree is missing focused workspace {workspaceName}")

        windowNodes = [
            node
            for node in focusedWorkspace
            if self._positive_window_id(getattr(node, "window", None)) is not None
        ]
        focusedNode = tree.find_focused()
        focusedWindowId: Optional[int] = None
        focusedWindowTitle = ""
        if focusedNode is not None and focusedNode.workspace() is focusedWorkspace:
            focusedWindowId = self._positive_window_id(getattr(focusedNode, "window", None))
            if focusedWindowId is not None:
                focusedWindowTitle = str(
                    getattr(focusedNode, "window_title", None)
                    or getattr(focusedNode, "name", None)
                    or ""
                ).strip()

        payload = {
            "focused_window_id": focusedWindowId,
            "focused_window_title": focusedWindowTitle,
            "focused_workspace_empty": not windowNodes,
        }
        return {workspaceName}, payload

    @staticmethod
    def _positive_window_id(value: Any) -> Optional[int]:
        try:
            windowId = int(value)
        except (TypeError, ValueError):
            return None
        return windowId if windowId > 0 else None

    def _refresh_context(self, reason: str, transition: bool = True) -> bool:
        if not self._active:
            return False

        try:
            workspaceIds, payload = self._query_context()
        except Exception as error:
            msg = f"COMPOSITOR STATE: Could not query i3 context: {error}"
            debug.printMessage(debug.LEVEL_INFO, msg, True)
            unknownPayload = {
                "focused_window_id": None,
                "focused_window_title": "",
                "focused_workspace_empty": None,
            }
            self._lastContext = None
            self._emit_signal(
                WORKSPACE_STATE_CHANGED,
                set(),
                f"{reason}: i3-context-unknown",
                unknownPayload,
            )
            return False

        context = (
            frozenset(workspaceIds),
            payload["focused_window_id"],
            payload["focused_window_title"],
            payload["focused_workspace_empty"],
        )
        if context == self._lastContext:
            return False
        self._lastContext = context

        if transition:
            self._emit_signal(DESKTOP_TRANSITION_STARTED, workspaceIds, reason, payload)
        self._emit_signal(WORKSPACE_STATE_CHANGED, workspaceIds, reason, payload)
        if transition:
            self._emit_signal(DESKTOP_TRANSITION_FINISHED, workspaceIds, reason, payload)
        return False

    def _emit_signal(
        self,
        signalType: str,
        workspaceIds: set[str],
        reason: str,
        payload: Mapping[str, Any],
    ) -> None:
        if callable(self._emitSignal):
            self._emitSignal(signalType, workspaceIds, reason, dict(payload))
