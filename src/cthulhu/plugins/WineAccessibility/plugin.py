"""Automatically manages Cthulhu's Wine accessibility helper."""

from gi.repository import GLib, Gtk

from cthulhu import settings
from cthulhu import settings_manager
from cthulhu.plugin import Plugin, cthulhu_hookimpl
from cthulhu.wine_access_manager import WineAccessManager


class WineAccessibility(Plugin):
    """Starts one helper for each active same-user Wine or Proton prefix."""

    def __init__(self, *args, **kwargs):
        super().__init__(*args, **kwargs)
        self.settingsManager = settings_manager.getManager()
        self.manager = WineAccessManager()
        self.pollSourceId = 0
        self.prefsGrid = None
        self.prefsWidgets = {}

    @cthulhu_hookimpl
    def activate(self, plugin=None):
        if plugin is not None and plugin is not self:
            return
        self._refresh_manager_settings()
        if self._setting("wineAccessibilityEnabled") and self._setting(
            "wineAccessibilityAutoManage"
        ) and self.manager.helperPath:
            self.manager.poll()
            self.pollSourceId = GLib.timeout_add(self.manager.POLL_INTERVAL_MS, self.manager.poll)

    @cthulhu_hookimpl
    def deactivate(self, plugin=None):
        if plugin is not None and plugin is not self:
            return
        if self.pollSourceId:
            GLib.source_remove(self.pollSourceId)
            self.pollSourceId = 0
        self.manager.shutdown()

    def _setting(self, name):
        value = self.settingsManager.getSetting(name)
        return getattr(settings, name) if value is None else value

    def _refresh_manager_settings(self):
        self.manager.dialogReaderEnabled = bool(self._setting("wineAccessibilityDialogReader"))
        self.manager.controllerEnabled = bool(self._setting("wineAccessibilityController"))

    def getPreferencesGUI(self):
        if self.prefsGrid is None:
            self.prefsGrid = Gtk.Grid(
                row_spacing=6,
                column_spacing=12,
                margin_left=12,
                margin_right=12,
                margin_top=12,
                margin_bottom=12,
            )
            labels = (
                ("enabled", "Enable Wine accessibility"),
                ("auto", "Automatically manage Wine and Proton prefixes"),
                ("dialogs", "Read standard Wine controls"),
                ("controller", "Enable NVDA Controller and Tolk compatibility"),
            )
            for row, (name, label) in enumerate(labels):
                widget = Gtk.CheckButton(label=label)
                if name == "enabled":
                    widget.connect("toggled", self._update_preferences_sensitivity)
                self.prefsGrid.attach(widget, 0, row, 1, 1)
                self.prefsWidgets[name] = widget
        values = {
            "enabled": "wineAccessibilityEnabled",
            "auto": "wineAccessibilityAutoManage",
            "dialogs": "wineAccessibilityDialogReader",
            "controller": "wineAccessibilityController",
        }
        for name, settingName in values.items():
            self.prefsWidgets[name].set_active(bool(self._setting(settingName)))
        self._update_preferences_sensitivity()
        return self.prefsGrid, "Wine Accessibility"

    def getPreferencesFromGUI(self):
        if not self.prefsWidgets:
            return {}
        return {
            "wineAccessibilityEnabled": self.prefsWidgets["enabled"].get_active(),
            "wineAccessibilityAutoManage": self.prefsWidgets["auto"].get_active(),
            "wineAccessibilityDialogReader": self.prefsWidgets["dialogs"].get_active(),
            "wineAccessibilityController": self.prefsWidgets["controller"].get_active(),
        }

    def _update_preferences_sensitivity(self, _widget=None):
        if not self.prefsWidgets:
            return
        enabled = self.prefsWidgets["enabled"].get_active()
        for name in ("auto", "dialogs", "controller"):
            self.prefsWidgets[name].set_sensitive(enabled)

    def refresh_settings(self):
        """Applies settings saved from the plugin preferences page."""

        self.deactivate()
        self.activate()
