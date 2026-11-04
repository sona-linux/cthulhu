// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"slices"
	"time"

	"git.stormux.org/storm/cthulhu/internal/interaction"
	"git.stormux.org/storm/cthulhu/internal/tentacle"
	"git.stormux.org/storm/cthulhu/internal/tentaclewire"
)

type localTentacleForms interface {
	OpenLocal(context.Context, interaction.Form) (<-chan internalUIResult, error)
}

// authorize_remote is a core entry point, not a registered Tentacle command or
// child RPC. A future connection command must resolve the installed session and
// role before calling it. A synthetic shortcut may request a dialog but cannot
// select permissions or approve it through the local-only capture path.
func (runtime *tentacleRuntime) authorize_remote(ctx context.Context, id, role string, grants []string) (tentaclewire.SessionEvent, error) {
	if runtime == nil || runtime.remotePolicy == nil || !tentaclewire.ValidRoleGrants(role, grants) {
		return tentaclewire.SessionEvent{}, tentacle.ErrPermission
	}
	forms, ok := runtime.forms.(localTentacleForms)
	if !ok {
		return tentaclewire.SessionEvent{}, tentacle.ErrUnavailable
	}
	grants = slices.Clone(grants)
	runtime.mutex.Lock()
	var target *tentacle.Session
	if !runtime.disabled {
		for _, session := range runtime.sessions {
			if session.TentacleID() == id {
				target = session
				break
			}
		}
	}
	runtime.mutex.Unlock()
	if target == nil {
		return tentaclewire.SessionEvent{}, tentacle.ErrUnavailable
	}
	installed := target.RemoteGrants()
	for _, grant := range grants {
		if !slices.Contains(installed, grant) {
			return tentaclewire.SessionEvent{}, tentacle.ErrPermission
		}
	}
	// Reserve the interaction before creating a ticket, so a second request
	// rejected as busy cannot invalidate the dialog already on screen.
	select {
	case runtime.interactionSlots <- struct{}{}:
	default:
		return tentaclewire.SessionEvent{}, tentacle.ErrBusy
	}
	defer func() { <-runtime.interactionSlots }()
	approval, err := target.BeginRemoteApproval(role, grants)
	if err != nil {
		return tentaclewire.SessionEvent{}, err
	}
	defer approval.Cancel()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	stopPolicy := context.AfterFunc(approval.Context(), cancel)
	defer stopPolicy()
	stopSession := context.AfterFunc(target.OutputContext(), cancel)
	defer stopSession()
	form := remote_consent_form(id, role, grants)
	replies, err := forms.OpenLocal(ctx, form)
	if err != nil {
		return tentaclewire.SessionEvent{}, err
	}
	select {
	case reply, open := <-replies:
		if !open || ctx.Err() != nil || reply.Cancelled || reply.Err != nil || reply.Activated != "approve" {
			return tentaclewire.SessionEvent{}, tentacle.ErrPermission
		}
		var selected []string
		for _, grant := range grants {
			if reply.Values[grant].Checked {
				selected = append(selected, grant)
			}
		}
		if len(selected) == 0 {
			return tentaclewire.SessionEvent{}, tentacle.ErrPermission
		}
		return target.AuthorizeRemoteWithApproval(approval, role, selected)
	case <-ctx.Done():
		return tentaclewire.SessionEvent{}, tentacle.ErrPermission
	}
}

func remote_consent_form(id, role string, grants []string) interaction.Form {
	roleText := "control another computer"
	if role == "controlled" {
		roleText = "allow a helper to access this computer"
	}
	form := interaction.Form{Title: "Remote access for " + id + ": " + roleText +
		". The relay can read the channel key and session contents. A peer ID does not verify a person's identity. Select access for this session using a local keyboard.",
		Elements: []interaction.Element{{ID: "cancel", Label: "Cancel", Kind: interaction.Button}}}
	labels := map[string]string{
		"output-observe":     "Share local reader output with the remote controller",
		"remote-present":     "Present output from the controlled computer",
		"keyboard-capture":   "Forward local keyboard input to the controlled computer",
		"keyboard-inject":    "Allow the remote controller to type on this computer",
		"clipboard-exchange": "Allow receiving clipboard text; send only on explicit local request",
		"braille-stream":     "Exchange remote braille cells and supported display gestures",
	}
	for _, grant := range grants {
		form.Elements = append(form.Elements, interaction.Element{ID: grant, Label: labels[grant], Kind: interaction.CheckBox})
	}
	form.Elements = append(form.Elements, interaction.Element{ID: "approve", Label: "Approve selected access for this session", Kind: interaction.Button})
	return form
}
