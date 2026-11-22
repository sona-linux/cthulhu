#!/usr/bin/env python3
# Copyright (c) 2026 Storm Dragon
# Authors: Storm Dragon, Angus Kola
# SPDX-License-Identifier: GPL-3.0-or-later
"""Traverse the installed Mumble's settings with a silent native reader adapter."""
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import threading
import time

sys.dont_write_bytecode = True
from native_test_session import run_private_session
from native_x11 import set_active_window, wait_for


def stop_process(process):
    if process is None or process.poll() is not None:
        return
    try:
        process.terminate()
        try:
            process.wait(timeout=5)
        except subprocess.TimeoutExpired:
            process.kill()
            process.wait(timeout=5)
    except Exception:
        pass


def run_inside():
    import gi
    gi.require_version('Atspi', '2.0')
    from gi.repository import Atspi

    Atspi.set_timeout(1200, 1200)
    root = Path(__file__).resolve().parents[1]
    observer = subprocess.Popen(
        [os.environ['CTHULHU_MUMBLE_TEST_BINARY'], '-test.run=^TestNativeMumbleSettings$',
         '-test.v', '-test.timeout=160s'], cwd=root, stdin=subprocess.PIPE,
        stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True,
        env=dict(os.environ, CTHULHU_NATIVE_MUMBLE_SETTINGS='1'))
    mumble = None
    windowManager = None
    logPath = None
    try:
        while True:
            line = observer.stdout.readline()
            print(line, end='', flush=True)
            if line.startswith('MUMBLE_OBSERVER_READY'):
                break
            if not line:
                raise RuntimeError('native observer exited before readiness')

        def drain():
            for line in observer.stdout:
                if not line.startswith('MUMBLE_FOCUS'):
                    print(line, end='', flush=True)

        outputThread = threading.Thread(target=drain, daemon=True)
        outputThread.start()
        home = Path(os.environ['HOME'])
        wmConfig = home / 'i3.conf'
        wmConfig.write_text('font pango:monospace 10\nfocus_follows_mouse no\nipc-socket '
                           + str(home / 'i3.sock') + '\n')
        windowManager = subprocess.Popen(['i3', '-c', str(wmConfig), '-a'],
                                         stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        keyPath = home / 'test-key.pem'
        certPath = home / 'test-cert.pem'
        certificatePath = home / 'MumbleAutomaticCertificateBackup.p12'
        subprocess.run(
            ['openssl', 'req', '-x509', '-newkey', 'rsa:2048', '-nodes',
             '-keyout', str(keyPath), '-out', str(certPath), '-days', '365',
             '-subj', '/CN=Username'], check=True,
            stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        subprocess.run(
            ['openssl', 'pkcs12', '-export', '-out', str(certificatePath),
             '-inkey', str(keyPath), '-in', str(certPath), '-passout', 'pass:'],
            check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        config = home / 'mumble-test.json'
        config.write_text(json.dumps({
            'settings_version': 1, 'mumble_has_quit_normally': True,
            'misc': {'audio_wizard_has_been_shown': True,
                     'viewed_server_ping_consent_message': True,
                     'database_location': str(home)},
            'audio': {'input_system': 'Disabled test backend',
                      'output_system': 'Disabled test backend', 'mute': True, 'deaf': True},
            'ui': {'disable_public_server_list': True, 'send_usage_statistics': False},
            'tts': {'enable': False},
            'update': {'check_for_updates': False, 'check_for_plugin_updates': False},
        }))
        alsa = home / 'alsa.conf'
        alsa.write_text('pcm.!default { type null }\n')
        with tempfile.NamedTemporaryFile(prefix='cthulhu-mumble-fixture-', suffix='.log', delete=False) as log:
            logPath = Path(log.name)
            print('Mumble fixture diagnostics:', log.name, flush=True)
            mumble = subprocess.Popen(
                ['mumble', '--multiple', '--noidentity', '--config', str(config),
                 '--default-certificate-dir', str(home)],
                stdout=log, stderr=log,
                env=dict(os.environ, ALSA_CONFIG_PATH=str(alsa), JACK_NO_START_SERVER='1',
                         PULSE_SERVER='unix:/nonexistent', PIPEWIRE_REMOTE='nonexistent'))

        def application():
            desktop = Atspi.get_desktop(0)
            for index in range(desktop.get_child_count()):
                app = desktop.get_child_at_index(index)
                if app.get_process_id() == mumble.pid:
                    return app

        app = wait_for(application, 'Mumble did not register accessibility')

        def activate(title):
            result = subprocess.check_output(
                ['xdotool', 'search', '--all', '--onlyvisible', '--pid', str(mumble.pid),
                 '--name', '^' + re.escape(title) + '$'], text=True)
            windowId = result.strip().splitlines()[0]
            subprocess.run(['xdotool', 'windowactivate', '--sync', windowId], check=True)
            set_active_window(int(windowId))

        def visible(title):
            return subprocess.run(
                ['xdotool', 'search', '--all', '--onlyvisible', '--pid', str(mumble.pid),
                 '--name', '^' + re.escape(title) + '$'],
                stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode == 0

        def windows():
            if mumble.poll() is not None:
                raise RuntimeError('Mumble exited: ' + logPath.read_text()[-3000:])
            app.clear_cache()
            return [app.get_child_at_index(index) for index in range(app.get_child_count())]

        def descendants(node, depth=0):
            if depth > 12:
                return
            yield node
            for index in range(min(node.get_child_count(), 300)):
                yield from descendants(node.get_child_at_index(index), depth + 1)

        # The generated test identity skips the certificate wizard. Dismiss the
        # initial Connect dialog without touching any real profiles or servers.
        main = None
        stableMainSince = None
        deadline = time.monotonic() + 15
        while time.monotonic() < deadline:
            if visible('Mumble Server Connect'):
                stableMainSince = None
                activate('Mumble Server Connect')
                subprocess.run(['xdotool', 'key', 'Escape'], check=True)
            elif visible('Mumble'):
                if stableMainSince is None:
                    stableMainSince = time.monotonic()
                elif time.monotonic() - stableMainSince > .4:
                    main = next((node for node in windows() if node.get_name() == 'Mumble'), None)
                    break
            time.sleep(.1)
        if main is None:
            raise RuntimeError('Mumble startup dialogs did not close: ' + repr(
                [(node.get_name(), node.get_role_name()) for node in windows()]))

        activate('Mumble')
        settings = next(node for node in descendants(main)
                        if node.get_name() == 'Settings' and node.get_role_name() == 'button')
        # Qt's synchronous DoAction reply can wait for its modal dialog to close.
        # Click the identified toolbar button on this private display instead.
        bounds = settings.get_component_iface().get_extents(Atspi.CoordType.SCREEN)
        subprocess.run(['xdotool', 'mousemove', '--sync', str(bounds.x + bounds.width // 2),
                        str(bounds.y + bounds.height // 2), 'click', '1'], check=True)

        def configuration():
            if not visible('Mumble Configuration'):
                return None
            return next((node for node in windows()
                         if node.get_name() == 'Mumble Configuration'), None)

        dialog = wait_for(configuration, 'Mumble Configuration missing')
        activate('Mumble Configuration')
        buttons = [node for node in descendants(dialog)
                   if node.get_role_name() == 'button'
                   and node.get_name() in ('Apply', 'Cancel', 'OK', 'Reset', 'Restore Defaults', 'Defaults (All)')]
        applyButton = next(node for node in buttons if node.get_name() == 'Apply')

        def focused_button():
            for button in buttons:
                button.clear_cache()
                if button.get_state_set().contains(Atspi.StateType.FOCUSED):
                    return button.get_name()
            return 'other control'

        for key in ('Tab', 'shift+Tab', 'Left', 'Right'):
            bounds = applyButton.get_component_iface().get_extents(Atspi.CoordType.SCREEN)
            subprocess.run(['xdotool', 'mousemove', '--sync', str(bounds.x + bounds.width // 2),
                            str(bounds.y + bounds.height // 2), 'click', '1'], check=True)
            sequence = [focused_button()]
            for _ in range(4):
                subprocess.run(['xdotool', 'key', key], check=True)
                sequence.append(focused_button())
            print('Dialog button traversal', key, sequence, flush=True)

        def focus_button(name):
            button = next(node for node in buttons if node.get_name() == name)
            action = button.get_action_iface()
            index = next(index for index in range(Atspi.Action.get_n_actions(action))
                         if Atspi.Action.get_action_name(action, index) == 'SetFocus')
            if not Atspi.Action.do_action(action, index):
                raise RuntimeError('Cannot focus ' + name + ' through its accessible action')
            wait_for(lambda: focused_button() == name, 'Accessible focus missing for ' + name)
            print('Accessible SetFocus passed:', name, flush=True)

        focus_button('Cancel')
        focus_button('OK')
        focus_button('Apply')
        categoryList = next(node for node in descendants(dialog)
                            if node.get_role_name() == 'list' and node.get_child_count() >= 8)
        categories = [categoryList.get_child_at_index(index).get_name()
                      for index in range(categoryList.get_child_count())]
        print('Mumble settings categories:', categories, flush=True)
        for index, name in enumerate(categories):
            first = categoryList.get_child_at_index(0)
            bounds = first.get_component_iface().get_extents(Atspi.CoordType.SCREEN)
            subprocess.run(['xdotool', 'mousemove', '--sync', str(bounds.x + bounds.width // 2),
                            str(bounds.y + bounds.height // 2), 'click', '1'], check=True)
            subprocess.run(['xdotool', 'key', 'Home', *(['Down'] * index)], check=True)

            def selected_category():
                item = categoryList.get_child_at_index(index)
                item.clear_cache()
                return item.get_state_set().contains(Atspi.StateType.SELECTED)

            wait_for(selected_category, 'Cannot select settings category ' + name)
            for key in ('Tab', 'shift+Tab'):
                for _ in range(16):
                    subprocess.run(['xdotool', 'key', key], check=True)
                    # Component geometry is an uncached synchronous provider call.
                    # It must keep answering while Cthulhu captures the same events.
                    dialog.get_component_iface().get_extents(Atspi.CoordType.SCREEN)
                    time.sleep(.03)
            print('Settings traversal passed:', name, flush=True)
        focus_button('OK')
        subprocess.run(['xdotool', 'key', 'Return'], check=True)
        wait_for(lambda: not visible('Mumble Configuration'), 'OK did not close settings')
        print('OK keyboard activation closed Settings', flush=True)
        main.get_component_iface().get_extents(Atspi.CoordType.SCREEN)
        observer.stdin.write('finish\n')
        observer.stdin.flush()
        if observer.wait(timeout=10):
            raise RuntimeError('native Mumble capture checks failed')
        outputThread.join(timeout=2)
    finally:
        if sys.exc_info()[0] is not None and logPath:
            print(logPath.read_text()[-3000:], flush=True)
        for process in (mumble, observer, windowManager):
            stop_process(process)


if __name__ == '__main__':
    if '--inside' in sys.argv:
        run_inside()
    else:
        root = Path(__file__).resolve().parents[1]
        with tempfile.TemporaryDirectory(prefix='cthulhu-mumble-settings-') as temporary:
            testBinary = str(Path(temporary) / 'atspi.test')
            subprocess.run(['go', 'test', '-c', '-o', testBinary, './internal/atspi'],
                           cwd=root, check=True, env=dict(os.environ, GOCACHE='/tmp/cthulhu-cache'))
            environment = dict(
                os.environ, HOME=temporary, XDG_CONFIG_HOME=temporary,
                XDG_CACHE_HOME=temporary, XDG_DATA_HOME=temporary,
                CTHULHU_MUMBLE_TEST_BINARY=testBinary, QT_QPA_PLATFORM='xcb',
                QT_LINUX_ACCESSIBILITY_ALWAYS_ON='1', NO_AT_BRIDGE='0')
            run_private_session(
                ['xvfb-run', '-a', '-s', '-screen 0 1280x1024x24', 'dbus-run-session', '--',
                 sys.executable, __file__, '--inside'], env=environment, check=True)
