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

package review

import (
	"context"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

// TreeCapturer performs native AT-SPI capture. Worker is the only runtime
// caller so capture latency cannot block the event or command loops.
type TreeCapturer interface {
	CaptureDesktop(context.Context) (*atspi.AccessibleTree, error)
	CaptureReviewWindow(context.Context, atspi.ObjectID) (*atspi.AccessibleTree, error)
	CaptureDocument(context.Context, atspi.ObjectID) (*atspi.AccessibleTree, error)
	CaptureDocumentText(context.Context, atspi.ObjectID) (*atspi.AccessibleTree, error)
}

// Fresh providers cannot reuse text from a previous review command.
type FreshReviewWindowCapturer interface{ FreshReviewWindow(atspi.ObjectID) bool }

// Resolve optional native operations without hiding the adapter's dynamic
// capabilities behind a capture router. Reserved provider IDs return nil.
type NativeCapturerResolver interface {
	NativeCapturerFor(atspi.ObjectID) TreeCapturer
}

func (worker *Worker) nativeCapturerFor(id atspi.ObjectID) TreeCapturer {
	if resolver, ok := worker.capturer.(NativeCapturerResolver); ok {
		return resolver.NativeCapturerFor(id)
	}
	return worker.capturer
}

// Result describes one requested navigation step. A boundary has Moved false
// and no error; Position remains the current object in that case.
type Result struct {
	WhereAmI          bool
	WhereAmIRevision  uint64
	CurrentLine       bool
	CurrentLineBrowse bool
	Table             *TableResult
	ReadAllContext    context.Context
	ReadAllLines      []atspi.DocumentLine
	ReadAllProgress   func(int)
	// ReadAllMore, when set, queues the next batch of this Read All. Call it
	// when speech reaches the batch, so one batch is ever read ahead.
	ReadAllMore func()
	// ReadAllContinued marks every batch after the first of one Read All.
	ReadAllContinued bool
	readAllSession   *readAllSession
	ReadAllPosition  bool
	DocumentEpoch    uint64
	// commandInput is the key press time that issued a stamped document
	// command, zero otherwise. CurrentDocumentResult compares it with the
	// newest focus handoff.
	commandInput uint32
	// Retire queued commands issued before the old document was lost.
	retiredBefore        time.Time
	DocumentDiagnostics  DocumentDiagnostics
	Elapsed              time.Duration
	CaptureDuration      time.Duration
	CaptureReason        error
	DocumentTarget       DocumentTarget
	DocumentCaretCommand DocumentCaretCommand
	DocumentActivate     bool
	DocumentFragment     bool
	DocumentCaretText    string
	DocumentCaretRawText string
	DocumentCaretLine    *atspi.DocumentLine
	DocumentTablePrefix  string
	DocumentTableSuffix  string

	DocumentTableRowHeader, DocumentTableColumnHeader string

	DocumentCaretStart   int
	DocumentCaretEnd     int
	DocumentCaretContext []atspi.Snapshot
	DocumentBrailleLine  *atspi.DocumentCaretText
	DocumentBrailleErr   error
	DocumentSoundErr     error
	DocumentBackwards    bool
	DocumentLevel        int
	DocumentWrapped      bool
	DocumentNativeCaret  bool
	DocumentBrailleRoute bool
	DocumentPosition     DocumentPosition
	DocumentFocus        atspi.ObjectID
	Direction            Direction
	Position             Position
	Moved                bool
	Err                  error
	CaretErr             error
	FlatUnit             FlatUnit
	FlatSpeech           FlatSpeech
	FlatStep             int
	FlatPosition         FlatPosition
	FlatFocus            atspi.ObjectID
	FlatCompleteness     FlatCompleteness
	FlatWarning          bool
	DocumentLine         bool
	DocumentLineRequest  uint64
	DocumentLineData     atspi.DocumentLine
	DocumentLineFocus    atspi.ObjectID
	DocumentLineText     string
}

// request uses the existing ordered dispatch contract: Where Am I/current line,
// native caret, Say All
// progress, Say All capture, document line, structural target, caret command,
// activation, fragment, flat unit, then object direction. Flags are deliberately
// retained; epoch and timeout retirement depend on their distinct combinations.
type request struct {
	whereAmI          bool
	whereAmIRevision  uint64
	warmDocumentFocus atspi.ObjectID
	currentLine       bool
	currentLineBrowse bool
	documentList      *documentListRequest
	windowText        *windowTextRequest
	listSelection     *documentListSelection
	brailleRoute      *documentBrailleRequest
	interest          *interestRequest
	table             atspi.TableMove
	reviewObject      atspi.ObjectID
	nativeCaret       bool
	nativeCaretFocus  atspi.ObjectID
	nativeCaretOffset int
	queuedCaret       *queuedCaret
	readAll           context.Context
	readAllNext       *readAllSession
	readPosition      *DocumentPosition
	readContext       context.Context
	readTree          *atspi.AccessibleTree
	readFocus         atspi.ObjectID
	documentEpoch     uint64
	inputTime         uint32
	queuedAt          time.Time
	target            DocumentTarget
	caretCommand      DocumentCaretCommand
	activate          bool
	fragment          string
	backwards         bool
	level             int
	direction         Direction
	unit              FlatUnit
	flatSpeech        FlatSpeech
	step              int
	line              bool
	lineRequest       uint64
	lineFocus         atspi.ObjectID
	lineOffset        int
}
