# Cthulhu Development Guide

This document applies to the Cthulhu fork maintained by Storm Dragon.
Cthulhu is forked from Orca; prior Orca maintainers and contributors are part
of the upstream history, but they are not current maintainers of this fork.

## Local Development Build

To develop Cthulhu without overwriting your system installation, use the provided build scripts:

### Building Locally

```bash
# Build and install to ~/.local
./build-local.sh

# Clean build and rebuild everything
./clean-local.sh --build-only
./build-local.sh
```

This installs Cthulhu to `~/.local/bin/cthulhu` without touching your system installation.

### Testing the Local Build

```bash
# Test the local installation
./test-local.sh

# Run the local version directly
~/.local/bin/cthulhu --version
```

### Running Local Cthulhu

```bash
# Method 1: Direct path
~/.local/bin/cthulhu

# Method 2: Add to PATH (add to ~/.bashrc)
export PATH="$HOME/.local/bin:$PATH"
cthulhu
```

### Cleaning Up

```bash
# Clean build artifacts only
./clean-local.sh --build-only

# Remove local installation only  
./clean-local.sh --install-only

# Clean everything (build artifacts + local installation)
./clean-local.sh
```

## D-Bus Remote Controller

Cthulhu now includes a D-Bus service for remote control:

- **Service**: `org.stormux.Cthulhu1.Service`
- **Path**: `/org/stormux/Cthulhu1/Service`
- **Requires**: `dasbus` library (should be installed)

### Testing D-Bus Service

```bash
# Start Cthulhu with D-Bus service
~/.local/bin/cthulhu

# In another terminal, test the service
busctl --user call org.stormux.Cthulhu1.Service /org/stormux/Cthulhu1/Service org.stormux.Cthulhu1.Service GetVersion

# Present a message via D-Bus
busctl --user call org.stormux.Cthulhu1.Service /org/stormux/Cthulhu1/Service org.stormux.Cthulhu1.Service PresentMessage s "Hello from D-Bus"
```

## Wine Accessibility Helper

On x86_64, Meson's default `-Dwine-access=auto` builds the helper when `cmake`, `winegcc`,
`wineg++`, and `widl` are available. Use `-Dwine-access=enabled` to require it or
`-Dwine-access=disabled` for an architecture-independent Cthulhu-only build.

The helper implements the NVDA Controller 1, 2, and 3 RPC interfaces and forwards standard MSAA
events to Cthulhu's D-Bus service. SSML currently returns `ERROR_NOT_SUPPORTED` because Cthulhu
cannot preserve backend-independent mark callbacks and synchronous completion semantics.

## Development Workflow

1. **Make changes** to the code
2. **Build locally**: `./build-local.sh`
3. **Test**: `./test-local.sh`
4. **Run**: `~/.local/bin/cthulhu`
5. **Clean when done**: `./clean-local.sh --build-only`

## Git Repository Management

The `.gitignore` file is configured to exclude:
- Build artifacts (`_build`, `_build_releasecheck`, `meson-private`, etc.)
- Generated Python files (`cthulhu_bin.py`, `cthulhu_i18n.py`, etc.)
- Python bytecode (`*.pyc`, `__pycache__/`)

Before committing:
```bash
# Clean build artifacts to avoid committing them
./clean-local.sh --build-only

# Check what will be committed
git status
```

## Dependencies

- **Runtime**: python3, pygobject-3.0, pluggy, tomlkit, AT-SPI2
- **Build**: meson, ninja, gettext
- **Optional**: dasbus (for D-Bus service), BrlTTY, speech-dispatcher, piper-tts

Install build dependencies on Arch Linux:
```bash
sudo pacman -S meson ninja gettext python-dasbus python-tomlkit
```
