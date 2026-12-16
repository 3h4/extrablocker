package main

/*
#cgo pkg-config: gtk+-3.0
#include <gtk/gtk.h>

typedef struct { int width, height; gboolean fixed; } fit;

static gboolean fitNow(gpointer data) {
	fit *f = data;
	GList *all = gtk_window_list_toplevels();
	for (GList *l = all; l; l = l->next) {
		if (!GTK_IS_WINDOW(l->data) || gtk_window_get_window_type(l->data) != GTK_WINDOW_TOPLEVEL) continue;
		GtkWidget *content = gtk_bin_get_child(GTK_BIN(l->data));
		if (!content) continue;
		// A window that cannot be resized is as large as its content asks for, but never
		// smaller than the size it started with or the limits from Wails, so those go first.
		if (f->fixed) {
			gtk_window_set_geometry_hints(l->data, NULL, NULL, 0);
			gtk_window_set_default_size(l->data, f->width, f->height);
			gtk_window_resize(l->data, f->width, f->height);
		}
		gtk_widget_set_size_request(content, f->fixed ? f->width : -1, f->fixed ? f->height : -1);
		gtk_window_set_resizable(l->data, !f->fixed);
		if (!f->fixed) gtk_window_resize(l->data, f->width, f->height);
		break;
	}
	g_list_free(all);
	g_free(f);
	return G_SOURCE_REMOVE;
}

static void fitWindow(int width, int height, gboolean fixed) {
	fit *f = g_new(fit, 1);
	f->width = width; f->height = height; f->fixed = fixed;
	g_idle_add(fitNow, f);
}
*/
import "C"

import (
	"context"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Wails changes a window's size and its limits at different moments on Linux, so one
// with limits does not follow the wizard's steps. GTK does it in one go here.

// fixWindow gives the window this size, which the person cannot change.
func fixWindow(_ context.Context, width, height int) {
	C.fitWindow(C.int(width), C.int(height), C.TRUE)
}

// freeWindow gives the window this size to start from.
func freeWindow(ctx context.Context, width, height, minWidth, minHeight int) {
	C.fitWindow(C.int(width), C.int(height), C.FALSE)
	wruntime.WindowSetMinSize(ctx, minWidth, minHeight)
}
