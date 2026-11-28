package app

import (
	"context"
	"errors"
	"image"
	"reflect"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/ocr"
	"git.stormux.org/storm/cthulhu/internal/tentaclewire"
)

type automationRecorder struct {
	window      uint64
	calls       []string
	changeAfter string
	onRelease   func()
	onRoute     func()
	bounds      image.Rectangle
	resizeAfter string
}

func (r *automationRecorder) AutomationTimestamp(context.Context, uint64, string) (uint32, error) {
	return 200, nil
}
func (r *automationRecorder) ApplicationWindow(_ string) (uint64, error) {
	if r.window == 0 {
		return 0, errors.New("lost focus")
	}
	return r.window, nil
}
func (r *automationRecorder) SetOCRReview(_ context.Context, _ bool) error {
	r.calls = append(r.calls, "release")
	if r.onRelease != nil {
		r.onRelease()
	}
	return nil
}
func (r *automationRecorder) AutomationAction(_ context.Context, _ uint64, _ string, _ image.Rectangle, a tentaclewire.AutomationAction) error {
	r.calls = append(r.calls, a.Kind)
	if a.Kind == r.resizeAfter {
		r.bounds = image.Rect(0, 0, 960, 540)
	}
	if a.Kind == r.changeAfter {
		r.window = 0
	}
	return nil
}
func (r *automationRecorder) MoveAutomationPointer(_ context.Context, _ uint64, _ string, _ image.Rectangle, _ image.Point) error {
	r.calls = append(r.calls, "route")
	if r.onRoute != nil {
		r.onRoute()
	}
	return nil
}

func TestTentacleAutomationFocusAndOrder(t *testing.T) {
	sequence := tentaclewire.Automation{Actions: []tentaclewire.AutomationAction{{Kind: "move", X: 5000, Y: 5000}, {Kind: "click", Button: 3, Modifier: "shift"}, {Kind: "move", X: 10000}}}
	for _, lost := range []bool{false, true} {
		r := &automationRecorder{window: 42}
		if lost {
			r.changeAfter = "click"
		}
		runtime := &tentacleRuntime{automation: r, output: &tentacleOutput{gate: newFocusGate(nil)}}
		err := runtime.runAutomation(context.Background(), tentacleCommand{automationAllowed: true, application: "ck3", window: 42}, sequence)
		want := []string{"release", "move", "click", "move"}
		if lost {
			want = want[:3]
		}
		if !reflect.DeepEqual(r.calls, want) || ((err != nil) != lost) {
			t.Fatalf("lost=%v calls=%v err=%v", lost, r.calls, err)
		}
	}
}
func TestTentacleAutomationRequiresApplicationAndCancellation(t *testing.T) {
	for _, cancelled := range []bool{false, true} {
		r := &automationRecorder{window: 42}
		runtime := &tentacleRuntime{automation: r, output: &tentacleOutput{gate: newFocusGate(nil)}}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		command := tentacleCommand{automationAllowed: true, window: 42}
		if cancelled {
			command.application = "ck3"
			cancel()
		}
		if err := runtime.runAutomation(ctx, command, tentaclewire.Automation{Actions: []tentaclewire.AutomationAction{{Kind: "click", Button: 1}}}); err == nil {
			t.Fatal("accepted unavailable automation")
		}
		if len(r.calls) != 0 {
			t.Fatalf("side effects: %v", r.calls)
		}
	}
}

func TestOCRAutomationTargetRejectsMissingResult(t *testing.T) {
	session, _, _, _, _ := ocrTestSession(t)
	if _, err := session.AutomationTarget(context.Background(), 42); err == nil {
		t.Fatal("routed without OCR result")
	}
	if err := session.ScanAutomation(99, 0); err == nil {
		t.Fatal("scanned wrong window")
	}
}

func TestOCRAutomationTargetChecksPixelsAndMapping(t *testing.T) {
	for _, mode := range []string{"current", "stale", "outside", "release", "release-outside", "hover", "dispatch"} {
		t.Run(mode, func(t *testing.T) {
			session, keys, capture, engine, output := ocrTestSession(t)
			paint := byte(20)
			capture.produce = func(ctx context.Context, request ocr.CaptureRequest) (ocr.Capture, error) {
				pixels := image.NewRGBA(image.Rect(0, 0, 100, 50))
				point := image.Pt(10, 10)
				if mode == "outside" || mode == "release-outside" {
					point = image.Pt(0, 0)
				}
				pixels.Pix[pixels.PixOffset(point.X, point.Y)] = paint
				bounds := image.Rect(10, 20, 110, 70)
				return ocr.Capture{CaptureHeader: ocr.CaptureHeader{Request: request, RootBounds: image.Rect(0, 0, 200, 200), SourceBounds: bounds, ScreenBounds: bounds, SourceWindow: request.Foreground}, Pixels: pixels, Transform: ocr.Transform{ImageContent: pixels.Bounds(), ScreenBounds: bounds, HasScreenMapping: true}}, ctx.Err()
			}
			session.Handle(input.CommandEvent{Command: input.OCRWindow, Timestamp: 100})
			ocrTestReceive(t, keys.calls)
			ocrTestReceive(t, capture.calls)
			ocrTestReceive(t, engine.calls)
			engine.results <- ocr.Result{Text: "go", Width: 100, Height: 50, Words: []ocr.Word{{Text: "go", Bounds: image.Rect(10, 10, 30, 20), Span: ocr.Span{Start: 0, End: 2}}}}
			ocrTestReceive(t, keys.calls)
			ocrTestReceive(t, output.speech)
			ocrTestReceive(t, output.frames)
			if mode == "stale" || mode == "outside" {
				paint = 30
			}
			point, err := session.AutomationTarget(context.Background(), 42)

			if mode == "release" || mode == "release-outside" || mode == "hover" || mode == "dispatch" {
				backend := &automationRecorder{window: 42}
				if mode == "dispatch" {
					session.tentacleBindings = func() []input.BindingOverride {
						return []input.BindingOverride{{Layout: input.DesktopKeyboardLayout, Scope: "global", Application: "ck3", Command: "tentacle/ck3/quick-left", Keys: []string{"/"}}}
					}
					session.applicationWindow = backend.ApplicationWindow
					session.Input(input.Event{Name: "slash", Pressed: true, Timestamp: 101})
					if session.Handle(input.CommandEvent{Command: "tentacle/ck3/quick-left", Timestamp: 101}) {
						t.Fatal("OCR swallowed the application command")
					}
				}
				if mode == "release" || mode == "release-outside" {
					backend.onRelease = func() { paint = 30 }
				} else if mode == "hover" {
					backend.onRoute = func() { paint = 30 }
				}
				runtime := &tentacleRuntime{automation: backend, ocr: session, output: &tentacleOutput{gate: newFocusGate(nil)}}
				err := runtime.runAutomation(context.Background(), tentacleCommand{automationAllowed: true, application: "ck3", window: 42}, tentaclewire.Automation{Actions: []tentaclewire.AutomationAction{{Kind: "ocr-route"}, {Kind: "click", Button: 1}}})
				want := []string{"release"}
				if mode == "release-outside" || mode == "hover" || mode == "dispatch" {
					want = append(want, "route", "click")
				}
				if (err != nil) != (mode == "release") || !reflect.DeepEqual(backend.calls, want) {
					t.Fatalf("%s: calls=%v err=%v", mode, backend.calls, err)
				}
			}
			if mode == "stale" {
				if err == nil {
					t.Fatal("stale pixels accepted")
				}
			} else if err != nil || point != image.Pt(29, 34) {
				t.Fatalf("point %v: %v", point, err)
			}
		})
	}
}

func TestOCRAutomationScanIgnoresDelayedEarlierInput(t *testing.T) {
	session, keys, _, engine, _ := ocrTestSession(t)
	if err := session.ScanAutomation(42, 200); err != nil {
		t.Fatal(err)
	}
	ocrTestReceive(t, keys.calls)
	session.Input(input.Event{Name: "q", Pressed: true, Timestamp: 199})
	session.mu.Lock()
	active := session.cancel != nil
	cutoff := session.cutoff
	session.mu.Unlock()
	if !active || cutoff != 200 {
		t.Fatalf("delayed input retired scan: active=%v cutoff=%d", active, cutoff)
	}
	engine.results <- ocr.Result{}
}

func TestAutomationSoundFailureDoesNotBlockMouse(t *testing.T) {
	backend := &automationRecorder{window: 42}
	runtime := &tentacleRuntime{automation: backend, output: &tentacleOutput{gate: newFocusGate(nil)}, feedback: func(context.Context) error { return errors.New("no sound sink") }}
	err := runtime.runAutomation(context.Background(), tentacleCommand{automationAllowed: true, application: "ck3", window: 42}, tentaclewire.Automation{Actions: []tentaclewire.AutomationAction{{Kind: "tone"}, {Kind: "move", X: 10000}}})
	if err != nil || !reflect.DeepEqual(backend.calls, []string{"release", "move"}) {
		t.Fatalf("optional sound blocked action: calls=%v err=%v", backend.calls, err)
	}
}

func TestApplicationShortcutHelpRespectsFocus(t *testing.T) {
	runtime, bindings, _ := readerTentacleFixture(t, "called", false)
	if err := runtime.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	f9, _ := input.ParseCommandChord("F9")
	waitTentacle(t, func() bool { return runtime.Describe(f9, input.DesktopKeyboardLayout, false) != "" })
	bindings.mutex.Lock()
	for i := range bindings.bindings {
		bindings.bindings[i].Application = "ck3"
	}
	bindings.mutex.Unlock()
	runtime.mutex.Lock()
	runtime.automation = &automationRecorder{}
	runtime.application = runtime.automation
	runtime.mutex.Unlock()
	if got := runtime.Describe(f9, input.DesktopKeyboardLayout, false); got != "" {
		t.Fatal("game shortcut described outside game:", got)
	}
	rows := runtime.ShortcutRows(input.DesktopKeyboardLayout)
	if len(rows) != 1 || rows[0].Group != "Tentacles for ck3" {
		t.Fatalf("scope missing from shortcut list: %+v", rows)
	}
	runtime.mutex.Lock()
	runtime.automation = &automationRecorder{window: 42}
	runtime.application = runtime.automation
	runtime.mutex.Unlock()
	if got := runtime.Describe(f9, input.DesktopKeyboardLayout, false); got == "" {
		t.Fatal("missing game description")
	}
}

func (r *automationRecorder) ApplicationBounds(string, uint64) (image.Rectangle, error) {
	if r.bounds.Empty() {
		return image.Rect(0, 0, 1920, 1080), nil
	}
	return r.bounds, nil
}
func TestAutomationStopsAfterWindowResize(t *testing.T) {
	backend := &automationRecorder{window: 42, resizeAfter: "move"}
	runtime := &tentacleRuntime{automation: backend, output: &tentacleOutput{gate: newFocusGate(nil)}}
	err := runtime.runAutomation(context.Background(), tentacleCommand{automationAllowed: true, application: "ck3", window: 42}, tentaclewire.Automation{Actions: []tentaclewire.AutomationAction{{Kind: "move", X: 5000, Y: 5000}, {Kind: "click", Button: 1}}})
	if err == nil || !reflect.DeepEqual(backend.calls, []string{"release", "move"}) {
		t.Fatalf("resized window clicked: calls=%v err=%v", backend.calls, err)
	}
}
