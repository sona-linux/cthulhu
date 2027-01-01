#!/usr/bin/env python3
"""Firefox AT-SPI baseline on a private X server, bus, and browser profile."""

import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import time

from native_test_session import run_private_session


ROOT = Path(__file__).resolve().parents[1]
PAGE = Path(__file__).with_name("firefox-baseline.html")


def run_inside():
    textErrors = os.environ.get("CTHULHU_NATIVE_TEXT_ERRORS") == "1"
    linked = os.environ.get("CTHULHU_FIREFOX_LINKED") == "1"
    find = os.environ.get("CTHULHU_FIREFOX_FIND") == "1"
    resume = os.environ.get("CTHULHU_FIREFOX_RESUME") == "1"
    discussion = os.environ.get("CTHULHU_FIREFOX_DISCUSSION") == "1"
    embeddedChat = os.environ.get("CTHULHU_FIREFOX_EMBEDDED_CHAT") == "1"
    listMarkers = os.environ.get("CTHULHU_FIREFOX_LIST_MARKERS") == "1"
    page = Path(__file__).with_name("browser-linked-headings.html") if linked else PAGE
    lineBreaks = os.environ.get("CTHULHU_FIREFOX_LINE_BREAKS") == "1"
    if lineBreaks:
        page = Path(__file__).with_name("browser-line-breaks.html")
    if listMarkers:
        page = Path(__file__).with_name("browser-list-markers.html")
    textFlow = os.environ.get("CTHULHU_FIREFOX_TEXT_FLOW") == "1"
    if textFlow:
        page = Path(__file__).with_name("browser-text-flow.html")
    if find:
        page = Path(__file__).with_name("browser-find.html")
    if resume:
        page = Path(__file__).with_name("browser-resume.html")
    if discussion:
        page = Path(__file__).with_name("browser-discussion.html")
    if embeddedChat:
        page = Path(__file__).with_name("browser-embedded-chat.html")
    if textErrors:
        page = Path(__file__).with_name("browser-text-errors.html")
    browser = os.environ.get("CTHULHU_FIREFOX") or shutil.which("firefox")
    if not browser:
        raise RuntimeError("Firefox executable not found")
    with tempfile.TemporaryDirectory(prefix="cthulhu-firefox-profile-") as profile:
        Path(profile, "user.js").write_text(
            'user_pref("datareporting.policy.firstRunURL", "");\n'
            'user_pref("browser.startup.homepage_override.mstone", "ignore");\n',
            encoding="utf-8",
        )
        if textErrors:
            with Path(profile, "user.js").open("a", encoding="utf-8") as preferences:
                preferences.write('user_pref("layout.spellcheckDefault", 2);\n'
                                  'user_pref("spellchecker.dictionary", "en-US");\n')
        with tempfile.TemporaryFile() as log:
            environment = dict(os.environ, MOZ_ACCESSIBILITY_ENABLED="1")
            process = subprocess.Popen(
                [browser, "--no-remote", "--profile", profile, "--new-window", page.resolve().as_uri()],
                env=environment, stdout=log, stderr=log,
            )
            try:
                deadline = time.monotonic() + 25
                while time.monotonic() < deadline:
                    if process.poll() is not None:
                        log.seek(0)
                        raise RuntimeError("Firefox exited before the probe: " + log.read().decode(errors="replace"))
                    windowName = "Cthulhu Firefox Baseline"
                    if textErrors:
                        windowName = "Cthulhu Browser Probe"
                    elif find or resume or discussion or embeddedChat or listMarkers or lineBreaks or textFlow:
                        windowName = "Cthulhu Browser Probe"
                    elif linked:
                        windowName = "Cthulhu Linked Headings Probe"
                    result = subprocess.run(
                        ["xdotool", "search", "--onlyvisible", "--name", windowName],
                        capture_output=True, text=True,
                    )
                    if result.stdout.strip():
                        window = result.stdout.splitlines()[0]
                        subprocess.run(["xdotool", "windowfocus", window], check=True)
                        break
                    time.sleep(0.1)
                else:
                    raise RuntimeError("Firefox fixture window missing")
                environment["CTHULHU_NATIVE_FIREFOX"] = "1"
                environment.setdefault("GOCACHE", "/tmp/cthulhu-cache")
                if textErrors:
                    subprocess.run(
                        ["go", "test", "./internal/atspi", "-run", "^TestNativeBrowserTextErrors$",
                         "-count=1", "-v", "-timeout=30s"],
                        cwd=ROOT, env=environment, check=True, timeout=35,
                    )
                    return
                if embeddedChat:
                    subprocess.run(
                        ["go", "test", "./internal/app", "-run", "^TestNativeBrowserEmbeddedChat$",
                         "-count=1", "-v", "-timeout=30s"],
                        cwd=ROOT, env=environment, check=True, timeout=35,
                    )
                    return
                if listMarkers or lineBreaks or textFlow:
                    test = "^TestNativeBrowserListMarkers$" if listMarkers else "^TestNativeBrowserLineBreaks$"
                    if textFlow:
                        test = "^TestNativeBrowserTextFlow$"
                    subprocess.run(
                        ["go", "test", "./internal/app", "-run", test,
                         "-count=1", "-v", "-timeout=35s"],
                        cwd=ROOT, env=environment, check=True, timeout=40,
                    )
                    return
                if find:
                    subprocess.run(
                        ["go", "test", "./internal/app", "-run", "^TestNativeBrowserFind$",
                         "-count=1", "-v", "-timeout=35s"],
                        cwd=ROOT, env=environment, check=True, timeout=40,
                    )
                    return
                if resume:
                    subprocess.run(
                        ["go", "test", "./internal/app", "-run", "^TestNativeBrowserResumePosition$",
                         "-count=1", "-v", "-timeout=35s"],
                        cwd=ROOT, env=environment, check=True, timeout=40,
                    )
                    return
                if discussion:
                    subprocess.run(
                        ["go", "test", "./internal/app", "-run", "^TestNativeBrowserDiscussion$",
                         "-count=1", "-v", "-timeout=70s"],
                        cwd=ROOT, env=environment, check=True, timeout=75,
                    )
                    return
                if linked:
                    environment["CTHULHU_NATIVE_LINKED_HEADINGS"] = "1"
                    subprocess.run(
                        ["go", "test", "./internal/app", "-run", "^TestNativeLinkedHeadings$",
                         "-count=1", "-v", "-timeout=45s"],
                        cwd=ROOT, env=environment, check=True, timeout=50,
                    )
                    return
                subprocess.run(
                    ["go", "test", "./internal/atspi", "-run", "^TestNativeFirefoxBaseline$",
                     "-count=1", "-v", "-timeout=45s"],
                    cwd=ROOT, env=environment, check=True, timeout=55,
                )
                subprocess.run(
                    ["go", "test", "./internal/app", "-run", "^TestNativeBrowserTabs$",
                     "-count=1", "-v", "-timeout=30s"],
                    cwd=ROOT, env=environment, check=True, timeout=35,
                )
            finally:
                process.terminate()
                try:
                    process.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait(timeout=5)


def main():
    if len(sys.argv) == 2 and sys.argv[1] == "--inside":
        run_inside()
        return
    read_fd, write_fd = os.pipe()
    server = subprocess.Popen(
        ["Xvfb", "-displayfd", str(write_fd), "-screen", "0", "800x600x24", "-nolisten", "tcp"],
        pass_fds=(write_fd,), stderr=subprocess.DEVNULL,
    )
    os.close(write_fd)
    try:
        with os.fdopen(read_fd) as reader:
            display = reader.readline().strip()
        if not display:
            raise RuntimeError("Xvfb failed to start")
        environment = dict(os.environ, DISPLAY=":" + display, XDG_SESSION_TYPE="x11")
        environment.pop("DBUS_SESSION_BUS_ADDRESS", None)
        environment.pop("AT_SPI_BUS_ADDRESS", None)
        environment.pop("WAYLAND_DISPLAY", None)
        run_private_session(
            ["dbus-run-session", "--", sys.executable, str(Path(__file__).resolve()), "--inside"],
            env=environment, check=True, timeout=90,
        )
    finally:
        server.terminate()
        server.wait(timeout=3)


if __name__ == "__main__":
    main()
