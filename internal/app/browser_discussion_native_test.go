// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/review"
)

// discussionFixture drives tests/browser-discussion.html through the review
// worker. Page keys change the feed; the page renames its status label when
// each change is done.
type discussionFixture struct {
	t       *testing.T
	ctx     context.Context
	adapter *atspi.Adapter
	worker  *review.Worker
	status  chan string
}

func startDiscussionFixture(t *testing.T, ctx context.Context) *discussionFixture {
	t.Helper()
	adapter := atspi.New()
	if err := adapter.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { adapter.Stop(context.Background()) })
	var focus atspi.ObjectID
	for attempt := 0; attempt < 25 && !focus.Valid(); attempt++ {
		if out, err := exec.CommandContext(ctx, "xdotool", "key", "--clearmodifiers", "Tab").CombinedOutput(); err != nil {
			t.Fatalf("fixture focus: %v %s", err, out)
		}
		timer := time.NewTimer(150 * time.Millisecond)
	drain:
		for {
			select {
			case event, ok := <-adapter.Events():
				if !ok {
					t.Fatal("AT-SPI event stream closed")
				}
				if isFocusGainEvent(event) && event.Source.Name == "Discussion start" {
					focus = event.Source.ID()
					break drain
				}
			case <-timer.C:
				break drain
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		timer.Stop()
	}
	if !focus.Valid() {
		t.Fatal("discussion fixture heading never received focus")
	}
	fixture := &discussionFixture{t: t, ctx: ctx, adapter: adapter, status: make(chan string, 64)}
	go func() {
		for {
			select {
			case event, ok := <-adapter.Events():
				if !ok {
					return
				}
				if event.Type == atspi.AccessibleNameEvent && strings.HasPrefix(event.Source.Name, "Fixture step ") {
					select {
					case fixture.status <- event.Source.Name:
					default:
					}
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	worker, err := review.NewWorker(adapter, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { worker.Stop(context.Background()) })
	worker.SyncFocus(focus)
	fixture.worker = worker
	return fixture
}

// key presses a page key and waits for the page to report the action done.
// It returns the report after the action name.
func (fixture *discussionFixture) key(chord, action string) string {
	fixture.t.Helper()
	if out, err := exec.CommandContext(fixture.ctx, "xdotool", "key", "--clearmodifiers", chord).CombinedOutput(); err != nil {
		fixture.t.Fatalf("page key %s: %v %s", chord, err, out)
	}
	return fixture.awaitStatus(action)
}

func (fixture *discussionFixture) awaitStatus(action string) string {
	fixture.t.Helper()
	for {
		select {
		case label := <-fixture.status:
			if _, rest, ok := strings.Cut(label, ": "+action+" | "); ok {
				return rest
			}
		case <-fixture.ctx.Done():
			fixture.t.Fatalf("page never reported %q: %v", action, fixture.ctx.Err())
			return ""
		}
	}
}

func (fixture *discussionFixture) result(label string) review.Result {
	fixture.t.Helper()
	select {
	case result := <-fixture.worker.Results():
		return result
	case <-fixture.ctx.Done():
		fixture.t.Fatalf("%s: %v", label, fixture.ctx.Err())
		return review.Result{}
	}
}

func discussionLineText(result review.Result) string {
	text := result.DocumentCaretText
	if result.DocumentCaretLine != nil {
		parts := make([]string, 0, len(result.DocumentCaretLine.Contents))
		for _, content := range result.DocumentCaretLine.Contents {
			parts = append(parts, content.Text)
		}
		text = strings.Join(parts, " ")
	}
	if strings.TrimSpace(text) == "" {
		text = result.DocumentPosition.Snapshot.Name
	}
	return strings.Join(strings.Fields(text), " ")
}

func (fixture *discussionFixture) caret(command review.DocumentCaretCommand) review.Result {
	fixture.t.Helper()
	if err := fixture.worker.MoveDocumentCaret(command); err != nil {
		fixture.t.Fatal(err)
	}
	return fixture.result(command.String())
}

func (fixture *discussionFixture) move(target review.DocumentTarget, level int, backwards bool) review.Result {
	fixture.t.Helper()
	if err := fixture.worker.MoveDocument(target, level, backwards); err != nil {
		fixture.t.Fatal(err)
	}
	return fixture.result("structural move")
}

// line checks a successful move and its text. A native caret placement that
// fails after a successful virtual move is logged but accepted: pages that
// rebuild content can retire the target between the read and the placement.
func (fixture *discussionFixture) line(result review.Result, label, want string) review.Result {
	fixture.t.Helper()
	if result.Err != nil || !result.Moved {
		fixture.t.Fatalf("%s: moved=%v err=%v diagnostics=%+v", label, result.Moved, result.Err, result.DocumentDiagnostics)
	}
	if got := discussionLineText(result); got != want {
		fixture.t.Fatalf("%s = %q, want %q (diagnostics %+v)", label, got, want, result.DocumentDiagnostics)
	}
	if result.CaretErr != nil {
		fixture.t.Logf("%s: native caret placement failed after the virtual move: %v", label, result.CaretErr)
	}
	return result
}

func (fixture *discussionFixture) down(want string) review.Result {
	fixture.t.Helper()
	return fixture.line(fixture.caret(review.CaretNextLine), "next line", want)
}

func (fixture *discussionFixture) up(want string) review.Result {
	fixture.t.Helper()
	return fixture.line(fixture.caret(review.CaretPreviousLine), "previous line", want)
}

func (fixture *discussionFixture) next(target review.DocumentTarget, backwards bool, want string) review.Result {
	fixture.t.Helper()
	return fixture.line(fixture.move(target, 0, backwards), "structural move", want)
}

// restart resets the page and reads from its first line to want.
func (fixture *discussionFixture) restart(want string) review.Result {
	fixture.t.Helper()
	fixture.key("F2", "reset")
	result := fixture.caret(review.CaretDocumentStart)
	if result.Err != nil {
		fixture.t.Fatalf("document start after reset: %v", result.Err)
	}
	for range 40 {
		if discussionLineText(result) == want {
			return result
		}
		result = fixture.caret(review.CaretNextLine)
		if result.Err != nil || !result.Moved {
			break
		}
	}
	fixture.t.Fatalf("reset page never reached %q", want)
	return review.Result{}
}

// activate activates the browse caret and returns the activation result.
func (fixture *discussionFixture) activate() review.Result {
	fixture.t.Helper()
	if err := fixture.worker.ActivateDocumentCaret(); err != nil {
		fixture.t.Fatal(err)
	}
	result := fixture.result("activation")
	if !result.DocumentActivate {
		fixture.t.Fatalf("activation returned another result: %+v", result)
	}
	return result
}

// discussionLines is the reading order of the reset page.
var discussionLines = []string{
	"Discussion start",
	"Alpha post title", "Alpha body first sentence.", "12 points", "Reply",
	"Beta post title", "Beta body first sentence.", "Beta body second sentence.", "7 points", "Reply", "Hide replies",
	"Reply from Member One", "First nested reply text.", "Reply",
	"Reply from Member Two", "Second nested reply text.", "Reply",
	"Gamma post title", "Gamma body first sentence.", "3 points", "Reply", "More options",
	"Load more",
}

// TestNativeBrowserDiscussion uses tests/browser-discussion.html. Discussion
// sites rebuild posts, insert and remove them, replace controls with
// identical ones and load more while the reader is in the middle of the
// feed. Reading must continue from the logical neighbor of the place it
// read, without restarting the feed, skipping or repeating an item, and an
// action must never fall through to a replacement control.
func TestNativeBrowserDiscussion(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_BROWSER") != "1" && os.Getenv("CTHULHU_NATIVE_FIREFOX") != "1" {
		t.Skip("requires private browser session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	fixture := startDiscussionFixture(t, ctx)
	run := func(name string, scenario func(*discussionFixture)) {
		t.Run(name, func(t *testing.T) {
			scenario(&discussionFixture{t: t, ctx: ctx, adapter: fixture.adapter, worker: fixture.worker, status: fixture.status})
		})
	}
	run("reading order", func(fixture *discussionFixture) {
		fixture.restart(discussionLines[0])
		for _, want := range discussionLines[1:] {
			fixture.down(want)
		}
		if result := fixture.caret(review.CaretNextLine); result.Moved || result.Err != nil {
			fixture.t.Fatalf("moved past the last line: %q err=%v", discussionLineText(result), result.Err)
		}
	})
	run("scores ticking", func(fixture *discussionFixture) {
		fixture.restart(discussionLines[0])
		fixture.key("ctrl+F2", "ticker started")
		defer fixture.key("ctrl+F2", "ticker stopped")
		fixture.awaitStatus("scores ticked")
		for _, want := range discussionLines[1:] {
			result := fixture.caret(review.CaretNextLine)
			if strings.HasSuffix(want, " points") {
				// Scores change every 300 ms; only the line's place is fixed.
				got := discussionLineText(result)
				base, _ := strconv.Atoi(strings.TrimSuffix(want, " points"))
				score, err := strconv.Atoi(strings.TrimSuffix(got, " points"))
				if result.Err != nil || !result.Moved || !strings.HasSuffix(got, " points") || err != nil || score <= base {
					fixture.t.Fatalf("updated score line = %q moved=%v err=%v, want a score above %d", got, result.Moved, result.Err, base)
				}
				continue
			}
			fixture.line(result, "next line while scores tick", want)
		}
	})
	run("rebuilt post", func(fixture *discussionFixture) {
		oldPosition := fixture.restart("Beta body first sentence.").DocumentPosition
		old := oldPosition.Object
		fixture.t.Logf("reading object before rebuild: role=%q name=%q characters=%d", oldPosition.Snapshot.Role, oldPosition.Snapshot.Name, oldPosition.Snapshot.CharacterCount)
		fixture.key("F8", "rebuilt beta")
		fixture.down("Beta body second sentence.")
		current := fixture.up("Beta body first sentence.")
		if current.DocumentPosition.Object == old {
			fixture.t.Fatal("the rebuilt post kept its old objects; the scenario did not replace anything")
		}
		fixture.key("F8", "rebuilt beta")
		fixture.up("Beta post title")
	})
	run("post inserted above", func(fixture *discussionFixture) {
		fixture.restart("Beta body first sentence.")
		fixture.key("shift+F8", "inserted above")
		fixture.down("Beta body second sentence.")
		fixture.key("shift+F8", "inserted above")
		fixture.up("Beta body first sentence.")
		fixture.next(review.DocumentHeading, true, "Beta post title")
		fixture.next(review.DocumentHeading, true, "Alpha post title")
		fixture.next(review.DocumentHeading, true, "Inserted 1 post title")
		fixture.next(review.DocumentHeading, true, "Inserted 2 post title")
	})
	run("post rebuilt while one is inserted above", func(fixture *discussionFixture) {
		fixture.restart("Beta body first sentence.")
		fixture.key("ctrl+F8", "rebuilt beta and inserted above")
		fixture.down("Beta body second sentence.")
		fixture.key("ctrl+F8", "rebuilt beta and inserted above")
		fixture.up("Beta body first sentence.")
	})
	run("removed post, reading forward", func(fixture *discussionFixture) {
		fixture.restart("Beta body second sentence.")
		fixture.key("F9", "removed beta")
		fixture.down("Gamma post title")
		fixture.up("Reply")
	})
	run("removed post, reading backward", func(fixture *discussionFixture) {
		fixture.restart("Beta body second sentence.")
		fixture.key("F9", "removed beta")
		fixture.up("Reply")
		fixture.up("12 points")
	})
	run("removed post, next heading", func(fixture *discussionFixture) {
		fixture.restart("Beta body second sentence.")
		fixture.key("F9", "removed beta")
		fixture.next(review.DocumentHeading, false, "Gamma post title")
		fixture.restart("Beta body second sentence.")
		fixture.key("F9", "removed beta")
		fixture.next(review.DocumentHeading, true, "Alpha post title")
	})
	run("surviving posts swapped", func(fixture *discussionFixture) {
		fixture.restart("Beta body second sentence.")
		fixture.key("ctrl+F9", "swapped alpha and gamma")
		fixture.down("7 points")
		fixture.next(review.DocumentHeading, true, "Beta post title")
		fixture.next(review.DocumentHeading, true, "Gamma post title")
		fixture.next(review.DocumentHeading, false, "Beta post title")
		fixture.next(review.DocumentHeading, false, "Reply from Member One")
	})
	run("replaced reply button", func(fixture *discussionFixture) {
		fixture.restart("Beta body second sentence.")
		fixture.next(review.DocumentButton, false, "Reply")
		fixture.key("shift+F9", "replaced beta reply")
		result := fixture.activate()
		if result.Err == nil {
			fixture.t.Fatal("activation of a replaced Reply button succeeded")
		}
		if report := fixture.key("shift+F2", "report"); !strings.HasPrefix(report, "replies none |") {
			fixture.t.Fatalf("a replaced Reply button was activated: %s", report)
		}
		// A fresh navigation to the live control may act on it, once.
		fixture.next(review.DocumentButton, false, "Hide replies")
		fixture.next(review.DocumentButton, true, "Reply")
		if result := fixture.activate(); result.Err != nil {
			fixture.t.Fatalf("activating the live Reply button: %v", result.Err)
		}
		if report := fixture.awaitStatus("reply beta"); !strings.HasPrefix(report, "replies beta=1 |") ||
			!strings.HasSuffix(report, "focus Reply text in beta") {
			fixture.t.Fatalf("live Reply activation: %s", report)
		}
	})
	run("collapsed replies", func(fixture *discussionFixture) {
		fixture.restart("Hide replies")
		if result := fixture.activate(); result.Err != nil {
			fixture.t.Fatalf("activation: %v", result.Err)
		}
		fixture.awaitStatus("collapsed replies")
		fixture.down("Gamma post title")
		fixture.next(review.DocumentHeading, true, "Beta post title")
		fixture.next(review.DocumentButton, false, "Reply")
		fixture.next(review.DocumentButton, false, "Show replies")
		if result := fixture.activate(); result.Err != nil {
			fixture.t.Fatalf("activation: %v", result.Err)
		}
		fixture.awaitStatus("expanded replies")
		fixture.down("Reply from Member One")
	})
	run("options dialog", func(fixture *discussionFixture) {
		fixture.restart("More options")
		if result := fixture.activate(); result.Err != nil {
			fixture.t.Fatalf("opening options: %v", result.Err)
		}
		if report := fixture.awaitStatus("opened dialog"); !strings.Contains(report, "dialog open | focus Close options") {
			fixture.t.Fatalf("options dialog did not receive focus: %s", report)
		}
		if report := fixture.key("Escape", "closed dialog"); !strings.Contains(report, "dialog closed | focus More options in gamma") {
			fixture.t.Fatalf("dialog did not restore focus: %s", report)
		}
		fixture.down("Load more")
	})
	run("load more", func(fixture *discussionFixture) {
		fixture.restart("Load more")
		if result := fixture.activate(); result.Err != nil {
			fixture.t.Fatalf("activation: %v", result.Err)
		}
		fixture.awaitStatus("loaded more")
		fixture.next(review.DocumentHeading, true, "Epsilon post title")
		fixture.next(review.DocumentHeading, true, "Delta post title")
		fixture.next(review.DocumentHeading, true, "Gamma post title")
		for _, want := range []string{"Gamma body first sentence.", "3 points", "Reply", "More options",
			"Delta post title", "Delta body first sentence.", "1 points", "Reply",
			"Epsilon post title", "Epsilon body first sentence.", "1 points", "Reply", "Load more"} {
			fixture.down(want)
		}
	})
}
