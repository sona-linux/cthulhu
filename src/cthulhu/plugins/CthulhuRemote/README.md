# Cthulhu Remote

Cthulhu Remote is an NVDA Remote-style assistive technology relay plugin. It is
intended for remote help between screen reader users: one user can control
another user's desktop through keyboard input and receive the remote screen
reader's speech feedback.

This is not graphical screen sharing. It does not forward a framebuffer, window
image, VNC/RDP session, or screenshots. The useful channel is screen reader
output and remote input.

## Current Status

### Working

- Plugin installs and loads as `CthulhuRemote`.
- The plugin is registered as a D-Bus module when loaded.
- The transport connects outbound to NVDA Remote-compatible relay servers over
  TLS.
- The default relay port is `6837`.
- Protocol version `2` is used.
- `cthulhuremote://` URLs are parsed.
- `nvdaremote://` URLs are accepted and rewritten to `cthulhuremote://`.
- `master` and `slave` connection modes are represented.
- Random connection keys can be generated.
- Invite URLs can be copied for the opposite role.
- The local clipboard can be pushed to connected peers.
- Incoming remote speech is spoken through Cthulhu.
- Incoming remote speech is suppressed from speech monitor callbacks to avoid
  echo loops.
- In `slave` mode, local Cthulhu speech is forwarded to the relay as `speak`
  messages.
- In `slave` mode, incoming remote key messages are mapped from common Windows
  virtual-key codes or keysyms to AT-SPI key events.
- Disconnect and mute gestures are registered:
  - `cthulhu+alt+page_down`: disconnect
  - `cthulhu+alt+delete`: mute or unmute incoming remote output
  - `cthulhu+control+shift+c`: push clipboard text

### Partially Implemented

- NVDA Remote compatibility is intentional at the relay-message level, but
  cross-client interoperability with NVDA has not been verified.
- Remote key injection exists on the controlled/slave side, but master-side key
  capture and forwarding is not implemented yet.
- Braille message types exist, but braille routing is not implemented.
- TLS certificate verification is enabled by default, and an insecure mode
  exists, but there is no trust-on-first-use certificate workflow.
- Connection state is exposed, but there is no complete user-facing connection
  dialog.

### Not Implemented

- Graphical screen sharing.
- Screenshot forwarding.
- VNC/RDP integration.
- Master-side keyboard forwarding.
- Remote braille display output.
- Remote braille input routing.
- Tone, wave, and other non-speech remote audio events.
- Ping/keepalive handling.
- Relay error presentation beyond basic logging/messages.
- Preferences UI for host, port, key, mode, certificate trust, and invite
  management.

## Intended User Model

The typical assistive remote-support flow is:

1. The person needing help runs Cthulhu and connects as `slave`.
2. The helper runs Cthulhu and connects as `master`.
3. The helper sends keyboard commands through the relay.
4. The controlled desktop receives those keys locally.
5. The controlled machine's Cthulhu speech is sent back to the helper.

Examples this is meant to support:

- Teaching someone how to use a program.
- Helping with a stuck dialog or inaccessible workflow.
- Typing into the remote user's editor or terminal.
- Navigating menus and controls with speech feedback.

Things it does not solve by itself:

- Visual captchas that require seeing an image.
- Visual inspection of a remote screen.
- Mouse-driven visual troubleshooting without another channel.

## Implementation Checklist

### Core Protocol

- [x] Define protocol constants and message types.
- [x] Serialize and parse newline-delimited JSON messages.
- [x] Connect to relay servers over TLS.
- [x] Send `protocol_version` and `join` messages after connecting.
- [x] Dispatch inbound messages on the GLib main loop.
- [ ] Add ping/keepalive handling.
- [ ] Present relay `error` and `nvda_not_connected` messages clearly.
- [ ] Verify exact payload compatibility with current NVDA Remote clients.

### Connection Management

- [x] Parse `cthulhuremote://` URLs.
- [x] Accept `nvdaremote://` URLs.
- [x] Support host, port, key, mode, and insecure TLS fields.
- [x] Track connection states.
- [x] Expose D-Bus commands for connect, disconnect, state, key generation, and
  invite URL copying.
- [ ] Add an accessible GTK connection dialog.
- [ ] Add saved/recent relay configuration if desired.
- [ ] Add trust-on-first-use certificate handling or a clear certificate trust
  workflow.
- [ ] Add better reconnect/backoff status reporting.

### Speech

- [x] Speak incoming remote `speak` messages locally.
- [x] Support muting incoming remote speech.
- [x] Prevent inbound remote speech from being echoed back to the relay.
- [x] Forward local speech to the relay in `slave` mode.
- [ ] Decide whether master mode should ever forward local speech.
- [ ] Preserve richer speech sequence details if needed instead of flattening to
  plain text.
- [ ] Verify behavior with speech interruption and cancellation across two live
  clients.

### Keyboard Control

- [x] Receive remote key messages in `slave` mode.
- [x] Map common Windows virtual-key codes to Linux keysyms.
- [x] Inject remote key presses/releases with AT-SPI.
- [ ] Capture local keyboard events in `master` mode.
- [ ] Forward master key events as remote `key` messages.
- [ ] Prevent forwarded keys from also acting on the master's local desktop,
  unless intentionally passed through.
- [ ] Preserve modifier press/release ordering.
- [ ] Verify Xorg behavior.
- [ ] Verify Wayland behavior without weakening Xorg support.
- [ ] Add tests for key payload generation and modifier handling.

### Clipboard

- [x] Push local clipboard text to connected peers.
- [x] Receive remote clipboard text into the local clipboard.
- [ ] Add a command or dialog control for pull/request clipboard if protocol
  support is available.
- [ ] Decide how to handle large clipboard payloads.
- [ ] Add tests for empty, plain text, and multiline clipboard text.

### Braille

- [ ] Route incoming remote `display` messages to Cthulhu braille output.
- [ ] Implement `set_display_size`.
- [ ] Implement `set_braille_info` if required for compatibility.
- [ ] Route local braille input as remote `braille_input` messages when acting
  as master.
- [ ] Verify routing keys and cursor-routing behavior.
- [ ] Add tests around braille payload parsing and ignored/unsupported fields.

### Audio And Miscellaneous Messages

- [ ] Implement or intentionally ignore `tone`.
- [ ] Implement or intentionally ignore `wave`.
- [ ] Decide whether `index` is relevant to Cthulhu speech.
- [ ] Handle `send_SAS` with a clear Linux-specific message.
- [ ] Log unsupported message types at debug level without spamming users.

### User Interface

- [x] Register basic gestures for disconnect, mute, and clipboard push.
- [ ] Add connect/disconnect controls to plugin preferences.
- [ ] Add host, port, key, mode, and insecure TLS fields.
- [ ] Add generate-key and copy-invite controls.
- [ ] Add connection status text suitable for screen reader users.
- [ ] Ensure Tab and Shift+Tab navigate the entire dialog.
- [ ] Associate GTK labels with their controls.

### Tests And Verification

- [x] Test URL parsing.
- [x] Test serializer message type values.
- [x] Test common key mapping.
- [x] Test plugin loading through the plugin manager.
- [x] Test additive speech monitor callbacks.
- [x] Test remote speech echo suppression.
- [x] Test slave-mode local speech forwarding.
- [x] Test that master mode does not forward local speech.
- [ ] Add transport tests with a fake relay socket.
- [ ] Add connection-state transition tests.
- [ ] Add D-Bus introspection or command exposure tests for the plugin module.
- [ ] Test against a live NVDA Remote-compatible relay.
- [ ] Test Cthulhu-to-Cthulhu master/slave operation.
- [ ] Test NVDA master to Cthulhu slave.
- [ ] Test Cthulhu master to NVDA slave after master key forwarding exists.

## Suggested Next Steps

1. Add an accessible connection dialog so the plugin can be used without manual
   D-Bus calls.
2. Implement ping/error handling to improve relay behavior and diagnostics.
3. Design master-side key forwarding carefully around Cthulhu's existing input
   event manager.
4. Add fake-relay tests before broad live testing.
5. Perform live two-client testing and record exact compatibility gaps.

