# Wine browser publisher foreground ownership

Wine browser accessibility comes from a separate publisher, whose D-Bus PID
differs from the Wine process owning the X11 browser window. Foreground
correlation applies the existing Flatpak mapping first, then accepts a Wine
publisher only when:

- Both PIDs are positive, distinct and owned by the reader's user.
- The publisher's environment contains `WINE_ACCESS_BROWSER_PUBLISHER=1`.
- The X11 client's executable is `wine`, `wine64`, `wine-preloader` or
  `wine64-preloader` (the same executable check used by Wine discovery).
- Both processes resolve to the same Wine prefix: `WINEPREFIX`, otherwise
  `STEAM_COMPAT_DATA_PATH/pfx`, otherwise the process's own `HOME/.wine`.
  Paths are cleaned and symlinks resolved where available; missing or
  relative paths cannot establish ownership.
- The accessible frame's `wine-access-x11-window` attribute is the decimal
  X11 foreground window ID.

This only maps process identity. Existing active, showing, non-iconified,
bounds and correlated-window checks still apply. Event handling, recovery
and OCR use the window-aware mapping. Recovery first skips applications whose
process matches neither the foreground client nor an eligible Wine publisher,
so unrelated frames are never fetched; it then checks each remaining frame,
including its `wine-access-x11-window` attribute.

After a main frame has passed those checks, focused menu items and active
menu popups from that same publisher bus use the normal native-toolkit menu
exception. Their windows can differ from the X11 foreground window while
Wine retains focus in the main frame. The publisher still needs its marker,
same-user identity and matching prefix. Other providers, ordinary sibling
frames and uncorrelated publishers cannot use this exception.

The GLib thread caches positive and negative process matches by publisher PID
and X11 window ID, with at most 128 entries. Like Flatpak comparisons, these
entries last until the foreground window, client PID or known state changes.
Cached process rejections avoid AT-SPI attribute queries for unrelated
providers. An eligible frame's attribute is checked on every call, so a sibling
frame cannot borrow a cached match. No process scan or init system is required
by the mapping.

## Automated checks

```sh
go test ./internal/atspi ./internal/wine/... -run 'TestWinePublisher|TestFlatpak|TestForeground|TestDiscover' -count=1
```

The fake `/proc` fixtures cover accepted publishers, executable variants,
missing/wrong markers, different/missing prefixes, Steam and default prefixes,
symlink aliases, different/invalid/missing window IDs, non-Wine owners,
missing processes, user/PID boundaries and cache isolation between windows
and publishers. Existing Wine discovery tests exercise the shared prefix
and executable helpers. Existing foreground tests retain geometry checks.

## Live acceptance

After human diff review, use a freshly built reader and a publisher providing
the marker, prefix and frame attribute. Replacing the active reader requires
the maintainer's authorization.

1. Focus the Wine browser and navigate controls and document content. Confirm
   speech and, if connected, Braille follow focus.
2. Switch to another application and back, including a window that retains its
   focused child without emitting another focus event. Confirm recovery works
   and background browser events do not interrupt the other application.
3. Open a second browser window in the same prefix. Each frame must carry its
   own X11 ID; the inactive frame must not acquire the active window's ownership.
4. Exercise OCR on the foreground browser and confirm it rejects a stale or
   background target after switching windows.
5. Check an ordinary native application and an available Flatpak application
   for foreground navigation and recovery regressions.

Fake-process tests do not establish live Wine integration, audible speech,
physical input or Braille acceptance.
