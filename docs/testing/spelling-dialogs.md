# Spelling dialogs

A spelling dialog shows the misspelled word in a label, which never has focus.
Cthulhu reads the dialog when it opens and each time it stops at another word:
"Misspelled word: tset", then the suggestion with the application's own label,
such as "Change to: test", or "No suggestions." When the check finishes it speaks
the application's result. Braille shows the same text, without separate letters,
as a flash message.

Two choices under Speech → Reading settings add to this:

- **Spell the word in spelling dialogs** (`spell-misspelled-word`, on by default)
  spells the word after saying it.
- **Read the sentence in spelling dialogs** (`speak-misspelled-sentence`, off by
  default) reads the sentence containing the word, after the suggestion.
  Thunderbird removes the message body from the accessibility tree while its
  dialog is open, so there is no sentence to read there.

The word, letters, suggestion and sentence are one announcement, and a key press
stops all of it. Applications often move to the suggestion afterwards, which is
then spoken as usual. Repeating the last speech gives only that suggestion; use
flat review to read the word again.

Supported dialogs, recognized by application and structure rather than by their
translated titles:

- Pluma and gedit. A label beside the replacement entry which is not a caption
  is the word. The position of the selection, or of the cursor for the first word,
  tells a repeated word from a repeated event.
- LibreOffice. The word is the red text in the sentence. LibreOffice shows its
  result in a separate message box, which is read as usual.
- Thunderbird. The dialog has fixed element IDs. It shows no position, so
  Cthulhu counts the times Thunderbird focuses the replacement entry itself.

`internal/atspi/spelling_native.go` reads the dialog on the GLib owner and sends
a `cthulhu:spelling-error` event after the native event which changed it. The
walk is bounded and does not enter lists of suggestions.
`internal/app/event_spelling.go` speaks a word once for each place it occurs.
Moving through the dialog and its suggestions does not repeat the word. Returning
to the dialog from another window reads it again.

## Automated checks

```sh
go test ./internal/atspi ./internal/app -run Spelling -count=1
go build -o /tmp/cthulhu-spelling ./cmd/cthulhu
CTHULHU_BINARY=/tmp/cthulhu-spelling python3 tests/native_spelling.py
```

The native test starts a private reader, display and speech server, and needs
i3, xdotool, Xvfb and an English dictionary. It checks every installed
application, or only those named, such as `native_spelling.py pluma`. It covers
opening, the next word, the same word twice in a row by shortcut and by button,
a word without suggestions, the letters and sentence, and the end of the check.
`CTHULHU_PREFS_READING_ONLY=1 python3 tests/native_preferences.py` checks both
choices in the preferences window.

gedit is recognized through the dialog it shares with Pluma, but only Pluma has
been tested. Audible speech and a physical Braille display need a live check.
