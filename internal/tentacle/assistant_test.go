// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package tentacle

import (
	"encoding/json"
	"slices"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/tentaclewire"
)

func TestAssistantConsentPauseResume(t *testing.T) {
	manager := testManager(t, DefaultLimits(), nil)
	policy := NewRemotePolicy()
	if err := manager.UseRemotePolicy(policy); err != nil {
		t.Fatal(err)
	}
	session := startSessionSDK(t, manager, "go", "assistant-pause", "screen-capture", "pointer-inject", "keyboard-inject")
	foreign := startSessionSDK(t, manager, "go", "other-assistant", "screen-capture")
	grants := []string{"screen-capture", "keyboard-inject"}
	lease := speechFixtureLease(t, session, "assistant", grants)
	for range 2 {
		lifetime, err := session.RemoteContext(lease, "keyboard-inject")
		if err != nil {
			t.Fatal(err)
		}
		session.EnableAssistant()
		capture := tentaclewire.AssistantCaptureRequest{RemoteOperation: assistantOperation(lease, 1), Source: tentaclewire.AssistantDesktop}
		if _, code := remoteCall(t, session, "assistant.capture", capture); code != 0 {
			t.Fatal("could not queue capture", code)
		}
		if _, code := remoteCall(t, session, "assistant.pause", assistantOperation(lease, 2)); code != 0 {
			t.Fatal("could not pause", code)
		}
		if lifetime.Err() == nil {
			t.Fatal("pause retained a live effect context")
		}
		// The keyboard owner's asynchronous retirement must not discard consent.
		session.RevokeRemoteEpoch(lease.Epoch)
		capture.Sequence = 3
		if _, code := remoteCall(t, session, "assistant.capture", capture); code != -32001 {
			t.Fatal("paused capture was admitted", code)
		}
		if _, code := remoteCall(t, session, "remote.heartbeat", assistantOperation(lease, 3)); code != -32001 {
			t.Fatal("paused heartbeat was admitted", code)
		}
		if _, err := foreign.ResumeAssistant(lease); err == nil {
			t.Fatal("foreign session resumed consent")
		}
		action, err := session.ResumeAssistant(lease)
		if err != nil || action.Epoch <= lease.Epoch || !slices.Equal(action.Grants, grants) {
			t.Fatal("consent did not resume with the original grants", action, err)
		}
		if _, err := session.ResumeAssistant(lease); err == nil {
			t.Fatal("paused consent was reusable")
		}
		invokeSessionSDK(t, session, "event", nil)
		if _, code := remoteCall(t, session, "remote.open", tentaclewire.RemoteOpen{Action: action.Action, Epoch: action.Epoch, Role: action.Role, Grants: append(slices.Clone(grants), "pointer-inject")}); code != -32001 {
			t.Fatal("resumed task obtained an unselected permission", code)
		}
		raw, code := remoteCall(t, session, "remote.open", tentaclewire.RemoteOpen{Action: action.Action, Epoch: action.Epoch, Role: action.Role, Grants: grants})
		if code != 0 || json.Unmarshal(raw, &lease) != nil {
			t.Fatal("could not open resumed lease", code)
		}
	}
	if _, code := remoteCall(t, session, "remote.close", assistantOperation(lease, 1)); code != 0 {
		t.Fatal("could not finish task", code)
	}
	if _, err := session.ResumeAssistant(lease); err == nil {
		t.Fatal("completed task retained consent")
	}
}

func TestAssistantPausedConsentRevocation(t *testing.T) {
	for _, reason := range []string{"stop", "lock", "close", "interaction", "replacement", "disable"} {
		t.Run(reason, func(t *testing.T) {
			manager := testManager(t, DefaultLimits(), nil)
			policy := NewRemotePolicy()
			if err := manager.UseRemotePolicy(policy); err != nil {
				t.Fatal(err)
			}
			session := startSessionSDK(t, manager, "go", "paused-assistant", "screen-capture")
			lease := speechFixtureLease(t, session, "assistant", []string{"screen-capture"})
			if _, code := remoteCall(t, session, "assistant.pause", assistantOperation(lease, 1)); code != 0 {
				t.Fatal("pause failed", code)
			}
			switch reason {
			case "stop":
				if !session.RevokeAssistant() {
					t.Fatal("stop ignored paused consent")
				}
			case "lock":
				policy.SetAvailable(false)
				policy.SetAvailable(true)
			case "close":
				if _, code := remoteCall(t, session, "remote.close", assistantOperation(lease, 2)); code != 0 {
					t.Fatal("close failed", code)
				}
			case "interaction":
				session.RevokeRemoteInteractionEpoch(lease.Epoch)
			case "replacement":
				approval, err := session.BeginRemoteApproval("assistant", []string{"screen-capture"})
				if err != nil {
					t.Fatal(err)
				}
				approval.Cancel()
			case "disable":
				session.Disable()
			}
			if _, err := session.ResumeAssistant(lease); err == nil {
				t.Fatal("revoked consent resumed")
			}
		})
	}
}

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
