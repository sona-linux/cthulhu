// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package wine

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// sandboxLauncher is installed beside the helper. It starts the helper inside
// a running program's sandbox and connects it to this reader's buses.
const sandboxLauncher = "wine-access-sandbox"

// x11Sockets is a variable for tests.
var x11Sockets = "/tmp/.X11-unix"

func sandboxCommand(helper string, pid int, arguments []string) *exec.Cmd {
	launcher := filepath.Join(filepath.Dir(helper), sandboxLauncher)
	return exec.Command(launcher, append([]string{"--pid", strconv.Itoa(pid), helper}, arguments...)...)
}

// sandbox returns the process namespace and file tree of a program that runs
// in a sandbox with its own processes, as every Flatpak application does, or
// empty strings. Its paths, process IDs and Wine server socket mean nothing
// outside, unlike those of Steam's own pressure-vessel container.
func sandbox(procRoot, pid string) (namespace, files string) {
	ours, err := os.Readlink(filepath.Join(procRoot, "self", "ns", "pid"))
	if err != nil {
		return "", ""
	}
	theirs, err := os.Readlink(filepath.Join(procRoot, pid, "ns", "pid"))
	if err != nil || theirs == ours {
		return "", ""
	}
	return theirs, filepath.Join(procRoot, pid, "root")
}

// pathInSandbox returns where a sandbox's absolute path is on the host, or an
// empty string. Links are followed inside the sandbox: opening the path below
// /proc/PID/root would follow absolute ones on the host.
func pathInSandbox(files, path string) string {
	if files == "" || path == "" {
		return path
	}
	separator := string(filepath.Separator)
	remaining := strings.Split(path, separator)
	var resolved []string
	for range 256 {
		if len(remaining) == 0 {
			return filepath.Join(files, filepath.Join(resolved...))
		}
		part := remaining[0]
		remaining = remaining[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			resolved = resolved[:max(len(resolved)-1, 0)]
			continue
		}
		resolved = append(resolved, part)
		target, err := os.Readlink(filepath.Join(files, filepath.Join(resolved...)))
		if err != nil {
			continue
		}
		resolved = resolved[:len(resolved)-1]
		if filepath.IsAbs(target) {
			resolved = nil
		}
		remaining = append(strings.Split(target, separator), remaining...)
	}
	return ""
}

// displayName drops the parts of an X display that name no other display.
func displayName(display string) string {
	host, number, found := strings.Cut(display, ":")
	if !found {
		return display
	}
	if host == "unix" || host == "localhost" {
		host = ""
	}
	number, _, _ = strings.Cut(number, ".")
	return host + ":" + number
}

// sameDisplay reports whether a program is on the reader's display. A sandbox
// may give the display another number, so there the socket decides. An unknown
// display is not a reason to leave a program unread.
func sameDisplay(files, theirs, ours string) bool {
	theirs, ours = displayName(theirs), displayName(ours)
	if theirs == "" || ours == "" || theirs == ours {
		return true
	}
	if files == "" {
		return false
	}
	socket := func(root, display string) (os.FileInfo, error) {
		return os.Stat(filepath.Join(root, x11Sockets, "X"+display[strings.LastIndex(display, ":")+1:]))
	}
	inside, err := socket(files, theirs)
	if err != nil {
		return false
	}
	outside, err := socket("/", ours)
	return err == nil && os.SameFile(inside, outside)
}
