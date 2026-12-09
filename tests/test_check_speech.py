# Copyright (c) 2026 Storm Dragon
# SPDX-License-Identifier: GPL-3.0-or-later
"""Check strict builds and regression failure handling without live speech."""
import contextlib
import io
import json
from pathlib import Path
import re
import subprocess
import unittest
from unittest.mock import patch

import check_speech


class SpeechCheckTests(unittest.TestCase):
    def run_check(self, events, returnCode=0):
        result = subprocess.CompletedProcess([], returnCode, "\n".join(
            json.dumps(event) for event in events))
        with patch("check_speech.run_private_session", return_value=result) as run, \
                patch("check_speech.subprocess.run") as build, \
                contextlib.redirect_stdout(io.StringIO()), \
                contextlib.redirect_stderr(io.StringIO()):
            check_speech.run_checks(Path("/private/source"))
        self.buildCall = build.call_args
        return run.call_args

    def passing_events(self):
        return [{"Action": "pass", "Test": name} for name in check_speech.requiredTests]

    def test_selects_required_tests_from_standalone_snapshot(self):
        with patch.dict("os.environ", {"GOWORK": "/private/go.work",
                                       "GIT_DIR": "/private/other/.git"}):
            call = self.run_check(self.passing_events())
        command = call.args[0]
        pattern = command[command.index("-run") + 1]
        for name in check_speech.requiredTests:
            self.assertIsNotNone(re.search(pattern, name), name)
        self.assertIn("./internal/config", command)
        self.assertEqual(call.kwargs["env"]["GOWORK"], "off")
        self.assertNotIn("GIT_DIR", call.kwargs["env"])
        self.assertEqual(call.kwargs["cwd"], Path("/private/source"))

    def test_builds_all_commands_with_native_warnings_as_errors(self):
        with patch.dict("os.environ", {"CGO_CFLAGS": "-O3 -fPIC",
                                       "CGO_CXXFLAGS": "-O1", "CGO_ENABLED": "0"}):
            call = self.run_check(self.passing_events())
        build = self.buildCall
        self.assertEqual(build.args[0][:4], ["go", "build", "-tags", "brlapi"])
        self.assertEqual(build.args[0][-1], "./cmd/...")
        self.assertTrue(build.kwargs["check"])
        self.assertEqual(build.kwargs["cwd"], Path("/private/source"))
        env = build.kwargs["env"]
        self.assertEqual(env["GOWORK"], "off")
        self.assertEqual(env["CGO_ENABLED"], "1")
        self.assertEqual(env["CGO_CFLAGS"], "-O3 -fPIC -Wformat -Werror")
        self.assertEqual(env["CGO_CXXFLAGS"], "-O1 -Wformat -Werror")
        self.assertEqual(call.kwargs["env"], env)

    def test_failed_build_blocks_speech_checks(self):
        with patch("check_speech.subprocess.run", side_effect=subprocess.CalledProcessError(1, "go build")), \
                patch("check_speech.run_private_session") as speech, \
                contextlib.redirect_stdout(io.StringIO()):
            with self.assertRaises(subprocess.CalledProcessError):
                check_speech.run_checks(Path("/private/source"))
        speech.assert_not_called()

    def test_missing_required_test_fails(self):
        with self.assertRaisesRegex(RuntimeError, "speech regression check failed"):
            self.run_check(self.passing_events()[1:])

    def test_skipped_required_test_fails(self):
        events = self.passing_events()
        events[0]["Action"] = "skip"
        with self.assertRaisesRegex(RuntimeError, "speech regression check failed"):
            self.run_check(events)

    def test_process_failure_fails_even_when_required_tests_pass(self):
        with self.assertRaisesRegex(RuntimeError, "speech regression check failed"):
            self.run_check(self.passing_events(), returnCode=1)


if __name__ == "__main__":
    unittest.main()
