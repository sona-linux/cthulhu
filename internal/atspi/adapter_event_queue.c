// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

#include "adapter_native.h"

extern void cthulhuAtspiEventCallback(AtspiEvent *event, void *userData);
extern void cthulhuAtspiSelectionCallback(AtspiEvent *event, void *userData, uint64_t epoch);

// This check uses only libatspi's cache. Unknown metadata retains the normal
// query path; a stale non-FOCUSED state alone never rejects an explicit claim.
gboolean cthulhu_accessible_known_dead(AtspiAccessible *source) {
    if (source == NULL) return TRUE;
    if (source->states != NULL && atspi_state_set_contains(source->states, ATSPI_STATE_DEFUNCT)) return TRUE;
    return (source->cached_properties & ATSPI_CACHE_ROLE) && source->role == ATSPI_ROLE_INVALID;
}

gboolean cthulhu_gtk_table(AtspiAccessible *source, gboolean queryToolkit) {
    if (source == NULL || !(source->cached_properties & ATSPI_CACHE_ROLE)) return FALSE;
    if (source->role != ATSPI_ROLE_TABLE && source->role != ATSPI_ROLE_TREE_TABLE &&
        source->role != ATSPI_ROLE_LIST && source->role != ATSPI_ROLE_TREE) return FALSE;
    AtspiApplication *application = ATSPI_OBJECT(source)->app;
    // libatspi caches toolkit identity per application. Seed that cache on
    // the first table selection if focus capture has not needed it yet.
    if (queryToolkit && application != NULL && application->toolkit_name == NULL) {
        gchar *toolkit = atspi_accessible_get_toolkit_name(source, NULL);
        g_free(toolkit);
    }
    if (application == NULL || g_ascii_strcasecmp(application->toolkit_name != NULL ? application->toolkit_name : "", "gtk") != 0) return FALSE;
    if (source->role == ATSPI_ROLE_TABLE || source->role == ATSPI_ROLE_TREE_TABLE) return TRUE;
    if ((source->role != ATSPI_ROLE_LIST && source->role != ATSPI_ROLE_TREE) ||
        !(source->cached_properties & ATSPI_CACHE_INTERFACES)) return FALSE;
    AtspiTable *table = atspi_accessible_get_table_iface(source);
    if (table == NULL) return FALSE;
    g_object_unref(table);
    return TRUE;
}

// All queue state and boxed events belong exclusively to the GLib owner.
// Only one table can be pending. A different table or another live event
// flushes it first, preserving ordering across focus/lifecycle boundaries.
void cthulhu_flush_selection(cthulhu_callback_data *data) {
    if (data->selectionIdle != 0) {
        g_source_remove(data->selectionIdle);
        data->selectionIdle = 0;
    }
    AtspiEvent *event = data->pendingSelection;
    AtspiEvent *claims[2] = {data->pendingClaims[0], data->pendingClaims[1]};
    uint64_t epoch = data->selectionEpoch;
    data->pendingSelection = NULL;
    data->pendingClaims[0] = data->pendingClaims[1] = NULL;
    if (event == NULL) return;
    data->replaying++;
    cthulhuAtspiSelectionCallback(event, data, epoch);
    g_boxed_free(ATSPI_TYPE_EVENT, event);
    for (int kind = 0; kind < 2; kind++) {
        if (claims[kind] == NULL) continue;
        cthulhuAtspiSelectionCallback(claims[kind], data, epoch);
        g_boxed_free(ATSPI_TYPE_EVENT, claims[kind]);
    }
    data->replaying--;
}

static void cthulhu_deliver_waiting(cthulhu_callback_data *data) {
    AtspiEvent *event;
    while (data->replaying == 0 && (event = g_queue_pop_head(&data->waiting)) != NULL) {
        cthulhuAtspiEventCallback(event, data);
        g_boxed_free(ATSPI_TYPE_EVENT, event);
    }
}

// Takes ownership of the event. libatspi can dispatch newer events while a
// call made by a capture waits for its answer. During a replay those would
// overtake the older selection, which then restored the table's row after
// focus had already left it. Keep them in order behind the replay and the
// event which caused it.
//
// Never keep a defunct event. libatspi also sends one when the last reference
// to an object is dropped. A kept copy holds a new reference, so freeing it
// would send the next defunct event, without end.
void cthulhu_deliver_event(cthulhu_callback_data *data, AtspiEvent *event) {
    gboolean waits = data->replaying > 0 || !g_queue_is_empty(&data->waiting);
    if (waits && g_strcmp0(event->type, "object:state-changed:defunct") != 0) {
        g_queue_push_tail(&data->waiting, event);
        return;
    }
    cthulhuAtspiEventCallback(event, data);
    g_boxed_free(ATSPI_TYPE_EVENT, event);
    if (!waits) cthulhu_deliver_waiting(data);
}

// A GTK list which clears itself while shown, as FastSMRW 0.6.0 does for each
// new post, selects every remaining row in turn. Each row is an object never
// seen before, and is gone by the time its event arrives: "selected" from the
// row itself, or the list naming it as the active descendant when the list has
// focus. Letting those through would query every dead row and also flush the
// pending selection, hundreds of captures for one refresh. An unseen row
// cannot be the focused object yet, so keep only the newest claim of each kind
// behind the selection.
gboolean cthulhu_hold_claim(cthulhu_callback_data *data, AtspiEvent *event, gboolean activeDescendant) {
    if (data->pendingSelection == NULL) return FALSE;
    AtspiAccessible *table = data->pendingSelection->source;
    AtspiAccessible *row = activeDescendant ? cthulhu_event_active_descendant(event) : event->source;
    // A state change clears the cached flag of a known row, but not its role.
    if (row == NULL || row->cached_properties & ATSPI_CACHE_ROLE || row->role != ATSPI_ROLE_INVALID ||
        (activeDescendant && event->source != table) ||
        ATSPI_OBJECT(row)->app != ATSPI_OBJECT(table)->app) return FALSE;
    AtspiEvent **claim = &data->pendingClaims[activeDescendant ? 1 : 0];
    if (*claim != NULL) g_boxed_free(ATSPI_TYPE_EVENT, *claim);
    *claim = g_boxed_copy(ATSPI_TYPE_EVENT, event);
    return TRUE;
}

void cthulhu_flush_other_selection(cthulhu_callback_data *data, AtspiAccessible *source) {
    if (data->pendingSelection != NULL && data->pendingSelection->source != source) {
        cthulhu_flush_selection(data);
    }
}

static gboolean cthulhu_selection_idle(gpointer userData) {
    cthulhu_callback_data *data = userData;
    data->selectionIdle = 0;
    cthulhu_flush_selection(data);
    cthulhu_deliver_waiting(data);
    return G_SOURCE_REMOVE;
}

void cthulhu_defer_selection(cthulhu_callback_data *data, AtspiEvent *event, uint64_t epoch) {
    cthulhu_flush_other_selection(data, event->source);
    if (data->pendingSelection != NULL) g_boxed_free(ATSPI_TYPE_EVENT, data->pendingSelection);
    data->pendingSelection = g_boxed_copy(ATSPI_TYPE_EVENT, event);
    data->selectionEpoch = epoch;
    if (data->selectionIdle == 0) {
        // No timer/debounce delay: read the latest selection when the ready
        // provider signals have drained. Ordinary arrows still flush on their
        // following live focus/descendant event, or at the next idle turn.
        data->selectionIdle = g_idle_add(cthulhu_selection_idle, data);
    }
}

// Replace the pending event with a repeat from the same table. The idle source
// is already queued.
gboolean cthulhu_merge_selection(cthulhu_callback_data *data, AtspiEvent *event, uint64_t epoch) {
    if (data->pendingSelection == NULL || data->pendingSelection->source != event->source) return FALSE;
    cthulhu_defer_selection(data, event, epoch);
    return TRUE;
}

void cthulhu_clear_selection(cthulhu_callback_data *data) {
    if (data == NULL) return;
    if (data->selectionIdle != 0) {
        g_source_remove(data->selectionIdle);
        data->selectionIdle = 0;
    }
    if (data->pendingSelection != NULL) {
        g_boxed_free(ATSPI_TYPE_EVENT, data->pendingSelection);
        data->pendingSelection = NULL;
    }
    for (int kind = 0; kind < 2; kind++) {
        if (data->pendingClaims[kind] == NULL) continue;
        g_boxed_free(ATSPI_TYPE_EVENT, data->pendingClaims[kind]);
        data->pendingClaims[kind] = NULL;
    }
    AtspiEvent *event;
    while ((event = g_queue_pop_head(&data->waiting)) != NULL) g_boxed_free(ATSPI_TYPE_EVENT, event);
}
