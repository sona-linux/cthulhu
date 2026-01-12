#!/usr/bin/env python3
# Copyright (c) 2024 Stormux
#
# This library is free software; you can redistribute it and/or
# modify it under the terms of the GNU Lesser General Public
# License as published by the Free Software Foundation; either
# version 2.1 of the License, or (at your option) any later version.

"""Plugin System Manager for Cthulhu using pluggy."""

import configparser
import hashlib
import importlib.util
import inspect
import logging
import os
import re
import shutil
import subprocess
from enum import IntEnum

from . import dbus_service

# Import pluggy if available
try:
    import pluggy
    PLUGGY_AVAILABLE = True
except ImportError:
    PLUGGY_AVAILABLE = False
    logging.getLogger(__name__).info("Pluggy not available, plugins will be disabled")

# Set to True for more detailed plugin loading debug info
PLUGIN_DEBUG = True

logger = logging.getLogger(__name__)
if PLUGIN_DEBUG:
    logger.setLevel(logging.DEBUG)

LEGACY_PLUGIN_NAME_ALIASES = {
    "ocrdesktop": "OCR",
}

LEGACY_PLUGIN_DIR_ALIASES = {
    "OCRDesktop": "OCR",
}

_manager = None

def getManager():
    """Return the shared PluginSystemManager instance."""
    return _manager

class PluginType(IntEnum):
    """Types of plugins we support."""
    SYSTEM = 1
    USER = 2

    def get_root_dir(self):
        """Returns the directory where this type of plugins can be found."""
        if self.value == PluginType.SYSTEM:
            current_file = inspect.getfile(inspect.currentframe())
            current_dir = os.path.dirname(os.path.realpath(os.path.abspath(current_file)))
            return os.path.join(current_dir, 'plugins')
        elif self.value == PluginType.USER:
            return os.path.expanduser('~/.local/share/cthulhu/plugins')


class PluginInfo:
    """Information about a plugin."""

    def __init__(self, name, module_name, module_dir, metadata=None, canonical_name=None, source_id=None, origin=None):
        self.name = name
        self.module_name = module_name
        self.module_dir = module_dir
        self.metadata = metadata or {}
        self.canonical_name = canonical_name or module_name
        self.source_id = source_id or "unknown"
        self.origin = origin or "unknown"
        self.preferred_alias = False
        self.builtin = False
        self.hidden = False
        self.module = None
        self.instance = None
        self.loaded = False

    def get_module_name(self):
        return self.module_name

    def get_canonical_name(self):
        return self.canonical_name

    def get_name(self):
        return self.metadata.get('name', self.name)

    def get_version(self):
        return self.metadata.get('version', '0.0.0')

    def get_description(self):
        return self.metadata.get('description', '')

    def get_source_id(self):
        return self.source_id

    def get_origin(self):
        return self.origin

    def get_source_label(self):
        if self.origin == "sources":
            return self.source_id
        return self.origin

    def get_module_dir(self):
        return self.module_dir


class PluginSystemManager:
    """Cthulhu Plugin Manager using pluggy."""

    def __init__(self, app):
        global _manager
        self.app = app
        logger.info("Initializing PluginSystemManager")
        _manager = self

        # Initialize plugin manager
        if PLUGGY_AVAILABLE:
            logger.info("Pluggy is available, setting up plugin manager")
            self.plugin_manager = pluggy.PluginManager("cthulhu")

            # Define hook specifications
            hook_spec = pluggy.HookspecMarker("cthulhu")

            class CthulhuHookSpecs:
                @hook_spec
                def activate(self, plugin=None):
                    """Called when the plugin is activated."""
                    pass

                @hook_spec
                def deactivate(self, plugin=None):
                    """Called when the plugin is deactivated."""
                    pass

            logger.info("Adding hook specifications to plugin manager")
            self.plugin_manager.add_hookspecs(CthulhuHookSpecs)
        else:
            logger.warning("Pluggy is not available, plugins will be disabled")
            self.plugin_manager = None

        # Plugin storage
        self._plugins = {}  # module_name -> PluginInfo
        self._plugin_name_index = {}  # canonical_name -> [module_name]
        self._active_plugins = []

        # Create plugin directories
        self._setup_plugin_dirs()

        # Log available plugins directory paths
        logger.info(f"System plugins directory: {PluginType.SYSTEM.get_root_dir()}")
        logger.info(f"User plugins directory: {PluginType.USER.get_root_dir()}")

    def register_plugin_global_keybindings(self, plugin):
        """Register a plugin's keybindings with all scripts."""
        if not hasattr(plugin, 'get_bindings'):
            return

        try:
            bindings = plugin.get_bindings()
            if not bindings or not bindings.keyBindings:
                return

            logger.info(f"Registering global keybindings for plugin: {plugin.name}")

            # First register with the active script
            from . import cthulhu_state
            if cthulhu_state.activeScript:
                active_script = cthulhu_state.activeScript
                for binding in bindings.keyBindings:
                    active_script.getKeyBindings().add(binding)
                    from . import cthulhu
                    grab_ids = cthulhu.addKeyGrab(binding)
                    if grab_ids:
                        binding._grab_ids = grab_ids

            # Store these bindings for future script changes
            plugin_name = plugin.name or plugin.module_name
            if not hasattr(self, '_plugin_global_bindings'):
                self._plugin_global_bindings = {}
            self._plugin_global_bindings[plugin_name] = bindings

            # Connect to script changes to ensure bindings work with all scripts
            if not hasattr(self, '_connected_to_script_changes'):
                signal_manager = self.app.getSignalManager()
                if signal_manager:
                    signal_manager.connectSignal('load-setting-completed', self._on_settings_changed, None)
                    self._connected_to_script_changes = True
        except Exception as e:
            logger.error(f"Error registering global keybindings for plugin {plugin.name}: {e}")
            import traceback
            logger.error(traceback.format_exc())

    def refresh_active_script_keybindings(self):
        """Force active script to refresh its keybindings to include plugin bindings."""
        from . import cthulhu_state
        if cthulhu_state.activeScript:
            active_script = cthulhu_state.activeScript
            with open('/tmp/plugin_registration.log', 'a') as f:
                f.write(f"=== refresh_active_script_keybindings() CALLED ===\n")
                f.write(f"Active script: {active_script.name}\n")
            
            # Force the script to recreate its keybindings to include plugin bindings
            old_keybindings = active_script.keyBindings
            active_script.keyBindings = active_script.getKeyBindings()
            
            with open('/tmp/plugin_registration.log', 'a') as f:
                f.write(f"Keybindings refreshed: old={len(old_keybindings.keyBindings) if old_keybindings else 0}, new={len(active_script.keyBindings.keyBindings)}\n")

    def register_plugin_keybindings_with_active_script(self):
        """Register all plugin keybindings with the active script."""

        logger.info("=== register_plugin_keybindings_with_active_script() CALLED ===")
        with open('/tmp/plugin_registration.log', 'a') as f:
            f.write("=== register_plugin_keybindings_with_active_script() CALLED ===\n")

        if not PLUGGY_AVAILABLE:
            logger.warning("PLUGGY not available")
            with open('/tmp/plugin_registration.log', 'a') as f:
                f.write("ERROR: PLUGGY not available\n")
            return

        from . import cthulhu_state
        if not cthulhu_state.activeScript:
            logger.warning("No active script available to register plugin keybindings")
            with open('/tmp/plugin_registration.log', 'a') as f:
                f.write("ERROR: No active script available\n")
            return

        active_script = cthulhu_state.activeScript
        logger.info(f"Registering plugin keybindings with active script: {active_script}")
        with open('/tmp/plugin_registration.log', 'a') as f:
            f.write(f"Active script: {active_script}\n")

        # First, register keybindings from APIHelper's stored bindings
        # This is where plugin keybindings actually get stored
        from . import cthulhu
        api_helper = cthulhu.cthulhuApp.getAPIHelper()
        if api_helper and hasattr(api_helper, '_gestureBindings'):
            logger.info("=== FOUND APIHelper with _gestureBindings ===")
            with open('/tmp/plugin_registration.log', 'a') as f:
                f.write("=== Registering stored gesture bindings from APIHelper ===\n")
                f.write(f"Total contexts: {len(api_helper._gestureBindings)}\n")
            
            for context_name, bindings_list in api_helper._gestureBindings.items():
                logger.info(f"Processing context '{context_name}' with {len(bindings_list)} bindings")
                with open('/tmp/plugin_registration.log', 'a') as f:
                    f.write(f"Context '{context_name}': {len(bindings_list)} bindings\n")
                
                for binding in bindings_list:
                    logger.info(f"Adding stored binding: {binding.keysymstring} with modifiers {binding.modifiers}")
                    with open('/tmp/plugin_registration.log', 'a') as f:
                        f.write(f"  Binding: {binding.keysymstring} modifiers={binding.modifiers} desc={binding.handler.description}\n")
                    
                    # Check if binding already exists to avoid duplicates
                    if not active_script.getKeyBindings().hasKeyBinding(binding, "keysNoMask"):
                        active_script.getKeyBindings().add(binding)
                        with open('/tmp/plugin_registration.log', 'a') as f:
                            f.write(f"    ADDED to active script!\n")
                        
                        # Force recalculation of keycode if it wasn't set when device was None
                        if not binding.keycode and binding.keysymstring:
                            from . import keybindings
                            binding.keycode = keybindings.getKeycode(binding.keysymstring)
                        # Register key grab at system level - this was missing!
                        grab_ids = cthulhu.addKeyGrab(binding)
                        if grab_ids:
                            binding._grab_ids = grab_ids
                        else:
                            logger.warning(f"Failed to create key grab for {binding.keysymstring} - device may not be available")
                    else:
                        logger.info(f"Binding already exists: {binding.keysymstring}")
                        with open('/tmp/plugin_registration.log', 'a') as f:
                            f.write(f"    Already exists, skipped\n")
        else:
            logger.warning("=== NO APIHelper or no _gestureBindings found ===")
            with open('/tmp/plugin_registration.log', 'a') as f:
                f.write("ERROR: No APIHelper or no _gestureBindings found!\n")
                if api_helper:
                    f.write(f"APIHelper exists but _gestureBindings: {hasattr(api_helper, '_gestureBindings')}\n")
                else:
                    f.write("No APIHelper found!\n")

        # Also check the old method for any plugins that use get_bindings()
        for pluginInfo in self._plugins.values():
            if not pluginInfo.loaded or not pluginInfo.instance:
                continue

            plugin = pluginInfo.instance
            if not hasattr(plugin, 'get_bindings') or not plugin.get_bindings():
                continue

            logger.info(f"Registering keybindings for plugin: {plugin.name}")
            bindings = plugin.get_bindings()
            for binding in bindings.keyBindings:
                logger.info(f"Adding binding: {binding.keysymstring} with modifiers {binding.modifiers}")
                # Check if binding already exists to avoid duplicates
                if not active_script.getKeyBindings().hasKeyBinding(binding, "keysNoMask"):
                    active_script.getKeyBindings().add(binding)
                    # Force recalculation of keycode if it wasn't set when device was None
                    if not binding.keycode and binding.keysymstring:
                        from . import keybindings
                        binding.keycode = keybindings.getKeycode(binding.keysymstring)
                    # Register key grab at system level - this was missing!
                    grab_ids = cthulhu.addKeyGrab(binding)
                    if grab_ids:
                        binding._grab_ids = grab_ids
                    else:
                        logger.warning(f"Failed to create key grab for {binding.keysymstring} - device may not be available")

    def _on_settings_changed(self, app=None):
        """Re-register all plugin keybindings when settings change."""
        if not hasattr(self, '_plugin_global_bindings'):
            return

        from . import cthulhu_state
        if not cthulhu_state.activeScript:
            return

        active_script = cthulhu_state.activeScript
        for plugin_name, bindings in self._plugin_global_bindings.items():
            logger.info(f"Re-registering keybindings for plugin: {plugin_name}")
            for binding in bindings.keyBindings:
                # Check if binding already exists
                if active_script.getKeyBindings().hasKeyBinding(binding, "keysNoMask"):
                    continue

                active_script.getKeyBindings().add(binding)
                from . import cthulhu
                grab_ids = cthulhu.addKeyGrab(binding)
                if grab_ids:
                    binding._grab_ids = grab_ids

    def _setup_plugin_dirs(self):
        """Ensure plugin directories exist."""
        os.makedirs(PluginType.SYSTEM.get_root_dir(), exist_ok=True)
        os.makedirs(PluginType.USER.get_root_dir(), exist_ok=True)
        os.makedirs(self._get_plugin_sources_root(), exist_ok=True)

    def _get_plugin_sources_root(self):
        return os.path.expanduser('~/.local/share/cthulhu/plugin-sources')

    def _get_additional_plugin_dirs(self):
        return [os.path.expanduser('~/.local/share/plugins')]

    def _path_under_root(self, path, root):
        try:
            return os.path.commonpath([os.path.abspath(path), os.path.abspath(root)]) == os.path.abspath(root)
        except ValueError:
            return False

    def _sanitize_source_id(self, source_id):
        return re.sub(r'[^a-zA-Z0-9._-]+', '-', source_id).strip('-') or "source"

    def _get_origin_info(self, plugin_dir):
        system_root = PluginType.SYSTEM.get_root_dir()
        user_root = PluginType.USER.get_root_dir()
        local_root = os.path.expanduser('~/.local/share/plugins')
        sources_root = self._get_plugin_sources_root()

        if self._path_under_root(plugin_dir, system_root):
            return ("system", "system")
        if self._path_under_root(plugin_dir, user_root):
            return ("user", "user")
        if self._path_under_root(plugin_dir, local_root):
            return ("local", "local")
        if self._path_under_root(plugin_dir, sources_root):
            rel_path = os.path.relpath(plugin_dir, sources_root)
            source_id = rel_path.split(os.sep, 1)[0]
            return ("sources", self._sanitize_source_id(source_id))

        return ("unknown", "unknown")

    def _make_unique_plugin_id(self, canonical_name, source_id):
        base_id = canonical_name
        if canonical_name in self._plugin_name_index:
            base_id = f"{canonical_name}@{self._sanitize_source_id(source_id)}"

        unique_id = base_id
        suffix = 2
        while unique_id in self._plugins:
            unique_id = f"{base_id}-{suffix}"
            suffix += 1
        return unique_id

    @property
    def plugins(self):
        """Get all available plugins."""
        return list(self._plugins.values())

    def getApp(self):
        return self.app

    def rescanPlugins(self):
        """Scan for plugins in the plugin directories."""
        old_plugins = self._plugins.copy()
        self._plugins = {}
        self._plugin_name_index = {}

        # Scan system and user plugins
        self._scan_plugins_in_directory(PluginType.SYSTEM.get_root_dir())
        self._scan_plugins_in_directory(PluginType.USER.get_root_dir(), max_depth=1)
        for plugin_dir in self._get_additional_plugin_dirs():
            if os.path.isdir(plugin_dir):
                self._scan_plugins_in_directory(plugin_dir, max_depth=1)
        self._scan_plugins_in_directory(self._get_plugin_sources_root(), max_depth=1)

        # Preserve state for already loaded plugins
        for name, old_info in old_plugins.items():
            if name in self._plugins and old_info.loaded:
                self._plugins[name].loaded = True
                self._plugins[name].instance = old_info.instance
                self._plugins[name].module = old_info.module

    def _scan_plugins_in_directory(self, directory, max_depth=0, _depth=0):
        """Scan for plugins in a directory."""
        if not os.path.exists(directory) or not os.path.isdir(directory):
            if _depth == 0:
                logger.warning(f"Plugin directory not found or not a directory: {directory}")
            return

        if _depth == 0:
            logger.info(f"Scanning for plugins in directory: {directory}")

        for item in sorted(os.listdir(directory)):
            if item.startswith('.'):
                continue
            plugin_dir = os.path.join(directory, item)
            if not os.path.isdir(plugin_dir):
                continue

            if self._register_plugin_from_directory(plugin_dir):
                continue

            if _depth < max_depth:
                self._scan_plugins_in_directory(plugin_dir, max_depth=max_depth, _depth=_depth + 1)
            elif max_depth == 0:
                logger.warning(f"No plugin file found in directory: {plugin_dir}")

    def _register_plugin_from_directory(self, plugin_dir):
        item = os.path.basename(plugin_dir)
        plugin_file = os.path.join(plugin_dir, "plugin.py")
        metadata_file = os.path.join(plugin_dir, "plugin.info")

        if not os.path.isfile(plugin_file):
            alternative_plugin_file = os.path.join(plugin_dir, f"{item}.py")
            if os.path.isfile(alternative_plugin_file):
                plugin_file = alternative_plugin_file
                logger.info(f"Using alternative plugin file: {alternative_plugin_file}")

        if not os.path.isfile(plugin_file):
            return False

        canonical_name = os.path.basename(plugin_dir)
        canonical_override = LEGACY_PLUGIN_DIR_ALIASES.get(canonical_name)
        if canonical_override:
            if canonical_override in self._plugin_name_index:
                logger.info(
                    f"Skipping deprecated plugin directory {canonical_name} because "
                    f"{canonical_override} is already registered."
                )
                return True
            logger.info(
                f"Registering deprecated plugin directory {canonical_name} as {canonical_override}."
            )
            canonical_name = canonical_override
        origin, source_id = self._get_origin_info(plugin_dir)
        module_name = self._make_unique_plugin_id(canonical_name, source_id)
        if canonical_name != module_name:
            logger.warning(
                "Duplicate plugin name detected: "
                f"{canonical_name} (origin={origin}, source={source_id}). "
                f"Registering as {module_name}."
            )
        logger.info(f"Found plugin: {canonical_name} in {plugin_dir}")
        metadata = self._load_plugin_metadata(metadata_file)

        plugin_info = PluginInfo(
            metadata.get('name', canonical_name),
            module_name,
            plugin_dir,
            metadata,
            canonical_name=canonical_name,
            source_id=source_id,
            origin=origin,
        )

        plugin_info.builtin = metadata.get('builtin', 'false').lower() == 'true'
        plugin_info.hidden = metadata.get('hidden', 'false').lower() == 'true'

        if canonical_name not in self._plugin_name_index:
            plugin_info.preferred_alias = True
            self._plugin_name_index[canonical_name] = []
        self._plugin_name_index[canonical_name].append(module_name)

        logger.info(f"Adding plugin to registry: {module_name}")
        self._plugins[module_name] = plugin_info
        return True

    def _plugin_source_dir(self, source_url):
        base_name = source_url.rstrip('/').split('/')[-1] or 'plugin-source'
        if base_name.endswith('.git'):
            base_name = base_name[:-4]
        base_name = re.sub(r'[^a-zA-Z0-9._-]+', '-', base_name).strip('-') or 'plugin-source'
        digest = hashlib.sha1(source_url.encode('utf-8')).hexdigest()[:8]
        return os.path.join(self._get_plugin_sources_root(), f"{base_name}-{digest}")

    def syncPluginSources(self, sources, progress_callback=None):
        """Clone or update plugin source repositories."""
        if not sources:
            return

        git_path = shutil.which("git")
        if not git_path:
            logger.error("Git not available; cannot sync plugin sources.")
            return

        os.makedirs(self._get_plugin_sources_root(), exist_ok=True)
        total = len(sources)
        for index, source in enumerate(sources, start=1):
            source = source.strip()
            if not source:
                continue
            dest_dir = self._plugin_source_dir(source)
            if os.path.isdir(dest_dir):
                try:
                    subprocess.run(
                        [git_path, "-C", dest_dir, "pull", "--ff-only"],
                        check=True,
                        stdout=subprocess.PIPE,
                        stderr=subprocess.PIPE,
                    )
                    logger.info(f"Updated plugin source: {source}")
                    if progress_callback:
                        progress_callback(index, total, f"Updated {source}")
                except subprocess.CalledProcessError as exc:
                    logger.error(f"Failed to update plugin source {source}: {exc.stderr.decode('utf-8', 'ignore')}")
                    if progress_callback:
                        progress_callback(index, total, f"Failed to update {source}")
            else:
                try:
                    subprocess.run(
                        [git_path, "clone", source, dest_dir],
                        check=True,
                        stdout=subprocess.PIPE,
                        stderr=subprocess.PIPE,
                    )
                    logger.info(f"Installed plugin source: {source}")
                    if progress_callback:
                        progress_callback(index, total, f"Installed {source}")
                except subprocess.CalledProcessError as exc:
                    logger.error(f"Failed to clone plugin source {source}: {exc.stderr.decode('utf-8', 'ignore')}")
                    if progress_callback:
                        progress_callback(index, total, f"Failed to clone {source}")

    def removePluginSources(self, sources):
        """Remove plugin source repositories."""
        if not sources:
            return

        sources_root = self._get_plugin_sources_root()
        for source in sources:
            source = source.strip()
            if not source:
                continue
            dest_dir = self._plugin_source_dir(source)
            if not os.path.isdir(dest_dir):
                continue
            if os.path.commonpath([dest_dir, sources_root]) != sources_root:
                logger.warning(f"Skipping removal outside plugin sources root: {dest_dir}")
                continue
            try:
                shutil.rmtree(dest_dir)
                logger.info(f"Removed plugin source: {source}")
            except Exception as exc:
                logger.error(f"Failed to remove plugin source {source}: {exc}")

    def _load_plugin_metadata(self, metadata_file):
        """Load plugin metadata from a file."""
        metadata = {}

        if os.path.isfile(metadata_file):
            try:
                with open(metadata_file, 'r', encoding='utf-8') as f:
                    contents = f.read()

                has_section_header = False
                for line in contents.splitlines():
                    stripped = line.strip()
                    if not stripped or stripped.startswith('#') or stripped.startswith(';'):
                        continue
                    if stripped.startswith('[') and stripped.endswith(']'):
                        has_section_header = True
                        break

                if has_section_header:
                    parser = configparser.ConfigParser()
                    try:
                        parser.read_string(contents)
                        if parser.sections():
                            for section in parser.sections():
                                for key, value in parser[section].items():
                                    metadata[key.strip().lower()] = value.strip()
                            return metadata
                    except configparser.Error as e:
                        logger.warning(f"Plugin metadata INI parse failed for {metadata_file}: {e}")

                for line in contents.splitlines():
                    line = line.strip()
                    if not line or line.startswith('#') or line.startswith(';') or line.startswith('['):
                        continue

                    if '=' in line:
                        key, value = line.split('=', 1)
                        metadata[key.strip().lower()] = value.strip()
            except Exception as e:
                logger.error(f"Error loading plugin metadata: {e}")

        return metadata

    def getActivePlugins(self):
        """Get the list of active plugin names."""
        return self._active_plugins

    def get_active_plugins(self):
        """Get the list of active plugin instances."""
        active_instances = []
        for plugin_name in self._active_plugins:
            if plugin_name in self._plugins:
                plugin_info = self._plugins[plugin_name]
                if plugin_info.loaded and plugin_info.instance:
                    active_instances.append(plugin_info.instance)
        return active_instances

    def _resolve_plugin_info(self, plugin_name):
        if not plugin_name:
            return None

        if not self._plugins:
            self.rescanPlugins()

        plugin_name_lower = plugin_name.lower()
        candidates = []

        for info in self.plugins:
            module_name = info.get_module_name()
            canonical_name = info.get_canonical_name()
            if plugin_name == module_name:
                return info
            if plugin_name_lower == module_name.lower():
                candidates.append(info)
            elif plugin_name_lower == canonical_name.lower():
                candidates.append(info)

        if not candidates:
            return None

        for info in candidates:
            if info.builtin:
                return info
        for info in candidates:
            if info.preferred_alias:
                return info
        return candidates[0]

    def _get_plugin_dbus_module_name(self, plugin_info, plugin_instance):
        if not plugin_info or not plugin_instance:
            return ''
        if hasattr(plugin_instance, "get_dbus_module_name"):
            module_name = plugin_instance.get_dbus_module_name()
        else:
            module_name = f"Plugin_{plugin_info.get_module_name()}"
        return module_name or ''

    def _register_plugin_dbus_module(self, plugin_info):
        if not plugin_info or not plugin_info.instance:
            return

        module_name = self._get_plugin_dbus_module_name(plugin_info, plugin_info.instance)
        if not module_name:
            return

        try:
            controller = dbus_service.get_remote_controller()
            controller.register_decorated_module(module_name, plugin_info.instance)
            logger.info(f"Registered D-Bus module for plugin {plugin_info.get_module_name()}: {module_name}")
        except Exception as error:
            logger.error(f"Failed to register D-Bus module for plugin {plugin_info.get_module_name()}: {error}")

    def _deregister_plugin_dbus_module(self, plugin_info):
        if not plugin_info or not plugin_info.instance:
            return

        module_name = self._get_plugin_dbus_module_name(plugin_info, plugin_info.instance)
        if not module_name:
            return

        try:
            controller = dbus_service.get_remote_controller()
            controller.deregister_module_commands(module_name)
            logger.info(f"Deregistered D-Bus module for plugin {plugin_info.get_module_name()}: {module_name}")
        except Exception as error:
            logger.error(f"Failed to deregister D-Bus module for plugin {plugin_info.get_module_name()}: {error}")

    @dbus_service.command
    def list_plugins(self):
        """Returns a list of available plugin module names."""
        if not self._plugins:
            self.rescanPlugins()
        return [info.get_module_name() for info in self.plugins]

    @dbus_service.command
    def list_active_plugins(self):
        """Returns a list of currently active plugin module names."""
        return [info.get_module_name() for info in self.plugins if info.loaded]

    @dbus_service.parameterized_command
    def is_plugin_active(self, plugin_name: str) -> bool:
        """Returns True if the specified plugin is active."""
        plugin_info = self._resolve_plugin_info(plugin_name)
        if not plugin_info:
            return False
        return self.isPluginActive(plugin_info)

    @dbus_service.parameterized_command
    def set_plugin_active(self, plugin_name: str, active: bool) -> bool:
        """Enable or disable a plugin for this session only."""
        plugin_info = self._resolve_plugin_info(plugin_name)
        if not plugin_info:
            return False

        if plugin_info.builtin and not active:
            logger.warning(f"Plugin {plugin_info.get_module_name()} is builtin and cannot be disabled")
            return False

        self.setPluginActive(plugin_info, active)
        if active:
            return plugin_info.loaded
        return not plugin_info.loaded

    @dbus_service.command
    def rescan_plugins(self):
        """Rescans plugin directories and refreshes the plugin list."""
        self.rescanPlugins()
        return True

    def setActivePlugins(self, activePlugins):
        """Set active plugins and sync their state."""
        logger.info(f"PLUGIN SYSTEM: setActivePlugins called with: {activePlugins}")
        logger.info(f"Setting active plugins: {activePlugins}")

        original_active = list(activePlugins or [])
        normalized_requested = []
        for name in original_active:
            if not name:
                continue
            name_lower = name.lower()
            alias = LEGACY_PLUGIN_NAME_ALIASES.get(name_lower)
            if alias:
                logger.info(f"Mapping legacy plugin name {name} to {alias}")
                name = alias
            normalized_requested.append(name)
        activePlugins = normalized_requested
        if activePlugins != original_active:
            try:
                from . import settings as settings_module
                settings_module.activePlugins = list(activePlugins)
            except Exception:
                logger.debug("Unable to normalize settings.activePlugins for legacy plugin aliases.")

        # Make sure we have scanned for plugins first
        if not self._plugins:
            logger.info("No plugins found, rescanning...")
            self.rescanPlugins()

        plugin_by_id = {info.get_module_name(): info for info in self.plugins}
        plugin_by_id_lower = {name.lower(): info for name, info in plugin_by_id.items()}
        preferred_by_canonical = {
            info.get_canonical_name().lower(): info.get_module_name()
            for info in self.plugins if info.preferred_alias
        }
        canonical_with_builtin = {
            info.get_canonical_name().lower()
            for info in self.plugins if info.builtin
        }

        normalized_active = []
        seen_canonicals = set()
        unknown_active = []

        for name in activePlugins:
            if not name:
                continue
            name_lower = name.lower()
            plugin_info = plugin_by_id.get(name) or plugin_by_id_lower.get(name_lower)
            if plugin_info:
                canonical_lower = plugin_info.get_canonical_name().lower()
                if canonical_lower in canonical_with_builtin and not plugin_info.builtin:
                    logger.warning(
                        f"Skipping plugin {plugin_info.get_module_name()} because builtin plugin "
                        f"uses name {plugin_info.get_canonical_name()}"
                    )
                    continue
                if canonical_lower in seen_canonicals:
                    logger.warning(
                        f"Skipping plugin {plugin_info.get_module_name()} because another plugin "
                        f"with name {plugin_info.get_canonical_name()} is already active"
                    )
                    continue
                normalized_active.append(plugin_info.get_module_name())
                seen_canonicals.add(canonical_lower)
                continue

            preferred_id = preferred_by_canonical.get(name_lower)
            if preferred_id:
                preferred_info = plugin_by_id.get(preferred_id)
                canonical_lower = name_lower
                if preferred_info and canonical_lower in canonical_with_builtin and not preferred_info.builtin:
                    logger.warning(
                        f"Skipping plugin {preferred_id} because builtin plugin uses name {preferred_info.get_canonical_name()}"
                    )
                    continue
                if canonical_lower in seen_canonicals:
                    logger.warning(
                        f"Skipping plugin {preferred_id} because another plugin with name {name} is already active"
                    )
                    continue
                normalized_active.append(preferred_id)
                seen_canonicals.add(canonical_lower)
                continue

            unknown_active.append(name)

        self._active_plugins = normalized_active + unknown_active

        # Log active vs available plugins
        available_plugins = [p.get_module_name() for p in self.plugins]
        available_aliases = [p.get_canonical_name() for p in self.plugins if p.preferred_alias]
        available_plugins_lower = {p.lower() for p in available_plugins}
        available_aliases_lower = {p.lower() for p in available_aliases}
        logger.info(f"Available plugins: {available_plugins}")
        logger.info(f"Active plugins: {self._active_plugins}")
        
        # Check specifically for DisplayVersion
        if 'DisplayVersion' in self._active_plugins:
            logger.info("DisplayVersion is in active plugins list!")
        else:
            logger.warning("DisplayVersion is NOT in active plugins list!")

        # Find missing plugins
        missing_plugins = [
            p for p in self._active_plugins
            if p not in available_plugins
            and p not in available_aliases
            and p.lower() not in available_plugins_lower
            and p.lower() not in available_aliases_lower
        ]
        if missing_plugins:
            logger.warning(f"Active plugins not found: {missing_plugins}")

        self.syncAllPluginsActive()
        logger.info("=== PluginSystemManager.setActivePlugins completed ===")

    def setPluginActive(self, pluginInfo, active):
        """Set the active state of a plugin."""
        if pluginInfo.builtin:
            active = True

        pluginName = pluginInfo.get_module_name()

        if active:
            if pluginName not in self.getActivePlugins():
                if self.loadPlugin(pluginInfo):
                    self._active_plugins.append(pluginName)
        else:
            if pluginName in self.getActivePlugins():
                if self.unloadPlugin(pluginInfo):
                    self._active_plugins.remove(pluginName)

    def isPluginActive(self, pluginInfo):
        """Check if a plugin is active."""
        module_name = pluginInfo.get_module_name()
        canonical_name = pluginInfo.get_canonical_name()

        # Builtin plugins are always active
        if pluginInfo.builtin:
            logger.debug(f"Plugin {module_name} is builtin, active by default")
            return True

        # If a plugin is already loaded, it's active
        if pluginInfo.loaded:
            logger.debug(f"Plugin {module_name} is already loaded, considered active")
            return True

        # Check case-insensitive match in active plugins list
        active_plugins = self.getActivePlugins()

        # Try exact match first
        if module_name in active_plugins:
            logger.debug(f"Plugin {module_name} found in active plugins list")
            return True

        if pluginInfo.preferred_alias and canonical_name in active_plugins:
            logger.debug(f"Plugin {module_name} matched canonical name {canonical_name}")
            return True

        # Try case-insensitive match
        module_name_lower = module_name.lower()
        canonical_lower = canonical_name.lower()
        is_active = any(plugin.lower() == module_name_lower for plugin in active_plugins)
        if not is_active and pluginInfo.preferred_alias:
            is_active = any(plugin.lower() == canonical_lower for plugin in active_plugins)

        if is_active:
            logger.debug(f"Plugin {module_name} found in active plugins list (case-insensitive match)")
        else:
            logger.debug(f"Plugin {module_name} not found in active plugins list")

        return is_active

    def syncAllPluginsActive(self):
        """Sync the active state of all plugins."""
        logger.info("Syncing active state of all plugins")

        # Log plugin status before syncing
        if PLUGIN_DEBUG:
            for pluginInfo in self.plugins:
                is_active = self.isPluginActive(pluginInfo)
                is_loaded = pluginInfo.loaded
                logger.debug(f"Plugin {pluginInfo.get_module_name()}: active={is_active}, loaded={is_loaded}")

        # First unload inactive plugins
        for pluginInfo in self.plugins:
            if not self.isPluginActive(pluginInfo) and pluginInfo.loaded:
                logger.info(f"Unloading inactive plugin: {pluginInfo.get_module_name()}")
                self.unloadPlugin(pluginInfo)

        # Then load active plugins
        for pluginInfo in self.plugins:
            if self.isPluginActive(pluginInfo) and not pluginInfo.loaded:
                logger.info(f"Loading active plugin: {pluginInfo.get_module_name()}")
                result = self.loadPlugin(pluginInfo)
                logger.info(f"Plugin {pluginInfo.get_module_name()} load result: {result}")

        # Log final plugin status
        active_plugins = [p.get_module_name() for p in self.plugins if p.loaded]
        logger.info(f"Active plugins after sync: {active_plugins}")
        inactive_plugins = [p.get_module_name() for p in self.plugins if not p.loaded]
        logger.info(f"Inactive plugins after sync: {inactive_plugins}")

    def loadPlugin(self, pluginInfo):
        """Load a plugin."""
        # Skip if pluggy is not available
        if not PLUGGY_AVAILABLE:
            logger.info(f"Skipping plugin {pluginInfo.get_name()}: pluggy not available")
            return False

        module_name = pluginInfo.get_module_name()
        logger.info(f"=== PluginSystemManager.loadPlugin starting for: {module_name} ===")

        try:
            # Already loaded?
            if pluginInfo.loaded:
                logger.info(f"Plugin {module_name} already loaded, skipping")
                return True

            # Try to find the plugin file
            module_name = pluginInfo.get_module_name()
            plugin_dir = pluginInfo.get_module_dir()

            # Check for plugin.py first (standard format)
            plugin_file = os.path.join(plugin_dir, "plugin.py")

            # Fall back to [PluginName].py if plugin.py doesn't exist
            if not os.path.exists(plugin_file):
                canonical_name = pluginInfo.get_canonical_name()
                alternative_plugin_file = os.path.join(plugin_dir, f"{canonical_name}.py")
                if os.path.exists(alternative_plugin_file):
                    plugin_file = alternative_plugin_file
                    logger.info(f"Using alternative plugin file: {alternative_plugin_file}")

            if not os.path.exists(plugin_file):
                logger.error(f"Plugin file not found: {plugin_file}")
                return False

            logger.info(f"Loading plugin from: {plugin_file}")
            spec = importlib.util.spec_from_file_location(module_name, plugin_file)
            if spec is None:
                logger.error(f"Failed to create spec for plugin: {module_name}")
                return False

            module = importlib.util.module_from_spec(spec)
            spec.loader.exec_module(module)
            pluginInfo.module = module

            # Find Plugin class
            plugin_class = None
            for attr_name in dir(module):
                attr = getattr(module, attr_name)
                if (inspect.isclass(attr) and 
                    attr.__module__ == module.__name__ and
                    hasattr(attr, 'activate')):
                    plugin_class = attr
                    logger.info(f"Found plugin class: {attr.__name__} in {module_name}")
                    break

            if not plugin_class:
                logger.error(f"No plugin class found in {module_name}")
                return False

            # Create and initialize plugin instance
            logger.info(f"Creating instance of plugin class: {plugin_class.__name__}")
            plugin_instance = plugin_class()
            pluginInfo.instance = plugin_instance

            # Ensure plugins have a reference to the app
            plugin_instance.app = self.getApp()
            logger.info(f"Set app reference for plugin: {module_name}")

            if hasattr(plugin_instance, 'set_app'):
                plugin_instance.set_app(self.getApp())
                logger.info(f"Called set_app() for plugin: {module_name}")

            if hasattr(plugin_instance, 'set_plugin_info'):
                plugin_instance.set_plugin_info(pluginInfo)
                logger.info(f"Called set_plugin_info() for plugin: {module_name}")

            # Register with pluggy and activate
            if self.plugin_manager is None:
                logger.error(f"Plugin manager is None when loading {module_name}")
                return False

            logger.info(f"Registering plugin with pluggy: {module_name}")
            self.plugin_manager.register(plugin_instance)

            try:
                logger.info(f"Activating plugin: {module_name}")
                self.plugin_manager.hook.activate(plugin=plugin_instance)
            except Exception as e:
                logger.error(f"Error activating plugin {module_name}: {e}")
                import traceback
                logger.error(traceback.format_exc())
                return False

            pluginInfo.loaded = True
            logger.info(f"Successfully loaded plugin: {module_name}")

            self._register_plugin_dbus_module(pluginInfo)

            # Register any global keybindings from the plugin
            self.register_plugin_global_keybindings(pluginInfo.instance)

            return True

        except Exception as e:
            logger.error(f"Failed to load plugin {module_name}: {e}")
            import traceback
            logger.error(traceback.format_exc())
            return False

    def unloadPlugin(self, pluginInfo):
        """Unload a plugin."""
        # Skip if pluggy is not available
        if not PLUGGY_AVAILABLE:
            return False

        if pluginInfo.builtin:
            return False

        module_name = pluginInfo.get_module_name()

        try:
            # Not loaded?
            if not pluginInfo.loaded:
                return True

            # Deactivate plugin
            plugin_instance = pluginInfo.instance
            if plugin_instance:
                try:
                    self.plugin_manager.hook.deactivate(plugin=plugin_instance)
                except Exception as e:
                    logger.error(f"Error deactivating plugin {module_name}: {e}")

                self._deregister_plugin_dbus_module(pluginInfo)

                # Unregister from pluggy
                self.plugin_manager.unregister(plugin_instance)

            # Clean up
            pluginInfo.instance = None
            pluginInfo.loaded = False

            logger.info(f"Unloaded plugin: {module_name}")
            return True

        except Exception as e:
            logger.error(f"Failed to unload plugin {module_name}: {e}")
            return False

    def unloadAllPlugins(self, ForceAllPlugins=False):
        """Unload all plugins."""
        if not PLUGGY_AVAILABLE:
            return

        for pluginInfo in self.plugins:
            if ForceAllPlugins or pluginInfo.loaded:
                self.unloadPlugin(pluginInfo)
