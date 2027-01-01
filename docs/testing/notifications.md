# Notification list

Cthulhu+Ctrl+N opens notification history with the newest entry selected.
Each notification is one accessible cell: message followed by received time.
Line breaks and repeated whitespace are collapsed for display; Copy preserves
the original message and received time. Up/Down move one notification, and
Home/End move to the newest/oldest entry. Escape closes the list.

Previously every selection requested a daemon refresh and rebuilt the GTK
model, invalidating accessible cells and disturbing the keyboard cursor.
Navigation now retains the rows and updates only the selected entry's action
controls using the window's snapshot. Received times and action availability
refresh on reopening or a host response to an operation. The host still checks
live availability before invoking an action or dismissing a notification.
This does not add action support for other notification providers.
Mako requests suppress D-Bus service activation. If a notification daemon
starts later, Cthulhu checks for Mako support when its bus name gains an owner.

The local Orca notification presenter also populates its GTK model when opening
the dialog rather than rebuilding it on every selection. Cthulhu deliberately
uses one column instead of Orca's separate message and time columns.

The helper sleeps in GLib's poll through `internal/glibwake`, like the speech
history and preferences helpers. It used to run GTK only on a 10 ms ticker, so
every synchronous AT-SPI query Cthulhu made while presenting the list or a row
waited for the next tick. In a private session one `GetExtents` round trip
measured 10.3 ms before and 0.15 ms after (median of 200), and
`TestNativeNotificationListOutput`, which drives the real event handling
through opening, five arrow keys and Escape, took 7.0 s before and 0.21 s after
in two runs each.

## Automated checks

```sh
go test ./internal/notification ./internal/notificationui ./internal/app -run 'TestNotification|TestPresenter|TestMako' -count=1
go build -o /tmp/cthulhu-notification-test ./cmd/cthulhu
CTHULHU_BINARY=/tmp/cthulhu-notification-test python3 tests/native_notifications.py
```

The native harness uses private Xvfb and D-Bus. It checks all 55 history rows
in both directions, accessible cell identity, absence of navigation IPC,
multiline message rendering, Copy, Dismiss, Clear and action buttons. It also
records Cthulhu's speech requests and Braille frames during Up/Down/Home/End
navigation and checks Escape immediately after a selection change. It does not
replace the desktop reader or prove physical keyboard, audible speech or
physical Braille behavior.

For GTK selection-update measurements, run in a private session:

```sh
python3 tests/native_test_session.py env CTHULHU_NATIVE_NOTIFICATIONS=1 go test ./internal/notificationui -run '^$' -bench '^BenchmarkNotificationSelection$' -benchmem -count=5
```

The benchmark uses a full 55-entry history and excludes daemon, pipe, event
delivery and speech latency. Before the fix, five 200ms runs measured
250–281 microseconds and 1,344 Go bytes per update. Afterward they measured
0.50–0.86 microseconds with zero Go allocations on the same Ryzen 7 3700X
using Go 1.27.4-X:nodwarf5 on Linux/amd64.
These measurements cover removal of repeated model construction, not audible
responsiveness. Baseline: testing commit 5dfa038 with the benchmark and
initialization extraction; comparison: the working-tree notification fix.

## Live acceptance

1. Quit Cthulhu with Cthulhu+Q.
2. Press Ctrl+Escape, then separately press Shift+G. This rebuilds and launches
   Cthulhu through `~/devel/cthulhu-go.sh` and opens a test terminal.
3. Receive several notifications, including one containing multiple lines.
   Open the list with Cthulhu+Ctrl+N. The newest notification should have focus.
4. Press Down several times, then Up. Each press should announce one complete
   notification with its age; there should be no blank steps or separate
   time-only stops. Braille should contain the same combined entry.
5. Try Home, End and repeated arrows. Focus should remain in the list and
   navigation should remain responsive. Tab to Copy on an older entry and
   activate it; paste into an editor to check the original message was copied.
6. Close with Escape. Confirm focus returns to the previous application and
   its keyboard input still works. Reopen the list and check navigation again.

Report the precise spoken text, Braille content, focused control and key for
any unexpected step. Inspect `~/devel/cthulhu-go.log` if live results differ.
