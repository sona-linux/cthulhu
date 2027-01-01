// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

/*
#include "adapter_native.h"
*/
import "C"

import (
	"context"
	"errors"
)

// ErrNotLink means neither the object nor anything around it is a link.
var ErrNotLink = errors.New("object is not in a link")

// ReadLinkAddress returns where the link at an object leads. The address is
// empty when the application does not supply one. A negative offset uses the
// object's own caret.
func (adapter *Adapter) ReadLinkAddress(ctx context.Context, object ObjectID, offset int) (string, error) {
	result, err := adapter.documentOperation(ctx, treeCaptureRequest{readLink: true, reviewFocus: object, positionOffset: offset})
	return result.text, err
}

func (adapter *Adapter) readNativeLinkAddress(ctx context.Context, object ObjectID, offset int) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	source, _, err := adapter.nativeActionSource(object)
	if err != nil {
		return "", err
	}
	// The cursor usually rests on text inside the link.
	current := (*C.AtspiAccessible)(C.g_object_ref(C.gpointer(source)))
	for depth := 0; current != nil && depth < 32 && ctx.Err() == nil; depth++ {
		role := C.atspi_accessible_get_role(current, nil)
		if role == C.ATSPI_ROLE_LINK {
			link := C.atspi_accessible_get_hyperlink(current)
			C.g_object_unref(C.gpointer(current))
			return nativeHyperlinkAddress(link), nil
		}
		var parent *C.AtspiAccessible
		if role != C.ATSPI_ROLE_DOCUMENT_WEB && role != C.ATSPI_ROLE_DOCUMENT_FRAME {
			parent = C.atspi_accessible_get_parent(current, nil)
		}
		C.g_object_unref(C.gpointer(current))
		current = parent
	}
	if current != nil {
		C.g_object_unref(C.gpointer(current))
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// A heading or list item reached by its own key can hold the link instead.
	if offset < 0 {
		text := C.atspi_accessible_get_text_iface(source)
		if text == nil {
			return "", ErrNotLink
		}
		offset = int(C.atspi_text_get_caret_offset(text, nil))
		C.g_object_unref(C.gpointer(text))
	}
	link := nativeHyperlinkAt(source, max(offset, 0))
	if link == nil {
		return "", ErrNotLink
	}
	if child := C.atspi_hyperlink_get_object(link, 0, nil); child != nil {
		// Browsers place every embedded object, not only links, in hypertext.
		role := C.atspi_accessible_get_role(child, nil)
		C.g_object_unref(C.gpointer(child))
		if role != C.ATSPI_ROLE_LINK {
			C.g_object_unref(C.gpointer(link))
			return "", ErrNotLink
		}
	}
	return nativeHyperlinkAddress(link), nil
}

// nativeHyperlinkAddress takes ownership of link.
func nativeHyperlinkAddress(link *C.AtspiHyperlink) string {
	if link == nil {
		return ""
	}
	defer C.g_object_unref(C.gpointer(link))
	address := C.atspi_hyperlink_get_uri(link, 0, nil)
	defer C.g_free(C.gpointer(address))
	return sanitizeSnapshotField(C.GoString(address))
}
