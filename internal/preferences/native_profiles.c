// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
#include "native_internal.h"

static GtkWidget *profilePage, *profileCombo, *profileAdd, *profileEdit, *profileRemove, *profileUse;
static GtkWidget *profileDialog, *profileGrid, *profileStatus;
static GHashTable *profileWidgets, *profileRows;
static int profileResponse;

static void profile_combo_changed(GtkComboBox *combo, gpointer data) {
    (void)data;
    const char *label = g_object_get_data(G_OBJECT(combo), "profile-label");
    prefs_describe_combo(GTK_WIDGET(combo), label);
}
static void profile_action(GtkButton *button, gpointer data) {
    (void)button;
    prefs_set_action(GPOINTER_TO_INT(data));
}
void prefs_profiles_init(void) {
    profilePage = gtk_box_new(GTK_ORIENTATION_VERTICAL, 8);
    gtk_container_set_border_width(GTK_CONTAINER(profilePage), 12);
    profileCombo = gtk_combo_box_text_new();
    // Focus the internal combo button so Tab and Shift+Tab leave it normally.
    gtk_widget_set_can_focus(profileCombo, FALSE);
    atk_object_set_name(gtk_widget_get_accessible(profileCombo), "Voice Profiles");
    g_object_set_data_full(G_OBJECT(profileCombo), "profile-label", g_strdup("Voice Profiles"), g_free);
    g_signal_connect(profileCombo, "changed", G_CALLBACK(profile_combo_changed), NULL);
    gtk_box_pack_start(GTK_BOX(profilePage), profileCombo, FALSE, FALSE, 0);
    GtkWidget **buttons[] = {&profileAdd, &profileEdit, &profileRemove, &profileUse};
    const char *labels[] = {"Add Voice Profile", "Edit Voice Profile", "Remove Voice Profile", "Use Voice Profile"};
    for (unsigned i = 0; i < G_N_ELEMENTS(buttons); i++) {
        *buttons[i] = gtk_button_new_with_label(labels[i]);
        g_signal_connect(*buttons[i], "clicked", G_CALLBACK(profile_action), GINT_TO_POINTER(PREFS_PROFILE_ADD + (int)i));
        gtk_box_pack_start(GTK_BOX(profilePage), *buttons[i], FALSE, FALSE, 0);
    }
    gtk_notebook_append_page(GTK_NOTEBOOK(prefs_widget("notebook")), profilePage, gtk_label_new("Voice Profiles"));
    gtk_widget_show_all(profilePage);
}
void prefs_profiles_clear(void) {
    gtk_combo_box_text_remove_all(GTK_COMBO_BOX_TEXT(profileCombo));
}
void prefs_profiles_append(const char *name) {
    gtk_combo_box_text_append_text(GTK_COMBO_BOX_TEXT(profileCombo), name);
}
void prefs_profiles_select(int index, int count) {
    gtk_combo_box_set_active(GTK_COMBO_BOX(profileCombo), count ? MAX(0, MIN(index, count - 1)) : -1);
    gtk_widget_set_visible(profileCombo, count > 0);
    gtk_widget_set_visible(profileEdit, count > 0);
    gtk_widget_set_visible(profileRemove, count > 0);
    gtk_widget_set_visible(profileUse, count > 0);
    GtkWidget *focus = gtk_window_get_focus(GTK_WINDOW(prefs_widget("window")));
    if (focus && !gtk_widget_is_visible(focus)) gtk_widget_grab_focus(profileAdd);
}
int prefs_profiles_selected(void) { return gtk_combo_box_get_active(GTK_COMBO_BOX(profileCombo)); }
static void profile_response(GtkDialog *dialog, int response, gpointer data) {
    (void)dialog; (void)data;
    profileResponse = response == GTK_RESPONSE_OK ? 1 : 2;
}
void prefs_profile_begin(void) {
    profileResponse = 0;
    profileDialog = gtk_dialog_new_with_buttons("Voice Profile", GTK_WINDOW(prefs_widget("window")),
        GTK_DIALOG_MODAL | GTK_DIALOG_DESTROY_WITH_PARENT, NULL, NULL);
    gtk_window_set_default_size(GTK_WINDOW(profileDialog), 480, -1);
    g_signal_connect(profileDialog, "response", G_CALLBACK(profile_response), NULL);
    profileGrid = gtk_grid_new();
    gtk_grid_set_row_spacing(GTK_GRID(profileGrid), 8);
    gtk_grid_set_column_spacing(GTK_GRID(profileGrid), 12);
    gtk_container_set_border_width(GTK_CONTAINER(profileGrid), 12);
    gtk_box_pack_start(GTK_BOX(gtk_dialog_get_content_area(GTK_DIALOG(profileDialog))), profileGrid, TRUE, TRUE, 0);
    profileWidgets = g_hash_table_new_full(g_str_hash, g_str_equal, g_free, NULL);
    profileRows = g_hash_table_new_full(g_str_hash, g_str_equal, g_free, NULL);
    profileStatus = gtk_label_new("");
    atk_object_set_name(gtk_widget_get_accessible(profileStatus), "Voice profile status");
    gtk_widget_set_can_focus(profileStatus, TRUE);
    gtk_box_pack_start(GTK_BOX(gtk_dialog_get_content_area(GTK_DIALOG(profileDialog))), profileStatus, FALSE, FALSE, 4);
}
void prefs_profile_control(const char *id, const char *label, int kind, int row, int maxLength, double minimum, double maximum, double step) {
    GtkWidget *widget;
    if (kind == 4) {
        widget = gtk_dialog_add_button(GTK_DIALOG(profileDialog), label, g_str_equal(id, "save") ? GTK_RESPONSE_OK : GTK_RESPONSE_CANCEL);
        g_hash_table_insert(profileWidgets, g_strdup(id), widget);
        return;
    }
    if (kind == 2) {
        widget = gtk_entry_new();
        gtk_entry_set_max_length(GTK_ENTRY(widget), maxLength);
        if (g_str_equal(id, "name")) atk_object_set_description(gtk_widget_get_accessible(widget), "Leave blank to use the synthesizer and voice name");
    } else if (kind == 1) {
        widget = gtk_spin_button_new_with_range(minimum, maximum, step);
        gtk_spin_button_set_numeric(GTK_SPIN_BUTTON(widget), TRUE);
    } else {
        widget = gtk_combo_box_text_new();
        gtk_widget_set_can_focus(widget, FALSE);
        g_object_set_data_full(G_OBJECT(widget), "profile-label", g_strdup(label), g_free);
        g_signal_connect(widget, "changed", G_CALLBACK(profile_combo_changed), NULL);
    }
    GtkWidget *box = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 12);
    GtkWidget *caption = gtk_label_new(label);
    gtk_label_set_mnemonic_widget(GTK_LABEL(caption), widget);
    atk_object_set_name(gtk_widget_get_accessible(widget), label);
    gtk_widget_set_hexpand(widget, TRUE);
    gtk_box_pack_start(GTK_BOX(box), caption, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(box), widget, TRUE, TRUE, 0);
    gtk_grid_attach(GTK_GRID(profileGrid), box, 0, row, 1, 1);
    g_hash_table_insert(profileWidgets, g_strdup(id), widget);
    g_hash_table_insert(profileRows, g_strdup(id), box);
}
void prefs_profile_option(const char *id, const char *label) {
    gtk_combo_box_text_append_text(GTK_COMBO_BOX_TEXT(g_hash_table_lookup(profileWidgets, id)), label);
}
void prefs_profile_clear(const char *id) {
    gtk_combo_box_text_remove_all(GTK_COMBO_BOX_TEXT(g_hash_table_lookup(profileWidgets, id)));
}
void prefs_profile_set(const char *id, int kind, const char *text, double number, int selected, int hidden) {
    GtkWidget *widget = g_hash_table_lookup(profileWidgets, id);
    if (kind == 2) gtk_entry_set_text(GTK_ENTRY(widget), text);
    if (kind == 1) gtk_spin_button_set_value(GTK_SPIN_BUTTON(widget), number);
    if (kind == 5) gtk_combo_box_set_active(GTK_COMBO_BOX(widget), selected);
    GtkWidget *row = g_hash_table_lookup(profileRows, id);
    if (row) { gtk_widget_set_no_show_all(row, hidden); if (!hidden) gtk_widget_show_all(row); else gtk_widget_hide(row); }
}
const char *prefs_profile_text(const char *id) {
    return gtk_entry_get_text(GTK_ENTRY(g_hash_table_lookup(profileWidgets, id)));
}
double prefs_profile_number(const char *id) {
    GtkSpinButton *spin = GTK_SPIN_BUTTON(g_hash_table_lookup(profileWidgets, id));
    gtk_spin_button_update(spin);
    return gtk_spin_button_get_value(spin);
}
int prefs_profile_selected(const char *id) {
    return gtk_combo_box_get_active(GTK_COMBO_BOX(g_hash_table_lookup(profileWidgets, id)));
}
void prefs_profile_show(void) {
    gtk_widget_show_all(profileDialog);
    gtk_widget_grab_focus(g_hash_table_lookup(profileWidgets, "name"));
}
int prefs_profile_response(void) { int response = profileResponse; profileResponse = 0; return response; }
void prefs_profile_status(const char *message) {
    gtk_label_set_text(GTK_LABEL(profileStatus), message);
    atk_object_set_name(gtk_widget_get_accessible(profileStatus), message);
    gtk_widget_grab_focus(profileStatus);
}
void prefs_profile_close(void) {
    if (!profileDialog) return;
    gtk_widget_destroy(profileDialog);
    g_hash_table_destroy(profileWidgets);
    g_hash_table_destroy(profileRows);
    profileDialog = NULL;
    gtk_widget_grab_focus(profileAdd);
}
