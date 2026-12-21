# Tentacle Updates and Management Page Plan

Status: phases 1 to 4 implemented on 2026-12-21. Live speech, Braille and
keyboard acceptance are pending. Phase 4 is the small Add
repository dialog that replaced the original repositories dialog. Written
2026-12-21 on `testing` at 9d07e0f. See "Implementation notes" at the end.

## Goal

Make tentacle updates easy to find and apply, without anyone having to
remember to look for them. Cut the Tentacles page down to the controls a user
needs.

## Problems with the current page

- A repository's list of tentacles is only downloaded when it is added or
  when "Refresh repository" is pressed. Nothing checks in the background.
- "Refresh repository" works on the selected repository tab only.
- Updates come from that saved list (`tentacle.AvailableUpdates`), so they
  are only known after a manual refresh.
- The list never says an update is available. The Version column shows
  only the installed version.
- Update is active for every installed tentacle. On one that is up to date
  it fails with "No newer version is available".
- "Refresh status" only asks the reader for the list again.
- There are ten buttons on the page.

## Decisions

These were agreed with the maintainer on 2026-12-21.

1. Automatic checks are on by default. A checkbox on the Tentacles page turns
   them off. The setting applies to the whole computer, not to a profile.
2. Checks run about two minutes after startup, then every 24 hours. They
   also run when the Tentacles page opens, if the last check was more than an
   hour ago. These times are fixed, not settings.
3. Checks never block the reader. When a server can't be reached, the check
   gives up silently and tries again at the next scheduled time. Network
   failures are never spoken.
4. Other background errors are not spoken either, for example a repository
   whose identity changed or a broken catalog. They go to the debug log and
   show for that repository on the Tentacles page.
5. Each new version is announced once. Cthulhu saves which versions it has
   announced, so restarts do not repeat them.
6. Announcements are internal Cthulhu notifications. They are spoken, shown
   in Braille, and added to Cthulhu's notification list. They never go to
   the desktop notification daemon, so they work without one.
7. The notification has an "Open tentacle updates" action, which opens
   Preferences on the Tentacles page.
8. For now, internal notifications are used only for tentacle updates. The
   notification source is general enough for other reader messages later.
   Letting tentacles post internal notifications needs a change to the wire
   format, so it is a separate project. Question 6 was not answered
   explicitly; this is the default unless the maintainer says otherwise.
9. Update all updates everything that has a repository update, including
   tentacles in use. Updated tentacles restart. The confirmation does not
   mention restarts.
10. Update all asks once for the whole set. It asks separately only for an
    update that needs new permissions or brings new conflicts.
11. Tentacles installed from a file are skipped silently. Users update those
    themselves with Install from file.
12. Update all carries on past failures and ends with one summary, for
    example "2 updated, 1 failed: Mail, download failed."
13. User actions come first. If a background check is running when the user
    acts, the check is cancelled and the user's action goes ahead, with no
    "busy" error.
14. A tentacle that a repository stops listing is not treated as an update,
    and nothing is announced.

## Facts from the current code

- `notification.Presenter` keeps Cthulhu's own notification history in
  memory. Mako is optional. Actions and dismiss only work for live Mako
  entries: `CanControlEntry` needs a Mako controller and a notification ID.
  Internal entries need their own action path.
- `notificationAnnouncer` in `internal/app/runtime_notifications.go` already
  speaks, shows Braille and saves to history.
- `tentacles.toml` (`internal/tentacle/registry.go`) is decoded with
  `DisallowUnknownFields`. A new field there would stop older builds, such
  as `master`, from loading the file. Testers switch between builds, so
  update state goes in a separate file.
- Settings in `settings.toml` are per profile, Wine included. Only voice
  profiles and application mappings are global. That's another reason the
  update setting belongs with tentacle state.
- Only one repository job runs at a time (`beginRepositoryWork` in
  `internal/app/tentacle_management.go`). A second job gets `ErrBusy`.
- Repository downloads run `git` with a context and `WaitDelay`, so they can
  be cancelled and given a time limit.
- `preferences.Open` takes no page argument.
- No user documentation mentions the refresh buttons. Tests do:
  `tests/native_tentacles.py` and `tests/native_tentacle_settings.py`.

## Phase 1: update state and background checking

- Add `tentacle-updates.toml` beside `tentacles.toml`, holding:
  - automatic checks on or off (default on);
  - the time of the last completed check;
  - the versions already announced, by tentacle ID.

  A missing or unreadable file means defaults, with no message. Write it
  with the same temporary-file-and-rename pattern as the registry. Remove
  entries for tentacles that are no longer installed.
- Add a checker service in `internal/app`, registered with the lifecycle
  services. It runs on its own goroutine with a cancellable context and
  stops cleanly at shutdown.
- A check downloads every repository, one at a time, each with its own time
  limit (about 30 seconds). Successful downloads are saved through the
  existing registry path. Failed repositories keep their previous catalog.
- Keep each repository's last background error in memory for the
  Tentacles page. Don't save it.
- Background and user work: the background check holds the repository slot
  with a context that can be cancelled. A user request cancels the check,
  waits a short bounded time for the slot, then goes ahead. If the user is
  already busy, the background check skips that round.
- After a check, compute updates, take out the ones already announced, and
  hand the rest to the announcement step. Then save the announced versions.

## Phase 2: internal notifications

- Add `notification.SourceCthulhu`.
- Give the presenter local actions: an internal entry stores action keys,
  and `InvokeActionEntry` calls a registered Go callback instead of Mako.
  `CanControlEntry` and `DismissEntry` treat internal entries as always
  controllable, and dismiss just removes them from history.
- Add an internal post function that goes through `notificationAnnouncer`.
  It must follow the same notification speech and Braille settings as
  desktop notifications (check what the announcer respects now).
- Message wording, all translatable:
  - one update: "Tentacle update available: Weather 1.2."
  - several: "Tentacle updates available: Weather 1.2, Mail 0.4."
  - more than four: "5 tentacle updates available."
- Action: "Open tentacle updates". Let `preferences.Open` take an optional
  first page and open on Tentacles.

## Phase 3: Tentacles page

- Remove "Refresh status". The page reloads when it opens and after every
  action. Check whether the reader sends snapshot changes to an open
  Preferences window. If it doesn't, add a revision-based update so that
  background checks and tentacle state changes appear without a button.
- Replace "Refresh repository" with "Check for updates". It checks every
  repository and reports the result in the status field, for example
  "2 updates available", "All tentacles are up to date", or "Could not
  reach 1 repository".
- Add the checkbox "Check for tentacle updates automatically". It saves
  right away, like the other tentacle changes.
- Rows with an update show State "Update available" and Version "1.0,
  update 1.2 available".
- Merge Install and Update into one button whose label changes with the
  selection: "Install", "Update to 1.2", or inactive when there's nothing
  to do.
- Add "Update all", active when at least one repository update exists:
  - The first confirmation lists every update by name and version.
  - Then a separate confirmation for each update that needs new permissions
    or brings new conflicts. New permissions means capabilities or remote
    access in the new catalog entry that the installed entry doesn't have.
    Installation already refuses a package whose permissions disagree with
    the catalog, so the catalog is enough to decide when to ask.
  - Declining one of those skips only that tentacle.
  - Conflicts with enabled tentacles use the existing conflict prompt.
  - Run the upgrades one at a time and finish with a single summary.
- Retry is active only for a failed tentacle. Settings and Remove tentacle
  stay.
- Show a repository's background error in the status field when its tab is
  selected.

## Phase 4: Add repository dialog (revised 2026-12-21, implemented)

The original repositories dialog is replaced by a smaller design:

- Remove the Repository URL field from the Tentacles page.
- "Add repository" opens a small modal dialog with a "Repository URL" field
  and Add and Cancel buttons, built like `prefs_tentacle_choose_file` in
  `internal/preferences/native_tentacles.c`. It returns the text, or nothing
  when cancelled. The dialog closes before any request is sent, so the
  Preferences request loop is never blocked while waiting for the reader.
- The Go action (`PREFS_TENTACLE_REPOSITORY_ADD` in
  `internal/preferences/tentacle_actions.go`) validates the text with
  `tentacle.RepositoryURL` and sends `repository-add` as now. An invalid URL
  is reported in the status field. The page keeps the last typed URL and puts
  it back in the field when the dialog reopens, so it can be corrected. It is
  cleared after a successful add (`tentaclePage.accepted`).
- "Add repository" and "Install from file" stay side by side at the top.
  Remove repository stays on the page, available only on a repository tab.
- Give the field a label linked to it with a mnemonic, set the dialog
  title, make Add the default button, and give the dialog and field
  accessible names. Focus returns to "Add repository" when the dialog
  closes.
- Update `tests/native_tentacles.py`: it now types into the URL field on the
  page. Fill in the dialog instead, and cover Cancel sending nothing, an
  invalid URL, and Tab and Shift+Tab inside the dialog. Remove references to
  the field's controls in `prefs_tentacle_controls` and `prefs_init_tentacles`.
- Update `docs/testing/tentacle-updates.md` or
  `docs/testing/tentacle-file-install.md` if they mention the URL field, and
  run the translation update for new messages.

## Testing

- Unit tests:
  - check scheduling, using a fake clock;
  - the update state file: defaults, a corrupt file, pruning;
  - announcing each version once, including across a restart;
  - silent network failure;
  - a user request cancelling a background check;
  - detecting new permissions;
  - Update all order, skipped file installs, carrying on after a failure,
    and the summary;
  - internal notification actions and dismiss.
- Update `tests/native_tentacles.py` and `tests/native_tentacle_settings.py`
  for the removed buttons, the new buttons, the checkbox and update rows.
- Check keyboard navigation: Tab and Shift+Tab through the page; the
  changing button label is announced; the checkbox saves and reloads.
- Translations: `GOWORK=off go run ./tools/translations update`, then
  `check`.
- `go vet ./...`, `golangci-lint run ./...` and `python3 tests/check_speech.py`.
- Live checks, using a separate build and settings copy without replacing
  the running reader unless the maintainer agrees:
  - Publish a newer test release to a test repository.
  - Confirm one spoken announcement, a list entry with a working action, no
    repeat after a restart, and silence with the network off.

## Implementation notes

Where the build differs from the plan, or adds detail:

- A stale check (more than an hour old) runs when the Tentacles page opens.
  The request returns immediately and updated catalog results arrive through
  the existing asynchronous snapshot path.
- Background failures are not sorted into network and other errors. None is
  spoken. Every failed repository gets "(update check failed)" on its tab,
  and selecting the tab shows the reason in the status field without moving
  focus.
- An announcement waits while the screen is locked or suspended, so it is
  not lost at a lock screen. Versions are only recorded as announced after
  they were presented.
- Updates found with Check for updates count as announced, so they are not
  spoken later.
- A confirmation is tied to the repository revision that was reviewed.
  Changed catalogs require another review before package preparation. Update
  discovery requires a package published for the current platform and
  architecture. A failed catalog check retains its previous data without
  announcing cached updates. Turning automatic checks off cancels a running
  background check. Announcements delayed by the lock screen are revalidated
  before posting.
- A repository refresh that changes nothing no longer rewrites
  `tentacles.toml`.
- Install and Update share one button (`tentacleInstall`). The native action
  numbers 15, 18 and 21 now mean Check for updates, the automatic check box
  and Update all.
- Messages that told users to press the removed refresh buttons now say to
  use Check for updates, or to try again.
- New messages are translatable. Older tentacle management messages were not
  translated before this change and still are not.
- Main code: `internal/tentacle/update_state.go`,
  `internal/app/tentacle_updates.go`, `internal/app/preferences_tentacles.go`,
  `internal/notification/presenter.go`, `internal/preferences/tentacles.go`,
  `internal/preferences/tentacle_actions.go` and
  `internal/preferences/native_tentacles.c`.

- Phase 4: the dialog is `prefs_tentacle_repository_url` in
  `native_tentacles.c`, called from `tentaclePage.addRepository` in
  `tentacle_actions.go`. Its title, label, accessible name and button labels
  come from Go, so they are translatable. Enter in the field presses Add.
  Cancel throws away what was typed; only text submitted with Add is kept
  for correction (`tentaclePage.repositoryText`), and a successful add clears
  it. Without a window manager the GTK harness has to give the main window X
  focus back before checking that focus returned to Add repository.
- The Install from file harness previously triggered a GTK 3
  `WIDGET_REALIZED_FOR_EVENT` assertion. The native trace identified key
  releases from Ctrl+L reaching the internal GtkFileChooserEntry while its
  reveal animation still left the entry unrealized. The harness now waits for
  the location entry to have visible, editable focus before releasing the
  shortcut, and can be checked with `G_DEBUG=fatal-criticals`.

The original phase 4, a repositories dialog, was dropped. Adding a
repository downloads its catalog through the reader. The Preferences window
only receives that answer while its request loop is running, and a modal
dialog stops that loop. A full repositories dialog would have to be
non-modal. The revised phase 4 only collects the URL, so it can be modal.
