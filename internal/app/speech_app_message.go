// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"strings"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

// appMessageRepeatLimit covers an application rebuilding its list between
// sending a message and selecting the row. FastSMRW took up to 170 ms.
const appMessageRepeatLimit = time.Second

// appMessage is the newest speech if an application sent it over D-Bus.
// Some applications announce what they select, and the selection then reads
// the same words again: FastSMRW names the timeline just chosen in its list.
// The speech worker's mutex owns this state.
type appMessage struct {
	text       string
	generation uint64
	input      uint32
	at         time.Time
}

// repeatsAppMessageLocked reports whether request only says again what the
// application just said. A new key, an interruption or any other speech in
// between makes it news. It also remembers request for the next call.
func (worker *speechWorker) repeatsAppMessageLocked(request speechRequest) bool {
	previous := worker.appMessage
	worker.appMessage = appMessage{}
	text := strings.TrimSpace(request.Text)
	switch request.Cause {
	case "remote-present-message":
		worker.appMessage = appMessage{text: text, generation: worker.generation, input: worker.lastInputTimestamp, at: time.Now()}
		return false
	case atspi.FocusEvent, atspi.SelectionChangedEvent, atspi.SelectedStateEvent, atspi.ActiveDescendantEvent:
		speaksContext := len(request.Context) != 0 && !request.ResetContext
		return text != "" && text == previous.text && !speaksContext &&
			previous.generation == worker.generation && previous.input == worker.lastInputTimestamp &&
			time.Since(previous.at) < appMessageRepeatLimit
	}
	return false
}
