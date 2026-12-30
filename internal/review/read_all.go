// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

// Assemble from a private cursor: collecting speech must not move the user's
// browse position to the end before any of it has actually been spoken.
func (worker *Worker) readAll(ctx, reading context.Context, cursor *DocumentCursor) Result {
	result := Result{DocumentFocus: worker.focus()}
	if !result.DocumentFocus.Valid() {
		result.Err = ErrNoCurrent
		return result
	}
	if cursor != nil {
		// Share the caret range caches: they are replaced, never changed in
		// place, and rebuilding them costs a pass over the whole page.
		cursor = &DocumentCursor{tree: cursor.tree, active: cursor.active, places: append([]documentPlace(nil), cursor.places...),
			caretDocument: cursor.caretDocument, caretRanges: cursor.caretRanges, caretLookup: cursor.caretLookup, lineOwners: cursor.lineOwners}
		var saved documentPlace
		if len(cursor.places) > 0 {
			saved = cursor.places[len(cursor.places)-1]
		}
		position, err := cursor.SyncFocus(ctx, result.DocumentFocus)
		result.Err = err
		if err == nil && saved.document.Valid() && (saved.focus.ID() == result.DocumentFocus || saved.object.ID() == result.DocumentFocus) && saved.document != position.Document {
			result.Err = errors.New("read all: document changed")
			return result
		}
	} else {
		result.Err = ErrNoCurrent
	}
	if documentNeedsCapture(result.Err) {
		cursor, result.Err = worker.refreshReadAllCursor(ctx, cursor, result.DocumentFocus)
	}
	if documentNeedsCapture(result.Err) {
		cursor, result.Err = worker.refreshReadAllCursor(ctx, cursor, result.DocumentFocus)
	}
	if errors.Is(result.Err, atspi.ErrNotInDocument) {
		reader, ok := worker.nativeCapturerFor(result.DocumentFocus).(focusedTextReader)
		if !ok {
			return result
		}
		return worker.readFocusedBatch(ctx, &readAllSession{ctx: reading, focus: result.DocumentFocus, epoch: worker.documentEpoch.Load(), text: reader, textOffset: -1})
	}
	if result.Err != nil {
		return result
	}
	reader, ok := worker.nativeCapturerFor(result.DocumentFocus).(DocumentCaretReader)
	if !ok {
		result.Err = errors.New("read all: document text reader unavailable")
		return result
	}
	session := &readAllSession{ctx: reading, focus: result.DocumentFocus, epoch: worker.documentEpoch.Load(), cursor: cursor, reader: reader, command: CaretReadLine}
	return worker.readAllBatch(ctx, session)
}

// Read All speaks while it reads. The first line returns at once; each later
// batch is fetched when speech reaches the start of the previous one, so a
// single batch is ever waiting ahead of the voice. The review worker serves
// other requests between batches, and memory stays bounded however long the
// document is.
const (
	readAllFirstBatchLines  = 1
	readAllSecondBatchLines = 8
	readAllBatchLines       = 32
)

// readAllSession continues one Read All between batches. Only the review
// worker goroutine reads or changes it, one batch at a time; ctx is the
// lifetime of the complete reading and never changes.
type readAllSession struct {
	ctx      context.Context
	tree     atomic.Pointer[atspi.AccessibleTree] // Latest tree; read by progress on the speech goroutine.
	focus    atspi.ObjectID
	epoch    uint64
	cursor   *DocumentCursor
	reader   DocumentCaretReader
	command  DocumentCaretCommand
	previous DocumentPosition
	batches  int
	// Text outside documents is read by offset instead of with the cursor.
	text       focusedTextReader
	textOffset int
}

type focusedTextReader interface {
	ReadFocusedText(ctx context.Context, focus atspi.ObjectID, from int) (atspi.DocumentContent, error)
}

// readFocusedBatch reads the next lines of the focused text control. The
// control may publish more of a long text as its caret follows the reading.
func (worker *Worker) readFocusedBatch(ctx context.Context, session *readAllSession) Result {
	result := Result{DocumentFocus: session.focus}
	first := session.batches == 0
	session.batches++
	deadline, cancel := context.WithTimeout(ctx, worker.captureTimeout)
	defer cancel()
	content, err := session.text.ReadFocusedText(deadline, session.focus, session.textOffset)
	if err != nil {
		result.Err = err
		return result
	}
	if content.Text == "" && !first {
		return result
	}
	result.ReadAllLines = focusedReadAllLines(content)
	result.ReadAllProgress = func(index int) {
		if session.ctx.Err() != nil || index < 0 || index >= len(result.ReadAllLines) || content.Text == "" {
			return
		}
		part := result.ReadAllLines[index].Contents[0]
		part.Snapshot.Text = part.Text
		position := DocumentPosition{Offset: part.Start, Snapshot: part.Snapshot}
		select {
		case worker.requests <- request{documentEpoch: session.epoch, readPosition: &position, readFocus: session.focus, readContext: session.ctx}:
		default:
		}
	}
	if content.Text != "" && content.End < content.Snapshot.CharacterCount {
		session.textOffset = content.End
		result.readAllSession = session
	}
	return result
}

func (session *readAllSession) batchLines() int {
	switch session.batches {
	case 0:
		return readAllFirstBatchLines
	case 1:
		return readAllSecondBatchLines
	default:
		return readAllBatchLines
	}
}

// readAllBatch reads the session's next lines. A result keeps the lines read
// before an error, so a failure late in a long page ends the reading there
// rather than discarding what can still be spoken.
func (worker *Worker) readAllBatch(ctx context.Context, session *readAllSession) Result {
	if session.text != nil {
		return worker.readFocusedBatch(ctx, session)
	}
	result := Result{DocumentFocus: session.focus}
	limit := session.batchLines()
	session.batches++
	var positions []DocumentPosition
	done := false
	for len(result.ReadAllLines) < limit {
		if err := ctx.Err(); err != nil {
			result.Err = err
			break
		}
		movement, cursor, err := worker.readAllMove(ctx, session.cursor, session.reader, session.command, session.focus)
		session.cursor = cursor
		if err != nil {
			result.Err = err
			break
		}
		if !movement.Moved {
			done = true
			break
		}
		previous := session.previous
		if session.command == CaretNextLine && movement.Position.Object == previous.Object && movement.Position.Offset <= previous.Offset {
			result.Err = errors.New("read all: text provider did not advance")
			break
		}
		session.previous = movement.Position
		movement.Position.Snapshot.Misspelled = movement.Misspelled
		movement.Position.Snapshot.GrammarError = movement.GrammarError
		line := atspi.DocumentLine{Document: movement.Position.Document, Contents: []atspi.DocumentContent{{Snapshot: movement.Position.Snapshot, Text: movement.Text, RawText: movement.RawText}}}
		if movement.Line != nil {
			line = *movement.Line
		}
		owner, err := session.cursor.tree.DocumentContext(movement.Position.Object)
		if err != nil {
			if !documentNeedsCapture(err) {
				result.Err = err
				break
			}
			refreshed, refreshErr := worker.refreshReadAllCursor(ctx, session.cursor, session.focus)
			if refreshErr != nil {
				result.Err = refreshErr
				break
			}
			session.cursor = refreshed
		} else {
			line.Context = owner.Ancestors
			roles := map[string]bool{movement.Position.Snapshot.Role: true}
			ancestors := owner.Ancestors
			if movement.Line != nil {
				// Assembled lines carry each fragment's semantic ancestry.
				ancestors = nil
			}
			for _, ancestor := range ancestors {
				if (ancestor.Role == "link" || ancestor.Role == "heading") && !roles[ancestor.Role] {
					roles[ancestor.Role] = true
					ancestor.Name = ""
					line.Contents = append(line.Contents, atspi.DocumentContent{Snapshot: ancestor})
				}
			}
		}
		result.ReadAllLines = append(result.ReadAllLines, line)
		positions = append(positions, movement.Position)
		session.command = CaretNextLine
	}
	// Progress uses the latest tree the reading has, as later batches may
	// recapture the page; followReadAll rebinds earlier positions to it.
	session.tree.Store(session.cursor.tree)
	epoch, focus := session.epoch, session.focus
	result.ReadAllProgress = func(index int) {
		if session.ctx.Err() != nil || index < 0 || index >= len(positions) {
			return
		}
		position := positions[index]
		select {
		case worker.requests <- request{documentEpoch: epoch, readPosition: &position, readTree: session.tree.Load(), readFocus: focus, readContext: session.ctx}:
		default:
		}
	}
	if result.Err == nil && !done {
		result.readAllSession = session
	}
	return result
}

// continueReadAll gives a batch that has more to read its ReadAllMore. The
// call queues the next batch once, under the reading's own context, and is
// safe from the speech goroutine. A full request queue never drops it: the
// send waits instead, until the reading is canceled.
func (worker *Worker) continueReadAll(readContext context.Context, result *Result) {
	session := result.readAllSession
	result.readAllSession = nil
	if session == nil {
		return
	}
	var once sync.Once
	result.ReadAllMore = func() {
		once.Do(func() {
			next := request{documentEpoch: session.epoch, readAllNext: session, queuedAt: time.Now()}
			select {
			case worker.requests <- next:
				return
			default:
			}
			go func() {
				select {
				case worker.requests <- next:
				case <-readContext.Done():
				}
			}()
		})
	}
}

func (worker *Worker) readAllMove(ctx context.Context, cursor *DocumentCursor, reader DocumentCaretReader, command DocumentCaretCommand, focus atspi.ObjectID) (DocumentCaretMove, *DocumentCursor, error) {
	deadline, cancel := context.WithTimeout(ctx, worker.captureTimeout)
	movement, err := cursor.MoveCaret(deadline, reader, command)
	cancel()
	if err == nil || !documentNeedsCapture(err) {
		return movement, cursor, err
	}
	cursor, refreshErr := worker.refreshReadAllCursor(ctx, cursor, focus)
	if refreshErr != nil {
		return movement, cursor, refreshErr
	}
	deadline, cancel = context.WithTimeout(ctx, worker.captureTimeout)
	defer cancel()
	movement, err = cursor.MoveCaret(deadline, reader, command)
	if err != nil && documentTextChurned(err) {
		// One busy line must not end the whole reading; see moveDocumentCaretOnce.
		movement, err = cursor.moveCaretLive(deadline, reader, command)
	}
	return movement, cursor, err
}

func (worker *Worker) followReadAll(ctx context.Context, cursor *DocumentCursor, request request) (*DocumentCursor, bool) {
	if request.readContext != nil {
		if request.readContext.Err() != nil {
			return cursor, false
		}
		work, cancel := context.WithCancel(ctx)
		defer cancel()
		stop := context.AfterFunc(request.readContext, cancel)
		defer stop()
		ctx = work
	}
	if !request.readPosition.Document.Valid() {
		if setter, ok := worker.nativeCapturerFor(request.readFocus).(interface {
			SetFocusedTextCaret(context.Context, atspi.ObjectID, int) error
		}); ok {
			deadline, cancel := context.WithTimeout(ctx, worker.captureTimeout)
			defer cancel()
			return cursor, setter.SetFocusedTextCaret(deadline, request.readFocus, request.readPosition.Offset) == nil
		}
		return cursor, false
	}
	if cursor == nil || cursor.tree != request.readTree {
		cursor, _ = NewDocumentCursor(request.readTree)
	}
	if cursor == nil {
		return nil, false
	}
	current, err := cursor.SyncFocus(ctx, request.readFocus)
	position := request.readPosition
	if err != nil || current.Document.ID() != position.Document.ID() {
		return cursor, false
	}
	// A page can be recaptured while Say All is being assembled. Earlier
	// lines retain references from the old tree, so bind the spoken object's
	// identity to the tree that will receive the progress update.
	object, err := cursor.tree.Reference(position.Object.ID())
	if err != nil {
		return cursor, false
	}
	owner, err := cursor.tree.DocumentContext(object)
	if err != nil || owner.TopLevel != current.Document {
		return cursor, false
	}
	snapshot, err := cursor.tree.Resolve(object)
	if err != nil || ctx.Err() != nil || position.Offset < 0 || position.Offset > snapshot.CharacterCount {
		return cursor, false
	}
	doc, err := cursor.tree.NavigationDocument(ctx, object)
	if err != nil {
		return cursor, false
	}
	position.Document, position.Object, position.Snapshot = current.Document, object, snapshot
	place := &cursor.places[len(cursor.places)-1]
	place.object, place.offset, place.origin = object, position.Offset, CaretNavigation
	place.confirmPosition(doc)
	return cursor, true
}

func focusedReadAllLines(content atspi.DocumentContent) []atspi.DocumentLine {
	if content.Text == "" {
		return []atspi.DocumentLine{{Contents: []atspi.DocumentContent{content}}}
	}
	if content.Snapshot.Role == "entry" && (content.Start > 0 || content.End < content.Snapshot.CharacterCount || strings.Contains(strings.TrimSpace(content.Text), "\n")) {
		// The lines of a text box are its text, not one entry after another.
		content.Snapshot.Role = "text"
	}
	var lines []atspi.DocumentLine
	offset := content.Start
	for _, value := range strings.SplitAfter(content.Text, "\n") {
		part := content
		part.Start, part.End, part.Text = offset, offset+utf8.RuneCountInString(value), value
		offset = part.End
		if strings.TrimSpace(value) != "" {
			lines = append(lines, atspi.DocumentLine{Contents: []atspi.DocumentContent{part}})
		}
	}
	return lines
}
