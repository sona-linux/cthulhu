#!/usr/bin/env python3
# Copyright (c) 2026 Storm Dragon
# Authors: Storm Dragon, Angus Kola
# SPDX-License-Identifier: GPL-3.0-or-later
"""Launch native tests with disposable runtime sockets and private D-Bus."""
import errno
import os
import subprocess
import sys
import tempfile
import time


def run_private_session(command, *, env, **kwargs):
    """Keep activated services away from the desktop's runtime sockets."""
    if not command or command[0] not in ("dbus-run-session", "xvfb-run"):
        raise ValueError("Start the private session with xvfb-run or dbus-run-session")
    if "dbus-run-session" not in command:
        raise ValueError("A private session requires dbus-run-session")
    if "xvfb-run" in command and command.index("xvfb-run") > command.index("dbus-run-session"):
        raise ValueError("Start Xvfb before D-Bus so activated services inherit the private display")

    # Keep this path short: AT-SPI falls back from named sockets if its
    # generated socket path is 100 bytes or longer.
    runtime = tempfile.TemporaryDirectory(prefix="cth-run-", dir="/tmp")
    try:
        sessionEnv = dict(env, XDG_RUNTIME_DIR=runtime.name)
        for name in ("DBUS_SESSION_BUS_ADDRESS", "DBUS_STARTER_ADDRESS", "DBUS_STARTER_BUS_TYPE",
                     "AT_SPI_BUS_ADDRESS", "WAYLAND_DISPLAY"):
            sessionEnv.pop(name, None)
        return subprocess.run(command, env=sessionEnv, **kwargs)
    finally:
        # Activated document portals tear down their FUSE mount after D-Bus
        # exits. Wait for that teardown instead of hiding a test's result with
        # a transient disconnected-mount error, or ignoring cleanup failures.
        deadline = time.monotonic() + 5
        while True:
            try:
                runtime.cleanup()
                break
            except OSError as error:
                if error.errno not in (errno.ENOTCONN, errno.ECONNABORTED, errno.EBUSY, errno.EPERM) or time.monotonic() >= deadline:
                    raise
                time.sleep(0.05)


def main():
    if len(sys.argv) < 2:
        sys.exit("Usage: native_test_session.py COMMAND [ARG ...]")
    result = run_private_session(
        ["xvfb-run", "-a", "dbus-run-session", "--", *sys.argv[1:]], env=os.environ)
    return result.returncode


if __name__ == "__main__":
    sys.exit(main())
