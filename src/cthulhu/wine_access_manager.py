"""Manages one Cthulhu Wine accessibility helper per active prefix."""

from __future__ import annotations

import os
from pathlib import Path
import shutil
import subprocess
import time
from typing import Optional

from . import debug
from . import cthulhu_platform


class PrefixProcess:
    """Tracks a helper process and restart state for one Wine prefix."""

    def __init__(self) -> None:
        self.process: Optional[subprocess.Popen] = None
        self.lastSeen = 0.0
        self.startedAt = 0.0
        self.failures = 0
        self.nextStart = 0.0


class WineAccessManager:
    """Discovers Wine processes and supervises prefix-scoped helpers."""

    POLL_INTERVAL_MS = 2000
    IDLE_GRACE_SECONDS = 10.0
    MAX_BACKOFF_SECONDS = 60.0
    MANAGED_ENVIRONMENT_KEY = "CTHULHU_WINE_ACCESS_MANAGED"

    def __init__(self, helperPath: Optional[str] = None) -> None:
        self.helperPath = helperPath or self._find_helper()
        self.prefixes: dict[str, PrefixProcess] = {}
        self.dialogReaderEnabled = True
        self.controllerEnabled = True

    @staticmethod
    def _find_helper() -> Optional[str]:
        configured = os.environ.get("CTHULHU_WINE_ACCESS_HELPER")
        if configured and os.access(configured, os.X_OK):
            return configured
        installed = os.path.join(
            cthulhu_platform.prefix,
            "libexec",
            "cthulhu",
            "wine",
            "cthulhu-wine-access.exe",
        )
        if os.access(installed, os.X_OK):
            return installed
        return shutil.which("cthulhu-wine-access.exe")

    @staticmethod
    def _read_environ(pid: int) -> dict[str, str]:
        try:
            raw = Path(f"/proc/{pid}/environ").read_bytes()
        except (OSError, PermissionError):
            return {}
        result = {}
        for entry in raw.split(b"\0"):
            if b"=" not in entry:
                continue
            key, value = entry.split(b"=", 1)
            result[key.decode(errors="replace")] = value.decode(errors="replace")
        return result

    @staticmethod
    def _prefix_from_environ(environment: dict[str, str]) -> Optional[str]:
        prefix = environment.get("WINEPREFIX")
        if not prefix:
            compatPath = environment.get("STEAM_COMPAT_DATA_PATH")
            if compatPath:
                prefix = os.path.join(compatPath, "pfx")
        if not prefix:
            return None
        return os.path.realpath(os.path.expanduser(prefix))

    @staticmethod
    def _loader_for_process(pid: int, environment: dict[str, str]) -> Optional[str]:
        configured = environment.get("WINELOADER")
        if configured and os.access(configured, os.X_OK):
            return configured
        try:
            executable = os.readlink(f"/proc/{pid}/exe")
        except OSError:
            return None
        name = os.path.basename(executable).lower()
        if name in {"wine", "wine64"}:
            return executable
        if name in {"wine-preloader", "wine64-preloader"}:
            loaderName = name.removesuffix("-preloader")
            loader = os.path.join(os.path.dirname(executable), loaderName)
            if os.access(loader, os.X_OK):
                return loader
        return None

    def discover_prefixes(self) -> dict[str, tuple[dict[str, str], Optional[str]]]:
        """Returns active prefixes with the environment and loader that created them."""

        discovered = {}
        ownUid = os.getuid()
        helperPids = {
            state.process.pid
            for state in self.prefixes.values()
            if state.process is not None and state.process.poll() is None
        }
        for entry in Path("/proc").iterdir():
            if not entry.name.isdigit():
                continue
            try:
                if entry.stat().st_uid != ownUid:
                    continue
            except OSError:
                continue
            pid = int(entry.name)
            if pid in helperPids:
                continue
            environment = self._read_environ(pid)
            if environment.get(self.MANAGED_ENVIRONMENT_KEY) == "1":
                continue
            prefix = self._prefix_from_environ(environment)
            if prefix is None:
                continue
            loader = self._loader_for_process(pid, environment)
            if loader is None:
                continue
            previous = discovered.get(prefix)
            if previous is None:
                discovered[prefix] = (environment, loader)
        return discovered

    def poll(self) -> bool:
        """Reconciles helper processes with currently active Wine prefixes."""

        if not self.helperPath:
            return True
        now = time.monotonic()
        discovered = self.discover_prefixes()
        for prefix, (environment, loader) in discovered.items():
            state = self.prefixes.setdefault(prefix, PrefixProcess())
            state.lastSeen = now
            self._ensure_running(prefix, state, environment, loader, now)
        for prefix, state in list(self.prefixes.items()):
            self._record_exit(state, now)
            if prefix not in discovered and now - state.lastSeen >= self.IDLE_GRACE_SECONDS:
                self._stop(state)
                del self.prefixes[prefix]
        return True

    def _ensure_running(
        self,
        prefix: str,
        state: PrefixProcess,
        sourceEnvironment: dict[str, str],
        loader: Optional[str],
        now: float,
    ) -> None:
        self._record_exit(state, now)
        if state.process is not None or now < state.nextStart:
            return
        environment = os.environ.copy()
        for key in ("DISPLAY", "WAYLAND_DISPLAY", "XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS"):
            if sourceEnvironment.get(key):
                environment[key] = sourceEnvironment[key]
        environment["WINEPREFIX"] = prefix
        environment[self.MANAGED_ENVIRONMENT_KEY] = "1"
        if loader:
            environment["WINELOADER"] = loader
        command = [self.helperPath]
        if not self.dialogReaderEnabled:
            command.append("--no-dialog-reader")
        if not self.controllerEnabled:
            command.append("--no-controller")
        try:
            state.process = subprocess.Popen(
                command,
                env=environment,
                stdin=subprocess.DEVNULL,
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL,
                start_new_session=True,
            )
            state.startedAt = now
            debug.print_message(
                debug.LEVEL_INFO, f"WINE ACCESS: Started helper for {prefix}", True
            )
        except OSError as error:
            state.failures += 1
            state.nextStart = now + min(2 ** state.failures, self.MAX_BACKOFF_SECONDS)
            debug.print_message(
                debug.LEVEL_WARNING, f"WINE ACCESS: Failed to start helper: {error}", True
            )

    def _record_exit(self, state: PrefixProcess, now: float) -> None:
        if state.process is None or state.process.poll() is None:
            return
        runtime = now - state.startedAt
        state.process = None
        state.failures = state.failures + 1 if runtime < 10.0 else 0
        state.nextStart = now + min(2 ** state.failures, self.MAX_BACKOFF_SECONDS)

    @staticmethod
    def _stop(state: PrefixProcess) -> None:
        if state.process is None or state.process.poll() is not None:
            state.process = None
            return
        state.process.terminate()
        try:
            state.process.wait(timeout=2.0)
        except subprocess.TimeoutExpired:
            state.process.kill()
        state.process = None

    def shutdown(self) -> None:
        """Stops all managed helper processes."""

        for state in self.prefixes.values():
            self._stop(state)
        self.prefixes.clear()
