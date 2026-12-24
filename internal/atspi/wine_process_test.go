// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/platform/xorg"
	"git.stormux.org/storm/cthulhu/internal/wine/identity"
)

func writeWineProcess(t *testing.T, root string, pid int, executable, environment string) {
	t.Helper()
	path := filepath.Join(root, fmt.Sprint(pid))
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	if executable != "" {
		if err := os.Symlink(executable, filepath.Join(path, "exe")); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(path, "environ"), []byte(environment), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestWinePublisherProcessBoundaries(t *testing.T) {
	const marker = "WINE_ACCESS_BROWSER_PUBLISHER=1\x00"
	for _, test := range []struct {
		name, publisherEnvironment, clientEnvironment, executable, windowID string
		missingPublisher, missingClient, accepted                           bool
	}{
		{name: "matching publisher", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", clientEnvironment: "WINEPREFIX=/prefix\x00", executable: "/usr/bin/wine", windowID: "123", accepted: true},
		{name: "wine64", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", clientEnvironment: "WINEPREFIX=/prefix\x00", executable: "/usr/bin/wine64", windowID: "123", accepted: true},
		{name: "preloader", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", clientEnvironment: "WINEPREFIX=/prefix\x00", executable: "/usr/bin/wine-preloader", windowID: "123", accepted: true},
		{name: "64-bit preloader", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", clientEnvironment: "WINEPREFIX=/prefix\x00", executable: "/usr/bin/wine64-preloader", windowID: "123", accepted: true},
		{name: "missing marker", publisherEnvironment: "WINEPREFIX=/prefix\x00", clientEnvironment: "WINEPREFIX=/prefix\x00", executable: "/usr/bin/wine", windowID: "123"},
		{name: "wrong marker value", publisherEnvironment: "WINE_ACCESS_BROWSER_PUBLISHER=0\x00WINEPREFIX=/prefix\x00", clientEnvironment: "WINEPREFIX=/prefix\x00", executable: "/usr/bin/wine", windowID: "123"},
		{name: "marker on client only", publisherEnvironment: "WINEPREFIX=/prefix\x00", clientEnvironment: marker + "WINEPREFIX=/prefix\x00", executable: "/usr/bin/wine", windowID: "123"},
		{name: "different prefix", publisherEnvironment: marker + "WINEPREFIX=/other\x00", clientEnvironment: "WINEPREFIX=/prefix\x00", executable: "/usr/bin/wine", windowID: "123"},
		{name: "relative prefix", publisherEnvironment: marker + "WINEPREFIX=relative\x00", clientEnvironment: "WINEPREFIX=relative\x00", executable: "/usr/bin/wine", windowID: "123"},
		{name: "missing prefix", publisherEnvironment: marker, executable: "/usr/bin/wine", windowID: "123"},
		{name: "different window", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", clientEnvironment: "WINEPREFIX=/prefix\x00", executable: "/usr/bin/wine", windowID: "124"},
		{name: "missing window", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", clientEnvironment: "WINEPREFIX=/prefix\x00", executable: "/usr/bin/wine"},
		{name: "hex window", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", clientEnvironment: "WINEPREFIX=/prefix\x00", executable: "/usr/bin/wine", windowID: "0x7b"},
		{name: "invalid window", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", clientEnvironment: "WINEPREFIX=/prefix\x00", executable: "/usr/bin/wine", windowID: "invalid"},
		{name: "overflow window", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", clientEnvironment: "WINEPREFIX=/prefix\x00", executable: "/usr/bin/wine", windowID: "4294967419"},
		{name: "non-Wine client", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", clientEnvironment: "WINEPREFIX=/prefix\x00", executable: "/usr/bin/electron", windowID: "123"},
		{name: "wineserver client", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", clientEnvironment: "WINEPREFIX=/prefix\x00", executable: "/usr/bin/wineserver", windowID: "123"},
		{name: "missing executable", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", clientEnvironment: "WINEPREFIX=/prefix\x00", windowID: "123"},
		{name: "publisher exited", clientEnvironment: "WINEPREFIX=/prefix\x00", executable: "/usr/bin/wine", windowID: "123", missingPublisher: true},
		{name: "client exited", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", windowID: "123", missingClient: true},
		{name: "Steam prefix", publisherEnvironment: marker + "WINEPREFIX=/steam/pfx\x00", clientEnvironment: "STEAM_COMPAT_DATA_PATH=/steam\x00", executable: "/usr/bin/wine", windowID: "123", accepted: true},
		{name: "default prefix", publisherEnvironment: marker + "HOME=/home/Username\x00", clientEnvironment: "HOME=/home/Username\x00", executable: "/usr/bin/wine", windowID: "123", accepted: true},
		{name: "different homes", publisherEnvironment: marker + "HOME=/home/Username\x00", clientEnvironment: "HOME=/home/Other\x00", executable: "/usr/bin/wine", windowID: "123"},
		{name: "explicit prefix precedence", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00STEAM_COMPAT_DATA_PATH=/other\x00", clientEnvironment: "WINEPREFIX=/prefix\x00", executable: "/usr/bin/wine", windowID: "123", accepted: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			if !test.missingPublisher {
				writeWineProcess(t, root, 100, "/usr/bin/python3", test.publisherEnvironment)
			}
			if !test.missingClient {
				writeWineProcess(t, root, 200, test.executable, test.clientEnvironment)
			}
			adapter := &Adapter{}
			adapter.foreground.Store(&ForegroundState{Client: xorg.Foreground{Known: true, Window: 123, PID: 200}})
			want := 100
			if test.accepted {
				want = 200
			}
			if got := adapter.wineForegroundProcessID(root, 100, test.windowID); got != want {
				t.Fatalf("mapped PID = %d; want %d", got, want)
			}
		})
	}
}

func TestWinePublisherPrefixSymlinks(t *testing.T) {
	root := t.TempDir()
	prefix := filepath.Join(root, "prefix")
	alias := filepath.Join(root, "alias")
	if err := os.Mkdir(prefix, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(prefix, alias); err != nil {
		t.Fatal(err)
	}
	writeWineProcess(t, root, 100, "/usr/bin/python3", "WINE_ACCESS_BROWSER_PUBLISHER=1\x00WINEPREFIX="+alias+"/../alias\x00")
	writeWineProcess(t, root, 200, "/usr/bin/wine", "WINEPREFIX="+prefix+"\x00")
	adapter := &Adapter{}
	adapter.foreground.Store(&ForegroundState{Client: xorg.Foreground{Known: true, Window: 123, PID: 200}})
	if got := adapter.wineForegroundProcessID(root, 100, "123"); got != 200 {
		t.Fatalf("symlinked prefix PID = %d; want 200", got)
	}
}

func TestWinePublisherProcessIdentity(t *testing.T) {
	root := t.TempDir()
	writeWineProcess(t, root, 100, "/usr/bin/python3", "WINE_ACCESS_BROWSER_PUBLISHER=1\x00WINEPREFIX=/prefix\x00")
	writeWineProcess(t, root, 200, "/usr/bin/wine", "WINEPREFIX=/prefix\x00")
	uid := uint32(os.Getuid())
	for _, test := range []struct {
		name         string
		publisherPID int
		clientPID    int
		uid          uint32
	}{
		{"other user", 100, 200, uid + 1},
		{"same process", 100, 100, uid},
		{"unknown publisher", 0, 200, uid},
		{"negative publisher", -1, 200, uid},
		{"unknown client", 100, 0, uid},
		{"negative client", 100, -1, uid},
	} {
		t.Run(test.name, func(t *testing.T) {
			if identity.BrowserPublisherMatches(root, test.publisherPID, test.clientPID, test.uid) {
				t.Fatal("invalid process identity matched")
			}
		})
	}
}

func TestWinePublisherCacheWindowBoundaries(t *testing.T) {
	root := t.TempDir()
	writeWineProcess(t, root, 100, "/usr/bin/python3", "WINE_ACCESS_BROWSER_PUBLISHER=1\x00WINEPREFIX=/prefix\x00")
	writeWineProcess(t, root, 200, "/usr/bin/wine", "WINEPREFIX=/prefix\x00")
	adapter := &Adapter{}
	adapter.foreground.Store(&ForegroundState{Client: xorg.Foreground{Known: true, Window: 123, PID: 200}})
	if got := adapter.wineForegroundProcessID(root, 100, "123"); got != 200 {
		t.Fatalf("initial mapped PID = %d; want 200", got)
	}
	if got := adapter.wineForegroundProcessID(root, 100, "124"); got != 100 {
		t.Fatalf("another frame borrowed cached match: PID = %d", got)
	}
	// Remove the marker after caching. Reusing this exact pair is cached, but
	// another X11 window must perform its own process comparison.
	if err := os.WriteFile(filepath.Join(root, "100", "environ"), []byte("WINEPREFIX=/prefix\x00"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := adapter.wineForegroundProcessID(root, 100, "123"); got != 200 {
		t.Fatalf("cached mapped PID = %d; want 200", got)
	}
	adapter.foreground.Store(&ForegroundState{Client: xorg.Foreground{Known: true, Window: 124, PID: 200}})
	if got := adapter.wineForegroundProcessID(root, 100, "124"); got != 100 {
		t.Fatalf("another X11 window reused cached match: PID = %d", got)
	}
	// A rejection for the first publisher must not reject a new publisher.
	writeWineProcess(t, root, 300, "/usr/bin/python3", "WINE_ACCESS_BROWSER_PUBLISHER=1\x00WINEPREFIX=/prefix\x00")
	if got := adapter.wineForegroundProcessID(root, 300, "124"); got != 200 {
		t.Fatalf("new publisher mapped PID = %d; want 200", got)
	}
}

func TestWinePublisherMenuPopupBoundaries(t *testing.T) {
	main := NewObjectID(":1.10", "/main")
	popup := NewObjectID(":1.10", "/menu")
	for _, test := range []struct {
		name, environment string
		main, popup       ObjectID
		menu, known       bool
		accepted          bool
	}{
		{"focused menu", "WINE_ACCESS_BROWSER_PUBLISHER=1\x00WINEPREFIX=/prefix\x00", main, popup, true, true, true},
		{"ordinary sibling", "WINE_ACCESS_BROWSER_PUBLISHER=1\x00WINEPREFIX=/prefix\x00", main, popup, false, true, false},
		{"uncorrelated main", "WINE_ACCESS_BROWSER_PUBLISHER=1\x00WINEPREFIX=/prefix\x00", ObjectID{}, popup, true, true, false},
		{"different provider", "WINE_ACCESS_BROWSER_PUBLISHER=1\x00WINEPREFIX=/prefix\x00", main, NewObjectID(":1.11", "/menu"), true, true, false},
		{"unknown foreground", "WINE_ACCESS_BROWSER_PUBLISHER=1\x00WINEPREFIX=/prefix\x00", main, popup, true, false, false},
		{"missing marker", "WINEPREFIX=/prefix\x00", main, popup, true, true, false},
		{"other prefix", "WINE_ACCESS_BROWSER_PUBLISHER=1\x00WINEPREFIX=/other\x00", main, popup, true, true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			writeWineProcess(t, root, 100, "/usr/bin/publisher", test.environment)
			writeWineProcess(t, root, 200, "/usr/bin/wine", "WINEPREFIX=/prefix\x00")
			adapter := &Adapter{foregroundWindow: test.main}
			adapter.foreground.Store(&ForegroundState{Client: xorg.Foreground{Known: test.known, Window: 123, PID: 200}})
			want := 100
			if test.accepted {
				want = 200
			}
			if got := adapter.wineMenuPopupProcessID(root, 100, test.popup, test.menu); got != want {
				t.Fatalf("menu PID = %d; want %d", got, want)
			}
			if got := adapter.wineForegroundProcessID(root, 100, "124"); got != 100 {
				t.Fatalf("sibling frame borrowed menu ownership: PID = %d", got)
			}
		})
	}
}

func TestWineVirtualDesktopFrameBoundaries(t *testing.T) {
	const marker = "WINE_ACCESS_BROWSER_PUBLISHER=1\x00"
	for _, test := range []struct {
		name, publisherEnvironment, windowID, desktopID string
		clientWindow                                    uint64
		want                                            wineFrameRelation
	}{
		{name: "own window", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", windowID: "123", desktopID: "500", clientWindow: 123, want: wineFrameWindow},
		{name: "inside foreground desktop", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", windowID: "124", desktopID: "123", clientWindow: 123, want: wineFrameDesktop},
		{name: "desktop without window attribute", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", desktopID: "123", clientWindow: 123, want: wineFrameDesktop},
		{name: "another desktop", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", windowID: "124", desktopID: "125", clientWindow: 123},
		{name: "no virtual desktop", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", windowID: "124", clientWindow: 123},
		{name: "no attributes", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", clientWindow: 123},
		{name: "desktop missing marker", publisherEnvironment: "WINEPREFIX=/prefix\x00", windowID: "124", desktopID: "123", clientWindow: 123},
		{name: "desktop from another prefix", publisherEnvironment: marker + "WINEPREFIX=/other\x00", windowID: "124", desktopID: "123", clientWindow: 123},
		{name: "hex desktop", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", windowID: "124", desktopID: "0x7b", clientWindow: 123},
		{name: "invalid desktop", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", windowID: "124", desktopID: "invalid", clientWindow: 123},
		{name: "overflow desktop", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", windowID: "124", desktopID: "4294967419", clientWindow: 123},
		{name: "zero desktop without foreground window", publisherEnvironment: marker + "WINEPREFIX=/prefix\x00", windowID: "124", desktopID: "0", clientWindow: 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			writeWineProcess(t, root, 100, "/usr/bin/python3", test.publisherEnvironment)
			writeWineProcess(t, root, 200, "/usr/bin/wine", "WINEPREFIX=/prefix\x00")
			adapter := &Adapter{}
			adapter.foreground.Store(&ForegroundState{Client: xorg.Foreground{Known: true, Window: test.clientWindow, PID: 200}})
			if got := adapter.wineFrame(root, 100, test.windowID, test.desktopID); got != test.want {
				t.Fatalf("relation = %d; want %d", got, test.want)
			}
			want := 100
			if test.want != wineFrameUnrelated {
				want = 200
			}
			if got, nested := adapter.wineFrameCorrelation(root, 100, test.windowID, test.desktopID); got != want || nested != (test.want == wineFrameDesktop) {
				t.Fatalf("mapped PID = %d, nested = %t; want PID %d, nested %t", got, nested, want, test.want == wineFrameDesktop)
			}
		})
	}
}

// The desktop attribute must not widen the existing own-window mapping,
// which callers without a desktop ID still use.
func TestWineForegroundProcessIgnoresDesktop(t *testing.T) {
	root := t.TempDir()
	writeWineProcess(t, root, 100, "/usr/bin/python3", "WINE_ACCESS_BROWSER_PUBLISHER=1\x00WINEPREFIX=/prefix\x00")
	writeWineProcess(t, root, 200, "/usr/bin/wine", "WINEPREFIX=/prefix\x00")
	adapter := &Adapter{}
	adapter.foreground.Store(&ForegroundState{Client: xorg.Foreground{Known: true, Window: 123, PID: 200}})
	if got := adapter.wineForegroundProcessID(root, 100, "124"); got != 100 {
		t.Fatalf("frame outside the foreground mapped to PID %d", got)
	}
}

func TestNestedWindowMatchesDesktopBounds(t *testing.T) {
	desktop := xorg.Foreground{Known: true, Window: 123, PID: 200, X: 100, Y: 50, Width: 1024, Height: 768}
	for _, test := range []struct {
		name   string
		client xorg.Foreground
		bounds Rectangle
		want   bool
	}{
		{"inside", desktop, Rectangle{X: 200, Y: 100, Width: 640, Height: 480}, true},
		{"whole desktop", desktop, Rectangle{X: 100, Y: 50, Width: 1024, Height: 768}, true},
		{"past the edges", desktop, Rectangle{X: 92, Y: 42, Width: 1040, Height: 784}, true},
		{"overlapping right edge", desktop, Rectangle{X: 1000, Y: 100, Width: 400, Height: 300}, true},
		{"left of desktop", desktop, Rectangle{X: 0, Y: 100, Width: 100, Height: 300}, false},
		{"below desktop", desktop, Rectangle{X: 200, Y: 818, Width: 300, Height: 200}, false},
		{"invalid bounds", desktop, Rectangle{X: 200, Y: 100, Width: 0, Height: 480}, false},
		{"unknown desktop size", xorg.Foreground{Known: true, Window: 123, PID: 200, X: 100, Y: 50}, Rectangle{X: 200, Y: 100, Width: 640, Height: 480}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := nestedWindowMatches(test.client, test.bounds); got != test.want {
				t.Fatalf("nested match = %v; want %v", got, test.want)
			}
		})
	}
}
