// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"context"
	"errors"
	"image"
	"time"

	"git.stormux.org/storm/cthulhu/internal/ocr"
	"git.stormux.org/storm/cthulhu/internal/tentaclewire"
)

type tentacleAutomation interface {
	tentacleApplication
	ApplicationBounds(string, uint64) (image.Rectangle, error)
	AutomationTimestamp(context.Context, uint64, string) (uint32, error)
	SetOCRReview(context.Context, bool) error
	AutomationAction(context.Context, uint64, string, image.Rectangle, tentaclewire.AutomationAction) error
	MoveAutomationPointer(context.Context, uint64, string, image.Rectangle, image.Point) error
}

func (runtime *tentacleRuntime) automationCurrent(ctx context.Context, command tentacleCommand) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if runtime.automation == nil || command.window == 0 || !tentaclewire.ValidApplication(command.application) || runtime.output == nil || runtime.output.gate == nil || runtime.output.gate.Locked() || runtime.output.gate.Suspended() {
		return errors.New("application automation unavailable")
	}
	window, err := runtime.automation.ApplicationWindow(command.application)
	if err != nil || window != command.window {
		return errors.New("application focus changed")
	}
	if !command.bounds.Empty() {
		bounds, err := runtime.automation.ApplicationBounds(command.application, command.window)
		if err != nil || bounds != command.bounds {
			return errors.New("application geometry changed")
		}
	}
	if command.foreground.Epoch != 0 && runtime.ocr != nil && runtime.ocr.foreground != nil && runtime.ocr.foreground.Foreground() != command.foreground {
		return errors.New("application foreground changed")
	}
	return nil
}

// Runs on the joined interaction worker, never on the input consumer. A command
// keeps its original foreground identity across child RPC and every delayed step.
func (runtime *tentacleRuntime) runAutomation(ctx context.Context, command tentacleCommand, request tentaclewire.Automation) error {
	if !command.automationAllowed || !tentaclewire.ValidAutomation(request) {
		return errors.New("invalid automation")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := runtime.automationCurrent(ctx, command); err != nil {
		return err
	}
	if command.bounds.Empty() {
		bounds, err := runtime.automation.ApplicationBounds(command.application, command.window)
		if err != nil {
			return err
		}
		command.bounds = bounds
	}
	var target ocrAutomationTarget
	for i, a := range request.Actions {
		if a.Kind == "ocr-route" {
			if i != 0 || runtime.ocr == nil {
				return errors.New("OCR target unavailable")
			}
			var err error
			target, err = runtime.ocr.prepareAutomationTarget(ctx, command.window)
			if err != nil {
				return err
			}
		}
	}
	if runtime.ocr != nil {
		runtime.ocr.Retire()
	}
	// Acknowledged by the native owner only after the complete shortcut releases.
	if err := runtime.automation.SetOCRReview(ctx, false); err != nil {
		return err
	}
	for _, a := range request.Actions {
		if err := runtime.automationCurrent(ctx, command); err != nil {
			return err
		}
		var err error
		switch a.Kind {
		case "tone":
			// Feedback failure must not prevent the requested application action.
			if runtime.feedback != nil {
				_ = runtime.feedback(ctx)
			} else {
				_ = runtime.automation.AutomationAction(ctx, command.window, command.application, command.bounds, a)
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
		case "ocr-route":
			if err = target.validate(ctx); err == nil {
				err = runtime.automation.MoveAutomationPointer(ctx, command.window, command.application, command.bounds, target.point)
			}
		case "ocr-dismiss": // Already retired synchronously before input release.
		case "ocr-scan":
			if runtime.ocr == nil {
				return errors.New("OCR unavailable")
			}
			stamp, stampErr := runtime.automation.AutomationTimestamp(ctx, command.window, command.application)
			if stampErr != nil {
				return stampErr
			}
			err = runtime.ocr.ScanAutomation(command.window, stamp)
		case "delay":
			timer := time.NewTimer(time.Duration(a.Milliseconds) * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		default:
			err = runtime.automation.AutomationAction(ctx, command.window, command.application, command.bounds, a)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// AutomationTarget copies only the cursor position and validates fresh pixels.
// It never exports OCR text or an unrestricted reader command interface.
type ocrAutomationTarget struct {
	point   image.Point
	session *ocrSession
	request ocrActivateRequest
}

func (target ocrAutomationTarget) validate(ctx context.Context) error {
	return target.session.validateActivation(ctx, target.request)
}
func (session *ocrSession) AutomationTarget(ctx context.Context, window uint64) (image.Point, error) {
	target, err := session.prepareAutomationTarget(ctx, window)
	return target.point, err
}
func (session *ocrSession) prepareAutomationTarget(ctx context.Context, window uint64) (ocrAutomationTarget, error) {
	session.mu.Lock()
	if session.cursor == nil || session.refreshing || session.refreshFailed || session.activating || !session.currentLocked(session.job) || session.job.kind == ocr.ClipboardSource || session.job.foreground.Client.Window != window {
		session.mu.Unlock()
		return ocrAutomationTarget{}, errors.New("OCR target unavailable; refresh the result")
	}
	word, ok := session.cursor.CurrentWord()
	request := ocrActivateRequest{job: session.job, word: word, capture: session.pixels}
	session.mu.Unlock()
	if !ok {
		return ocrAutomationTarget{}, errors.New("move to a recognized word")
	}
	if err := session.validateActivation(ctx, request); err != nil {
		return ocrAutomationTarget{}, err
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	if !session.currentLocked(request.job) {
		return ocrAutomationTarget{}, ocr.ErrSourceChanged
	}
	bounds, ok := request.capture.Transform.ScreenRectangle(word.Bounds)
	if !ok {
		return ocrAutomationTarget{}, errors.New("OCR word has no screen position")
	}
	return ocrAutomationTarget{point: image.Pt(bounds.Min.X+(bounds.Dx()-1)/2, bounds.Min.Y+(bounds.Dy()-1)/2), session: session, request: request}, nil
}

func (session *ocrSession) ScanAutomation(window uint64, timestamp uint32) error {
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.foreground == nil || session.foreground.Foreground().Client.Window != window || session.ctx == nil || session.ctx.Err() != nil || session.gate.Locked() || session.gate.Suspended() {
		return errors.New("OCR foreground unavailable")
	}
	session.requestLocked(ocr.WindowSource, timestamp)
	return nil
}
