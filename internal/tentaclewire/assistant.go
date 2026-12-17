// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package tentaclewire

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"unicode/utf8"
)

// Assistant capture sources. Window and object follow the X11 foreground at
// capture time; desktop is the whole root window.
const (
	AssistantDesktop = "desktop"
	AssistantWindow  = "window"
	AssistantObject  = "object"
)

// AssistantQueueSize bounds admitted capture and pointer work per lease,
// counting queued and in-flight requests until their Release.
const AssistantQueueSize = 8

const maxAssistantCoordinate = 32767

// AssistantCaptureRequest asks the reader to capture pixels for the current
// assistant lease. The result arrives later as an assistant.capture event whose
// Request equals this operation's Sequence, so slow captures never hold an RPC.
type AssistantCaptureRequest struct {
	RemoteOperation
	Source string `json:"source"`
}

// AssistantCapture is a private PNG written by the reader with mode 0600.
// Left and Top give the image origin in root pixels, so a point in the image
// maps to the screen by adding them. The child owns and deletes the file.
// Error is a short generic reason; Path is empty when it is set.
type AssistantCapture struct {
	Request      uint64 `json:"request"`
	Path         string `json:"path,omitempty"`
	Width        int    `json:"width,omitempty"`
	Height       int    `json:"height,omitempty"`
	Left         int    `json:"left,omitempty"`
	Top          int    `json:"top,omitempty"`
	ScreenWidth  int    `json:"screen_width,omitempty"`
	ScreenHeight int    `json:"screen_height,omitempty"`
	Application  string `json:"application,omitempty"`
	Error        string `json:"error,omitempty"`
}

// AssistantPointerRequest is one pointer effect in absolute root pixels. The
// reader limits effects to the client rectangle of the current foreground
// window and refuses them while physical keys or buttons are held. Scroll
// Steps move down when positive and up when negative.
type AssistantPointerRequest struct {
	RemoteOperation
	Action   string `json:"action"`
	X        int    `json:"x"`
	Y        int    `json:"y"`
	ToX      int    `json:"to_x,omitempty"`
	ToY      int    `json:"to_y,omitempty"`
	Steps    int    `json:"steps,omitempty"`
	Modifier string `json:"modifier,omitempty"`
}

// AssistantPointerResult acknowledges one pointer request after the effect or
// its refusal. Error is empty on success and a short generic reason otherwise.
type AssistantPointerResult struct {
	Request uint64 `json:"request"`
	Error   string `json:"error,omitempty"`
}

func ValidAssistantPointerResult(result AssistantPointerResult) bool {
	return result.Request != 0 && len(result.Error) <= 256 && utf8.ValidString(result.Error) && validFormText(result.Error)
}

// AssistantPointerActions are the supported pointer effects.
func AssistantPointerActions() []string {
	return []string{"move", "click", "double_click", "right_click", "drag", "scroll"}
}

func ValidAssistantSource(source string) bool {
	return source == AssistantDesktop || source == AssistantWindow || source == AssistantObject
}

func ValidAssistantCaptureRequest(request AssistantCaptureRequest) bool {
	return len(request.Lease) == 32 && request.Epoch != 0 && request.Sequence != 0 && ValidAssistantSource(request.Source)
}

func ValidAssistantPointerRequest(request AssistantPointerRequest) bool {
	if len(request.Lease) != 32 || request.Epoch == 0 || request.Sequence == 0 || !slices.Contains(AssistantPointerActions(), request.Action) {
		return false
	}
	inside := func(value int) bool { return value >= 0 && value <= maxAssistantCoordinate }
	if !inside(request.X) || !inside(request.Y) {
		return false
	}
	if request.Modifier != "" && (request.Modifier != "shift" && request.Modifier != "control" || request.Action != "click") {
		return false
	}
	if request.Action == "drag" {
		if !inside(request.ToX) || !inside(request.ToY) {
			return false
		}
	} else if request.ToX != 0 || request.ToY != 0 {
		return false
	}
	if request.Action == "scroll" {
		return request.Steps != 0 && request.Steps >= -100 && request.Steps <= 100
	}
	return request.Steps == 0
}

func ValidAssistantCapture(capture AssistantCapture) bool {
	if capture.Request == 0 || len(capture.Error) > 256 || !utf8.ValidString(capture.Error) || !validFormText(capture.Error) ||
		len(capture.Application) > 256 || !utf8.ValidString(capture.Application) || !validFormText(capture.Application) {
		return false
	}
	if capture.Error != "" {
		return capture.Path == "" && capture.Width == 0 && capture.Height == 0
	}
	return capture.Path != "" && len(capture.Path) <= 4096 && filepath.IsAbs(capture.Path) && utf8.ValidString(capture.Path) &&
		capture.Width > 0 && capture.Height > 0 && capture.Width <= maxAssistantCoordinate && capture.Height <= maxAssistantCoordinate &&
		capture.Left >= 0 && capture.Top >= 0 && capture.ScreenWidth >= 0 && capture.ScreenHeight >= 0
}

// UnmarshalJSON requires every operation field, like the Remote key request.
func (request *AssistantCaptureRequest) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if DecodeStrict(data, &fields) != nil || len(fields) != 4 || fields["lease"] == nil || fields["epoch"] == nil || fields["sequence"] == nil || fields["source"] == nil {
		return ErrProtocol
	}
	type plain AssistantCaptureRequest
	var value plain
	if DecodeStrict(data, &value) != nil || !ValidAssistantCaptureRequest(AssistantCaptureRequest(value)) {
		return ErrProtocol
	}
	*request = AssistantCaptureRequest(value)
	return nil
}

func (request *AssistantPointerRequest) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if DecodeStrict(data, &fields) != nil || fields["lease"] == nil || fields["epoch"] == nil || fields["sequence"] == nil || fields["action"] == nil || fields["x"] == nil || fields["y"] == nil {
		return ErrProtocol
	}
	type plain AssistantPointerRequest
	var value plain
	if DecodeStrict(data, &value) != nil || !ValidAssistantPointerRequest(AssistantPointerRequest(value)) {
		return ErrProtocol
	}
	*request = AssistantPointerRequest(value)
	return nil
}
