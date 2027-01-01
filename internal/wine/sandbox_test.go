// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package wine

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func symlink(t *testing.T, target, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

func TestPathInSandboxFollowsLinksInsideIt(t *testing.T) {
	files := t.TempDir()
	loader := filepath.Join(files, "app", "real", "wine")
	if err := os.MkdirAll(filepath.Dir(loader), 0700); err != nil {
		t.Fatal(err)
	}
	writeHelperFile(t, loader, "")
	symlink(t, "/app/real", filepath.Join(files, "app", "bin"))
	symlink(t, "../../../../app/real", filepath.Join(files, "app", "up"))
	symlink(t, "/loop", filepath.Join(files, "loop"))
	for _, path := range []string{"/app/bin/wine", "/app/up/wine", "/app/bin/../real/wine"} {
		if got := pathInSandbox(files, path); got != loader {
			t.Errorf("%s = %q, want %q", path, got, loader)
		}
	}
	if got := pathInSandbox(files, "/loop/wine"); got != "" {
		t.Errorf("endless link = %q", got)
	}
	if got := pathInSandbox("", "/usr/bin/wine"); got != "/usr/bin/wine" {
		t.Errorf("host path = %q", got)
	}
}

func TestSandboxedProgramsStartThroughLauncher(t *testing.T) {
	root := t.TempDir()
	procRoot := filepath.Join(root, "proc")
	symlink(t, "pid:[1]", filepath.Join(procRoot, "self", "ns", "pid"))
	for pid, name := range map[int]string{201: "first", 202: "second"} {
		files := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Join(files, "app", "bin"), 0700); err != nil {
			t.Fatal(err)
		}
		writeHelperFile(t, filepath.Join(files, "app", "bin", "wine"), "")
		process := filepath.Join(procRoot, strconv.Itoa(pid))
		symlink(t, "pid:["+name+"]", filepath.Join(process, "ns", "pid"))
		symlink(t, files, filepath.Join(process, "root"))
		symlink(t, "/app/bin/wine", filepath.Join(process, "exe"))
		environment := "WINEPREFIX=/var/data/wine\x00WINELOADER=/app/bin/wine\x00WINEFSYNC=1\x00" +
			"PRESSURE_VESSEL_RUNTIME=sniper\x00XDG_RUNTIME_DIR=/run/inside\x00"
		if err := os.WriteFile(filepath.Join(process, "environ"), []byte(environment), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(process, "cmdline"), []byte("C:\\app\\game.exe\x00"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	discovered := discover(procRoot, uint32(os.Getuid()), "")
	if len(discovered) != 2 {
		t.Fatalf("the same path in two sandboxes is two prefixes: %+v", discovered)
	}
	source := discovered["/var/data/wine in pid:[first]"]
	if source.path != "/var/data/wine" || source.loader != "/app/bin/wine" || source.sandboxPID != 201 {
		t.Fatalf("sandboxed prefix = %+v", source)
	}

	output := filepath.Join(root, "launch")
	writeHelperFile(t, filepath.Join(root, sandboxLauncher),
		"#!/bin/sh\n{ printf '%s\\n' \"$@\"; env; } > \"$TEST_WINE_ENV\"\n")
	t.Setenv("TEST_WINE_ENV", output)
	t.Setenv("XDG_RUNTIME_DIR", "/run/reader")
	manager := New(nil)
	manager.helper = filepath.Join(root, "wine-access.exe")
	child := &process{}
	if err := manager.launch(child, source, time.Now(), Settings{ControllerOnly: true}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-child.done:
	case <-time.After(3 * time.Second):
		stop(child)
		t.Fatal("launcher did not exit")
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	launched := "\n" + string(data)
	if want := "\n--pid\n201\n" + manager.helper + "\n--no-dialog-reader\n"; !strings.HasPrefix(launched, want) {
		t.Errorf("arguments = %q, want %q", launched, want)
	}
	for _, want := range []string{"WINEPREFIX=/var/data/wine", "WINELOADER=/app/bin/wine", "WINEFSYNC=1", "XDG_RUNTIME_DIR=/run/reader"} {
		if !strings.Contains(launched, "\n"+want+"\n") {
			t.Errorf("missing %q", want)
		}
	}
}

func TestSameDisplay(t *testing.T) {
	for _, test := range []struct {
		theirs, ours string
		same         bool
	}{
		{":0", ":0", true}, {":0", ":0.0", true}, {"unix:0.0", ":0", true}, {"localhost:0", ":0", true},
		{"", ":0", true}, {":0", "", true}, {":1", ":0", false}, {"remote:0", ":0", false},
	} {
		if got := sameDisplay("", test.theirs, test.ours); got != test.same {
			t.Errorf("%q on %q = %v", test.theirs, test.ours, got)
		}
	}
	// The same socket under another number in a sandbox.
	root := t.TempDir()
	previous := x11Sockets
	x11Sockets = filepath.Join(root, "sockets")
	t.Cleanup(func() { x11Sockets = previous })
	inside := filepath.Join(root, "sandbox", x11Sockets)
	for _, directory := range []string{x11Sockets, inside} {
		if err := os.MkdirAll(directory, 0700); err != nil {
			t.Fatal(err)
		}
	}
	writeHelperFile(t, filepath.Join(x11Sockets, "X0"), "")
	writeHelperFile(t, filepath.Join(inside, "X98"), "")
	if err := os.Link(filepath.Join(x11Sockets, "X0"), filepath.Join(inside, "X99")); err != nil {
		t.Fatal(err)
	}
	files := filepath.Join(root, "sandbox")
	if !sameDisplay(files, ":99.0", ":0") || sameDisplay(files, ":98", ":0") || sameDisplay(files, ":97", ":0") {
		t.Error("a sandbox's display was not matched by its socket")
	}
}

func TestDiscoverLeavesOtherDisplaysAlone(t *testing.T) {
	root := t.TempDir()
	for pid, display := range map[string]string{"301": ":0", "302": ":99"} {
		process := filepath.Join(root, pid)
		symlink(t, "/opt/wine", filepath.Join(process, "exe"))
		if err := os.WriteFile(filepath.Join(process, "environ"), []byte("WINEPREFIX=/p/"+pid+"\x00DISPLAY="+display+"\x00"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(process, "cmdline"), []byte("game.exe\x00"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	got := discover(root, uint32(os.Getuid()), ":0")
	if len(got) != 1 || got["/p/301"].path == "" {
		t.Fatalf("discovered = %+v", got)
	}
}
