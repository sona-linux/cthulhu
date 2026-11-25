// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/i18n"
	"git.stormux.org/storm/cthulhu/internal/review"
)

// defaultActionNames lists what activating an object most likely means, in
// order. Providers name actions differently; the first listed one wins.
var defaultActionNames = []string{"click", "press", "activate", "jump", "open", "toggle", "select",
	"expand or contract"}

func chooseDefaultAction(actions []atspi.AccessibleAction) (string, bool) {
	if len(actions) == 0 {
		return "", false
	}
	for _, want := range defaultActionNames {
		for _, action := range actions {
			if strings.EqualFold(strings.TrimSpace(action.Name), want) {
				return action.Name, true
			}
		}
	}
	return actions[0].Name, true
}

// activateObjectOfInterest performs the default action of the object under
// review, or focus when nothing is under explicit review. It runs off the
// command loop so a slow provider never delays other commands.
func activateObjectOfInterest(ctx context.Context, logger *slog.Logger, worker *review.Worker,
	source accessibleActionSource, speech speechEnqueuer, gate *focusGate) {
	say := func(text string) {
		speech.Enqueue(speechRequest{Text: text, Role: "system", Cause: "object-activate"})
	}
	if worker == nil || source == nil {
		say(i18n.T("Activation unavailable."))
		return
	}
	lookup, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	interest, err := worker.ObjectOfInterest(lookup)
	var actions atspi.ActionSet
	if err == nil {
		actions, err = source.AccessibleActions(lookup, interest.Object)
	}
	name, ok := chooseDefaultAction(actions.Actions)
	if err != nil || !ok {
		if ctx.Err() == nil {
			logger.Debug("object activation unavailable", "error", err)
			say(i18n.T("No action available."))
		}
		return
	}
	if ctx.Err() != nil || (gate != nil && gate.Locked()) {
		return
	}
	if err := source.PerformAccessibleAction(lookup, actions.Target, name); err != nil {
		if ctx.Err() == nil {
			logger.Warn("object activation failed", "action", name, "error", err)
			say(i18n.T("Could not activate."))
		}
		return
	}
	logger.Debug("object activated", "action", name, "role", actions.Target.Role)
}
