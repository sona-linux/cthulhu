#!/usr/bin/env python3
"""Check cache preparation against old and new AT-SPI application layouts."""
from pathlib import Path
import shlex
import subprocess
import tempfile
import unittest


SOURCE = Path(__file__).resolve().parents[1] / "internal/atspi/adapter_cache.c"

HARNESS = r'''
#define CTHULHU_ATSPI_NATIVE_H
#include <glib-object.h>
#include <dbus/dbus.h>
#define ATSPI_MAJOR_VERSION @MAJOR@
#define ATSPI_MINOR_VERSION @MINOR@
typedef struct {
    GObject parent;
    DBusConnection *bus;
@FIELDS@
} AtspiApplication;
typedef struct { AtspiApplication *app; } AtspiAccessible;
#define ATSPI_OBJECT(object) (object)
static DBusConnection *atspi_get_a11y_bus(void) { return NULL; }
#include "@SOURCE@"

int main(void) {
    // Allocate a real GObject so the per-application expiry marker is tested.
    GType type = g_type_register_static_simple(G_TYPE_OBJECT,
        "CacheTestApplication", sizeof(GObjectClass), NULL,
        sizeof(AtspiApplication), NULL, 0);
    AtspiApplication *app = g_object_new(type, NULL);
    AtspiAccessible root = {app};
    g_unsetenv("ATSPI_NO_CACHE");
    g_assert_true(cthulhu_awaiting_document_cache(app));
    g_setenv("ATSPI_NO_CACHE", "1", TRUE);
    g_assert_false(cthulhu_awaiting_document_cache(app));
    g_setenv("ATSPI_NO_CACHE", "0", TRUE);
    g_assert_true(cthulhu_awaiting_document_cache(app));
    cthulhu_document_cache_wait_expired(&root);
    g_assert_false(cthulhu_awaiting_document_cache(app));
@NEW_ASSERTIONS@
    g_object_unref(app);
    return 0;
}
'''


class CacheCompatibilityTests(unittest.TestCase):
    def test_application_layouts(self):
        flags = shlex.split(subprocess.check_output(
            ["pkg-config", "--cflags", "--libs", "gobject-2.0", "dbus-1"],
            text=True))
        for major, minor, modern in ((2, 56, False), (2, 60, False),
                                     (2, 62, True), (3, 0, True)):
            with self.subTest(major=major, minor=minor), tempfile.TemporaryDirectory() as tmp:
                source = HARNESS.replace("@MAJOR@", str(major)).replace("@MINOR@", str(minor))
                source = source.replace("@SOURCE@", str(SOURCE))
                source = source.replace("@FIELDS@", (
                    "    DBusPendingCall *get_items_pending;\n    gboolean get_items_finished;"
                    if modern else ""))
                source = source.replace("@NEW_ASSERTIONS@", r'''
    app->get_items_pending = (DBusPendingCall *)app;
    g_assert_true(cthulhu_awaiting_document_cache(app));
    app->get_items_finished = TRUE;
    g_assert_false(cthulhu_awaiting_document_cache(app));
''' if modern else "")
                path = Path(tmp) / "cache.c"
                path.write_text(source)
                binary = Path(tmp) / "cache"
                result = subprocess.run(["cc", "-Wall", "-Wextra", "-Werror",
                                         str(path), "-o", str(binary), *flags],
                                        capture_output=True, text=True)
                self.assertEqual(result.returncode, 0, result.stderr)
                subprocess.run([str(binary)], check=True)


if __name__ == "__main__":
    unittest.main()
