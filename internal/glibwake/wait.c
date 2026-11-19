// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later
#include <glib.h>
#include <unistd.h>
#include "wait.h"

// One iteration of the default main context that also returns when wakeFd is
// readable. GLib's own timeout is honored; timeoutMs, when not negative,
// shortens it. Readiness on wakeFd is consumed. Returns -1 if another thread
// owns the context.
int glibwake_wait(int wakeFd, int timeoutMs) {
    GMainContext *context = g_main_context_default();
    if (!g_main_context_acquire(context)) return -1;
    gint priority = 0;
    g_main_context_prepare(context, &priority);
    gint capacity = 16, count = 0, timeout = -1;
    GPollFD *fds = NULL;
    for (;;) {
        fds = g_renew(GPollFD, fds, capacity + 1);
        count = g_main_context_query(context, priority, &timeout, fds, capacity);
        if (count <= capacity) break;
        capacity = count;
    }
    if (timeoutMs >= 0) timeout = timeout < 0 ? timeoutMs : MIN(timeout, timeoutMs);
    fds[count] = (GPollFD){.fd = wakeFd, .events = G_IO_IN | G_IO_HUP | G_IO_ERR};
    g_poll(fds, count + 1, timeout);
    if (fds[count].revents != 0) {
        char buffer[64];
        while (read(wakeFd, buffer, sizeof buffer) > 0) {}
    }
    g_main_context_check(context, priority, fds, count);
    g_main_context_dispatch(context);
    g_main_context_release(context);
    g_free(fds);
    return 0;
}
