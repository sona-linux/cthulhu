# Emoji insertion

An emoji can be several characters joined by invisible ones, so losing or
swapping one shows a different picture although the reader says "Inserted".

On X11, `TypeText` in `internal/platform/xorg/type_text.go` gives every
different character its own unused keycode before sending the first key. The
AT-SPI registry reuses one keycode, and a busy application then reads a
neighboring character. The keycodes are given back three seconds after the last
use. Wayland sessions, and keyboards without enough unused keycodes, still use
the registry.

Typing starts only after the X server has confirmed that the menu's keyboard
grab is gone. Otherwise the first character went to the menu.

## Automated checks

```sh
python3 tests/native_test_session.py env CTHULHU_NATIVE_X11=1 go test ./internal/platform/xorg -run 'TypeText|TypingSymbol' -count=1 -v
CTHULHU_NATIVE_BROWSER_TESTS=emoji python3 tests/native_browser.py
```

The first pauses the receiving window while the text is typed, and types it
several times in a row. It needs xterm, xdotool and xmodmap. Run several browser
checks at once to test it under load.

## Live check

Insert a joined emoji such as Astronaut into a browser text field, an xterm and
a GTK editor. Read it back by character. Then type normally for a few seconds.
