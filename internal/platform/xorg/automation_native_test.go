package xorg

import (
	"bufio"
	"context"
	"encoding/json"
	"image"
	"os"
	"os/exec"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/tentaclewire"
)

func TestNativeApplicationAutomation(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_X11") != "1" {
		t.Skip("private X11 required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	fixture := exec.CommandContext(ctx, "/usr/bin/python3", "-u", "../../../tests/application_fixture.py")
	in, _ := fixture.StdinPipe()
	out, _ := fixture.StdoutPipe()
	fixture.Stderr = os.Stderr
	if err := fixture.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { in.Close(); fixture.Wait() }()
	scanner := bufio.NewScanner(out)
	if !scanner.Scan() {
		t.Fatal("fixture startup")
	}
	var info struct{ Window uint64 }
	if err := json.Unmarshal(scanner.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	listener := NewCommands([]string{"Insert"}, 0)
	if _, err := listener.ApplicationWindow("other"); err == nil {
		t.Fatal("matched other class")
	}
	bounds := image.Rect(20, 20, 260, 160)
	window, err := listener.ApplicationWindow("example-app")
	if err != nil || window != info.Window {
		t.Fatalf("window %d: %v", window, err)
	}
	act := func(a tentaclewire.AutomationAction) {
		t.Helper()
		if err := listener.AutomationAction(ctx, window, "example-app", bounds, a); err != nil {
			t.Fatal(err)
		}
	}
	stamp, err := listener.AutomationTimestamp(ctx, window, "example-app")
	if err != nil || stamp == 0 {
		t.Fatalf("timestamp %d: %v", stamp, err)
	}
	act(tentaclewire.AutomationAction{Kind: "move", X: 5000, Y: 5000})
	act(tentaclewire.AutomationAction{Kind: "click", Button: 3, Modifier: "shift"})
	if err := listener.AutomationAction(ctx, window+1, "example-app", bounds, tentaclewire.AutomationAction{Kind: "click", Button: 1}); err == nil {
		t.Fatal("clicked wrong window")
	}
	actualBounds, err := listener.ApplicationBounds("example-app", window)
	if err != nil || actualBounds != bounds {
		t.Fatalf("client bounds %v: %v", actualBounds, err)
	}
	if err := listener.AutomationAction(ctx, window, "example-app", bounds.Add(image.Pt(1, 0)), tentaclewire.AutomationAction{Kind: "click", Button: 1}); err == nil {
		t.Fatal("clicked after geometry mismatch")
	}

	in.Write([]byte("events\n"))
	if !scanner.Scan() {
		t.Fatal("events missing")
	}
	var result struct {
		Events []struct {
			Pressed             bool
			Button, X, Y, State int
		}
		Mask int
	}
	if err := json.Unmarshal(scanner.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Events) != 2 || result.Events[0].Button != 3 || result.Events[0].X != 140 || result.Events[0].Y != 90 || result.Events[0].State&1 == 0 || result.Mask&0x700 != 0 {
		t.Fatalf("events %+v", result)
	}
	actionCtx, stopAction := context.WithCancel(ctx)
	completed := make(chan error, 1)
	go func() {
		completed <- listener.AutomationAction(actionCtx, window, "example-app", bounds, tentaclewire.AutomationAction{Kind: "drag", X: 7500, Y: 7500, Milliseconds: 150})
	}()
	in.Write([]byte("wait-press\n"))
	if !scanner.Scan() {
		t.Fatal("drag press missing")
	}
	stopAction()
	if err := <-completed; err == nil {
		t.Fatal("cancelled drag completed")
	}
	in.Write([]byte("events\n"))
	if !scanner.Scan() {
		t.Fatal("cleanup events missing")
	}
	var cleanup struct {
		Mask    int
		Pointer []int
	}
	if err := json.Unmarshal(scanner.Bytes(), &cleanup); err != nil {
		t.Fatal(err)
	}
	if cleanup.Mask&0x700 != 0 || len(cleanup.Pointer) != 2 || cleanup.Pointer[0] != 140 || cleanup.Pointer[1] != 90 {
		t.Fatalf("cancel did not stop drag: %+v", cleanup)
	}
	listener.secure.Store(true)
	if err := listener.AutomationAction(ctx, window, "example-app", bounds, tentaclewire.AutomationAction{Kind: "move"}); err == nil {
		t.Fatal("secure input accepted")
	}
}
