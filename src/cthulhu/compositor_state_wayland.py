#!/usr/bin/env python3
#
# Copyright (c) 2026 Stormux
#
# This library is free software; you can redistribute it and/or
# modify it under the terms of the GNU Lesser General Public
# License as published by the Free Software Foundation; either
# version 2.1 of the License, or (at your option) any later version.

"""Wayland workspace backends for normalized compositor state tracking."""

from __future__ import annotations

import os
from collections.abc import Mapping, Sequence
from typing import Any

from .wayland_protocols import ext_workspace_v1
from .wnck_support import get_session_type


class NullWorkspaceBackend:
    """No-op backend used when no real workspace backend is available."""

    name = "null"

    def __init__(self) -> None:
        self._adapter = None

    def is_available(self, session_type: str | None = None) -> bool:
        return True

    def activate(self, adapter: Any = None) -> None:
        self._adapter = adapter

    def deactivate(self, adapter: Any = None) -> None:
        self._adapter = None


class WaylandSharedProtocolsBackend:
    """Runtime-optional backend for the ext-workspace shared Wayland protocol."""

    name = "wayland-shared-protocols"

    def __init__(
        self,
        *,
        environment: Mapping[str, str] | None = None,
        protocols: Any = None,
    ) -> None:
        self._environment = environment if environment is not None else os.environ
        self._protocols = protocols or ext_workspace_v1
        self._adapter = None
        self._display = None
        self._registry = None
        self._workspaceManager = None
        self._workspaceStates: dict[Any, dict[str, Any]] = {}
        self._activeWorkspace = None
        self._batchDirty = False

    def is_available(self, session_type: str | None = None) -> bool:
        effectiveSessionType = (session_type or get_session_type()).strip().lower()
        return (
            effectiveSessionType == "wayland"
            and bool((self._environment.get("WAYLAND_DISPLAY") or "").strip())
            and bool(self._protocols.has_runtime_support())
        )

    def activate(self, adapter: Any = None) -> None:
        self.deactivate()
        self._adapter = adapter
        sessionType = None
        getSessionType = getattr(adapter, "get_session_type", None)
        if callable(getSessionType):
            sessionType = getSessionType()

        if adapter is None or not self.is_available(sessionType):
            return

        displayClass = self._protocols.get_display_class()
        if displayClass is None:
            return

        try:
            self._display = displayClass()
            connect = getattr(self._display, "connect", None)
            if callable(connect):
                connect()
            get_registry = getattr(self._display, "get_registry", None)
            if not callable(get_registry):
                raise RuntimeError("Wayland display missing registry access")
            self._registry = get_registry()
            self._bind_listener(self._registry, "global", self._handle_registry_global)
            self._bind_listener(self._registry, "global_remove", self._handle_registry_global_remove)
            self._roundtrip()
        except Exception:
            self.deactivate()

    def deactivate(self, adapter: Any = None) -> None:
        self._activeWorkspace = None
        self._workspaceStates = {}
        self._batchDirty = False
        self._safe_close_proxy(self._workspaceManager)
        self._safe_close_proxy(self._registry)
        self._workspaceManager = None
        self._registry = None

        if self._display is not None:
            disconnect = getattr(self._display, "disconnect", None)
            if callable(disconnect):
                try:
                    disconnect()
                except Exception:
                    pass
        self._display = None
        self._adapter = None

    def _bind_listener(self, target: Any, event_name: str, callback: Any) -> bool:
        dispatcher = getattr(target, "dispatcher", None)
        if dispatcher is not None:
            try:
                dispatcher[event_name] = callback
                return True
            except Exception:
                pass

        add_listener = getattr(target, "add_listener", None)
        if callable(add_listener):
            try:
                add_listener(**{event_name: callback})
                return True
            except TypeError:
                try:
                    add_listener(event_name, callback)
                    return True
                except TypeError:
                    pass

        attributeName = f"on_{event_name}"
        if hasattr(target, attributeName):
            setattr(target, attributeName, callback)
            return True

        return False

    def _roundtrip(self) -> None:
        if self._display is None:
            return

        for methodName in ("roundtrip", "dispatch", "dispatch_pending"):
            method = getattr(self._display, methodName, None)
            if callable(method):
                method()
                break

    def _safe_close_proxy(self, proxy: Any) -> None:
        if proxy is None:
            return

        for methodName in ("destroy", "release"):
            method = getattr(proxy, methodName, None)
            if callable(method):
                try:
                    method()
                except Exception:
                    pass
                return

    def _handle_registry_global(self, *args: Any) -> None:
        if self._workspaceManager is not None:
            return

        globalName, interfaceName, interfaceVersion = self._parse_registry_global_args(args)
        if interfaceName != self._protocols.INTERFACE_NAME:
            return

        registry = self._registry
        if registry is None:
            return

        bindVersion = min(interfaceVersion, self._protocols.INTERFACE_VERSION)
        try:
            self._workspaceManager = self._protocols.bind_workspace_manager(
                registry,
                globalName,
                bindVersion,
            )
        except Exception:
            self._workspaceManager = None

        if self._workspaceManager is None:
            return

        self._bind_listener(self._workspaceManager, "workspace", self._handle_workspace_manager_workspace)
        self._bind_listener(self._workspaceManager, "done", self._handle_workspace_manager_done)
        self._bind_listener(self._workspaceManager, "finished", self._handle_workspace_manager_finished)

    def _handle_registry_global_remove(self, *args: Any) -> None:
        return

    def _handle_workspace_manager_workspace(self, *args: Any) -> None:
        workspaceHandle = args[-1] if args else None
        if workspaceHandle is None or workspaceHandle in self._workspaceStates:
            return

        self._workspaceStates[workspaceHandle] = {"active": False}
        self._bind_listener(workspaceHandle, "state", self._handle_workspace_state)
        self._bind_listener(workspaceHandle, "name", self._handle_workspace_name)
        self._bind_listener(workspaceHandle, "coordinates", self._handle_workspace_coordinates)
        self._bind_listener(workspaceHandle, "removed", self._handle_workspace_removed)

    def _handle_workspace_name(self, workspaceHandle: Any, name: str, *_args: Any) -> None:
        workspaceState = self._workspaceStates.setdefault(workspaceHandle, {"active": False})
        workspaceState["name"] = (name or "").strip()
        self._batchDirty = True

    def _handle_workspace_coordinates(self, workspaceHandle: Any, coordinates: Sequence[Any], *_args: Any) -> None:
        workspaceState = self._workspaceStates.setdefault(workspaceHandle, {"active": False})
        workspaceState["coordinates"] = tuple(coordinates or ())
        self._batchDirty = True

    def _handle_workspace_state(self, workspaceHandle: Any, stateValue: Any, value: Any = None, *_args: Any) -> None:
        workspaceState = self._workspaceStates.setdefault(workspaceHandle, {"active": False})
        workspaceState["active"] = self._workspace_is_active(stateValue, value)
        self._batchDirty = True

    def _handle_workspace_removed(self, workspaceHandle: Any, *_args: Any) -> None:
        self._workspaceStates.pop(workspaceHandle, None)
        if workspaceHandle is self._activeWorkspace:
            self._activeWorkspace = None
        self._batchDirty = True

    def _handle_workspace_manager_done(self, *_args: Any) -> None:
        if not self._batchDirty:
            return

        newActiveWorkspace = self._find_active_workspace()
        previousWorkspace = self._activeWorkspace
        transitionReason = "wayland-workspace-batch-done"
        transitionPayload = self._build_workspace_payload(
            newActiveWorkspace,
            previousWorkspace,
            is_transition_pending=True,
        )
        finalPayload = self._build_workspace_payload(
            newActiveWorkspace,
            previousWorkspace,
            is_transition_pending=False,
        )

        if previousWorkspace is not None and previousWorkspace is not newActiveWorkspace:
            self._emit_adapter_event("DESKTOP_TRANSITION_STARTED", transitionReason, transitionPayload)

        if previousWorkspace is not newActiveWorkspace or newActiveWorkspace is not None:
            self._emit_adapter_event("WORKSPACE_STATE_CHANGED", transitionReason, finalPayload)

        if previousWorkspace is not None and previousWorkspace is not newActiveWorkspace:
            self._emit_adapter_event("DESKTOP_TRANSITION_FINISHED", transitionReason, finalPayload)

        self._activeWorkspace = newActiveWorkspace
        self._batchDirty = False

    def _handle_workspace_manager_finished(self, *_args: Any) -> None:
        self._workspaceManager = None

    def _find_active_workspace(self) -> Any:
        for workspaceHandle, workspaceState in self._workspaceStates.items():
            if workspaceState.get("active"):
                return workspaceHandle
        return None

    def _workspace_is_active(self, stateValue: Any, value: Any = None) -> bool:
        if isinstance(stateValue, str):
            return stateValue.strip().lower() == "active" and bool(value)

        if isinstance(stateValue, Mapping):
            return bool(stateValue.get("active"))

        if isinstance(stateValue, Sequence) and not isinstance(stateValue, (str, bytes, bytearray)):
            return self._protocols.ACTIVE_STATE_VALUE in stateValue

        return bool(stateValue)

    def _build_workspace_payload(
        self,
        workspaceHandle: Any,
        previousWorkspaceHandle: Any,
        *,
        is_transition_pending: bool,
    ) -> dict[str, Any]:
        workspaceState = self._workspaceStates.get(workspaceHandle, {})
        previousWorkspaceState = self._workspaceStates.get(previousWorkspaceHandle, {})
        return {
            "workspace_handle": workspaceHandle,
            "workspace_token": self._workspace_token(workspaceHandle),
            "workspace_name": str(workspaceState.get("name", "") or ""),
            "workspace_coordinates": tuple(workspaceState.get("coordinates", ()) or ()),
            "previous_workspace_handle": previousWorkspaceHandle,
            "previous_workspace_token": self._workspace_token(previousWorkspaceHandle),
            "previous_workspace_name": str(previousWorkspaceState.get("name", "") or ""),
            "previous_workspace_coordinates": tuple(previousWorkspaceState.get("coordinates", ()) or ()),
            "is_transition_pending": is_transition_pending,
        }

    def _workspace_token(self, workspaceHandle: Any) -> str:
        if workspaceHandle is None:
            return ""
        return f"workspace:{id(workspaceHandle)}"

    def _emit_adapter_event(self, eventName: str, reason: str, payload: dict[str, Any]) -> None:
        if self._adapter is None:
            return

        handleWorkspaceEvent = getattr(self._adapter, "handle_workspace_event", None)
        if callable(handleWorkspaceEvent):
            handleWorkspaceEvent(eventName, reason=reason, payload=payload)
            return

        legacyHandler = getattr(self._adapter, "_handle_workspace_signal", None)
        if callable(legacyHandler):
            legacyHandler(eventName, payload)

    def _parse_registry_global_args(self, args: Sequence[Any]) -> tuple[int, str, int]:
        if len(args) >= 4:
            _, globalName, interfaceName, interfaceVersion = args[-4:]
        elif len(args) >= 3:
            globalName, interfaceName, interfaceVersion = args[-3:]
        else:
            return (-1, "", 0)

        try:
            parsedName = int(globalName)
        except (TypeError, ValueError):
            parsedName = -1

        try:
            parsedVersion = int(interfaceVersion)
        except (TypeError, ValueError):
            parsedVersion = self._protocols.INTERFACE_VERSION

        return parsedName, str(interfaceName or ""), parsedVersion
