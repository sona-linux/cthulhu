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
	"strings"
	"sync"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

// NavigationOrigin distinguishes native focus from document navigation for
// the future browse/focus-mode policy. Flat review never changes this cursor.
type NavigationOrigin uint8

const (
	NativeNavigation NavigationOrigin = iota
	StructuralNavigation
	CaretNavigation
)

type DocumentPosition struct {
	Document atspi.ObjectReference
	Object   atspi.ObjectReference
	Snapshot atspi.Snapshot
	// LinkedHeading is the link associated with a heading target, if any.
	LinkedHeading *atspi.Snapshot
	Origin        NavigationOrigin
	Offset        int
}

// DocumentMoveResult reports whether a semantic move crossed a document
// boundary and wrapped to the opposite end.
type DocumentMoveResult struct {
	Position DocumentPosition
	Moved    bool
	Wrapped  bool
}

// ErrNoDocumentAction is a valid reading location without an unambiguous
// activation target. It does not require a document recapture.
var ErrNoDocumentAction = errors.New("current document item has no activation target")

type documentPlace struct {
	document  atspi.ObjectReference
	object    atspi.ObjectReference
	focus     atspi.ObjectReference
	origin    NavigationOrigin
	offset    int
	tableCell atspi.ObjectID
	// readText is the childless object whose own text the caret last read. A
	// page replacing its content can briefly show a paragraph without its
	// text child; see returnedTextChild.
	readText              atspi.ObjectReference
	tableRow, tableColumn int
	// A recovered reading position must be explicitly visited before it can
	// be used for activation.
	readingOnly bool
	// A text child can be replaced while its parent and adjacent siblings live.
	// Generation-checked boundaries distinguish replacement from insertion.
	textParent, textPrevious, textNext atspi.ObjectReference
	// Ticking pages can recreate every child of the surviving text parent at
	// once, retiring all sibling references. The child index and count then
	// re-resolve the same navigation line under that generation-checked
	// parent. Count zero means no index was retained.
	textChildIndex, textChildCount int
	// The same bounded evidence for non-text children (recreated button
	// rows and containers): immediate parent, adjacent siblings, and the
	// child's index and count under that generation-checked parent.
	parent, parentPrevious, parentNext atspi.ObjectReference
	parentChildIndex, parentChildCount int
	// parentChildRole is the saved child's role under that parent. Generic
	// replacement recovery must match it, so a slot cannot transfer the
	// place to an unrelated kind of object.
	parentChildRole string
	// Bounded surviving ancestry is a navigation fallback, never an action target.
	recoveryParents []atspi.ObjectReference
	// replicaSteps[i] is the slot, below recoveryParents[i], on the path down
	// to object. A page that rebuilds a whole subtree (a chat client
	// re-rendering its latest turn) retires every reference on that path;
	// the same slots, roles and content below the nearest survivor name the
	// rebuilt copy of the same reading position.
	replicaSteps []replicaStep
	// recoveryNeighbors[i] are the generation-checked siblings, under
	// recoveryParents[i], of the child on the path down to object. When that
	// child is removed they bound the gap it left.
	recoveryNeighbors []recoveryNeighbors
	// gapAnchor is set when the saved object was removed and the place was
	// recovered in the gap between its last verified neighbors. The place
	// sits just before gapAnchor (the later neighbor, or the first object
	// after the earlier one), so a backward move reads what preceded the
	// removed object. gapAfter is the earlier neighbor when verified: a
	// forward move starts after its subtree, so it reads what followed.
	// At the start of a container gapAfter is the container itself; at the
	// end of the document both references identify the final surviving branch.
	// Both apply only while the place has not moved from gapAnchor.
	gapAfter, gapAnchor atspi.ObjectReference
}

// DocumentCursor remembers at most 16 document positions in least-recently-
// used order. Leaving a document suspends navigation without losing its place;
// invalidated/reused identities cannot inherit it. The caller owns the tree's
// capture/recapture lifecycle. Methods serialize cursor state and can use
// bounded provider reads, but do no native placement, key handling or speech.
type DocumentCursor struct {
	mu       sync.Mutex
	tree     *atspi.AccessibleTree
	places   []documentPlace
	bookmark documentBookmark
	// awaitText asks for a recapture when text is only partly captured. The
	// caller clears it once no recapture can follow.
	awaitText     bool
	active        atspi.ObjectReference
	caretDocument atspi.DocumentSnapshot
	caretRanges   []caretRange
	caretLookup   *caretRangeLookup
	lineOwners    map[int]atspi.ObjectID
}

// rebindPlace keeps the selected target after a semantic refresh retires its
// old tree references between a move and native caret placement.
func (cursor *DocumentCursor) rebindPlace(tree *atspi.AccessibleTree, oldPosition, newPosition DocumentPosition) {
	cursor.mu.Lock()
	defer cursor.mu.Unlock()
	if cursor.tree != tree || len(cursor.places) == 0 {
		return
	}
	place := &cursor.places[len(cursor.places)-1]
	if place.document != oldPosition.Document || place.object != oldPosition.Object {
		return
	}
	place.document = newPosition.Document
	place.object = newPosition.Object
	if focus, err := tree.Reference(place.focus.ID()); err == nil {
		place.focus = focus
	}
	cursor.active = newPosition.Document
}

// captureAnchor returns the saved document identity for a recapture when
// the page destroyed the focused anchor itself. The anchor only locates the
// document to capture; position recovery still runs against the fresh tree.
func (cursor *DocumentCursor) captureAnchor(focus atspi.ObjectID) (atspi.ObjectID, bool) {
	if cursor == nil {
		return atspi.ObjectID{}, false
	}
	cursor.mu.Lock()
	defer cursor.mu.Unlock()
	if len(cursor.places) == 0 {
		return atspi.ObjectID{}, false
	}
	place := cursor.places[len(cursor.places)-1]
	document := place.document.ID()
	// Only the saved place's own focus or object being reported dead means
	// the page destroyed the anchor. Any other same-bus focus (for example
	// focus that legitimately left the document) must not pull a recapture
	// back into the saved document.
	if focus != place.focus.ID() && focus != place.object.ID() {
		return atspi.ObjectID{}, false
	}
	if !document.Valid() || document.BusName != focus.BusName || document == focus {
		return atspi.ObjectID{}, false
	}
	return document, true
}

// savedDocument reports the document of the most recent saved place.
func (cursor *DocumentCursor) savedDocument() (atspi.ObjectID, bool) {
	if cursor == nil {
		return atspi.ObjectID{}, false
	}
	cursor.mu.Lock()
	defer cursor.mu.Unlock()
	if len(cursor.places) == 0 {
		return atspi.ObjectID{}, false
	}
	document := cursor.places[len(cursor.places)-1].document.ID()
	return document, document.Valid()
}

func NewDocumentCursor(tree *atspi.AccessibleTree) (*DocumentCursor, error) {
	if tree == nil {
		return nil, errors.New("create document cursor: nil accessible tree")
	}
	return &DocumentCursor{tree: tree}, nil
}

// ActivationTarget resolves the current browse position, including text
// children inside a link, without consulting the browser's retained focus.
func (cursor *DocumentCursor) ActivationTarget() (atspi.ObjectReference, error) {
	cursor.mu.Lock()
	defer cursor.mu.Unlock()
	if !cursor.active.Valid() || len(cursor.places) == 0 {
		return atspi.ObjectReference{}, ErrNoCurrent
	}
	place := cursor.places[len(cursor.places)-1]
	if place.readingOnly {
		return atspi.ObjectReference{}, ErrNoDocumentAction
	}
	if place.document != cursor.active {
		return atspi.ObjectReference{}, ErrNoCurrent
	}
	current := place.object
	var clickable atspi.ObjectReference
	selectedHeading := false
	for depth := 0; depth < 128; depth++ {
		snapshot, err := cursor.tree.Resolve(current)
		if err != nil {
			return atspi.ObjectReference{}, err
		}
		if depth == 0 {
			selectedHeading = snapshot.Role == "heading"
		}
		if snapshot.Role == "link" {
			return current, nil
		}
		if !clickable.Valid() && snapshot.SupportsClick &&
			snapshot.Role != "document web" && snapshot.Role != "document frame" {
			clickable = current
		}
		if current == place.document {
			break
		}
		parent, ok, err := cursor.tree.Parent(current)
		if err != nil {
			return atspi.ObjectReference{}, err
		}
		if !ok {
			break
		}
		current = parent
	}
	if place.origin == StructuralNavigation && selectedHeading {
		doc, err := cursor.tree.DocumentView(context.Background(), place.object)
		if err != nil {
			return atspi.ObjectReference{}, err
		}
		link, ok, ambiguous := linkedHeadingNode(doc, place.object)
		if ok {
			return link.Reference, nil
		}
		if ambiguous {
			return atspi.ObjectReference{}, ErrNoDocumentAction
		}
	}
	if clickable.Valid() {
		return clickable, nil
	}
	return atspi.ObjectReference{}, ErrNoDocumentAction
}

func (cursor *DocumentCursor) SyncFocus(ctx context.Context, focus atspi.ObjectID) (DocumentPosition, error) {
	position, _, err := cursor.syncFocus(ctx, focus)
	return position, err
}

// The outcome explains whether focus synchronization retained the reading
// position, recovered a replacement text child, or fell back to native focus.
func (cursor *DocumentCursor) syncFocus(ctx context.Context, focus atspi.ObjectID) (DocumentPosition, string, error) {
	return cursor.syncDocumentFocus(ctx, focus, false)
}

func (cursor *DocumentCursor) syncDocumentFocus(ctx context.Context, focus atspi.ObjectID, resume bool) (DocumentPosition, string, error) {
	cursor.mu.Lock()
	defer cursor.mu.Unlock()
	// Failed ownership resolution must never leave web navigation active for
	// the previous focus (e.g. address bar, another application, stale object).
	cursor.active = atspi.ObjectReference{}
	ref, err := cursor.tree.Reference(focus)
	if err != nil {
		return DocumentPosition{}, "focus-unresolved", err
	}
	doc, err := cursor.tree.NavigationDocument(ctx, ref)
	if err != nil {
		return DocumentPosition{}, "document-unresolved", err
	}
	// A focusable child can be an explicit Tab destination. Preserve its
	// navigation behavior even when browse mode just returned from chrome.
	if resume && ref != doc.Context.TopLevel {
		node, ok := doc.Node(ref.ID())
		resume = ok && !node.Snapshot.Focusable && !node.Snapshot.Editable
	}
	place := documentPlace{document: doc.Context.TopLevel, object: ref, focus: ref}
	recovery := "new-document"
	removeIndex := -1
	for index, saved := range cursor.places {
		if saved.document != place.document {
			if saved.document.ID() == place.document.ID() {
				recovery = "document-replaced"
			}
			continue
		}
		recovery = "focus-changed"
		// On returning to a tab or window, the provider may focus the
		// document root even when it previously reported a text caret.
		if saved.focus == ref || saved.object == ref || (ref == place.document || resume) && saved.origin != NativeNavigation {
			recovery = "saved-object-missing"
			place.readingOnly = true
			if _, ok := documentObject(doc, saved.object); ok && !saved.gapAnchor.Valid() {
				recovery = "preserved"
				place = saved
				place.focus = ref
			} else if replacement, kind, ok := replacementTextNode(doc, saved); ok {
				recovery = kind
				place = saved
				place.focus, place.object = ref, replacement.Reference
				place.gapAfter, place.gapAnchor = atspi.ObjectReference{}, atspi.ObjectReference{}
				place.offset = min(saved.offset, max(0, replacement.Snapshot.CharacterCount-1))
			} else if replacement, kind, ok := replacementChildNode(doc, saved); ok {
				recovery = kind
				place = saved
				place.focus, place.object = ref, replacement.Reference
				place.readingOnly = true
				place.gapAfter, place.gapAnchor = atspi.ObjectReference{}, atspi.ObjectReference{}
				place.offset = min(saved.offset, max(0, replacement.Snapshot.CharacterCount-1))
			} else if parent, ok := nearestSurvivingParent(doc, saved); ok && !cursor.tree.ChildrenSettled(parent) {
				// The page removed this branch and the tree has not seen what
				// replaced it. Choosing a fallback now would restart reading at
				// the survivor; recapture first so a rebuilt copy can be found.
				return DocumentPosition{}, "awaiting-capture", atspi.ErrIncompleteTree
			} else if cursor.awaitText && partialTextParent(doc, saved) {
				// Captured halfway through the page replacing this text.
				cursor.tree.MarkChildrenChanged(saved.textParent.ID())
				return DocumentPosition{}, "awaiting-capture", atspi.ErrIncompleteTree
			} else if saved.textParent.Valid() && saved.textParent == saved.document && !cursor.tree.ChildrenSettled(saved.textParent) {
				// Text directly in the page has the root as its only surviving
				// parent. Recapture before giving up on its sibling boundaries,
				// or reading would restart at the top of the page.
				return DocumentPosition{}, "awaiting-capture", atspi.ErrIncompleteTree
			} else if replica, ok := replicatedDocumentNode(doc, saved); ok {
				recovery = "replicated-subtree"
				place = saved
				place.focus, place.object = ref, replica.Reference
				place.readingOnly = true
				place.gapAfter, place.gapAnchor = atspi.ObjectReference{}, atspi.ObjectReference{}
				place.offset = min(saved.offset, max(0, replica.Snapshot.CharacterCount-1))
			} else if after, anchor, ok := removedObjectGap(doc, saved); ok {
				// The saved object is gone without a replacement. Restarting
				// at its surviving parent would read the whole branch again;
				// continue from the gap it left instead.
				recovery = "removed-gap"
				place = saved
				place.focus, place.object, place.offset, place.origin = ref, anchor.Reference, 0, CaretNavigation
				place.tableCell = atspi.ObjectID{}
				place.gapAfter, place.gapAnchor = after, anchor.Reference
				place.readingOnly = true
			} else if parent, ok := survivingDocumentParent(doc, saved); ok {
				recovery = "surviving-parent"
				place.object = parent.Reference
				place.readingOnly = true
				if saved.textParent == parent.Reference && plainTextContainer(parent) {
					place.readText = parent.Reference
				}
			}
		}
		removeIndex = index
		break
	}
	// A page reached through history can still be filling in when it first
	// takes focus. Keep its bookmark until it fits or the user has moved.
	unread := place.object == place.document && place.origin == NativeNavigation
	if (recovery == "new-document" || recovery == "preserved" && unread) && (resume || ref == place.document) &&
		cursor.bookmark.page == cursor.tree.DocumentPage() && cursor.bookmark.restore(doc, &place) {
		recovery, unread = "page-bookmark", false
	}
	placeIndex, ok := doc.Index(place.object.ID())
	if !ok {
		return DocumentPosition{}, "saved-object-missing", atspi.ErrStaleObject
	}
	validatePlace := cursor.tree.ValidateDocumentRange
	if place.origin != StructuralNavigation {
		// Caret and focus-derived places are read live on the next move;
		// ticking text on the anchored object must not discard the place.
		validatePlace = cursor.tree.ValidateDocumentCaretRange
	}
	if err := validatePlace(ctx, doc, placeIndex, placeIndex); err != nil {
		return DocumentPosition{}, "document-unresolved", err
	}
	if removeIndex >= 0 {
		cursor.places = append(cursor.places[:removeIndex], cursor.places[removeIndex+1:]...)
	}
	if !place.gapAnchor.Valid() {
		rememberTextParent(doc, &place)
	}
	if len(cursor.places) == 16 {
		cursor.places = cursor.places[1:]
	}
	cursor.places = append(cursor.places, place)
	if !unread {
		cursor.bookmark = documentBookmark{}
	}
	cursor.active = place.document
	return documentPosition(doc, place), recovery, nil
}

// JumpToFragment follows a browser document load whose URI names an element.
// The browser has already scrolled to that element; keep the independent
// browse cursor with the first named link in its subtree when available.
func (cursor *DocumentCursor) JumpToFragment(ctx context.Context, fragment string) (DocumentPosition, bool, error) {
	cursor.mu.Lock()
	defer cursor.mu.Unlock()
	if !cursor.active.Valid() || len(cursor.places) == 0 || fragment == "" {
		return DocumentPosition{}, false, ErrNoCurrent
	}
	place := &cursor.places[len(cursor.places)-1]
	doc, err := cursor.tree.DocumentView(ctx, place.object)
	if err != nil {
		return DocumentPosition{}, false, err
	}
	indexByID := make(map[atspi.ObjectID]int, len(doc.Nodes))
	for index, node := range doc.Nodes {
		indexByID[node.Reference.ID()] = index
	}
	var target *atspi.DocumentNode
	for index := range doc.Nodes {
		if doc.Nodes[index].Snapshot.ElementID != fragment || doc.Nodes[index].Hidden {
			continue
		}
		root := &doc.Nodes[index]
		target = root
		var namedDescendant *atspi.DocumentNode
		pending := append([]atspi.ObjectID(nil), root.Children...)
		for len(pending) > 0 {
			id := pending[0]
			pending = pending[1:]
			childIndex, ok := indexByID[id]
			if !ok {
				continue
			}
			child := &doc.Nodes[childIndex]
			if child.Hidden {
				continue
			}
			if namedDescendant == nil && child.Snapshot.Name != "" {
				namedDescendant = child
			}
			if child.Snapshot.Role == "link" && child.Snapshot.Name != "" {
				target = child
				break
			}
			pending = append(append([]atspi.ObjectID(nil), child.Children...), pending...)
		}
		if target == root && namedDescendant != nil {
			target = namedDescendant
		}
		break
	}
	if target == nil {
		return DocumentPosition{}, false, nil
	}
	place.object, place.offset, place.origin = target.Reference, 0, CaretNavigation
	place.confirmPosition(doc)
	return documentPosition(doc, *place), true, nil
}

type DocumentTarget uint8

const (
	DocumentHeading DocumentTarget = iota + 1
	DocumentLink
	DocumentButton
	DocumentCheckBox
	DocumentList
	DocumentSeparator
	DocumentBlockQuote
	DocumentComboBox
	DocumentEntry
	DocumentFormField
	DocumentImage
	DocumentLandmark
	DocumentListItem
	DocumentLiveRegion
	DocumentParagraph
	DocumentRadioButton
	DocumentTable
	DocumentUnvisitedLink
	DocumentVisitedLink
	DocumentClickable
	DocumentChunk
	DocumentAnnotation
	DocumentInternalFrame
	DocumentMath
)

// Move searches in accessible tree order, wrapping once to the opposite end.
// Heading level zero means any level. This is a semantic traversal primitive,
// not yet the full Python structural-navigation policy or a native caret/focus
// operation.
func (cursor *DocumentCursor) Move(ctx context.Context, target DocumentTarget, level int, backwards bool) (DocumentMoveResult, error) {
	return cursor.move(ctx, target, level, backwards, nil)
}

func (cursor *DocumentCursor) move(ctx context.Context, target DocumentTarget, level int, backwards bool, validator documentBranchOrderValidator) (DocumentMoveResult, error) {
	cursor.mu.Lock()
	defer cursor.mu.Unlock()
	if !validDocumentTarget(target) || level < 0 || level > 6 || target != DocumentHeading && level != 0 {
		return DocumentMoveResult{}, errors.New("invalid document navigation target")
	}
	if !cursor.active.Valid() || len(cursor.places) == 0 {
		return DocumentMoveResult{}, ErrNoCurrent
	}
	place := &cursor.places[len(cursor.places)-1]
	doc, err := cursor.tree.NavigationDocument(ctx, place.object)
	if err != nil {
		return DocumentMoveResult{}, err
	}
	// Reparenting a live object into a different document must not transfer
	// the old document's cursor, even when the object's ID remains live.
	if doc.Context.TopLevel != place.document {
		return DocumentMoveResult{}, atspi.ErrStaleObject
	}
	index, found := doc.Index(place.object.ID())
	if !found || doc.Nodes[index].Reference != place.object {
		return DocumentMoveResult{}, atspi.ErrStaleObject
	}
	if err := cursor.tree.ValidateDocumentOrder(ctx, doc, index); err != nil {
		return DocumentMoveResult{}, err
	}
	order := newDocumentBranchOrderCheck(validator)
	if err := order.validate(ctx, doc, index); err != nil {
		return DocumentMoveResult{}, err
	}
	// Anchor at the nearest matching ancestor without rebuilding parent maps.
	for parent := place.object.ID(); parent.Valid(); {
		candidate, ok := doc.Node(parent)
		if !ok {
			break
		}
		if documentTargetMatches(target, candidate, level) {
			index, _ = doc.Index(parent)
			break
		}
		parent = candidate.Parent
	}
	commit := func(targetIndex int, wrapped bool) (DocumentMoveResult, error) {
		if err := order.validate(ctx, doc, targetIndex); err != nil {
			return DocumentMoveResult{}, err
		}
		if err := cursor.tree.ValidateDocumentRange(ctx, doc, targetIndex, doc.SubtreeEnd(targetIndex)); err != nil {
			return DocumentMoveResult{}, err
		}
		place.tableCell = atspi.ObjectID{}
		place.object, place.origin, place.offset = doc.Nodes[targetIndex].Reference, StructuralNavigation, 0
		place.confirmPosition(doc)
		return DocumentMoveResult{Position: documentPosition(doc, *place), Moved: true, Wrapped: wrapped}, nil
	}
	if backwards && place.atEndGap() {
		index = len(doc.Nodes)
	} else if !backwards {
		// From the gap a removed object left, the next match may be the
		// object right after the gap.
		if start, ok := gapForwardBoundary(doc, *place); ok {
			index = start
		}
	}
	step := 1
	if backwards {
		step = -1
	}
	// Validate every traversed node, including nonmatches and hidden nodes: a
	// dirty candidate must be refreshed before it can be skipped safely.
	for i := index + step; i >= 0 && i < len(doc.Nodes); i += step {
		if err := cursor.tree.ValidateDocumentRange(ctx, doc, min(i-step, len(doc.Nodes)-1), i); err != nil {
			return DocumentMoveResult{}, err
		}
		node := doc.Nodes[i]
		if !node.Hidden && documentTargetMatches(target, node, level) {
			return commit(i, false)
		}
	}
	if backwards && place.atEndGap() {
		return DocumentMoveResult{Position: documentPosition(doc, *place)}, nil
	}
	start, end := 0, index
	if backwards {
		start, end = len(doc.Nodes)-1, index
	}
	for i := start; ; i += step {
		if err := cursor.tree.ValidateDocumentRange(ctx, doc, i, i); err != nil {
			return DocumentMoveResult{}, err
		}
		node := doc.Nodes[i]
		if !node.Hidden && documentTargetMatches(target, node, level) {
			return commit(i, true)
		}
		if i == end {
			break
		}
	}
	return DocumentMoveResult{Position: documentPosition(doc, *place)}, nil
}

func validDocumentTarget(target DocumentTarget) bool {
	return target >= DocumentHeading && target <= DocumentMath
}

func documentTargetMatches(target DocumentTarget, node atspi.DocumentNode, level int) bool {
	snapshot := node.Snapshot
	switch target {
	case DocumentHeading:
		return snapshot.Role == "heading" && (level == 0 || snapshot.HeadingLevel == level)
	case DocumentLink:
		return snapshot.Role == "link" && snapshot.Focusable
	case DocumentButton:
		return snapshot.Role == "button" || snapshot.Role == "push button" || snapshot.Role == "toggle button"
	case DocumentCheckBox:
		return snapshot.Role == "check box"
	case DocumentList:
		return snapshot.Role == "list"
	case DocumentSeparator:
		return snapshot.Role == "separator"
	case DocumentBlockQuote:
		return snapshot.Role == "block quote"
	case DocumentComboBox:
		return snapshot.Role == "combo box"
	case DocumentEntry:
		return snapshot.Editable && snapshot.Focusable && !node.ParentEditable
	case DocumentFormField:
		return snapshot.Focusable && documentFormFieldRole(snapshot)
	case DocumentImage:
		return snapshot.Role == "image" || snapshot.Role == "image map"
	case DocumentLandmark:
		return snapshot.Role == "landmark"
	case DocumentListItem:
		return snapshot.Role == "list item"
	case DocumentLiveRegion:
		return snapshot.LiveRegion
	case DocumentParagraph:
		if snapshot.Role == "heading" {
			return true
		}
		return snapshot.Role == "paragraph" && snapshot.CharacterCount > 2
	case DocumentRadioButton:
		return snapshot.Role == "radio button"
	case DocumentTable:
		return snapshot.Role == "table" && len(node.Children) != 0 && snapshot.TableRowCount > 0 && !snapshot.LayoutTable
	case DocumentUnvisitedLink:
		return snapshot.Role == "link" && snapshot.Focusable && !snapshot.Visited
	case DocumentVisitedLink:
		return snapshot.Role == "link" && snapshot.Focusable && snapshot.Visited
	case DocumentClickable:
		return snapshot.SupportsClick && !snapshot.Focusable && !documentClickExcludedRole(snapshot) && !documentHasXMLRole(snapshot, "gridcell")
	case DocumentAnnotation:
		return snapshot.Role == "content deletion" || snapshot.Role == "content insertion" || snapshot.Role == "mark"
	case DocumentInternalFrame:
		return snapshot.Role == "internal frame"
	case DocumentMath:
		return snapshot.Role == "math"
	case DocumentChunk:
		if documentChunkRole(snapshot) {
			return snapshot.Role == "heading" || snapshot.Role == "list" || snapshot.Role == "table" ||
				(snapshot.CharacterCount > 75 && snapshot.EmbeddedObjectCount*20 < snapshot.CharacterCount)
		}
		return false
	default:
		return false
	}
}

func documentHasXMLRole(snapshot atspi.Snapshot, role string) bool {
	for _, candidate := range strings.Fields(snapshot.XMLRoles) {
		if candidate == role {
			return true
		}
	}
	return false
}

func documentFormFieldRole(snapshot atspi.Snapshot) bool {
	switch snapshot.Role {
	case "button", "push button", "check box", "radio button", "combo box", "list box", "entry", "password text", "spin button", "toggle button":
		return true
	case "document frame", "text":
		if snapshot.Role == "document frame" {
			return snapshot.Editable
		}
		return true
	default:
		return false
	}
}

func documentClickExcludedRole(snapshot atspi.Snapshot) bool {
	switch snapshot.Role {
	case "combo box", "entry", "list box", "menu", "menu item", "check menu item", "radio menu item", "page tab", "page tab list", "password text", "progress bar", "slider", "spin button", "tool bar", "tree item", "tree table", "tree":
		return true
	default:
		return false
	}
}

func documentChunkRole(snapshot atspi.Snapshot) bool {
	switch snapshot.Role {
	case "heading", "list item", "math", "paragraph", "static", "column header", "row header", "table cell", "table row", "text", "section", "article", "description term", "description value", "document email", "document frame", "document presentation", "document spreadsheet", "document text", "document web", "block quote", "description list", "form", "footer", "header", "landmark", "log", "list", "marquee", "panel", "table", "tree", "tree table":
		return true
	default:
		return false
	}
}

func documentObject(doc atspi.DocumentSnapshot, ref atspi.ObjectReference) (atspi.Snapshot, bool) {
	node, ok := doc.Node(ref.ID())
	if !ok || node.Reference != ref {
		return atspi.Snapshot{}, false
	}
	return node.Snapshot, true
}

func documentPosition(doc atspi.DocumentSnapshot, place documentPlace) DocumentPosition {
	snapshot, _ := documentObject(doc, place.object)
	position := DocumentPosition{Document: place.document, Object: place.object, Snapshot: snapshot, Origin: place.origin, Offset: place.offset}
	if place.origin == StructuralNavigation && snapshot.Role == "heading" {
		if link, ok, _ := linkedHeadingNode(doc, place.object); ok {
			position.LinkedHeading = &link.Snapshot
		}
	}
	// Unnamed clickables and headings can expose their readable label only
	// in descendants. Name the returned snapshot copy from those descendants
	// so a structural landing speaks more than the bare role; the captured
	// tree and caret navigation into the descendants are unchanged.
	if place.origin == StructuralNavigation && (snapshot.SupportsClick || snapshot.Role == "heading") && !snapshot.Editable &&
		snapshot.Role != "password text" && !atspi.IsWebDocumentRole(snapshot.Role) &&
		strings.TrimSpace(snapshot.Name) == "" && strings.TrimSpace(snapshot.Text) == "" {
		if index, ok := doc.Index(place.object.ID()); ok {
			if label := documentDescendantLabel(doc, index); label != "" {
				position.Snapshot.Name = label
			}
		}
	}
	return position
}

// A heading inside a link and a heading containing exactly one link have the
// same activation target. With multiple links, use the link at the first
// readable caret position, matching Python's heading navigation. A heading
// starting with plain text has no unambiguous link target.
func linkedHeadingNode(doc atspi.DocumentSnapshot, heading atspi.ObjectReference) (atspi.DocumentNode, bool, bool) {
	root, ok := doc.Node(heading.ID())
	if !ok || root.Reference != heading || root.Snapshot.Role != "heading" {
		return atspi.DocumentNode{}, false, false
	}
	for parent := root.Parent; parent.Valid(); {
		node, found := doc.Node(parent)
		if !found || atspi.IsWebDocumentRole(node.Snapshot.Role) {
			break
		}
		if node.Snapshot.Role == "link" {
			return node, true, false
		}
		parent = node.Parent
	}
	var match atspi.DocumentNode
	count := 0
	pending := append([]atspi.ObjectID(nil), root.Children...)
	for len(pending) != 0 && count < 2 {
		id := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		node, found := doc.Node(id)
		if !found || node.Hidden || node.Snapshot.Role == "heading" {
			continue
		}
		if node.Snapshot.Role == "link" {
			match, count = node, count+1
			continue
		}
		pending = append(pending, node.Children...)
	}
	if count > 1 {
		// Semantic captures need not include text offsets (notably Gecko's
		// link leaves). Use readable content and provider child order here.
		pending = append([]atspi.ObjectID(nil), root.Children...)
		for left, right := 0, len(pending)-1; left < right; left, right = left+1, right-1 {
			pending[left], pending[right] = pending[right], pending[left]
		}
		for len(pending) != 0 {
			id := pending[len(pending)-1]
			pending = pending[:len(pending)-1]
			node, found := doc.Node(id)
			if !found || node.Hidden {
				continue
			}
			if node.Snapshot.Role == "heading" || atspi.IsWebDocumentRole(node.Snapshot.Role) {
				break
			}
			readable := strings.TrimSpace(node.Snapshot.Name+node.Snapshot.Text) != "" || node.Snapshot.CharacterCount > 0
			if !wholeCaretNode(node.Snapshot) && !(readable && (len(node.Children) == 0 || node.Snapshot.Role == "link")) {
				for child := len(node.Children) - 1; child >= 0; child-- {
					pending = append(pending, node.Children[child])
				}
				continue
			}
			var firstLink atspi.DocumentNode
			for id.Valid() {
				if id == heading.ID() {
					if firstLink.Reference.Valid() {
						// Gecko may omit plain text between child accessibles.
						// A named first link must also start the heading label.
						headingName := strings.TrimSpace(root.Snapshot.Name)
						linkName := strings.TrimSpace(firstLink.Snapshot.Name)
						if headingName != "" && linkName != "" && !strings.HasPrefix(headingName, linkName) {
							break
						}
						return firstLink, true, false
					}
					break
				}
				node, found := doc.Node(id)
				if !found {
					break
				}
				if node.Snapshot.Role == "heading" || atspi.IsWebDocumentRole(node.Snapshot.Role) {
					break
				}
				if node.Snapshot.Role == "link" && !firstLink.Reference.Valid() {
					firstLink = node
				}
				id = node.Parent
			}
			// Only the heading's starting caret position can select a link.
			break
		}
	}
	return match, count == 1, count > 1
}
