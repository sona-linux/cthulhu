simplepluginsystem_python_sources = files([
  '__init__.py',
  'plugin.py'
])

python3.install_sources(
  simplepluginsystem_python_sources,
  subdir: 'cthulhu/plugins/SimplePluginSystem'
)

install_data(
  'plugin.info',
  install_dir: python3.get_install_dir() / 'cthulhu' / 'plugins' / 'SimplePluginSystem'
)