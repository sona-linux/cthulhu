# Command bypass

Cthulhu+Z temporarily passes reader command keys to the current application
on Xorg and on the Wayland shared accessibility keyboard interface. It
retains the bypass shortcut and keeps speech and Braille running.
Switching applications, leaving the foreground client, or locking restores
commands. Same-process window changes and browser content changes preserve
bypass. Accessible application identity is the fallback when native process
identity is unavailable. Unknown foreground samples do not restore commands.

The shared focus gate owns bypass state; command dispatch changes it and the
accessibility event loop observes foreground/application departure. The X11
command owner applies requested routing and grabs after held keys release.
Unbound modifier chords use existing replay, with Caps Lock's native action
included while bypass is active. The Wayland owner instead re-registers an
empty grab set (retaining only the reader-modifier watch that carries the
toggle) after held keys release, so unmodified and browse keys reach the
application while watched keys still report monitoring and echo. The shared
interface cannot synthesize keys, so on Wayland reader-modifier chords
other than the retained shortcut are swallowed rather than replayed. OCR
review ends on entry. Secure input and XTerm handoff retain their existing
precedence. Reader shutdown discards state.

The Wayland backend also implements internal UI sessions through the
interface's GrabKeyboard, so the Actions list and browser lists work
there, and the emoji menu can open and navigate. Emoji delivery is
unchanged and has not been verified on Wayland: unchecked insertion still
uses AT-SPI keyboard-event generation and checked copy still uses xclip,
so the README's Xorg scope for emoji insertion remains. ShowActions
captures its session at the chord, Escape reports and dismisses, and
secure-input transitions revoke the session. Local-only approval input
remains unavailable on Wayland because the protocol cannot distinguish
device-backed from synthesized keys.

## Automated checks

Run affected Go packages and build the native listener test executable:

```sh
go test ./internal/input ./internal/app ./internal/platform/xorg ./internal/platform/wayland -count=1
dbus-run-session -- env CTHULHU_NATIVE_DBUS_TEST=1 go test ./internal/platform/wayland -count=1
go test -c -o /tmp/cthulhu-bypass-xorg.test ./internal/platform/xorg
```

The native harness owns a private Xvfb display and D-Bus session. It checks both
layouts with Insert, KP_Insert, and Caps Lock; complete press/release delivery
to an xev client; browse, arrow and keypad pass-through; balanced toggle releases;
Caps Lock's actual lock state; and restoration of browse and global commands.
Go tests check stale-command suppression, continued speech/Braille output,
application departure without accessibility events, unknown foreground samples,
same-application windows, and recovery when bindings are changed during bypass.
The Wayland fake-monitor tests check that bypass empties the grab set while
the retained toggle still dispatches, and that an internal UI session grabs
and releases the keyboard while routing keys only to the session.

These checks do not establish installed-binary behavior, audible speech,
physical keyboard input, or physical Braille output.

## Live acceptance

1. Quit the running reader with Cthulhu+Q. Press Ctrl+Escape to enter i3 personal
   mode, then press Shift+G to rebuild and start the reader. Ctrl+Escape and
   Shift+G are separate key presses.
2. In a graphical terminal other than XTerm, press Cthulhu+Z. Expect
   "Cthulhu command keys off." in speech and a Braille status flash. Type and
   use arrows: application input and configured echo should continue. Press
   Cthulhu+T: it should reach the terminal and must not read the time.
3. Press Cthulhu+Z again. Expect "Cthulhu command keys on." Press Cthulhu+T:
   expect the time, with focus remaining in the terminal.
4. In a browser in browse mode, enable bypass. Use a page with a known letter
   shortcut, then press that key. Expect the page's action rather than structural
   navigation. Arrows should follow the browser's native behavior. Tab should
   still move focus with ordinary speech and Braille presentation.
5. Disable bypass and press H. Expect the next heading. Enable bypass again,
   switch to a different application, then press Cthulhu+T. Expect the time
   without first toggling bypass off. Return to the browser and verify that H
   again navigates by heading when browse mode is active.
6. With bypass enabled, switch between windows of the same application. Expect
   bypass to remain active. If Caps Lock is a configured modifier, press and
   release it alone during bypass: expect normal lock behavior. Turn it off
   again before restoring reader commands.
7. On Wayland, repeat steps 2-5 and the same-application window switch
   from step 6, with these differences: in step 2, Cthulhu+T during bypass
   must not read the time and is swallowed rather than reaching the
   terminal. Also verify Cthulhu+Shift+A opens the Actions list, arrows
   and Enter work inside it, and Escape returns keys to the application.
   The Caps Lock standalone-lock expectation in step 6 remains an Xorg
   check until a compositor establishes it for a watched Caps Lock modifier.

Report the exact speech, Braille text, focused control, and application key
behavior for any mismatch. Inspect ~/devel/cthulhu-go.log after an unexpected
result, preserving the fresh log before another restart.
