package xorg

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A client window without _NET_WM_PID sends the lookup to the XRes fallback.
// That fallback used to take the X11 guard while the lookup already held it.
// The guard is not recursive, so the lookup hung and every other X11 reader in
// the process hung behind it, silencing the screen reader.
func TestNativeWindowLocatorFallbackReleasesGuard(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_X11") != "1" {
		t.Skip("requires isolated X11 display")
	}
	for _, tool := range []string{"xterm", "xdotool", "xprop"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("requires %s", tool)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client := exec.CommandContext(ctx, "xterm", "-T", "Touch fixture", "-geometry", "40x10+100+100", "-class", "CthulhuTouchFixture")
	if err := client.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Process.Kill(); _ = client.Wait() }()
	out, err := exec.CommandContext(ctx, "xdotool", "search", "--sync", "--class", "CthulhuTouchFixture").Output()
	if err != nil {
		t.Fatalf("fixture window: %v", err)
	}
	window := strings.Fields(string(out))[0]
	if err := exec.CommandContext(ctx, "xprop", "-id", window, "-remove", "_NET_WM_PID").Run(); err != nil {
		t.Fatalf("remove _NET_WM_PID: %v", err)
	}

	locator := OpenWindowLocator()
	if locator == nil {
		t.Fatal("window locator unavailable")
	}
	defer locator.Close()
	pointer := OpenPointerReader()
	if pointer == nil {
		t.Fatal("pointer reader unavailable")
	}
	defer pointer.Close()

	type result struct {
		pid   int
		title string
	}
	done := make(chan result, 1)
	go func() {
		pid, window := locator.WindowAt(140, 130)
		title := locator.WindowTitle(window)
		// Another guarded reader must still get the guard afterwards.
		pointer.Read()
		done <- result{pid, title}
	}()
	select {
	case got := <-done:
		if locator.xres != 0 && got.pid != client.Process.Pid {
			t.Fatalf("XRes fallback found pid %d, want xterm %d", got.pid, client.Process.Pid)
		}
		if got.title == "" {
			t.Fatal("the window under the point has no title; the nearest titled ancestor was not found")
		}
		t.Logf("xres=%d pid=%s title=%q", locator.xres, strconv.Itoa(got.pid), got.title)
	case <-time.After(3 * time.Second):
		t.Fatal("window lookup left the X11 guard held")
	}
}

func TestNativeTouchKeyPreservesHeldKeys(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_X11") != "1" {
		t.Skip("requires isolated X11 display")
	}
	target, err := openRemoteKeyTarget()
	if err != nil {
		t.Fatal(err)
	}
	defer target.close()
	locator := OpenWindowLocator()
	if locator == nil {
		t.Fatal("no locator")
	}
	defer locator.Close()
	for _, name := range []string{"Shift_L", "Shift_R", "Tab"} {
		code, err := target.backend.Resolve(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := target.backend.Set(code, true); err != nil {
			t.Fatal(err)
		}
		ok := locator.Key(KeyTab, true)
		held, err := target.backend.Held(code)
		target.backend.Set(code, false)
		if err != nil || !held {
			t.Fatalf("touch released held %s: %v", name, err)
		}
		if ok == (name == "Tab") {
			t.Fatalf("key result for held %s = %v", name, ok)
		}
	}
}
