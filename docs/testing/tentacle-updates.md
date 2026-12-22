# Tentacle update verification

## Behavior

Cthulhu checks every tentacle repository about two minutes after it starts
and then every 24 hours. Opening the Tentacles page also checks when the last check
is more than an hour old. Checks run in the background and never block the
reader. A repository that cannot be reached is skipped silently and tried
again at the next check. Background failures are never spoken; the
repository's tab on the Tentacles page says "(update check failed)", and
selecting the tab shows the reason in the status field.

Each new version is announced once, as a Cthulhu notification. It is spoken,
shown in Braille and added to the notification list, but never sent to the
desktop notification daemon, so it works without one. The list entry has the
action "Open tentacle updates", which opens Preferences on the Tentacles page.
An announcement waits while the screen is locked. After unlocking, Cthulhu
checks whether the update is still available and has already been shown. If
application preferences are open, the notification action opens Tentacles
after that window closes. Announced versions are kept
in `tentacle-updates.toml` beside `tentacles.toml`, with the automatic check
setting and the time of the last check.

The Tentacles page:

- "Check for tentacle updates automatically" turns background checks on or
  off for the whole computer. It saves at once and keeps focus.
- "Check for updates" checks every repository and reports the result in the
  status field. Updates found this way are not announced again.
- Rows with an update say so in the Status and Version columns, for example
  "active, update available" and "1.0, update 1.1 available".
- One button installs or updates the selected row. Its label is "Install",
  "Update to 1.1", or "Update" when the tentacle is up to date, in which case
  it is unavailable.
- "Update all" asks once for every repository update. It asks again only for
  an update that needs new permissions or brings new conflicts; declining
  that skips only that tentacle. Tentacles in use are updated and restarted.
  Packages installed from a file are skipped. Failures do not stop the rest,
  and one summary reports the result.
- Retry is available only for a tentacle that failed.
- Status changes appear by themselves; there are no refresh buttons.
- "Add repository" opens a small dialog with a "Repository URL" field and Add
  and Cancel buttons. Enter presses Add. An invalid URL is reported in the
  status field, and the dialog shows the typed URL again when it reopens so
  it can be corrected. Cancel sends nothing. Focus returns to Add repository
  when the dialog closes. There is no URL field on the page itself.

Versions use dotted numeric components, optional prerelease identifiers and
optional build metadata. Missing numeric components compare as zero; build
metadata does not make a release newer. Invalid versions and releases
without a package for the current platform and architecture are not offered
as updates. Downloads keep the existing HTTPS, checksum and manifest checks.
Installation and upgrade requests identify the reviewed repository revision.
If a check replaces the catalog while a confirmation is open, the user must
review the current package before proceeding.

An enabled replacement must register and activate before success is reported.
Startup failure or cancellation attempts to restore the previous package and
enablement. Recovery persistence errors are reported explicitly. Retired files
remain until their session has stopped. A disabled package is replaced without
starting it.

## Automated checks

```sh
go test ./internal/tentacle ./internal/notification ./internal/preferences -count=1
dbus-run-session -- go test -race ./internal/app -run 'BackgroundCheck|UpgradeAll|UserRequestCancels|UpdateCheckSchedule|UpdateAnnouncement|TentacleUpdateMessage|Upgrade' -count=1
go build -o /tmp/cthulhu-update-check ./cmd/cthulhu
CTHULHU_BINARY=/tmp/cthulhu-update-check CTHULHU_PREFS_TENTACLE_UPDATES_ONLY=1 python3 tests/native_preferences.py
CTHULHU_BINARY=/tmp/cthulhu-update-check CTHULHU_PREFS_TENTACLES_ONLY=1 python3 tests/native_preferences.py
CTHULHU_BINARY=/tmp/cthulhu-update-check CTHULHU_PREFS_TENTACLE_SETTINGS_ONLY=1 python3 tests/native_preferences.py
```

The GTK harnesses use fixture data on a private display and bus. They check
opening on the Tentacles page, update rows, Tab and Shift+Tab order, the
confirmations and permission review, the upgrade and upgrade-all requests,
pushed status changes, the automatic check box and Check for updates. The
tentacles harness also covers the Add repository dialog: Cancel sends
nothing, Tab and Shift+Tab inside it, Enter pressing Add, an invalid URL kept
for correction, and the field empty again after a successful add. They do
not install packages. Lifecycle tests cover activation and rollback; update
tests cover scheduling, announcing once, silent failure, a user request
cancelling a background check, turning off automatic checks during a check,
revalidating deferred announcements, refusing stale catalog approvals, and
Update all carrying on past failures.

## Live acceptance

Use a separately built reader with a copy of your settings, and keep a way
back to the installed reader.

1. Publish a newer release of a test tentacle to a test repository.
2. Start the test reader and wait about two minutes. Expect one spoken
   announcement naming the tentacle and version, and a Braille flash. It
   must not appear as a desktop notification.
3. Open the notification list. The entry must offer "Open tentacle updates";
   activating it opens Preferences on the Tentacles page.
4. Check the row's Status and Version cells, then Tab through Update to,
   Update all, Settings, Remove tentacle and Check for updates, and Shift+Tab
   back. Expect accessible names in speech and Braille and no keyboard trap.
5. Restart the test reader. The same version must not be announced again.
6. With the network disconnected, choose Check for updates, and separately
   wait for a background check. The background check must stay silent; the
   repository tab must say "(update check failed)".
7. Turn off "Check for tentacle updates automatically", restart, and confirm
   no check runs. Turn it back on.
8. Run Update all with a tentacle in use. It must update and restart it, and
   report one summary. A tentacle installed from a file must be skipped.
9. Press Add repository. Expect the dialog title, then "Repository URL"
   with focus in the field. Tab to Cancel and Add, Shift+Tab back, and use
   Alt+U to return to the field. Type an http URL and press Enter: the error
   must appear in the status field. Reopen: the URL must still be there.
   Correct it and press Add; the repository tab must appear. Press Escape in
   the dialog: nothing is sent and focus returns to Add repository.
10. Record exact speech, Braille, focus and keyboard results for discrepancies.
