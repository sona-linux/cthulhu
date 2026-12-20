// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/review"
	"git.stormux.org/storm/cthulhu/internal/sound"
	"git.stormux.org/storm/cthulhu/internal/webscripts"
)

type documentContextCapturer interface {
	CaptureDocumentContext(context.Context, atspi.ObjectID) (atspi.DocumentContext, error)
}
type browseKeyOwner interface{ SetBrowseNavigation(bool) }
type commandGrabState interface{ CommandGrabActive() bool }
type browserModeResult struct {
	focus      atspi.ObjectID
	generation uint64
	owner      atspi.DocumentContext
	origin     review.NavigationOrigin
	err        error
}

// The event loop owns policy. One joined worker resolves only the latest focus;
// a generation check rejects results overtaken by another focus or caret event.
type browserModeController struct {
	settings           func() review.ModeSettings
	source             any
	keys               browseKeyOwner
	capturer           documentContextCapturer
	mutex              sync.Mutex
	focus              atspi.ObjectID
	origin             review.NavigationOrigin
	generation         uint64
	captureParent      context.Context
	captureContext     context.Context
	captureCancel      context.CancelFunc
	captureTimeout     time.Duration
	wake               chan struct{}
	results            chan browserModeResult
	toggles            chan input.Command
	stickyModes        map[string]review.DocumentMode
	cancel             context.CancelFunc
	done               chan struct{}
	document           atspi.ObjectID
	focusProcess       string // provider process of the latest native focus
	navigation         atspi.ObjectID
	navigationDocument atspi.ObjectID
	navigationFocus    atspi.ObjectID
	// navigationAncestors are the captured ancestors of the last navigation
	// target, used as positive evidence when an event comes from a dialog.
	navigationAncestors []atspi.ObjectID
	navigationInput     input.Activity
	// navigationPress is the key press time of the reader command that armed
	// navigation echo handling, or zero when the command carried none.
	navigationPress uint32
	// handledTabPress records the latest Tab whose native focus was followed
	// or whose key was consumed as a reader command.
	handledTabPress  uint32
	commandAt        time.Time
	state            review.DocumentModeState
	mode             review.DocumentMode
	ready            bool
	resolving        bool
	pendingModes     []input.Command
	pendingModeEpoch uint64
	// browsing mirrors mode == BrowseMode for readers on other goroutines,
	// such as touch navigation.
	browsing atomic.Bool
}

// setMode is the only writer of mode, so Browsing always matches it.
func (browser *browserModeController) setMode(mode review.DocumentMode) {
	browser.mode = mode
	browser.browsing.Store(mode == review.BrowseMode)
}

// Browsing reports whether browse mode is active. Safe from any goroutine.
func (browser *browserModeController) Browsing() bool {
	return browser != nil && browser.browsing.Load()
}

func newBrowserModeController(source any, keys browseKeyOwner, capturer documentContextCapturer) *browserModeController {
	return &browserModeController{source: source, keys: keys, capturer: capturer, captureTimeout: 2 * time.Second, wake: make(chan struct{}, 1), results: make(chan browserModeResult, 1), toggles: make(chan input.Command, 8), stickyModes: make(map[string]review.DocumentMode)}
}

func (browser *browserModeController) invalidateCaptureContextLocked() {
	if browser.captureParent == nil {
		return
	}
	if browser.captureCancel != nil {
		browser.captureCancel()
		browser.captureCancel = nil
	}
	browser.captureContext, browser.captureCancel = context.WithCancel(browser.captureParent)
}

func (browser *browserModeController) RecentInput() input.Activity {
	return recentInput(browser.source)
}
func (browser *browserModeController) Start(ctx context.Context) error {
	ctx, browser.cancel = context.WithCancel(ctx)
	browser.mutex.Lock()
	browser.captureParent = ctx
	browser.captureContext = ctx
	browser.captureCancel = nil
	browser.mutex.Unlock()
	browser.done = make(chan struct{})
	go func() {
		defer close(browser.done)
		for {
			select {
			case <-ctx.Done():
				return
			case <-browser.wake:
			}
			if ctx.Err() != nil {
				return
			}
			browser.mutex.Lock()
			focus, generation, origin, captureContext := browser.focus, browser.generation, browser.origin, browser.captureContext
			browser.mutex.Unlock()
			deadline, cancel := context.WithTimeout(captureContext, browser.captureTimeout)
			owner, err := browser.capturer.CaptureDocumentContext(deadline, focus)
			cancel()
			browser.mutex.Lock()
			current := focus == browser.focus && generation == browser.generation
			browser.mutex.Unlock()
			if !current {
				continue
			}
			if errors.Is(err, context.DeadlineExceeded) && captureContext.Err() == nil {
				// Retry a slow provider while this focus is still current. A focus
				// or load change cancels the wait and leaves its own wake pending.
				timer := time.NewTimer(200 * time.Millisecond)
				select {
				case <-timer.C:
				case <-captureContext.Done():
				case <-ctx.Done():
				}
				timer.Stop()
				if captureContext.Err() == nil && ctx.Err() == nil {
					select {
					case browser.wake <- struct{}{}:
					default:
					}
				}
				continue
			}
			select {
			case browser.results <- browserModeResult{focus: focus, generation: generation, owner: owner, origin: origin, err: err}:
			case <-ctx.Done():
				return
			}
		}
	}()
	return nil
}
func (browser *browserModeController) Stop(ctx context.Context) error {
	browser.keys.SetBrowseNavigation(false)
	if browser.cancel == nil {
		return nil
	}
	browser.cancel()
	select {
	case <-browser.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (browser *browserModeController) follow(focus atspi.ObjectID) {
	browser.followWithOrigin(focus, review.NativeNavigation)
}

func (browser *browserModeController) followCaret(focus atspi.ObjectID) {
	browser.followWithOrigin(focus, review.CaretNavigation)
}

func (browser *browserModeController) clear() {
	browser.nativeButtonFocus(false)
	browser.mutex.Lock()
	browser.focus = atspi.ObjectID{}
	browser.document = atspi.ObjectID{}
	browser.navigation = atspi.ObjectID{}
	browser.navigationDocument = atspi.ObjectID{}
	browser.navigationFocus = atspi.ObjectID{}
	browser.handledTabPress = browser.RecentInput().LastTabPress
	browser.generation++
	browser.resolving = false
	browser.pendingModes = nil
	browser.ready = false
	browser.setMode(review.InactiveMode)
	browser.state = review.DocumentModeState{}
	browser.invalidateCaptureContextLocked()
	browser.mutex.Unlock()
	browser.keys.SetBrowseNavigation(false)
}

func (browser *browserModeController) nativeButtonFocus(focused bool) {
	if keys, ok := browser.keys.(interface{ SetNativeButtonFocus(bool) }); ok {
		keys.SetNativeButtonFocus(focused)
	}
}

func (browser *browserModeController) followWithOrigin(focus atspi.ObjectID, origin review.NavigationOrigin) {
	browser.mutex.Lock()
	if origin == review.NativeNavigation {
		browser.handledTabPress = browser.RecentInput().LastTabPress
	}
	if focus.Valid() && focus == browser.focus && (browser.ready || browser.resolving) && (origin == browser.origin || browser.ready && browser.mode == review.BrowseMode) {
		browser.mutex.Unlock()
		return
	}
	browser.focus = focus
	browser.navigationFocus = atspi.ObjectID{}
	browser.navigation = atspi.ObjectID{}
	browser.navigationDocument = atspi.ObjectID{}
	browser.navigationAncestors = browser.navigationAncestors[:0]
	browser.navigationPress = 0
	browser.origin = origin
	browser.generation++
	browser.resolving = true
	browser.invalidateCaptureContextLocked()
	browser.mutex.Unlock()
	if origin != review.CaretNavigation {
		browser.ready = false
		browser.keys.SetBrowseNavigation(false)
	}
	select {
	case browser.wake <- struct{}{}:
	default:
	}
}

// accept applies a context resolution if it is still current. It reports
// whether the result resolved the current focus inside a document.
func (browser *browserModeController) accept(result browserModeResult, speech speechEnqueuer) bool {
	browser.mutex.Lock()
	current := result.focus == browser.focus && result.generation == browser.generation
	browser.mutex.Unlock()
	if !current {
		return false
	}
	browser.resolving = false
	if result.err != nil {
		browser.ready = false
		browser.setMode(review.InactiveMode)
		browser.keys.SetBrowseNavigation(false)
		browser.applyPendingModes(result.generation, speech)
		return false
	}
	if result.owner.TopLevel.ID() != browser.document {
		browser.mutex.Lock()
		browser.document = result.owner.TopLevel.ID()
		browser.mutex.Unlock()
		browser.state = review.DocumentModeState{}
		browser.state.SetSticky(browser.stickyModes[browser.document.BusName])
		// Steam popups own their arrow keys and close when focus leaves.
		// Start them in focus mode; a manual toggle still clears this.
		if browser.state.Sticky() == review.InactiveMode && gamepadPopupDocument(browser.focusProcess, result.owner) {
			browser.state.SetSticky(review.FocusMode)
		}
	}
	browser.mutex.Lock()
	browser.rememberNavigationAncestorsLocked(result.owner.Ancestors)
	browser.mutex.Unlock()
	browser.ready = true
	modeInput := runtimeModeInput(result.owner)
	modeInput.Origin = result.origin
	mode := browser.state.Update(modeInput, browser.modeSettings())
	browser.set(mode, speech, false)
	browser.applyPendingModes(result.generation, speech)
	return true
}
func gamepadPopupDocument(process string, owner atspi.DocumentContext) bool {
	document := owner.TopLevel.ID()
	for _, ancestor := range owner.Ancestors {
		if ancestor.ID() == document {
			return webscripts.GamepadPopupDocument(process, ancestor.Name)
		}
	}
	return false
}

func (browser *browserModeController) modeSettings() review.ModeSettings {
	if browser.settings != nil {
		return browser.settings()
	}
	return review.DefaultModeSettings()
}

// The review worker supplies the target's owned ancestry from the same
// document used for navigation. No accessibility calls run on the event loop.
func (browser *browserModeController) navigationMode(result review.Result, speech speechEnqueuer) {
	settings := browser.modeSettings()
	if result.DocumentPosition.Origin != review.StructuralNavigation || !settings.StructuralTriggersFocus {
		return
	}
	owner := atspi.DocumentContext{Document: result.DocumentPosition.Document, TopLevel: result.DocumentPosition.Document, Ancestors: result.DocumentCaretContext}
	modeInput := runtimeModeInput(owner)
	modeInput.Origin = review.StructuralNavigation
	mode := browser.state.Update(modeInput, settings)
	browser.set(mode, speech, false)
}

func (browser *browserModeController) set(mode review.DocumentMode, speech speechEnqueuer, manual bool) {
	previous := browser.mode
	browser.setMode(mode)
	browser.keys.SetBrowseNavigation(mode == review.BrowseMode)
	// Python starts web content in browse mode. Entering ordinary document
	// content is therefore silent; only an actual automatic mode change (for
	// example, browse to focus for an entry) is announced.
	if mode == review.InactiveMode || (!manual && (mode == previous || previous == review.InactiveMode && mode == review.BrowseMode)) {
		return
	}
	text := "Browse mode"
	cue := "browse_mode"
	if mode == review.FocusMode {
		text = "Focus mode"
		cue = "focus_mode"
	}
	// Append automatic changes so they do not replace the focused control.
	speech.Enqueue(speechRequest{Text: text, Role: "system", Sound: []sound.Cue{{Name: cue}}, Cause: "document-mode", Append: !manual, ResetContext: mode != review.BrowseMode})
}
func (browser *browserModeController) toggle(speech speechEnqueuer) {
	if browser.deferMode(input.ToggleDocumentMode) {
		return
	}
	if !browser.ready || browser.mode == review.InactiveMode {
		speech.Enqueue(speechRequest{Text: "Not in web document content.", Role: "system", Cause: "document-mode"})
		return
	}
	delete(browser.stickyModes, browser.document.BusName)
	browser.set(browser.state.Toggle(), speech, true)
}

// A native focus gain temporarily retires readiness while its owner is
// resolved. Preserve manual input for that exact generation rather than
// announcing a false outside-document result or applying it to a later focus.
func (browser *browserModeController) deferMode(command input.Command) bool {
	if browser.ready || !browser.resolving || !browser.focus.Valid() {
		return false
	}
	if browser.pendingModeEpoch != browser.generation {
		browser.pendingModes = nil
		browser.pendingModeEpoch = browser.generation
	}
	if len(browser.pendingModes) < cap(browser.toggles) {
		browser.pendingModes = append(browser.pendingModes, command)
	}
	return true
}

func (browser *browserModeController) applyPendingModes(generation uint64, speech speechEnqueuer) {
	pending := browser.pendingModes
	browser.pendingModes = nil
	if browser.pendingModeEpoch != generation {
		return
	}
	for _, command := range pending {
		switch command {
		case input.StickyFocusMode:
			browser.sticky(review.FocusMode, speech)
		case input.StickyBrowseMode:
			browser.sticky(review.BrowseMode, speech)
		default:
			browser.toggle(speech)
		}
	}
}

// Until table layout/PDF/action semantics are resolved, ambiguous widgets stay
// in focus mode. Editable and composite ancestors also keep letters available
// to the application. This is a deliberate conservative runtime subset of the
// more complete reference policy, not guessed false values for missing traits.
func runtimeModeInput(owner atspi.DocumentContext) review.ModeInput {
	result := review.ModeInput{Context: owner}
	for _, ancestor := range owner.Ancestors {
		if ancestor.Editable {
			result.Traits.ContentEditableWithEmbeddedObjects = true
		}
		switch ancestor.Role {
		case "table", "table cell", "tree table":
			result.Traits.GridDescendant = true
		}
	}
	return result
}

func (browser *browserModeController) navigated(position review.DocumentPosition, focus atspi.ObjectID, ancestors ...atspi.Snapshot) {
	browser.mutex.Lock()
	browser.rememberNavigationAncestorsLocked(ancestors)
	browser.focus = position.Snapshot.ID()
	browser.origin = position.Origin
	browser.generation++
	browser.resolving = false
	browser.pendingModes = nil
	browser.navigationFocus = focus
	browser.navigation = position.Snapshot.ID()
	browser.navigationDocument = position.Document.ID()
	browser.navigationInput = browser.RecentInput()
	browser.document = position.Document.ID()
	browser.invalidateCaptureContextLocked()
	browser.mutex.Unlock()
	browser.state = review.DocumentModeState{}
	browser.state.SetSticky(browser.stickyModes[browser.document.BusName])
	browser.setMode(browser.state.Current())
	browser.ready = true
	browser.keys.SetBrowseNavigation(browser.mode == review.BrowseMode)
}

func (browser *browserModeController) acceptsDocumentResult(result review.Result) bool {
	browser.mutex.Lock()
	focus := browser.focus
	anchor := browser.navigationFocus
	browser.mutex.Unlock()
	// A pending chrome/other-document focus must not be overwritten by an
	// old structural result. Native focus on the target itself is its echo.
	if !browser.ready && focus != result.DocumentFocus && focus != result.DocumentPosition.Snapshot.ID() {
		return false
	}
	if browser.mode == review.InactiveMode {
		return result.DocumentFragment && focus.Valid() && result.DocumentFocus == focus
	}
	if (result.DocumentCaretCommand != 0 || result.DocumentActivate) && browser.mode != review.BrowseMode {
		return false
	}
	if result.Err != nil {
		// Caret navigation retains the worker's native focus anchor while the
		// browser cursor follows a text leaf. Failures have no target position;
		// match that anchor so a timeout cannot turn into a silently dead key.
		return result.DocumentFocus.Valid() && (result.DocumentFocus == focus || browser.ready && result.DocumentFocus == anchor)
	}
	if result.DocumentActivate {
		return result.DocumentFocus.Valid() && (result.DocumentFocus == focus || browser.ready && result.DocumentFocus == anchor)
	}
	return result.DocumentPosition.Document.ID() == browser.document
}

// A load can reuse both the document path and the last focused object path.
// Force context resolution and retire the previous document generation.
func (browser *browserModeController) loaded(focus atspi.ObjectID) {
	browser.mutex.Lock()
	browser.focus = atspi.ObjectID{}
	browser.navigation = atspi.ObjectID{}
	browser.navigationDocument = atspi.ObjectID{}
	browser.navigationFocus = atspi.ObjectID{}
	browser.document = atspi.ObjectID{}
	browser.invalidateCaptureContextLocked()
	browser.mutex.Unlock()
	browser.setMode(review.InactiveMode)
	browser.state = review.DocumentModeState{}
	browser.follow(focus)
}

// Loading retires the old document while keeping window ownership with the
// event loop. A later busy:false, load-stopped, or load-complete can resolve
// the current document again.
func (browser *browserModeController) loading() {
	browser.pendingModes = nil
	browser.mutex.Lock()
	browser.generation++
	browser.resolving = false
	browser.ready = false
	browser.focus = atspi.ObjectID{}
	browser.document = atspi.ObjectID{}
	browser.navigation = atspi.ObjectID{}
	browser.navigationDocument = atspi.ObjectID{}
	browser.navigationFocus = atspi.ObjectID{}
	browser.handledTabPress = browser.RecentInput().LastTabPress
	browser.setMode(review.InactiveMode)
	browser.state = review.DocumentModeState{}
	browser.invalidateCaptureContextLocked()
	browser.mutex.Unlock()
	browser.keys.SetBrowseNavigation(false)
}

// documentRetired releases document ownership after a command found the
// document root defunct with no replacement reported. Unlike a load, nothing
// will complete: the browse keys go back to the browser, and the next focus
// or caret event resolves whatever document replaced it.
func (browser *browserModeController) documentRetired() {
	browser.loading()
}

// observeCommand arms navigation echo handling for a reader command. pressed
// is the command's key press time from the input server, or zero if unknown.
func (browser *browserModeController) observeCommand(command input.Command, pressed ...uint32) {
	target, _, _ := documentReviewCommand(command)
	browser.mutex.Lock()
	browser.commandAt = time.Now()
	activity := browser.RecentInput()
	if activity.LastTabPress != 0 && (browser.navigationPress == activity.LastTabPress ||
		len(pressed) > 0 && pressed[0] == activity.LastTabPress) {
		// Custom bindings can consume Tab as a reader command.
		browser.handledTabPress = activity.LastTabPress
	}
	if target != 0 || documentCaretCommand(command) != 0 {
		// Reader commands continue virtual navigation. Native events from a
		// previous placement remain echoes while the next request is pending.
		// Activation or native input may have cleared the previous protection;
		// arm it now, before the new worker result can arrive.
		if browser.document.Valid() {
			browser.navigation = browser.focus
			browser.navigationDocument = browser.document
		}
		browser.navigationInput = activity
		browser.navigationPress = 0
		if len(pressed) > 0 {
			browser.navigationPress = pressed[0]
		}
	} else {
		browser.navigation = atspi.ObjectID{}
		browser.navigationDocument = atspi.ObjectID{}
	}
	browser.mutex.Unlock()
}

func (browser *browserModeController) pointerInput() {
	browser.mutex.Lock()
	defer browser.mutex.Unlock()
	browser.navigation = atspi.ObjectID{}
	browser.navigationDocument = atspi.ObjectID{}
}

// recentConsumedCommand reports whether X11 just dispatched one of Cthulhu's
// passive command grabs. Some toolkits emit a transient window deactivation as
// a side effect of that grab. Python Cthulhu ignores the same event when its
// last keyboard event was consumed.
func (browser *browserModeController) recentConsumedCommand() bool {
	if state, ok := browser.keys.(commandGrabState); ok && state.CommandGrabActive() {
		return true
	}
	browser.mutex.Lock()
	defer browser.mutex.Unlock()
	return !browser.commandAt.IsZero() && time.Since(browser.commandAt) <= 100*time.Millisecond
}

func (browser *browserModeController) suppressNavigationEcho(event atspi.Event) bool {
	if event.Type == atspi.WindowActivatedEvent || isMenuRole(event.Source.Role) ||
		event.Source.Editable || event.FocusOutsideDocument.Valid() {
		return false
	}
	browser.mutex.Lock()
	activity := browser.RecentInput()
	// Like Orca, preserve the virtual position while the last input was a
	// reader navigation command. Intent expires; input identity does not.
	// An active passive grab also covers the short interval before dispatch.
	grabActive := false
	if keys, ok := browser.keys.(commandGrabState); ok {
		grabActive = keys.CommandGrabActive()
	}
	if isFocusGainEvent(event) && browser.pendingTabFocusLocked(activity) ||
		newerInputThanNavigation(activity, browser.navigationInput, browser.navigationPress) && !grabActive {
		browser.navigation = atspi.ObjectID{}
		browser.navigationDocument = atspi.ObjectID{}
	}
	target, document := browser.navigation, browser.navigationDocument
	browser.mutex.Unlock()
	if document.Valid() && event.Type == atspi.AccessibleNameEvent && !event.Source.LiveRegion &&
		event.Source.Role != "button" && event.Source.Role != "push button" && event.Source.Role != "toggle button" &&
		event.Source.ID().BusName == document.BusName {
		return true
	}
	if event.Type != atspi.CaretEvent && !isFocusEvent(event.Type) {
		return false
	}
	if atspi.IsWebDocumentRole(event.Source.Role) && event.Source.ID() != document {
		return false
	}
	if target.Valid() && event.Source.ID() == target {
		return true
	}
	if document.Valid() && (eventInOtherDocument(event, document) || browser.eventInForeignDialog(event)) {
		// Focus may arrive on a child of a replacement document or a
		// dialog opened by the page. Neither is a placement echo.
		return false
	}
	// Chromium commonly reports the caret or focus on a newly-created child
	// of the structural target rather than on the target itself. The child can
	// have an identity which was not present in the captured tree, so ancestry
	// cannot be resolved reliably here. Navigation suppression is already
	// bounded by the next native input sequence; within that bound, treat
	// focus/caret events from the target's browser application as echoes. This
	// prevents a child static/link announcement from replacing the structural
	// presentation and from moving the independent document cursor to an
	// uncaptured identity.
	return document.Valid() && event.Source.ID().BusName == document.BusName
}

// newerInputThanNavigation reports a key pressed after the reader command
// that armed navigation echo handling. The input listener and the command
// listener deliver the same press separately, so the count of presses seen
// when the command arrives may not include the command's own key yet. When
// both carry input server times, order by time: only a press after the
// command's own ends its echoes. Otherwise compare the counts as before.
func newerInputThanNavigation(activity, navigation input.Activity, pressed uint32) bool {
	if pressed != 0 && activity.LastPress != 0 {
		return int32(activity.LastPress-pressed) > 0
	}
	return activity.InputSequence != navigation.InputSequence
}

// pendingTabFocus reports a native traversal press whose focus has not
// yet been followed, even when the next reader key has already arrived.
func (browser *browserModeController) pendingTabFocus(activity input.Activity) bool {
	browser.mutex.Lock()
	defer browser.mutex.Unlock()
	return browser.pendingTabFocusLocked(activity)
}

func (browser *browserModeController) pendingTabFocusLocked(activity input.Activity) bool {
	return activity.LastTabPress != 0 && activity.LastTabPress != browser.handledTabPress &&
		activity.LastTabPress != browser.navigationPress
}

// maxNavigationAncestors bounds the retained ancestry of a navigation target.
const maxNavigationAncestors = 64

// rememberNavigationAncestorsLocked retains a bounded ancestry for the
// current focus or virtual navigation target. The caller holds mutex.
func (browser *browserModeController) rememberNavigationAncestorsLocked(ancestors []atspi.Snapshot) {
	browser.navigationAncestors = browser.navigationAncestors[:0]
	for _, ancestor := range ancestors {
		if len(browser.navigationAncestors) == maxNavigationAncestors {
			break
		}
		browser.navigationAncestors = append(browser.navigationAncestors, ancestor.ID())
	}
}

// eventInOtherDocument requires positive ancestry evidence of a different
// top-level document. An incomplete ancestor walk may have stopped inside
// an iframe, so only a complete walk to a window or application proves
// that a containing document is absent.
func eventInOtherDocument(event atspi.Event, document atspi.ObjectID) bool {
	if !document.Valid() || event.Source.ID() == document {
		return false
	}
	foundDocument := atspi.IsWebDocumentRole(event.Source.Role)
	for _, ancestor := range event.Source.BrailleContext {
		if ancestor.ID() == document {
			return false
		}
		if atspi.IsWebDocumentRole(ancestor.Role) {
			foundDocument = true
		}
		if ancestor.Role == "frame" || ancestor.Role == "window" || ancestor.Role == "application" {
			return foundDocument
		}
	}
	return false
}

// eventInForeignDialog reports positive evidence that an event's source lies
// inside a dialog that does not contain the last navigation target: the
// event's own bounded ancestry, captured with it on the GLib owner, reaches a
// dialog before the web document. Missing or truncated ancestry proves
// nothing and leaves echo handling unchanged.
func (browser *browserModeController) eventInForeignDialog(event atspi.Event) bool {
	dialog := atspi.ObjectID{}
	if webDialogRole(event.Source.Role) {
		dialog = event.Source.ID()
	}
	for _, ancestor := range event.Source.BrailleContext {
		if dialog.Valid() || atspi.IsWebDocumentRole(ancestor.Role) || ancestor.Role == "frame" || ancestor.Role == "application" {
			break
		}
		if webDialogRole(ancestor.Role) {
			dialog = ancestor.ID()
		}
	}
	if !dialog.Valid() {
		return false
	}
	browser.mutex.Lock()
	defer browser.mutex.Unlock()
	return dialog != browser.navigation && !slices.Contains(browser.navigationAncestors, dialog)
}

func webDialogRole(role string) bool {
	return role == "dialog" || role == "alert"
}

func (browser *browserModeController) sticky(mode review.DocumentMode, speech speechEnqueuer) {
	command := input.StickyFocusMode
	if mode == review.BrowseMode {
		command = input.StickyBrowseMode
	}
	if browser.deferMode(command) {
		return
	}
	if !browser.ready || browser.mode == review.InactiveMode {
		speech.Enqueue(speechRequest{Text: "Not in web document content.", Role: "system", Cause: "document-mode"})
		return
	}
	if len(browser.stickyModes) >= 16 {
		clear(browser.stickyModes)
	}
	browser.stickyModes[browser.document.BusName] = mode
	browser.state.SetSticky(mode)
	browser.setMode(mode)
	browser.keys.SetBrowseNavigation(mode == review.BrowseMode)
	text := "Browse mode is sticky."
	if mode == review.FocusMode {
		text = "Focus mode is sticky."
	}
	speech.Enqueue(speechRequest{Text: text, Role: "system", Cause: "document-mode"})
}
