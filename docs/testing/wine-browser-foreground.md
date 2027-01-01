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
  X11 foreground window ID, or the frame is inside the foreground Wine
  virtual desktop (below).

## Wine virtual desktops

With a Wine virtual desktop (`Explorer\Desktop`, global or per program, as
`winetricks vd=...` sets), the window manager only sees the desktop's X11
window, owned by Wine's `explorer.exe /desktop`. Program windows are its X11
children, so no frame's own X11 window is ever the foreground client. Wine
Access then also gives each frame `wine-access-x11-desktop`, the desktop's
X11 window. A frame whose `wine-access-x11-window` does not match is accepted
through the desktop only when:

- its `wine-access-x11-desktop` is the decimal X11 foreground window ID;
- the publisher passes the same identity and prefix checks against the
  desktop's process;
- the frame is active, showing and not iconified. Wine Access marks a frame
  active only while it is Wine's foreground window, and a desktop has one, so
  background programs sharing the desktop stay rejected;
- its bounds overlap the desktop's X11 bounds. Exact bounds cannot match: the
  frame is smaller than the desktop and may extend past its edges.

Because every window in the desktop shares one X11 client, a dialog or
another program in that desktop can replace the correlated window by
becoming active. Even a previously correlated desktop frame must pass the
fresh state and bounds checks on each event. Cthulhu's window-title tracking
still reads X11 titles, which name the desktop. OCR requires an independently
matched X11 client rectangle; virtual desktop children do not qualify for
that mapping.

Event handling and recovery use both window attributes. Recovery first
skips applications whose process matches neither the foreground client nor
an eligible Wine publisher, then checks each remaining frame. OCR and the
Steam overlay exception use own-window correlation only.

After a main frame has passed own-window checks, focused menu items and active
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
go test ./internal/atspi ./internal/wine/... -run 'TestWinePublisher|TestWineVirtualDesktop|TestWineForeground|TestNestedWindow|TestFlatpak|TestForeground|TestDiscover' -count=1
```

The fake `/proc` fixtures cover accepted publishers, executable variants,
missing/wrong markers, different/missing prefixes, Steam and default prefixes,
symlink aliases, different/invalid/missing window IDs, non-Wine owners,
missing processes, user/PID boundaries and cache isolation between windows
and publishers. Virtual desktop fixtures cover frames inside and outside the
foreground desktop, missing markers, other prefixes, malformed desktop IDs
and overlap bounds; the own-window mapping must not widen. Existing Wine
discovery tests exercise the shared prefix and executable helpers. Existing
foreground tests retain geometry checks. Wine Access's
`ctest -R window-publisher-desktop` checks the attribute, moving desktop
geometry, and dialog focus ordering.

For a native Cthulhu check, build Wine Access and run:

```sh
GOWORK=off python3 tests/native_test_session.py env \
  CTHULHU_WINE_PUBLISHER=/path/to/wine-access/build/wine-access-browser-publisher \
  go test ./internal/atspi -run '^TestNativeWineVirtualDesktopForeground$' -count=1 -v
```

The fixture uses two real publisher processes on a synthetic X11 desktop
to exercise active-state rejection and handoffs between publisher buses.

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
6. In a prefix with a Wine virtual desktop, arrow through a published
   program's list or menu and confirm each item speaks. Open a dialog and
   confirm its first focus speaks; close it and confirm focus returns. Switch
   to another Linux application and back. With two programs in one desktop,
   confirm only the foreground one speaks.

Fake-process tests do not establish live Wine integration, audible speech,
physical input or Braille acceptance.
