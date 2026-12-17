// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package tentacle

import (
	"context"
	"encoding/json"
	"sync"

	"git.stormux.org/storm/cthulhu/internal/tentaclewire"
)

// AssistantDelivery is admitted assistant work, not evidence of an effect.
// The reader owner must recheck the lease grant and focus/lock policy right
// before capturing or moving the pointer. Exactly one of Capture or Pointer
// is set. Release returns admission capacity and is idempotent.
type AssistantDelivery struct {
	Context  context.Context
	Lease    tentaclewire.RemoteLease
	Sequence uint64
	Capture  *tentaclewire.AssistantCaptureRequest
	Pointer  *tentaclewire.AssistantPointerRequest
	Release  func()
}

// EnableAssistant attaches one reader-owned mailbox. It grants no authority;
// without it assistant.capture and assistant.pointer stay owner-unavailable.
func (session *Session) EnableAssistant() <-chan AssistantDelivery {
	session.mutex.Lock()
	defer session.mutex.Unlock()
	if session.assistant == nil {
		session.assistant = make(chan AssistantDelivery, tentaclewire.AssistantQueueSize)
	}
	return session.assistant
}

func (session *Session) assistantLocked(method string, params json.RawMessage) (any, *RPCError) {
	invalid := &RPCError{Code: -32602, Message: "Invalid session parameters"}
	denied := &RPCError{Code: -32001, Message: "Session permission denied"}
	delivery := AssistantDelivery{}
	grant := "screen-capture"
	if method == "assistant.capture" {
		var request tentaclewire.AssistantCaptureRequest
		if decodeStrict(params, &request) != nil {
			return nil, invalid
		}
		delivery.Capture = &request
		delivery.Lease = tentaclewire.RemoteLease{Lease: request.Lease, Epoch: request.Epoch}
		delivery.Sequence = request.Sequence
	} else {
		var request tentaclewire.AssistantPointerRequest
		if decodeStrict(params, &request) != nil {
			return nil, invalid
		}
		grant = "pointer-inject"
		delivery.Pointer = &request
		delivery.Lease = tentaclewire.RemoteLease{Lease: request.Lease, Epoch: request.Epoch}
		delivery.Sequence = request.Sequence
	}
	access := session.remoteAccessLocked(delivery.Lease, grant)
	if access == nil || access.role != "assistant" || delivery.Sequence <= access.sequence {
		return nil, denied
	}
	if session.assistant == nil {
		return nil, &RPCError{Code: -32601, Message: "Assistant owner unavailable"}
	}
	if access.assistantItems >= tentaclewire.AssistantQueueSize {
		// Busy is ordinary back-pressure: the child waits for earlier results.
		return nil, &RPCError{Code: -32002, Message: "Assistant queue full"}
	}
	access.assistantItems++
	access.sequence = delivery.Sequence
	var released sync.Once
	delivery.Context = access.ctx
	delivery.Release = func() {
		released.Do(func() {
			session.mutex.Lock()
			defer session.mutex.Unlock()
			if session.remote == access {
				access.assistantItems--
			}
		})
	}
	select {
	case session.assistant <- delivery:
		return struct{}{}, nil
	default:
		access.assistantItems--
		return nil, &RPCError{Code: -32002, Message: "Assistant queue full"}
	}
}

// PublishAssistantCapture sends a capture result to the lease that requested
// it. A revoked or replaced lease receives nothing; the caller then deletes
// the file itself.
func (session *Session) PublishAssistantCapture(lease tentaclewire.RemoteLease, capture tentaclewire.AssistantCapture) error {
	if !tentaclewire.ValidAssistantCapture(capture) {
		return ErrProtocol
	}
	session.mutex.Lock()
	defer session.mutex.Unlock()
	access := session.remoteAccessLocked(lease, "screen-capture")
	if access == nil || access.role != "assistant" {
		return ErrPermission
	}
	event := tentaclewire.SessionEvent{Kind: "assistant.capture", Lease: lease.Lease, Epoch: lease.Epoch, Capture: &capture}
	if !session.remoteEventLocked(&event) {
		session.failLocked(ErrLimit)
		return ErrLimit
	}
	return nil
}

// PublishAssistantPointer acknowledges a pointer request to its lease.
func (session *Session) PublishAssistantPointer(lease tentaclewire.RemoteLease, result tentaclewire.AssistantPointerResult) error {
	if !tentaclewire.ValidAssistantPointerResult(result) {
		return ErrProtocol
	}
	session.mutex.Lock()
	defer session.mutex.Unlock()
	access := session.remoteAccessLocked(lease, "pointer-inject")
	if access == nil || access.role != "assistant" {
		return ErrPermission
	}
	event := tentaclewire.SessionEvent{Kind: "assistant.pointer", Lease: lease.Lease, Epoch: lease.Epoch, Pointer: &result}
	if !session.remoteEventLocked(&event) {
		session.failLocked(ErrLimit)
		return ErrLimit
	}
	return nil
}

// RevokeAssistant ends the current lease when it belongs to the assistant
// role, leaving Remote leases alone. It reports whether one was revoked.
func (session *Session) RevokeAssistant() bool {
	session.mutex.Lock()
	defer session.mutex.Unlock()
	if session.remote == nil || session.remote.role != "assistant" {
		return false
	}
	session.revokeRemoteLocked("local", true)
	return true
}
