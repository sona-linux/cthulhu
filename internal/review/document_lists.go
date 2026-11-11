// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"errors"
	"strings"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

// DocumentListSnapshot retains exact generation-checked references. Opening a list
// never moves the cursor. Selection may refresh that same retained tree when
// ticking semantics go stale, but it cannot substitute another item.
type DocumentListSnapshot struct {
	Entries  []DocumentListEntry
	Selected int
	Target   DocumentTarget
	Level    int
	focus    atspi.ObjectID
	revision uint64
	epoch    uint64
	tree     *atspi.AccessibleTree
}

type DocumentListEntry struct {
	DocumentPosition
	Label string
}

type documentListReply struct {
	list DocumentListSnapshot
	err  error
}
type documentListRequest struct {
	ctx    context.Context
	target DocumentTarget
	level  int
	result chan documentListReply
}
type documentListSelection struct {
	list  DocumentListSnapshot
	index int
}

// ListDocument is called by the UI worker, never by the input/event loops.
func (worker *Worker) ListDocument(ctx context.Context, target DocumentTarget, level int) (DocumentListSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return DocumentListSnapshot{}, err
	}
	if !validDocumentTarget(target) || level < 0 || level > 6 || target != DocumentHeading && level != 0 {
		return DocumentListSnapshot{}, ErrInvalidDirection
	}
	worker.stateMutex.Lock()
	done, started := worker.done, worker.started
	worker.stateMutex.Unlock()
	if !started {
		return DocumentListSnapshot{}, ErrNoCurrent
	}
	query := &documentListRequest{ctx: ctx, target: target, level: level, result: make(chan documentListReply, 1)}
	select {
	case worker.requests <- request{documentList: query}:
	case <-ctx.Done():
		return DocumentListSnapshot{}, ctx.Err()
	case <-done:
		return DocumentListSnapshot{}, ErrNoCurrent
	}
	select {
	case reply := <-query.result:
		return reply.list, reply.err
	case <-ctx.Done():
		return DocumentListSnapshot{}, ctx.Err()
	case <-done:
		return DocumentListSnapshot{}, ErrNoCurrent
	}
}

func (worker *Worker) SelectDocumentList(list DocumentListSnapshot, index int) error {
	if index < 0 || index >= len(list.Entries) || list.tree == nil {
		return ErrInvalidDirection
	}
	select {
	case worker.requests <- request{documentEpoch: list.epoch, listSelection: &documentListSelection{list: list, index: index}, queuedAt: time.Now()}:
		return nil
	default:
		return ErrRequestQueueFull
	}
}

func (worker *Worker) listDocument(ctx context.Context, cursor *DocumentCursor, query *documentListRequest) (DocumentListSnapshot, error) {
	if err := query.ctx.Err(); err != nil {
		return DocumentListSnapshot{}, err
	}
	worker.stateMutex.Lock()
	list := DocumentListSnapshot{Target: query.target, Level: query.level, focus: worker.latestFocus, revision: worker.focusRevision, epoch: worker.documentEpoch.Load()}
	worker.stateMutex.Unlock()
	if !list.focus.Valid() {
		return list, ErrNoCurrent
	}
	captureContext, cancel := context.WithTimeout(ctx, worker.documentCaptureTimeout)
	defer cancel()
	stop := context.AfterFunc(query.ctx, cancel)
	defer stop()
	tree, err := worker.capturer.CaptureDocument(captureContext, list.focus)
	if err != nil {
		return list, err
	}
	if tree == nil {
		return list, errors.New("capture document list: nil tree")
	}
	ref, err := tree.Reference(list.focus)
	if err != nil {
		return list, err
	}
	doc, err := tree.DocumentView(captureContext, ref)
	if err != nil {
		return list, err
	}
	current := list.focus
	if cursor != nil {
		cursor.mu.Lock()
		if len(cursor.places) > 0 {
			place := cursor.places[len(cursor.places)-1]
			if place.document == doc.Context.TopLevel && (place.focus.ID() == list.focus || place.object.ID() == list.focus) {
				current = place.object.ID()
			}
		}
		cursor.mu.Unlock()
	}
	list.tree = tree
	// Unnamed clickable sections and containers often expose their readable
	// label only in static descendants. Assemble bounded labels once, in
	// reverse tree order, instead of rescanning each candidate's subtree.
	labels := make(map[atspi.ObjectID]string, len(doc.Nodes))
	for index := len(doc.Nodes) - 1; index >= 0; index-- {
		node := doc.Nodes[index]
		if node.Hidden {
			continue
		}
		var childLabels []string
		for _, child := range node.Children {
			childLabels = append(childLabels, labels[child])
		}
		labels[node.Reference.ID()] = documentNodeLabel(node.Snapshot, childLabels)
	}
	parents := make(map[atspi.ObjectID]atspi.ObjectID, len(doc.Nodes))
	indices := make(map[atspi.ObjectID]int)
	for _, node := range doc.Nodes {
		parents[node.Reference.ID()] = node.Parent
		if node.Hidden || !documentTargetMatches(query.target, node, query.level) {
			continue
		}
		indices[node.Reference.ID()] = len(list.Entries)
		list.Entries = append(list.Entries, DocumentListEntry{DocumentPosition: DocumentPosition{Document: doc.Context.TopLevel, Object: node.Reference, Snapshot: node.Snapshot, Origin: StructuralNavigation}, Label: labels[node.Reference.ID()]})
	}
	for id := current; id.Valid(); id = parents[id] {
		if index, ok := indices[id]; ok {
			list.Selected = index
			break
		}
	}
	if !worker.currentDocumentList(list) {
		return DocumentListSnapshot{}, atspi.ErrStaleObject
	}
	return list, captureContext.Err()
}

// documentNodeLabel is the bounded readable label for one captured node:
// its own name, else its text, else its children's labels in provider
// order. Password text never contributes its text or descendants.
func documentNodeLabel(snapshot atspi.Snapshot, childLabels []string) string {
	label := strings.TrimSpace(snapshot.Name)
	if snapshot.Role != "password text" {
		if label == "" {
			label = strings.TrimSpace(snapshot.Text)
		}
		if label == "" {
			var parts []string
			size := 0
			for _, part := range childLabels {
				part = strings.TrimSpace(part)
				if part != "" {
					parts = append(parts, part)
					size += len(part)
				}
				if size >= 900 {
					break
				}
			}
			label = strings.Join(parts, " ")
		}
	}
	label = strings.TrimSpace(label)
	runes := []rune(label)
	if len(runes) > 225 {
		label = string(runes[:225])
	}
	return label
}

// documentDescendantLabel assembles the label for one node's subtree using
// the same policy as document lists, without labeling the whole document.
// Hidden subtrees contribute nothing.
func documentDescendantLabel(doc atspi.DocumentSnapshot, index int) string {
	end := doc.SubtreeEnd(index)
	labels := make(map[atspi.ObjectID]string, end-index+1)
	for i := end; i >= index; i-- {
		node := doc.Nodes[i]
		if node.Hidden {
			continue
		}
		var childLabels []string
		for _, child := range node.Children {
			childLabels = append(childLabels, labels[child])
		}
		labels[node.Reference.ID()] = documentNodeLabel(node.Snapshot, childLabels)
	}
	return labels[doc.Nodes[index].Reference.ID()]
}

func (worker *Worker) currentDocumentList(list DocumentListSnapshot) bool {
	worker.stateMutex.Lock()
	defer worker.stateMutex.Unlock()
	return list.focus == worker.latestFocus && list.revision == worker.focusRevision && list.epoch == worker.documentEpoch.Load()
}

func (worker *Worker) selectDocumentList(ctx context.Context, cursor *DocumentCursor, selection *documentListSelection) (Result, *DocumentCursor) {
	list := selection.list
	result := Result{DocumentEpoch: list.epoch, DocumentTarget: list.Target, DocumentLevel: list.Level, DocumentFocus: list.focus}
	position := list.Entries[selection.index]
	candidate := cursor
	var doc atspi.DocumentSnapshot
	for recaptures := 0; ; recaptures++ {
		var retryable bool
		var err error
		doc, candidate, retryable, err = worker.validateDocumentListSelection(ctx, list, position, candidate)
		if err == nil {
			break
		}
		if !retryable || recaptures == 2 {
			result.Err = err
			return result, cursor
		}
		if result.CaptureReason == nil {
			result.CaptureReason = err
		}
		result.DocumentDiagnostics.CaptureAttempts++
		if captureErr := worker.recaptureDocumentList(ctx, list, &result); captureErr != nil {
			result.Err = captureErr
			return result, cursor
		}
	}
	cursor = candidate
	cursor.mu.Lock()
	place := &cursor.places[len(cursor.places)-1]
	place.object, place.offset, place.origin = position.Object, 0, StructuralNavigation
	place.tableCell = atspi.ObjectID{}
	remember_text_parent(doc, place)
	result.DocumentPosition = documentPosition(doc, *place)
	cursor.mu.Unlock()
	result.Moved = true
	// Use the exact validated target. A same-tree refresh may update its
	// semantics, but selection must never choose a replacement item.
	return worker.placeDocument(ctx, cursor, result), cursor
}

func (worker *Worker) validateDocumentListSelection(ctx context.Context, list DocumentListSnapshot, position DocumentListEntry, cursor *DocumentCursor) (atspi.DocumentSnapshot, *DocumentCursor, bool, error) {
	if !worker.currentDocumentList(list) {
		return atspi.DocumentSnapshot{}, cursor, false, atspi.ErrStaleObject
	}
	if _, err := list.tree.Resolve(position.Object); err != nil {
		return atspi.DocumentSnapshot{}, cursor, documentNeedsCapture(err), err
	}
	doc, err := list.tree.DocumentView(ctx, position.Object)
	if err != nil {
		return atspi.DocumentSnapshot{}, cursor, documentNeedsCapture(err), err
	}
	if doc.Context.TopLevel != position.Document {
		return atspi.DocumentSnapshot{}, cursor, false, atspi.ErrStaleObject
	}
	found := false
	for _, node := range doc.Nodes {
		if node.Reference == position.Object && !node.Hidden && documentTargetMatches(list.Target, node, list.Level) {
			found = true
			break
		}
	}
	if !found {
		return atspi.DocumentSnapshot{}, cursor, false, atspi.ErrStaleObject
	}
	if cursor == nil || cursor.tree != list.tree {
		cursor, _ = NewDocumentCursor(list.tree)
	}
	if _, err := cursor.SyncFocus(ctx, list.focus); err != nil {
		return atspi.DocumentSnapshot{}, cursor, documentNeedsCapture(err), err
	}
	if !worker.currentDocumentList(list) {
		return atspi.DocumentSnapshot{}, cursor, false, atspi.ErrStaleObject
	}
	return doc, cursor, false, nil
}

// recaptureDocumentList refreshes dirty semantics in the list's retained
// tree. A different tree cannot prove that the list's generation-checked
// references still name the same objects, so it is not a substitute.
func (worker *Worker) recaptureDocumentList(ctx context.Context, list DocumentListSnapshot, result *Result) error {
	captureContext, cancel := context.WithTimeout(ctx, worker.documentCaptureTimeout)
	defer cancel()
	started := time.Now()
	tree, err := worker.capturer.CaptureDocument(captureContext, list.focus)
	result.CaptureDuration += time.Since(started)
	if err != nil {
		return err
	}
	if tree == nil {
		return errors.New("capture document list: nil tree")
	}
	if tree != list.tree {
		return atspi.ErrStaleObject
	}
	return nil
}
