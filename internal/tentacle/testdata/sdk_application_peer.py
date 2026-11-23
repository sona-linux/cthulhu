# Copyright (c) 2026 Storm Dragon
# SPDX-License-Identifier: GPL-3.0-or-later
"""Private application-extension conformance peer. Never injects input."""
import os
from pathlib import Path
import sys
sys.path.insert(0, str(Path(__file__).resolve().parents[3] / "sdk" / "python"))
from cthulhu_tentacle import Command, serve
from cthulhu_tentacle.session import SessionClient

automatic = os.environ["CTHULHU_PRIVATE_APPLICATION_PEER"] != "scope"
def handle(_cancelled, _arguments):
    if not automatic:
        return "scoped"
    return {"automation": {"actions": [{"kind": "move", "x": 5000, "y": 5000}]}, "done": True}

serve([Command("probe", "Application probe", "Application probe", handle,
               application="Example App", automation=automatic,
               presentation=automatic, interaction=automatic)], session_client=SessionClient())
