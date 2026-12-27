# Mouse commands

Numpad Slash clicks, Numpad Star right clicks and Cthulhu+Numpad Slash moves the
pointer to the current item. The laptop keys are Cthulhu+7, 8 and 9.

Automated checks:

```sh
go test ./internal/input ./internal/review ./internal/app ./internal/platform/wayland -run 'Pointer|Keypad|Interest|Mouse' -count=1
python3 tests/native_test_session.py env CTHULHU_NATIVE_POINTER_CLICK=1 go test ./internal/platform/xorg -run '^TestNativePointerClick$' -count=1 -v
python3 tests/native_pointer.py
```

`native_pointer.py` runs a private reader on a private display with speech off. It
presses the real shortcuts and checks what a GTK window received: single, double
and right clicks, the context menu, the caret staying at the end of text, typing
with Num Lock on, the flat review item, and an immediate move-and-click.
`TestNativeOCRProviderGeometry` also checks aiming at one character at normal and
doubled display scale.

Live acceptance after a normal rebuild and reload:

1. With Num Lock off, Tab to a button and press Numpad Slash. The button should
   activate once and Cthulhu should say what it clicked.
2. In a file manager, press Numpad Slash twice quickly on a file. It should open.
3. Press Numpad Star on a file and in a text field. The context menu should open
   and arrow keys should move in it. In the text field the caret should not move.
4. On a web page, use flat review to reach a link inside a paragraph, then press
   Numpad Slash. That link should open, not its neighbour.
5. Turn Num Lock on. Numpad Slash and Star should type.
6. With mouse review on, move the mouse to a button and press Numpad Slash. That
   button should be clicked. Press Tab, then Numpad Slash: the focused item should
   be clicked instead.
7. Check that OCR review, touch double tap and Enter in browse mode still activate
   items as before.
8. In a Wine virtual desktop, move the desktop window, focus a control, and
   verify that pointer routing and right-click still reach that control.
