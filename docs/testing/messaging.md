# Messaging support

Pidgin and Mumble use the shared Go messaging history. The Pidgin port follows the
legacy defaults: announce inserted messages from all conversations, keep one
combined history for each running Pidgin accessibility provider, omit room-name
prefixes, and suppress typing-status announcements. History contains messages
received while this reader is running; it does not import an existing transcript.

Mumble captures insertions into its read-only **Activity log**, matching the
legacy application script. It retains twelve messages per provider, strips a
leading `[HH:MM:SS]` timestamp, removes Qt noncharacters, and normalizes whitespace
including paragraph separators. Timestamp-only insertions stay silent and do not
occupy history slots. Identical messages remain separate entries. Log messages
can speak in the background without taking focus. Mumble's message entry and
other text controls do not supply history.

Mumble's server list can expose the same accessible label in every column,
including Ping and Users. Full-row reading announces that label once when all
columns repeat it. Rows containing distinct information retain their complete
column text, including equal ping and user-count values. Other applications'
tables retain repeated values.

The legacy controls for separate conversation histories, room-name prefixes,
typing announcements, and message verbosity are not yet ported.

When plain Enter clears the focused message entry, the deleted draft is no
longer spoken before the transcript announces the sent message. This shared
presentation rule requires a freshly observed plain Enter and a known empty
native text line at offset zero. It keeps deletion feedback when text was
selected, including when selection removal arrives before the deletion.
Backspace/Delete, cut/paste, undo/redo, modified Enter, unknown input/caret data,
autocomplete, terminals and document editors retain their existing behavior.
Caret and Braille updates still run before speech is suppressed. This does not
change word echo or Thunderbird foreground handling.

## Shortcuts

Both desktop and laptop layouts use:

- **Cthulhu+F1–F9**: review the newest through ninth-newest message.
- **Cthulhu+Shift+F1–F9**: copy that message and confirm after the write succeeds.
- In **Mumble**, both ranges extend through **F12**: F10, F11 and F12 review the
  tenth-, eleventh- and twelfth-newest messages; adding Shift copies them.
- **Cthulhu+H**: enter or exit learn mode. Cthulhu+F1 no longer opens it.

Empty history slots are silent. Chat commands act only when the corresponding
Pidgin or Mumble instance owns the reader's current focus. Pidgin retains its
nine-message review range. Commands are configurable in the existing key-binding page.
An explicit shortcut assignment takes precedence over an uncustomized chat
default, preserving existing configurations; the shortcut list reflects this.
Within temporary OCR review, Cthulhu+F5 retains its refresh behavior.
In learn mode, plain F1 still opens documentation, and F2/F3 retain their
existing functions.

Steam retains its existing notification support: **Cthulhu+N** for the latest
notification and **Cthulhu+Ctrl+N** for the notification list. Neither the legacy
Steam script nor this port provides F-key conversation review for Steam.

## Implementation boundary

- `internal/atspi/pidgin_native.go` recognizes the legacy transcript shape:
  a noneditable, multiline text object directly inside a scroll pane, belonging
  to a provider whose process name is `pidgin`. Its bounded ancestor scan copies
  conversation/window identities and the room name. Typing status is identified
  from the inserted range's smaller/lighter text attributes.
- `internal/atspi/mumble_native.go` recognizes Mumble by process identity and the
  read-only Activity log's text or label role, then copies transcript and window
  identities with a bounded ancestor walk. `mumble.go` cleans the inserted text.
- `internal/messaging` stores copied messages without native handles or output
  dependencies. It bounds each provider's history to twelve messages and the number
  of retained providers to 32. Provider identities prevent cross-instance replay.
- `internal/app/messaging.go` coordinates passive speech, one Braille flash,
  review, and asynchronous clipboard copying on the reader event loop. A bounded
  worker uses the shared clipboard writer; writes have a three-second deadline.
  The event loop cancels pending copies when foreground ownership is cleared,
  when another copy replaces them, on screen lock, and during shutdown.
- `internal/input/messaging.go` defines numbered semantic commands independently
  of their physical shortcuts. Existing binding configuration and learn mode
  describe the same commands.

Background chat never becomes focus or review ownership. Lock gates reject
messages; lock transitions clear history. Destruction of a known transcript or
window retires its messages. GTK 3 reports a closed conversation only as a child
removed from its parent, so the reader then asks whether that transcript is
defunct. One that only moved, such as a detached tab, keeps its messages. Ordinary edits, buddy-list activity, and unrelated
providers keep their existing event-filtering behavior. History is never saved.

Future application support should add its own verified native detector and
explicit dispatch to this shared message contract. Keep transcript identification
out of generic focus, speech, and history code. Steam conversation support needs
inspection of an actual chat accessibility tree before choosing its detector;
notification text alone does not establish conversation identity.

## Automated checks

From the repository root:

```sh
python3 -B tests/native_messaging.py
GOCACHE=/tmp/cthulhu-cache go test ./...
GOCACHE=/tmp/cthulhu-cache go test -race ./internal/messaging ./internal/input ./internal/atspi ./internal/app
python3 tests/native_test_session.py env GOCACHE=/tmp/cthulhu-cache CTHULHU_NATIVE_MESSAGING=1 go test ./internal/atspi -run '^TestNativePidginTranscriptCapture$' -count=1 -v
python3 tests/native_test_session.py env GOCACHE=/tmp/cthulhu-cache CTHULHU_NATIVE_MESSAGING=1 go test ./internal/app -run '^TestNativeMessagingCopyPreservesClipboardText$' -count=1 -v
python3 tests/native_test_session.py env GOCACHE=/tmp/cthulhu-cache CTHULHU_NATIVE_X11=1 go test ./internal/platform/xorg -run '^TestNativeLearnModeCapturesKeysAndRestoresCommands$' -count=1 -v
go test ./internal/input ./internal/app -run '^(TestPlainEnterActivityLifetime|TestSubmittedMessageIsAnnouncedOnce|TestSubmissionClearPreservesEditingFeedback)$' -count=1
python3 tests/native_test_session.py env CTHULHU_NATIVE_SUBMISSION_ECHO=1 go test ./internal/app -run '^TestNativeSubmissionClearAndSelectedReplacement$' -count=1 -v
```

Native checks use private X11 and D-Bus sessions. `native_messaging.py` uses a
24-bit display and separate sessions for Mumble/Qt, Pidgin/GTK, clipboard, and
X11 shortcut checks. It requires PySide6 and GTK3's Python introspection bindings.
The transcript fixtures set their own process names to exercise the detectors;
they are not the actual clients. These checks verify copied metadata, recorded presentation, synthetic
keys, and clipboard contents. They do not establish audible speech, physical
keyboard behavior, or a connected Braille display.

The submission replay test reproduces both announcements with the original
presenter and only the chat announcement with the fix. The GTK submission
fixture uses the real X11 input listener and native deletion snapshots, and
checks Enter replacing a selection separately. It does not send real messages.

## Human review and live acceptance

Review the diff before submission under the contribution policy. Build a reader
for testing, then load it using the normal authorized reader-replacement procedure.
The implementation work does not replace the running reader.

1. Open two Pidgin conversations. Receive distinct messages in each and verify
   they speak once, including when a different application has focus. Confirm
   keyboard focus remains in that other application.
2. Return to Pidgin. Check F1/F2 review the most recent messages across both
   conversations. Receive more than nine messages and check the F9 boundary.
   Send two identical messages and verify both occupy separate history slots.
3. Use Shift+F1/F2 to copy, then paste into a native editor. Check Unicode and
   multiline content. Confirm the copy response follows a successful write.
4. Type in Pidgin's message entry and account/preferences fields. Check normal
   echo and editing feedback. Buddy-list updates and remote typing status must
   not enter chat history. Send an unselected draft with plain Enter and confirm
   it is spoken once through the transcript. In a native text editor, check
   Backspace/Delete, Ctrl+Backspace, cut/paste, undo/redo, typing over a selection,
   and Enter replacing a selection. Verify the empty input is reflected on
   Braille after sending. Modified Enter and sending selected drafts retain
   their earlier behavior and need separate evidence before changing them.
5. Switch to another application and check chat commands do not replay Pidgin
   history. Close a conversation window and check its messages are retired.
   Lock/unlock and verify prior history is cleared and messages received while
   locked are not replayed.
6. Check Cthulhu+H enters/exits learn mode, F1/F2 work inside it, and the shortcut
   list identifies the chat commands. Check a saved custom F-key assignment still
   works and the displaced default is not listed as active.
7. Check OCR F5 refresh, normal browser navigation, and Steam notifications with
   their existing review/list commands. On Braille, check each message flashes
   once and the normal focus display returns afterward.

Actual Pidgin listening, physical shortcuts, and Braille acceptance remain pending.

### Mumble live acceptance

For server-list row reading, open Server Connect and move between two saved
servers with Up/Down. Each server label should occur once per row announcement.
Try a public listing too: any distinct ping or user-count text exposed by Mumble
should remain present. Check channel/user navigation after connecting and a
multi-column table in another application; equal values in separate columns
must remain available there.

Live listening confirmed that the repeated labels in two saved-server listings
are spoken once after this fix. Public listings and physical Braille remain
unverified for this change.

1. Quit the current reader with **Cthulhu+Q**. Press **Ctrl+Escape**, then press
   **Shift+G**. These are separate key presses. The launch script rebuilds the
   reader and Braille helper, starts debug logging, and opens a test terminal.
2. Focus Mumble's message entry and receive at least twelve distinct messages.
   Confirm each incoming message speaks once, without a timestamp-only
   announcement. On Braille, check one flash per message and return to the
   message entry afterward. Keyboard focus must remain in the entry.
3. Press **Cthulhu+F1**, **F2**, **F10**, **F11**, and **F12**, keeping the Cthulhu
   modifier for each. Expect the newest, previous, tenth-, eleventh-, and
   twelfth-newest messages. Receive a thirteenth message and check that the
   oldest retained message shifts by one. Review must not move focus or the caret.
4. Press **Cthulhu+Shift+F12** and paste in an editor. Expect the same message
   as F12, with a successful copy confirmation. Switch to another application:
   review keys must not replay Mumble history there. Receive a Mumble message in
   the background and verify it speaks without changing keyboard focus.
5. Return to Mumble and check typing, selection, deletion, Tab, and channel-tree
   navigation. Ordinary control feedback must remain correct. Verify
   **Cthulhu+H** learn mode and any saved custom F-key bindings still work.
   If Pidgin is available, check its existing F1–F9 review and Shift-copy behavior.
6. Report the exact speech for F1/F10/F11/F12, any Braille differences, which
   control retained focus, and any keys that behaved unexpectedly. If necessary,
   inspect `~/devel/cthulhu-go.log` before restarting again.

Actual Mumble listening, installed-binary behavior, physical shortcuts, and a
physical Braille display remain pending. Review the diff and perform these live
checks before submitting the change.

## Discord message focus

Named article ancestors are announced when focus enters their controls, matching
Python's article ancestor presentation. Discord supplies the message author,
contents, and timestamp in the article's accessible name. The message is spoken
once on entry, followed by the focused button. Moving between controls within
the same article does not repeat it. Leaving does not repeat the old message.
This also works in focus mode and while browser context discovery is pending.
Unnamed articles do not add announcements; other container preferences retain
their existing browse-mode policy. Native traversal retains its depth and time
limits and does not scan message descendants.

Automated checks:

```sh
go test ./internal/app -run '^TestMessageArticleAnnouncedOnceWhenTabbingIntoControls$' -count=1
CTHULHU_NATIVE_BROWSER_TESTS=article python3 tests/native_browser.py
```

Both tests fail without the corresponding fix. The private Chromium fixture
checks native capture of a message article labelled by author, body, and time.
The speech replay checks entry, movement within a message, movement to another
message, exit, and re-entry. Neither establishes audible Discord acceptance.

Before submission, review the diff and test a rebuilt reader in Discord with
Tab and Shift+Tab: enter a message's controls, move through Reply/Forward and
reactions, then enter another message. Confirm each message is read on entry,
control labels remain correct, and message contents do not repeat at each Tab
stop. Repeat in browse and focus modes; check the message composer, ordinary
browser buttons, and list/panel context announcements for regressions. Verify
physical Braille focus and routing separately. Installed-binary, physical-input,
audible-speech, and Braille-display acceptance remain pending.
