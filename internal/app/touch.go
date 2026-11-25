// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"context"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"git.stormux.org/storm/cthulhu/internal/i18n"
	"git.stormux.org/storm/cthulhu/internal/i3command"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/lifecycle"
	"git.stormux.org/storm/cthulhu/internal/platform/evdev"
	"git.stormux.org/storm/cthulhu/internal/platform/session"
	"git.stormux.org/storm/cthulhu/internal/platform/xorg"
	"git.stormux.org/storm/cthulhu/internal/review"
	"git.stormux.org/storm/cthulhu/internal/touch"
)

const (
	touchPollInterval  = 30 * time.Millisecond
	touchRetryInterval = 5 * time.Second
	// Explore hit tests are limited so a moving finger cannot flood the
	// AT-SPI owner. The newest position always wins.
	touchExploreInterval = 40 * time.Millisecond
	touchExploreMinMove  = 3
	// Mouse review stays quiet this long after touch input, because an
	// activation click moves the pointer briefly.
	touchQuietsMouseReview = time.Second
)

// touchActivity records the last touch input so mouse review can stay quiet.
type touchActivity struct{ last atomic.Int64 }

func (activity *touchActivity) mark() {
	if activity != nil {
		activity.last.Store(time.Now().UnixNano())
	}
}

func (activity *touchActivity) recent(window time.Duration) bool {
	if activity == nil {
		return false
	}
	last := activity.last.Load()
	return last != 0 && time.Since(time.Unix(0, last)) < window
}

// touchPoint is one hit test request. Force speaks the object even when it is
// the one already spoken, as a tap asks for. Commit also moves object review
// to the object, so flicks continue from where the finger lifted.
type touchPoint struct {
	x, y          int
	force, commit bool
	generation    uint64
}

// touchReviewer speaks what is under the finger. It owns its own last spoken
// state, separate from mouse review, and its own X connection for finding the
// window under a point. While one hit test runs, newer points replace older
// waiting ones.
type touchReviewer struct {
	logger  *slog.Logger
	adapter pointReviewAdapter
	speech  speechEnqueuer
	braille interface{ EnqueueMessage(string) bool }
	live    *liveSettings
	gate    *focusGate
	review  *review.Worker
	// browsing reports whether browse mode is active on a web page.
	browsing   func() bool
	points     chan touchPoint
	generation atomic.Uint64
}

func (reviewer *touchReviewer) request(point touchPoint) {
	point.generation = reviewer.generation.Load()
	for {
		select {
		case reviewer.points <- point:
			return
		default:
		}
		select {
		case old := <-reviewer.points:
			if old.generation == point.generation {
				point.force = point.force || old.force
				point.commit = point.commit || old.commit
			}
		default:
		}
	}
}

func (reviewer *touchReviewer) run(ctx context.Context) {
	locator := xorg.OpenWindowLocator()
	if locator == nil {
		reviewer.logger.Warn("touch review window locator unavailable")
	}
	defer locator.Close()
	var state mouseReviewState
	state.clearItem(xorg.PointerPosition{})
	lastName := ""
	// Silence over empty space sounds like a broken screen reader, so empty
	// space says "Blank" once, until the finger reaches something again.
	blank := false
	// Crossing into another window says its title first, so a finger that
	// slides off one app always knows where it landed.
	var lastWindow uint64
	windowKnown := false
	var lastGeneration uint64
	entered := ""
	withWindow := func(text string) string {
		if entered == "" {
			return text
		}
		text, entered = entered+", "+text, ""
		return text
	}
	sayBlank := func(reason string, point touchPoint) {
		if ctx.Err() != nil || point.generation != reviewer.generation.Load() || !reviewer.live.Load().Reading.EnableTouchScreen || reviewer.gate.Locked() {
			return
		}
		reviewer.logger.Debug("touch review blank", "reason", reason, "x", point.x, "y", point.y)
		state.clearItem(xorg.PointerPosition{})
		lastName = ""
		if blank && !point.force && entered == "" {
			return
		}
		blank = true
		text := withWindow(i18n.T("Blank"))
		reviewer.speech.Interrupt()
		reviewer.speech.Enqueue(speechRequest{Text: text, Role: "system", Cause: "touch-review"})
		reviewer.braille.EnqueueMessage(text)
	}
	for {
		var point touchPoint
		select {
		case <-ctx.Done():
			return
		case point = <-reviewer.points:
		}
		if point.generation != reviewer.generation.Load() || ctx.Err() != nil || !reviewer.live.Load().Reading.EnableTouchScreen || reviewer.gate.Locked() {
			continue
		}
		if point.generation != lastGeneration {
			state.clearItem(xorg.PointerPosition{})
			lastName, entered, blank, windowKnown = "", "", false, false
			lastGeneration = point.generation
		}
		pid, window := locator.WindowAt(point.x, point.y)
		if !windowKnown || window != lastWindow {
			title := i18n.T("Desktop")
			if window != 0 {
				if title = locator.WindowTitle(window); title == "" {
					title = i18n.T("Window")
				}
			}
			// The first touch after starting has no window to leave.
			if windowKnown {
				entered = title
			}
			lastWindow, windowKnown = window, true
			state.clearItem(xorg.PointerPosition{})
			lastName = ""
		}
		if pid <= 0 {
			sayBlank("no window", point)
			continue
		}
		if point.force {
			state.clearItem(xorg.PointerPosition{})
			lastName = ""
		}
		started := time.Now()
		queryCtx, stop := context.WithTimeout(ctx, 2*time.Second)
		hit, err := reviewer.adapter.ReviewAtPoint(queryCtx, point.x, point.y, pid)
		stop()
		elapsed := time.Since(started)
		if err != nil {
			if ctx.Err() == nil {
				reviewer.logger.Debug("touch review hit test", "error", err, "ms", elapsed.Milliseconds())
			}
			continue
		}
		if elapsed > 500*time.Millisecond {
			reviewer.logger.Debug("touch review hit test slow", "ms", elapsed.Milliseconds(), "pid", pid)
		}
		// A newer point is waiting: its answer matters more than this one.
		if len(reviewer.points) > 0 && !point.force && !point.commit {
			continue
		}
		settings := reviewer.live.Load()
		if point.generation != reviewer.generation.Load() || ctx.Err() != nil || !settings.Reading.EnableTouchScreen || reviewer.gate.Locked() {
			continue
		}
		snapshot := hit.Snapshot
		if !snapshot.ID().Valid() {
			sayBlank("no object", point)
			continue
		}
		if review.ItemSkips(snapshot) {
			// An unnamed container says nothing useful, but the text under the
			// finger does: exploring is for reading what is there.
			if line := strings.TrimSpace(hit.Line); line != "" && line != state.spoken {
				state.spoken, state.last = line, hit
				text := withWindow(line)
				reviewer.speech.Interrupt()
				reviewer.speech.Enqueue(speechRequest{Text: text, Cause: "touch-review"})
				reviewer.braille.EnqueueMessage(text)
				blank = false
				reviewer.logger.Debug("touch review line", "role", snapshot.Role, "x", point.x, "y", point.y, "speech", line)
				continue
			}
			if strings.TrimSpace(hit.Line) == "" {
				sayBlank("empty "+snapshot.Role, point)
				continue
			}
			if !point.force {
				continue
			}
		} else if point.commit && reviewer.review != nil {
			if err := reviewer.review.ReviewObject(snapshot.ID()); err != nil {
				reviewer.logger.Debug("touch review object", "error", err)
			}
		}
		// Moving from a link onto the text inside it names the same thing.
		name := strings.TrimSpace(snapshot.Name)
		if !point.force && name != "" && name == lastName && snapshot.ID() != state.last.Snapshot.ID() {
			state.last = hit
			continue
		}
		spoken := state.presentation(hit, settings)
		if spoken.Text == "" {
			reviewer.logger.Debug("touch review silent", "reason", "nothing new", "role", snapshot.Role,
				"name", snapshot.Name, "line", hit.Line, "x", point.x, "y", point.y)
			continue
		}
		if name != "" {
			lastName = name
		}
		blank = false
		chunks := spoken.Chunks
		if entered != "" {
			spoken.Text, chunks = withWindow(spoken.Text), nil
		}
		reviewer.speech.Interrupt()
		reviewer.speech.Enqueue(speechRequest{Text: spoken.Text, Chunks: chunks,
			Role: snapshot.Role, Cause: "touch-review"})
		reviewer.braille.EnqueueMessage(spoken.Text)
		reviewer.logger.Debug("touch review presentation", "bus", snapshot.BusName,
			"path", snapshot.Path, "x", point.x, "y", point.y, "ms", elapsed.Milliseconds(), "speech", spoken.Text)
	}
}

// touchService owns the evdev touch grab while the touch screen setting is
// on and the session is not locked. When it is off, touches go to applications.
func touchService(logger *slog.Logger, adapter pointReviewAdapter, speech speechEnqueuer,
	braille interface{ EnqueueMessage(string) bool }, live *liveSettings, gate *focusGate,
	activity *touchActivity, objectReview *review.Worker, commands chan<- input.CommandEvent,
	browsing func() bool) lifecycle.Service {
	if browsing == nil {
		browsing = func() bool { return false }
	}
	var cancel context.CancelFunc
	var done chan struct{}
	return lifecycle.Service{Name: "touch screen", Start: func(ctx context.Context) error {
		ctx, cancel = context.WithCancel(ctx)
		done = make(chan struct{})
		reviewer := &touchReviewer{logger: logger, adapter: adapter, speech: speech, braille: braille,
			live: live, gate: gate, review: objectReview, browsing: browsing, points: make(chan touchPoint, 1)}
		reviewerDone := make(chan struct{})
		go func() {
			defer close(reviewerDone)
			reviewer.run(ctx)
		}()
		go func() {
			defer close(done)
			defer func() { <-reviewerDone }()
			runTouchScreen(ctx, logger, reviewer, speech, activity, commands)
		}()
		return nil
	}, Stop: func(ctx context.Context) error {
		if cancel != nil {
			cancel()
		}
		if done != nil {
			select {
			case <-done:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}}
}

// runTouchScreen reads the touch screen directly from the Linux input layer
// and recognizes gestures. The device is grabbed only while touch is on, so
// otherwise the desktop gets touches as usual. Hit tests and speech happen in
// the reviewer so this loop never waits on AT-SPI or speech while touches are
// arriving. Activation clicks use this loop's own X connection.
func runTouchScreen(ctx context.Context, logger *slog.Logger, reviewer *touchReviewer,
	speech speechEnqueuer, activity *touchActivity, commands chan<- input.CommandEvent) {
	if session.Wayland() {
		logger.Info("touch screen requires an X11 session")
		return
	}
	var screen *evdev.TouchScreen
	var locator *xorg.WindowLocator
	defer func() {
		screen.Close()
		locator.Close()
	}()
	var recognizer *touch.Recognizer
	nav := newTouchNavigation()
	var retryAt time.Time
	epoch := time.Now()
	toldDenied := false

	haveExplored := false
	var exploredX, exploredY int
	command := func(name input.Command) {
		select {
		case commands <- input.CommandEvent{Command: name}:
		default:
			logger.Warn("touch command dropped", "command", name)
		}
	}
	// Explore positions waiting for the next allowed hit test.
	exploreWaiting := false
	var waitX, waitY, sentX, sentY int
	var sentAt time.Time

	release := func() {
		reviewer.generation.Add(1)
		if screen != nil {
			screen.Close()
			screen = nil
			logger.Info("touch screen released")
		}
		exploreWaiting = false
		haveExplored = false
		nav = newTouchNavigation()
		sentAt = time.Time{}
		if recognizer != nil {
			recognizer.Reset()
		}
	}
	idle := func() bool {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(250 * time.Millisecond):
			return true
		}
	}
	open := func() bool {
		if locator == nil {
			locator = xorg.OpenWindowLocator()
			if locator == nil {
				logger.Warn("touch screen needs an X display for activation")
				return false
			}
		}
		devices, denied := evdev.FindTouchScreens()
		if len(devices) == 0 {
			if denied && !toldDenied {
				toldDenied = true
				logger.Warn("touch screen unreadable: add the user to the input group")
				speech.Enqueue(speechRequest{Text: i18n.T("Touch screen needs input group access. Add your user to the input group and log in again."), Cause: "touch-screen"})
			}
			return false
		}
		width, height := locator.ScreenSize()
		if width <= 0 || height <= 0 {
			return false
		}
		opened, err := evdev.Open(devices[0], width, height)
		if err != nil {
			logger.Warn("touch screen open failed", "device", devices[0].Path, "error", err)
			return false
		}
		screen = opened
		recognizer = touch.New(touch.DefaultConfig(width))
		logger.Info("touch screen grabbed", "device", screen.Device.Path, "name", screen.Device.Name,
			"slots", screen.Device.Slots, "width", width, "height", height)
		return true
	}
	for ctx.Err() == nil {
		settings := reviewer.live.Load()
		if ctx.Err() != nil || !settings.Reading.EnableTouchScreen || reviewer.gate.Locked() {
			release()
			if !idle() {
				return
			}
			continue
		}
		if screen == nil {
			if !time.Now().Before(retryAt) {
				if !open() {
					retryAt = time.Now().Add(touchRetryInterval)
				}
			}
			if screen == nil {
				if !idle() {
					return
				}
				continue
			}
		}

		contact, ok, failed := screen.Next(touchPollInterval)
		if failed {
			logger.Warn("touch screen lost", "device", screen.Device.Path)
			release()
			retryAt = time.Now().Add(touchRetryInterval)
			continue
		}
		if ctx.Err() != nil || !reviewer.live.Load().Reading.EnableTouchScreen || reviewer.gate.Locked() {
			release()
			continue
		}
		now := time.Since(epoch)
		var outputs []touch.Output
		if ok {
			activity.mark()
			outputs = recognizer.Feed(touch.Event{Phase: touch.Phase(contact.Phase), ID: contact.ID,
				X: contact.X, Y: contact.Y, At: now})
		}
		outputs = append(outputs, recognizer.Tick(now)...)
		for _, output := range outputs {
			switch output.Type {
			case touch.ExploreOutput:
				waitX, waitY, exploreWaiting = int(output.X), int(output.Y), true
				haveExplored, exploredX, exploredY = true, waitX, waitY
				nav.explored()
			case touch.ExploreEndOutput:
				// Where the finger lifted becomes the object under review.
				x, y := int(output.X), int(output.Y)
				exploreWaiting = false
				reviewer.request(touchPoint{x: x, y: y, commit: true})
				haveExplored, exploredX, exploredY = true, x, y
				// The next explore always speaks its first position.
				sentAt = time.Time{}
			case touch.GestureOutput:
				gesture := output.Gesture
				logger.Debug("touch gesture", "gesture", gesture.Kind.String(), "fingers", gesture.Fingers,
					"x", int(gesture.X), "y", int(gesture.Y))
				action := nav.gesture(gesture, reviewer.browsing())
				switch {
				case action.speakAtPoint:
					x, y := int(gesture.X), int(gesture.Y)
					exploreWaiting = false
					reviewer.request(touchPoint{x: x, y: y, force: true, commit: true})
					sentX, sentY, sentAt = x, y, time.Now()
					haveExplored, exploredX, exploredY = true, x, y
				case action.clickPoint, action.rightClickPoint:
					button := 1
					if action.rightClickPoint {
						button = 3
					}
					if haveExplored && !locator.Click(exploredX, exploredY, button) {
						logger.Warn("touch click failed", "x", exploredX, "y", exploredY, "button", button)
					}
				case action.stopSpeech:
					speech.Interrupt()
				case action.scroll != 0:
					// Scroll what is under the last touch, or the screen centre.
					x, y := exploredX, exploredY
					if !haveExplored {
						width, height := locator.ScreenSize()
						x, y = width/2, height/2
					}
					if !locator.Scroll(x, y, action.scroll) {
						logger.Warn("touch scroll failed", "x", x, "y", y)
					}
				case action.i3 != "":
					// i3 replies quickly, but never make touch input wait on it.
					go func(name string) {
						runCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
						defer cancel()
						if err := i3command.Run(runCtx, xorg.I3Socket(), name); err != nil && ctx.Err() == nil {
							logger.Debug("touch desktop command", "command", name, "error", err)
							speech.Enqueue(speechRequest{Text: i18n.T("Not available"), Role: "system", Cause: "touch-mode"})
						}
					}(action.i3)
				case action.command != "":
					command(action.command)
				case action.key != touchNoKey:
					sent := false
					switch action.key {
					case touchKeyTab:
						sent = locator.Key(xorg.KeyTab, false)
					case touchKeyShiftTab:
						sent = locator.Key(xorg.KeyTab, true)
					case touchKeyEscape:
						sent = locator.Key(xorg.KeyEscape, false)
					case touchKeyMenu:
						sent = locator.Key(xorg.KeyMenu, false)
					}
					if !sent {
						logger.Warn("touch key failed", "key", int(action.key))
					}
				}
				if action.announce != "" {
					speech.Interrupt()
					speech.Enqueue(speechRequest{Text: action.announce, Role: "system", Cause: "touch-mode"})
				}
			}
		}
		if exploreWaiting && time.Since(sentAt) >= touchExploreInterval {
			exploreWaiting = false
			dx, dy := waitX-sentX, waitY-sentY
			if dx*dx+dy*dy >= touchExploreMinMove*touchExploreMinMove || sentAt.IsZero() {
				reviewer.request(touchPoint{x: waitX, y: waitY})
				sentX, sentY, sentAt = waitX, waitY, time.Now()
			}
		}
	}
}
