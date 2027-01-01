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
	"time"
)

// Called on the GLib owner before copying any Go tree entries. Missing or slow
// cache support must retain the ordinary capture path, not become a dependency.
func prepareNativeDocumentCache(ctx context.Context, root *C.AtspiAccessible) error {
	deadline := time.Now().Add(100 * time.Millisecond)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if C.cthulhu_dispatch_document_cache(root, 5) != 0 {
			break
		}
		if !time.Now().Before(deadline) {
			// Do not charge every later capture for a cache that never arrives.
			C.cthulhu_document_cache_wait_expired(root)
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// libatspi defers event delivery while dispatching D-Bus messages. A
	// native query flushes that queue before nativeRefresh copies dirty bits.
	root.cached_properties &^= C.ATSPI_CACHE_ROLE
	var nativeErr *C.GError
	C.atspi_accessible_get_role(root, &nativeErr)
	if nativeErr != nil {
		defer C.g_error_free(nativeErr)
		return nativeError("prepare document cache", nativeErr)
	}
	return ctx.Err()
}
