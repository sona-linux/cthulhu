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
	"image"
	"time"
)

// PointerTarget is where a mouse click on an object should land, in physical
// X11 root pixels. Foreground must still match when the click is sent.
type PointerTarget struct {
	Name, Role   string
	ScreenBounds image.Rectangle
	Foreground   ForegroundState
	Window       uint64 // The actual input window, possibly within the foreground client.
}

// CapturePointerTarget resolves fresh bounds for a click. A character offset
// narrows them to that character, so a link inside a paragraph is hit rather
// than the paragraph's middle. A negative offset uses an editable object's own
// caret, so clicking does not move it. Bounds fall back to the zone or object.
func (adapter *Adapter) CapturePointerTarget(ctx context.Context, object ObjectID, zone *Rectangle, offset int) (PointerTarget, error) {
	if !object.Valid() {
		return PointerTarget{}, ErrObjectNotFound
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	request := treeCaptureRequest{pointerTarget: true, reviewFocus: object, positionOffset: offset}
	if zone != nil {
		owned := *zone
		request.ocrZone = &owned
	}
	result, err := adapter.documentOperation(ctx, request)
	return result.pointer, err
}

func (adapter *Adapter) nativePointerTarget(ctx context.Context, object ObjectID, zone *Rectangle, offset int) (PointerTarget, error) {
	geometry, err := adapter.nativeObjectScreenGeometry(ctx, object, zone, true)
	if err != nil {
		return PointerTarget{}, err
	}
	// The geometry query just validated this handle and its window, including
	// scaled providers whose window bounds differ from physical pixels.
	source := adapter.retainedSource(object)
	if source == nil {
		return PointerTarget{}, ErrObjectNotFound
	}
	name := C.atspi_accessible_get_name(source, nil)
	defer C.g_free(C.gpointer(name))
	role := C.atspi_accessible_get_role_name(source, nil)
	defer C.g_free(C.gpointer(role))
	result := PointerTarget{Name: sanitizeSnapshotField(C.GoString(name)), Role: C.GoString(role),
		ScreenBounds: geometry.ScreenBounds, Foreground: geometry.Foreground, Window: geometry.screenClient.Window}
	if character, ok := nativePointerCharacter(source, offset); ok {
		if clipped, ok := character.Intersection(geometry.ProviderBounds); ok {
			if screen, err := ocrScreenBounds(clipped, geometry.WindowBounds, geometry.screenClient); err == nil {
				result.ScreenBounds = screen
			}
		}
	}
	client := geometry.Foreground.Client
	result.ScreenBounds = result.ScreenBounds.Intersect(image.Rect(client.X, client.Y, client.X+client.Width, client.Y+client.Height))
	if result.ScreenBounds.Empty() {
		return PointerTarget{}, ErrOCRGeometry
	}
	return result, ctx.Err()
}

// retainedSource finds a live handle owned by focus, review or a document. The
// adapter keeps ownership of it.
func (adapter *Adapter) retainedSource(object ObjectID) *C.AtspiAccessible {
	for _, item := range adapter.nativeFocus {
		if item.id == object {
			return item.source
		}
	}
	if source := adapter.nativeReview[object]; source != nil {
		return source
	}
	if source := adapter.nativeDocument[object]; source != nil {
		return source
	}
	if adapter.nativeTable.cell == object {
		return adapter.nativeTable.source
	}
	return nil
}

// nativePointerCharacter reads only a rectangle, never text, so it is safe for
// protected entries.
func nativePointerCharacter(source *C.AtspiAccessible, offset int) (Rectangle, bool) {
	text := C.atspi_accessible_get_text_iface(source)
	if text == nil {
		return Rectangle{}, false
	}
	defer C.g_object_unref(C.gpointer(text))
	if offset < 0 {
		states := C.atspi_accessible_get_state_set(source)
		editable := states != nil && C.atspi_state_set_contains(states, C.ATSPI_STATE_EDITABLE) != 0
		if states != nil {
			C.g_object_unref(C.gpointer(states))
		}
		if !editable {
			return Rectangle{}, false
		}
		caret := int(C.atspi_text_get_caret_offset(text, nil))
		count := int(C.atspi_text_get_character_count(text, nil))
		return nativePointerCaret(text, caret, count)
	}
	return nativePointerCharacterBounds(text, offset)
}

func nativePointerCaret(text *C.AtspiText, caret, count int) (Rectangle, bool) {
	if caret < 0 || caret > count || count == 0 {
		return Rectangle{}, false
	}
	last := caret == count
	if last {
		// Some providers expose the insertion point itself, with zero width.
		if bounds, ok := nativePointerCharacterRect(text, caret); ok && bounds.Height > 0 && bounds.Width == 0 {
			bounds.Width = 1
			return bounds, true
		}
		caret--
	}
	bounds, ok := nativePointerCharacterBounds(text, caret)
	if !ok {
		return Rectangle{}, false
	}
	rtl := false
	for _, neighbor := range []int{caret + 1, caret - 1} {
		if neighbor < 0 || neighbor >= count {
			continue
		}
		adjacent, ok := nativePointerCharacterBounds(text, neighbor)
		if ok && adjacent.Y == bounds.Y && adjacent.X != bounds.X {
			rtl = (adjacent.X < bounds.X) == (neighbor > caret)
			break
		}
	}
	if last && !rtl {
		bounds.X += bounds.Width
	} else if rtl && !last {
		bounds.X += bounds.Width - 1
	}
	bounds.Width = 1
	return bounds, true
}

func nativePointerCharacterBounds(text *C.AtspiText, offset int) (Rectangle, bool) {
	bounds, ok := nativePointerCharacterRect(text, offset)
	return bounds, ok && bounds.Valid()
}

func nativePointerCharacterRect(text *C.AtspiText, offset int) (Rectangle, bool) {
	if offset < 0 {
		return Rectangle{}, false
	}
	var nativeErr *C.GError
	rect := C.atspi_text_get_character_extents(text, C.gint(offset), C.ATSPI_COORD_TYPE_SCREEN, &nativeErr)
	if nativeErr != nil {
		C.g_error_free(nativeErr)
	}
	if rect == nil {
		return Rectangle{}, false
	}
	defer C.g_free(C.gpointer(rect))
	bounds := Rectangle{int32(rect.x), int32(rect.y), int32(rect.width), int32(rect.height)}
	return bounds, nativeErr == nil
}
