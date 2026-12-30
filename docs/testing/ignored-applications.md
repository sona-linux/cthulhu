# Ignored application verification

Application preferences have an "Ignore this application" check box at the top
of the General page. While that application has focus, Cthulhu treats it like
XTerm: it releases its keys, so every shortcut goes to the application, and it
does not speak, braille or beep for it. The window title is spoken once on
entry. Later title changes are silent. Announcements, alerts, chat messages and
background progress from an ignored application are dropped even while another
application has focus. Desktop notifications from the notification service are
still read.

There is no command to turn this off from inside the application, because the
application has the keys. Switch to another window, press
Cthulhu+Control+Shift+Space, choose the application, and clear the check box.

The choice is stored as `ignore = true` in the application's profile. The global
profile cannot use it, and Cthulhu never ignores its own windows. An application
is matched by its accessible name, or by its X11 window class when it has no
accessibility support, as with many games and Wine programs. On Wayland only
the accessible name is available.

Focused checks:

```sh
go test ./internal/config -run TestOnlyApplicationProfilesCanBeIgnored -count=1
go test ./internal/app -run 'Test(Ignor|ApplicationPreferencesIgnore|XTerm|NativeXTerm)' -count=1
CTHULHU_BINARY=build/cthulhu python3 tests/native_ignored_application.py
CTHULHU_BINARY=build/cthulhu python3 tests/native_clipboard_preferences.py
```

The native harnesses use private displays. They need i3, xterm, xdotool, Xvfb
and Python GTK bindings. Audible speech, Braille and physical keys require live
verification.

1. Focus an application, open its preferences with Cthulhu+Control+Space, check
   "Ignore this application" and press OK. Return to it. Expect its title, then
   silence, and expect Cthulhu shortcuts to do nothing there.
2. Switch to another window. Expect speech, Braille and shortcuts to resume.
3. Switch between the ignored application and XTerm, then to an ordinary window.
   Expect both to stay silent and the ordinary window to be read.
4. Restart Cthulhu and repeat step 1 without changing the preference.
5. From another window, press Cthulhu+Control+Shift+Space, choose the
   application, clear the check box and press OK. Expect it to be read again.
