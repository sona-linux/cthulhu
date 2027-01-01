// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"errors"
	commonui "git.stormux.org/storm/screenreader-common/internalui"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/braille"
	"git.stormux.org/storm/cthulhu/internal/emoji"
	"git.stormux.org/storm/cthulhu/internal/i18n"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/presentation"
	"git.stormux.org/storm/cthulhu/internal/review"
	"git.stormux.org/storm/cthulhu/internal/tentaclewire"
)

type internalUIKeys interface {
	InternalUISession() uint64
	BeginInternalUI(context.Context) (uint64, error)
	EndInternalUI(context.Context, uint64) error
}
type accessibleActionSource interface {
	AccessibleActions(context.Context, atspi.ObjectID) (atspi.ActionSet, error)
	PerformAccessibleAction(context.Context, atspi.ActionTarget, string) error
}

// internalUIResult carries the submitted controls keyed by page.control.
// They are for submission only and may contain plaintext secrets.
type internalUIResult struct {
	Controls  map[string]commonui.Control
	Activated string
	Cancelled bool
	Err       error
}
type internalUINotice struct {
	ctx   context.Context
	value commonui.Result
}
type internalUIRequest struct {
	localOnly bool
	nested    bool
	tentacle  bool
	ctx       context.Context
	session   *commonui.Session
	result    chan internalUIResult
	ready     chan error
}

// internalUI owns one modal session on its worker. The bounded event channel
// keeps AT-SPI/clipboard latency off the native input and command consumers.
// Core clients can Open a form and receive its submitted values/cancellation.
type internalUI struct {
	emojiSource emojiTextSource
	emojiCopier ocrTextCopier
	documents   documentListSource
	keys        internalUIKeys
	actions     accessibleActionSource
	interest    interface {
		ObjectOfInterest(context.Context) (review.Interest, error)
	}
	speech   speechEnqueuer
	braille  *brailleWorker
	gate     *focusGate
	live     *liveSettings // Typing echo settings for entries; nil echoes everything.
	notices  chan internalUINotice
	events   chan input.CommandEvent
	requests chan internalUIRequest
	done     chan struct{}
}

// Open runs a Tentacle form under the external protocol limits. Its values
// come back keyed tentaclewire.FormTab + "." + element ID.
func (ui *internalUI) Open(ctx context.Context, form tentaclewire.Form) (<-chan internalUIResult, error) {
	return ui.openTentacleForm(ctx, form, false)
}

// OpenLocal is for Tentacle sessions holding remote grants. Unknown input
// backends cannot silently fall back to ordinary forms while remote access
// or its secrets are involved.
func (ui *internalUI) OpenLocal(ctx context.Context, form tentaclewire.Form) (<-chan internalUIResult, error) {
	return ui.openTentacleForm(ctx, form, true)
}

func (ui *internalUI) openTentacleForm(ctx context.Context, form tentaclewire.Form, localOnly bool) (<-chan internalUIResult, error) {
	session, err := tentaclewire.NewSession(form)
	if err != nil {
		return nil, err
	}
	nested := false
	for _, element := range form.Elements {
		nested = nested || element.Kind == tentaclewire.File
	}
	return ui.openSession(ctx, session, localOnly, nested, true)
}

// OpenUI runs a core form with translated toolkit and form text. localOnly
// gives it the same input authorization boundary as OpenLocal.
func (ui *internalUI) OpenUI(ctx context.Context, form commonui.Form, localOnly bool) (<-chan internalUIResult, error) {
	session, err := newCoreSession(form)
	if err != nil {
		return nil, err
	}
	nested := false
	for _, tab := range form.Tabs {
		for _, control := range tab.Controls {
			nested = nested || control.Kind == commonui.File
		}
	}
	return ui.openSession(ctx, session, localOnly, nested, false)
}

func newCoreSession(form commonui.Form) (*commonui.Session, error) {
	return commonui.NewSession(form, commonui.Messages{Translate: i18n.T})
}

// opening announces the form title with its first focus.
func opening(session *commonui.Session) commonui.Result {
	output := session.Presentation()
	output.Speech = session.Open()
	return output
}

func (ui *internalUI) openSession(ctx context.Context, session *commonui.Session, localOnly, nested, tentacle bool) (<-chan internalUIResult, error) {
	request := internalUIRequest{ctx: ctx, session: session, result: make(chan internalUIResult, 1), ready: make(chan error, 1), localOnly: localOnly, nested: nested, tentacle: tentacle}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-ui.done:
		return nil, errors.New("internal UI stopped")
	default:
	}
	select {
	case ui.requests <- request:
	default:
		return nil, errors.New("internal UI busy")
	}
	select {
	case err := <-request.ready:
		if err != nil {
			return nil, err
		}
		return request.result, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-ui.done:
		return nil, errors.New("internal UI stopped")
	}
}
func (ui *internalUI) Notice(ctx context.Context, value tentaclewire.Presentation) {
	if value.Speech == "" && value.Braille == "" {
		return
	}
	select {
	case ui.notices <- internalUINotice{ctx, commonui.Result{Speech: value.Speech, Braille: value.Braille, Cursor: -1}}:
	default:
	}
}
func (ui *internalUI) Handle(event input.CommandEvent) bool {
	_, browserList := input.LookupDocumentList(event.Command)
	if ui == nil || !browserList && event.Command != input.ShowElementList && event.Command != input.ShowActions && event.Command != input.EmojiMenu && event.Command != input.InternalUIKey && event.Command != input.InternalUIDismiss {
		return false
	}
	select {
	case ui.events <- event:
	default:
		return false
	}
	return true
}

func (ui *internalUI) present(output commonui.Result) {
	if ui.gate.Locked() || ui.gate.Suspended() {
		return
	}
	if output.Speech != "" {
		ui.speech.Enqueue(speechRequest{Text: output.Speech, Role: "system", Cause: "internal-ui"})
	}
	if ui.braille != nil && output.Braille != "" {
		ui.braille.SetInternalUIFrame(&braille.Frame{Text: output.Braille, Cursor: output.Cursor})
	}
}

// keysReleased waits until a closed form's last key has been released, so an
// application can open a menu or receive synthesized keys. Speech and changes
// inside the reader must not use it.
func (ui *internalUI) keysReleased(ctx context.Context) bool {
	keys, ok := ui.keys.(interface{ InternalUIEchoActive() bool })
	return !ok || waitForRelease(ctx, keys.InternalUIEchoActive)
}

func (ui *internalUI) run(ctx context.Context) {
	defer close(ui.done)
	var session *commonui.Session
	var sessionID uint64
	var target atspi.ActionTarget
	var documentList review.DocumentListSnapshot
	var elements *elementList
	elementKind := 0 // Reopen with the last kind chosen this session.
	var emojiActive bool
	// The UI worker owns this session preference; it resets on reader restart.
	copyEmoji := false
	var result chan internalUIResult
	var requestDone <-chan struct{}
	var tentacleForm bool
	finish := func(reply internalUIResult) error {
		if emojiActive && session != nil {
			if checked, ok := emoji.CopyChecked(session); ok {
				copyEmoji = checked
			}
		}
		emojiActive = false
		elements = nil
		if session != nil {
			session.Close()
		}
		var closeErr error
		if sessionID != 0 {
			closeCtx, cancel := context.WithTimeout(ctx, time.Second)
			closeErr = ui.keys.EndInternalUI(closeCtx, sessionID)
			cancel()
		}
		if ui.braille != nil {
			ui.braille.SetInternalUIFrame(nil)
		}
		if result != nil {
			if reply.Err == nil {
				reply.Err = closeErr
			}
			if reply.Cancelled || reply.Err != nil {
				reply.Activated, reply.Controls = "", nil
			}
			result <- reply
			close(result)
		}
		session, sessionID, result, requestDone = nil, 0, nil, nil
		tentacleForm = false
		target = atspi.ActionTarget{}
		documentList = review.DocumentListSnapshot{}
		return closeErr
	}
	defer func() { _ = finish(internalUIResult{Cancelled: true}) }()
	// Native capture can be revoked by lock, focus change or handoff without a
	// command being delivered (secure input deliberately drains command queues).
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-requestDone:
			_ = finish(internalUIResult{Cancelled: true})
		case <-ticker.C:
			if sessionID != 0 && ui.keys.InternalUISession() != sessionID {
				_ = finish(internalUIResult{Cancelled: true})
			}
		case notice := <-ui.notices:
			if sessionID != 0 && requestDone == notice.ctx.Done() && ui.keys.InternalUISession() == sessionID {
				ui.present(notice.value)
			}
		case request := <-ui.requests:
			if sessionID != 0 {
				request.ready <- errors.New("internal UI busy")
				close(request.result)
				continue
			}
			var err error
			if request.nested {
				if keys, ok := ui.keys.(interface {
					BeginNestedUI(context.Context, bool) (uint64, error)
				}); ok {
					sessionID, err = keys.BeginNestedUI(request.ctx, request.localOnly)
				} else {
					err = errors.New("nested internal UI input unavailable")
				}
			} else if request.localOnly {
				if keys, ok := ui.keys.(interface {
					BeginLocalUI(context.Context) (uint64, error)
				}); ok {
					sessionID, err = keys.BeginLocalUI(request.ctx)
				} else {
					err = errors.New("local approval input unavailable")
				}
			} else {
				sessionID, err = ui.keys.BeginInternalUI(request.ctx)
			}
			if err != nil {
				request.ready <- err
				close(request.result)
				continue
			}
			session, result, requestDone = request.session, request.result, request.ctx.Done()
			tentacleForm = request.tentacle
			ui.present(opening(session))
			request.ready <- nil
		case event := <-ui.events:
			if binding, ok := input.LookupDocumentList(event.Command); ok {
				if sessionID != 0 {
					continue
				}
				lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
				var err error
				sessionID, err = ui.keys.BeginInternalUI(lookupCtx)
				if err == nil {
					session, documentList, err = ui.browserList(lookupCtx, binding)
				}
				cancel()
				if sessionID == 0 || ui.keys.InternalUISession() != sessionID {
					_ = finish(internalUIResult{Cancelled: true})
					continue
				}
				if err != nil || session == nil {
					message := binding.Title + ": 0 items found"
					if err != nil {
						message = "Browser list unavailable"
					}
					_ = finish(internalUIResult{Err: err})
					ui.browserListMessage(message)
					continue
				}
				ui.present(opening(session))
				continue
			}
			if event.Command == input.ShowElementList {
				if sessionID != 0 {
					continue
				}
				lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
				var err error
				sessionID, err = ui.keys.BeginInternalUI(lookupCtx)
				if err == nil {
					elements, session, err = ui.openElementList(lookupCtx, elementKind)
				}
				cancel()
				if sessionID == 0 || ui.keys.InternalUISession() != sessionID {
					_ = finish(internalUIResult{Cancelled: true})
					continue
				}
				if err != nil {
					_ = finish(internalUIResult{Err: err})
					ui.browserListMessage(elementListFailure(err))
					continue
				}
				documentList = elements.list
				output := session.Presentation()
				output.Speech = i18n.T("Element list") + ". " + elements.summary(session)
				ui.present(output)
				continue
			}
			if event.Command == input.EmojiMenu {
				if sessionID != 0 {
					continue
				}
				lookupCtx, cancel := context.WithTimeout(ctx, time.Second)
				var err error
				sessionID, err = ui.keys.BeginInternalUI(lookupCtx)
				cancel()
				if err != nil || sessionID == 0 || ui.keys.InternalUISession() != sessionID {
					_ = finish(internalUIResult{Cancelled: true})
					ui.emojiMessage("Emoji Menu unavailable")
					continue
				}
				session, err = emoji.NewSession(copyEmoji)
				if err != nil {
					_ = finish(internalUIResult{Err: err})
					continue
				}
				emojiActive = true
				ui.present(opening(session))
				continue
			}
			if event.Command == input.ShowActions {
				if sessionID != 0 {
					_ = finish(internalUIResult{Cancelled: true})
				}
				sessionID = event.UISession
				if sessionID == 0 || ui.actions == nil || ui.interest == nil {
					_ = finish(internalUIResult{Err: errors.New("actions unavailable")})
					ui.speech.Enqueue(speechRequest{Text: "Actions unavailable", Role: "system", Cause: "internal-ui"})
					if ui.braille != nil {
						ui.braille.EnqueueMessage("Actions unavailable")
					}
					continue
				}
				lookupCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
				interest, err := ui.interest.ObjectOfInterest(lookupCtx)
				var actions atspi.ActionSet
				if err == nil {
					actions, err = ui.actions.AccessibleActions(lookupCtx, interest.Object)
				}
				cancel()
				if ui.keys.InternalUISession() != sessionID {
					_ = finish(internalUIResult{Cancelled: true})
					continue
				}
				if err != nil || len(actions.Actions) == 0 {
					_ = finish(internalUIResult{Err: err})
					message := "No actions found"
					if err != nil {
						message = "Actions unavailable"
					}
					ui.speech.Enqueue(speechRequest{Text: message, Role: "system", Cause: "internal-ui"})
					if ui.braille != nil {
						ui.braille.EnqueueMessage(message)
					}
					continue
				}
				session, err = newCoreSession(actionsForm(actions.Actions))
				if err != nil {
					_ = finish(internalUIResult{Err: err})
					continue
				}
				target = actions.Target
				ui.present(opening(session))
				continue
			}
			if session == nil || event.UISession != sessionID {
				continue
			}
			if event.Command == input.InternalUIDismiss {
				_ = finish(internalUIResult{Cancelled: true})
				continue
			}
			key := internalUIKey(event)
			if emojiActive {
				copyEmoji, _ = emoji.CopyChecked(session)
			}
			if ui.live != nil {
				session.SetEcho(typingEcho(presentationSettingsFromConfig(ui.live.Load(), true)))
			}
			effect := session.Handle(key)
			if elements != nil && !effect.Cancelled && effect.Action == "" && !effect.Paste {
				lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
				effect = ui.updateElementList(lookupCtx, elements, session, effect)
				cancel()
				documentList, elementKind = elements.list, elements.kind
			}
			if emojiActive {
				emoji.SyncCopy(session)
			}
			if effect.Cancelled {
				_ = finish(internalUIResult{Cancelled: true})
				continue
			}
			if ui.keys.InternalUISession() != sessionID {
				_ = finish(internalUIResult{Cancelled: true})
				continue
			}
			if effect.Paste {
				control, _ := session.FocusedControl()
				// Preserve the entry clipboard bound and allow larger editors to
				// receive their configured Unicode capacity.
				maxBytes := max(32768, int64(control.MaxLength)*utf8.UTFMax)
				clipboardCtx, cancel := context.WithTimeout(ctx, time.Second)
				text, err := readInternalClipboard(clipboardCtx, maxBytes)
				cancel()
				if ui.keys.InternalUISession() != sessionID {
					_ = finish(internalUIResult{Cancelled: true})
					continue
				}
				if err == nil {
					effect = session.Insert(text)
					if elements != nil {
						effect = ui.updateElementList(ctx, elements, session, effect)
					}
				} else {
					effect = commonui.Result{Speech: "Clipboard text unavailable", Braille: "Clipboard text unavailable", Cursor: -1}
				}
			}
			if effect.Copy != nil {
				copyCtx, cancel := context.WithTimeout(ctx, time.Second)
				err := (xclipOCRCopier{}).Copy(copyCtx, *effect.Copy)
				cancel()
				if ui.keys.InternalUISession() != sessionID {
					_ = finish(internalUIResult{Cancelled: true})
					continue
				}
				message := "Copied"
				if err != nil {
					message = "Copy failed"
				} else if strings.EqualFold(key.Text, "x") {
					effect = session.Handle(commonui.Key{Name: "delete"})
					message = "Cut"
				}
				effect = session.Presentation()
				effect.Speech = message
			}
			if elements != nil && effect.Action == elementFilterAction {
				if effect.Action = elements.selected(session); effect.Action == "" {
					effect.Speech = i18n.T("No matches")
				}
			}
			if effect.Action != "" {
				if emojiActive {
					id, label, selected := emoji.Selection(session)
					if effect.Action != emoji.SelectAction || !selected {
						continue
					}
					copyChecked, _ := emoji.CopyChecked(session)
					closeErr := finish(internalUIResult{})
					if closeErr == nil && !ui.gate.Locked() && !ui.gate.Suspended() {
						ui.selectEmoji(ctx, id, label, copyChecked)
					}
					continue
				}
				controls := session.Values()
				if tentacleForm && !fitsTentacleArguments(tentaclewire.Submission{Activated: effect.Action, Values: tentaclewire.SubmissionValues(controls)}) {
					message := i18n.T("The text is too long to send. Shorten it and try again.")
					ui.present(commonui.Result{Speech: message, Braille: message, Cursor: -1})
					continue
				}
				actionTarget := target
				selectedList := documentList
				closeErr := finish(internalUIResult{Activated: effect.Action, Controls: controls})
				if len(selectedList.Entries) > 0 && closeErr == nil && !ui.gate.Locked() && !ui.gate.Suspended() {
					index, err := strconv.Atoi(effect.Action)
					if err == nil {
						err = ui.documents.SelectDocumentList(selectedList, index)
					}
					if err != nil {
						ui.browserListMessage("Browser item unavailable")
					}
				}
				if actionTarget.Object.Valid() && closeErr == nil && ui.keysReleased(ctx) {
					actionCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
					err := ui.actions.PerformAccessibleAction(actionCtx, actionTarget, effect.Action)
					cancel()
					if err != nil && !ui.gate.Locked() && !ui.gate.Suspended() {
						ui.speech.Enqueue(speechRequest{Text: "Action unavailable", Role: "system", Cause: "internal-ui"})
						if ui.braille != nil {
							ui.braille.EnqueueMessage("Action unavailable")
						}
					}
				} else if actionTarget.Object.Valid() && !ui.gate.Locked() && !ui.gate.Suspended() {
					ui.speech.Enqueue(speechRequest{Text: "Action unavailable", Role: "system", Cause: "internal-ui"})
					if ui.braille != nil {
						ui.braille.EnqueueMessage("Action unavailable")
					}
				}
				continue
			}
			if effect.Speech != "" || effect.Braille != "" {
				ui.present(effect)
			}
		}
	}
}

// internalUIKeyNames maps keysyms, including keypad forms, to toolkit keys.
var internalUIKeyNames = map[uint32]string{
	0xff52: "up", 0xff97: "up",
	0xff54: "down", 0xff99: "down",
	0xff51: "left", 0xff96: "left",
	0xff53: "right", 0xff98: "right",
	0xff50: "home", 0xff95: "home",
	0xff57: "end", 0xff9c: "end",
	0xff55: "pageup", 0xff9a: "pageup",
	0xff56: "pagedown", 0xff9b: "pagedown",
	0xff09: "tab", 0xfe20: "tab",
	0xff0d: "enter", 0xff8d: "enter",
	0xff1b: "escape",
	0xff08: "backspace",
	0xffff: "delete", 0xff9f: "delete",
}

func internalUIKey(event input.CommandEvent) commonui.Key {
	text := event.Text
	if event.Chord.CthulhuModifier {
		text = ""
	}
	name := internalUIKeyNames[event.Chord.Symbol]
	if name == "" && text == " " {
		name = "space"
	}
	return commonui.Key{Name: name, Text: text, Shift: event.Chord.Modifiers&1 != 0, Ctrl: event.Chord.Modifiers&4 != 0, Alt: event.Chord.Modifiers&(8|64) != 0}
}

// actionsForm lists the accessible actions of the object of interest.
func actionsForm(actions []atspi.AccessibleAction) commonui.Form {
	choices := make([]commonui.Choice, 0, len(actions))
	for _, action := range actions {
		choices = append(choices, commonui.Choice{ID: action.Name, Label: action.Label, Literal: true})
	}
	return commonui.Form{Type: commonui.FlatForm, Title: "Actions", Detailed: true, Tabs: []commonui.Tab{{ID: "actions", Label: "Actions", Controls: []commonui.Control{
		{ID: "actions", Label: "Actions", Kind: commonui.List, Choices: choices, SelectAction: true},
	}}}}
}

func readInternalClipboard(ctx context.Context, maxBytes int64) (string, error) {
	command := exec.CommandContext(ctx, "xclip", "-selection", "clipboard", "-out")
	output, err := command.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err = command.Start(); err != nil {
		return "", err
	}
	data, readErr := io.ReadAll(io.LimitReader(output, maxBytes+1))
	if int64(len(data)) > maxBytes || readErr != nil {
		_ = command.Process.Kill()
		_ = command.Wait()
		return "", errors.New("clipboard text too large")
	}
	if err = command.Wait(); err != nil {
		return "", err
	}
	return string(data), nil
}

// typingEcho applies Cthulhu's key, character, word and sentence echo
// settings to reader form entries. Key echo off silences typed text there,
// as it does in application text fields.
func typingEcho(options presentation.Options) commonui.Echo {
	echo := commonui.Echo{Word: options.EnableKeyEcho && options.EnableEchoByWord, Sentence: options.EnableKeyEcho && options.EnableEchoBySentence}
	if options.EnableKeyEcho && (options.EnableEchoByCharacter || options.EnableAlphabeticKeys || options.EnableNumericKeys || options.EnablePunctuationKeys || options.EnableSpace || options.EnableDiacriticalKeys) {
		echo.Character = func(r rune) bool { return presentation.TypedCharacterEchoes(r, options) }
	}
	return echo
}
