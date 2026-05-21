cthulhu_remote_python_sources = files([
  '__init__.py',
  'connection_info.py',
  'local_machine.py',
  'plugin.py',
  'protocol.py',
  'serializer.py',
  'socket_utils.py',
  'transport.py'
])

python3.install_sources(
  cthulhu_remote_python_sources,
  subdir: 'cthulhu/plugins/CthulhuRemote'
)

install_data(
  'plugin.info',
  install_dir: python3.get_install_dir() / 'cthulhu' / 'plugins' / 'CthulhuRemote'
)
