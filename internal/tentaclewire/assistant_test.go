// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package tentaclewire

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAssistantRoleGrants(t *testing.T) {
	if !ValidRoleGrants("assistant", []string{"screen-capture", "pointer-inject", "keyboard-inject"}) {
		t.Fatal("assistant rejected its own grants")
	}
	for _, grant := range []string{"output-observe", "remote-present", "keyboard-capture", "braille-stream"} {
		if ValidRoleGrants("assistant", []string{grant}) {
			t.Fatal("assistant accepted a Remote grant", grant)
		}
	}
	for _, role := range []string{"controller", "controlled"} {
		for _, grant := range []string{"screen-capture", "pointer-inject"} {
			if ValidRoleGrants(role, []string{grant}) {
				t.Fatal("Remote role accepted an assistant grant", role, grant)
			}
		}
	}
	if !ValidNegotiation(1, []string{"commands", "session-events", "remote-access"}, []string{"screen-capture", "pointer-inject", "keyboard-inject"}) {
		t.Fatal("assistant grants were not negotiable")
	}
	if ValidNegotiation(1, []string{"commands", "session-events"}, []string{"screen-capture"}) {
		t.Fatal("screen capture negotiated without remote-access")
	}
}

func TestAssistantRequests(t *testing.T) {
	lease := strings.Repeat("a", 32)
	operation := RemoteOperation{Lease: lease, Epoch: 1, Sequence: 2}
	if !ValidAssistantCaptureRequest(AssistantCaptureRequest{RemoteOperation: operation, Source: AssistantWindow}) {
		t.Fatal("valid capture rejected")
	}
	if ValidAssistantCaptureRequest(AssistantCaptureRequest{RemoteOperation: operation, Source: "clipboard"}) {
		t.Fatal("clipboard is not an assistant capture source")
	}
	valid := []AssistantPointerRequest{
		{RemoteOperation: operation, Action: "click", X: 10, Y: 20},
		{RemoteOperation: operation, Action: "click", X: 10, Y: 20, Modifier: "control"},
		{RemoteOperation: operation, Action: "double_click", X: 1, Y: 1},
		{RemoteOperation: operation, Action: "drag", X: 1, Y: 1, ToX: 50, ToY: 60},
		{RemoteOperation: operation, Action: "scroll", X: 1, Y: 1, Steps: -3},
	}
	for _, request := range valid {
		if !ValidAssistantPointerRequest(request) {
			t.Fatal("valid pointer request rejected", request)
		}
	}
	invalid := []AssistantPointerRequest{
		{RemoteOperation: operation, Action: "middle_click", X: 1, Y: 1},
		{RemoteOperation: operation, Action: "click", X: -1, Y: 1},
		{RemoteOperation: operation, Action: "click", X: 40000, Y: 1},
		{RemoteOperation: operation, Action: "move", X: 1, Y: 1, Modifier: "shift"},
		{RemoteOperation: operation, Action: "click", X: 1, Y: 1, Modifier: "alt"},
		{RemoteOperation: operation, Action: "click", X: 1, Y: 1, ToX: 3},
		{RemoteOperation: operation, Action: "scroll", X: 1, Y: 1},
		{RemoteOperation: operation, Action: "scroll", X: 1, Y: 1, Steps: 101},
		{RemoteOperation: operation, Action: "click", X: 1, Y: 1, Steps: 1},
		{RemoteOperation: RemoteOperation{Lease: lease, Epoch: 1}, Action: "click", X: 1, Y: 1},
	}
	for _, request := range invalid {
		if ValidAssistantPointerRequest(request) {
			t.Fatal("invalid pointer request accepted", request)
		}
	}
	var decoded AssistantCaptureRequest
	if json.Unmarshal([]byte(`{"lease":"`+lease+`","epoch":1,"sequence":2,"source":"desktop"}`), &decoded) != nil || decoded.Source != AssistantDesktop || decoded.Sequence != 2 {
		t.Fatal("capture request did not decode", decoded)
	}
	if json.Unmarshal([]byte(`{"lease":"`+lease+`","epoch":1,"sequence":2,"source":"desktop","extra":1}`), &decoded) == nil {
		t.Fatal("unknown capture field accepted")
	}
	var pointer AssistantPointerRequest
	if json.Unmarshal([]byte(`{"lease":"`+lease+`","epoch":1,"sequence":3,"action":"click","x":5,"y":6}`), &pointer) != nil || pointer.X != 5 || pointer.Y != 6 {
		t.Fatal("pointer request did not decode", pointer)
	}
	if json.Unmarshal([]byte(`{"lease":"`+lease+`","epoch":1,"sequence":3,"action":"click","x":5}`), &pointer) == nil {
		t.Fatal("pointer request without y accepted")
	}
}

func TestAssistantEvents(t *testing.T) {
	lease := strings.Repeat("b", 32)
	capture := AssistantCapture{Request: 4, Path: "/tmp/cthulhu-capture-1/window.png", Width: 800, Height: 600, Left: 10, Top: 20, ScreenWidth: 1920, ScreenHeight: 1080, Application: "Wizard"}
	if !ValidSessionEvent(SessionEvent{Sequence: 1, Epoch: 1, Kind: "assistant.capture", Lease: lease, Capture: &capture}) {
		t.Fatal("valid capture event rejected")
	}
	failed := AssistantCapture{Request: 4, Error: "Screen capture is unavailable."}
	if !ValidSessionEvent(SessionEvent{Sequence: 1, Epoch: 1, Kind: "assistant.capture", Lease: lease, Capture: &failed}) {
		t.Fatal("failed capture event rejected")
	}
	for _, bad := range []AssistantCapture{
		{Request: 0, Path: "/tmp/a.png", Width: 1, Height: 1},
		{Request: 1, Path: "relative.png", Width: 1, Height: 1},
		{Request: 1, Path: "/tmp/a.png"},
		{Request: 1, Path: "/tmp/a.png", Width: 1, Height: 1, Error: "both"},
		{Request: 1, Error: "bad\x00"},
	} {
		if ValidAssistantCapture(bad) {
			t.Fatal("invalid capture accepted", bad)
		}
	}
	if ValidSessionEvent(SessionEvent{Sequence: 1, Epoch: 1, Kind: "remote.output", Lease: lease, Capture: &capture}) {
		t.Fatal("capture rode on another event kind")
	}
	result := AssistantPointerResult{Request: 5, Error: "The point is outside the active window."}
	if !ValidSessionEvent(SessionEvent{Sequence: 1, Epoch: 1, Kind: "assistant.pointer", Lease: lease, Pointer: &result}) {
		t.Fatal("valid pointer event rejected")
	}
	if ValidSessionEvent(SessionEvent{Sequence: 1, Epoch: 1, Kind: "assistant.pointer", Lease: lease}) {
		t.Fatal("pointer event without result accepted")
	}
}
