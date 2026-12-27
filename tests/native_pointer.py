#!/usr/bin/env python3
# Copyright (c) 2026 Storm Dragon
# Authors: Storm Dragon, Angus Kola
# SPDX-License-Identifier: GPL-3.0-or-later
"""Press the mouse shortcuts in a private reader and check the real clicks."""
import json
import os
from pathlib import Path
import select
import subprocess
import sys
import tempfile
import time

sys.dont_write_bytecode = True
from native_test_session import run_private_session
from native_x11 import press_physical_key, wait_for

ROOT = Path(__file__).resolve().parents[1]
KP_MULTIPLY, KP_DIVIDE = 0xffaa, 0xffaf


class Fixture:
    def __init__(self):
        self.process = subprocess.Popen(
            [sys.executable, '-u', str(ROOT / 'tests/pointer_fixture.py')], text=True,
            stdin=subprocess.PIPE, stdout=subprocess.PIPE,
            env=dict(os.environ, NO_AT_BRIDGE='0', GTK_MODULES='gail:atk-bridge'))
        self.read()

    def read(self):
        if not select.select([self.process.stdout], [], [], 8)[0]:
            raise RuntimeError('fixture did not reply')
        line = self.process.stdout.readline()
        if not line:
            raise RuntimeError('fixture exited')
        return json.loads(line)

    def ask(self, action='state', **fields):
        self.process.stdin.write(json.dumps(dict(fields, action=action)) + '\n')
        self.process.stdin.flush()
        return self.read()

    def expect(self, *events):
        """Wait for exactly these events and return the final state."""
        seen = []
        deadline = time.monotonic() + 6
        while time.monotonic() < deadline:
            state = self.ask()
            seen += state['events']
            if seen == list(events):
                time.sleep(0.15)  # Catch a click that arrives twice.
                state = self.ask()
                assert not state['events'], state
                return state
            time.sleep(0.03)
        raise AssertionError(f'events {seen}, want {list(events)}')


def key(*arguments):
    subprocess.run(['xdotool', *arguments], check=True)


def inside(point, bounds):
    return bounds[0] <= point[0] < bounds[2] and bounds[1] <= point[1] < bounds[3]


def run_inside(directory):
    directory = Path(directory)
    config, log = directory / 'settings.toml', directory / 'reader.log'
    config.write_text('schema-version = 3\nactive-profile = "default"\n'
                      '[profiles.default.presentation.reading]\nenable-mouse-review = true\n'
                      '[profiles.default.speech]\nenabled = false\n'
                      '[profiles.default.sound]\nenabled = false\n'
                      '[profiles.default.keyboard]\nlayout = 1\n')
    fixture = Fixture()
    reader = subprocess.Popen(
        [os.environ['CTHULHU_POINTER_BINARY'], '--no-tentacles', '--config', str(config), '--debug-file', str(log)],
        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)

    def focus(action='focus', **fields):
        fixture.ask(action, **fields)
        time.sleep(0.6)  # Let the reader follow the focus first.

    try:
        wait_for(lambda: log.exists() and 'keyboard' in log.read_text(), 'reader did not start')
        time.sleep(1.5)

        focus(name='Cancel')
        focus(name='Save')
        key('key', 'KP_Divide')
        state = fixture.expect('press 1 Save', 'clicked Save')
        assert inside(state['pointer'], state['bounds']['Save']), state
        print('PASS: numpad slash clicks the focused button and leaves the pointer on it')

        time.sleep(0.6)
        key('key', 'KP_Divide', 'key', 'KP_Divide')
        fixture.expect('press 1 Save', 'clicked Save', 'press 1 Save', 'double 1 Save', 'clicked Save')
        print('PASS: two quick presses make a double click')

        focus('caret', offset=13)
        key('keydown', 'Insert', 'key', 'KP_Divide', 'keyup', 'Insert')
        time.sleep(0.5)
        state = fixture.expect()
        top, bottom = state['caret']['y']
        assert top <= state['pointer'][1] < bottom and state['caret']['offset'] == 13, state
        print('PASS: Cthulhu+numpad slash moves the pointer to the caret without clicking')

        key('keydown', 'KP_Multiply')
        time.sleep(0.4)
        assert not fixture.ask()['events'], 'clicked while the shortcut was held'
        key('keyup', 'KP_Multiply')
        state = fixture.expect('press 3 Notes', 'menu open')
        assert state['caret']['offset'] == 13, state
        key('key', 'Escape')
        fixture.expect('menu closed')
        print('PASS: numpad star waits for release, opens the context menu and keeps the caret')

        end = len(state['text'])
        focus('caret', offset=end)
        key('key', 'KP_Divide')
        state = fixture.expect('press 1 Notes')
        assert state['caret']['offset'] == end, state
        print('PASS: left click preserves the caret at the end of text')

        key('key', 'Num_Lock')
        press_physical_key(KP_DIVIDE)
        press_physical_key(KP_MULTIPLY)
        wait_for(lambda: '/*' in fixture.ask()['text'], 'Num Lock slash and star did not type')
        fixture.expect()
        key('key', 'Num_Lock')
        print('PASS: numpad slash and star type normally with Num Lock on')

        focus(name='Save')
        key('key', 'KP_Home')
        time.sleep(0.6)
        key('key', 'KP_Divide')
        state = fixture.expect('press 1 Cancel', 'clicked Cancel')
        assert inside(state['pointer'], state['bounds']['Cancel']), state
        print('PASS: a click uses the flat review item, not focus')

        focus(name='Cancel')
        left, top, right, bottom = state['bounds']['Save']
        key('mousemove', str(left + 9), str(top + 5))
        time.sleep(0.6)
        key('key', 'KP_Divide')
        state = fixture.expect('press 1 Save', 'clicked Save')
        assert state['pointer'] == [left + 9, top + 5], state
        print('PASS: with mouse review on, a moved mouse is clicked where it rests')

        focus(name='Cancel')
        key('keydown', 'Insert', 'key', 'KP_Divide', 'keyup', 'Insert')
        time.sleep(0.25)
        key('mousemove', str(left + 10), str(top + 6), 'key', 'KP_Divide')
        state = fixture.expect('press 1 Save', 'clicked Save')
        assert state['pointer'] == [left + 10, top + 6], state
        print('PASS: motion immediately before the shortcut wins over focus')

        key('mousemove', str(left + 12), str(top + 6))
        time.sleep(0.4)
        focus(name='Save')
        key('key', 'shift+Tab')
        time.sleep(0.6)
        key('key', 'KP_Divide')
        fixture.expect('press 1 Cancel', 'clicked Cancel')
        print('PASS: another key returns clicks to the current item')

        assert reader.poll() is None, 'reader exited'
        key('keydown', 'Insert', 'key', 'q', 'keyup', 'Insert')
        assert reader.wait(timeout=8) == 0
        print('PASS: reader quit cleanly')
    except BaseException:
        for line in log.read_text().splitlines():
            if any(word in line for word in ('pointer', 'command received', 'mouse', 'activat', '"WARN"')):
                print(line[:400], file=sys.stderr)
        raise
    finally:
        for process in (reader, fixture.process):
            if process.poll() is None:
                process.terminate()
                process.wait(timeout=5)


def main():
    if len(sys.argv) == 3 and sys.argv[1] == '--inside':
        run_inside(sys.argv[2])
        return
    with tempfile.TemporaryDirectory(prefix='cthulhu-pointer-') as directory:
        binary = str(Path(directory) / 'cthulhu')
        subprocess.run(['go', 'build', '-o', binary, './cmd/cthulhu'], cwd=ROOT, check=True)
        environment = dict(os.environ, XDG_SESSION_TYPE='x11', XDG_DATA_HOME=directory, XDG_CONFIG_HOME=directory,
                           XDG_CACHE_HOME=directory, CTHULHU_POINTER_BINARY=binary)
        result = run_private_session(
            ['xvfb-run', '-a', '-s', '-screen 0 800x600x24', 'dbus-run-session', '--',
             sys.executable, str(Path(__file__).resolve()), '--inside', directory], env=environment, timeout=50)
        sys.exit(result.returncode)


if __name__ == '__main__':
    main()
