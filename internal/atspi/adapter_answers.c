// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

// Every libatspi getter waits for its own reply, and a browser page needs
// about fourteen of them per object. On a page with thousands of objects
// nearly all of that time is spent waiting. This file asks for many objects
// at once and reads the replies together. The document walk and its helpers
// then take each answer from here, or ask the provider themselves when an
// answer is missing, so a failed or unsupported request changes only speed.
//
// Everything here belongs to the GLib thread.

#define _GNU_SOURCE // RTLD_DEFAULT
#include "adapter_native.h"

#include <dbus/dbus.h>
#include <dlfcn.h>

enum { ANSWER_ACTION_LIMIT = 64, ANSWER_TEXT_LIMIT = 1 << 20 };

typedef struct {
    gint start, end;
    gchar *busName, *path; // the linked object
    gchar *hyperlink;      // the link itself, only between two rounds
} cthulhu_answer_link;

typedef struct {
    GPtrArray *children; // NULL when unknown; holds references and NULL gaps
    GHashTable *attributes;
    gint characterCount; // -1 when unknown, like the other counts
    gchar *contents;     // all characterCount characters
    gint actionCount;
    gchar **actionNames; // an unanswered name stays NULL
    gint linkCount;
    gboolean linked; // every child has a link
    // While asking, the first and last link; afterwards all linkCount links.
    cthulhu_answer_link *links;
    gboolean spanKnown;
    dbus_int32_t span[4]; // row, column, row span and column span
    GPtrArray *rowHeaders, *columnHeaders;
} cthulhu_answer;

static GHashTable *answers;
// Objects which changed while their batch was being asked. The batch still
// uses their answers, so they are discarded when it ends.
static GPtrArray *changedWhileAsking;

// libatspi parses these values for its own cache but does not declare the
// functions publicly. Look them up, so a future version without them only
// returns to single requests.
typedef AtspiAccessible *(*cthulhu_ref_accessible)(const char *busName, const char *path);
typedef void (*cthulhu_set_from_reply)(AtspiAccessible *source, DBusMessageIter *value);
static cthulhu_ref_accessible refAccessible;
static cthulhu_set_from_reply setState, setInterfaces;

static gboolean cthulhu_answers_supported(void) {
    static gsize resolved = 0;
    if (g_once_init_enter(&resolved)) {
        refAccessible = (cthulhu_ref_accessible)dlsym(RTLD_DEFAULT, "_atspi_ref_accessible");
        setState = (cthulhu_set_from_reply)dlsym(RTLD_DEFAULT, "_atspi_dbus_set_state");
        setInterfaces = (cthulhu_set_from_reply)dlsym(RTLD_DEFAULT, "_atspi_dbus_set_interfaces");
        g_once_init_leave(&resolved, 1);
    }
    const char *noCache = g_getenv("ATSPI_NO_CACHE");
    return refAccessible != NULL && setState != NULL && setInterfaces != NULL &&
        (noCache == NULL || g_strcmp0(noCache, "0") == 0);
}

static void cthulhu_answer_child_free(gpointer child) {
    if (child != NULL) g_object_unref(child);
}

static void cthulhu_answer_links_free(cthulhu_answer *answer) {
    for (gint index = 0; answer->links != NULL && index < answer->linkCount; index++) {
        g_free(answer->links[index].busName);
        g_free(answer->links[index].path);
        g_free(answer->links[index].hyperlink);
    }
    g_clear_pointer(&answer->links, g_free);
}

static void cthulhu_answer_free(gpointer data) {
    cthulhu_answer *answer = data;
    if (answer->children != NULL) g_ptr_array_unref(answer->children);
    if (answer->attributes != NULL) g_hash_table_unref(answer->attributes);
    g_free(answer->contents);
    for (gint index = 0; answer->actionNames != NULL && index < answer->actionCount; index++)
        g_free(answer->actionNames[index]);
    g_free(answer->actionNames);
    if (answer->rowHeaders != NULL) g_ptr_array_unref(answer->rowHeaders);
    if (answer->columnHeaders != NULL) g_ptr_array_unref(answer->columnHeaders);
    cthulhu_answer_links_free(answer);
    g_free(answer);
}

gboolean cthulhu_answers_begin(void) {
    cthulhu_answers_end();
    if (!cthulhu_answers_supported()) return FALSE;
    answers = g_hash_table_new_full(g_direct_hash, g_direct_equal, g_object_unref, cthulhu_answer_free);
    return TRUE;
}

void cthulhu_answers_end(void) {
    // Releasing objects can emit events which look up answers again.
    GHashTable *finished = g_steal_pointer(&answers);
    if (finished != NULL) g_hash_table_unref(finished);
}

static cthulhu_answer *cthulhu_answer_for(AtspiAccessible *source) {
    return answers == NULL || source == NULL ? NULL : g_hash_table_lookup(answers, source);
}

gboolean cthulhu_answered(AtspiAccessible *source) {
    return cthulhu_answer_for(source) != NULL;
}

gboolean cthulhu_answer_forget(AtspiAccessible *source) {
    if (!cthulhu_answered(source)) return FALSE;
    if (changedWhileAsking != NULL) g_ptr_array_add(changedWhileAsking, g_object_ref(source));
    else g_hash_table_remove(answers, source);
    return TRUE;
}

typedef enum {
    ASK_PROPERTIES, ASK_ROLE, ASK_STATES, ASK_INTERFACES, ASK_ATTRIBUTES, ASK_CHILDREN,
    ASK_CHARACTER_COUNT, ASK_ACTION_COUNT, ASK_LINK_COUNT,
    ASK_CELL_SPAN, ASK_ROW_HEADERS, ASK_COLUMN_HEADERS,
    ASK_CONTENTS, ASK_ACTION_NAME, ASK_LINK,
    ASK_LINK_START, ASK_LINK_END, ASK_LINK_OBJECT,
} cthulhu_question_kind;

typedef struct {
    DBusPendingCall *pending;
    AtspiAccessible *source;
    cthulhu_answer *answer;
    cthulhu_question_kind kind;
    gint index;
} cthulhu_question;

static void cthulhu_send(GArray *questions, AtspiAccessible *source, cthulhu_answer *answer,
                         cthulhu_question_kind kind, gint index, DBusMessage *message, gint timeoutMs) {
    if (message == NULL) return;
    cthulhu_question question = {NULL, source, answer, kind, index};
    if (dbus_connection_send_with_reply(ATSPI_OBJECT(source)->app->bus, message, &question.pending, timeoutMs) &&
        question.pending != NULL)
        g_array_append_val(questions, question);
    dbus_message_unref(message);
}

static DBusMessage *cthulhu_method(AtspiAccessible *source, const char *path, const char *interface, const char *method) {
    return dbus_message_new_method_call(ATSPI_OBJECT(source)->app->bus_name, path, interface, method);
}

static DBusMessage *cthulhu_property(AtspiAccessible *source, const char *path, const char *interface, const char *name) {
    DBusMessage *message = cthulhu_method(source, path, DBUS_INTERFACE_PROPERTIES, "Get");
    if (message != NULL)
        dbus_message_append_args(message, DBUS_TYPE_STRING, &interface, DBUS_TYPE_STRING, &name, DBUS_TYPE_INVALID);
    return message;
}

static DBusMessage *cthulhu_indexed(AtspiAccessible *source, const char *path, const char *interface, const char *method, dbus_int32_t index) {
    DBusMessage *message = cthulhu_method(source, path, interface, method);
    if (message != NULL) dbus_message_append_args(message, DBUS_TYPE_INT32, &index, DBUS_TYPE_INVALID);
    return message;
}

static gboolean cthulhu_property_value(DBusMessage *reply, int type, void *value) {
    DBusMessageIter iter, variant;
    if (!dbus_message_has_signature(reply, "v") || !dbus_message_iter_init(reply, &iter)) return FALSE;
    dbus_message_iter_recurse(&iter, &variant);
    if (dbus_message_iter_get_arg_type(&variant) != type) return FALSE;
    dbus_message_iter_get_basic(&variant, value);
    return TRUE;
}

static gboolean cthulhu_reference(DBusMessageIter *iter, const char **busName, const char **path) {
    DBusMessageIter reference;
    dbus_message_iter_recurse(iter, &reference);
    dbus_message_iter_get_basic(&reference, busName);
    dbus_message_iter_next(&reference);
    dbus_message_iter_get_basic(&reference, path);
    return *busName != NULL && *path != NULL;
}

static GPtrArray *cthulhu_objects_from(DBusMessage *reply) {
    DBusMessageIter iter, array;
    if (!dbus_message_has_signature(reply, "a(so)") || !dbus_message_iter_init(reply, &iter)) return NULL;
    GPtrArray *objects = g_ptr_array_new_with_free_func(cthulhu_answer_child_free);
    dbus_message_iter_recurse(&iter, &array);
    while (dbus_message_iter_get_arg_type(&array) == DBUS_TYPE_STRUCT) {
        const char *busName, *path;
        // A null child keeps its slot, as it does when asked for by index.
        g_ptr_array_add(objects, cthulhu_reference(&array, &busName, &path) ? refAccessible(busName, path) : NULL);
        dbus_message_iter_next(&array);
    }
    return objects;
}

static GHashTable *cthulhu_attributes_from(DBusMessageIter *value) {
    DBusMessageIter array;
    GHashTable *attributes = g_hash_table_new_full(g_str_hash, g_str_equal, g_free, g_free);
    dbus_message_iter_recurse(value, &array);
    while (dbus_message_iter_get_arg_type(&array) == DBUS_TYPE_DICT_ENTRY) {
        const char *name, *text;
        cthulhu_reference(&array, &name, &text);
        g_hash_table_insert(attributes, g_strdup(name), g_strdup(text));
        dbus_message_iter_next(&array);
    }
    return attributes;
}

// All properties together cost the provider little more than one of them.
static void cthulhu_accept_properties(AtspiAccessible *source, cthulhu_answer *answer, DBusMessage *reply) {
    DBusMessageIter iter, array;
    if (!dbus_message_has_signature(reply, "a{sv}") || !dbus_message_iter_init(reply, &iter)) return;
    dbus_message_iter_recurse(&iter, &array);
    for (; dbus_message_iter_get_arg_type(&array) == DBUS_TYPE_DICT_ENTRY; dbus_message_iter_next(&array)) {
        DBusMessageIter entry, value;
        const char *property, *text;
        dbus_message_iter_recurse(&array, &entry);
        dbus_message_iter_get_basic(&entry, &property);
        dbus_message_iter_next(&entry);
        dbus_message_iter_recurse(&entry, &value);
        int type = dbus_message_iter_get_arg_type(&value);
        if (type == DBUS_TYPE_STRING && g_strcmp0(property, "Name") == 0) {
            dbus_message_iter_get_basic(&value, &text);
            g_free(source->name);
            source->name = g_strdup(text);
            source->cached_properties |= ATSPI_CACHE_NAME;
        } else if (type == DBUS_TYPE_STRING && g_strcmp0(property, "Description") == 0) {
            dbus_message_iter_get_basic(&value, &text);
            g_free(source->description);
            source->description = g_strdup(text);
            source->cached_properties |= ATSPI_CACHE_DESCRIPTION;
        } else if (type == DBUS_TYPE_ARRAY && answer->attributes == NULL && g_strcmp0(property, "Attributes") == 0) {
            char *signature = dbus_message_iter_get_signature(&value);
            if (g_strcmp0(signature, "a{ss}") == 0) answer->attributes = cthulhu_attributes_from(&value);
            dbus_free(signature);
        }
    }
}

static void cthulhu_accept(cthulhu_question *question, DBusMessage *reply) {
    AtspiAccessible *source = question->source;
    cthulhu_answer *answer = question->answer;
    DBusMessageIter iter;
    const char *text = NULL;
    dbus_int32_t number = 0;
    dbus_uint32_t role = 0;
    switch (question->kind) {
    case ASK_PROPERTIES:
        cthulhu_accept_properties(source, answer, reply);
        return;
    case ASK_ROLE:
        if (!dbus_message_get_args(reply, NULL, DBUS_TYPE_UINT32, &role, DBUS_TYPE_INVALID)) return;
        source->role = role;
        source->cached_properties |= ATSPI_CACHE_ROLE;
        return;
    case ASK_STATES:
        if (!dbus_message_has_signature(reply, "au") || !dbus_message_iter_init(reply, &iter)) return;
        setState(source, &iter);
        source->cached_properties |= ATSPI_CACHE_STATES;
        return;
    case ASK_INTERFACES:
        if (!dbus_message_has_signature(reply, "as") || !dbus_message_iter_init(reply, &iter)) return;
        setInterfaces(source, &iter);
        source->cached_properties |= ATSPI_CACHE_INTERFACES;
        return;
    case ASK_ATTRIBUTES:
        if (answer->attributes == NULL && dbus_message_has_signature(reply, "a{ss}") && dbus_message_iter_init(reply, &iter))
            answer->attributes = cthulhu_attributes_from(&iter);
        return;
    case ASK_CHILDREN:
        answer->children = cthulhu_objects_from(reply);
        return;
    case ASK_CHARACTER_COUNT:
        if (cthulhu_property_value(reply, DBUS_TYPE_INT32, &number)) answer->characterCount = number;
        return;
    case ASK_ACTION_COUNT:
        if (!cthulhu_property_value(reply, DBUS_TYPE_INT32, &number) || number < 0) return;
        answer->actionCount = MIN(number, ANSWER_ACTION_LIMIT);
        answer->actionNames = g_new0(gchar *, answer->actionCount + 1);
        return;
    case ASK_LINK_COUNT:
        if (dbus_message_get_args(reply, NULL, DBUS_TYPE_INT32, &number, DBUS_TYPE_INVALID)) answer->linkCount = number;
        return;
    case ASK_CELL_SPAN:
        answer->spanKnown = dbus_message_get_args(reply, NULL, DBUS_TYPE_INT32, &answer->span[0], DBUS_TYPE_INT32, &answer->span[1],
            DBUS_TYPE_INT32, &answer->span[2], DBUS_TYPE_INT32, &answer->span[3], DBUS_TYPE_INVALID);
        return;
    case ASK_ROW_HEADERS:
        answer->rowHeaders = cthulhu_objects_from(reply);
        return;
    case ASK_COLUMN_HEADERS:
        answer->columnHeaders = cthulhu_objects_from(reply);
        return;
    case ASK_CONTENTS:
        // A page can edit the text between its count and this reply. Callers
        // use offsets into it, so accept only the text which was counted.
        if (dbus_message_get_args(reply, NULL, DBUS_TYPE_STRING, &text, DBUS_TYPE_INVALID) &&
            g_utf8_strlen(text, -1) == answer->characterCount)
            answer->contents = g_strdup(text);
        return;
    case ASK_ACTION_NAME:
        if (dbus_message_get_args(reply, NULL, DBUS_TYPE_STRING, &text, DBUS_TYPE_INVALID))
            answer->actionNames[question->index] = g_strdup(text);
        return;
    case ASK_LINK:
    case ASK_LINK_OBJECT: {
        const char *busName, *path;
        if (!dbus_message_has_signature(reply, "(so)") || !dbus_message_iter_init(reply, &iter) ||
            !cthulhu_reference(&iter, &busName, &path)) return;
        cthulhu_answer_link *link = &answer->links[question->index];
        if (question->kind == ASK_LINK) {
            if (g_strcmp0(busName, ATSPI_OBJECT(source)->app->bus_name) == 0) link->hyperlink = g_strdup(path);
            return;
        }
        link->busName = g_strdup(busName);
        link->path = g_strdup(path);
        return;
    }
    case ASK_LINK_START:
    case ASK_LINK_END:
        if (!cthulhu_property_value(reply, DBUS_TYPE_INT32, &number)) return;
        if (question->kind == ASK_LINK_START) answer->links[question->index].start = number;
        else answer->links[question->index].end = number;
        return;
    }
}

// Text marks each embedded child with one placeholder character, in order. If
// there are as many placeholders and links as children, each belongs to the
// child in the same place. Asking about every link would cost four requests
// per child, so the first and last were asked instead; any difference leaves
// the links unknown, and the walk then reads all of them.
static void cthulhu_answer_match_links(AtspiAccessible *source, cthulhu_answer *answer) {
    cthulhu_answer_link *confirmed = g_steal_pointer(&answer->links);
    cthulhu_answer_link *links = g_new0(cthulhu_answer_link, answer->linkCount);
    gint found = 0, offset = 0;
    gboolean matching = answer->contents != NULL;
    for (const gchar *cursor = answer->contents; matching && *cursor != '\0'; cursor = g_utf8_next_char(cursor), offset++) {
        if (g_utf8_get_char(cursor) != 0xFFFC) continue;
        AtspiAccessible *child = found < answer->linkCount ? cthulhu_known_child(source, found) : NULL;
        if (child == NULL) {
            matching = FALSE;
            break;
        }
        links[found].start = offset;
        links[found].end = offset + 1;
        links[found].busName = g_strdup(cthulhu_accessible_bus_name(child));
        links[found++].path = g_strdup(cthulhu_accessible_path(child));
        g_object_unref(child);
    }
    matching = matching && found == answer->linkCount;
    for (gint end = 0; confirmed != NULL && end < 2; end++) {
        cthulhu_answer_link *link = &links[end == 0 ? 0 : answer->linkCount - 1];
        matching = matching && confirmed[end].start == link->start && confirmed[end].end == link->end &&
            g_strcmp0(confirmed[end].busName, link->busName) == 0 && g_strcmp0(confirmed[end].path, link->path) == 0;
        g_free(confirmed[end].busName);
        g_free(confirmed[end].path);
        g_free(confirmed[end].hyperlink);
    }
    g_free(confirmed);
    answer->links = links;
    if (!matching) cthulhu_answer_links_free(answer);
}

// Read every reply in the order the questions were sent. A provider which
// leaves one unanswered is stalled: stop instead of waiting for each of them.
static gboolean cthulhu_collect(GArray *questions) {
    gboolean answering = TRUE;
    for (guint index = 0; index < questions->len; index++) {
        cthulhu_question *question = &g_array_index(questions, cthulhu_question, index);
        if (!answering) {
            dbus_pending_call_cancel(question->pending);
            dbus_pending_call_unref(question->pending);
            continue;
        }
        dbus_pending_call_block(question->pending);
        DBusMessage *reply = dbus_pending_call_steal_reply(question->pending);
        dbus_pending_call_unref(question->pending);
        if (reply == NULL || dbus_message_is_error(reply, DBUS_ERROR_NO_REPLY) ||
            dbus_message_is_error(reply, DBUS_ERROR_DISCONNECTED) ||
            !dbus_connection_get_is_connected(ATSPI_OBJECT(question->source)->app->bus))
            answering = FALSE;
        else if (dbus_message_get_type(reply) == DBUS_MESSAGE_TYPE_METHOD_RETURN)
            cthulhu_accept(question, reply);
        if (reply != NULL) dbus_message_unref(reply);
    }
    g_array_set_size(questions, 0);
    return answering;
}

gint cthulhu_known_child_count(AtspiAccessible *source) {
    cthulhu_answer *answer = cthulhu_answer_for(source);
    if (answer != NULL && answer->children != NULL) return answer->children->len;
    if ((source->cached_properties & ATSPI_CACHE_CHILDREN) && source->children != NULL) return source->children->len;
    return -1;
}

AtspiAccessible *cthulhu_known_child(AtspiAccessible *source, gint index) {
    if (index < 0 || index >= cthulhu_known_child_count(source)) return NULL;
    cthulhu_answer *answer = cthulhu_answer_for(source);
    GPtrArray *children = answer != NULL && answer->children != NULL ? answer->children : source->children;
    AtspiAccessible *child = g_ptr_array_index(children, index);
    return child == NULL ? NULL : g_object_ref(child);
}

gboolean cthulhu_ask_objects(AtspiAccessible **sources, guint count, gint timeoutMs) {
    if (answers == NULL || changedWhileAsking != NULL) return FALSE;
    changedWhileAsking = g_ptr_array_new_with_free_func(g_object_unref);
    GArray *questions = g_array_new(FALSE, FALSE, sizeof(cthulhu_question));
    cthulhu_answer **asked = g_new0(cthulhu_answer *, count);
    for (guint index = 0; index < count; index++) {
        AtspiAccessible *source = sources[index];
        AtspiApplication *app = ATSPI_OBJECT(source)->app;
        if (app == NULL || app->bus == NULL || app->bus_name == NULL || cthulhu_answered(source)) continue;
        cthulhu_answer *answer = g_new0(cthulhu_answer, 1);
        answer->characterCount = answer->actionCount = answer->linkCount = -1;
        g_hash_table_insert(answers, g_object_ref(source), answer);
        asked[index] = answer;
        const char *path = ATSPI_OBJECT(source)->path;
        guint cached = source->cached_properties;
#define ASK(kind, message) cthulhu_send(questions, source, answer, kind, 0, message, timeoutMs)
        if (!(cached & ATSPI_CACHE_STATES)) ASK(ASK_STATES, cthulhu_method(source, path, ATSPI_DBUS_INTERFACE_ACCESSIBLE, "GetState"));
        if (!(cached & ATSPI_CACHE_ROLE)) ASK(ASK_ROLE, cthulhu_method(source, path, ATSPI_DBUS_INTERFACE_ACCESSIBLE, "GetRole"));
        if (!(cached & ATSPI_CACHE_INTERFACES)) ASK(ASK_INTERFACES, cthulhu_method(source, path, ATSPI_DBUS_INTERFACE_ACCESSIBLE, "GetInterfaces"));
        if (!(cached & ATSPI_CACHE_CHILDREN)) ASK(ASK_CHILDREN, cthulhu_method(source, path, ATSPI_DBUS_INTERFACE_ACCESSIBLE, "GetChildren"));
        if ((cached & ATSPI_CACHE_NAME) && (cached & ATSPI_CACHE_DESCRIPTION)) {
            ASK(ASK_ATTRIBUTES, cthulhu_method(source, path, ATSPI_DBUS_INTERFACE_ACCESSIBLE, "GetAttributes"));
        } else {
            const char *interface = ATSPI_DBUS_INTERFACE_ACCESSIBLE;
            DBusMessage *message = cthulhu_method(source, path, DBUS_INTERFACE_PROPERTIES, "GetAll");
            if (message != NULL) dbus_message_append_args(message, DBUS_TYPE_STRING, &interface, DBUS_TYPE_INVALID);
            ASK(ASK_PROPERTIES, message);
        }
    }
    gboolean answering = cthulhu_collect(questions);

#define EACH_ASKED \
    for (guint index = 0; answering && index < count; index++) \
        if (asked[index] != NULL)
#define SOURCE_FIELDS \
        AtspiAccessible *source = sources[index]; \
        cthulhu_answer *answer = asked[index]; \
        const char *path = ATSPI_OBJECT(source)->path;

    EACH_ASKED {
        SOURCE_FIELDS
        // Older providers do not list the attributes among the properties.
        if (answer->attributes == NULL) ASK(ASK_ATTRIBUTES, cthulhu_method(source, path, ATSPI_DBUS_INTERFACE_ACCESSIBLE, "GetAttributes"));
        // Without these the interface checks below would each ask the provider.
        if (!(source->cached_properties & ATSPI_CACHE_INTERFACES) || !(source->cached_properties & ATSPI_CACHE_ROLE)) continue;
        gchar *role = atspi_accessible_get_role_name(source, NULL);
        if (cthulhu_has_document_metrics(role) && atspi_accessible_is_text(source))
            ASK(ASK_CHARACTER_COUNT, cthulhu_property(source, path, ATSPI_DBUS_INTERFACE_TEXT, "CharacterCount"));
        AtspiTableCell *cell = cthulhu_is_document_cell(role) ? atspi_accessible_get_table_cell(source) : NULL;
        if (cell != NULL) {
            ASK(ASK_CELL_SPAN, cthulhu_method(source, path, ATSPI_DBUS_INTERFACE_TABLE_CELL, "GetRowColumnSpan"));
            ASK(ASK_ROW_HEADERS, cthulhu_method(source, path, ATSPI_DBUS_INTERFACE_TABLE_CELL, "GetRowHeaderCells"));
            ASK(ASK_COLUMN_HEADERS, cthulhu_method(source, path, ATSPI_DBUS_INTERFACE_TABLE_CELL, "GetColumnHeaderCells"));
            g_object_unref(cell);
        }
        g_free(role);
        if (atspi_accessible_is_action(source))
            ASK(ASK_ACTION_COUNT, cthulhu_property(source, path, ATSPI_DBUS_INTERFACE_ACTION, "NActions"));
        if (cthulhu_known_child_count(source) > 0 && atspi_accessible_is_hypertext(source))
            ASK(ASK_LINK_COUNT, cthulhu_method(source, path, ATSPI_DBUS_INTERFACE_HYPERTEXT, "GetNLinks"));
    }
    answering = answering && cthulhu_collect(questions);

    EACH_ASKED {
        SOURCE_FIELDS
        // The walk reads links only when every child has exactly one.
        gboolean linked = answer->characterCount > 0 && answer->linkCount > 0 &&
            answer->linkCount == cthulhu_known_child_count(source);
        gboolean unnamed = (source->cached_properties & ATSPI_CACHE_NAME) && (source->name == NULL || *source->name == '\0');
        if (answer->characterCount > 0 && answer->characterCount <= ANSWER_TEXT_LIMIT &&
            (linked || answer->characterCount > CTHULHU_EMBEDDED_COUNT_MINIMUM || unnamed)) {
            dbus_int32_t start = 0, end = answer->characterCount;
            DBusMessage *message = cthulhu_method(source, path, ATSPI_DBUS_INTERFACE_TEXT, "GetText");
            if (message != NULL) dbus_message_append_args(message, DBUS_TYPE_INT32, &start, DBUS_TYPE_INT32, &end, DBUS_TYPE_INVALID);
            ASK(ASK_CONTENTS, message);
        }
        for (gint action = 0; action < answer->actionCount; action++)
            cthulhu_send(questions, source, answer, ASK_ACTION_NAME, action,
                cthulhu_indexed(source, path, ATSPI_DBUS_INTERFACE_ACTION, "GetName", action), timeoutMs);
        answer->linked = linked;
        // One link and one child can only belong to each other.
        if (linked && answer->linkCount > 1) {
            answer->links = g_new0(cthulhu_answer_link, 2);
            for (gint end = 0; end < 2; end++) {
                answer->links[end].start = answer->links[end].end = -1;
                cthulhu_send(questions, source, answer, ASK_LINK, end,
                    cthulhu_indexed(source, path, ATSPI_DBUS_INTERFACE_HYPERTEXT, "GetLink",
                                    end == 0 ? 0 : answer->linkCount - 1), timeoutMs);
            }
        }
    }
    answering = answering && cthulhu_collect(questions);

    EACH_ASKED {
        SOURCE_FIELDS
        (void)path;
        for (gint link = 0; answer->links != NULL && link < 2; link++) {
            const char *hyperlink = answer->links[link].hyperlink;
            if (hyperlink == NULL) continue;
            cthulhu_send(questions, source, answer, ASK_LINK_START, link,
                cthulhu_property(source, hyperlink, ATSPI_DBUS_INTERFACE_HYPERLINK, "StartIndex"), timeoutMs);
            cthulhu_send(questions, source, answer, ASK_LINK_END, link,
                cthulhu_property(source, hyperlink, ATSPI_DBUS_INTERFACE_HYPERLINK, "EndIndex"), timeoutMs);
            cthulhu_send(questions, source, answer, ASK_LINK_OBJECT, link,
                cthulhu_indexed(source, hyperlink, ATSPI_DBUS_INTERFACE_HYPERLINK, "GetObject", 0), timeoutMs);
        }
    }
    answering = answering && cthulhu_collect(questions);
    for (guint index = 0; index < count; index++)
        if (asked[index] != NULL && asked[index]->linked) cthulhu_answer_match_links(sources[index], asked[index]);
#undef SOURCE_FIELDS
#undef EACH_ASKED
#undef ASK
    GPtrArray *changed = g_steal_pointer(&changedWhileAsking);
    for (guint index = 0; index < changed->len; index++) cthulhu_answer_forget(g_ptr_array_index(changed, index));
    g_ptr_array_unref(changed);
    if (!answering) {
        // An interrupted object may miss any part, including its children.
        for (guint index = 0; index < count; index++)
            if (asked[index] != NULL) cthulhu_answer_forget(sources[index]);
    }
    g_free(asked);
    g_array_unref(questions);
    return answering;
}

// The functions below return a stored answer or ask the provider, so callers
// behave the same whether or not objects were read together beforehand.
GHashTable *cthulhu_object_attributes(AtspiAccessible *source, GError **error) {
    cthulhu_answer *answer = cthulhu_answer_for(source);
    if (answer != NULL && answer->attributes != NULL) return g_hash_table_ref(answer->attributes);
    return atspi_accessible_get_attributes(source, error);
}

gint cthulhu_object_child_count(AtspiAccessible *source, GError **error) {
    cthulhu_answer *answer = cthulhu_answer_for(source);
    if (answer != NULL && answer->children != NULL) return answer->children->len;
    return atspi_accessible_get_child_count(source, error);
}

AtspiAccessible *cthulhu_object_child(AtspiAccessible *source, gint index, GError **error) {
    cthulhu_answer *answer = cthulhu_answer_for(source);
    if (answer != NULL && answer->children != NULL) {
        AtspiAccessible *child = index >= 0 && (guint)index < answer->children->len ?
            g_ptr_array_index(answer->children, index) : NULL;
        return child == NULL ? NULL : g_object_ref(child);
    }
    return atspi_accessible_get_child_at_index(source, index, error);
}

gint cthulhu_object_character_count(AtspiAccessible *source, AtspiText *text, GError **error) {
    cthulhu_answer *answer = cthulhu_answer_for(source);
    if (answer != NULL && answer->characterCount >= 0) return answer->characterCount;
    return atspi_text_get_character_count(text, error);
}

gchar *cthulhu_object_contents(AtspiAccessible *source, AtspiText *text, gint count, GError **error) {
    const gchar *contents = cthulhu_answer_contents(source, count);
    return contents != NULL ? g_strdup(contents) : atspi_text_get_text(text, 0, count, error);
}

const gchar *cthulhu_answer_contents(AtspiAccessible *source, gint count) {
    cthulhu_answer *answer = cthulhu_answer_for(source);
    return answer != NULL && answer->characterCount == count ? answer->contents : NULL;
}

gint cthulhu_object_action_count(AtspiAccessible *source, AtspiAction *action, GError **error) {
    cthulhu_answer *answer = cthulhu_answer_for(source);
    if (answer != NULL && answer->actionCount >= 0) return answer->actionCount;
    return atspi_action_get_n_actions(action, error);
}

gchar *cthulhu_object_action_name(AtspiAccessible *source, AtspiAction *action, gint index, GError **error) {
    cthulhu_answer *answer = cthulhu_answer_for(source);
    if (answer != NULL && index >= 0 && index < answer->actionCount && answer->actionNames[index] != NULL)
        return g_strdup(answer->actionNames[index]);
    return atspi_action_get_name(action, index, error);
}

void cthulhu_object_cell_span(AtspiAccessible *source, AtspiTableCell *cell, gint *row, gint *column,
                              gint *rowSpan, gint *columnSpan, GError **error) {
    cthulhu_answer *answer = cthulhu_answer_for(source);
    if (answer == NULL || !answer->spanKnown) {
        atspi_table_cell_get_row_column_span(cell, row, column, rowSpan, columnSpan, error);
        return;
    }
    *row = answer->span[0];
    *column = answer->span[1];
    *rowSpan = answer->span[2];
    *columnSpan = answer->span[3];
}

GPtrArray *cthulhu_object_cell_headers(AtspiAccessible *source, AtspiTableCell *cell, gboolean rows) {
    cthulhu_answer *answer = cthulhu_answer_for(source);
    GPtrArray *headers = answer == NULL ? NULL : rows ? answer->rowHeaders : answer->columnHeaders;
    if (headers != NULL) return g_ptr_array_ref(headers);
    headers = rows ? atspi_table_cell_get_row_header_cells(cell, NULL) : atspi_table_cell_get_column_header_cells(cell, NULL);
    // libatspi passes on a reference to each header, but its array does not
    // release them.
    if (headers != NULL) g_ptr_array_set_free_func(headers, cthulhu_answer_child_free);
    return headers;
}

// Returns -1 when the links were not read.
gint cthulhu_answer_link_count(AtspiAccessible *source) {
    cthulhu_answer *answer = cthulhu_answer_for(source);
    return answer == NULL ? -1 : answer->linkCount;
}

gboolean cthulhu_answer_link_at(AtspiAccessible *source, gint index, gint *start, gint *end,
                                const gchar **busName, const gchar **path) {
    cthulhu_answer *answer = cthulhu_answer_for(source);
    if (answer == NULL || answer->links == NULL || index < 0 || index >= answer->linkCount) return FALSE;
    *start = answer->links[index].start;
    *end = answer->links[index].end;
    *busName = answer->links[index].busName;
    *path = answer->links[index].path;
    return TRUE;
}
