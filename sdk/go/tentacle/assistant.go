// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package tentacle

import "git.stormux.org/storm/cthulhu/internal/tentaclewire"

// Assistant leases let a Tentacle see and operate the local desktop for its
// own user after reader-owned consent (role "assistant"). Call
// "assistant.capture" with AssistantCaptureRequest and wait for the
// "assistant.capture" session event whose Capture.Request equals the request
// Sequence; the PNG at Capture.Path belongs to the child, which deletes it.
// Call "assistant.pointer" with AssistantPointerRequest and wait for the
// "assistant.pointer" event. Keys use "remote.key" with the same lease. All
// operations of one lease share a single increasing Sequence.
type AssistantCaptureRequest = tentaclewire.AssistantCaptureRequest
type AssistantCapture = tentaclewire.AssistantCapture
type AssistantPointerRequest = tentaclewire.AssistantPointerRequest
type AssistantPointerResult = tentaclewire.AssistantPointerResult

const (
	AssistantDesktop = tentaclewire.AssistantDesktop
	AssistantWindow  = tentaclewire.AssistantWindow
	AssistantObject  = tentaclewire.AssistantObject
)

func AssistantGrants() []string { return tentaclewire.AssistantGrants() }

func ValidAssistantPointerRequest(request AssistantPointerRequest) bool {
	return tentaclewire.ValidAssistantPointerRequest(request)
}
