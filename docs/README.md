# Cthulhu documentation index

Start with the [README](../README.md) for use and the
[contributing guide](../CONTRIBUTING.md) for development. The documents below
describe how parts of the reader work and how to check them. Many also record
what was tested at the time, so check dates and the current code.

## Applications and desktop

- [LibreOffice](../LIBREOFFICE_SUPPORT.md)
- [Steam keyboard focus](../STEAM_FOCUS.md)
- [Progress reporting](../PROGRESS_BARS.md)
- [Thunderbird](testing/thunderbird-workflows.md)
- [Firefox and Thunderbird reading](testing/mozilla-reading.md)
- [Pidgin and Mumble](testing/messaging.md)
- [Audacious](testing/audacious.md)
- [MATE desktop](testing/mate-desktop.md) and [window switcher](testing/window-switcher.md)
- [i3 announcements](testing/i3-announcements.md)
- [Graphical terminals](testing/graphical-terminals.md), [terminal scrollback](testing/terminal-scrollback.md) and [XTerm handoff](testing/xterm-handoff.md)
- [Flatpak applications](testing/flatpak-foreground.md)
- [Ignored applications](testing/ignored-applications.md)
- [Wine, Steam and Proton](testing/wine-proton.md) and [Wine browsers](testing/wine-browser-foreground.md)

## Web browsing

- [Visual lines and text flow](testing/browser-visual-lines.md)
- [Element lists](testing/browser-lists.md)
- [Find](testing/browser-find.md)
- [Editors](testing/browser-editor.md)
- [Clickable disclosures](testing/browser-clickables.md)
- [File dialogs](testing/file-dialogs.md)
- [Scroll-loaded lists](testing/browser-channel-scroll.md)
- [Constantly updating pages](testing/browser-ticking-pages.md)
- [Browse keys during focus changes](testing/browser-focus-routing.md)
- [Navigation performance](testing/browser-navigation-performance.md)
- [Audit fixes](testing/browser-audit-fixes.md) and [release review](testing/browser-release-review.md)

## Reading, speech and input

- [Speech queue](testing/speech-queue.md), [speech preferences](testing/speech-preferences.md) and [voice profiles](testing/voice-profiles.md)
- [Reading settings](testing/reading-settings.md)
- [Key echo](testing/key-echo.md) and [command bypass](testing/command-bypass.md)
- [Current line](testing/current-line.md) and [phonetic review](testing/phonetic-review.md)
- [Flat review comparison with Orca](testing/flat-review-robustness.md) and [flat review in tables](testing/flat-review-tables.md)
- [Table cells](testing/table-cells.md) and [tables exposed as lists](testing/gui-list-tables.md)
- [Spelling and grammar errors](testing/text-errors.md) and [spelling dialogs](testing/spelling-dialogs.md)
- [Mouse commands](testing/mouse-commands.md) and [OCR](testing/ocr.md)
- [Emoji insertion](testing/emoji-insertion.md)
- [Window titles](../tests/window_titles.md)
- [Touch screen](touch-support.md)

## Events, controls and shared code

- [Background events](testing/background-events.md)
- [Announcement events](testing/announcements.md) and [notifications](testing/notifications.md)
- [AT-SPI lifecycle](testing/atspi-lifecycle.md)
- [Qt control states](testing/qt-control-states.md) and [text control labels](testing/text-control-labels.md)
- [Shared reader core](testing/shared-reader-core.md) and [shared Speech Dispatcher client](testing/shared-speech-dispatcher.md)
- [Benchmarks](testing/benchmarks.md)

## Tentacles

- [Session protocol 1.1](tentacle-sessions.md)
- [Application-scoped commands](tentacle-applications.md) and [automation](tentacle-automation.md)
- [Editors and file controls](tentacle-editor-file.md) and [secret entries](tentacle-secret-entries.md)
- [Updates](testing/tentacle-updates.md), their [design](tentacle-updates-plan.md), and [installing from a file](testing/tentacle-file-install.md)
- [Diagnostics](tentacle-diagnostics.md)

## Remote

- [Authorization](tentacle-remote-authorization.md)
- [Speech](tentacle-remote-speech.md)
- [Keyboard](tentacle-remote-keyboard.md), [controller capture](tentacle-remote-capture.md), [key target](testing/remote-key-target.md) and [input helper](testing/remote-input-helper.md)
- [Braille](tentacle-remote-braille.md)
- [User interface](testing/remote-ui.md)
