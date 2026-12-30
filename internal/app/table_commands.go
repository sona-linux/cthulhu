// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/braille"
	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/i18n"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/presentation"
	"git.stormux.org/storm/cthulhu/internal/review"
)

// tableKeyOwner takes or returns the cell movement keys. Its value names the
// window holding the table, or zero.
type tableKeyOwner interface{ SetTableNavigation(uint64) }

// tableMoves maps table commands to their meaning outside browse mode.
var tableMoves = map[input.Command]atspi.TableMove{
	input.DocumentTableLeft:  atspi.TableMoveLeft,
	input.DocumentTableRight: atspi.TableMoveRight,
	input.DocumentTableUp:    atspi.TableMoveUp,
	input.DocumentTableDown:  atspi.TableMoveDown,
	input.DocumentTableFirst: atspi.TableMoveFirst,
	input.DocumentTableLast:  atspi.TableMoveLast,
	input.TableRowStart:      atspi.TableMoveRowStart,
	input.TableRowEnd:        atspi.TableMoveRowEnd,
	input.TableColumnTop:     atspi.TableMoveColumnTop,
	input.TableColumnBottom:  atspi.TableMoveColumnBottom,
	input.ReadTableRow:       atspi.TableRow,
	input.ReadTableColumn:    atspi.TableColumn,
}

// needsTableKeys reports focus in a table whose own keys may not move by cell.
// It uses only copied ancestry. Sheets move by cell with the plain arrows, and
// keep every key they use.
func needsTableKeys(current atspi.Snapshot) bool {
	if !current.ID().Valid() || current.Defunct || current.LibreOffice != nil && current.LibreOffice.InSpreadsheet {
		return false
	}
	cell := func(snapshot atspi.Snapshot) bool {
		switch snapshot.Role {
		case "table cell", "row header", "column header", "table row header", "table column header":
			return true
		}
		return false
	}
	if cell(current) || current.Role == "table" || current.Role == "tree table" {
		return true
	}
	for _, ancestor := range current.BrailleContext {
		if cell(ancestor) {
			return true
		}
		if atspi.IsWebDocumentRole(ancestor.Role) {
			return false
		}
	}
	return false
}

// observeTableCaret remembers which part of a focused editor holds the caret.
// Firefox keeps focus on the whole editor while the caret moves through cells.
func (state *eventLoopState) observeTableCaret(event atspi.Event) {
	if event.Type == atspi.CaretEvent && event.Detail1 >= 0 && event.Source.Editable {
		state.tableCaret, state.tableCaretFocus = event.Source, state.focusedID
	} else if isFocusEvent(event.Type) && isFocusGainEvent(event) && event.Source.ID() != state.tableCaretFocus {
		// The same editor regaining focus still has its caret in that cell.
		state.tableCaret, state.tableCaretFocus = atspi.Snapshot{}, atspi.ObjectID{}
	}
}

// tableSource is the object table commands start from.
func (state *eventLoopState) tableSource() atspi.Snapshot {
	if state.tableCaretFocus.Valid() && state.tableCaretFocus == state.focusedID && state.current.ID() == state.focusedID {
		return state.tableCaret
	}
	return state.current
}

// syncTable publishes the current object and table before the event loop waits again.
// Browse mode owns the same keys itself.
func (handler *eventReviewHandler) syncTable(keys tableKeyOwner) {
	source := handler.state.tableSource()
	if handler.objectReview != nil {
		handler.objectReview.SetTableFocus(source.ID())
	}
	if keys == nil {
		return
	}
	window := uint64(0)
	if !handler.focusGate.Locked() && !handler.focusGate.Suspended() && !handler.browser.Browsing() && needsTableKeys(source) {
		window = max(1, uint64(handler.state.foregroundState.Client.Window))
	}
	if window != handler.tableWindow {
		handler.tableWindow = window
		handler.logger.Debug("table keys changed", "window", window, "role", source.Role, "source_path", source.Path)
	}
	keys.SetTableNavigation(window)
}

func (handler *eventReviewHandler) presentTable(result review.Result) {
	table := result.Table
	if handler.focusGate.Suspended() || handler.objectReview == nil ||
		!table.CaretMoved && !handler.objectReview.CurrentTableResult(*table) {
		return
	}
	if result.Err != nil {
		handler.logger.Debug("table command unavailable", "error", result.Err)
	}
	handler.state.pending.clear()
	handler.state.tableCommandAt = time.Now()
	spoken := tableSpeech(*table, result.Err, handler.state.presentationOptions)
	request := speechRequest{Text: spoken.Text, Chunks: spoken.Chunks, Role: "system", Cause: "table-cell"}
	if table.Moved || len(table.Texts) != 0 {
		request.Role = "table cell"
	}
	handler.speech.Enqueue(request)
	if !table.Moved || table.CaretMoved || handler.brailleOutput == nil {
		// A moved caret updates Braille through its own focus event.
		return
	}
	options := config.DefaultSettings().Braille
	if handler.live != nil {
		options = handler.live.Load().Braille
	}
	handler.brailleOutput.EnqueueFrame(braille.Frame{Text: brailleJoin(tableCellLabel(table.Cell.Name), tablePositionText(*table)), Cursor: 0, WordWrap: options.WordWrap})
}

func tableCellLabel(name string) string {
	if name == "" {
		return i18n.T("blank")
	}
	return name
}

func tablePositionText(table review.TableResult) string {
	if table.Address != "" {
		return table.Address
	}
	return i18n.Format("Row {0}, column {1}.", strconv.Itoa(table.Cell.TableRowIndex+1), strconv.Itoa(table.Cell.TableColumnIndex+1))
}

func tableSpeech(table review.TableResult, err error, options presentation.Options) presentation.Speech {
	message := func(text string) presentation.Speech {
		return presentation.Speech{Text: text, Chunks: []string{text}}
	}
	switch {
	case errors.Is(err, atspi.ErrSpreadsheetMovement):
		return message(i18n.T("Use the arrow keys to move between cells."))
	case errors.Is(err, atspi.ErrNotInTable):
		return message(i18n.T("Not in a table."))
	case err != nil:
		return message(i18n.T("Table cell unavailable."))
	case table.Move.Reads():
		return tableLineSpeech(table)
	case !table.Moved:
		return message(tableBoundaryText(table.Move))
	}
	label := tableCellLabel(table.Cell.Name)
	if options.Reading != nil && options.Reading.OnlySpeakDisplayedText {
		return message(label)
	}
	chunks := []string{
		presentation.TableHeaderText(table.Cell.TableRowHeaders, "row header", options.SpeechVerbosityLevel),
		presentation.TableHeaderText(table.Cell.TableColumnHeaders, "column header", options.SpeechVerbosityLevel),
		label,
	}
	if table.Cell.Checkable {
		chunks = append(chunks, presentation.SpokenControlStates(table.Cell)...)
	}
	chunks = append(chunks, tablePositionText(table))
	if table.Cell.TableRowSpan > 1 {
		chunks = append(chunks, i18n.Format("Spans {0} rows.", strconv.Itoa(table.Cell.TableRowSpan)))
	}
	if table.Cell.TableColumnSpan > 1 {
		chunks = append(chunks, i18n.Format("Spans {0} columns.", strconv.Itoa(table.Cell.TableColumnSpan)))
	}
	chunks = slices.DeleteFunc(chunks, func(chunk string) bool { return chunk == "" })
	return presentation.Speech{Text: strings.Join(chunks, " "), Chunks: chunks}
}

func tableLineSpeech(table review.TableResult) presentation.Speech {
	labels := make([]string, 0, len(table.Texts)+1)
	for _, text := range table.Texts {
		labels = append(labels, tableCellLabel(text)+",")
	}
	if len(labels) == 0 {
		labels = append(labels, i18n.T("blank")+",")
	}
	position := i18n.Format("Row {0}.", strconv.Itoa(table.Cell.TableRowIndex+1))
	if table.Move == atspi.TableColumn {
		column := strconv.Itoa(table.Cell.TableColumnIndex + 1)
		if table.Spreadsheet {
			column = calcColumnLabel(table.Cell.TableColumnIndex)
		}
		position = i18n.Format("Column {0}.", column)
	}
	labels = append(labels, position)
	if table.Limited {
		labels = append(labels, i18n.T("More cells not read."))
	}
	return presentation.Speech{Text: strings.Join(labels, " "), Chunks: labels}
}

func tableBoundaryText(move atspi.TableMove) string {
	switch move {
	case atspi.TableMoveLeft, atspi.TableMoveRowStart, atspi.TableMoveFirst:
		return i18n.T("Beginning of row.")
	case atspi.TableMoveRight, atspi.TableMoveRowEnd, atspi.TableMoveLast:
		return i18n.T("End of row.")
	case atspi.TableMoveUp, atspi.TableMoveColumnTop:
		return i18n.T("Top of column.")
	default:
		return i18n.T("Bottom of column.")
	}
}

// repeatsTableFocus reports the application restating its unchanged focus after
// a table key. Taking the key briefly deactivates the window, and repeating the
// focused row would sound like the review had moved there.
func (state *eventLoopState) repeatsTableFocus(event atspi.Event) bool {
	return isFocusEvent(event.Type) && event.Source.ID() == state.current.ID() &&
		event.Source.Name == state.current.Name && time.Since(state.tableCommandAt) < 500*time.Millisecond
}

// adoptTableEcho follows the focus a table command moved, without speaking the
// cell again.
func (handler *accessibilityEventHandler) adoptTableEcho(event atspi.Event) {
	state := handler.state
	state.pending.caret.clear()
	state.observeTableCaret(event)
	if isFocusEvent(event.Type) || !event.Source.Editable || belongsToFocusedEditor(event.Source, state.focusedID) {
		state.setCurrent(event.Source)
	}
	state.selection.reset(event.Source)
	if isFocusEvent(event.Type) {
		state.owner.follow(event)
		state.focusedID = event.Source.ID()
		if handler.browser != nil {
			handler.browser.focusProcess = event.Source.ApplicationProcess
			handler.browser.follow(event.Source.ID())
		}
		if handler.objectReview != nil && handler.objectReview.Focus() != event.Source.ID() {
			handler.objectReview.SyncFocus(event.Source.ID())
		}
	}
	if handler.brailleOutput != nil {
		options := config.DefaultSettings().Braille
		if handler.live != nil {
			options = handler.live.Load().Braille
		}
		state.brailleSnapshot = event.Source
		handler.brailleOutput.EnqueueFrame(brailleFocusFrameWithOptions(event.Source, options))
	}
}
