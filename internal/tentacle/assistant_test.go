// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package tentacle

import (
	"testing"

	"git.stormux.org/storm/cthulhu/internal/tentaclewire"
)

func assistantOperation(lease tentaclewire.RemoteLease, sequence uint64) tentaclewire.RemoteOperation {
	return tentaclewire.RemoteOperation{Lease: lease.Lease, Epoch: lease.Epoch, Sequence: sequence}
}

func TestAssistantMailboxAndEvents(t *testing.T) {
	manager := testManager(t, DefaultLimits(), nil)
	session := startSessionSDK(t, manager, "go", "assistant", "keyboard-inject", "screen-capture", "pointer-inject")
	lease := speechFixtureLease(t, session, "assistant", []string{"screen-capture", "pointer-inject", "keyboard-inject"})
	capture := tentaclewire.AssistantCaptureRequest{RemoteOperation: assistantOperation(lease, 1), Source: tentaclewire.AssistantWindow}
	if _, code := remoteCall(t, session, "assistant.capture", capture); code != -32601 {
		t.Fatal("capture admitted without a reader owner", code)
	}
	deliveries := session.EnableAssistant()
	if _, code := remoteCall(t, session, "assistant.capture", capture); code != 0 {
		t.Fatal("valid capture was not admitted", code)
	}
	delivery := <-deliveries
	if delivery.Capture == nil || delivery.Pointer != nil || delivery.Sequence != 1 || delivery.Lease != lease || delivery.Context.Err() != nil {
		t.Fatal("capture delivery changed identity or lifetime", delivery)
	}
	if _, code := remoteCall(t, session, "assistant.capture", capture); code != -32001 {
		t.Fatal("replayed capture was admitted", code)
	}
	pointer := tentaclewire.AssistantPointerRequest{RemoteOperation: assistantOperation(lease, 2), Action: "click", X: 10, Y: 10}
	if _, code := remoteCall(t, session, "assistant.pointer", pointer); code != 0 {
		t.Fatal("valid pointer request was not admitted", code)
	}
	second := <-deliveries
	if second.Pointer == nil || second.Pointer.Action != "click" || second.Sequence != 2 {
		t.Fatal("pointer delivery changed", second)
	}
	result := tentaclewire.AssistantCapture{Request: 1, Error: "Screen capture is unavailable."}
	if err := session.PublishAssistantCapture(lease, result); err != nil {
		t.Fatal("capture result was not published", err)
	}
	if err := session.PublishAssistantPointer(lease, tentaclewire.AssistantPointerResult{Request: 2}); err != nil {
		t.Fatal("pointer result was not published", err)
	}
	delivery.Release()
	delivery.Release()
	second.Release()
	session.mutex.Lock()
	items := session.remote.assistantItems
	session.mutex.Unlock()
	if items != 0 {
		t.Fatal("released assistant work retained capacity", items)
	}
	if !session.RevokeAssistant() {
		t.Fatal("assistant lease was not revoked")
	}
	if session.RevokeAssistant() {
		t.Fatal("revoking twice reported another lease")
	}
	if err := session.PublishAssistantCapture(lease, result); err == nil {
		t.Fatal("revoked lease received a capture")
	}
}

func TestAssistantPermissions(t *testing.T) {
	manager := testManager(t, DefaultLimits(), nil)
	session := startSessionSDK(t, manager, "go", "assistant-permissions", "keyboard-inject", "screen-capture", "pointer-inject")
	session.EnableAssistant()
	lease := speechFixtureLease(t, session, "assistant", []string{"screen-capture"})
	pointer := tentaclewire.AssistantPointerRequest{RemoteOperation: assistantOperation(lease, 1), Action: "click", X: 1, Y: 1}
	if _, code := remoteCall(t, session, "assistant.pointer", pointer); code != -32001 {
		t.Fatal("capture-only lease moved the pointer", code)
	}
	remote := speechFixtureLease(t, session, "controlled", []string{"keyboard-inject"})
	capture := tentaclewire.AssistantCaptureRequest{RemoteOperation: assistantOperation(remote, 1), Source: tentaclewire.AssistantDesktop}
	if _, code := remoteCall(t, session, "assistant.capture", capture); code != -32001 {
		t.Fatal("Remote lease captured the screen", code)
	}
	if session.RevokeAssistant() {
		t.Fatal("assistant stop revoked a Remote lease")
	}
	if _, err := session.AuthorizeRemote("controlled", []string{"screen-capture"}); err == nil {
		t.Fatal("Remote role was granted screen capture")
	}
	plain := startSessionSDK(t, manager, "go", "no-capture")
	if _, err := plain.AuthorizeRemote("assistant", []string{"screen-capture"}); err == nil {
		t.Fatal("assistant consent exceeded installed grants")
	}
}
