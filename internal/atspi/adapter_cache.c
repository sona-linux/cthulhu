// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

#include "adapter_native.h"

static const char *cthulhu_cache_wait_expired = "cthulhu-document-cache-wait-expired";

// GetItems status fields first shipped in the stable AT-SPI 2.62 headers.
#if ATSPI_MAJOR_VERSION > 2 || (ATSPI_MAJOR_VERSION == 2 && ATSPI_MINOR_VERSION >= 62)
#define CTHULHU_ATSPI_CACHE_STATUS 1
#else
#define CTHULHU_ATSPI_CACHE_STATUS 0
#endif

// libatspi sets get_items_finished only after a successful GetItems reply.
// With ATSPI_NO_CACHE, or a provider that rejects GetItems, it never becomes
// true. Wait for it only while a request is outstanding, or until one full
// budget has expired for this application before GetItems was sent.
static gboolean cthulhu_awaiting_document_cache(AtspiApplication *app) {
#if CTHULHU_ATSPI_CACHE_STATUS
    if (app->get_items_finished) return FALSE;
#endif
    const char *noCache = g_getenv("ATSPI_NO_CACHE");
    if (noCache != NULL && g_strcmp0(noCache, "0") != 0) return FALSE;
#if CTHULHU_ATSPI_CACHE_STATUS
    if (app->get_items_pending != NULL) return TRUE;
#endif
    // Older libatspi has no request status. Allow one bounded preparation
    // budget, then keep dispatching queued replies without waiting again.
    return g_object_get_data(G_OBJECT(app), cthulhu_cache_wait_expired) == NULL;
}

// A synchronous libatspi call inside a GLib callback does not dispatch its
// connection. In particular, GetApplicationBusAddress/GetItems can remain
// queued throughout a cold tree capture. Let libatspi consume those replies
// before querying thousands of uncached descendants. Dispatch only D-Bus, not
// the GLib context: another capture or shutdown source must not run recursively.
gboolean cthulhu_dispatch_document_cache(AtspiAccessible *root, gint budgetMs) {
    AtspiApplication *app = ATSPI_OBJECT(root)->app;
    if (app == NULL || app->bus == NULL) return TRUE;
    g_object_ref(app);
    gint64 deadline = g_get_monotonic_time() + budgetMs * 1000;
    gboolean ready = FALSE;
    do {
        DBusConnection *shared = atspi_get_a11y_bus();
        if (shared == NULL) break;
        dbus_connection_read_write(shared, 0);
        // Native events use the shared bus even after the provider opens a
        // private connection. Apply already queued invalidations before taking
        // the Go cache copy as well as dispatching the initial cache reply.
        for (guint index = 0; index < 64 &&
             dbus_connection_get_dispatch_status(shared) == DBUS_DISPATCH_DATA_REMAINS &&
             g_get_monotonic_time() < deadline; index++) {
            dbus_connection_dispatch(shared);
        }
        if (app->bus == NULL) break;
        // Dispatch can replace app->bus when its private address arrives.
        DBusConnection *bus = dbus_connection_ref(app->bus);
        gboolean connected = dbus_connection_read_write_dispatch(bus, cthulhu_awaiting_document_cache(app) ? 1 : 0);
        dbus_connection_unref(bus);
        if (!connected || app->bus == NULL) break;
        ready = !cthulhu_awaiting_document_cache(app) &&
            dbus_connection_get_dispatch_status(shared) == DBUS_DISPATCH_COMPLETE &&
            dbus_connection_get_dispatch_status(app->bus) == DBUS_DISPATCH_COMPLETE;
    } while (!ready && g_get_monotonic_time() < deadline);
    g_object_unref(app);
    return ready;
}

// Called when the whole preparation budget expired. Later captures of this
// application wait only while libatspi has a GetItems request outstanding.
void cthulhu_document_cache_wait_expired(AtspiAccessible *root) {
    AtspiApplication *app = ATSPI_OBJECT(root)->app;
    if (app == NULL) return;
#if CTHULHU_ATSPI_CACHE_STATUS
    if (app->get_items_finished) return;
#endif
    g_object_set_data(G_OBJECT(app), cthulhu_cache_wait_expired, GINT_TO_POINTER(1));
}
