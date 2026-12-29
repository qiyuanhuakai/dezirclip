/* Independent native paste target. Only dzc-dev's private session supplies a
 * destination. Capture focus losses as well as final text so transient steals
 * cannot pass by simply returning focus after a paste. */
#include <gtk/gtk.h>
#include <gdk/gdkx.h>

static const char *destination;
static guint losses;

static void snapshot(GtkEntry *entry, gpointer unused) {
    gchar *value = g_strdup_printf("%u\n%s", losses, gtk_entry_get_text(entry));
    if (!g_file_set_contents(destination, value, -1, NULL)) g_error("fixture output");
    g_free(value);
}
static GdkFilterReturn focus_change(GdkXEvent *raw, GdkEvent *event, gpointer entry) {
    const XEvent *x = raw;
    // Grabbing a global hotkey issues NotifyGrab/NotifyUngrab without
    // transferring X input focus. Only count actual window focus changes.
    if (x->type == FocusOut && (x->xfocus.mode == NotifyNormal ||
        x->xfocus.mode == NotifyWhileGrabbed) && x->xfocus.detail != NotifyInferior) {
        ++losses;
        snapshot(GTK_ENTRY(entry), NULL);
    }
    return GDK_FILTER_CONTINUE;
}
int main(int argc, char **argv) {
    if (argc != 4) return 2;
    // The X11 test observes core FocusOut events, not XI2 generic events.
    g_setenv("GDK_CORE_DEVICE_EVENTS", "1", TRUE);
    gtk_init(&argc, &argv);
    destination = argv[2];
    GtkWidget *window = gtk_window_new(GTK_WINDOW_TOPLEVEL);
    GtkWidget *editor = gtk_entry_new();
    g_signal_connect(editor, "changed", G_CALLBACK(snapshot), NULL);

    g_signal_connect(window, "destroy", G_CALLBACK(gtk_main_quit), NULL);
    gtk_window_set_title(GTK_WINDOW(window), argv[1]);
    gtk_container_add(GTK_CONTAINER(window), editor);
    gtk_window_move(GTK_WINDOW(window), 16, atoi(argv[3]));
    atk_object_set_name(gtk_widget_get_accessible(editor), "Fixture focus editor");
    if (GDK_IS_X11_DISPLAY(gdk_display_get_default()))
        gdk_window_add_filter(NULL, focus_change, editor);
    gtk_widget_show_all(window);
    gtk_window_present(GTK_WINDOW(window));
    gtk_widget_grab_focus(editor);
    snapshot(GTK_ENTRY(editor), NULL);
    gtk_main();
    return 0;
}
