# Background accessibility events

On Xorg, Cthulhu rejects known background control updates before resolving
selected descendants or capturing their text, values, attributes and geometry.
The native adapter owns this decision on the GLib thread. It uses the existing
foreground window and epoch; there is no additional window ownership cache.

Events from another provider first resolve their containing window: GTK socket
children can belong to the foreground host while using a different provider
bus. Unrelated providers are then rejected using the resolved window and copied
bus identities, before any content queries.
Events from another window on the same provider undergo the existing window
correlation before content capture. Lifecycle invalidation still runs, but a
background provider no longer clears another provider's cached document lines.

Window creation, activation, deactivation, destruction and defunct events keep
their existing handling. Announcement events are explicit requests to speak
and also bypass the filter; see [announcements](announcements.md). Native alerts, notification daemons and supported
Steam toasts retain their notification paths. Menu popups retain existing
foreground checks. Verified active/showing `mate-panel` menu windows may pass
across provider boundaries, including over an empty desktop. Embedded panel
controls use their host's normal X11 correlation; unrelated panel windows and
hidden menus remain filtered. See [MATE desktop](mate-desktop.md).
Same-provider autocomplete relations and tooltip candidates
continue through the existing event-loop ownership checks; they do not acquire
focus merely by passing the early filter.

Progress bar values from other windows pass only while background progress
reporting is turned on. `python3 tests/native_progress.py` covers this.

When notification metadata or a detached document's containing window is
unknown, the adapter retains the existing validation path. The optimization
does not introduce an X11 ownership requirement for native Wayland sessions.

Orca's `src/orca/event_manager.py` was used as a reference for keeping global
window monitoring and filtering noisy content events before presentation.

## Automated checks

Run from the repository root with the normal native build dependencies:

```sh
go test ./... -count=1
go test -race ./internal/atspi ./internal/app ./internal/review -count=1
python3 tests/native_test_session.py env CTHULHU_NATIVE_BACKGROUND_EVENTS=1 CTHULHU_NATIVE_WAYLAND_POLICY=1 go test -race ./internal/atspi -run '^TestNative(BackgroundEventFiltering|WaylandForegroundPolicy)$' -count=1 -v -timeout=40s
python3 tests/native_webscripts.py
CTHULHU_NATIVE_BROWSER_TESTS=browser,tabs,live,tooltips python3 tests/native_browser.py
go build -o /tmp/cthulhu-background-events ./cmd/cthulhu
CTHULHU_BINARY=/tmp/cthulhu-background-events python3 tests/native_ownership.py
```

The flood regression uses two real GTK providers, then two windows on one
provider. Each burst changes the table selection 300 times. A private D-Bus
monitor asserts that the rejected updates cause no Selection, Table, Text or
Value interface calls. The explicit alert used as a completion marker is
excluded from this content-query assertion. Returning to the noisy window must
deliver its current table selection. The separate cache regression verifies
that invalidation preserves other providers' document lines.

All native checks use disposable X servers and private D-Bus/runtime sockets.
They do not replace the active desktop reader. Browser checks cover address
suggestions, page controls, tabs, live regions and tooltips. Ownership checks
cover GTK/Qt menus, a GTK menu popup, dialogs, same-process windows, empty
workspaces and Brave window recovery. Notification checks preserve Steam toast
capture while rejecting ordinary background Chromium text changes.

## Live acceptance

Private fixtures do not establish audible speech, physical Braille or actual
FastSMRW update latency. After reviewing the diff, preserve the current debug
log and rebuild/start the candidate through the normal local launcher when
ready to replace the reader.

1. Read headings and lines in Brave while FastSMRW receives new items. Compare
   responsiveness with quiet periods. Background selection changes should not
   delay reading or take speech/focus ownership.
2. Switch to FastSMRW and move through results. Confirm the current selection
   is spoken; open its Open Links popup, move between links, and close it.
3. Switch between two windows from the same application. Open and close a
   dialog and a menu; confirm speech follows the active control.
4. In Brave, type into the address bar and move through suggestions. Return to
   the page, switch tabs, and verify normal editing and reading still work.
5. Check supported background notifications. If using Braille, confirm it
   follows the foreground control and still displays supported notifications.

Preserve a fresh log if lag or a missing announcement remains, with the time
and the key or update that triggered it. Debug logs can contain private text.

## Foreground GTK table refreshes

A foreground table rebuild can publish stale focus/selected/active-descendant
claims for retired cells and repeat the same container selection event hundreds
of times. The adapter rejects targets already known to be invalid or defunct
before snapshot capture. Unknown metadata follows the existing query path;
focus and selected state alone are not used to reject a live explicit claim.

For GTK tables, repeated selection events from the same container retain one
boxed native event until the next GLib idle turn. The adapter then queries the
current selection. No timer or fixed delay is added. A different table or a
live presentation event flushes the pending selection first. Routine structural
invalidation still runs without forcing a snapshot between every removed row.
Non-GTK controls, browser tabs, menus and multiple-selection target resolution
keep their existing behavior. Lock epochs reject a deferred event from before
a lock transition; reset and shutdown release the pending event and idle source.

A GTK list which clears and refills itself while shown, as FastSMRW 0.6.0 does
for every new post, selects each remaining row in turn. Every row is a new
object which is already gone when its event arrives, so the check for known-dead
targets cannot recognize it. Two claims name such a row: its own `selected`
event, and the list's `active-descendant-changed` event when the list has focus.
While a selection is pending, a claim about a row whose role was never read is
held behind it, and only the newest of each kind is delivered. A further
selection event from the pending table merges before any query, because delivery
checks it in full. `defunct` events do not read the X11 active window, unless the
focused object itself is dying; the 50 ms foreground timer still follows it.

libatspi can dispatch newer events while a capture waits for an answer. Events
which arrive while a pending selection is delivered wait, in order, until that
delivery and the event which caused it are finished. Otherwise a slow selection
capture could restore a table row after focus had already left the table.
`defunct` events never wait: libatspi also sends one when the last reference to
an object is dropped, so a stored copy would produce the next one without end.

The focused row also dies in such a rebuild, sometimes before the list selects
its replacement and sometimes after. The event loop therefore remembers the list
of a dead focused row. The next row that list selects takes over focus, if it
claims to be focused; a list elsewhere in the window cannot. Any other loss of
focus forgets the list. When no key was pressed since the last row and the new
one reads the same apart from an English age such as "7 minutes ago", focus and
Braille move to it without speech. `TestRebuiltListKeepsFocus` covers both event
orders. The order differs between runs of the same program, so check several.

```sh
python3 tests/native_test_session.py env XDG_SESSION_TYPE=x11 CTHULHU_NATIVE_TABLE_REFRESH=1 go test -race ./internal/atspi -run '^TestNativeGUITableRefresh$' -count=1 -v -timeout=40s
python3 tests/native_atspi.py --table-only
```

`TestNativeTimelineRefresh` covers the clear and refill with 800 rows, both with
the list focused and with another control focused, as when switching timelines.
`CTHULHU_TIMELINE_ROUNDS` sets the number of rounds, to look for growth over
time. It logs how long the reader is busy; only the number of captured events
can fail it. On 2027-01-01 a focused refresh went from about 4.5 s to 0.3 s, and
one without focus from 0.35 s to 0.1 s.

```sh
python3 tests/native_test_session.py env XDG_SESSION_TYPE=x11 CTHULHU_NATIVE_TIMELINE_REFRESH=1 go test ./internal/atspi -run '^TestNativeTimelineRefresh$' -count=1 -v -timeout=100s
CTHULHU_BINARY=/tmp/cthulhu-background-events python3 tests/native_timeline.py
```

`native_timeline.py` runs the whole reader through 30 such refreshes and fails if
it stops answering.

The refresh fixture uses GTK's actual accessibility connection to emit every
obsolete claim, bypassing the ATK bridge's own producer-side compression. It
checks that dead cells never become captured focus/selection events, a burst
does not produce hundreds of selection snapshots, the final selected row is
delivered, subsequent navigation works, and queued table selection cannot
restore the old row after focus moves to an entry. The existing table harness
also covers multiple selected rows, GTK lists exposing the Table interface,
Tab/Shift+Tab focus exit, and recorded row speech.

After reviewing and rebuilding the candidate, listen in FastSMRW while a new
timeline entry arrives. Arrow both directions during and after the update;
confirm the current row is spoken without a long silence or a backlog of old
rows. Open and close Open Links and its link menu, then leave and return to the
timeline. Check another GTK table's ordinary arrows and supported multiple
selection, plus browser tabs and a Qt menu. If using Braille, verify row content
and focus return as well. These live checks remain separate from private tests;
preserve a fresh log and the time of any remaining silence.

## Window frame geometry

GTK can report the window manager's enclosing frame while X11's active client
reports only its content area. Slint/i3 exposed this as an active, showing
1916×994 accessible frame at (0,0) rejected against a 1912×974 client at (2,18).
Missing or stale `_NET_FRAME_EXTENTS` can make the advertised outer bounds
identical to those client bounds.

Foreground matching also accepts the actual immediate enclosing X11 frame.
It must contain the client, have bounded decoration edges, and contain no other
managed client. The desktop root, a parent that is itself a managed client,
and shared containers are excluded. Existing process, active/showing state,
iconification, foreground epoch and same-process sibling checks still apply.
This covers frame/client discrepancies across applications; arbitrary incorrect
AT-SPI geometry still requires diagnosis. Rejected activation diagnostics now
include `x_frame_bounds` alongside client and advertised outer bounds.

i3 marks its decoration frames `override_redirect`; these frames must pass
the same tree and containment checks. Rejecting that flag discarded the real
frame even after frame lookup was added. A later Slint log showed the Run
dialog and application menu at (0,24), 1916×989, against a client at (2,24),
1912×987, with no recorded frame. This caused control events to be filtered,
while explicit suggestion-count announcements still passed.

```sh
python3 tests/native_test_session.py env CTHULHU_NATIVE_FRAME_FOREGROUND=1 CTHULHU_NATIVE_GRAB_FOREGROUND=1 go test ./internal/platform/xorg -run '^TestNative(ReparentedFrameForeground|InputOnlyGrabForeground)$' -count=1 -v
```

The frame fixture covers i3 override-redirect frames (including the reported
Run dialog geometry), missing, zero and stale extents, borders, moving,
resizing, switching to a sibling frame, shared containers and empty workspaces.
On Slint, listen while switching between two windows from one application,
another application's window, dialogs and menus. Move and resize them, switch
away to an empty workspace and return, and check preferences again. Confirm
speech and Braille follow the foreground control and background activity does
not take focus. Keep the first rejected activation from a fresh debug log if a
window remains silent; private X11 results do not prove affected-host acceptance.

On Slint/I38, open the Run dialog, type a command, and use Left/Right, Home/End
and Control+Left/Right to review it. Check suggestion navigation as well as
counts. Open Alt+F1 and move through categories and applications, then close
it and verify speech returns to the previous window.
