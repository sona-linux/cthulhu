// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"strings"
	"unicode/utf8"

	"git.stormux.org/storm/cthulhu/internal/braille"
)

// shown_base_locked is the frame a flash, reader UI or message restores to:
// a peer's cells while they own the display, otherwise the application frame.
func (worker *brailleWorker) shown_base_locked() braille.Frame {
	if worker.remoteFrame != nil {
		return *worker.remoteFrame
	}
	return worker.baseFrame
}

// export_locked offers an accepted application frame to a Remote exporter.
// Only base frames reach it: reader UI, flashed messages and secure-input
// frames are never exported. The callback must not block.
// id is the displayed frame's ID, or 0 when the frame is stored but not
// shown, so routing from the peer can only reach the frame it saw.
func (worker *brailleWorker) export_locked(frame braille.Frame, id uint64) {
	if worker.remoteExport == nil || worker.secure || frame.Raw {
		return
	}
	frame.Contract, frame.Table, frame.WordWrap = worker.contracted, worker.table, worker.wordWrap
	frame.ID = id
	frame.Routes, frame.Virtual, frame.Document = nil, nil, nil
	frame.Dots = append([]byte(nil), frame.Dots...)
	worker.remoteExport(frame)
}

// SetRemoteExport installs or removes (nil) the exporter. The initial frame
// and subsequent updates are offered under mu, preserving their order.
func (worker *brailleWorker) SetRemoteExport(export func(braille.Frame)) {
	worker.mu.Lock()
	defer worker.mu.Unlock()
	worker.remoteExport = export
	if export == nil || worker.secure {
		return
	}
	frame := worker.baseFrame
	frame.Contract, frame.Table, frame.WordWrap = worker.contracted, worker.table, worker.wordWrap
	if worker.internalUIFrame == nil && worker.remoteFrame == nil && worker.frame.ID == frame.ID {
		frame.ID = worker.frame.ID
	} else {
		frame.ID = 0
	}
	frame.Routes, frame.Virtual, frame.Document = nil, nil, nil
	frame.Dots = append([]byte(nil), frame.Dots...)
	export(frame)
}

// RouteExported routes a cell chosen on a peer's display. The event must name
// the frame currently shown here; anything else is stale and ignored.
func (worker *brailleWorker) RouteExported(ctx context.Context, event braille.RoutingEvent) {
	if ctx.Err() != nil || event.ID == 0 || event.Pan != "" {
		return
	}
	worker.route(ctx, event)
}

// RemoteDisplayWidth is the connected display's cell count, or 0.
func (worker *brailleWorker) RemoteDisplayWidth() int {
	worker.mu.Lock()
	defer worker.mu.Unlock()
	if !worker.connected {
		return 0
	}
	return worker.cells
}

// SetRemoteCells shows a peer's final cells in place of the application frame.
// Reader UI and flashed messages still take precedence. gesture receives pan
// and routing keys pressed while these cells are shown. nil cells restore the
// application frame.
func (worker *brailleWorker) SetRemoteCells(cells []int, gesture func(string, int)) {
	worker.mu.Lock()
	if cells == nil {
		if worker.remoteFrame == nil {
			worker.mu.Unlock()
			return
		}
		worker.remoteFrame, worker.remoteGesture = nil, nil
		queued := false
		if worker.flashTimer == nil && !worker.protectedFlash {
			queued = worker.enqueueFrameLocked(worker.baseFrame, false)
		}
		worker.mu.Unlock()
		if queued {
			worker.wakeDisplay()
		}
		return
	}
	var text strings.Builder
	for _, cell := range cells {
		text.WriteRune(rune(0x2800 + cell))
	}
	frame := braille.Frame{Text: text.String(), Cursor: -1, Raw: true}
	worker.remoteFrame, worker.remoteGesture = &frame, gesture
	queued := false
	if worker.flashTimer == nil && !worker.protectedFlash {
		queued = worker.enqueueFrameLocked(frame, false)
	}
	worker.mu.Unlock()
	if queued {
		worker.wakeDisplay()
	}
}

// remote_gesture_locked reports a key pressed on a displayed peer frame.
func (worker *brailleWorker) remote_gesture_locked(event braille.RoutingEvent) (func(string, int), string, int, bool) {
	frame := worker.frame
	if !frame.Raw || worker.remoteGesture == nil || frame.ID == 0 || event.ID != frame.ID {
		return nil, "", 0, false
	}
	switch {
	case event.Pan == "left":
		return worker.remoteGesture, "pan-left", 0, true
	case event.Pan == "right":
		return worker.remoteGesture, "pan-right", 0, true
	case event.Pan == "" && event.Offset >= 0 && event.Offset < utf8.RuneCountInString(frame.Text):
		return worker.remoteGesture, "route", event.Offset, true
	}
	return nil, "", 0, false
}
