// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/ocr"
	"git.stormux.org/storm/cthulhu/internal/platform/xorg"
	"git.stormux.org/storm/cthulhu/internal/tentacle"
	"git.stormux.org/storm/cthulhu/internal/tentaclewire"
)

// assistantPointer is the native pointer owner (Xorg only).
type assistantPointer interface {
	AssistantForeground() (uint64, string, image.Rectangle, error)
	AssistantPointer(context.Context, tentaclewire.AssistantPointerRequest) error
}

// assistantShot is one private capture file for a Tentacle.
type assistantShot struct {
	path        string
	width       int
	height      int
	bounds      image.Rectangle
	screen      image.Rectangle
	application string
}

// TentacleCapture captures pixels for a Tentacle without starting OCR review
// or touching its job, cursor or input state. Window and object captures
// belong to the X11 foreground at the time of the call.
func (session *ocrSession) TentacleCapture(ctx context.Context, kind ocr.SourceKind) (ocr.Capture, error) {
	if session == nil || session.capture == nil || session.foreground == nil {
		return ocr.Capture{}, ocr.ErrCapture
	}
	session.mu.Lock()
	if session.gate == nil || session.gate.Locked() || session.gate.Suspended() {
		session.mu.Unlock()
		return ocr.Capture{}, ocr.ErrCapture
	}
	foreground := session.foreground.Foreground()
	focusCurrent := session.focus.Valid() && session.focusForeground == foreground.Client.Window
	session.mu.Unlock()
	if !foreground.Client.Known || foreground.Client.Window == 0 {
		return ocr.Capture{}, ocr.ErrSource
	}
	request := ocr.CaptureRequest{Kind: kind, Foreground: foreground.Client.Window, Generation: 1}
	if kind == ocr.ObjectSource {
		if session.geometry == nil || session.interest == nil || !focusCurrent {
			return ocr.Capture{}, ocr.ErrSource
		}
		interest, err := session.interest.ObjectOfInterest(ctx)
		if err != nil {
			return ocr.Capture{}, err
		}
		var zone *atspi.Rectangle
		if interest.HasZone {
			zone = &interest.Zone
		}
		geometry, err := session.geometry.CaptureOCRGeometry(ctx, interest.Object, zone)
		if err != nil {
			return ocr.Capture{}, err
		}
		if geometry.Foreground != foreground {
			return ocr.Capture{}, ocr.ErrSourceChanged
		}
		request.Bounds = geometry.ScreenBounds
	}
	return session.capture.Capture(ctx, request)
}

// captureForTentacle writes a capture as a 0600 PNG in a fresh private
// directory. The caller owns the directory until it is handed to a child.
func (runtime *tentacleRuntime) captureForTentacle(ctx context.Context, source, root string) (assistantShot, error) {
	if runtime.ocr == nil || !tentaclewire.ValidAssistantSource(source) {
		return assistantShot{}, ocr.ErrCapture
	}
	kind := map[string]ocr.SourceKind{tentaclewire.AssistantDesktop: ocr.DesktopSource, tentaclewire.AssistantWindow: ocr.WindowSource, tentaclewire.AssistantObject: ocr.ObjectSource}[source]
	capture, err := runtime.ocr.TentacleCapture(ctx, kind)
	if err != nil {
		return assistantShot{}, err
	}
	if capture.Pixels == nil || capture.Pixels.Bounds().Empty() {
		return assistantShot{}, ocr.ErrCapture
	}
	directory, err := os.MkdirTemp("", "cthulhu-capture-*")
	if err != nil {
		return assistantShot{}, err
	}
	path := filepath.Join(directory, source+".png")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err == nil {
		err = png.Encode(file, capture.Pixels)
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
	}
	if err != nil {
		_ = os.RemoveAll(directory)
		return assistantShot{}, err
	}
	shot := assistantShot{path: path, width: capture.Pixels.Bounds().Dx(), height: capture.Pixels.Bounds().Dy(),
		bounds: capture.SourceBounds, screen: capture.ScreenBounds}
	if pointer, ok := runtime.automation.(assistantPointer); ok {
		if _, application, _, foregroundErr := pointer.AssistantForeground(); foregroundErr == nil {
			shot.application = application
		}
	}
	return shot, nil
}

// assistantFailure keeps child-visible reasons short and free of private data.
func assistantFailure(err error) string {
	switch {
	case errors.Is(err, ocr.ErrSource), errors.Is(err, ocr.ErrSourceChanged):
		return "The screen changed or nothing is focused."
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "The request was cancelled."
	}
	return "Screen capture is unavailable."
}

// startAssistant attaches the assistant owner for a session installed with
// screen-capture or pointer-inject. Every effect rechecks the lease grant and
// the lock, handoff and reader-UI policy immediately before it happens.
func (runtime *tentacleRuntime) startAssistant(ctx context.Context, session *tentacle.Session) <-chan struct{} {
	done := make(chan struct{})
	owner := runtime.output
	grants := session.RemoteGrants()
	if owner == nil || owner.gate == nil || runtime.remotePolicy == nil ||
		!slices.Contains(grants, "screen-capture") && !slices.Contains(grants, "pointer-inject") {
		close(done)
		return done
	}
	requests := session.EnableAssistant()
	allowed := func() bool {
		owner.gate.mutex.Lock()
		defer owner.gate.mutex.Unlock()
		return !owner.gate.Locked() && !owner.gate.Suspended() && !owner.gate.InternalUIActive()
	}
	go func() {
		defer close(done)
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		stop := context.AfterFunc(session.OutputContext(), cancel)
		defer stop()
		// Per-lease directory retains ownership of every screenshot even
		// when the child never receives its event or dies before deleting it.
		var captureRoot string
		var leaseContext context.Context
		var leaseDone <-chan struct{}
		cleanup := func() {
			if captureRoot != "" {
				_ = os.RemoveAll(captureRoot)
				captureRoot = ""
			}
			leaseContext, leaseDone = nil, nil
		}
		defer cleanup()
		for {
			select {
			case <-ctx.Done():
				return
			case <-leaseDone:
				cleanup()
			case delivery := <-requests:
				if delivery.Context != leaseContext {
					cleanup()
					leaseContext = delivery.Context
					leaseDone = leaseContext.Done()
				}
				if delivery.Capture != nil && captureRoot == "" {
					var err error
					captureRoot, err = os.MkdirTemp("", "cthulhu-assistant-")
					if err != nil {
						_ = session.PublishAssistantCapture(delivery.Lease, tentaclewire.AssistantCapture{
							Request: delivery.Sequence, Error: assistantFailure(err),
						})
						delivery.Release()
						continue
					}
				}
				runtime.runAssistant(ctx, session, delivery, allowed, captureRoot)
			}
		}
	}()
	return done
}

func (runtime *tentacleRuntime) runAssistant(ctx context.Context, session *tentacle.Session, delivery tentacle.AssistantDelivery, allowed func() bool, captureRoot string) {
	defer delivery.Release()
	if delivery.Context == nil || delivery.Context.Err() != nil {
		return
	}
	work, cancel := context.WithTimeout(delivery.Context, 5*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	if delivery.Capture != nil {
		result := tentaclewire.AssistantCapture{Request: delivery.Sequence}
		var shot assistantShot
		var err error
		if _, leaseErr := session.RemoteContext(delivery.Lease, "screen-capture"); leaseErr != nil || !allowed() {
			err = tentacle.ErrPermission
		} else {
			shot, err = runtime.captureForTentacle(work, delivery.Capture.Source, captureRoot)
		}
		if err != nil {
			runtime.logger.Debug("assistant capture failed", "session", session.Identity(), "error", err)
			result.Error = assistantFailure(err)
		} else {
			result.Path, result.Width, result.Height = shot.path, shot.width, shot.height
			result.Left, result.Top = shot.bounds.Min.X, shot.bounds.Min.Y
			result.ScreenWidth, result.ScreenHeight = shot.screen.Dx(), shot.screen.Dy()
			result.Application = shot.application
		}
		if publishErr := session.PublishAssistantCapture(delivery.Lease, result); publishErr != nil && shot.path != "" {
			_ = os.RemoveAll(filepath.Dir(shot.path))
		}
		return
	}
	if delivery.Pointer == nil {
		return
	}
	pointer, ok := runtime.automation.(assistantPointer)
	if _, leaseErr := session.RemoteContext(delivery.Lease, "pointer-inject"); leaseErr != nil || !ok || !allowed() {
		session.RevokeRemoteEpoch(delivery.Lease.Epoch)
		return
	}
	result := tentaclewire.AssistantPointerResult{Request: delivery.Sequence}
	if err := pointer.AssistantPointer(work, *delivery.Pointer); err != nil {
		// The lease stays open so the child can correct itself.
		runtime.logger.Debug("assistant pointer refused", "session", session.Identity(), "action", delivery.Pointer.Action, "error", err)
		result.Error = "The pointer action was refused. Physical input may be held or the window changed."
		if errors.Is(err, xorg.ErrAssistantOutside) {
			result.Error = "The point is outside the active window."
		}
	}
	_ = session.PublishAssistantPointer(delivery.Lease, result)
}

// StopControl revokes active and paused assistant access. It is the core emergency
// stop and needs no cooperation from the child. Remote leases keep their own
// disconnect workflow.
func (runtime *tentacleRuntime) StopControl() bool {
	if runtime == nil {
		return false
	}
	runtime.mutex.Lock()
	sessions := slices.Clone(runtime.sessions)
	runtime.mutex.Unlock()
	stopped := false
	for _, session := range sessions {
		if session.RevokeAssistant() {
			stopped = true
		}
	}
	return stopped
}
