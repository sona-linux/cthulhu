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
    def run_check(self, events, returnCode=0, *, emulatedArm64=False):
        result = subprocess.CompletedProcess([], returnCode, "\n".join(
            json.dumps(event) for event in events))
        with patch("check_speech.run_private_session", return_value=result) as run, \
                patch("check_speech.subprocess.run") as build, \
                contextlib.redirect_stdout(io.StringIO()), \
                contextlib.redirect_stderr(io.StringIO()):
            build.return_value.stdout = "arm64\n"
            check_speech.run_checks(Path("/private/source"), emulatedArm64=emulatedArm64)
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

    def test_race_coverage_is_required_by_default(self):
        call = self.run_check(self.passing_events())
        self.assertIn("-race", call.args[0])
        self.assertIn("-timeout=60s", call.args[0])

    def test_emulated_arm64_runs_all_required_tests_without_race(self):
        call = self.run_check(self.passing_events(), emulatedArm64=True)
        self.assertNotIn("-race", call.args[0])
        self.assertIn("-timeout=5m", call.args[0])
        with self.assertRaisesRegex(RuntimeError, "speech regression check failed"):
            self.run_check(self.passing_events()[1:], emulatedArm64=True)

    def test_emulated_mode_rejects_an_amd64_toolchain_before_building(self):
        with patch("check_speech.subprocess.run", return_value=subprocess.CompletedProcess([], 0, "amd64\n")) as run, \
                patch("check_speech.run_private_session") as speech:
            with self.assertRaisesRegex(RuntimeError, "requires an ARM64"):
                check_speech.run_checks(Path("/private/source"), emulatedArm64=True)
        self.assertEqual(run.call_count, 1)
        speech.assert_not_called()

    def test_emulated_mode_cannot_weaken_the_pre_push_check(self):
        with patch("sys.argv", ["check_speech.py", "--pre-push", "--emulated-arm64"]), \
                patch("check_speech.check_push") as push, \
                contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual(check_speech.main(), 1)
        push.assert_not_called()

    def test_pre_push_accepts_git_remote_arguments(self):
        with patch("sys.argv", ["check_speech.py", "--pre-push", "origin", "https://example.invalid/project.git"]), \
                patch("check_speech.check_push") as push:
            self.assertEqual(check_speech.main(), 0)
        push.assert_called_once_with(Path(check_speech.__file__).resolve().parents[1])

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
