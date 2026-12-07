//go:build linux && cgo

package filedrag

/*
#cgo pkg-config: gtk+-3.0
#include <gtk/gtk.h>
#include <stdlib.h>
#include <string.h>

typedef struct {
	void *win;
	gchar **uris;
	char *gnome_copied;
	gulong get_handler;
	gulong end_handler;
} NomiDragPayload;

static void nomi_drag_free_payload(NomiDragPayload *p) {
	if (!p) return;
	if (p->uris) g_strfreev(p->uris);
	free(p->gnome_copied);
	free(p);
}

static void nomi_drag_data_get_cb(GtkWidget *widget, GdkDragContext *context,
                                  GtkSelectionData *data, guint info,
                                  guint time, gpointer user_data) {
	(void)widget;
	(void)context;
	(void)time;
	NomiDragPayload *p = (NomiDragPayload *)user_data;
	if (!p) return;
	if (info == 1 && p->uris) {
		gtk_selection_data_set_uris(data, p->uris);
	} else if (info == 2 && p->gnome_copied) {
		GdkAtom atom = gdk_atom_intern("x-special/gnome-copied-files", FALSE);
		gtk_selection_data_set(data, atom, 8,
			(const guchar *)p->gnome_copied, (gint)strlen(p->gnome_copied));
	}
}

static void nomi_drag_end_cb(GtkWidget *widget, GdkDragContext *context, gpointer user_data) {
	(void)context;
	NomiDragPayload *p = (NomiDragPayload *)user_data;
	if (!p) return;
	if (widget) {
		if (p->get_handler) g_signal_handler_disconnect(widget, p->get_handler);
		if (p->end_handler) g_signal_handler_disconnect(widget, p->end_handler);
	}
	nomi_drag_free_payload(p);
}

static GtkWidget *nomi_pick_widget(void *win) {
	if (win != NULL) {
		return GTK_WIDGET(win);
	}
	GList *tops = gtk_window_list_toplevels();
	GtkWidget *picked = NULL;
	for (GList *it = tops; it != NULL; it = it->next) {
		GtkWindow *w = GTK_WINDOW(it->data);
		if (gtk_window_is_active(w)) {
			picked = GTK_WIDGET(w);
			break;
		}
		if (!picked && gtk_widget_get_visible(GTK_WIDGET(w))) {
			picked = GTK_WIDGET(w);
		}
	}
	g_list_free(tops);
	return picked;
}

static gboolean nomi_drag_begin_idle(gpointer user_data) {
	NomiDragPayload *p = (NomiDragPayload *)user_data;
	GtkWidget *widget = nomi_pick_widget(p->win);
	if (!widget || !gtk_widget_get_realized(widget)) {
		nomi_drag_free_payload(p);
		return G_SOURCE_REMOVE;
	}
	GdkWindow *gdk_win = gtk_widget_get_window(widget);
	GdkDisplay *display = gdk_win ? gdk_window_get_display(gdk_win) : gdk_display_get_default();
	GdkSeat *seat = display ? gdk_display_get_default_seat(display) : NULL;
	GdkDevice *pointer = seat ? gdk_seat_get_pointer(seat) : NULL;
	if (!gdk_win || !pointer) {
		nomi_drag_free_payload(p);
		return G_SOURCE_REMOVE;
	}

	gint px = 0, py = 0;
	GdkModifierType mask = 0;
	gdk_window_get_device_position(gdk_win, pointer, &px, &py, &mask);
	// 鼠标左键已松开时不启动幽灵拖拽
	if ((mask & GDK_BUTTON1_MASK) == 0) {
		nomi_drag_free_payload(p);
		return G_SOURCE_REMOVE;
	}

	GtkTargetEntry entries[2] = {
		{ (gchar *)"text/uri-list", 0, 1 },
		{ (gchar *)"x-special/gnome-copied-files", 0, 2 },
	};
	GtkTargetList *targets = gtk_target_list_new(entries, 2);
	if (!targets) {
		nomi_drag_free_payload(p);
		return G_SOURCE_REMOVE;
	}

	p->get_handler = g_signal_connect(widget, "drag-data-get", G_CALLBACK(nomi_drag_data_get_cb), p);
	p->end_handler = g_signal_connect(widget, "drag-end", G_CALLBACK(nomi_drag_end_cb), p);

	GdkEvent *cur = gtk_get_current_event();
	GdkEvent *ev = cur;
	gboolean own_ev = FALSE;
	if (!ev || (ev->type != GDK_BUTTON_PRESS && ev->type != GDK_MOTION_NOTIFY)) {
		ev = gdk_event_new(GDK_BUTTON_PRESS);
		ev->button.window = (GdkWindow *)g_object_ref(gdk_win);
		ev->button.send_event = TRUE;
		ev->button.time = GDK_CURRENT_TIME;
		ev->button.x = (gdouble)px;
		ev->button.y = (gdouble)py;
		ev->button.state = mask;
		ev->button.button = 1;
		gdk_event_set_device(ev, pointer);
		own_ev = TRUE;
	}

	GdkDragContext *ctx = gtk_drag_begin_with_coordinates(
		widget, targets, GDK_ACTION_COPY, 1, ev, -1, -1);

	if (own_ev) {
		gdk_event_free(ev);
	}
	if (cur) {
		gdk_event_free(cur);
	}
	gtk_target_list_unref(targets);

	if (!ctx) {
		if (p->get_handler) g_signal_handler_disconnect(widget, p->get_handler);
		if (p->end_handler) g_signal_handler_disconnect(widget, p->end_handler);
		nomi_drag_free_payload(p);
	}
	return G_SOURCE_REMOVE;
}

static int nomi_gtk_begin_file_drag(void *win, char **uris, int n, const char *gnome_copied) {
	if (!gdk_display_get_default() || n <= 0) {
		return 0;
	}
	NomiDragPayload *p = (NomiDragPayload *)calloc(1, sizeof(NomiDragPayload));
	if (!p) return 0;
	p->uris = (gchar **)calloc((size_t)(n + 1), sizeof(gchar *));
	if (!p->uris) {
		free(p);
		return 0;
	}
	for (int i = 0; i < n; i++) {
		p->uris[i] = g_strdup(uris[i]);
	}
	p->win = win;
	p->gnome_copied = strdup(gnome_copied ? gnome_copied : "");
	if (!p->gnome_copied) {
		nomi_drag_free_payload(p);
		return 0;
	}
	g_idle_add(nomi_drag_begin_idle, p);
	return 1;
}
*/
import "C"

import (
	"errors"
	"unsafe"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell/fileclip"
)

func supported() bool { return true }

func begin(win unsafe.Pointer, paths []string) error {
	uris := fileclip.BuildFileURIs(paths)
	if len(uris) == 0 {
		return errors.New("filedrag: no valid files")
	}
	gnome := fileclip.BuildGnomeCopiedFiles(paths, false)
	cUris := make([]*C.char, len(uris))
	for i, u := range uris {
		cUris[i] = C.CString(u)
	}
	defer func() {
		for _, p := range cUris {
			if p != nil {
				C.free(unsafe.Pointer(p))
			}
		}
	}()
	cGnome := C.CString(gnome)
	defer C.free(unsafe.Pointer(cGnome))

	if C.nomi_gtk_begin_file_drag(win, &cUris[0], C.int(len(cUris)), cGnome) == 0 {
		return errors.New("filedrag: gtk display unavailable")
	}
	return nil
}
