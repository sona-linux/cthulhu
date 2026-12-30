# Table cells

Browse mode moves through a captured page. Everywhere else, table commands read
single cells from the focused program and never walk a table.

- `internal/atspi/table_cells.go` holds the movement rules, which are plain Go:
  spanning cells, missing cells, edges, and limits. `table_cells_native.go` runs
  on the GLib owner and asks for one cell at a time.
- A command starts from the object the event loop considers current. The next one
  continues from the cell it reached, until the current object changes. The row
  and column survive a spanning cell, so reversing direction returns to them.
- Commands go through the review worker, so quick presses keep their order. The
  reached cell becomes the object of interest for clicking and actions.
- In an editable document the caret moves to the start of the cell. The events
  this causes are marked `TableEcho`: the event loop follows them without
  speaking the cell again.
- Hidden columns have no width and are skipped.

## Keys

The cell movement keys are taken only while focus is in a table outside browse
mode. Row and column commands use Cthulhu's modifier and are always available.
`SetTableNavigation` publishes the table's window. On X11 a key another program
already holds is skipped without affecting the reader's other keys. i3 commonly
uses Alt+Shift+arrows to move windows. Changed browse shortcuts for these
commands apply to other tables too.

## Automated checks

```sh
go test ./internal/atspi ./internal/input ./internal/review ./internal/platform/wayland -run Table -count=1
python3 tests/native_test_session.py go test ./internal/app -run 'Table|Writer|SelectedCell' -count=1
go build -o /tmp/cthulhu-tables ./cmd/cthulhu
CTHULHU_BINARY=/tmp/cthulhu-tables python3 tests/native_tables.py
```

The native test starts a private reader, display and speech server, and needs i3,
xdotool and Xvfb. Name programs to run only those: `gtk`, `writer`, `calc`,
`chromium` or `firefox`. It covers movement, edges, row and column reading,
clicking, typing in the reached cell, browse mode, Calc selections, and a window
manager which holds one of the keys.

Chromium can stay silent for the first caret movement after a page loads: the
page's own text events are taken for typing. This is not specific to tables.

Qt tables, Wayland grabs, audible speech and a physical Braille display need a
live check.
