// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"errors"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

func TestDocumentListPreservesCursorAndSelectsExactTarget(t *testing.T) {
	tree, cursor := webCursor(t)
	ctx := context.Background()
	if _, err := cursor.SyncFocus(ctx, webID("/doc")); err != nil {
		t.Fatal(err)
	}
	capturer := &readAllCapturer{tree: tree}
	worker, _ := NewWorker(capturer, time.Second)
	worker.SyncFocus(webID("/doc"))
	before := cursor.diagnosticState()
	list, err := worker.listDocument(ctx, cursor, &documentListRequest{ctx: ctx, target: DocumentHeading})
	if err != nil || len(list.Entries) != 2 {
		t.Fatalf("heading list: %+v %v", list, err)
	}
	if after := cursor.diagnosticState(); after != before {
		t.Fatalf("opening moved cursor: %+v -> %+v", before, after)
	}
	result, cursor := worker.selectDocumentList(ctx, cursor, &documentListSelection{list: list, index: 1})
	if result.Err != nil || !result.Moved || result.DocumentPosition.Object != list.Entries[1].Object {
		t.Fatalf("selection: %+v", result)
	}
	list, err = worker.listDocument(ctx, cursor, &documentListRequest{ctx: ctx, target: DocumentHeading})
	if err != nil || list.Selected != 1 {
		t.Fatalf("did not preserve current row: %+v %v", list, err)
	}
	filtered, err := worker.listDocument(ctx, cursor, &documentListRequest{ctx: ctx, target: DocumentHeading, level: 2})
	if err != nil || len(filtered.Entries) != 2 || filtered.Entries[0].Snapshot.HeadingLevel != 2 {
		t.Fatalf("level filter: %+v %v", filtered, err)
	}
}

func TestDocumentListRejectsChangedTargetsAndOwnership(t *testing.T) {
	for _, change := range []string{"target removed", "target reused", "target hidden", "focus changed", "document reloaded"} {
		t.Run(change, func(t *testing.T) {
			tree, cursor := webCursor(t)
			ctx := context.Background()
			worker, _ := NewWorker(&readAllCapturer{tree: tree}, time.Second)
			worker.SyncFocus(webID("/doc"))
			list, err := worker.listDocument(ctx, cursor, &documentListRequest{ctx: ctx, target: DocumentHeading})
			if err != nil {
				t.Fatal(err)
			}
			switch change {
			case "target removed":
				tree.Invalidate(list.Entries[0].Object.ID())
			case "target reused":
				tree.Invalidate(list.Entries[0].Object.ID())
				if err := tree.Replace(webID("/root"), webNodes()); err != nil {
					t.Fatal(err)
				}
			case "target hidden":
				nodes := webNodes()
				nodes[3].Geometry = atspi.Geometry{VisibilityKnown: true}
				if err := tree.Replace(webID("/root"), nodes); err != nil {
					t.Fatal(err)
				}
			case "focus changed":
				worker.SyncFocus(webID("/chrome"))
			case "document reloaded":
				worker.ResetDocument(webID("/doc"), webID("/doc"))
			}
			result, _ := worker.selectDocumentList(ctx, cursor, &documentListSelection{list: list, index: 0})
			if result.Err == nil || result.Moved {
				t.Fatalf("stale selection succeeded: %+v", result)
			}
		})
	}
}

type refreshingListCapturer struct {
	*readAllCapturer
	captures   int
	refresh    bool
	dirtyPath  string
	captureErr error
}

func (capturer *refreshingListCapturer) CaptureDocument(ctx context.Context, focus atspi.ObjectID) (*atspi.AccessibleTree, error) {
	capturer.captures++
	if capturer.refresh && capturer.captureErr != nil {
		return nil, capturer.captureErr
	}
	if capturer.refresh {
		nodes := webNodes()
		nodes[4].Geometry = atspi.Geometry{VisibilityKnown: true}
		nodes[5].Geometry = atspi.Geometry{VisibilityKnown: true, Visible: true}
		if err := capturer.tree.Replace(webID("/root"), nodes); err != nil {
			return nil, err
		}
		if capturer.dirtyPath != "" {
			capturer.tree.InvalidateSnapshot(webID(capturer.dirtyPath))
		}
	}
	return capturer.readAllCapturer.CaptureDocument(ctx, focus)
}

func TestDocumentListSelectsExactTargetAfterTickingRefresh(t *testing.T) {
	for _, stalePath := range []string{"/first", "/button"} {
		t.Run(stalePath, func(t *testing.T) {
			tree, cursor := webCursor(t)
			ctx := context.Background()
			if _, err := cursor.SyncFocus(ctx, webID("/doc")); err != nil {
				t.Fatal(err)
			}
			capturer := &refreshingListCapturer{readAllCapturer: &readAllCapturer{tree: tree}}
			worker, _ := NewWorker(capturer, time.Second)
			worker.SyncFocus(webID("/doc"))
			list, err := worker.listDocument(ctx, cursor, &documentListRequest{ctx: ctx, target: DocumentHeading})
			if err != nil {
				t.Fatal(err)
			}
			target := list.Entries[0].Object
			capturer.refresh = true
			if tree.InvalidateSnapshot(webID(stalePath)) != 1 {
				t.Fatalf("did not invalidate %s", stalePath)
			}
			result, _ := worker.selectDocumentList(ctx, cursor, &documentListSelection{list: list, index: 0})
			if result.Err != nil || !result.Moved || result.DocumentPosition.Object != target {
				t.Fatalf("selection after ticking refresh: %+v", result)
			}
			if capturer.captures != 2 {
				t.Fatalf("captures = %d, want opening capture plus one recapture", capturer.captures)
			}
			if result.DocumentDiagnostics.CaptureAttempts != 1 {
				t.Fatalf("capture attempts = %d, want 1", result.DocumentDiagnostics.CaptureAttempts)
			}
		})
	}
}

func TestDocumentListTickingRefreshIsBounded(t *testing.T) {
	tree, cursor := webCursor(t)
	ctx := context.Background()
	if _, err := cursor.SyncFocus(ctx, webID("/doc")); err != nil {
		t.Fatal(err)
	}
	capturer := &refreshingListCapturer{readAllCapturer: &readAllCapturer{tree: tree}, dirtyPath: "/button"}
	worker, _ := NewWorker(capturer, time.Second)
	worker.SyncFocus(webID("/doc"))
	list, err := worker.listDocument(ctx, cursor, &documentListRequest{ctx: ctx, target: DocumentHeading})
	if err != nil {
		t.Fatal(err)
	}
	capturer.refresh = true
	tree.InvalidateSnapshot(list.Entries[0].Object.ID())
	result, _ := worker.selectDocumentList(ctx, cursor, &documentListSelection{list: list, index: 0})
	if result.Err == nil || result.Moved {
		t.Fatalf("perpetually ticking selection succeeded: %+v", result)
	}
	if capturer.captures != 3 {
		t.Fatalf("captures = %d, want opening capture plus two recaptures", capturer.captures)
	}
	if result.DocumentDiagnostics.CaptureAttempts != 2 {
		t.Fatalf("capture attempts = %d, want 2", result.DocumentDiagnostics.CaptureAttempts)
	}
	if !errors.Is(result.CaptureReason, atspi.ErrStaleSnapshot) {
		t.Fatalf("capture reason = %v, want stale snapshot", result.CaptureReason)
	}
}

func TestDocumentListRecaptureFailureReportsCaptureError(t *testing.T) {
	tree, cursor := webCursor(t)
	ctx := context.Background()
	if _, err := cursor.SyncFocus(ctx, webID("/doc")); err != nil {
		t.Fatal(err)
	}
	capturer := &refreshingListCapturer{readAllCapturer: &readAllCapturer{tree: tree}}
	worker, _ := NewWorker(capturer, time.Second)
	worker.SyncFocus(webID("/doc"))
	list, err := worker.listDocument(ctx, cursor, &documentListRequest{ctx: ctx, target: DocumentHeading})
	if err != nil {
		t.Fatal(err)
	}
	capturer.refresh = true
	capturer.captureErr = atspi.ErrProviderHung
	tree.InvalidateSnapshot(list.Entries[0].Object.ID())
	result, returned := worker.selectDocumentList(ctx, cursor, &documentListSelection{list: list, index: 0})
	if !errors.Is(result.Err, atspi.ErrProviderHung) || result.Moved {
		t.Fatalf("recapture failure was masked: %+v", result)
	}
	if returned != cursor {
		t.Fatal("failed selection replaced the original cursor")
	}
	if !errors.Is(result.CaptureReason, atspi.ErrStaleSnapshot) {
		t.Fatalf("capture reason = %v, want stale snapshot", result.CaptureReason)
	}
	if capturer.captures != 2 {
		t.Fatalf("captures = %d, want opening capture plus failed recapture", capturer.captures)
	}
}

func TestDocumentListRecaptureRejectsDifferentTree(t *testing.T) {
	tree, cursor := webCursor(t)
	ctx := context.Background()
	if _, err := cursor.SyncFocus(ctx, webID("/doc")); err != nil {
		t.Fatal(err)
	}
	worker, _ := NewWorker(&readAllCapturer{tree: tree}, time.Second)
	worker.SyncFocus(webID("/doc"))
	list, err := worker.listDocument(ctx, cursor, &documentListRequest{ctx: ctx, target: DocumentHeading})
	if err != nil {
		t.Fatal(err)
	}
	fresh, _ := webCursor(t)
	worker.capturer = &readAllCapturer{tree: fresh}
	tree.InvalidateSnapshot(list.Entries[0].Object.ID())
	result, _ := worker.selectDocumentList(ctx, cursor, &documentListSelection{list: list, index: 0})
	if result.Err == nil || result.Moved {
		t.Fatalf("selection substituted a target from a different tree: %+v", result)
	}
}

func TestDocumentListDescendantLabelsExcludeHiddenAndPasswordText(t *testing.T) {
	node := func(path, role, text string, children ...string) atspi.TreeNode {
		snapshot := atspi.Snapshot{BusName: webID(path).BusName, Path: path, Role: role, Text: text}
		entry := atspi.TreeNode{Snapshot: snapshot}
		for _, child := range children {
			entry.Children = append(entry.Children, webID(child))
		}
		return entry
	}
	nodes := []atspi.TreeNode{
		node("/doc", "document web", "", "/clickable"),
		node("/clickable", "section", "", "/text", "/hidden", "/password"),
		node("/text", "static", "Clickable text"),
		node("/hidden", "static", "Hidden content"),
		node("/password", "password text", "private fixture password"),
	}
	nodes[1].Snapshot.SupportsClick = true
	nodes[3].Geometry = atspi.Geometry{VisibilityKnown: true}
	tree, err := atspi.NewAccessibleTree(webID("/doc"), nodes)
	if err != nil {
		t.Fatal(err)
	}
	worker, _ := NewWorker(&readAllCapturer{tree: tree}, time.Second)
	worker.SyncFocus(webID("/doc"))
	ctx := context.Background()
	list, err := worker.listDocument(ctx, nil, &documentListRequest{ctx: ctx, target: DocumentClickable})
	if err != nil || len(list.Entries) != 1 || list.Entries[0].Label != "Clickable text" {
		t.Fatalf("unsafe or missing descendant label: %+v %v", list, err)
	}
}

func TestDocumentClickableMoveNamesUnnamedSectionFromDescendants(t *testing.T) {
	for _, tc := range []struct {
		name     string
		rootName string
		rootText string
		editable bool
		wantName string
	}{
		{name: "descendant label", wantName: "Clickable text"},
		{name: "whitespace name and text", rootName: " \t", rootText: " ", wantName: "Clickable text"},
		{name: "editable clickable", editable: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			node := func(path, role, text string, children ...string) atspi.TreeNode {
				snapshot := atspi.Snapshot{BusName: webID(path).BusName, Path: path, Role: role, Text: text}
				entry := atspi.TreeNode{Snapshot: snapshot}
				for _, child := range children {
					entry.Children = append(entry.Children, webID(child))
				}
				return entry
			}
			nodes := []atspi.TreeNode{
				node("/doc", "document web", "", "/start", "/clickable"),
				node("/start", "static", "Before"),
				node("/clickable", "section", tc.rootText, "/text", "/hidden", "/password"),
				node("/text", "static", "Clickable text"),
				node("/hidden", "static", "Hidden content"),
				node("/password", "password text", "private fixture password"),
			}
			nodes[2].Snapshot.Name = tc.rootName
			nodes[2].Snapshot.SupportsClick = true
			nodes[2].Snapshot.Editable = tc.editable
			nodes[4].Geometry = atspi.Geometry{VisibilityKnown: true}
			tree, err := atspi.NewAccessibleTree(webID("/doc"), nodes)
			if err != nil {
				t.Fatal(err)
			}
			cursor, err := NewDocumentCursor(tree)
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			focused, err := cursor.SyncFocus(ctx, webID("/clickable"))
			if err != nil {
				t.Fatal(err)
			}
			if focused.Snapshot.Name != tc.rootName {
				t.Fatalf("non-structural snapshot name = %q, want captured name %q", focused.Snapshot.Name, tc.rootName)
			}
			if _, err := cursor.SyncFocus(ctx, webID("/start")); err != nil {
				t.Fatal(err)
			}
			move, err := cursor.Move(ctx, DocumentClickable, 0, false)
			if err != nil || !move.Moved || move.Position.Object.ID() != webID("/clickable") {
				t.Fatalf("clickable move: %+v %v", move, err)
			}
			if move.Position.Snapshot.Name != tc.wantName {
				t.Fatalf("landed snapshot name = %q, want %q", move.Position.Snapshot.Name, tc.wantName)
			}
			ref, err := tree.Reference(webID("/clickable"))
			if err != nil {
				t.Fatal(err)
			}
			captured, err := tree.Resolve(ref)
			if err != nil {
				t.Fatal(err)
			}
			if captured.Name != tc.rootName {
				t.Fatalf("captured snapshot mutated: name = %q, want %q", captured.Name, tc.rootName)
			}
		})
	}
}

func TestWorkerDocumentListUsesOrderedRequests(t *testing.T) {
	tree, _ := webCursor(t)
	worker, cancel := startWorker(t, &readAllCapturer{tree: tree}, time.Second)
	defer cancel()
	worker.SyncFocus(webID("/doc"))
	ctx, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	list, err := worker.ListDocument(ctx, DocumentHeading, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.SelectDocumentList(list, 1); err != nil {
		t.Fatal(err)
	}
	result := waitResult(t, worker)
	if result.Err != nil || !result.Moved || result.DocumentPosition.Object != list.Entries[1].Object {
		t.Fatalf("queued selection: %+v", result)
	}
}

func TestAdditionalDocumentListRoles(t *testing.T) {
	for target, roles := range map[DocumentTarget][]string{DocumentAnnotation: {"content deletion", "content insertion", "mark"}, DocumentInternalFrame: {"internal frame"}, DocumentMath: {"math"}} {
		for _, role := range roles {
			if !documentTargetMatches(target, atspi.DocumentNode{Snapshot: atspi.Snapshot{Role: role}}, 0) {
				t.Fatalf("missing %s", role)
			}
		}
	}
}
