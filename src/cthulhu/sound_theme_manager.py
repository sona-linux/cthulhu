#!/usr/bin/env python3
#
# Copyright (c) 2024 Stormux
#
# This library is free software; you can redistribute it and/or
# modify it under the terms of the GNU Lesser General Public
# License as published by the Free Software Foundation; either
# version 2.1 of the License, or (at your option) any later version.
#
# This library is distributed in the hope that it will be useful,
# but WITHOUT ANY WARRANTY; without even the implied warranty of
# MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the GNU
# Lesser General Public License for more details.
#
# You should have received a copy of the GNU Lesser General Public
# License along with this library; if not, write to the
# Free Software Foundation, Inc., Franklin Street, Fifth Floor,
# Boston MA  02110-1301 USA.
#
# Cthulhu project: https://git.stormux.org/storm/cthulhu

"""Sound Theme Manager for Cthulhu screen reader.

Handles discovery and playback of sound theme files from:
- System: /usr/share/cthulhu/sounds/{theme_name}/
- Local: ~/.local/share/cthulhu/sounds/{theme_name}/
- User themes: Same as local, user can add custom folders

Themes are simply folders containing sound files. The folder name is the theme name.
"""

__id__ = "$Id$"
__version__ = "$Revision$"
__date__ = "$Date$"
__copyright__ = "Copyright (c) 2024 Stormux"
__license__ = "LGPL"

import os

from gi.repository import GLib

from . import debug
from . import settings_manager
from . import sound
from .sound_generator import Icon

_settingsManager = settings_manager.getManager()

# Sound event constants - add new events here for easy extensibility
SOUND_FOCUS_MODE = "focus_mode"
SOUND_BROWSE_MODE = "browse_mode"
SOUND_BUTTON = "button"
SOUND_START = "start"
SOUND_STOP = "stop"

# Special theme name for no sounds
THEME_NONE = "none"


class SoundThemeManager:
    """Manages sound themes for Cthulhu."""

    _instance = None

    def __new__(cls):
        if cls._instance is None:
            cls._instance = super().__new__(cls)
            cls._instance._initialized = False
        return cls._instance

    def __init__(self):
        if self._initialized:
            return
        self._initialized = True
        self._systemSoundsDir = None
        self._userSoundsDir = None

    def getSystemSoundsDir(self):
        """Get system sounds directory from platform settings."""
        if self._systemSoundsDir is None:
            try:
                from . import cthulhu_platform
                datadir = getattr(cthulhu_platform, 'datadir', '/usr/share')
            except ImportError:
                datadir = '/usr/share'
            self._systemSoundsDir = os.path.join(datadir, 'cthulhu', 'sounds')
        return self._systemSoundsDir

    def getUserSoundsDir(self):
        """Get user sounds directory (XDG_DATA_HOME/cthulhu/sounds)."""
        if self._userSoundsDir is None:
            self._userSoundsDir = os.path.join(
                GLib.get_user_data_dir(), 'cthulhu', 'sounds'
            )
        return self._userSoundsDir

    def getAvailableThemes(self):
        """Discover all available sound themes.

        Returns list of theme names (folder names) from both system and user dirs.
        User themes with same name as system themes will override system themes.
        """
        themes = set()

        for baseDir in [self.getSystemSoundsDir(), self.getUserSoundsDir()]:
            if os.path.isdir(baseDir):
                try:
                    for entry in os.listdir(baseDir):
                        entryPath = os.path.join(baseDir, entry)
                        if os.path.isdir(entryPath):
                            themes.add(entry)
                except OSError as e:
                    tokens = ["SOUND THEME: Error listing directory:", baseDir, str(e)]
                    debug.printTokens(debug.LEVEL_INFO, tokens, True)

        return sorted(list(themes))

    def getThemePath(self, themeName):
        """Get the path to a theme directory.

        User themes take precedence over system themes.
        """
        userPath = os.path.join(self.getUserSoundsDir(), themeName)
        if os.path.isdir(userPath):
            return userPath

        systemPath = os.path.join(self.getSystemSoundsDir(), themeName)
        if os.path.isdir(systemPath):
            return systemPath

        return None

    def getSoundPath(self, themeName, soundName):
        """Get path to a specific sound file.

        Checks for common audio file extensions: .wav, .ogg, .mp3, .flac
        """
        themePath = self.getThemePath(themeName)
        if not themePath:
            return None

        for ext in ['.wav', '.ogg', '.mp3', '.flac']:
            soundPath = os.path.join(themePath, soundName + ext)
            if os.path.isfile(soundPath):
                return soundPath

        return None

    def _playThemeSound(self, soundName, interrupt=True, wait=False,
                        requireModeChangeSetting=False, requireSoundSetting=False):
        """Play a themed sound with optional gating and blocking.

        Args:
            soundName: The name of the sound file (without extension)
            interrupt: Whether to interrupt currently playing sounds
            wait: Whether to block until the sound finishes playing
            requireModeChangeSetting: Honor enableModeChangeSound setting
            requireSoundSetting: Honor enableSound setting

        Returns:
            True if sound was played, False otherwise
        """
        if requireModeChangeSetting and not _settingsManager.getSetting('enableModeChangeSound'):
            return False
        if requireSoundSetting and not _settingsManager.getSetting('enableSound'):
            return False

        themeName = _settingsManager.getSetting('soundTheme')
        if not themeName:
            themeName = 'default'

        # "none" theme means no sounds
        if themeName == THEME_NONE:
            return False

        soundPath = self.getSoundPath(themeName, soundName)
        if not soundPath:
            tokens = ["SOUND THEME: Sound not found:", soundName, "in theme:", themeName]
            debug.printTokens(debug.LEVEL_INFO, tokens, True)
            return False

        try:
            icon = Icon(os.path.dirname(soundPath), os.path.basename(soundPath))
            if icon.isValid():
                player = sound.getPlayer()
                if wait and hasattr(player, "playAndWait"):
                    return player.playAndWait(icon, interrupt=interrupt)
                player.play(icon, interrupt=interrupt)
                return True
        except Exception as e:
            tokens = ["SOUND THEME: Error playing sound:", str(e)]
            debug.printTokens(debug.LEVEL_INFO, tokens, True)

        return False

    def playSound(self, soundName, interrupt=True, wait=False):
        """Play a sound from the current theme if enabled.

        Args:
            soundName: The name of the sound file (without extension)
            interrupt: Whether to interrupt currently playing sounds
            wait: Whether to block until the sound finishes playing

        Returns:
            True if sound was played, False otherwise
        """
        return self._playThemeSound(
            soundName,
            interrupt=interrupt,
            wait=wait,
            requireModeChangeSetting=True
        )

    def playFocusModeSound(self):
        """Play sound for entering focus mode."""
        return self.playSound(SOUND_FOCUS_MODE)

    def playBrowseModeSound(self):
        """Play sound for entering browse mode."""
        return self.playSound(SOUND_BROWSE_MODE)

    def playButtonSound(self):
        """Play sound for button focus (future use)."""
        return self.playSound(SOUND_BUTTON)

    def playStartSound(self, wait=False):
        """Play sound for application startup."""
        return self._playThemeSound(
            SOUND_START,
            interrupt=True,
            wait=wait,
            requireSoundSetting=True
        )

    def playStopSound(self, wait=False):
        """Play sound for application shutdown."""
        return self._playThemeSound(
            SOUND_STOP,
            interrupt=True,
            wait=wait,
            requireSoundSetting=True
        )


_manager = None


def getManager():
    """Get the singleton SoundThemeManager instance."""
    global _manager
    if _manager is None:
        _manager = SoundThemeManager()
    return _manager
