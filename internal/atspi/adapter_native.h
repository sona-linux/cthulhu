// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

#ifndef CTHULHU_ATSPI_NATIVE_H
#define CTHULHU_ATSPI_NATIVE_H

#include <atspi/atspi.h>
#include <stdint.h>

typedef struct {
    const gchar *busName;
    gchar *applicationName;
    gchar *name;
    gchar *role;
    gchar *description;
    const gchar *path;
    gchar *text;
    gint textStartOffset;
    gchar *textBeforeCaret;
    gchar *caretCharacter;
    gboolean autocomplete;
    gint headingLevel;
    gint positionInSet, setSize;
    gboolean visible;
    gboolean showing;
    gboolean statesKnown;
	gboolean active;
    gboolean focusable;
    gboolean focused;
    gboolean hasPopup;
    gboolean checkable;
    gboolean checked;
    gboolean defunct;
    gboolean editable;
    gboolean expandable;
    gboolean expanded;
    gboolean indeterminate;
    gboolean invalid;
    gboolean multiselectable;
    gboolean readOnly;
    gboolean required;
    gboolean selected;
    gboolean sensitive;
    gboolean sensitiveKnown;
    gboolean valueKnown;
    gboolean visited;
    gboolean explicitName;
    gdouble currentValue;
    gdouble maximumValue;
    gdouble minimumValue;
    gdouble minimumIncrement;
    gchar *valueText;
    gchar *xmlRoles;
    gchar *htmlTag;
    gchar *display;
    gchar *elementID;
    gboolean supportsClick;
    gboolean liveRegion;
    gboolean layoutTable;
    gint childCount;
    gboolean childCountKnown;
    gint tableRowCount;
    gint tableColumnCount, tableRowIndex, tableColumnIndex, tableRowSpan, tableColumnSpan;
    gboolean tablePositionKnown;
    gchar *tableRowHeaders, *tableColumnHeaders;
    gint characterCount;
    gint embeddedObjectCount;
	gint objectX;
	gint objectY;
	gint objectWidth;
	gint objectHeight;
	gint referenceX;
	gint referenceY;
	gint referenceWidth;
	gint referenceHeight;
	gboolean objectGeometryKnown;
	gboolean referenceGeometryKnown;
} cthulhu_snapshot;

void cthulhu_capture_menu_checkability(AtspiAccessible *source, cthulhu_snapshot *snapshot);
void cthulhu_note_menu_checkability(AtspiAccessible *source);
void cthulhu_forget_menu_checkability(AtspiAccessible *source);
gboolean cthulhu_dispatch_document_cache(AtspiAccessible *root, gint budgetMs);
void cthulhu_document_cache_wait_expired(AtspiAccessible *root);

// Longer texts are read completely to count their embedded objects.
enum { CTHULHU_EMBEDDED_COUNT_MINIMUM = 75 };
gboolean cthulhu_has_document_metrics(const gchar *role);
gboolean cthulhu_is_document_cell(const gchar *role);

// Answers read for many objects at once; see adapter_answers.c.
gboolean cthulhu_answers_begin(void);
void cthulhu_answers_end(void);
gboolean cthulhu_answered(AtspiAccessible *source);
gboolean cthulhu_answer_forget(AtspiAccessible *source);
// Children already in hand, without asking; the count is -1 when unknown.
gint cthulhu_known_child_count(AtspiAccessible *source);
AtspiAccessible *cthulhu_known_child(AtspiAccessible *source, gint index);
gboolean cthulhu_ask_objects(AtspiAccessible **sources, guint count, gint timeoutMs);
GHashTable *cthulhu_object_attributes(AtspiAccessible *source, GError **error);
gint cthulhu_object_child_count(AtspiAccessible *source, GError **error);
AtspiAccessible *cthulhu_object_child(AtspiAccessible *source, gint index, GError **error);
gint cthulhu_object_character_count(AtspiAccessible *source, AtspiText *text, GError **error);
gchar *cthulhu_object_contents(AtspiAccessible *source, AtspiText *text, gint count, GError **error);
const gchar *cthulhu_answer_contents(AtspiAccessible *source, gint count);
gint cthulhu_object_action_count(AtspiAccessible *source, AtspiAction *action, GError **error);
gchar *cthulhu_object_action_name(AtspiAccessible *source, AtspiAction *action, gint index, GError **error);
void cthulhu_object_cell_span(AtspiAccessible *source, AtspiTableCell *cell, gint *row, gint *column,
                              gint *rowSpan, gint *columnSpan, GError **error);
// The array releases its headers when freed.
GPtrArray *cthulhu_object_cell_headers(AtspiAccessible *source, AtspiTableCell *cell, gboolean rows);
gint cthulhu_answer_link_count(AtspiAccessible *source);
gboolean cthulhu_answer_link_at(AtspiAccessible *source, gint index, gint *start, gint *end,
                                const gchar **busName, const gchar **path);

typedef struct {
    uintptr_t callback;
    GMutex mutex;
    GList *captures;
    AtspiEvent *pendingSelection;
    AtspiEvent *pendingClaims[2]; // delivered after it, see cthulhu_hold_claim
    gint replaying;
    GQueue waiting; // events which arrived during a replay, oldest first
    guint selectionIdle;
    uint64_t selectionEpoch;
} cthulhu_callback_data;

gchar *cthulhu_table_context(AtspiAccessible *source, gint *rows, gint *columns,
                                    gchar **tableName, gchar **tablePath,
                                    gint *rowIndex, gint *columnIndex, gboolean *guiTable);
gint cthulhu_document_action_priority(AtspiAccessible *source, const gchar *name, gboolean anchor);
cthulhu_snapshot cthulhu_capture_snapshot(AtspiAccessible *source, gboolean captureText,
                                                  gboolean captureCaretCharacter,
                                                  gboolean captureDocumentMetadata,
                                                  gboolean captureSoundGeometry,
                                                  gboolean captureApplicationName);
void cthulhu_capture_sound_geometry(AtspiAccessible *source, cthulhu_snapshot *snapshot);
gchar *cthulhu_collect_notification_text(AtspiAccessible *source);
gchar *cthulhu_collect_simple_prompt_text(AtspiAccessible *source);
gchar *cthulhu_radio_group_name(AtspiAccessible *source);
void cthulhu_capture_set_position(AtspiAccessible *source, GHashTable *attributes, cthulhu_snapshot *snapshot);
gboolean cthulhu_has_set_position(const gchar *role);
gchar *cthulhu_live_content(AtspiAccessible *source);
gchar *cthulhu_atomic_live_content(AtspiAccessible *source);
AtspiAccessible *cthulhu_busy_live_container(AtspiAccessible *source);
AtspiAccessible *cthulhu_live_region_root(AtspiAccessible *source);
AtspiTextRange *cthulhu_capture_caret_range(AtspiAccessible *source, AtspiTextGranularity unit);
gchar *cthulhu_capture_caret_unit(AtspiAccessible *source, AtspiTextGranularity unit);
AtspiTextRange *cthulhu_text_get_string_at_offset(AtspiText *text, gint offset,
                                                AtspiTextGranularity unit, GError **error);
guint start_foreground_timer(gpointer data);
const gchar *cthulhu_event_type(AtspiEvent *event);
gint cthulhu_event_detail1(AtspiEvent *event);
gchar *cthulhu_document_uri(AtspiAccessible *source);
gchar *cthulhu_event_payload(AtspiEvent *event);
gchar *cthulhu_live_attribute(AtspiAccessible *source, const gchar *key);
typedef struct {
    gchar *politeness;
    gboolean atomic;
    gboolean busy;
} cthulhu_live_properties;
cthulhu_live_properties cthulhu_capture_live_properties(AtspiAccessible *source);
AtspiAccessible *cthulhu_event_active_descendant(AtspiEvent *event);
AtspiAccessible *cthulhu_selected_child(AtspiAccessible *source);
AtspiAccessible *cthulhu_table_selected_child(AtspiAccessible *source);
AtspiAccessible *cthulhu_table_focus_child(AtspiAccessible *source);
gboolean cthulhu_is_gtk_list_table(AtspiAccessible *source);
gboolean cthulhu_is_table_container(AtspiAccessible *source);
AtspiAccessible *cthulhu_returned_menu_item(AtspiAccessible *menu);
void cthulhu_refresh_frame_children(AtspiAccessible *window);
AtspiAccessible *cthulhu_focused_descendant(AtspiAccessible *window);
AtspiAccessible *cthulhu_showing_web_document(AtspiAccessible *window);
AtspiAccessible *cthulhu_autocomplete_popup_target(AtspiAccessible *source);
AtspiAccessible *cthulhu_combo_ancestor(AtspiAccessible *source);
gboolean cthulhu_active_document(AtspiAccessible *source);
gboolean cthulhu_in_active_document(AtspiAccessible *source);
gboolean cthulhu_in_inactive_window(AtspiAccessible *source);
gboolean cthulhu_active_menu_window(AtspiAccessible *window);
gboolean cthulhu_showing_attached_menu(AtspiAccessible *source, AtspiAccessible *window);
AtspiAccessible *cthulhu_popup_menu_target(AtspiAccessible *window);
AtspiAccessible *cthulhu_inline_menu_container(AtspiAccessible *source);
const gchar *cthulhu_accessible_path(AtspiAccessible *source);
const gchar *cthulhu_accessible_bus_name(AtspiAccessible *source);
AtspiAccessible *cthulhu_window_ancestor(AtspiAccessible *source);
gboolean cthulhu_may_be_background_notification(AtspiAccessible *source);
gboolean cthulhu_accessible_known_dead(AtspiAccessible *source);
gboolean cthulhu_gtk_table(AtspiAccessible *source, gboolean queryToolkit);
gboolean cthulhu_hold_claim(cthulhu_callback_data *data, AtspiEvent *event, gboolean activeDescendant);
void cthulhu_defer_selection(cthulhu_callback_data *data, AtspiEvent *event, uint64_t epoch);
void cthulhu_flush_selection(cthulhu_callback_data *data);
void cthulhu_flush_other_selection(cthulhu_callback_data *data, AtspiAccessible *source);
gboolean cthulhu_merge_selection(cthulhu_callback_data *data, AtspiEvent *event, uint64_t epoch);
void cthulhu_deliver_event(cthulhu_callback_data *data, AtspiEvent *event);
void cthulhu_clear_selection(cthulhu_callback_data *data);
AtspiAccessible *cthulhu_document_ancestor(AtspiAccessible *source);
AtspiAccessible *cthulhu_editable_root(AtspiAccessible *source);
AtspiAccessible *cthulhu_read_only_combo(AtspiAccessible *source);
AtspiEventListenerCB cthulhu_event_callback_pointer(void);
gboolean cthulhu_request_event_loop_quit(void);
gboolean cthulhu_request_tree_capture(gpointer userData);
gboolean cthulhu_request_document_read(gpointer userData);
cthulhu_callback_data *cthulhu_callback_data_new(uintptr_t callback);
uintptr_t cthulhu_callback_value(const cthulhu_callback_data *data);
void cthulhu_callback_data_free(cthulhu_callback_data *data);

#endif
