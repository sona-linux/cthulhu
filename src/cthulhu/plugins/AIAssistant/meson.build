aiassistant_python_sources = files([
  '__init__.py',
  'plugin.py',
  'ai_providers.py'
])

python3.install_sources(
  aiassistant_python_sources,
  subdir: 'cthulhu/plugins/AIAssistant'
)

install_data(
  'plugin.info',
  install_dir: python3.get_install_dir() / 'cthulhu' / 'plugins' / 'AIAssistant'
)