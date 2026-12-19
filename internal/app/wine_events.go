package app

import (
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/i18n"
	"git.stormux.org/storm/cthulhu/internal/presentation"
	"git.stormux.org/storm/cthulhu/internal/remote"
)

// wineEventPresenter coalesces transient Wine focus bursts before presenting
// normalized helper events. The helper never passes native object references.
type wineEventPresenter struct {
	// mu serializes D-Bus actions with timer output and shutdown. Native
	// objects remain in Wine; focused/protected live until the next focus event.
	mu              sync.Mutex
	present         func(remote.AccessibleEvent, string) bool
	windowTitle     func(string)
	logger          *slog.Logger
	timer           *time.Timer
	timerGeneration uint64
	pending         *winePresentation
	focused         string
	protected       bool
	editable        bool
	echoEpoch       uint64
	echoTitle       string
	foreground      foregroundMonitor
	titles          windowTitleSource
	window          string
	lastKey         string
	lastTime        time.Time
	closed          bool
}

type winePresentation struct {
	source, window, message string
	parts                   []string
	event                   remote.AccessibleEvent
}

func newWineEventPresenter(present func(remote.AccessibleEvent, string) bool) *wineEventPresenter {
	return &wineEventPresenter{present: present}
}

// wineTypingEchoEnabled applies the native insertion policy to the helper's
// character labels. Navigation and deletion do not pass through this filter.
func wineTypingEchoEnabled(text string, settings config.Settings) bool {
	// Current helpers send the typed character; older ones sent labels.
	switch text {
	case "\t", "\n", "\r\n", "\r", "tab", "new line":
		return settings.EnableKeyEcho && settings.EnableActionKeys
	case "space":
		text = " "
	}
	// The helper sends one accepted character per insertion. Do not treat an
	// unexpected label as a multi-character paste, which has a different policy.
	if utf8.RuneCountInString(text) != 1 {
		return false
	}
	event := atspi.Event{Type: atspi.TextInsertedEvent, Payload: text, Source: atspi.Snapshot{Role: "text", Editable: true}}
	return presentation.EventTextWithOptions(event, presentationSettingsFromConfig(settings, false)) != ""
}

func (owner *wineEventPresenter) Present(event remote.AccessibleEvent) bool {
	return owner.presentEvent(event, nil)
}

func (owner *wineEventPresenter) presentEvent(event remote.AccessibleEvent, editor func(remote.AccessibleEvent) bool) bool {
	owner.mu.Lock()
	defer owner.mu.Unlock()
	kind := strings.ToLower(event.EventType)
	if owner.closed {
		return false
	}
	if kind == "focus" {
		owner.focused = event.SourceID
		owner.editable = wineEchoEditField(event)
		owner.echoTitle = event.WindowTitle
		if owner.foreground != nil {
			owner.echoEpoch = owner.foreground.Foreground().Epoch
		}
		owner.protected = wineProtected(event)
	} else if kind != "value" && kind != "selection" && kind != "text" && kind != "name" && kind != "state" {
		return false
	} else if event.SourceID != owner.focused {
		window := owner.window
		if owner.pending != nil {
			window = owner.pending.window
		}
		if kind != "selection" || event.WindowTitle == "" || event.WindowTitle != window {
			return false
		}
	}
	if kind == "state" {
		if event.Role != "" {
			owner.editable = wineEchoEditField(event)
		} else if slices.Contains(strings.Split(event.States, ", "), "read only") {
			owner.editable = false
		}
		owner.protected = wineProtected(event)
	}
	if owner.protected && event.SourceID == owner.focused {
		event.Value = ""
	}
	if kind == "text" {
		// A raw empty name is a blank line, which is presented as such.
		if owner.protected || event.Name == "" && !wineEditorRaw(event.States) {
			return false
		}
		// Establish the queued focus before the action. Neither focus merging
		// nor duplicate suppression may consume repeated characters/actions.
		owner.flushPending()
		if owner.logger != nil {
			owner.logger.Debug("Wine editor feedback", "source", event.SourceID,
				"native_utf16_selection", event.States, "text", event.Name)
		}
		// Retain action metadata so character output uses the reader's
		// uppercase and custom typing voices after focus/password filtering.
		if editor != nil {
			if owner.editable {
				event.Role = "entry"
			} else {
				event.Role = ""
			}
			return editor(event)
		}
		return owner.present(event, wineEditorText(event))
	}
	parts := wineEventParts(event)
	if len(parts) == 0 && (kind != "focus" || event.WindowTitle == "") {
		return false
	}
	message := strings.Join(parts, ", ")
	key := event.SourceID + "\x00" + message
	if message == "" {
		key = event.SourceID + "\x00" + event.WindowTitle
	}
	// Losing native focus emits a state event for the previous control before
	// the new focus arrives. Focus bookkeeping is absent from the normalized
	// states, so an unchanged semantic presentation must stay quiet even when
	// the last announcement was more than 100 ms ago.
	if kind == "state" && key == owner.lastKey {
		if owner.logger != nil {
			owner.logger.Debug("Wine state unchanged", "source", event.SourceID, "text", message)
		}
		return false
	}
	if key == owner.lastKey && time.Since(owner.lastTime) < 100*time.Millisecond {
		if kind == "focus" {
			owner.pending = nil
		}
		return false
	}
	if kind == "focus" {
		owner.pending = &winePresentation{source: event.SourceID, window: event.WindowTitle, message: message, parts: parts, event: event}
		if owner.timer == nil {
			generation := owner.timerGeneration
			owner.timer = time.AfterFunc(50*time.Millisecond, func() { owner.flushGeneration(generation) })
		}
		return true
	}
	if pending := owner.pending; pending != nil &&
		(pending.source == event.SourceID || event.WindowTitle != "" && pending.window == event.WindowTitle) {
		pending.source = event.SourceID
		pending.message = message
		pending.parts = parts
		pending.event = event
		pending.event.EventType = "focus"
		return true
	}
	owner.lastKey, owner.lastTime = key, time.Now()
	return owner.present(event, message)
}

func (owner *wineEventPresenter) flush() {
	owner.mu.Lock()
	defer owner.mu.Unlock()
	owner.flushPending()
}

func (owner *wineEventPresenter) flushGeneration(generation uint64) {
	owner.mu.Lock()
	defer owner.mu.Unlock()
	if generation == owner.timerGeneration {
		owner.flushPending()
	}
}

// flushPending requires mu to be held, including for immediate editor
// actions. Stop the old timer so it cannot flush a later focus burst early.
func (owner *wineEventPresenter) flushPending() {
	owner.timerGeneration++
	if owner.timer != nil {
		owner.timer.Stop()
	}
	owner.timer = nil
	pending := owner.pending
	owner.pending = nil
	if owner.closed || pending == nil {
		return
	}
	message := pending.message
	if owner.windowTitle != nil && message == pending.window {
		// A client-name-only focus is a title report, not a control label.
		message = ""
	}
	if pending.window != "" {
		if pending.window != owner.window && owner.windowTitle != nil {
			owner.windowTitle(pending.window)
		} else if owner.windowTitle == nil && pending.window != owner.window && !slices.Contains(pending.parts, pending.window) {
			if message != "" {
				message += ", "
			}
			message += pending.window
		}
		owner.window = pending.window
	}
	owner.lastKey = pending.source + "\x00" + pending.message
	owner.lastTime = time.Now()
	if message != "" {
		owner.present(pending.event, message)
	}
}

func (owner *wineEventPresenter) Close() {
	owner.mu.Lock()
	defer owner.mu.Unlock()
	owner.closed = true
	owner.pending = nil
	if owner.timer != nil {
		owner.timer.Stop()
		owner.timer = nil
	}
}

// wineLegacyRoles maps roles from helpers older than its AT-SPI role names.
var wineLegacyRoles = map[string]string{
	"edit": "entry", "read only edit": "entry", "button": "push button",
	"list": "list box", "static text": "label", "submenu": "menu",
}

// wineEventParts builds the spoken fields of a helper event. Roles and states
// are identifiers, spoken in native controls' translated wording; names,
// values and an application's own role text are spoken as received.
func wineEventParts(event remote.AccessibleEvent) []string {
	role := event.Role
	if strings.EqualFold(role, "client") {
		role = ""
	}
	labels := strings.Split(event.States, ", ")
	if role == "read only edit" {
		labels = append(labels, "read only")
	}
	if mapped, ok := wineLegacyRoles[role]; ok {
		role = mapped
	}
	value := event.Value
	if value == "" && wineEditorRaw(event.States) && wineEditorKind(event.States) == wineEditorFocus {
		value = i18n.T("blank")
	}
	description := event.Description
	if wineProtected(event) && (role == "entry" || role == "password text") {
		// Older helpers mark a password field by description or state.
		role = "password text"
		if description == "password" {
			description = ""
		}
	}
	parts := make([]string, 0, 6)
	for _, part := range []string{event.Name, presentation.SpokenRole(role), value, description} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	// Only the helper's normalized MSAA states are presentation data. Editor
	// offsets/action kinds in this same field stay in debug diagnostics.
	for _, label := range labels {
		state := wineSpokenState(role, label)
		if state == "" {
			continue
		}
		if text := presentation.SpokenState(state); !slices.Contains(parts, text) {
			parts = append(parts, text)
		}
	}
	if event.Position > 0 && event.Count > 0 {
		parts = append(parts, presentation.PositionText(int(event.Position), int(event.Count)))
	}
	return parts
}

// wineSpokenState maps a helper state label to the state native controls
// present, or "" when it is not presented.
func wineSpokenState(role, label string) string {
	switch label {
	case "checked", "not checked":
		if role == "radio button" || role == "radio menu item" {
			if label == "checked" {
				return "selected"
			}
			return "not selected"
		}
		return label
	case "half checked":
		return "partially checked"
	case "unavailable":
		return "grayed"
	case "password":
		if role == "password text" {
			return ""
		}
		return label
	case "selected", "pressed", "expanded", "collapsed", "read only", "busy":
		return label
	}
	return ""
}

// Editor action kinds the helper sends as "kind=N" in the states field.
const (
	wineEditorFocus      = "1"
	wineEditorSelected   = "2"
	wineEditorUnselected = "3"
	wineEditorDeleted    = "4"
)

// wineEditorKind returns the editor action kind from the states field, or "".
func wineEditorKind(states string) string {
	for _, field := range strings.Fields(states) {
		if kind, ok := strings.CutPrefix(field, "kind="); ok {
			return kind
		}
	}
	return ""
}

// wineEditorRaw reports the helper's marker for raw editor text. Older
// helpers sent the text already worded in English, without the marker.
func wineEditorRaw(states string) bool {
	return slices.Contains(strings.Fields(states), "format=raw")
}

// wineEditorText words an editor action in the reader's language. The
// helper sends the raw text: whitespace and an empty line are named here,
// and selection and deletion are worded from the action kind. Text from
// older helpers passes through unchanged.
func wineEditorText(event remote.AccessibleEvent) string {
	if !wineEditorRaw(event.States) {
		return event.Name
	}
	text := event.Name
	switch text {
	case " ":
		text = i18n.T("space")
	case "\t":
		text = i18n.T("tab")
	case "\n", "\r\n", "\r":
		text = i18n.T("new line")
	case "":
		text = i18n.T("blank")
	}
	switch wineEditorKind(event.States) {
	case wineEditorSelected:
		return i18n.Format("{0} selected", text)
	case wineEditorUnselected:
		return i18n.Format("{0} unselected", text)
	case wineEditorDeleted:
		return i18n.Format("{0} deleted", text)
	}
	return text
}
