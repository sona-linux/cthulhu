// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
package xorg

/*
#include "commands_native.h"
#include <stdlib.h>
*/
import "C"
import (
	"strconv"
	"strings"
	"time"
	"unsafe"

	"git.stormux.org/storm/cthulhu/internal/input"
)

// Cache the matching client for optional, application-scoped command bindings.
type applicationBindingContext struct {
	overrides []input.BindingOverride
	window    uint64
	signature string
}

func readApplicationBindingContext(device *C.CommandDevice, overrides []input.BindingOverride) applicationBindingContext {
	result := applicationBindingContext{}
	hasApplications := false
	for _, binding := range overrides {
		if binding.Application != "" {
			hasApplications = true
			break
		}
	}
	if !hasApplications {
		result.overrides = overrides
		return result
	}
	foreground := C.read_foreground(device.display)
	matched := map[string]bool{}
	var names []string
	for _, binding := range overrides {
		if binding.Application != "" {
			match, known := matched[binding.Application]
			if !known {
				name := C.CString(binding.Application)
				match = foreground.known != 0 && C.cthulhu_application_matches(device.display, foreground.window, name) != 0
				C.free(unsafe.Pointer(name))
				matched[binding.Application] = match
				if match {
					names = append(names, binding.Application)
				}
			}
			if !match {
				continue
			}
		}
		result.overrides = append(result.overrides, binding)
	}
	if len(names) > 0 {
		result.window = uint64(foreground.window)
		result.signature = strconv.FormatUint(result.window, 10) + "\x00" + strings.Join(names, "\x00")
	}
	return result
}

func (owner *commandOwner) applicationOverrides() []input.BindingOverride {
	if !owner.hasApplicationBindings() {
		return owner.overrides
	}
	if owner.applicationActive && owner.device.applicationBindingsBlocked == 0 {
		return readApplicationBindingContext(owner.device, owner.overrides).overrides
	}
	var result []input.BindingOverride
	for _, binding := range owner.overrides {
		if binding.Application == "" {
			result = append(result, binding)
		}
	}
	return result
}

// Focus-scoped grabs are refreshed on the existing bounded input-owner poll.
// Inactive applications incur no per-chord native queries or binding rebuilds.
func (owner *commandOwner) configureApplicationBindings() error {
	anchor := owner.device.browseWindow
	if owner.ocrReview {
		defer func() { owner.device.browseWindow = anchor }()
	}
	return configureContextBindings(owner.device, owner.layout, owner.modifiers, owner.overrides, owner.listener.browse.Load(), owner.ocrReview, owner.ocrPending)
}

// Repair optional native grab failures from every input-owner path, including
// command re-enable and browser/OCR changes. Core failures remain fatal.
func (owner *commandOwner) syncApplicationAvailability() bool {
	if owner.device.applicationBindingsBlocked == 0 {
		return true
	}
	owner.applicationActive = false
	if owner.listener.applicationUnavailable.Load() {
		return true
	}
	if err := owner.configureApplicationBindings(); err != nil {
		owner.listener.failures <- err
		return false
	}
	owner.listener.applicationUnavailable.Store(true)
	owner.router.ReplaceBindings(owner.contextBindings())
	return true
}

func (owner *commandOwner) syncApplicationBindings() bool {
	if !owner.syncApplicationAvailability() {
		return false
	}
	if !owner.hasApplicationBindings() {
		owner.applicationActive = false
		owner.applicationSignature = ""
		owner.listener.applicationUnavailable.Store(false)
		owner.device.applicationBindingsBlocked = 0
		return true
	}
	if len(owner.held) != 0 || time.Since(owner.applicationCheck) < xtermFocusCheckInterval {
		return true
	}
	owner.applicationCheck = time.Now()
	next := readApplicationBindingContext(owner.device, owner.overrides)
	if next.signature == owner.applicationSignature {
		return true
	}
	owner.device.applicationBindingsBlocked = 0
	owner.listener.applicationUnavailable.Store(false)
	if err := owner.configureApplicationBindings(); err != nil {
		owner.listener.failures <- err
		return false
	}
	owner.applicationActive = next.window != 0 && owner.device.applicationBindingsBlocked == 0
	owner.applicationSignature = next.signature
	if !owner.syncApplicationAvailability() {
		return false
	}
	owner.router.ReplaceBindings(owner.contextBindings())
	return true
}

func (owner *commandOwner) hasApplicationBindings() bool {
	for _, binding := range owner.overrides {
		if binding.Application != "" {
			return true
		}
	}
	return false
}
