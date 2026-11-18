#!/usr/bin/env python3
# Copyright (c) 2026 Storm Dragon
# Authors: Storm Dragon, Angus Kola
# SPDX-License-Identifier: GPL-3.0-or-later
"""Check nested Qt frames inside top-level windows and wizard dialogs."""
import os
from pathlib import Path
import site
import subprocess
import sys
import tempfile

sys.dont_write_bytecode = True
from native_test_session import run_private_session
from native_x11 import set_active_window, wait_for


def fixture(version, windowType):
    if version == '5':
        from PyQt5 import QtWidgets
    else:
        from PySide6 import QtWidgets

    application = QtWidgets.QApplication([])
    window = QtWidgets.QDialog() if windowType == 'dialog' else QtWidgets.QMainWindow()
    window.setWindowTitle('Qt nested frames probe')
    content = window
    if windowType != 'dialog':
        content = QtWidgets.QWidget()
        window.setCentralWidget(content)
    layout = QtWidgets.QVBoxLayout(content)
    # QWizard's page container exposes FRAME below the top-level DIALOG.
    page = QtWidgets.QFrame()
    pageLayout = QtWidgets.QVBoxLayout(page)
    system = QtWidgets.QComboBox()
    system.addItems(['System Alpha', 'System Beta'])
    pageLayout.addWidget(system)
    device = QtWidgets.QComboBox()
    device.addItems(['Device Mono', 'Device Stereo'])
    pageLayout.addWidget(device)
    port = QtWidgets.QLineEdit('64738')
    port.setAccessibleName('Port')
    pageLayout.addWidget(port)
    username = QtWidgets.QLineEdit('Username')
    username.setAccessibleName('User name')
    pageLayout.addWidget(username)
    layout.addWidget(page)
    button = QtWidgets.QPushButton('Next')
    button.setAutoDefault(False)
    layout.addWidget(button)
    window.resize(400, 250)
    window.show()
    button.setFocus()
    application.exec()


def run_inside():
    root = Path(__file__).resolve().parents[1]
    for version in ('5', '6'):
        for windowType in ('dialog', 'window'):
            print(f'Qt {version}: nested frame in {windowType}', flush=True)
            process = subprocess.Popen(
                [sys.executable, __file__, '--fixture', version, windowType])
            try:
                def find_window():
                    result = subprocess.run(
                        ['xdotool', 'search', '--onlyvisible', '--name',
                         '^Qt nested frames probe$'], capture_output=True, text=True)
                    return result.stdout.strip().splitlines()[0] if result.stdout.strip() else None

                windowId = wait_for(find_window, 'Qt nested-frame fixture missing')
                subprocess.run(['xdotool', 'windowfocus', '--sync', windowId], check=True)
                set_active_window(int(windowId))
                subprocess.run(
                    [os.environ['CTHULHU_QT_FRAMES_TEST_BINARY'],
                     '-test.run=^TestNativeQt(NestedFrames|WordPrefixes)$', '-test.count=1',
                     '-test.v', '-test.timeout=30s'], cwd=root, check=True, timeout=45,
                    env=dict(os.environ, CTHULHU_NATIVE_QT_FRAMES=windowType))
            finally:
                process.terminate()
                process.wait(timeout=5)


if __name__ == '__main__':
    if '--fixture' in sys.argv:
        fixture(*sys.argv[-2:])
    elif '--inside' in sys.argv:
        run_inside()
    else:
        with tempfile.TemporaryDirectory(prefix='cthulhu-qt-frames-') as temporary:
            root = Path(__file__).resolve().parents[1]
            testBinary = str(Path(temporary) / 'atspi.test')
            subprocess.run(
                ['go', 'test', '-c', '-o', testBinary, './internal/atspi'],
                cwd=root, check=True, env=dict(os.environ, GOCACHE='/tmp/cthulhu-cache'))
            environment = dict(
                os.environ, HOME=temporary, XDG_CONFIG_HOME=temporary,
                XDG_CACHE_HOME=temporary, XDG_DATA_HOME=temporary,
                PYTHONPATH=site.getusersitepackages(), QT_QPA_PLATFORM='xcb',
                CTHULHU_QT_FRAMES_TEST_BINARY=testBinary,
                QT_LINUX_ACCESSIBILITY_ALWAYS_ON='1', NO_AT_BRIDGE='0',
                GOMODCACHE=subprocess.check_output(['go', 'env', 'GOMODCACHE'], text=True).strip())
            run_private_session(
                ['xvfb-run', '-a', '-s', '-screen 0 1024x768x24', 'dbus-run-session',
                 '--', sys.executable, __file__, '--inside'], env=environment, check=True)
