// Cthulhu screen reader.
// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"errors"
	"strings"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

// ErrNoStatusBar means the window shows no status bar of its own.
var ErrNoStatusBar = errors.New("no status bar in this window")

// WindowText is the displayed text of the current window, one entry per
// visual line. SourceContexts covers every object that supplied text.
type WindowText struct {
	Title          string
	Lines          []string
	SourceContexts [][]atspi.Snapshot
	Completeness   FlatCompleteness
}

type windowTextReply struct {
	text WindowText
	err  error
}

type windowTextRequest struct {
	ctx       context.Context
	statusBar bool
	result    chan windowTextReply
}

// ReadWindow returns what flat review would show, without moving its cursor or
// changing the object of interest. Call it on a worker, never an event loop.
func (worker *Worker) ReadWindow(ctx context.Context) (WindowText, error) {
	return worker.requestWindowText(ctx, false)
}

// ReadStatusBar returns only the window's status bar. A page's own live status
// text is web content and does not count as one.
func (worker *Worker) ReadStatusBar(ctx context.Context) (WindowText, error) {
	return worker.requestWindowText(ctx, true)
}

func (worker *Worker) requestWindowText(ctx context.Context, statusBar bool) (WindowText, error) {
	worker.stateMutex.Lock()
	done, started := worker.done, worker.started
	worker.stateMutex.Unlock()
	if !started {
		return WindowText{}, ErrNoCurrent
	}
	query := &windowTextRequest{ctx: ctx, statusBar: statusBar, result: make(chan windowTextReply, 1)}
	worker.keepQueuedCaret()
	select {
	case worker.requests <- request{windowText: query}:
	case <-ctx.Done():
		return WindowText{}, ctx.Err()
	case <-done:
		return WindowText{}, ErrNoCurrent
	}
	select {
	case reply := <-query.result:
		return reply.text, reply.err
	case <-ctx.Done():
		return WindowText{}, ctx.Err()
	case <-done:
		return WindowText{}, ErrNoCurrent
	}
}

func (worker *Worker) readWindowText(ctx context.Context, cursor *FlatCursor, tree *atspi.AccessibleTree, query *windowTextRequest) (WindowText, *atspi.AccessibleTree, error) {
	if err := query.ctx.Err(); err != nil {
		return WindowText{}, tree, err
	}
	readContext, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(query.ctx, cancel)
	defer stop()
	result, tree := worker.refreshFlat(readContext, cursor, tree)
	if result.Err != nil {
		return WindowText{}, tree, result.Err
	}
	text, err := cursor.windowText(query.statusBar)
	return text, tree, err
}

func (cursor *FlatCursor) windowText(statusBar bool) (WindowText, error) {
	text := WindowText{Completeness: cursor.completeness}
	if len(cursor.rootContext) != 0 {
		text.Title = cursor.rootContext[0].Name
	}
	if statusBar && !cursor.hasStatusBar() {
		return WindowText{}, ErrNoStatusBar
	}
	for _, line := range cursor.lines {
		var parts []string
		for _, zone := range line.zones {
			if statusBar && !cursor.inStatusBar(zone.object) {
				continue
			}
			if part := strings.TrimSpace(zone.text); part != "" {
				parts = append(parts, part)
				text.SourceContexts = append(text.SourceContexts, cursor.sourceContext(zone.object))
			}
		}
		if len(parts) != 0 {
			text.Lines = append(text.Lines, strings.Join(parts, " "))
		}
	}
	return text, nil
}

func (cursor *FlatCursor) hasStatusBar() bool {
	for id, snapshot := range cursor.snapshots {
		if snapshot.Role == "status bar" && cursor.inStatusBar(id) {
			return true
		}
	}
	return false
}

// inStatusBar reports an object inside the application's status bar. Browsers
// give the same role to a page's live status region.
func (cursor *FlatCursor) inStatusBar(id atspi.ObjectID) bool {
	found := false
	for ; id.Valid(); id = cursor.parents[id] {
		role := cursor.snapshots[id].Role
		if atspi.IsWebDocumentRole(role) {
			return false
		}
		found = found || role == "status bar"
	}
	return found
}
