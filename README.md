# Cthulhu

Cthulhu is a Linux screen reader written in Go.

- [Everyday commands](#everyday-commands): the main keys in both keyboard layouts.
- [Documentation index](docs/README.md): every design and verification document.
- [Repository Guidelines](AGENTS.md): layout, commands, and working safeguards.
- [Contributing](CONTRIBUTING.md): development, accessibility verification, licensing, and the AI-assisted contribution policy.
- [LibreOffice support](LIBREOFFICE_SUPPORT.md): integration boundaries, initial Calc behavior, remaining work, and verification.
- [Progress reporting](PROGRESS_BARS.md): web progress bars, Steam shader processing, and verification.
- [Steam keyboard focus](STEAM_FOCUS.md): Xorg workspace focus recovery, Big Picture overlays, notifications and verification.
- [Ignored applications](docs/testing/ignored-applications.md): turning Cthulhu off for one application, and verification.
- [XTerm handoff](docs/testing/xterm-handoff.md): terminal reader keys, lock state, speech interruption, and verification.
- [Graphical terminals](docs/testing/graphical-terminals.md): repaint coalescing, editing feedback, title animation, and verification.
- [Messaging support](docs/testing/messaging.md): Pidgin and Mumble message review/copy shortcuts, application boundaries, and verification.
- [Flatpak foreground accessibility](docs/testing/flatpak-foreground.md): process identity and proxy matching, tests, and live acceptance.
- [Wine browser foreground ownership](docs/testing/wine-browser-foreground.md): publisher identity, per-window matching, tests, and live acceptance.
- [Background event filtering](docs/testing/background-events.md): early foreground checks, notification exceptions, and performance verification.
- [Browser Find](docs/testing/browser-find.md): native Ctrl+F focus, typing, window ownership and verification.
- [Browse-key focus routing](docs/testing/browser-focus-routing.md): native window transitions, stale foreground metadata, and key-delivery verification.
- [Native i3 announcements](docs/testing/i3-announcements.md): modes, workspaces, window states, urgency, marks, workspace moves, and live verification.
- [MATE window switcher](docs/testing/window-switcher.md): Marco selection announcements, isolated checks, and live verification.
- [MATE desktop](docs/testing/mate-desktop.md): Orca comparison, panel menus and icon labels, regression checks, and live verification.
- [Qt control states](docs/testing/qt-control-states.md): menu checkability, native regressions, and the Qt 5 provider limitation.
- [Audacious GUI](docs/testing/audacious.md): isolated Qt/GTK menu and playlist checks, row-focus fixes, and live verification.
- [Tentacle updates](docs/testing/tentacle-updates.md): package recovery, version comparison, and update verification.
- [Tentacle file installation](docs/testing/tentacle-file-install.md): installing a package file without a repository.

AI-assisted contributions are welcome. Contributors remain responsible for human review and testing before submission; see the [full policy](CONTRIBUTING.md#ai-assisted-contributions).

## Building

Run `./build-cthulhu.sh` to build `cthulhu`, `cthulhu-braille`, and
`cthulhu-input-helper` in the checkout root. The script works from any
directory. It uses Go's automatic toolchain selection with Go 1.21 or newer.
If Go is missing or older, it
downloads the version required by `go.mod`, verifies the archive's SHA-256,
and caches it under `${XDG_CACHE_HOME:-$HOME/.cache}/cthulhu/toolchains`.
It does not replace system Go or require root.

Install a C compiler, `pkg-config`, and the development libraries for GTK3,
AT-SPI, GLib/GIO, GStreamer, X11, XTest, libXi, XFixes, XRes, xkbcommon,
liblouis, and BRLTTY/BrlAPI first. The script checks the pkg-config dependencies;
BrlAPI headers and its library are checked by the compiler during the build.
Bootstrapping Go additionally needs `curl`, `tar`, and `sha256sum`.
See [Contributing](CONTRIBUTING.md#development-and-architecture) and the
Arch package recipes under `distro-packages/Arch-Linux/` for dependencies.

For packaging, put all three binaries in a separate directory and pass build flags
after `--`:

```sh
./build-cthulhu.sh --output-dir build -- -trimpath -mod=readonly
```

Relative output paths start at the caller's directory. `GOFLAGS`, `GOCACHE`,
`GOMODCACHE`, `GOTMPDIR`, and CGO compiler/linker settings are inherited.
CGO defaults to enabled and cannot be disabled. The Braille helper always
uses the `brlapi` build tag. Package recipes install both binaries beside
one another and stage documentation and other resources separately.

`GOTOOLCHAIN` defaults to `auto`; set it explicitly to `local` for builds
that must use an installed toolchain:

```sh
GOTOOLCHAIN=local GOPROXY=off ./build-cthulhu.sh --output-dir build -- -mod=readonly
install -Dm755 build/cthulhu "$pkgdir/usr/bin/cthulhu"
install -Dm755 build/cthulhu-braille "$pkgdir/usr/bin/cthulhu-braille"
install -Dm755 build/cthulhu-input-helper "$pkgdir/usr/bin/cthulhu-input-helper"
```

For offline builds, provision a suitable Go version and module cache in
advance. Build inside the target distribution to link against its native
libraries; downloading Go does not supply those libraries. `--help` lists
the script's options without checking dependencies or accessing the network.

Keep all three executables together when installing or using a custom launch
script. `cthulhu-input-helper` receives remote keyboard input on Xorg. Without
it, Cthulhu can control another computer, but cannot accept its keyboard input.

## Everyday commands

The Cthulhu key is Insert or keypad 0 in the desktop layout and Caps Lock in the
laptop layout. Keypad keys work with Num Lock off. All keys can be changed in
Preferences.

| Action | Desktop | Laptop |
| --- | --- | --- |
| Previous / current / next line | Numpad 7 / 8 / 9 | Cthulhu+U / I / O |
| Previous / current / next word | Numpad 4 / 5 / 6 | Cthulhu+J / K / L |
| Previous / current / next character | Numpad 1 / 2 / 3 | Cthulhu+M / Comma / Period |
| Top / bottom of the window | Cthulhu+Numpad 7 / 9 | Cthulhu+Control+U / O |
| Read all | Numpad Plus | Cthulhu+Semicolon |
| Where am I | Numpad Enter | Cthulhu+Enter |
| Read the window's text by OCR | Cthulhu+O | Cthulhu+Shift+O |

These are the same in both layouts:

- **Cthulhu+H**: learn mode. Press any key to hear what it does.
- **Cthulhu+Space**: Preferences. Add Shift or Control for the current
  application's preferences.
- **Cthulhu+A**: switch between browse and focus mode. Press it twice to stay in
  focus mode, or three times to stay in browse mode.
- **Cthulhu+Shift+A**: actions for the current item.
- **Cthulhu+T**: the time. Press it twice for the date.
- **Cthulhu+F**: font and formatting at the cursor.
- **Cthulhu+N**: the last notification. **Cthulhu+Control+N** lists them.
- **Cthulhu+Control+H**: speech history.
- **Cthulhu+Shift+C**: read the clipboard.
- **Cthulhu+S**: switch between speech, beeps and off.
- **Cthulhu+Control+Arrows**: Up and Down move to the parent and first child
  object. Left and Right belong to quick settings.
- **Cthulhu+Q**: quit.

The sections below describe the other commands.

## Start with the laptop keyboard layout

Run `cthulhu -l` to use the laptop layout with Caps Lock as the Cthulhu
modifier for this session. No number pad is needed. The selection stays
active when switching applications and does not change the saved profile.
Starting without `-l` uses the saved keyboard settings again.

Press Caps Lock+Space to open Preferences. Applying preferences replaces the
temporary selection; save the laptop layout there to make it permanent.
Use `cthulhu -l -s` to open Preferences at startup.

## Login greeter settings

Copy your saved active profile into the LightDM account's default Cthulhu
settings location, without starting or replacing a reader:

```sh
cthulhu --greeter lightdm
```

Run this as your normal user. Cthulhu requests sudo authentication to run the
copy as the `lightdm` account. It discovers that account's home directory and
writes `.local/share/cthulhu/user-settings-go.toml` there, creating directories
as needed. The destination belongs to that account and has mode `0600`.
Cthulhu must be installed where the greeter account can execute it.
LightDM's default greeter account is `lightdm`; custom greeter accounts are
not currently supported.

Use `cthulhu --greeter lightdm --config FILE` to copy from an alternative
configuration. Your normal configuration remains unchanged. The copy contains
one complete active profile, including speech, Braille and keyboard preferences;
application profiles and Tentacles are not copied. Save preferences first:
unsaved changes are not included. Repeating the command updates the installed
settings. A missing source file selects built-in defaults, as at normal startup.

Configure the LightDM GTK greeter's reader command as
`cthulhu --no-tentacles` so it uses that account's default settings. Remove any
explicit `--config` path from an existing reader command to use the new location.
Changes take effect when the greeter reader next starts.

The greeter account needs its own accessibility bus and working audio setup.
Selected voices, Braille tables and custom sound assets must also be installed
and readable by that account. The command copies settings; it does not configure
LightDM or audio, restart a reader, or create a restricted login mode.

Native X11 grab-window regression:
`python3 tests/native_test_session.py env CTHULHU_NATIVE_GRAB_FOREGROUND=1 go test ./internal/platform/xorg -run '^TestNativeInputOnlyGrabForeground$' -count=1`.

## Speech preferences

Quick settings work as in Fenrir and share their behavior through
`screenreader-common/quicksettings`. Cthulhu+Left/Right selects a setting and
Cthulhu+Up/Down changes it; Cthulhu+Control+Left/Right moves between the
Speech, Reading, Keyboard and Tentacles categories. Settings and categories wrap
at both ends; rate, pitch and volume move in steps of 10 and stop at -100 and
100. Speech settings include module, language and voice; selecting a language
clears the explicit voice and limits voice choices to that language. Reading
and Keyboard settings toggle between checked and unchecked, and
Punctuation level and Indentation cycle through their choices. Object
navigation between siblings is Cthulhu+Alt+Left/Right. These changes follow
you across windows, including application profiles, for the current session. Cthulhu+Control+Shift+S saves the choices to
the global profile. Switching windows does not save or discard them. Applying
preferences replaces the temporary quick speech choices; restarting discards
unsaved changes. Saved application overrides still apply on the next startup.

Speech preferences let you adjust rate, pitch and volume directly, without
first disabling a default checkbox. Rate, pitch and volume use Speech
Dispatcher's own -100 through 100 scale, like Fenrir. Settings saved as schema
2 or imported from Orca and Python Cthulhu are converted when loaded, keeping
the same voice; the D-Bus remote API still reports and accepts Orca's 0-100
rate and 0-10 pitch and volume. Unconfigured values display Speech
Dispatcher's defaults when available, or rate 0, pitch 0 and volume 100.
Adjusting a slider creates an explicit setting; untouched values retain their
inheritance, including automatic Uppercase pitch. Apply saves the changes;
Cancel restores the last applied voice. See
[speech preferences verification](docs/testing/speech-preferences.md).

For smoother reading with element types first, open **Preferences → Speech →
Reading settings**, enable **Speak element types first**, and
disable **Break speech into chunks between pauses**. For example, a row of web
links becomes "link Home link Packages link Forums". The two choices are
independent and apply to focused controls, browser reading and Say All.
Punctuation in application text is preserved. Apply saves the choices, including
application-specific preferences. Existing profiles keep Cthulhu's current
name-first reading and pause breaks by default.

## Speech interruption

Incoming announcements queue in order. Focus, selection, state changes,
notifications, tooltips and terminal output let earlier speech finish.
Passive announcements also queue behind Say All. By default, a new key press
or reader command stops earlier speech and clears its pending announcements.
Delayed copies of the key that started a command preserve that command's response.

The Speech tab in Preferences offers **All keys interrupt**, **Control, Enter,
Space, Escape, and arrow keys**, and **Define interruption keys**. All keys
leaves out Shift, Alt, Super, Meta and AltGr pressed by themselves, so typing a
capital letter does not cut off speech; Control still interrupts. The second
choice includes both Control keys, the keypad Enter key and the four arrow keys.
Fenrir offers the same choices with the same keys; both readers share them
through screenreader-common. These choices apply immediately
after Apply and are saved with the profile. Key echo remains independent;
reader commands and explicit stop requests still interrupt speech in every mode.

For custom keys, select **Define interruption keys**, then activate **Record
interruption keys**. Press the individual keys to record, including Tab, Enter,
Space or Escape. Press and release a modifier separately to record it; left and
right modifiers can be selected independently. **Control+Enter** finishes and
**Control+Escape** cancels. Neither finishing nor cancelling adds its Control
key to the list. There is no timer. Recording replaces the previous list when
finished and requires at least one key. Duplicate keys are ignored. Focus
returns to the recording button, and the read-only **Defined interruption keys**
field displays the result. Tab and Shift+Tab work normally outside recording.

Screen lock, shutdown, speech configuration changes and explicit stop requests
retain their lifecycle behavior. Existing Tentacle requests marked
uninterruptible retain their bounded protection. The speech queue remains
bounded against excessive output.
See [speech queue verification](docs/testing/speech-queue.md) for automated
checks and the listening procedure.

## Automatic focus mode during structural navigation

In Preferences → General, enable **Automatic focus mode during structural
navigation** to enter focus mode when a structural command reaches a form
field or another widget that needs keyboard interaction. For example, press
E to move to a text entry, then type directly. Ordinary headings and links
keep browse mode. Like Orca, this option is off by default.

The option is available in global and application preferences. Apply saves it;
application choices override the global value. Sticky browse mode still keeps
browse mode, and sticky focus mode still keeps focus mode. Use Cthulhu+A to
switch back to browse mode when finished interacting.

## Repeat speech, single letters and live regions

**Cthulhu+R** repeats the last thing spoken. Press it twice quickly to copy
that text to the clipboard. Passwords and key echo are never repeated.

**Cthulhu+Shift+Z** turns single letter navigation off or on for the session.
While it is off, letters, numbers and punctuation go to the web page, so sites
with their own letter shortcuts work. Browse mode stays on: arrows, Enter and
every Cthulhu command still work. Cthulhu+Z is different: it passes all command
keys to the application.

**Cthulhu+Shift+L** turns live region announcements on or off. Live regions are
parts of a web page that update by themselves, such as chat messages. Save
speech settings to keep the change, or use Announce live regions in preferences.
In browse mode, **backslash** changes how the live region at the cursor
interrupts: off, polite (waits for current speech) or assertive (interrupts).
That choice lasts until the page closes or reloads.

## Read selected text, the window, the status bar and link addresses

These commands work in both keyboard layouts and can be changed in Preferences.
Pressing Cthulhu+R twice afterwards copies what was read.

- **Cthulhu+Shift+S** reads the selected text. Selected password text is never
  read. In LibreOffice Calc it reads the selected cells, then says which cells
  they are. More than 64 cells, and whole rows, columns or sheets, are only
  described.
- **Cthulhu+W** reads the window title and all the text shown in the window,
  from top to bottom. The review position does not move.
- **Cthulhu+End** or **Cthulhu+B** reads the status bar of the window. Status
  messages inside a web page are not a status bar.
- **Cthulhu+Shift+K** reads the address of the link at the cursor.

## Tables

These keys work in browse mode, and in any table that has focus: web tables in
focus mode, tables in LibreOffice Writer, and lists with columns in ordinary
programs.

- **Alt+Shift+arrows** move one cell. **Alt+Shift+Home** and **Alt+Shift+End**
  move to the first and last cell of the table.
- **Cthulhu+Alt+Shift+Left** and **Right** move to the first and last cell of the
  row. **Cthulhu+Alt+Shift+Up** and **Down** move to the top and bottom of the
  column.
- **Cthulhu+Alt+R** reads the row, and **Cthulhu+Alt+C** reads the column.

In a document you can edit, the cursor moves with you, so you can type in the
cell you reach. In other programs only the reading position moves: the selected
row stays selected, and clicking uses the cell you reached.

In LibreOffice Calc, use the plain arrow keys to move between cells. Cthulhu
leaves Calc's Alt+Shift keys alone. Reading a row or column in Calc reads the
filled cells around the cursor, up to the first blank on each side.

Outside tables, Alt+Shift+arrows belong to the program. If your window manager
already uses one of these keys, it keeps that key and the others still work. You
can choose different keys in Preferences.

## Element list and containers

**Cthulhu+E** on a web page opens the element list. It shows links first. Use
arrows to choose an item and Enter to move there. Tab goes to **Filter**: type
any part of a name to shorten the list, then press Enter to move to the chosen
match. Tab again goes to **Element type**, which changes between links, headings,
form fields, buttons, landmarks and the other element types. The type is
remembered until Cthulhu closes. Escape closes the list without moving.

In browse mode, **comma** moves past the end of the list, table, form, landmark
or other container at the cursor. **Shift+comma** moves to its start. Containers
inside other containers are left one at a time.

## Pass command keys to an application

**Cthulhu+Z** toggles command bypass in either keyboard layout, on Xorg
and on Wayland sessions providing the shared accessibility keyboard
interface. Cthulhu announces and displays **Cthulhu command keys off.**
While bypass is active, application shortcuts receive keys normally used
for Cthulhu commands, including the configured Cthulhu modifier keys.
Automatic speech, key echo, and Braille continue under their existing
settings. Cthulhu+Z remains available to restore commands and announces
**Cthulhu command keys on.**

Switching applications or locking the screen also restores commands. Moving
between windows in the same application keeps bypass active. Bypass is temporary
and does not change your saved preferences or browse/focus mode. Existing XTerm
handoff still takes precedence. On Wayland, reader-modifier chords other than
Cthulhu+Z are swallowed rather than replayed to the application because the
shared interface cannot synthesize keys; unmodified and browse keys pass
through normally.

See [command bypass verification](docs/testing/command-bypass.md).

## Emoji menu

On Xorg, press **Cthulhu+Control+E** in either keyboard layout to open the
Emoji Menu. Choose a category with arrows, then Tab to the searchable grid.
Type a name prefix, navigate with arrows, and press Enter to select.

**Copy selected emoji to clipboard** is unchecked by default. Unchecked types
the emoji at the current input focus, including terminals and browser fields,
without using the clipboard. Browse mode blocks typing. Checked copies the
emoji without typing it. The choice is remembered for the current reader
session. Escape cancels.

## Spelling and grammar errors

Cthulhu reports spelling and grammar markers supplied by the application.
Enable **Report spelling and grammar errors** in Reading preferences. The default
sound theme includes Fenrir's misspelling cue. With state sounds enabled,
**Sound only** plays that cue without saying "misspelled"; missing or disabled
cues retain speech. Grammar errors are spoken as "grammar error".
See [spelling and grammar verification](docs/testing/text-errors.md).

In the spelling dialogs of Pluma, gedit, LibreOffice and Thunderbird, Cthulhu
says "Misspelled word" and the word, spells it, then says the first suggestion,
each time the dialog stops at a word. It also says when the check has finished.
Under Speech → Reading settings, **Spell the word in spelling dialogs** is on by
default. **Read the sentence in spelling dialogs** is off by default and adds the
sentence containing the word; Thunderbird does not make the sentence available.
See [spelling dialogs](docs/testing/spelling-dialogs.md).

## Key echo

The Key Echo preferences page offers three radio choices: Disable key echo,
Enable key echo, and Key echo in edit fields. The last choice limits typing
and key-name echo to writable edit controls. It uses the existing key categories
and custom echo voice settings, and Apply takes effect immediately. Existing
configurations keep their previous enabled or disabled behavior. The new setting
is `edit-fields-only` in the profile's `key-echo` table.

Enable **Use custom echo voice** to choose the echo synthesizer, voice, rate,
pitch and volume. The synthesizer starts with the main speech synthesizer unless
a separate echo synthesizer was previously configured. No additional synthesizer
checkbox is needed. Under **Use the custom voice for:**, choose **Key names**
(such as Enter, Shift and arrows), **Typed characters**, **Words** or **Sentences**.
These choices select the voice; the corresponding echo settings still control
what is spoken. Turn off custom echo voice to use the main speech settings.

Debug speech delivery records include `custom_echo: true` for the custom echo
path and `false` for ordinary speech. See [key echo verification](docs/testing/key-echo.md)
for automated mode/voice tests, the native Enter regression and listening steps.

Key names finish before the resulting navigation or focus announcement starts.
For example, Right speaks "right" in the selected key echo voice, followed by
the character at the caret in the normal reading voice. A configured interruption
key still interrupts the previous key's speech and discards its pending feedback.

Changing the custom echo synthesizer, person, rate, pitch or volume speaks the
selected value using the echo voice and its draft settings, before Apply.
Tab and Shift+Tab announce the field label in the main voice, followed by its
current value in the echo voice. Other controls use the main voice.
Apply saves the changes; Cancel restores the previous settings.

For the combined reader, GTK and recorded-speech regression check, build a test
binary and run `CTHULHU_BINARY=/path/to/test-binary CTHULHU_PREFS_ECHO_RUNTIME_ONLY=1 /usr/bin/python3 tests/native_preferences.py`.
This uses private Xvfb, D-Bus and SSIP services. Live listening still needs a
separate check: Tab and Shift+Tab across all five fields, change synthesizer
and person with arrows and their popups, and confirm labels use the main voice
while values finish in the selected echo voice.

Native controls must expose editable accessibility metadata. This includes
standard entries, text editors and editable browser controls. Read-only fields,
password contents, buttons, menus and terminals do not enable this mode. Controls
that omit editable metadata stay quiet. Pasted text, terminal output containing
multiple characters, live regions, navigation and deletion feedback retain their
existing presentation rules; those announcements are distinct from key echo.

Wine Access supplies edit-control focus and typing feedback, including standard
Edit controls and its supported Scintilla editors. Key-name echo also requires
matching current X11 foreground metadata; without that evidence it stays quiet.
Wine insertion feedback uses the custom key voice when character echo is off,
and the custom character voice when character echo is on.

## Capital letters

Speech preferences group three independent checkboxes under Capital letters:
Raise pitch for capital letters (on by default), Beep for capital letters,
and Say “cap” before capital letters (both off by default). Any combination,
including all off, is supported. These settings apply to character navigation,
spelling, and typing feedback, including a custom key echo voice. Word and line
reading keep their normal presentation.

The beep matches NVDA's generated 2000 Hz, 50 ms capital-letter tone. It uses
the Sounds volume and audio backend, independently of role sounds and themes.
The pitch checkbox enables the existing Uppercase voice pitch. That voice
uses automatic adjustment until an explicit pitch is set with its slider. Apply
changes the running reader, and saved choices survive restart and can be set
per application. Older capitalization styles are imported into the corresponding
beep or “cap” checkbox.

## Reading settings descriptions

Under Speech, the Reading settings table has three columns: Enabled, Setting
and Description. Each description explains what the checkbox changes, with
examples where useful. Use Left and Right to read individual cells and Space
to toggle the selected setting from any column. With full-row reading enabled,
moving between rows reads the state, title and description together. Further
input interrupts speech as usual.

See [reading settings verification](docs/testing/reading-settings.md) for
automated checks and live listening steps.

## Flat review spelling and phonetic hints

Press Numpad 2 twice to hear the current character phonetically. Press Numpad 5
once to read the current word, twice to spell it, or three times to spell it
phonetically. Numpad 8 provides the same three choices for the current line.
Successive presses must be within 500 milliseconds. Single presses speak
immediately. Laptop equivalents are Cthulhu+Comma, Cthulhu+K and Cthulhu+I.

Under Speech → Reading settings, **Phonetic character hints** is off by default.
Enable it to hear a phonetic letter about 300 milliseconds after a character
spoken by plain Left or Right, for example “a … alpha”. Further input cancels
the pending hint. Selection, word navigation, Home/End and typing echo do not
add hints. Spaces, punctuation and letters without a phonetic name keep their
normal announcements. This applies to native text controls, browser character
navigation and supported Wine editor character navigation.
The delayed hint uses the normal voice without repeating capital beeps, pitch
changes or “cap”. Explicit phonetic review commands retain capital indicators.

See [phonetic review verification](docs/testing/phonetic-review.md) for checks
and live listening steps.

## Read the current line

Press **Cthulhu+Shift+Up** in either keyboard layout to read the line at the
application caret in native AT-SPI controls, or at the browse cursor on a webpage
in browse mode.
Press twice within 500 milliseconds to spell the line, or three times for
phonetics. The command leaves the caret and flat-review position in place.
Empty lines say “blank”; password contents are never read. Controls without
a text interface read their accessible name. Cthulhu+Up still increases the
selected speech setting.

This follows NVDA's desktop NVDA+Up current-line command, rather than replaying
the last spoken message. Numpad 8 (laptop: Cthulhu+I) continues to read the
independent flat-review line.
See [current-line verification](docs/testing/current-line.md) for checks.

## Click with the mouse from the keyboard

These commands work on the current item: the flat review or object review
position if you are reviewing, otherwise the browse cursor or focus.

- Left click: **Numpad Slash**, or **Cthulhu+7** in the laptop layout. Press it
  twice quickly for a double click.
- Right click: **Numpad Star**, or **Cthulhu+8** in the laptop layout.
- Move the mouse pointer to the item without clicking: **Cthulhu+Numpad Slash**,
  or **Cthulhu+9** in the laptop layout.

Cthulhu announces the click, names the item when available, and leaves the
pointer there. The click happens
when you release the keys, because many menus cannot open while a shortcut is
held. With Num Lock on, Numpad Slash and Numpad Star type normally.

When mouse review is on and you moved the mouse after your last key press, the
click commands click where the mouse is instead.

If an item has no usable screen position, left click uses the item's own default
action and says "Activated without the mouse". Mouse clicks need Xorg. On Wayland
left click always uses the default action, and the other two are unavailable.
On Xorg, Wine controls exposed by Wine Access can be clicked in ordinary
windows and Wine virtual desktops. For Wine flat review through the helper's
separate review protocol, text clicks use the bounds of the reviewed line.
See [mouse command verification](docs/testing/mouse-commands.md) for checks.

## Read text in a window by OCR

Press **Cthulhu+O**, or **Cthulhu+Shift+O** in the laptop layout, to recognize
the text shown in the current window. This helps with games, pictures and programs
without accessibility support. It needs `tesseract` and data for your language.

The result opens as text you can review:

- Arrows, Control+arrows, Home, End, Page Up and Page Down move through it. Add
  Shift to select. Control+A selects everything and Control+C copies the selection.
- **Enter** or **Space** clicks the word at the cursor.
- **Cthulhu+F5** scans again.
- **Escape** closes the result. Tab closes it and goes to the program.

Commands for one object, the whole desktop and an image on the clipboard have no
keys by default; assign them in Preferences. The OCR page in Preferences sets the
language, layout, image adjustments, automatic refresh, copying and reading.
See [OCR verification](docs/testing/ocr.md).

## Read the current window title

Press **Cthulhu+Numpad Enter** in the desktop keyboard layout, or
**Cthulhu+Slash** in the laptop layout, to read the current window title.
In a browser this normally includes the active page title. The command also
flashes the title on Braille when flash messages are enabled. It works with
automatic title announcements disabled and can repeat the same title without
moving focus or the browser reading position.

These bindings match Orca's title command. Plain **Numpad Enter** on desktop
and **Cthulhu+Enter** on laptop retain their Where Am I behavior. Repeated title
commands read the title again; a double press does not read the status bar.
See [window title checks](tests/window_titles.md) for verification.

## Browser button updates

Web buttons announce their current label when focused. Automatic label changes
wait for 350 milliseconds without another change before speaking, so a rapidly
updating counter does not continually interrupt reading. Braille receives each
update immediately. Moving focus, navigating, changing tabs or windows, and
locking the session discard pending announcements. Live regions retain their
existing announcement behavior.

Debug logging with `--debug-file PATH` replaces any existing log at that path.
Add `--append` to preserve earlier sessions, for example
`cthulhu --debug-file /tmp/cthulhu.log --append`.
`--append` requires `--debug-file` or `--debug-db`. A log can still grow during a long session.

Packaged builds exclude `--debug-db`; build with `-tags duckdb` and the
DuckDB headers to enable it. Builds compiled that way also accept
`--debug-db PATH`, which writes the same redacted debug records to a DuckDB
database instead of, or in addition to, the NDJSON file. This is an optional
developer feature; normal builds, tests and the lint gate do not need DuckDB.
`libduckdb` is loaded only when the flag is used, so it is an optional runtime
dependency; the reader runs normally without it, and `--debug-db` reports that
the `duckdb` package must be installed:
`cthulhu --debug-db /tmp/cthulhu.duckdb`. Passing both flags writes both
sinks. Without `--append` an existing database at the path is replaced; with
`--append` each run adds a row to the `sessions` table (`session_id`,
`started_at`, `pid`) and its records to the `logs` table. `logs` has typed
columns `seq` (per-session record order), `session_id`, `ts` (timestamptz),
`level`, `message`, `source`, and `function`, plus typed columns for the
record attributes real logs show are frequent and type-stable (such as
`role`, `application`, `focused`, `snapshot_duration`, and `error`; run
`DESCRIBE logs` for the full list). Every field, promoted or not, is also
preserved in the `attrs` JSON column, so nested and rare attributes remain
available. Databases written by the first schema version gain the promoted
columns automatically on the next `--append` open. This makes agent and
script queries cheap SQL instead of a full scan of a large JSON file, for
example:

```sh
duckdb -readonly /tmp/cthulhu.duckdb
```

```sql
SELECT seq, ts, message, error
FROM logs
WHERE level IN ('WARN', 'ERROR')
  AND session_id = (SELECT session_id FROM sessions ORDER BY started_at DESC LIMIT 1)
ORDER BY seq;

SELECT role, count(*), round(avg(snapshot_duration) / 1e6, 2) AS avg_snapshot_ms
FROM logs WHERE snapshot_duration IS NOT NULL GROUP BY role ORDER BY 2 DESC;

SELECT message, count(*) FROM logs GROUP BY message ORDER BY 2 DESC LIMIT 20;
```

The database file and its write-ahead log are restricted to the owner
(`0600`), like the debug file, and need the same review before sharing:
records can contain spoken page text. Routine records are buffered briefly
(flushed at least once a second while records flow, and immediately for
warnings and errors), so a hard crash can lose the last few hundred routine
records from the database; the NDJSON file writes every record immediately.
While the reader is running it holds DuckDB's write lock, so inspect a copy
of the database and its `.wal` file, or query after the reader stops.
In builds without the `duckdb` tag,
`--debug-db` fails at startup with an explanation instead of silently
writing nothing.

For browser bug reports, start Cthulhu with `--debug-file /tmp/cthulhu-browser.log`
and reproduce the affected navigation. The startup record includes the release
version, embedded Git revision and modified-build status, Go and AT-SPI versions,
and session information. Builds without Go VCS stamps report `unknown`; a
modified build identifies its base commit, not the exact uncommitted changes.
Display availability does not establish whether the browser uses native Wayland
or XWayland. Include the browser version and its actual display backend separately.

Navigation records include focus and document identities, the cursor before and
after focus synchronization and movement, recovery decisions, capture attempts,
errors and structural-navigation wrapping. For example, `preserved` retains the
saved position, `replaced-text-child` recovers a replacement under its surviving
parent, and `saved-object-missing` falls back to native focus. These records help
distinguish a cursor reset from an intentional wrap without extra native queries.
Review debug logs before sharing: they also contain spoken page text.

When the browser confirms that a navigation target no longer exists, Cthulhu
retires the cached object and refreshes its parent's child list. It retries
caret placement only if the same target survives the refresh. Otherwise the
move reports a location failure; repeat the navigation command to find a live
target from the retained browser focus. An ordinary native caret refusal still
allows a successful virtual reading move.

## Wine Access

Install the separate `wine-access` helper for Wine application accessibility.
See [Steam/Proton and controller-only verification](docs/testing/wine-proton.md)
for loader support, container staging, hook exclusions, and live regression checks.
Cthulhu checks `CTHULHU_WINE_ACCESS_HELPER`, then
`~/.local/libexec/wine-access/wine-access.exe`,
`/usr/local/libexec/wine-access/wine-access.exe`,
`/usr/libexec/wine-access/wine-access.exe`, and `wine-access.exe` on `PATH`.
The existing `cthulhu-wine-access.exe` lookup remains supported: the old user
location follows the new user location, the old `/usr` location follows the new
system locations, and the old name on `PATH` follows the new name.
Restart Cthulhu after changing the selected helper. Keep the launcher, its
`.exe.so` sidecar, and the native hooks together in the installed directory.

With an updated Wine Access helper, the log records the running helper's
embedded release version, Git revision and modified-build flag, followed by
initialization status for its workers, hooks, controller and control poll.
The process-start message alone does not establish successful initialization.
Debug logs also identify the selected executable, Wine loader and prefix;
check those paths for an older local copy when machines behave differently.
Helpers built before identity reporting do not provide these identity/status
records. The installed helper's `--version` option can be used for a manual
check; it does not require a running reader.

`cthulhu -v`, `cthulhu --version`, and **Cthulhu+Shift+V** append
`wine-access YYYY.MM.DD` when the selected installed helper contains release
metadata. This reads its `.exe.so` sidecar directly without starting Wine.
Rebuild Wine Access to supply the metadata; older helpers are omitted.
The reported release describes the installed files, which can differ from a
helper still running after an upgrade.

Helper-prefixed stderr diagnostics are captured with a 4096-byte line limit,
a 64-record queue and up to 32 distinct records per ten-second window. Repeated,
oversized and excess records are counted in a suppression notice. Unrelated
Wine/application stderr is ignored. Capture does not log accessible control
contents or change speech delivery; output already present in debug speech
logs can still contain private text. Review debug logs before sharing them.

The helper installs in `/usr/libexec/wine-access`, or in
`~/.local/libexec/wine-access` when installed by an ordinary user. See the
[Wine Access README](https://git.stormux.org/storm/wine-access) for the complete
list of files. A copy in the home directory is used instead of the system one.

Python Cthulhu installed an older helper as
`~/.local/libexec/cthulhu/wine/cthulhu-wine-access.exe`. Cthulhu still uses that
copy when it exists and `~/.local/libexec/wine-access` does not, even if a newer
helper is installed in `/usr`. It can run and connect without supplying menu and
editor feedback. If Wine reading is incomplete, check for that old directory,
remove it, and reload Cthulhu from the same desktop session. If a Wine application
already loaded a previous hook DLL, save its work and restart it to load the
replacement.
See [local installation and reload](CONTRIBUTING.md#local-installation-and-reload)
for the Go reader commands.

Wine typing feedback in standard Edit controls follows the current key echo
settings, including the master switch, character echo, and alphabetic, numeric,
punctuation, space and diacritical categories. Tabs and line breaks follow
key echo's action-key setting. Applying preferences takes effect without
restarting the helper. Navigation, selection and deletion feedback remain
available when typing echo is disabled. Word and sentence typing echo are not
currently supplied by the Wine helper.

Fallback Wine control events retain their roles, states and item positions
through presentation. They use the native role/state and position sounds,
reading preferences and translated wording, including sound-only mode with
spoken fallback if audio is unavailable. Braille messages retain the spoken
role/state wording when sounds replace it in speech. This is announcement
presentation, not a new AT-SPI object or routable Braille control. Published
Wine windows and browser documents continue through their existing AT-SPI
paths. Application speech from NVDA, Tolk and SAPI remains application text.

For menu position sounds, update Wine Access as well as Cthulhu and reopen
Wine applications so they load the matching hooks. In Notepad++, open File,
arrow through items and submenus, and check checked/disabled items and return
to the editor with Escape. Compare speech-only, sound-and-speech and sound-only
preferences; Braille should retain role/state labels. Test button and combo-box
focus in a Wine dialog, then recheck editing and background silence. These
physical keyboard, listening and Braille checks remain separate from automated
event and sound-request tests.

For a live check, type repeated letters, numbers, punctuation and spaces in
Wine Notepad, change the corresponding echo settings and apply them, then
continue typing. Disable key echo and verify that typing stays quiet while
arrows, selection and Backspace still report editing feedback. Re-enable it
and check capital/lowercase voices and password exclusion. Automated tests
cover queued speech and Braille; audible speech and a physical Braille display
still require live verification.

## Installing a Tentacle from a file

Preferences, Tentacles, Install from file installs a Tentacle package from a
`.tar.gz` or `.tgz` file on this computer, without a repository. Use it to test
a release before publishing it, or to install a Tentacle someone sent you. The
file must be a release archive like those `tools/package.py` in
cthulhu-tentacles builds: `tentacle.toml` and the program, with no links.

Cthulhu checks the package the same way it checks a download, then shows the
same permission review as a repository install. The review also says the
package comes from a file, and ends with its SHA-256. Cthulhu installs only
the bytes you reviewed: if the file changes before installation finishes,
nothing is installed. Installing from a file enables the Tentacle.

The table shows "Installed from file" as the source. Such a Tentacle is never
updated automatically. Install a newer package file to replace it; this keeps
it enabled or disabled as it was, and shows old and new permissions first. A
Tentacle can be installed from a file or from a repository, not both: remove
one copy before installing the other.

## Tentacle process supervision

Installed Tentacles run as the current user and require no administrator setup or
particular init system. Each session has a private Linux subreaper helper. The
helper watches a reader-owned lifetime pipe and terminates and reaps its child
and detached descendants when the session ends, including abrupt reader exit.
Exited orphaned descendants are also reaped while the Tentacle remains active.
Installation and enabling report success only after registration, keyboard
shortcut setup and activation succeed. A failed start leaves the installed
package disabled, with an error in Preferences; enabling it again retries.
Enabling an already enabled Tentacle restarts it if its session has failed.
Cancelling startup during shortcut setup restores the other Tentacles' shortcuts.

Only install Tentacles from publishers you trust. They inherit your account's
file and network access. Protocol sizes, request deadlines and host admission
limits always apply. CPU, memory and task limits require an explicitly configured,
writable cgroup v2 parent with the `cpu`, `memory` and `pids` controllers enabled.
Set `CTHULHU_TENTACLE_CGROUP_PARENT` or pass
`--tentacle-cgroup-parent /absolute/delegated/parent` to opt in. Provisioning that
parent is an administrator or session-launcher responsibility, independent of
any init system. An invalid explicit parent fails startup rather than silently
ignoring the requested limits. Without that configuration, supervision works
without kernel resource quotas; it does not provide a security sandbox.

## Browser navigation

Browser element lists use **Alt+Shift** plus the structural navigation
key: **K** for links, **A** for clickables, **H** for headings, and **1–6** for
headings at a specific level. Use arrows or type a name to select an item,
Enter to move to it, and Escape to cancel. See [browser element lists](docs/testing/browser-lists.md)
for every list shortcut and verification steps.

Heading and browse-caret commands retain the virtual reading position while
the browser reports delayed native caret events. Each reader command takes
ownership before its result arrives. Native keyboard input, text selection,
pointer presses, document loads and leaving the document release that ownership.
An unsuccessful native caret placement does not undo a successful virtual move.
When key press timestamps are available, Cthulhu uses them to order browse
commands against native focus changes. A later Tab that moves native focus
can retire an earlier command, even if focus has returned to the same control
or another browse command has already been issued. Focus that moves
into a dialog the page opens during navigation is presented, not treated as an
echo of the reader's own caret placement.

In an embedded chat, Up and Down can continue from the current message when
the browser reports focus on the chat document itself. Tab and Shift+Tab
still follow native focus into and out of the chat controls.

If navigation destroys the old document's root before the browser reports
focus on its replacement, a waiting browse command allows up to 500 ms for
that focus. If it arrives, the command is dropped silently and the
new page announces itself; an old key never acts on the new page. If nothing
replaces the old document, "Could not find current location." is spoken once
and the browse keys return to the browser until a new document is focused or
its caret moves.

After a page loads, Cthulhu prepares it in the background so the first key is
fast. That preparation stops after three seconds unless a key is waiting for
it, and it never marks a slow but working page as not responding.

Returning to a browser tab or window resumes its browse position. Browser
history can resume it when the rebuilt accessibility tree still identifies the
saved content. Positions are kept in memory, separately for each tab.

The native regression checks tab and window switches, Back, and character
offsets in both browser engines. It uses a private browser profile and X11
session with `xmessage` as the other window.

```sh
GOWORK=off CTHULHU_BROWSER=/usr/bin/chromium CTHULHU_NATIVE_BROWSER_TESTS=resume python3 tests/native_browser.py
GOWORK=off CTHULHU_FIREFOX_RESUME=1 python3 tests/native_firefox.py
```

For live verification, move partway into a line with Right, switch tabs or
windows, return, and check that Right reads the next character. Repeat after
navigating to another page in the same tab and using Back. Open the same URL in
two tabs at different headings, then switch between them. Verify that Tab still
enters native controls and that the spoken line and Braille agree after the
return.

When a page replaces a plain text child in a paragraph, heading, section or
ordinary link, navigation can retain its offset through the same surviving
parent and document generation. With multiple children, the replacement must
remain between the same generation-checked adjacent siblings (or the same
start/end boundary). Text placed directly in the page, outside any block, is
recovered the same way, but only between surviving siblings: its index among
the page's top-level children is never used.
This prevents repeatedly restarting a paragraph when an inline text object is
recreated. No text-label matching is used to guess a replacement.
This includes CSS-generated link prefixes such as `::before`, which browsers
can recreate when placing the native caret. Explicitly named links retain their
separate label-navigation behavior. Recovery never transfers an activation to
a replacement link.
Read All uses navigation recovery too, and stops if the document generation
changes. Text that disappears during a native read requires a refresh rather
than silently losing that part of the line.
When a larger subtree disappears, such as a post removed from a feed, reading
continues from the gap it left between its last verified neighbors: Down and
the next heading start at the following item, Up and the previous heading at
the preceding one. Content inserted into the gap is read in order. A post that
is rebuilt with the same structure and text stays the same reading position,
even when another post is inserted above it, as long as it is the only item
between the same neighbors. If the neighbors have been reordered, or none of
them survives, navigation restarts within the nearest surviving
noninteractive container. Ambiguous children, editable controls and replaced
parents do not inherit the old offset, and none of this ever selects an
activation target until the user navigates to it. At the end of the document,
Down stops and Up reads the last surviving line. Removing a native focus anchor does not reset a still-valid
virtual reading position elsewhere in that document.

Caret navigation refreshes unknown child lists before crossing a container,
for example a feed whose posts were all replaced. It also checks the live
order around visited branches in ARIA feeds, since browsers can reorder
posts without sending a structural event. On rapidly changing pages,
movement reads live text and can use the surviving captured child order after
a bounded refresh.

Verify repeated native replacements, forward/reverse lines and subsequent
Read All with
`CTHULHU_NATIVE_BROWSER_TESTS=replacement,generatedlinks python3 tests/native_browser.py`.
The discussion page proof
(`CTHULHU_NATIVE_BROWSER_TESTS=discussion python3 tests/native_browser.py`)
rebuilds, inserts, removes, reorders and replaces posts and Reply buttons
while reading, checks the options dialog, and loads more posts. Run it in
Firefox with `CTHULHU_FIREFOX_DISCUSSION=1 python3 tests/native_firefox.py`.
Its page keys are listed at the top of `tests/browser-discussion.html`.

Explicitly named links retain their complete accessible label when reading by
line. Left/Right, Ctrl+Left/Right, and Home/End review that label by character,
word, or boundary, including links with no native text or only a numeric badge.
The label's review position remains separate from the browser's text caret.

A clickable element with its own label that contains links or fields, such as
a social media post, is one stop for that label, and its contents are then
read as ordinary lines. A mention such as "@name" at the start of a sentence is
read with the rest of its line, not as separate "@", name and sentence lines.
The fragments proof checks this in Chromium
(`CTHULHU_NATIVE_BROWSER_TESTS=fragments python3 tests/native_browser.py`).

Browse arrows, word navigation and Read All skip non-focusable, non-editable
tooltips and their contents. This avoids repeatedly entering a tooltip that
disappears when native caret placement moves focus away from its owner.
Focusable or editable tooltip contents remain navigable. Verify the native
focus-triggered case with
`CTHULHU_NATIVE_BROWSER_TESTS=tooltips python3 tests/native_browser.py`.

Enter activates the current link or clickable, including explicitly named custom
controls and clickable ancestors of ordinary text. Activation itself is silent
whether it succeeds or fails; the page's own focus changes and live regions still
speak. Ordinary text does not cause an unnecessary document recapture. A removed
target or replaced document cannot silently substitute a different action.

Successful virtual navigation presents the requested content even if the browser
refuses native caret placement; synchronization failures remain in diagnostic logs.
Stale native placement gets one refresh and retry at the same target and offset.
Braille routing also recognizes the temporary caret produced by clearing a
selection, so it cannot reset the routed reading position.

Browser Braille expands embedded links and preserves that text when native
caret events repair line offsets. If a descendant read fails or reaches its
expansion limit, a clean accessible name can recover a range covering the whole
object. Wrapped line fragments retain their own content. Names are also stripped
of embedded-object placeholders before calculating Braille label offsets.
After rebuilding, check H/Shift+H in Firefox and Chromium on linked headings,
headings containing linked images, and wrapped headings. Compare speech with
Braille, then check arrow reading, selection, panning and ordinary text routing.
Expanded text has no native cell routes because its offsets differ from the
browser's raw text.

Reading a final ellipsis avoids the provider's native line-boundary request:
Chromium can calculate a boundary past truncated text and abort the browser.
At that character, Cthulhu reads a bounded logical line using explicit line
breaks; visual wrapping may be combined. Ordinary line, character and word
navigation retain their existing boundaries. The regression checks are
`go test ./internal/atspi -run TestTextBoundaryAvoidsProviderEllipsisAbort`
and `CTHULHU_NATIVE_BROWSER_TESTS=lines python3 tests/native_browser.py`.

Browse-mode arrows and Read All include text inside embedded editors. Reading
continues through the editor's paragraphs before reaching the following page
content.

Native menu rows can contain several controls. Up and Down announce those
controls individually, including Brave's Sidebar choices and Zoom controls.
Check this workflow with `CTHULHU_NATIVE_BROWSER_TESTS=menu python3 tests/native_browser.py`.

See [browser release review](docs/testing/browser-release-review.md) for findings,
automated checks and remaining live acceptance.

The generic changing-document regression starts a private reader, browser
profile, X display, accessibility bus and speech protocol recorder:

```sh
go build -o /tmp/cthulhu-browser-review ./cmd/cthulhu
CTHULHU_BINARY=/tmp/cthulhu-browser-review python3 tests/native_browser_navigation.py
CTHULHU_NATIVE_BROWSER_TESTS=pointer,positions,dynamic,linkedheadings,document,editing,selection,tabs,modes python3 tests/native_browser.py
```

These checks leave the desktop reader unchanged. They verify synthetic X11
input and recorded speech requests; real-page listening, physical keyboard
and Braille checks remain necessary. On an updating page, traverse headings in
both directions, pause and continue, read changing lines with arrows and word
commands, then verify Tab, selection, editable fields and browser chrome.

## Localization

Cthulhu selects its interface language from `LANGUAGE`, `LC_ALL`, `LC_MESSAGES`
or `LANG`. Translations are bundled from
[internal/i18n/locale](internal/i18n/locale); missing translations fall back to
English. No translations are included yet. The template holds the shared menus
and part of Cthulhu's own messages; the rest are being added in stages. To add a
language or update a catalog, see the [translation
guide](https://git.stormux.org/storm/screenreader-common/src/branch/master/TRANSLATIONS.md),
shared with Fenrir.

## Primary voice profiles

Preferences has a **Voice Profiles** tab. Start with **Add Voice Profile**;
its dialog focuses **Voice Profile Name**, then offers the synthesizer and its
settings. A blank name is filled from the module and voice, or the hardware
synthesizer. Names must be unique. Profiles include rate, pitch and volume on
the -100..100 scale and, for serial hardware, the device and baud rate.

Edit and Remove change the preferences draft. **Use Voice Profile** loads the
selected primary voice into the Speech controls; Apply/OK commits it. Cancelling
the child editor discards that edit, and cancelling Preferences discards profile
changes since the last Apply. Voice Profiles is global and is absent from
application preferences. Explicit key echo and system-message voice settings
retain their existing behavior, including inheritance from the primary voice.

Software voice and numeric changes in the profile editor are previewed through
the ordinary speech-settings path. Saving or cancelling the child restores the
parent preferences voice; **Use Voice Profile** previews the selected profile.
Apply/OK makes added or edited profiles available immediately in quick settings.

The Speech quick-settings category offers **Voice profile**, with Default
available even when no named profiles are saved. Cycling switches immediately
for the session; the ordinary quick-settings
save command persists it. Adjusting individual speech settings does not rewrite
the preset. Failed speech changes retain the previous configuration. Cthulhu's
existing restriction on combining hardware primary speech with a separate echo
synthesizer still applies.

Hardware speech supports LiteTalk, DoubleTalk LT, TripleTalk and DECtalk over a
serial port, and DECtalk USB. Serial synthesizers need a device path and baud
rate; Cthulhu locks the device while it uses it, so another reader cannot
drive the same synthesizer at the same time. DECtalk USB finds a single
connected device itself and needs libusb 1.0 at runtime, which is loaded only
when DECtalk USB is selected.

`screenreader-common` supplies the shared profile model and editor; `go.mod`
pins the version used for standalone builds. A sibling Go workspace can use
local common-module changes during development. See [profile
verification](docs/testing/voice-profiles.md).
