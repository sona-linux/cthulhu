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
	"errors"
	"time"
)

// WarmDocument captures and syncs the currently focused document in the
// background so the first navigation key does not pay for a cold capture.
// Best-effort: a full queue or a focus outside web content is ignored by
// the worker, and no result is delivered.
func (worker *Worker) WarmDocument() {
	worker.stateMutex.Lock()
	defer worker.stateMutex.Unlock()
	focus := worker.latestFocus
	if !focus.Valid() {
		return
	}
	select {
	case worker.requests <- request{documentEpoch: worker.documentEpoch.Load(), warmDocumentFocus: focus, queuedAt: time.Now()}:
	default:
	}
}

func (worker *Worker) MoveDocumentCaret(command DocumentCaretCommand) error {
	return worker.MoveDocumentCaretFrom(CommandInput{}, command)
}

// MoveDocumentCaretFrom queues a caret move issued by the given key press.
func (worker *Worker) MoveDocumentCaretFrom(input CommandInput, command DocumentCaretCommand) error {
	if !command.valid() {
		return ErrInvalidDirection
	}
	return worker.queueDocumentRequest(request{inputTime: input.Time, caretCommand: command})
}

func (worker *Worker) ActivateDocumentCaret() error {
	return worker.ActivateDocumentCaretFrom(CommandInput{})
}

// ActivateDocumentCaretFrom queues activation issued by the given key press.
func (worker *Worker) ActivateDocumentCaretFrom(input CommandInput) error {
	return worker.queueDocumentRequest(request{inputTime: input.Time, activate: true})
}

func (worker *Worker) ReadAll(ctx context.Context) error {
	if ctx == nil {
		return errors.New("read all: nil context")
	}
	return worker.queueDocumentRequest(request{readAll: ctx})
}

func (worker *Worker) JumpToDocumentFragment(fragment string) error {
	if fragment == "" {
		return ErrInvalidDirection
	}
	return worker.queueDocumentRequest(request{fragment: fragment})
}

// queueDocumentRequest records demand only when an interactive request was
// accepted. Serializing this with warm-up startup covers commands queued
// before the speculative capture even begins.
func (worker *Worker) queueDocumentRequest(queued request) error {
	worker.stateMutex.Lock()
	defer worker.stateMutex.Unlock()
	queued.documentEpoch = worker.documentEpoch.Load()
	queued.queuedAt = time.Now()
	queued.inputTime = worker.stampCommand(CommandInput{Time: queued.inputTime})
	select {
	case worker.requests <- queued:
		worker.lastDocumentDemand = queued.queuedAt
		worker.demandDocumentLocked(queued.documentEpoch)
		return nil
	default:
		return ErrRequestQueueFull
	}
}
