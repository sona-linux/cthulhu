// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package xorg

/*
#include "commands_native.h"
*/
import "C"

import (
	"context"
	"errors"
	"image"
)

var (
	// ErrPointerUnavailable means nothing was pressed, so another way of
	// activating the item is still safe.
	ErrPointerUnavailable = errors.New("pointer target unavailable")
	// ErrPointerUncertain means a press was sent but its outcome is unknown.
	ErrPointerUncertain = errors.New("pointer click may not have finished")
)

// ClickItem moves the pointer to a point in the foreground client, then clicks
// button (1 left, 3 right) or only moves when button is 0. The pointer stays.
func (listener *CommandListener) ClickItem(ctx context.Context, foreground, target uint64, point image.Point, button int) error {
	if foreground == 0 || target == 0 || (button != 0 && button != 1 && button != 3) {
		return ErrPointerUnavailable
	}
	return listener.pointerClick(ctx, foreground, target, point, button)
}

// ClickPointer clicks where the pointer already rests. It refuses when the
// pointer has left the expected point.
func (listener *CommandListener) ClickPointer(ctx context.Context, point image.Point, button int) error {
	if button != 1 && button != 3 {
		return ErrPointerUnavailable
	}
	return listener.pointerClick(ctx, 0, 0, point, button)
}

func (listener *CommandListener) pointerClick(ctx context.Context, foreground, target uint64, point image.Point, button int) error {
	listener.secureMutex.Lock()
	defer listener.secureMutex.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if listener.secure.Load() || listener.ocrApplied.Load() {
		return ErrPointerUnavailable
	}
	switch C.cthulhu_pointer_click(C.ulong(foreground), C.ulong(target), C.int(point.X), C.int(point.Y), C.int(button)) {
	case 1:
		return nil
	case 0:
		return ErrPointerUnavailable
	}
	return ErrPointerUncertain
}
