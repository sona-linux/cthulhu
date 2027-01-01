// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

/*
#include "adapter_native.h"
*/
import "C"

import (
	"errors"
	"strings"
	"time"
	"unsafe"
)

const (
	documentReadBatch = 64
	// A small change finishes within the first turn, so ordinary commands
	// never wait for another pass through the event loop. Later turns are
	// short because focus and other events are handled between them.
	documentReadFirstTurn = 50 * time.Millisecond
	documentReadTurn      = 10 * time.Millisecond
	documentReplyTimeout  = 800 * time.Millisecond // libatspi's own limit
	// A page can change the same objects continuously while it loads.
	maxDocumentRereads = 1024
)

// errDocumentReadPending means the capture continues in a later callback.
var errDocumentReadPending = errors.New("document objects are still being read")

// documentRead collects what a document capture needs before its walk, level
// by level, with many requests outstanding at once. The walk itself would wait
// for each reply separately and hold the event loop until the page is done.
// It belongs to the GLib thread and holds a reference to each pending object.
type documentRead struct {
	request  treeCaptureRequest
	root     ObjectID
	source   *C.AtspiAccessible     // the root
	known    map[ObjectID]treeEntry // the retained tree, when refreshing one
	pending  []*C.AtspiAccessible
	seen     map[ObjectID]struct{}
	rereads  int
	finished bool
}

// needsNativeRead reports whether a retained object changed since its capture.
func (entry treeEntry) needsNativeRead() bool {
	return entry.snapshotInvalid || entry.textInvalid || entry.geometryInvalid ||
		entry.childrenInvalid || entry.childrenUnavailable || entry.childrenTrimmed
}

// readDocumentObjects reports whether the walk from root can start. It starts
// reading on the first call for a request; the callback which finishes the
// reading captures again with the same request.
func (adapter *Adapter) readDocumentObjects(request treeCaptureRequest, root *C.AtspiAccessible, cache nativeTreeCache) bool {
	rootID := nativeObjectID(root)
	if read := adapter.documentRead; read != nil && read.request.result == request.result && read.root == rootID {
		return read.finished
	}
	adapter.endDocumentRead()
	if adapter.singleReads || C.cthulhu_answers_begin() == 0 {
		return true
	}
	read := &documentRead{request: request, root: rootID, known: cache.nodes, seen: make(map[ObjectID]struct{}),
		source: (*C.AtspiAccessible)(C.g_object_ref(C.gpointer(root)))}
	adapter.documentRead = read
	if read.known == nil {
		read.add(rootID, root)
	}
	for id, entry := range read.known {
		if source := cache.sources[id]; source != nil && entry.needsNativeRead() {
			// The walk does this for a changed object it reads by itself.
			C.atspi_accessible_clear_cache_single(source)
			read.add(id, source)
		}
	}
	return read.turn(documentReadFirstTurn)
}

func (read *documentRead) add(id ObjectID, source *C.AtspiAccessible) {
	if _, seen := read.seen[id]; seen || !id.Valid() || len(read.seen) >= maxTreeNodes {
		return
	}
	read.seen[id] = struct{}{}
	read.pending = append(read.pending, (*C.AtspiAccessible)(C.g_object_ref(C.gpointer(source))))
}

func (read *documentRead) release() {
	for _, source := range read.pending {
		C.g_object_unref(C.gpointer(source))
	}
	read.pending, read.finished = nil, true
}

// turn reads batches until the page is complete or the time is used up.
func (read *documentRead) turn(limit time.Duration) bool {
	started := time.Now()
	captureDiagnosticsFrom(read.request.ctx).beginStage("object-batches", read.root, "")
	defer func() {
		captureDiagnosticsFrom(read.request.ctx).beginStage("event-loop", read.root, "")
	}()
	for len(read.pending) != 0 && time.Since(started) < limit {
		if read.request.ctx.Err() != nil {
			read.release()
			return true
		}
		batch := read.pending[:min(len(read.pending), documentReadBatch)]
		read.pending = read.pending[len(batch):]
		for _, source := range batch {
			if source.cached_properties&C.ATSPI_CACHE_ROLE != 0 {
				refreshMissingControlName(source)
			}
		}
		answering := C.cthulhu_ask_objects(&batch[0], C.guint(len(batch)), C.gint(documentReplyTimeout.Milliseconds())) != 0
		for _, source := range batch {
			if answering {
				read.addChildren(source)
			}
			C.g_object_unref(C.gpointer(source))
		}
		if !answering {
			// Leave a stalled provider to the walk, which reports it.
			read.release()
			return true
		}
	}
	read.finished = len(read.pending) == 0
	return read.finished
}

func (read *documentRead) addChildren(source *C.AtspiAccessible) {
	for index := range int(C.cthulhu_known_child_count(source)) {
		child := C.cthulhu_known_child(source, C.gint(index))
		if child == nil {
			continue
		}
		id := nativeObjectID(child)
		// Retained objects were added at the start if they need reading.
		if _, known := read.known[id]; !known {
			read.add(id, child)
		}
		C.g_object_unref(C.gpointer(child))
	}
}

// forgetAnswers discards what was read from an object which then changed. Its
// new content is read again with a later batch, or by the walk itself.
func (adapter *Adapter) forgetAnswers(eventType string, source *C.AtspiAccessible) {
	read := adapter.documentRead
	if read == nil || !changesDocumentAnswers(eventType) || C.cthulhu_answer_forget(source) == 0 {
		return
	}
	if !read.finished && eventType != DefunctStateEvent && read.rereads < maxDocumentRereads {
		read.rereads++
		read.pending = append(read.pending, (*C.AtspiAccessible)(C.g_object_ref(C.gpointer(source))))
	}
}

// changesDocumentAnswers excludes events about position and focus only.
func changesDocumentAnswers(eventType string) bool {
	switch eventType {
	case FocusEvent, FocusedStateEvent, CaretEvent, TextSelectionChangedEvent, SelectionChangedEvent,
		ActiveDescendantEvent, BoundsChangedEvent, TextBoundsChangedEvent, AnnouncementEvent:
		return false
	}
	return strings.HasPrefix(eventType, "object:") || strings.HasPrefix(eventType, "document:")
}

func (adapter *Adapter) endDocumentRead() {
	if read := adapter.documentRead; read != nil {
		adapter.documentRead = nil
		read.release()
		C.g_object_unref(C.gpointer(read.source))
		C.cthulhu_answers_end()
	}
}

// captureRequestedTree delivers a capture, or schedules more reading for it.
func (adapter *Adapter) captureRequestedTree(request treeCaptureRequest) {
	tree, err := adapter.captureDesktop(request)
	if errors.Is(err, errDocumentReadPending) {
		if C.cthulhu_request_document_read(C.gpointer(unsafe.Pointer(adapter.callbackData))) != 0 {
			return
		}
		adapter.documentRead.release()
		tree, err = adapter.captureDesktop(request)
	}
	adapter.endDocumentRead()
	request.result <- treeCaptureResult{tree: tree, err: err}
}

//export cthulhuAtspiDocumentReadCallback
func cthulhuAtspiDocumentReadCallback(userData unsafe.Pointer) {
	adapter := adapterFromCallback(userData)
	if adapter == nil || adapter.documentRead == nil {
		return
	}
	read := adapter.documentRead
	adapter.applySecureReset()
	// A deferred selection may be waiting its turn behind these callbacks.
	C.cthulhu_flush_selection(adapter.callbackData)
	if adapter.documentRead != read {
		return
	}
	if err := read.request.ctx.Err(); err != nil || adapter.secure.Load() {
		if err == nil {
			err = errors.New("screen lock active")
		}
		adapter.endDocumentRead()
		read.request.result <- treeCaptureResult{err: err}
		return
	}
	if !read.turn(documentReadTurn) &&
		C.cthulhu_request_document_read(C.gpointer(unsafe.Pointer(adapter.callbackData))) != 0 {
		return
	}
	if !read.finished {
		read.release()
	}
	adapter.captureRequestedTree(read.request)
}
