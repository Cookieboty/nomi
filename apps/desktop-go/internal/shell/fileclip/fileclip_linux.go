//go:build linux && cgo

package fileclip

/*
#cgo pkg-config: gtk+-3.0
#include <gtk/gtk.h>
#include <stdlib.h>
#include <string.h>

typedef struct {
	char *gnome_copied;
	char *uri_list;
	char *plain_text;
} NomiClipPayload;

static void nomi_clip_free_payload(NomiClipPayload *p) {
	if (!p) return;
	free(p->gnome_copied);
	free(p->uri_list);
	free(p->plain_text);
	free(p);
}

static void nomi_clip_get_cb(GtkClipboard *clipboard, GtkSelectionData *selection,
                             guint info, gpointer user_data) {
	(void)clipboard;
	NomiClipPayload *p = (NomiClipPayload *)user_data;
	if (!p) return;
	if (info == 1 && p->gnome_copied) {
		GdkAtom atom = gdk_atom_intern("x-special/gnome-copied-files", FALSE);
		gtk_selection_data_set(selection, atom, 8,
			(const guchar *)p->gnome_copied, (gint)strlen(p->gnome_copied));
	} else if (info == 2 && p->uri_list) {
		GdkAtom atom = gdk_atom_intern("text/uri-list", FALSE);
		gtk_selection_data_set(selection, atom, 8,
			(const guchar *)p->uri_list, (gint)strlen(p->uri_list));
	} else if (info == 3 && p->plain_text) {
		gtk_selection_data_set_text(selection, p->plain_text, -1);
	}
}

static void nomi_clip_clear_cb(GtkClipboard *clipboard, gpointer user_data) {
	(void)clipboard;
	nomi_clip_free_payload((NomiClipPayload *)user_data);
}

static int nomi_clip_apply_on_main(NomiClipPayload *payload) {
	GdkDisplay *display = gdk_display_get_default();
	if (!display) {
		nomi_clip_free_payload(payload);
		return 0;
	}
	GtkClipboard *cb = gtk_clipboard_get(GDK_SELECTION_CLIPBOARD);
	if (!cb) {
		nomi_clip_free_payload(payload);
		return 0;
	}
	GtkTargetEntry targets[3] = {
		{ (gchar *)"x-special/gnome-copied-files", 0, 1 },
		{ (gchar *)"text/uri-list", 0, 2 },
		{ (gchar *)"UTF8_STRING", 0, 3 },
	};
	gboolean ok = gtk_clipboard_set_with_data(
		cb, targets, 3, nomi_clip_get_cb, nomi_clip_clear_cb, payload);
	if (!ok) {
		nomi_clip_free_payload(payload);
		return 0;
	}
	return 1;
}

typedef struct {
	NomiClipPayload *payload;
	GMutex mu;
	GCond cond;
	int done;
	int ok;
} NomiClipSyncCall;

static gboolean nomi_clip_idle_cb(gpointer data) {
	NomiClipSyncCall *call = (NomiClipSyncCall *)data;
	int ok = nomi_clip_apply_on_main(call->payload);
	g_mutex_lock(&call->mu);
	call->ok = ok;
	call->done = 1;
	g_cond_signal(&call->cond);
	g_mutex_unlock(&call->mu);
	return G_SOURCE_REMOVE;
}

static int nomi_gtk_set_files(const char *gnome_copied, const char *uri_list, const char *plain_text) {
	if (!gdk_display_get_default()) {
		return 0;
	}
	NomiClipPayload *p = (NomiClipPayload *)calloc(1, sizeof(NomiClipPayload));
	if (!p) return 0;
	p->gnome_copied = strdup(gnome_copied ? gnome_copied : "");
	p->uri_list = strdup(uri_list ? uri_list : "");
	p->plain_text = strdup(plain_text ? plain_text : "");
	if (!p->gnome_copied || !p->uri_list || !p->plain_text) {
		nomi_clip_free_payload(p);
		return 0;
	}
	if (g_main_context_is_owner(g_main_context_default())) {
		return nomi_clip_apply_on_main(p);
	}
	NomiClipSyncCall call;
	memset(&call, 0, sizeof(call));
	call.payload = p;
	g_mutex_init(&call.mu);
	g_cond_init(&call.cond);
	g_idle_add(nomi_clip_idle_cb, &call);
	g_mutex_lock(&call.mu);
	while (!call.done) {
		g_cond_wait(&call.cond, &call.mu);
	}
	int ok = call.ok;
	g_mutex_unlock(&call.mu);
	g_cond_clear(&call.cond);
	g_mutex_clear(&call.mu);
	return ok;
}
*/
import "C"

import (
	"errors"
	"strings"
	"unsafe"
)

func supported() bool { return true }

func set(paths []string, cut bool) error {
	gnome := BuildGnomeCopiedFiles(paths, cut)
	uriList := BuildURIList(paths)
	if gnome == "" || uriList == "" {
		return errors.New("fileclip: no valid paths")
	}
	plain := strings.Join(paths, "\n")

	cGnome := C.CString(gnome)
	cURI := C.CString(uriList)
	cPlain := C.CString(plain)
	defer C.free(unsafe.Pointer(cGnome))
	defer C.free(unsafe.Pointer(cURI))
	defer C.free(unsafe.Pointer(cPlain))

	if C.nomi_gtk_set_files(cGnome, cURI, cPlain) == 0 {
		return errors.New("fileclip: gtk clipboard unavailable")
	}
	return nil
}
