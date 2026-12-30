// Cthulhu screen reader.
// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
//
// This program is free software: you can redistribute it and/or modify it
// under the terms of the GNU General Public License as published by the Free
// Software Foundation, either version 3 of the License, or (at your option)
// any later version.
//
// This program is distributed in the hope that it will be useful, but WITHOUT
// ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or
// FITNESS FOR A PARTICULAR PURPOSE. See the GNU General Public License for
// more details.
//
// You should have received a copy of the GNU General Public License along with
// this program. If not, see <https://www.gnu.org/licenses/gpl-3.0.html>.

package app

import (
	"sync"
	"sync/atomic"
	"time"

	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/tentacle"
)

type commandGrabController interface {
	SetCommandGrabs(bool)
}

type focusGate struct {
	bypass         *commandBypass
	tentacleOutput *tentacleOutput
	remotePolicy   *tentacle.RemotePolicy

	ocr         *ocrSession
	mutex       sync.Mutex
	speech      speechEnqueuer
	suspended   atomic.Bool // terminal or ignored; read without the mutex.
	terminal    bool        // XTerm owns the keyboard; guarded by mutex.
	ignored     bool        // An ignored application has focus; guarded by mutex.
	secure      atomic.Bool
	lockChanges chan struct{}
	commands    commandGrabController
	internalUI  interface{ InternalUIActive() bool }
	braille     *brailleWorker
}

func newFocusGate(commands commandListener) *focusGate {
	gate := &focusGate{lockChanges: make(chan struct{}, 1)}
	if keys, ok := commands.(interface{ SetCommandBypass(bool) }); ok {
		gate.bypass = &commandBypass{keys: keys}
	}
	if controller, ok := commands.(commandGrabController); ok {
		gate.commands = controller
	}
	gate.internalUI, _ = commands.(interface{ InternalUIActive() bool })
	return gate
}

// SetSuspended records the XTerm handoff. It reports whether the reader as a
// whole was suspended or resumed; an ignored application keeps it suspended.
func (gate *focusGate) SetSuspended(suspended bool) bool {
	return gate.setHandoff(suspended, func() { gate.terminal = suspended })
}

// SetIgnored records focus in an application the user chose to ignore. It is
// separate from XTerm, whose native monitor would otherwise resume the reader.
func (gate *focusGate) SetIgnored(ignored bool) bool {
	return gate.setHandoff(ignored, func() { gate.ignored = ignored })
}

func (gate *focusGate) Ignored() bool {
	if gate == nil {
		return false
	}
	gate.mutex.Lock()
	defer gate.mutex.Unlock()
	return gate.ignored
}

func (gate *focusGate) setHandoff(starting bool, record func()) bool {
	if gate == nil {
		return false
	}
	if starting {
		gate.ocr.Retire()
	}
	gate.mutex.Lock()
	defer gate.mutex.Unlock()
	record()
	suspended := gate.terminal || gate.ignored
	if !gate.suspended.CompareAndSwap(!suspended, suspended) {
		if gate.ignored && gate.commands != nil {
			// The native monitor restores grabs itself when XTerm loses focus.
			gate.commands.SetCommandGrabs(false)
		}
		return false
	}
	gate.retireTentacleOutput()
	gate.syncRemotePolicy()
	if gate.commands != nil {
		gate.commands.SetCommandGrabs(!suspended && !gate.secure.Load())
	}
	return true
}

// Called during startup or with gate.mutex held. Cancellation never calls back
// into the gate or runtime locks. Lock/unlock and handoff cannot restore consent.
func (gate *focusGate) syncRemotePolicy() {
	if gate.remotePolicy != nil {
		gate.remotePolicy.SetAvailable(!gate.secure.Load() && !gate.suspended.Load())
	}
}

func (gate *focusGate) InternalUIActive() bool {
	return gate != nil && gate.internalUI != nil && gate.internalUI.InternalUIActive()
}

func (gate *focusGate) Suspended() bool {
	return gate != nil && gate.suspended.Load()
}

func (gate *focusGate) retireTentacleOutput() {
	if gate != nil {
		gate.tentacleOutput.Retire()
	}
}

func (gate *focusGate) dismissConfirmation() {
	if gate != nil && gate.braille != nil {
		gate.braille.DismissConfirmation()
	}
}

type gatedSpeech struct {
	speech speechEnqueuer
	gate   *focusGate
}

func (speaker gatedSpeech) Enqueue(request speechRequest) {
	if speaker.gate != nil {
		speaker.gate.mutex.Lock()
		defer speaker.gate.mutex.Unlock()
	}
	if speaker.gate.InternalUIActive() && request.Cause != "internal-ui" {
		return
	}
	if speaker.gate.Locked() || speaker.gate.Suspended() && !request.BypassFocusGate {
		return
	}
	speaker.speech.Enqueue(request)
}

func (speaker gatedSpeech) Interrupt() {
	if speaker.gate.InternalUIActive() {
		return
	}
	speaker.InterruptInternalUI()
}

func (speaker gatedSpeech) InterruptInternalUI() {
	if speaker.gate != nil {
		speaker.gate.mutex.Lock()
		defer speaker.gate.mutex.Unlock()
	}
	if !speaker.gate.Locked() && !speaker.gate.Suspended() {
		speaker.speech.Interrupt()
	}
}

func (speaker gatedSpeech) InterruptForUser() {
	if speaker.gate.Locked() || speaker.gate.Suspended() {
		return
	}
	speaker.gate.dismissConfirmation()
	if interrupt, ok := speaker.speech.(interface{ InterruptForUser() }); ok {
		interrupt.InterruptForUser()
	} else {
		speaker.Interrupt()
	}
}

// NoteKeyPress forwards key arrival times for debug latency logging. It never
// affects speech, so it ignores the gate.
func (speaker gatedSpeech) NoteKeyPress(at time.Time) {
	if clock, ok := speaker.speech.(interface{ NoteKeyPress(time.Time) }); ok {
		clock.NoteKeyPress(at)
	}
}

func (speaker gatedSpeech) InterruptForInput(event input.Event) bool {
	if speaker.gate.InternalUIActive() || speaker.gate.Locked() {
		return false
	}
	if speaker.gate.Suspended() {
		if speech, ok := speaker.speech.(interface{ InterruptForHandoffInput(input.Event) bool }); ok {
			return speech.InterruptForHandoffInput(event)
		}
		return false
	}
	if speech, ok := speaker.speech.(interface{ InterruptForInput(input.Event) bool }); ok {
		interrupted := speech.InterruptForInput(event)
		if interrupted {
			speaker.gate.dismissConfirmation()
		}
		return interrupted
	}
	speaker.InterruptForUser()
	return true
}
