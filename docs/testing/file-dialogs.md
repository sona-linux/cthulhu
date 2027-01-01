# Browser file dialogs

Chromium browsers ask the desktop portal for upload and download dialogs. The
dialog then belongs to `xdg-desktop-portal-gtk`, not to the browser. Without a
portal the browser opens its own GTK dialog.

## Automated check

```sh
CTHULHU_BINARY=/tmp/cthulhu-dialogs python3 tests/native_file_chooser.py
```

Name `portal` or `gtk` to run one kind. `CTHULHU_BROWSER` selects the browser,
and `CTHULHU_FILE_CHOOSER_LOG=PREFIX` keeps the logs. The test uses private X,
D-Bus and accessibility sessions. It opens, cancels and accepts the upload
dialog, moves through its files and buttons, types a path, and saves a
download, checking the speech of each step and the program owning each dialog.

## When only the dialogs are silent

`xdg-desktop-portal-gtk` connects to the accessibility bus once, when it starts.
If that bus was missing then, or has been restarted since, its dialogs stay
invisible to every screen reader while the browser itself still reads. Its log
says "Couldn't connect to accessibility bus". End the process; the next dialog
starts a new one. With systemd: `systemctl --user restart xdg-desktop-portal-gtk`.
