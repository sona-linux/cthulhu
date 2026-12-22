// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/tentacle"
	"git.stormux.org/storm/cthulhu/internal/tentaclewire"
	commonui "git.stormux.org/storm/screenreader-common/internalui"
)

// consentFormRequest is a Tentacle form, or a reader-owned core form when
// core is set.
type consentFormRequest struct {
	ctx   context.Context
	form  tentaclewire.Form
	core  *commonui.Form
	reply chan internalUIResult
}
type consentTestForms struct{ requests chan consentFormRequest }

func (forms *consentTestForms) Open(context.Context, tentaclewire.Form) (<-chan internalUIResult, error) {
	return nil, errors.New("ordinary form used for consent")
}
func (forms *consentTestForms) Notice(context.Context, tentaclewire.Presentation) {}
func (forms *consentTestForms) OpenLocal(ctx context.Context, form tentaclewire.Form) (<-chan internalUIResult, error) {
	return forms.open(consentFormRequest{ctx: ctx, form: form})
}
func (forms *consentTestForms) OpenUI(ctx context.Context, form commonui.Form, localOnly bool) (<-chan internalUIResult, error) {
	if !localOnly {
		return nil, errors.New("ordinary form used for consent")
	}
	return forms.open(consentFormRequest{ctx: ctx, core: &form})
}
func (forms *consentTestForms) open(request consentFormRequest) (<-chan internalUIResult, error) {
	ctx := request.ctx
	reply := make(chan internalUIResult, 1)
	request.reply = reply
	forms.requests <- request
	output := make(chan internalUIResult, 1)
	go func() {
		select {
		case value := <-reply:
			output <- value
		case <-ctx.Done():
			output <- internalUIResult{Cancelled: true}
		}
	}()
	return output, nil
}

func consentRuntimeFixture(t *testing.T, configure ...func(*tentacle.Spec)) (*tentacleRuntime, *tentacle.Session, *consentTestForms, *focusGate) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	manager, err := tentacle.NewManager(tentacle.DefaultLimits(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := manager.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})
	policy := tentacle.NewRemotePolicy()
	if err := manager.UseRemotePolicy(policy); err != nil {
		t.Fatal(err)
	}
	spec := tentacle.Spec{ID: "consent-probe", Program: []string{executable, "-test.run=^TestRemoteManagementPeer$", "--", "remote-management-peer"}, SessionEvents: true, RemoteGrants: []string{"output-observe", "braille-stream", "clipboard-exchange"}}
	for _, edit := range configure {
		edit(&spec)
	}
	session, err := manager.Start(t.Context(), spec)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-session.Ready():
	case <-time.After(5 * time.Second):
		t.Fatal("peer not ready")
	}
	if err := session.Activate(); err != nil {
		t.Fatal(err)
	}
	forms := &consentTestForms{requests: make(chan consentFormRequest, 1)}
	runtime := &tentacleRuntime{remotePolicy: policy, forms: forms, sessions: []*tentacle.Session{session}, interactionSlots: make(chan struct{}, 1)}
	return runtime, session, forms, &focusGate{remotePolicy: policy}
}

func TestRemoteConsentFormDefaultsAndRevocation(t *testing.T) {
	for _, action := range []string{"approve", "cancel", "empty", "lock", "handoff", "revoke", "disable"} {
		t.Run(action, func(t *testing.T) {
			runtime, session, forms, gate := consentRuntimeFixture(t)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			result := make(chan error, 1)
			go func() {
				_, err := runtime.authorizeRemoteRequest(ctx, session, tentaclewire.RemoteRequest{Role: "controlled", Grants: []string{"output-observe", "braille-stream"}})
				result <- err
			}()
			var request consentFormRequest
			select {
			case request = <-forms.requests:
			case <-ctx.Done():
				t.Fatal("no consent form")
			}
			controls := consentControls(t, request)
			if controls[0].ID != "cancel" {
				t.Fatal("approval was default action")
			}
			for _, control := range controls {
				if control.Checked {
					t.Fatal("permission preselected")
				}
			}
			reply := consentReply("output-observe")
			switch action {
			case "cancel":
				reply.Activated = "cancel"
			case "empty":
				reply.Controls = nil
			case "lock":
				gate.SetLocked(true, nil, nil, nil, nil, &brailleWorker{})
				gate.SetLocked(false, nil, nil, nil, nil, &brailleWorker{})
			case "handoff":
				gate.SetSuspended(true)
				gate.SetSuspended(false)
			case "revoke":
				runtime.revokeManagedRemote("consent-probe")
			case "disable":
				session.Disable()
			}
			request.reply <- reply
			select {
			case err := <-result:
				if action == "approve" && err != nil {
					t.Fatal(err)
				}
				if action != "approve" && err == nil {
					t.Fatal("stale/denied consent issued action")
				}
			case <-ctx.Done():
				t.Fatal("consent worker did not finish")
			}
			if action != "approve" {
				return
			}
			pending, err := session.Invoke(ctx, "open", nil)
			if err != nil {
				t.Fatal(err)
			}
			var lease tentaclewire.RemoteLease
			select {
			case opened := <-pending:
				if opened.Err != nil || json.Unmarshal(opened.Value, &lease) != nil {
					t.Fatal("approved action failed", opened.Err)
				}
			case <-ctx.Done():
				t.Fatal("open timed out")
			}
			delivery, err := session.RemoteContext(lease, "output-observe")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := session.RemoteContext(lease, "braille-stream"); err == nil {
				t.Fatal("unchecked permission granted")
			}
			gate.SetSuspended(true)
			if delivery.Err() == nil {
				t.Fatal("handoff did not synchronously cancel delivery")
			}
			gate.SetSuspended(false)
			if _, err := session.RemoteContext(lease, "output-observe"); err == nil {
				t.Fatal("handoff resume revived access")
			}
		})
	}
}

func TestRemoteGrantedTentacleUsesLocalForms(t *testing.T) {
	runtime, session, forms, _ := consentRuntimeFixture(t)
	form := tentaclewire.Form{Title: "Certificate review", Elements: []tentaclewire.Element{{ID: "cancel", Label: "Cancel", Kind: tentaclewire.Button}}}
	if _, err := runtime.openTentacleForm(t.Context(), tentacleCommand{session: session}, form); err != nil {
		t.Fatal(err)
	}
	select {
	case <-forms.requests:
	default:
		t.Fatal("remote form used ordinary input")
	}
}

type ordinaryOnlyForms struct{ tentacleForms }

func TestRemoteConsentCannotFallBackToOrdinaryForms(t *testing.T) {
	runtime, session, _, _ := consentRuntimeFixture(t)
	runtime.forms = ordinaryOnlyForms{runtime.forms}
	if _, err := runtime.authorizeRemoteSession(t.Context(), session, "controlled", []string{"output-observe"}); err == nil {
		t.Fatal("consent fell back to ordinary input")
	}
	form := tentaclewire.Form{Title: "Certificate review", Elements: []tentaclewire.Element{{ID: "cancel", Label: "Cancel", Kind: tentaclewire.Button}}}
	if _, err := runtime.openTentacleForm(t.Context(), tentacleCommand{session: session}, form); err == nil {
		t.Fatal("sensitive form fell back to ordinary input")
	}
}

func TestRemotePolicyAttachedToRuntimeManagers(t *testing.T) {
	runtime := &tentacleRuntime{remotePolicy: tentacle.NewRemotePolicy(), newManager: func() (*tentacle.Manager, error) { return tentacle.NewManager(tentacle.DefaultLimits(), nil) }}
	manager, err := runtime.makeManager()
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.UseRemotePolicy(tentacle.NewRemotePolicy()); err == nil {
		t.Fatal("reader manager omitted policy")
	}
}

func TestRemoteOptionalGrantsRespectInstallationAndLocalSelection(t *testing.T) {
	runtime, session, forms, _ := consentRuntimeFixture(t)
	type result struct {
		action tentaclewire.SessionEvent
		err    error
	}
	completed := make(chan result, 1)
	go func() {
		action, err := runtime.authorizeRemoteRequest(t.Context(), session, tentaclewire.RemoteRequest{Role: "controlled", Grants: []string{"output-observe"}, OptionalGrants: []string{"braille-stream", "clipboard-exchange", "keyboard-inject"}})
		completed <- result{action, err}
	}()
	request := nextRemoteForm(t, forms)
	offered := map[string]bool{}
	for _, control := range consentControls(t, request) {
		if control.Kind == commonui.CheckBox {
			offered[control.ID] = true
			if control.Checked {
				t.Fatal("grant preselected")
			}
		}
	}
	if !offered["output-observe"] || !offered["braille-stream"] || !offered["clipboard-exchange"] || offered["keyboard-inject"] {
		t.Fatal("uninstalled access offered", offered)
	}
	request.reply <- consentReply("output-observe", "clipboard-exchange", "keyboard-inject")
	select {
	case value := <-completed:
		if value.err != nil || !slices.Equal(value.action.Grants, []string{"output-observe", "clipboard-exchange"}) {
			t.Fatal("unselected or uninstalled grant authorized", value)
		}
	case <-time.After(time.Second):
		t.Fatal("approval did not finish")
	}
}

// consentControls returns a validated reader-owned consent form's controls.
func consentControls(t *testing.T, request consentFormRequest) []commonui.Control {
	t.Helper()
	if request.core == nil {
		t.Fatal("consent used a Tentacle form")
	}
	if _, err := newCoreSession(*request.core); err != nil {
		t.Fatal("invalid consent form", err)
	}
	return request.core.Tabs[0].Controls
}

// consentReply approves the consent form with the given grants checked.
func consentReply(grants ...string) internalUIResult {
	controls := map[string]commonui.Control{}
	for _, grant := range grants {
		controls[consentTab+"."+grant] = commonui.Control{ID: grant, Kind: commonui.CheckBox, Checked: true}
	}
	return internalUIResult{Activated: "approve", Controls: controls}
}

// tentacleReply submits a Tentacle form with the given wire values.
func tentacleReply(activated string, values map[string]tentaclewire.Value) internalUIResult {
	controls := map[string]commonui.Control{}
	for id, value := range values {
		control := commonui.Control{ID: id, Kind: commonui.Entry, Text: value.Text, Checked: value.Checked}
		if value.Selected != "" {
			control = commonui.Control{ID: id, Kind: commonui.List, Choices: []commonui.Choice{{ID: value.Selected, Label: value.Selected}}}
		}
		controls[tentaclewire.FormTab+"."+id] = control
	}
	return internalUIResult{Activated: activated, Controls: controls}
}
