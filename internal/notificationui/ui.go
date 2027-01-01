// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package notificationui

/*
#cgo pkg-config: gtk+-3.0
#include <stdlib.h>
#include "native.h"
*/
import "C"

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"git.stormux.org/storm/cthulhu/internal/glibwake"
)

// Run owns all GTK calls on one OS thread. The parent supplies a private pipe;
// no widget invokes speech directly.
func Run(ctx context.Context, input io.Reader, output io.Writer) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	loop, err := glibwake.New(ctx)
	if err != nil {
		return err
	}
	defer loop.Close()
	updates := make(chan Response, 1)
	errorsIn := make(chan error, 1)
	go func() {
		defer loop.Wake()
		scanner := bufio.NewScanner(input)
		scanner.Buffer(make([]byte, 4096), 1024*1024)
		for scanner.Scan() {
			var response Response
			if err := json.Unmarshal(scanner.Bytes(), &response); err != nil {
				errorsIn <- err
				return
			}
			select {
			case updates <- response:
				loop.Wake()
			case <-ctx.Done():
				return
			}
		}
		errorsIn <- scanner.Err()
	}()

	var initial Response
	select {
	case initial = <-updates:
	case err := <-errorsIn:
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
	if err := initialize(initial); err != nil {
		return err
	}
	defer closeWindow()

	current := initial
	encoder := json.NewEncoder(output)
	// The screen reader's AT-SPI queries are served by GTK's main context.
	// Sleep in GLib's poll rather than on a ticker so each synchronous query
	// is answered when it arrives; a 10 ms ticker added a full tick to every
	// query the reader made while presenting a row.
	for {
		// After an update, run one non-blocking iteration so state it
		// changed is observed below even if it queued no GLib work.
		timeout := time.Duration(-1)
		for drained := false; !drained; {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case err := <-errorsIn:
				if errors.Is(err, io.EOF) {
					return nil
				}
				return err
			case response := <-updates:
				timeout = 0
				if response.Close {
					return nil
				}
				if response.Present {
					C.notification_list_present()
					continue
				}
				current = response
				apply(response)
			default:
				drained = true
			}
		}
		if err := loop.Wait(timeout); err != nil {
			return err
		}
		// Wait already dispatched the main context. Handle its action before
		// dispatching more input, so a selection change cannot mask a button
		// press or Escape in the same batch of pending GTK events.
		switch C.notification_list_action() {
		case 1:
			if C.notification_list_copy() != 0 {
				if err := encoder.Encode(Request{Copy: true, Selection: C.GoString(C.notification_list_selected_id())}); err != nil {
					return err
				}
			}
		case 2:
			selection := C.GoString(C.notification_list_selected_id())
			row := int(C.notification_list_selected_row())
			if err := encoder.Encode(Request{Dismiss: true, Selection: selection, Row: &row}); err != nil {
				return err
			}
		case 3:
			if err := encoder.Encode(Request{Clear: true}); err != nil {
				return err
			}
		case 4:
			return nil
		case 5:
			selection := C.GoString(C.notification_list_selected_id())
			// Navigation is local: keep the GTK rows and cursor intact and
			// avoid a daemon refresh and pipe round trip for every arrow.
			updateSelection(current, selection)
		case 6:
			action := C.GoString(C.notification_list_selected_action())
			selection := C.GoString(C.notification_list_selected_id())
			row := int(C.notification_list_selected_row())
			if err := encoder.Encode(Request{Action: action, Selection: selection, Row: &row}); err != nil {
				return err
			}
		}
	}
}

func initialize(initial Response) error {
	title := C.CString(initial.Title)
	defer C.free(unsafe.Pointer(title))
	messageHeader := C.CString("Notifications")
	defer C.free(unsafe.Pointer(messageHeader))
	if C.notification_list_init(title, messageHeader) == 0 {
		return errors.New("cannot open the notification list on this display")
	}
	apply(initial)
	C.notification_list_show()

	return nil
}

func closeWindow() { C.notification_list_close() }

func updateSelection(response Response, selected string) {
	var selectedEntry Entry
	for _, entry := range response.Entries {
		if entry.ID == selected {
			selectedEntry = entry
			break
		}
	}
	applyActions(selectedEntry)
}

func apply(response Response) {
	lines := make([]*C.char, len(response.Entries))
	messages := make([]*C.char, len(response.Entries))
	received := make([]*C.char, len(response.Entries))
	identifiers := make([]*C.char, len(response.Entries))
	for index, entry := range response.Entries {
		identifiers[index] = C.CString(entry.ID)
		lines[index] = C.CString(entryLine(entry))
		messages[index] = C.CString(entry.Message)
		received[index] = C.CString(entry.Received)
	}
	defer func() {
		for _, value := range lines {
			C.free(unsafe.Pointer(value))
		}
		for _, value := range messages {
			C.free(unsafe.Pointer(value))
		}
		for _, value := range received {
			C.free(unsafe.Pointer(value))
		}
		for _, value := range identifiers {
			C.free(unsafe.Pointer(value))
		}
	}()

	selectedID := C.CString(response.Selected)
	defer C.free(unsafe.Pointer(selectedID))
	C.notification_list_set_entries(
		cStringArray(lines), cStringArray(messages), cStringArray(received), C.int(len(response.Entries)),
		cStringArray(identifiers), selectedID,
	)
	updateSelection(response, response.Selected)
}

func entryLine(entry Entry) string {
	message := strings.Join(strings.Fields(entry.Message), " ")
	received := strings.Join(strings.Fields(entry.Received), " ")
	if message == "" {
		return received
	}
	if received == "" {
		return message
	}
	return message + ", " + received
}

func applyActions(selectedEntry Entry) {
	actionKeys := make([]*C.char, len(selectedEntry.Actions))
	actionLabels := make([]*C.char, len(selectedEntry.Actions))
	for index, action := range selectedEntry.Actions {
		actionKeys[index] = C.CString(action.Key)
		actionLabels[index] = C.CString(action.Label)
	}
	defer func() {
		for _, value := range actionKeys {
			C.free(unsafe.Pointer(value))
		}
		for _, value := range actionLabels {
			C.free(unsafe.Pointer(value))
		}
	}()

	C.notification_list_set_actions(cBoolean(selectedEntry.CanControl),
		cStringArray(actionKeys), cStringArray(actionLabels), C.int(len(selectedEntry.Actions)))
}

func cStringArray(values []*C.char) **C.char {
	if len(values) == 0 {
		return nil
	}
	return (**C.char)(unsafe.Pointer(&values[0]))
}

func cBoolean(value bool) C.int {
	if value {
		return 1
	}
	return 0
}
