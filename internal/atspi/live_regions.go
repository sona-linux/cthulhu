// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import "errors"

type deferredLiveRegion struct{ object, document ObjectID }

// No text or native handles survive the event. Completion re-reads the owned
// active region. Secure input, shutdown and document replacement retire it.
type deferredLiveRegionStore []deferredLiveRegion

func (store *deferredLiveRegionStore) remember(object, document ObjectID) {
	if !object.Valid() || !document.Valid() {
		return
	}
	for _, entry := range *store {
		if entry.object == object {
			return
		}
	}
	if len(*store) == 32 {
		*store = (*store)[1:]
	}
	*store = append(*store, deferredLiveRegion{object, document})
}

func (store *deferredLiveRegionStore) take(object ObjectID) (ObjectID, bool) {
	for index, entry := range *store {
		if entry.object == object {
			*store = append((*store)[:index], (*store)[index+1:]...)
			return entry.document, true
		}
	}
	return ObjectID{}, false
}

func (store *deferredLiveRegionStore) forgetDocument(document ObjectID) {
	kept := (*store)[:0]
	for _, entry := range *store {
		if entry.document != document {
			kept = append(kept, entry)
		}
	}
	*store = kept
}

// ErrNotLiveRegion means the object is outside every live region.
var ErrNotLiveRegion = errors.New("object is not in a live region")

type liveOverride struct {
	region, document ObjectID
	politeness       string
}

// liveOverrideStore keeps the user's choices until the region or its page goes
// away. The oldest choice is dropped at the limit.
type liveOverrideStore []liveOverride

func (store liveOverrideStore) lookup(region ObjectID) (string, bool) {
	for _, entry := range store {
		if entry.region == region {
			return entry.politeness, true
		}
	}
	return "", false
}

func (store *liveOverrideStore) set(entry liveOverride) {
	for index := range *store {
		if (*store)[index].region == entry.region {
			(*store)[index] = entry
			return
		}
	}
	if len(*store) == 32 {
		*store = (*store)[1:]
	}
	*store = append(*store, entry)
}

func (store *liveOverrideStore) forget(object ObjectID) {
	kept := (*store)[:0]
	for _, entry := range *store {
		if entry.region != object && entry.document != object {
			kept = append(kept, entry)
		}
	}
	*store = kept
}

func nextLivePoliteness(politeness string) string {
	switch politeness {
	case "off":
		return "polite"
	case "polite":
		return "assertive"
	}
	return "off"
}
