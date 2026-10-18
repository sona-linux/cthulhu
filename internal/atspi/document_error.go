// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"fmt"
	"strings"
)

// libatspi forwards Chromium's missing-object response as an untyped GError.
// Match the queried path exactly; a timeout or unsupported caret is not proof
// that the virtual reading position has disappeared.
func (adapter *Adapter) document_object_error(object ObjectID, err error) error {
	if err == nil || !object.Valid() || !strings.HasSuffix(strings.TrimSpace(err.Error()),
		"could not be processed as object "+object.Path+" does not exist") {
		return err
	}
	adapter.treeMutex.Lock()
	trees := []*AccessibleTree{adapter.tree, adapter.documentTree, adapter.documentTextTree}
	adapter.treeMutex.Unlock()
	for _, tree := range trees {
		if tree == nil {
			continue
		}
		tree.mu.RLock()
		entry := tree.nodes[object]
		tree.mu.RUnlock()
		adapter.treeInvalidations.Add(uint64(tree.Invalidate(object)))
		if entry.hasParent {
			// The parent's cached child list may also predate the removal.
			// Refresh it to discover any replacement while retaining siblings.
			tree.MarkChildrenChanged(entry.parent)
		}
	}
	clear(adapter.documentLineCache)
	return fmt.Errorf("%w: %w", ErrDeadObject, err)
}
