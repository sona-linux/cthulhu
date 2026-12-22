# Scroll-loaded browser lists

Discord can expose only a portion of a large channel list. Scrolling loads
more entries, sometimes without an AT-SPI children-changed event. A captured
document can therefore end its channel list before the provider's current
list ends and send Down Arrow to the following mentions button.

Before caret navigation leaves a captured list or tree, it checks the provider's
child count and the starting child's adjacent siblings using the existing
bounded branch-order probe. A mismatch marks the branch for recapture and
leaves the virtual cursor in place for the worker's existing retry. Each
exited list branch is checked at most once per command. Moves within a branch
and continuously rebuilt paragraphs retain their cached order. The same probe
also rejects a list already marked changed by a received child-list event.

Run the focused checks with:

```sh
GOWORK=off go test ./internal/atspi ./internal/review ./internal/app -count=1
CTHULHU_NATIVE_BROWSER_TESTS=channel-scroll python3 tests/native_browser.py
```

The native Xorg fixture uses named links with nested text in an inner
scroller. It appends 12 channels when scrolling reveals the last of the
initial 12. The test verifies that navigation requests recapture before
leaving the old list, then reaches every newly loaded channel in order.
This runs on a private display and bus without replacing the desktop reader.

Live acceptance requires a rebuilt reader and a Discord server with hundreds
of channels. Use Down through several loaded batches, reverse with Up, and
check that no channels repeat or disappear at batch boundaries. Check
Enter and Tab from the announced channel, category expansion, popup lists,
and ordinary browser pages. Physical keyboard input, audible speech, and
Braille-display acceptance remain separate from the automated fixture.
