// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"crypto/sha256"
	"slices"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

const maxDocumentBookmarks = 32

type documentBookmark struct {
	page          atspi.DocumentPage
	signature     bookmarkSignature
	origin        NavigationOrigin
	index, offset int
}

type bookmarkSignature struct {
	role, tag, elementID string
	name                 [32]byte
	characters           int
}

func signatureForBookmark(snapshot atspi.Snapshot) bookmarkSignature {
	name := sha256.Sum256([]byte(snapshot.Name))
	if snapshot.Name == "" && snapshot.DocumentTextDigest != ([32]byte{}) {
		name = snapshot.DocumentTextDigest
	}
	return bookmarkSignature{
		role: snapshot.Role, tag: snapshot.HTMLTag, elementID: snapshot.ElementID,
		name: name, characters: snapshot.CharacterCount,
	}
}

// Saved native references can be used only within their own tree generation.
// A history return can instead rebind a matching reading position in the same
// tab and URI, with a fresh, validated accessible reference.
func (worker *Worker) rememberDocumentBookmark(ctx context.Context, cursor *DocumentCursor, position DocumentPosition) {
	if cursor == nil || !position.Object.Valid() || position.Object == position.Document || position.Snapshot.Editable {
		return
	}
	page := cursor.tree.DocumentPage()
	if !page.Tab.Valid() {
		return
	}
	doc, err := cursor.tree.NavigationDocument(ctx, position.Object)
	if err != nil || doc.Context.TopLevel != position.Document {
		return
	}
	index, ok := doc.Index(position.Object.ID())
	if !ok {
		return
	}
	bookmark := documentBookmark{
		page: page, index: index, offset: position.Offset, origin: position.Origin,
		signature: signatureForBookmark(doc.Nodes[index].Snapshot),
	}
	worker.documentBookmarks = slices.DeleteFunc(worker.documentBookmarks, func(saved documentBookmark) bool {
		return saved.page == page
	})
	if len(worker.documentBookmarks) == maxDocumentBookmarks {
		worker.documentBookmarks = worker.documentBookmarks[1:]
	}
	worker.documentBookmarks = append(worker.documentBookmarks, bookmark)
}

func (worker *Worker) newDocumentCursor(tree *atspi.AccessibleTree) (*DocumentCursor, error) {
	cursor, err := NewDocumentCursor(tree)
	if err == nil {
		page := tree.DocumentPage()
		if index := slices.IndexFunc(worker.documentBookmarks, func(saved documentBookmark) bool {
			return saved.page == page
		}); index >= 0 {
			cursor.bookmark = worker.documentBookmarks[index]
		}
	}
	return cursor, err
}

func (bookmark documentBookmark) restore(doc atspi.DocumentSnapshot, place *documentPlace) bool {
	if !bookmark.page.Tab.Valid() || bookmark.index >= len(doc.Nodes) {
		return false
	}
	node := doc.Nodes[bookmark.index]
	if node.Snapshot.Editable || signatureForBookmark(node.Snapshot) != bookmark.signature {
		return false
	}
	place.object, place.offset, place.origin = node.Reference, bookmark.offset, bookmark.origin
	place.readingOnly = true
	return true
}
