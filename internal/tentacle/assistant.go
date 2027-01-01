// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package tentacle

import (
	"context"
	"encoding/json"
	"slices"
	"sync"

	"git.stormux.org/storm/cthulhu/internal/tentaclewire"
)

// assistantConsent retains only the selected grants while the user answers a
// question. The previous lease and all of its effect contexts have ended.
// Session.mutex owns this record.
type assistantConsent struct {
	lease      tentaclewire.RemoteLease
	sequence   uint64
	grants     []string
	lifetime   context.Context
	stopPolicy func() bool
}

func (session *Session) pauseAssistantLocked(request tentaclewire.RemoteOperation) bool {
	lease := tentaclewire.RemoteLease{Lease: request.Lease, Epoch: request.Epoch}
	access := session.remoteLeaseLocked(lease)
	policy := session.manager.remotePolicy
	if policy == nil || access == nil || access.role != "assistant" || request.Sequence <= access.sequence {
		return false
	}
	policy.mutex.Lock()
	defer policy.mutex.Unlock()
	if !policy.available || access.ctx.Err() != nil {
		return false
	}
	paused := &assistantConsent{lease: lease, sequence: request.Sequence, grants: slices.Clone(access.grants), lifetime: policy.ctx}
	session.revokeRemoteLocked("closed", false)
	session.pausedAssistant = paused
	paused.stopPolicy = context.AfterFunc(paused.lifetime, func() {
		session.mutex.Lock()
		defer session.mutex.Unlock()
		if session.pausedAssistant == paused {
			session.clearAssistantConsentLocked("local", true)
		}
	})
	session.log("tentacle assistant paused", "epoch", lease.Epoch)
	return true
}

func (session *Session) clearAssistantConsentLocked(reason string, notify bool) {
	paused := session.pausedAssistant
	if paused == nil {
		return
	}
	session.pausedAssistant = nil
	paused.stopPolicy()
	if notify {
		event := tentaclewire.SessionEvent{Kind: "remote.revoked", Lease: paused.lease.Lease, Epoch: paused.lease.Epoch, Reason: reason}
		if !session.remoteEventLocked(&event) {
			session.failLocked(ErrLimit)
		}
	}
}

// ResumeAssistant is used by the reader after a local form submission. The
// paused lease identifies one single-use consent record, never active access.
func (session *Session) ResumeAssistant(lease tentaclewire.RemoteLease) (tentaclewire.SessionEvent, error) {
	session.mutex.Lock()
	defer session.mutex.Unlock()
	paused := session.pausedAssistant
	policy := session.manager.remotePolicy
	if policy == nil || paused == nil || paused.lease != lease || session.state != Active || session.ctx.Err() != nil {
		return tentaclewire.SessionEvent{}, ErrPermission
	}
	policy.mutex.Lock()
	defer policy.mutex.Unlock()
	if !policy.available || paused.lifetime != policy.ctx || paused.lifetime.Err() != nil {
		return tentaclewire.SessionEvent{}, ErrPermission
	}
	session.clearAssistantConsentLocked("closed", false)
	return session.authorizeRemoteLocked("assistant", paused.grants, paused.lifetime)
}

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

// RevokeAssistant ends active or paused assistant access, leaving Remote
// leases alone. It reports whether access was revoked.
func (session *Session) RevokeAssistant() bool {
	session.mutex.Lock()
	defer session.mutex.Unlock()
	if session.pausedAssistant == nil && (session.remote == nil || session.remote.role != "assistant") {
		return false
	}
	session.revokeRemoteLocked("local", true)
	return true
}
