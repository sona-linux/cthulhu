// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"slices"
	"time"

	"git.stormux.org/storm/cthulhu/internal/tentacle"
	"git.stormux.org/storm/cthulhu/internal/tentaclewire"
	commonui "git.stormux.org/storm/screenreader-common/internalui"
)

type localTentacleForms interface {
	OpenLocal(context.Context, tentaclewire.Form) (<-chan internalUIResult, error)
}

// coreForms opens reader-owned forms; consent passes localOnly.
type coreForms interface {
	OpenUI(context.Context, commonui.Form, bool) (<-chan internalUIResult, error)
}

const consentTab = "consent"

// Caller owns interactionSlots. A child request may open a dialog, but only
// local capture and the core-issued ticket can authorize the requesting session.
func (runtime *tentacleRuntime) authorizeRemoteSession(ctx context.Context, target *tentacle.Session, role string, grants []string) (tentaclewire.SessionEvent, error) {
	if runtime == nil || runtime.remotePolicy == nil || target == nil || !tentaclewire.ValidRoleGrants(role, grants) {
		return tentaclewire.SessionEvent{}, tentacle.ErrPermission
	}
	forms, ok := runtime.forms.(coreForms)
	if !ok {
		return tentaclewire.SessionEvent{}, tentacle.ErrUnavailable
	}
	runtime.mutex.Lock()
	current := !runtime.disabled && slices.Contains(runtime.sessions, target)
	runtime.mutex.Unlock()
	if !current {
		return tentaclewire.SessionEvent{}, tentacle.ErrUnavailable
	}
	grants = slices.Clone(grants)
	installed := target.RemoteGrants()
	for _, grant := range grants {
		if !slices.Contains(installed, grant) {
			return tentaclewire.SessionEvent{}, tentacle.ErrPermission
		}
	}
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
	form := remoteConsentForm(target.TentacleID(), role, grants)
	replies, err := forms.OpenUI(ctx, form, true)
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
			if reply.Controls[consentTab+"."+grant].Checked {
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

func remoteConsentForm(id, role string, grants []string) commonui.Form {
	roleText := "control another computer"
	if role == "controlled" {
		roleText = "allow a helper to access this computer"
	}
	title := "Remote access for " + id + ": " + roleText + ". The relay can read session contents. Select access for this session."
	if role == "assistant" {
		title = "Desktop access for " + id + ": let it see the screen and use the mouse and keyboard in the active window until the task ends. Access pauses while it waits for your answer and resumes when you answer. It may send screen images to its online service. Cthulhu+Shift+Escape stops it at any time. Select access for this task."
	}
	controls := []commonui.Control{{ID: "cancel", Label: "Cancel", Kind: commonui.Button, Action: "cancel", SkipValidation: true}}
	labels := map[string]string{
		"output-observe":     "Share speech with the helper",
		"remote-present":     "Hear the other computer",
		"keyboard-capture":   "Keyboard control of the other computer. F11 returns here",
		"keyboard-inject":    "Allow the helper to type here",
		"clipboard-exchange": "Clipboard text, transferred on request",
		"braille-stream":     "Braille display and routing",
		"screen-capture":     "See the screen",
		"pointer-inject":     "Use the mouse in the active window",
	}
	if role == "assistant" {
		labels["keyboard-inject"] = "Type and press keys"
	}
	for _, grant := range grants {
		controls = append(controls, commonui.Control{ID: grant, Label: labels[grant], Kind: commonui.CheckBox})
	}
	approve := "Allow selected access and connect"
	if role == "assistant" {
		approve = "Allow selected access"
	}
	controls = append(controls, commonui.Control{ID: "approve", Label: approve, Kind: commonui.Button, Action: "approve"})
	return commonui.Form{Type: commonui.FlatForm, Title: title, Detailed: true, Tabs: []commonui.Tab{{ID: consentTab, Label: "Remote access", Controls: controls}}}
}

func (runtime *tentacleRuntime) authorizeRemoteRequest(ctx context.Context, target *tentacle.Session, request tentaclewire.RemoteRequest) (tentaclewire.SessionEvent, error) {
	if target == nil || !tentaclewire.ValidRemoteRequest(request) {
		return tentaclewire.SessionEvent{}, tentacle.ErrPermission
	}
	if request.Resume != nil {
		if runtime == nil || runtime.remotePolicy == nil || ctx.Err() != nil {
			return tentaclewire.SessionEvent{}, tentacle.ErrPermission
		}
		runtime.mutex.Lock()
		current := !runtime.disabled && slices.Contains(runtime.sessions, target)
		runtime.mutex.Unlock()
		if !current {
			return tentaclewire.SessionEvent{}, tentacle.ErrUnavailable
		}
		return target.ResumeAssistant(*request.Resume)
	}
	grants := slices.Clone(request.Grants)
	installed := target.RemoteGrants()
	for _, grant := range request.OptionalGrants {
		if slices.Contains(installed, grant) {
			grants = append(grants, grant)
		}
	}
	return runtime.authorizeRemoteSession(ctx, target, request.Role, grants)
}
