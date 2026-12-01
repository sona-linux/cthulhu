package app

import (
	"context"
	"image"
	"image/color"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/ocr"
)

func TestOCRClipboardRefreshKeepsSnapshotAndCursor(t *testing.T) {
	session, keys, capture, engine, output := ocrTestSession(t)
	session.Handle(input.CommandEvent{Command: input.OCRClipboard, Timestamp: 100})
	ocrTestReceive(t, keys.calls)
	ocrTestReceive(t, capture.calls)
	ocrTestReceive(t, engine.calls)
	engine.results <- ocr.Result{Text: "one two", Words: []ocr.Word{{Text: "one", Span: ocr.Span{Start: 0, End: 3}}, {Text: "two", Span: ocr.Span{Start: 4, End: 7}}}}
	ocrTestReceive(t, keys.calls)
	ocrTestReceive(t, output.speech)
	ocrTestReceive(t, output.frames)
	session.Handle(input.CommandEvent{Command: input.OCRNextWord, Timestamp: 101})
	ocrTestReceive(t, output.speech)
	ocrTestReceive(t, output.frames)
	session.Handle(input.CommandEvent{Command: input.OCRRefresh, Timestamp: 102})
	ocrTestReceive(t, engine.calls)
	select {
	case <-capture.calls:
		t.Fatal("clipboard refresh fetched a changed clipboard")
	default:
	}
	engine.results <- ocr.Result{Text: "one three", Words: []ocr.Word{{Text: "one", Span: ocr.Span{Start: 0, End: 3}}, {Text: "three", Span: ocr.Span{Start: 4, End: 9}}}}
	if got := ocrTestReceive(t, output.speech); got.Text != "one three" {
		t.Fatal(got)
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.cursor == nil || session.cursor.Offset() != 4 || session.cursor.Text() != "one three" || session.refreshFailed {
		t.Fatal("refresh lost cursor or snapshot")
	}
}

func TestOCRRefreshRetainsUnchangedSuffixAcrossInsertion(t *testing.T) {
	if got := remapOCROffset("é one", "new é one", 2); got != 6 {
		t.Fatalf("cursor moved to inserted text: %d", got)
	}
	if got := remapOCROffset("é one", "é new one", 2); got != 6 {
		t.Fatalf("cursor missed original suffix: %d", got)
	}
	if got := remapOCROffset("old text", "old", 8); got != 3 {
		t.Fatalf("deleted suffix was not clamped: %d", got)
	}
}

func TestOCRStaleActivationCannotRetireReplacement(t *testing.T) {
	session, keys, _, engine, _ := ocrTestSession(t)
	defer func() { engine.results <- ocr.Result{}; engine.results <- ocr.Result{} }()
	session.Handle(input.CommandEvent{Command: input.OCRWindow, Timestamp: 100})
	ocrTestReceive(t, keys.calls)
	session.mu.Lock()
	old := session.job
	session.mu.Unlock()
	session.Handle(input.CommandEvent{Command: input.OCRDesktop, Timestamp: 101})
	session.mu.Lock()
	current := session.job.generation
	session.mu.Unlock()
	session.activate(ocrActivateRequest{job: old})
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.cancel == nil || session.job.generation != current {
		t.Fatal("late activation retired replacement job")
	}
}

func TestOCRAutoRefreshWaitsForEachJob(t *testing.T) {
	session, keys, capture, engine, output := ocrTestSession(t)
	live := &liveSettings{}
	settings := config.DefaultSettings()
	settings.OCR.AutoRefresh = true
	settings.OCR.RefreshInterval = 500
	live.Store(settings)
	session.live = live
	session.Handle(input.CommandEvent{Command: input.OCRWindow, Timestamp: 100})
	ocrTestReceive(t, keys.calls)
	ocrTestReceive(t, capture.calls)
	ocrTestReceive(t, engine.calls)
	engine.results <- ocr.Result{Text: "ready"}
	ocrTestReceive(t, keys.calls)
	ocrTestReceive(t, output.speech)
	ocrTestReceive(t, output.frames)
	ocrTestReceive(t, capture.calls)
	ocrTestReceive(t, engine.calls)
	select {
	case <-capture.calls:
		t.Fatal("automatic OCR jobs overlapped")
	case <-time.After(600 * time.Millisecond):
	}
	engine.results <- ocr.Result{Text: "ready"}
	ocrTestReceive(t, output.frames)
	ocrTestReceive(t, capture.calls)
	ocrTestReceive(t, engine.calls)
}

type ocrTestClicker struct{ points chan image.Point }

func (clicker *ocrTestClicker) ClickOCR(ctx context.Context, _ uint64, _ image.Rectangle, point image.Point) error {
	clicker.points <- point
	return ctx.Err()
}

type ocrTestConfirmer struct {
	answer bool
	called chan string
}

func (confirm *ocrTestConfirmer) Confirm(_ context.Context, word string) (bool, error) {
	confirm.called <- word
	return confirm.answer, nil
}

func TestOCRActivationChecksTargetPixelsBeforeClick(t *testing.T) {
	for _, test := range []struct {
		name    string
		command input.Command
		change  image.Point
		blocked bool
		scale   int
	}{
		{"object/unchanged", input.OCRObject, image.Pt(-1, -1), false, 1},
		{"object/outside-word", input.OCRObject, image.Pt(0, 0), false, 1},
		{"object/inside-word", input.OCRObject, image.Pt(10, 10), true, 1},
		{"inaccessible-window/unchanged", input.OCRWindow, image.Pt(-1, -1), false, 1},
		{"inaccessible-window/outside-word", input.OCRWindow, image.Pt(0, 0), false, 1},
		{"inaccessible-window/inside-word", input.OCRWindow, image.Pt(29, 19), true, 1},
		{"scaled/outside-word", input.OCRWindow, image.Pt(30, 20), false, 2},
		{"scaled/inside-word", input.OCRWindow, image.Pt(10, 10), true, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			session, keys, capture, engine, output := ocrTestSession(t)
			if test.command == input.OCRWindow {
				session.focus, session.window = atspi.ObjectID{}, atspi.ObjectID{}
				session.geometry, session.interest = nil, nil
			}
			clicker := &ocrTestClicker{points: make(chan image.Point, 1)}
			confirmer := &ocrTestConfirmer{answer: true, called: make(chan string, 1)}
			session.clicker, session.confirmer = clicker, confirmer
			changed := false
			capture.produce = func(ctx context.Context, request ocr.CaptureRequest) (ocr.Capture, error) {
				pixels := image.NewRGBA(image.Rect(0, 0, 100, 50))
				for index := range pixels.Pix {
					pixels.Pix[index] = 20
				}
				if changed && test.change.In(pixels.Bounds()) {
					pixels.SetRGBA(test.change.X, test.change.Y, color.RGBA{R: 30, A: 255})
				}
				bounds := image.Rect(10, 20, 110, 70)
				return ocr.Capture{CaptureHeader: ocr.CaptureHeader{Request: request, RootBounds: image.Rect(0, 0, 200, 200), SourceBounds: bounds, ScreenBounds: bounds, SourceWindow: request.Foreground}, Pixels: pixels,
					Transform: ocr.Transform{ImageContent: image.Rect(0, 0, 100, 50), ScreenBounds: bounds, HasScreenMapping: true}}, ctx.Err()
			}
			session.Handle(input.CommandEvent{Command: test.command, Timestamp: 100})
			ocrTestReceive(t, keys.calls)
			ocrTestReceive(t, capture.calls)
			ocrTestReceive(t, engine.calls)
			engine.results <- ocr.Result{Text: "go", Width: 100 * test.scale, Height: 50 * test.scale, Words: []ocr.Word{{Text: "go", Bounds: image.Rect(10*test.scale, 10*test.scale, 30*test.scale, 20*test.scale), Span: ocr.Span{Start: 0, End: 2}}}}
			ocrTestReceive(t, keys.calls)
			ocrTestReceive(t, output.speech)
			ocrTestReceive(t, output.frames)
			changed = true
			session.Handle(input.CommandEvent{Command: input.OCRActivate, Timestamp: 101})
			if got := ocrTestReceive(t, confirmer.called); got != "go" {
				t.Fatal(got)
			}
			ocrTestReceive(t, capture.calls)
			if test.blocked {
				if got := ocrTestReceive(t, output.speech); got.Text != "OCR source changed; refresh before activation" {
					t.Fatal(got)
				}
				select {
				case <-clicker.points:
					t.Fatal("clicked changed image")
				default:
				}
			} else {
				select {
				case point := <-clicker.points:
					if point != image.Pt(29, 34) {
						t.Fatal(point)
					}
				case <-time.After(3 * time.Second):
					t.Fatal("valid word was not clicked")
				}
			}
		})
	}
}
