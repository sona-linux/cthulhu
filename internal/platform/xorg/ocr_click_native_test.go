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
)

func TestNativeOCRClickReleasesButtonAndRestoresPointer(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_OCR_CLICK") != "1" {
		t.Skip("requires private Xorg display")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	fixture := exec.CommandContext(ctx, "/usr/bin/python3", "-u", "../../../tests/ocr_click_fixture.py")
	input, err := fixture.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := fixture.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	fixture.Stderr = os.Stderr
	if err := fixture.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { input.Close(); fixture.Wait() }()
	scanner := bufio.NewScanner(output)
	if !scanner.Scan() {
		t.Fatal("fixture did not start")
	}
	var source struct {
		Window        uint64
		Width, Height int
		Pointer       []int
	}
	if err := json.Unmarshal(scanner.Bytes(), &source); err != nil {
		t.Fatal(err)
	}
	listener := &CommandListener{}
	root := image.Rect(0, 0, source.Width, source.Height)
	listener.secure.Store(true)
	if err := listener.ClickOCR(ctx, source.Window, root, image.Pt(60, 60)); err == nil {
		t.Fatal("clicked during secure input")
	}
	listener.secure.Store(false)
	if err := listener.ClickOCR(ctx, source.Window+1, root, image.Pt(60, 60)); err == nil {
		t.Fatal("clicked wrong foreground")
	}
	if err := listener.ClickOCR(ctx, source.Window, root, image.Pt(60, 60)); err != nil {
		t.Fatal(err)
	}
	if _, err := input.Write([]byte("events\n")); err != nil {
		t.Fatal(err)
	}
	if !scanner.Scan() {
		t.Fatal("fixture did not report events")
	}
	var result struct {
		Events []struct {
			Pressed      bool
			Button, X, Y int
		}
		Pointer []int
	}
	if err := json.Unmarshal(scanner.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Events) != 2 || !result.Events[0].Pressed || result.Events[1].Pressed ||
		result.Events[0].Button != 1 || result.Events[1].Button != 1 ||
		result.Events[0].X != 60 || result.Events[0].Y != 60 || result.Events[1].X != 60 || result.Events[1].Y != 60 {
		t.Fatalf("click events: %+v", result.Events)
	}
	if len(result.Pointer) != 2 || len(source.Pointer) != 2 || result.Pointer[0] != source.Pointer[0] || result.Pointer[1] != source.Pointer[1] {
		t.Fatalf("pointer not restored: %+v", result.Pointer)
	}
}
