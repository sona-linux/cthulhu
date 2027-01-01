// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/tentacle"
	"git.stormux.org/storm/cthulhu/internal/tentaclewire"
	sdk "git.stormux.org/storm/cthulhu/sdk/go/tentacle"
)

func TestAssistantConsentPeer(t *testing.T) {
	if os.Args[len(os.Args)-1] != "assistant-consent-peer" {
		return
	}
	client := sdk.NewSessionClient()
	var lease sdk.RemoteLease
	open := func(ctx context.Context, event sdk.SessionEvent) error {
		return client.Call(ctx, "remote.open", sdk.RemoteOpen{Action: event.Action, Epoch: event.Epoch, Role: event.Role, Grants: event.Grants}, &lease)
	}
	commands := []sdk.Command{
		{ID: "pause", Title: "Pause", Handle: func(ctx context.Context, _ json.RawMessage) (any, error) {
			select {
			case event := <-client.Events():
				if err := open(ctx, event); err != nil {
					return nil, err
				}
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return lease, client.Call(ctx, "assistant.pause", sdk.RemoteOperation{Lease: lease.Lease, Epoch: lease.Epoch, Sequence: 1}, nil)
		}},
		{ID: "answer", Title: "Answer", Presentation: true, Interaction: true, Handle: func(context.Context, json.RawMessage) (any, error) {
			return sdk.Interaction{Remote: &sdk.RemoteRequest{Role: "assistant", Resume: &lease}, Next: "approved"}, nil
		}},
		{ID: "approved", Title: "Approved", Presentation: true, Interaction: true, Handle: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var submission sdk.Submission
			if err := json.Unmarshal(raw, &submission); err != nil {
				return nil, err
			}
			if submission.Cancelled || submission.Remote == nil {
				return sdk.Interaction{Done: true}, nil
			}
			if err := open(ctx, *submission.Remote); err != nil {
				return nil, err
			}
			return sdk.Interaction{RemoteBackground: &lease, Done: true}, nil
		}},
		{ID: "inspect", Title: "Inspect", Handle: func(context.Context, json.RawMessage) (any, error) { return lease, nil }},
	}
	if sdk.ServeSession(os.Stdin, os.Stdout, commands, nil, client) != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func TestAssistantResumeRequiresLocalSubmission(t *testing.T) {
	runtime, session, forms, _ := consentRuntimeFixture(t, func(spec *tentacle.Spec) {
		spec.Program[1] = "-test.run=^TestAssistantConsentPeer$"
		spec.Program[3] = "assistant-consent-peer"
		spec.Presentation, spec.Interaction = true, true
		spec.RemoteGrants = []string{"screen-capture", "keyboard-inject"}
	})
	runtime.output = tentacleOutputFixture(t)
	command := tentacleCommand{session: session, id: "answer", interactive: true, presentation: true}
	approval, err := session.BeginRemoteApproval("assistant", []string{"screen-capture", "keyboard-inject"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.AuthorizeRemoteWithApproval(approval, "assistant", []string{"screen-capture"}); err != nil {
		t.Fatal(err)
	}
	raw, err := runtime.callInteraction(t.Context(), command, "pause", nil)
	var paused tentaclewire.RemoteLease
	if err != nil || json.Unmarshal(raw, &paused) != nil || paused.Epoch == 0 {
		t.Fatal("could not pause approved task", err)
	}
	// A command returning Resume directly has no local form submission.
	raw, err = runtime.callInteraction(t.Context(), command, "answer", nil)
	if err != nil {
		t.Fatal(err)
	}
	runtime.interact(t.Context(), command, raw)
	if _, err := session.RemoteLeaseContext(paused); err == nil {
		t.Fatal("command revived a paused lease")
	}
	raw, _ = json.Marshal(sdk.Interaction{Form: &sdk.Form{Title: "Answer the question", Elements: []sdk.Element{
		{ID: "answer", Label: "Answer", Kind: sdk.Entry}, {ID: "send", Label: "Send", Kind: sdk.Button},
	}}, Next: "answer"})
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.interact(t.Context(), command, raw)
	}()
	form := nextRemoteForm(t, forms)
	if form.core != nil {
		t.Fatal("answer opened an access form")
	}
	form.reply <- tentacleReply("send", map[string]tentaclewire.Value{"answer": {Text: "Yes"}})
	select {
	case <-done:
	case extra := <-forms.requests:
		t.Fatal("answer opened another form", extra.form.Title)
	case <-time.After(5 * time.Second):
		t.Fatal("answer did not resume the task")
	}
	raw, err = runtime.callInteraction(t.Context(), command, "inspect", nil)
	var resumed tentaclewire.RemoteLease
	if err != nil || json.Unmarshal(raw, &resumed) != nil || resumed.Epoch <= paused.Epoch {
		t.Fatal("answer did not open a fresh lease", err)
	}
	if _, err := session.RemoteContext(resumed, "screen-capture"); err != nil {
		t.Fatal("resumed lease lost screen access", err)
	}
	if _, err := session.RemoteContext(resumed, "keyboard-inject"); err == nil {
		t.Fatal("resumed lease gained keyboard access")
	}
}
