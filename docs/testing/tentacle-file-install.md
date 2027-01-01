# Tentacle file installation verification

Preferences, Tentacles, Install from file opens a file chooser for a `.tar.gz`
or `.tgz` Tentacle package. Preferences unpacks a private copy, checks it like
a download, and shows the permission review with the package SHA-256. The
request carries that digest. The reader copies the file again while hashing
it, refuses any other bytes, and installs through the ordinary package path.

A file package has no repository. Its ID is derived from the manifest ID
alone, so it never collides with a repository copy. One tentacle has one
source: the reader refuses a file install when a repository copy exists, and
the reverse, both before preparing the package and again at commit time.
Installing a file over an earlier file copy replaces it, keeps its enabled
state and revokes any remote access consent first.

Automated checks:

```sh
go test ./internal/tentacle ./internal/preferences -count=1
dbus-run-session -- go test ./internal/app -run 'TestFilePackage|TestRepositoryPackage' -count=1
go build -o /tmp/cthulhu-file-install-check ./cmd/cthulhu
CTHULHU_BINARY=/tmp/cthulhu-file-install-check CTHULHU_PREFS_TENTACLES_ONLY=1 python3 tests/native_preferences.py
```

The GTK harness builds a fixture package, checks Tab and Shift+Tab around the
button, types the path in the file chooser, reads the review, cancels once,
then checks the exact install request. It installs nothing.

For live acceptance, keep a way back to the installed reader:

1. Build a package, for example with `python3 tools/package.py --tentacle
   hello-world --architecture amd64` in cthulhu-tentacles.
2. Open Preferences, Tentacles. Tab to Install from file and Shift+Tab back.
   Expect the button name in speech and Braille.
3. Activate it, type the package path in the file chooser and choose Open.
   Read the whole review: name, version, file name, permissions, the note that
   the package is not updated automatically, and the SHA-256. Choose Cancel and
   confirm nothing was installed.
4. Install again and choose Install and enable. Expect "Installed from file"
   in the table, and the Tentacle's shortcut to work.
5. Install the same file again. Expect a Replace review with current and new
   capabilities; the Tentacle stays enabled. The Update button on that row
   must be unavailable, and Update all must skip it.
6. With a repository copy of the same Tentacle installed, expect a file
   install to be refused until that copy is removed, and the reverse.
