// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
#include "native_internal.h"

static GtkListStore *tentacleStore;
static gboolean updating;

static void name_toggle_cell(int row) {
    AtkObject *accessible = gtk_widget_get_accessible(prefs_widget("tentaclesTree"));
    if (!ATK_IS_TABLE(accessible)) return;
    AtkObject *cell = atk_table_ref_at(ATK_TABLE(accessible), row, 0);
    if (!cell) return;
    GtkTreeIter iter;
    gboolean enabled = FALSE;
    gtk_tree_model_iter_nth_child(GTK_TREE_MODEL(tentacleStore), &iter, NULL, row);
    gtk_tree_model_get(GTK_TREE_MODEL(tentacleStore), &iter, 0, &enabled, -1);
    const char *name = enabled ? "checked" : "unchecked";
    if (g_strcmp0(atk_object_get_name(cell), name) != 0) atk_object_set_name(cell, name);
    g_object_unref(cell);
}
static void name_toggle_cells(void) {
    int rows = gtk_tree_model_iter_n_children(GTK_TREE_MODEL(tentacleStore), NULL);
    for (int row = 0; row < rows; row++) name_toggle_cell(row);
}
static void tentacle_selected(GtkTreeSelection *selection, gpointer data) {
    (void)selection; (void)data;
    if (!updating) prefs_set_action(PREFS_TENTACLE_SELECT);
}
static void tentacle_clicked(GtkButton *button, gpointer data) {
    (void)button;
    prefs_set_action(GPOINTER_TO_INT(data));
}
static void tentacle_toggled(GtkCellRendererToggle *renderer, gchar *pathString, gpointer data) {
    (void)renderer; (void)data;
    if (updating) return;
    GtkTreePath *path = gtk_tree_path_new_from_string(pathString);
    gtk_tree_view_set_cursor(GTK_TREE_VIEW(prefs_widget("tentaclesTree")), path, NULL, FALSE);
    gtk_tree_path_free(path);
    // The accepted backend snapshot owns the check state; never check
    // optimistically before persistence or after an operation has failed.
    prefs_set_action(PREFS_TENTACLE_TOGGLE);
}
static gboolean tentacle_key(GtkWidget *widget, GdkEventKey *event, gpointer data) {
    (void)widget; (void)data;
    if (event->keyval != GDK_KEY_space && event->keyval != GDK_KEY_KP_Space) return FALSE;
    prefs_set_action(PREFS_TENTACLE_TOGGLE);
    return TRUE;
}
static void repository_switched(GtkNotebook *notebook, GtkWidget *page, guint index, gpointer data) {
    (void)notebook; (void)index; (void)data;
    GtkWidget *scroll = prefs_widget("tentacleTableScroll");
    GtkWidget *parent = gtk_widget_get_parent(scroll);
    if (parent != page) {
        g_object_ref(scroll);
        gtk_container_remove(GTK_CONTAINER(parent), scroll);
        gtk_container_add(GTK_CONTAINER(page), scroll);
        g_object_unref(scroll);
    }
    if (!updating) prefs_set_action(PREFS_TENTACLE_REPOSITORY_SELECT);
}
static void automatic_checks_toggled(GtkToggleButton *button, gpointer data) {
    (void)button; (void)data;
    if (!updating) prefs_set_action(PREFS_TENTACLE_AUTOMATIC_CHECKS);
}
void prefs_init_tentacles(void) {
    updating = FALSE;
    tentacleStore = gtk_list_store_new(7, G_TYPE_BOOLEAN, G_TYPE_STRING, G_TYPE_STRING, G_TYPE_STRING, G_TYPE_STRING, G_TYPE_STRING, G_TYPE_STRING);
    GtkTreeView *tree = GTK_TREE_VIEW(prefs_widget("tentaclesTree"));
    gtk_tree_view_set_model(tree, GTK_TREE_MODEL(tentacleStore));
    GtkCellRenderer *toggle = gtk_cell_renderer_toggle_new();
    g_signal_connect(toggle, "toggled", G_CALLBACK(tentacle_toggled), NULL);
    gtk_tree_view_append_column(tree, gtk_tree_view_column_new_with_attributes("Enabled", toggle, "active", 0, NULL));
    const char *titles[] = {"Name", "Status", "Version", "Repository", "Details", "Shortcuts"};
    for (unsigned i = 0; i < G_N_ELEMENTS(titles); i++) {
        GtkCellRenderer *renderer = gtk_cell_renderer_text_new();
        gtk_tree_view_append_column(tree, gtk_tree_view_column_new_with_attributes(titles[i], renderer, "text", i + 1, NULL));
    }
    gtk_tree_selection_set_mode(gtk_tree_view_get_selection(tree), GTK_SELECTION_SINGLE);
    g_signal_connect(gtk_tree_view_get_selection(tree), "changed", G_CALLBACK(tentacle_selected), NULL);
    g_signal_connect(tree, "key-press-event", G_CALLBACK(tentacle_key), NULL);
    g_signal_connect(prefs_widget("tentacleRepositories"), "switch-page", G_CALLBACK(repository_switched), NULL);
    const struct { const char *id; int action; } buttons[] = {
        {"tentacleNew", PREFS_TENTACLE_REPOSITORY_ADD},
        {"tentacleInstallFile", PREFS_TENTACLE_INSTALL_FILE},
        {"tentacleRetry", PREFS_TENTACLE_RETRY},
        {"tentacleRemove", PREFS_TENTACLE_REMOVE},
        {"tentacleCheckUpdates", PREFS_TENTACLE_CHECK_UPDATES},
        {"tentacleRepositoryRemove", PREFS_TENTACLE_REPOSITORY_REMOVE},
        {"tentacleInstall", PREFS_TENTACLE_INSTALL},
        {"tentacleUpdateAll", PREFS_TENTACLE_UPDATE_ALL},
        {"tentacleSettings", PREFS_TENTACLE_SETTINGS},
    };
    for (unsigned i = 0; i < G_N_ELEMENTS(buttons); i++)
        g_signal_connect(prefs_widget(buttons[i].id), "clicked", G_CALLBACK(tentacle_clicked), GINT_TO_POINTER(buttons[i].action));
    g_signal_connect(prefs_widget("tentacleAutomaticChecks"), "toggled", G_CALLBACK(automatic_checks_toggled), NULL);
    atk_object_set_name(gtk_widget_get_accessible(GTK_WIDGET(tree)), "Tentacles");
    atk_object_set_name(gtk_widget_get_accessible(prefs_widget("tentacleRepositories")), "Tentacle repositories");
    g_object_unref(tentacleStore); // Owned by the tree.
}
void prefs_tentacles_clear(void) {
    updating = TRUE;
    gtk_list_store_clear(tentacleStore);
}
void prefs_tentacle_append(int enabled, const char *name, const char *state, const char *version, const char *repository, const char *message, const char *shortcuts) {
    GtkTreeIter iter;
    gtk_list_store_append(tentacleStore, &iter);
    gtk_list_store_set(tentacleStore, &iter, 0, enabled != 0, 1, name, 2, state, 3, version, 4, repository, 5, message, 6, shortcuts, -1);
}
// Updates a row in place, so a status change keeps the cursor and selection.
void prefs_tentacle_set_row(int row, int enabled, const char *name, const char *state, const char *version, const char *repository, const char *message, const char *shortcuts) {
    GtkTreeIter iter;
    if (!gtk_tree_model_iter_nth_child(GTK_TREE_MODEL(tentacleStore), &iter, NULL, row)) return;
    updating = TRUE;
    gtk_list_store_set(tentacleStore, &iter, 0, enabled != 0, 1, name, 2, state, 3, version, 4, repository, 5, message, 6, shortcuts, -1);
    name_toggle_cell(row);
    updating = FALSE;
}
int prefs_tentacle_rows(void) {
    return gtk_tree_model_iter_n_children(GTK_TREE_MODEL(tentacleStore), NULL);
}
int prefs_tentacle_selected(void) {
    GtkTreeModel *model;
    GtkTreeIter iter;
    GtkTreeView *tree = GTK_TREE_VIEW(prefs_widget("tentaclesTree"));
    if (!gtk_tree_selection_get_selected(gtk_tree_view_get_selection(tree), &model, &iter)) return -1;
    GtkTreePath *path = gtk_tree_model_get_path(model, &iter);
    int row = gtk_tree_path_get_indices(path)[0];
    gtk_tree_path_free(path);
    return row;
}
void prefs_tentacle_select(int row) {
    updating = TRUE;
    GtkTreeView *tree = GTK_TREE_VIEW(prefs_widget("tentaclesTree"));
    gtk_tree_selection_unselect_all(gtk_tree_view_get_selection(tree));
    if (row >= 0) {
        GtkTreePath *path = gtk_tree_path_new_from_indices(row, -1);
        if (gtk_widget_has_focus(GTK_WIDGET(tree))) gtk_tree_view_set_cursor(tree, path, NULL, FALSE);
        else gtk_tree_selection_select_path(gtk_tree_view_get_selection(tree), path);
        gtk_tree_path_free(path);
    }
    name_toggle_cells();
    updating = FALSE;
}
void prefs_tentacle_controls(int available, int installed, int failed, int repository, const char *installLabel, int installSensitive, int updateAll, int automatic) {
    gtk_widget_set_sensitive(prefs_widget("tentacleNew"), available);
    gtk_widget_set_sensitive(prefs_widget("tentacleInstallFile"), available);
    gtk_widget_set_sensitive(prefs_widget("tentacleRetry"), available && installed && failed);
    gtk_widget_set_sensitive(prefs_widget("tentacleSettings"), available && installed);
    gtk_widget_set_sensitive(prefs_widget("tentacleRemove"), available && installed);
    GtkWidget *install = prefs_widget("tentacleInstall");
    if (g_strcmp0(gtk_button_get_label(GTK_BUTTON(install)), installLabel) != 0) gtk_button_set_label(GTK_BUTTON(install), installLabel);
    gtk_widget_set_sensitive(install, available && installSensitive && prefs_tentacle_selected() >= 0);
    gtk_widget_set_sensitive(prefs_widget("tentacleUpdateAll"), available && updateAll);
    gtk_widget_set_sensitive(prefs_widget("tentacleCheckUpdates"), available);
    gtk_widget_set_sensitive(prefs_widget("tentacleRepositoryRemove"), available && repository);
    GtkToggleButton *check = GTK_TOGGLE_BUTTON(prefs_widget("tentacleAutomaticChecks"));
    gtk_widget_set_sensitive(GTK_WIDGET(check), available);
    if (gtk_toggle_button_get_active(check) != (automatic != 0)) {
        updating = TRUE;
        gtk_toggle_button_set_active(check, automatic != 0);
        updating = FALSE;
    }
}
int prefs_tentacle_confirm(const char *message, const char *label, const char *title) {
    GtkWidget *dialog = gtk_message_dialog_new(GTK_WINDOW(prefs_widget("window")),
        GTK_DIALOG_MODAL | GTK_DIALOG_DESTROY_WITH_PARENT, GTK_MESSAGE_QUESTION,
        GTK_BUTTONS_NONE, "%s", message);
    gtk_window_set_title(GTK_WINDOW(dialog), title);
    gtk_dialog_add_button(GTK_DIALOG(dialog), "Cancel", GTK_RESPONSE_CANCEL);
    gtk_dialog_add_button(GTK_DIALOG(dialog), label, GTK_RESPONSE_ACCEPT);
    gtk_dialog_set_default_response(GTK_DIALOG(dialog), GTK_RESPONSE_CANCEL);
    int response = gtk_dialog_run(GTK_DIALOG(dialog));
    gtk_widget_destroy(dialog);
    return response == GTK_RESPONSE_ACCEPT;
}
// Returns a newly allocated path for g_free, or NULL when cancelled.
char *prefs_tentacle_choose_file(void) {
    GtkWidget *dialog = gtk_file_chooser_dialog_new("Install tentacle from file",
        GTK_WINDOW(prefs_widget("window")), GTK_FILE_CHOOSER_ACTION_OPEN,
        "Cancel", GTK_RESPONSE_CANCEL, "Open", GTK_RESPONSE_ACCEPT, NULL);
    GtkFileChooser *chooser = GTK_FILE_CHOOSER(dialog);
    gtk_file_chooser_set_local_only(chooser, TRUE);
    gtk_file_chooser_set_select_multiple(chooser, FALSE);
    GtkFileFilter *filter = gtk_file_filter_new();
    gtk_file_filter_set_name(filter, "Tentacle packages (.tar.gz, .tgz)");
    const char *patterns[] = {"*.tar.gz", "*.tgz", "*.TAR.GZ", "*.TGZ"};
    for (unsigned i = 0; i < G_N_ELEMENTS(patterns); i++) gtk_file_filter_add_pattern(filter, patterns[i]);
    gtk_file_chooser_add_filter(chooser, filter);
    gtk_dialog_set_default_response(GTK_DIALOG(dialog), GTK_RESPONSE_ACCEPT);
    char *filename = NULL;
    if (gtk_dialog_run(GTK_DIALOG(dialog)) == GTK_RESPONSE_ACCEPT) filename = gtk_file_chooser_get_filename(chooser);
    gtk_widget_destroy(dialog);
    return filename;
}
// Asks for a repository URL in a small modal dialog. The dialog closes
// before the caller sends any request, so the Preferences loop never waits
// for the reader while it is open. Returns a newly allocated string for
// g_free, or NULL when cancelled. Focus returns to Add repository.
char *prefs_tentacle_repository_url(const char *title, const char *label, const char *name, const char *add, const char *cancel, const char *initial) {
    GtkWidget *dialog = gtk_dialog_new_with_buttons(title, GTK_WINDOW(prefs_widget("window")),
        GTK_DIALOG_MODAL | GTK_DIALOG_DESTROY_WITH_PARENT,
        cancel, GTK_RESPONSE_CANCEL, add, GTK_RESPONSE_ACCEPT, NULL);
    gtk_window_set_default_size(GTK_WINDOW(dialog), 480, -1);
    GtkWidget *content = gtk_dialog_get_content_area(GTK_DIALOG(dialog));
    gtk_container_set_border_width(GTK_CONTAINER(content), 12);
    gtk_box_set_spacing(GTK_BOX(content), 6);
    GtkWidget *caption = gtk_label_new_with_mnemonic(label);
    gtk_label_set_xalign(GTK_LABEL(caption), 0);
    GtkWidget *entry = gtk_entry_new();
    gtk_label_set_mnemonic_widget(GTK_LABEL(caption), entry);
    gtk_entry_set_text(GTK_ENTRY(entry), initial ? initial : "");
    gtk_entry_set_activates_default(GTK_ENTRY(entry), TRUE);
    gtk_widget_set_hexpand(entry, TRUE);
    gtk_box_pack_start(GTK_BOX(content), caption, FALSE, FALSE, 0);
    gtk_box_pack_start(GTK_BOX(content), entry, FALSE, FALSE, 0);
    atk_object_set_name(gtk_widget_get_accessible(dialog), title);
    atk_object_set_name(gtk_widget_get_accessible(entry), name);
    gtk_dialog_set_default_response(GTK_DIALOG(dialog), GTK_RESPONSE_ACCEPT);
    gtk_widget_show_all(dialog);
    gtk_widget_grab_focus(entry);
    char *text = NULL;
    if (gtk_dialog_run(GTK_DIALOG(dialog)) == GTK_RESPONSE_ACCEPT) text = g_strdup(gtk_entry_get_text(GTK_ENTRY(entry)));
    gtk_widget_destroy(dialog);
    gtk_widget_grab_focus(prefs_widget("tentacleNew"));
    return text;
}
void prefs_tentacle_repositories_clear(void) {
    updating = TRUE;
    GtkNotebook *notebook = GTK_NOTEBOOK(prefs_widget("tentacleRepositories"));
    gtk_notebook_set_current_page(notebook, 0);
    while (gtk_notebook_get_n_pages(notebook) > 1) gtk_notebook_remove_page(notebook, -1);
    updating = FALSE;
}
void prefs_tentacle_repository_append(const char *label) {
    updating = TRUE;
    GtkWidget *page = gtk_box_new(GTK_ORIENTATION_VERTICAL, 0);
    gtk_notebook_append_page(GTK_NOTEBOOK(prefs_widget("tentacleRepositories")), page, gtk_label_new(label));
    gtk_widget_show_all(page);
    updating = FALSE;
}
int prefs_tentacle_repository_selected(void) {
    return gtk_notebook_get_current_page(GTK_NOTEBOOK(prefs_widget("tentacleRepositories")));
}
void prefs_tentacle_repository_select(int page) {
    updating = TRUE;
    gtk_notebook_set_current_page(GTK_NOTEBOOK(prefs_widget("tentacleRepositories")), page);
    updating = FALSE;
}
void prefs_tentacle_repository_label(int page, const char *label) {
    GtkNotebook *notebook = GTK_NOTEBOOK(prefs_widget("tentacleRepositories"));
    GtkWidget *child = gtk_notebook_get_nth_page(notebook, page);
    if (child && g_strcmp0(gtk_notebook_get_tab_label_text(notebook, child), label) != 0) gtk_notebook_set_tab_label_text(notebook, child, label);
}
void prefs_tentacle_show_page(void) {
    GtkNotebook *notebook = GTK_NOTEBOOK(prefs_widget("notebook"));
    int page = gtk_notebook_page_num(notebook, prefs_widget("tentacles_page"));
    if (page >= 0) gtk_notebook_set_current_page(notebook, page);
}

int prefs_tentacle_page_visible(void) {
    GtkNotebook *notebook = GTK_NOTEBOOK(prefs_widget("notebook"));
    return gtk_notebook_get_nth_page(notebook, gtk_notebook_get_current_page(notebook)) == prefs_widget("tentacles_page");
}
