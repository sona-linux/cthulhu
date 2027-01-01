// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"time"
)

type emojiTextSource interface {
	TypeText(context.Context, string) error
}

func (ui *internalUI) emojiInsertionAllowed() bool {
	if owner, ok := ui.keys.(interface{ BrowseNavigationEnabled() bool }); ok {
		return !owner.BrowseNavigationEnabled()
	}
	return true
}
func (ui *internalUI) selectEmoji(ctx context.Context, id, label string, copyChecked bool) {
	if ctx.Err() != nil || ui.gate.Locked() || ui.gate.Suspended() {
		return
	}
	insertable := !copyChecked && ui.emojiInsertionAllowed()
	// Typing reaches the application only once the menu's keys are released.
	released := !insertable || ui.keysReleased(ctx)
	if ctx.Err() != nil || ui.gate.Locked() || ui.gate.Suspended() {
		return
	}
	actionCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var message string
	if copyChecked {
		message = "Copy failed"
		if ui.emojiCopier != nil && ui.emojiCopier.Copy(actionCtx, id) == nil {
			message = "Copied " + label + " to clipboard"
		}
	} else if !insertable {
		message = "Emoji insertion unavailable in browse mode"
	} else {
		message = "Emoji insertion unavailable"
		if released && ui.emojiSource != nil && ui.emojiSource.TypeText(actionCtx, id) == nil {
			message = "Inserted " + label
		}
	}
	ui.emojiMessage(message)
}

func (ui *internalUI) emojiMessage(message string) {
	if ui.gate.Locked() || ui.gate.Suspended() {
		return
	}
	ui.speech.Enqueue(speechRequest{Text: message, Role: "system", Cause: "emoji"})
	if ui.braille != nil {
		ui.braille.EnqueueMessage(message)
	}
}
