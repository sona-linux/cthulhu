// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package xorg

/*
#cgo pkg-config: x11 xtst
#include "type_text.h"
*/
import "C"

import (
	"errors"
	"slices"
	"sync"
	"time"
)

// ErrTypingUnavailable means nothing was typed, so another method may try.
var ErrTypingUnavailable = errors.New("X11 typing unavailable")

// typingMapLife is how long typed characters keep their keycodes after the
// last use. An application looks the character up when it handles the key,
// which a busy one does late, so clearing early would change or lose it.
const typingMapLife = 3 * time.Second

// typing holds the keycodes given out and not yet cleared. Text typed again
// soon shares them, so repeated typing does not use up the unused keycodes.
var typing struct {
	sync.Mutex
	display *C.Display
	codes   map[C.uint]C.uchar
	clear   *time.Timer
}

// TypeText types characters into the focused window, whatever the keyboard
// layout. Every different character gets its own unused keycode before the
// first key is sent. Reusing one keycode, as the AT-SPI registry does, makes a
// slow application read a neighboring character instead.
func TypeText(text string) error {
	typing.Lock()
	defer typing.Unlock()
	if typing.display == nil {
		if typing.display = C.cthulhu_typing_open(); typing.display == nil {
			return ErrTypingUnavailable
		}
		typing.codes = make(map[C.uint]C.uchar)
	}
	if typing.clear != nil {
		typing.clear.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(typingMapLife, func() {
		typing.Lock()
		defer typing.Unlock()
		// A stopped timer may already have been waiting for the lock.
		if typing.clear == timer {
			clearTyping()
		}
	})
	typing.clear = timer

	var keys, codes []C.uchar
	var missing []C.uint
	for _, character := range text {
		symbol := typingSymbol(character)
		if _, held := typing.codes[symbol]; !held && !slices.Contains(missing, symbol) {
			missing = append(missing, symbol)
		}
	}
	if len(missing) != 0 {
		codes = make([]C.uchar, len(missing))
		if C.cthulhu_typing_map(typing.display, &missing[0], &codes[0], C.int(len(codes))) == 0 {
			return ErrTypingUnavailable
		}
		for i, symbol := range missing {
			typing.codes[symbol] = codes[i]
		}
	}
	for _, character := range text {
		keys = append(keys, typing.codes[typingSymbol(character)])
	}
	if len(keys) != 0 && C.cthulhu_typing_send(typing.display, &keys[0], C.int(len(keys))) == 0 {
		return errors.New("X11 typing failed")
	}
	return nil
}

// clearTyping gives the keycodes back. The caller holds the typing lock.
func clearTyping() {
	symbols := make([]C.uint, 0, len(typing.codes))
	codes := make([]C.uchar, 0, len(typing.codes))
	for symbol, code := range typing.codes {
		symbols, codes = append(symbols, symbol), append(codes, code)
	}
	if len(codes) != 0 {
		C.cthulhu_typing_unmap(typing.display, &symbols[0], &codes[0], C.int(len(codes)))
	}
	C.cthulhu_typing_close(typing.display)
	typing.display, typing.codes, typing.clear = nil, nil, nil
}

// typingSymbol is a character's X11 keysym.
func typingSymbol(character rune) C.uint {
	if character > 0xff {
		// X11's keysym range for Unicode characters.
		return C.uint(character) | 0x01000000
	}
	return C.uint(character)
}
