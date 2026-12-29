/* Independent GTK3 drag source/target. Files and destination directory are
 * synthetic and owned by the surrounding Go test. */
#include <gtk/gtk.h>
static gchar *files[3];
static guint drops;
static void send_files(GtkWidget *widget, GdkDragContext *context, GtkSelectionData *data,
                       guint info, guint stamp, gpointer unused) {
    if (!gtk_selection_data_set_uris(data, files) ||
        !g_file_set_contents("requested", "1", 1, NULL)) g_error("fixture delivery");
}
static void receive_files(GtkWidget *widget, GdkDragContext *context, gint x, gint y,
                          GtkSelectionData *data, guint info, guint stamp, gpointer unused) {
    gchar **uris = gtk_selection_data_get_uris(data);
    if (!uris) g_error("expected URIs");
    gchar *value = g_strjoinv("\n", uris);
    gchar *file = g_strdup_printf("drop-%u", ++drops);
    if (!g_file_set_contents(file, value, -1, NULL)) g_error("fixture receipt");
    g_free(file);
    g_free(value);
    g_strfreev(uris);
}
static void end_drag(GtkWidget *widget, GdkDragContext *context, gpointer unused) {
    gtk_drag_source_unset(widget);
}
int main(int argc, char **argv) {
    if (argc != 3) return 2;
    gtk_init(&argc, &argv);
    files[0] = g_filename_to_uri(argv[1], NULL, NULL);
    files[1] = g_filename_to_uri(argv[2], NULL, NULL);
    if (!files[0] || !files[1]) return 3;
    GtkWidget *win = gtk_window_new(GTK_WINDOW_TOPLEVEL);
    gtk_window_set_default_size(GTK_WINDOW(win), 250, 240);
    gtk_window_set_title(GTK_WINDOW(win), "GTK file target");
    gtk_window_move(GTK_WINDOW(win), 10, 50);
    GtkWidget *panel = gtk_event_box_new();
    gtk_container_add(GTK_CONTAINER(panel), gtk_label_new("Drag fixture"));
    gtk_container_add(GTK_CONTAINER(win), panel);
    GtkTargetEntry formats[] = {{"text/uri-list", 0, 0}};
    gtk_drag_source_set(panel, GDK_BUTTON1_MASK, formats, 1, GDK_ACTION_COPY);
    gtk_drag_dest_set(panel, GTK_DEST_DEFAULT_ALL, formats, 1, GDK_ACTION_COPY);
    g_signal_connect(panel,"drag-data-get",G_CALLBACK(send_files),NULL);
    g_signal_connect(panel,"drag-end",G_CALLBACK(end_drag),NULL);
    g_signal_connect(panel,"drag-data-received",G_CALLBACK(receive_files),NULL);
    g_signal_connect(win,"destroy",G_CALLBACK(gtk_main_quit),NULL);
    gtk_widget_show_all(win);
    gtk_main();
    return 0;
}
