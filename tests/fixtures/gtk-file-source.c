/* GTK3 file drag origin, separate from the GTK4 process receiving the
 * offer. All paths are in the private headless compositor namespace. */
#include <gtk/gtk.h>

static const char *log_file;
static gchar *uri;
static guint pressed, started, delivered, hovering;

static void snapshot(void) {
    gchar *state = g_strdup_printf("%u %u %u %u\n", hovering, pressed, started, delivered);
    if (!g_file_set_contents(log_file, state, -1, NULL)) g_error("fixture state");
    g_free(state);
}
static gboolean motion(GtkWidget *widget, GdkEvent *event, gpointer unused) {
    ++hovering;
    snapshot();
    return FALSE;
}
static gboolean press(GtkWidget *widget, GdkEvent *event, gpointer unused) {
    ++pressed;
    snapshot();
    return FALSE;
}
static void begin_drag(GtkWidget *widget, GdkDragContext *ctx, gpointer unused) {
    ++started;
    snapshot();
}
static void offer(GtkWidget *widget, GdkDragContext *ctx, GtkSelectionData *data,
                  guint info, guint time, gpointer unused) {
    gchar *urls[] = {uri, NULL};
    if (gtk_selection_data_set_uris(data, urls)) {
        ++delivered;
        snapshot();
    }
}
int main(int argc, char **argv) {
    if (argc != 3) return 2;
    gtk_init(&argc, &argv);
    uri = g_filename_to_uri(argv[1], NULL, NULL);
    if (!uri) return 3;
    log_file = argv[2];
    GtkWidget *window = gtk_window_new(GTK_WINDOW_TOPLEVEL);
    gtk_window_set_title(GTK_WINDOW(window), "Fixture File Drag Source");
    gtk_window_set_decorated(GTK_WINDOW(window), FALSE);
    gtk_window_set_default_size(GTK_WINDOW(window), 208, 96);
    gtk_window_set_resizable(GTK_WINDOW(window), FALSE);
    GtkWidget *button = gtk_button_new_with_label("Drag file");
    GtkTargetEntry types[] = {{"text/uri-list", 0, 0}};
    gtk_widget_add_events(button, GDK_POINTER_MOTION_MASK | GDK_BUTTON_PRESS_MASK);
    gtk_drag_source_set(button, GDK_BUTTON1_MASK, types, 1, GDK_ACTION_COPY);
    g_signal_connect(button, "motion-notify-event", G_CALLBACK(motion), NULL);
    g_signal_connect(button, "button-press-event", G_CALLBACK(press), NULL);
    g_signal_connect(button, "drag-begin", G_CALLBACK(begin_drag), NULL);
    g_signal_connect(button, "drag-data-get", G_CALLBACK(offer), NULL);
    gtk_container_add(GTK_CONTAINER(window), button);
    gtk_widget_show_all(window);
    snapshot();
    gtk_main();
    g_free(uri);
    return 0;
}
