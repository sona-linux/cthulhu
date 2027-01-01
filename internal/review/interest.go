// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"errors"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

// Interest belongs to the review worker. Zone bounds are provider coordinates;
// callers must resolve fresh source/window geometry before screen capture.
// A flat zone must never silently fall back to the larger object's bounds.
type Interest struct {
	Offset  int // -1 means use the native caret; virtual browser carets supply an offset.
	Object  atspi.ObjectID
	Focus   atspi.ObjectID
	Zone    atspi.Rectangle
	HasZone bool
	// Character is the exact flat review position inside Zone, when the
	// provider exposes text offsets.
	Character    int
	HasCharacter bool
}

type interestMode uint8

const (
	implicitInterest interestMode = iota
	objectInterest
	flatInterest
	tableInterest
)

type interestReply struct {
	interest Interest
	err      error
}
type interestRequest struct {
	ctx           context.Context
	result        chan interestReply
	focusRevision uint64
	pinned        bool
}

// ObjectOfInterest is ordered with navigation, and never captures a tree. Call
// it on a worker. Explicit review wins over a virtual browser caret, then focus.
// Failed/stale explicit review returns an error instead of capturing focus.
func (worker *Worker) ObjectOfInterest(ctx context.Context) (Interest, error) {
	resolve := worker.requestInterest(ctx, false)
	return resolve()
}

// QueueInterest orders the query with review commands at shortcut dispatch.
// The caller can wait for the answer while other commands continue to dispatch.
func (worker *Worker) QueueInterest(ctx context.Context) func() (Interest, error) {
	return worker.requestInterest(ctx, true)
}

func (worker *Worker) requestInterest(ctx context.Context, pinned bool) func() (Interest, error) {
	failure := func(err error) func() (Interest, error) {
		return func() (Interest, error) { return Interest{}, err }
	}
	if err := ctx.Err(); err != nil {
		return failure(err)
	}
	worker.stateMutex.Lock()
	done, started, revision := worker.done, worker.started, worker.focusRevision
	worker.stateMutex.Unlock()
	if !started {
		return failure(errors.New("review worker is not running"))
	}
	select {
	case <-done:
		return failure(ErrNoCurrent)
	default:
	}
	query := &interestRequest{ctx: ctx, result: make(chan interestReply, 1), focusRevision: revision, pinned: pinned}
	if pinned {
		if worker.enqueue(request{interest: query}) != nil {
			return failure(ErrNoCurrent)
		}
	} else {
		worker.keepQueuedCaret()
		select {
		case worker.requests <- request{interest: query}:
		case <-ctx.Done():
			return failure(ctx.Err())
		case <-done:
			return failure(ErrNoCurrent)
		}
	}
	return func() (Interest, error) {
		select {
		case reply := <-query.result:
			return reply.interest, reply.err
		case <-ctx.Done():
			return Interest{}, ctx.Err()
		case <-done:
			return Interest{}, ErrNoCurrent
		}
	}
}

func resolveInterest(ctx context.Context, focus atspi.ObjectID, explicit interestMode, cursor *Cursor, flat *FlatCursor, flatTree *atspi.AccessibleTree, document *DocumentCursor) (Interest, error) {
	if err := ctx.Err(); err != nil {
		return Interest{}, err
	}
	if !focus.Valid() {
		return Interest{}, ErrNoCurrent
	}
	switch explicit {
	case objectInterest:
		if cursor == nil {
			return Interest{}, ErrNoCurrent
		}
		position, err := cursor.Current()
		return Interest{Object: position.Current.ID(), Offset: -1}, err
	case flatInterest:
		if err := flat.Refresh(ctx, flatTree, focus); err != nil {
			return Interest{}, err
		}
		position := flat.position(Character)
		if !position.Bounds.Valid() {
			return Interest{}, atspi.ErrStaleGeometry
		}
		return Interest{Object: position.Object, Offset: -1, Zone: position.Bounds, HasZone: true,
			Character: position.Offset, HasCharacter: position.HasOffset}, nil
	}
	if document != nil {
		position, err := document.SyncFocus(ctx, focus)
		if err == nil && position.Origin != NativeNavigation {
			return Interest{Object: position.Object.ID(), Offset: position.Offset}, nil
		}
		if err != nil && !errors.Is(err, atspi.ErrNotInDocument) && !errors.Is(err, atspi.ErrObjectNotFound) {
			return Interest{}, err
		}
	}
	return Interest{Object: focus, Offset: -1}, nil
}
