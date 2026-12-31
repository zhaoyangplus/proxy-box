//go:build linux && cgo && !webonly && !gio

package desktop

/*
#cgo pkg-config: gtk+-3.0 webkit2gtk-4.1 gdk-pixbuf-2.0
#include <gtk/gtk.h>
#include <gdk-pixbuf/gdk-pixbuf.h>
#include <webkit2/webkit2.h>
#include <stdlib.h>
#include <string.h>

extern void pbDesktopDrain(void);
extern int pbDesktopHideOnClose(void);

static GtkWidget *gWindow;
static WebKitWebView *gView;
static int gReady;
static GThread *gUI;
static GtkFileChooserNative *gChooser;
static GtkFileFilter *gFilter;

static gboolean pb_desktop_idle(gpointer data);
static gboolean pb_desktop_quit_idle(gpointer data);

static gboolean pb_on_delete(GtkWidget *w, GdkEvent *event, gpointer data) {
	if (!pbDesktopHideOnClose()) return FALSE;
	gtk_widget_hide(w);
	return TRUE;
}

static void pb_on_destroy(GtkWidget *w, gpointer data) {
	(void)data;
	if (gWindow == w) {
		gWindow = NULL;
		gView = NULL;
	}
	gtk_main_quit();
}

int pb_desktop_on_ui(void) {
	return gUI != NULL && gUI == g_thread_self();
}

void pb_desktop_wake(void) {
	g_idle_add((GSourceFunc)pb_desktop_idle, NULL);
}

static gboolean pb_desktop_idle(gpointer data) {
	(void)data;
	pbDesktopDrain();
	return G_SOURCE_REMOVE;
}

int pb_desktop_open(const char *title, int width, int height, const char *data_dir) {
	if (!gtk_init_check(NULL, NULL)) return 0;
	gUI = g_thread_self();
	gWindow = gtk_window_new(GTK_WINDOW_TOPLEVEL);
	if (!gWindow) return 0;
	gtk_window_set_title(GTK_WINDOW(gWindow), (title && title[0]) ? title : "Proxy Box");
	if (width < 1) width = 1180;
	if (height < 1) height = 780;
	gtk_window_set_default_size(GTK_WINDOW(gWindow), width, height);
	WebKitWebContext *ctx = NULL;
	if (data_dir && data_dir[0]) {
		WebKitWebsiteDataManager *mgr = webkit_website_data_manager_new(
			"base-data-directory", data_dir,
			"base-cache-directory", data_dir,
			NULL);
		if (mgr) {
			ctx = webkit_web_context_new_with_website_data_manager(mgr);
			g_object_unref(mgr);
		}
	}
	if (ctx) {
		gView = WEBKIT_WEB_VIEW(webkit_web_view_new_with_context(ctx));
		g_object_unref(ctx);
	} else {
		gView = WEBKIT_WEB_VIEW(webkit_web_view_new());
	}
	if (!gView) {
		gtk_widget_destroy(gWindow);
		gWindow = NULL;
		return 0;
	}
	gtk_container_add(GTK_CONTAINER(gWindow), GTK_WIDGET(gView));
	g_signal_connect(gWindow, "delete-event", G_CALLBACK(pb_on_delete), NULL);
	g_signal_connect(gWindow, "destroy", G_CALLBACK(pb_on_destroy), NULL);
	gtk_widget_show_all(gWindow);
	gReady = 1;
	return 1;
}

void pb_desktop_set_icon_png(const unsigned char *data, int n) {
	if (!gWindow || !data || n <= 0) return;
	GError *err = NULL;
	GdkPixbufLoader *loader = gdk_pixbuf_loader_new();
	if (!loader) return;
	if (!gdk_pixbuf_loader_write(loader, data, (gsize)n, &err)) {
		if (err) g_error_free(err);
		g_object_unref(loader);
		return;
	}
	if (!gdk_pixbuf_loader_close(loader, &err)) {
		if (err) g_error_free(err);
	}
	GdkPixbuf *pix = gdk_pixbuf_loader_get_pixbuf(loader);
	if (pix) gtk_window_set_icon(GTK_WINDOW(gWindow), pix);
	g_object_unref(loader);
}

void pb_desktop_close(void) {
	gReady = 0;
	if (!gWindow) return;
	GtkWidget *w = gWindow;
	gWindow = NULL;
	gView = NULL;
	gtk_widget_destroy(w);
}

void pb_desktop_run(void) {
	gtk_main();
}

void pb_desktop_terminate(void) {
	if (pb_desktop_on_ui()) {
		pb_desktop_close();
		return;
	}
	g_idle_add((GSourceFunc)pb_desktop_quit_idle, NULL);
}

static gboolean pb_desktop_quit_idle(gpointer data) {
	(void)data;
	pb_desktop_close();
	return G_SOURCE_REMOVE;
}

void pb_desktop_show(void) {
	if (gWindow) gtk_window_present(GTK_WINDOW(gWindow));
}

void pb_desktop_hide(void) {
	if (gWindow) gtk_widget_hide(gWindow);
}

void pb_desktop_load(const char *url) {
	if (gView && url && url[0]) webkit_web_view_load_uri(gView, url);
}

int pb_desktop_ready(void) {
	return gReady;
}

int pb_desktop_alert(const char *title, const char *message, int is_error) {
	if (!gtk_init_check(NULL, NULL)) return 0;
	GtkMessageType kind = is_error ? GTK_MESSAGE_ERROR : GTK_MESSAGE_WARNING;
	GtkWindow *parent = gWindow ? GTK_WINDOW(gWindow) : NULL;
	GtkWidget *dlg = gtk_message_dialog_new(parent, GTK_DIALOG_MODAL, kind, GTK_BUTTONS_OK, "%s", message ? message : "");
	if (!dlg) return 0;
	gtk_window_set_title(GTK_WINDOW(dlg), title ? title : "");
	gtk_dialog_run(GTK_DIALOG(dlg));
	gtk_widget_destroy(dlg);
	return 1;
}

void pb_choose_begin(const char *title) {
	if (gChooser) {
		g_object_unref(gChooser);
		gChooser = NULL;
		gFilter = NULL;
	}
	GtkWindow *parent = gWindow ? GTK_WINDOW(gWindow) : NULL;
	gChooser = gtk_file_chooser_native_new(title ? title : "", parent, GTK_FILE_CHOOSER_ACTION_OPEN, NULL, NULL);
	gFilter = NULL;
}

void pb_choose_begin_filter(const char *name) {
	if (!gChooser) return;
	gFilter = gtk_file_filter_new();
	if (!gFilter) return;
	gtk_file_filter_set_name(gFilter, name ? name : "");
	gtk_file_chooser_add_filter(GTK_FILE_CHOOSER(gChooser), gFilter);
}

void pb_choose_add_pattern(const char *pat) {
	if (gFilter && pat && pat[0]) gtk_file_filter_add_pattern(gFilter, pat);
}

char *pb_choose_run(void) {
	if (!gChooser) return NULL;
	char *out = NULL;
	if (gtk_native_dialog_run(GTK_NATIVE_DIALOG(gChooser)) == GTK_RESPONSE_ACCEPT) {
		out = gtk_file_chooser_get_filename(GTK_FILE_CHOOSER(gChooser));
	}
	g_object_unref(gChooser);
	gChooser = NULL;
	gFilter = NULL;
	return out;
}

void pb_desktop_gfree(void *p) {
	g_free(p);
}
*/
import "C"

import (
	"fmt"
	"os"
	"runtime"
	"sync"
	"unsafe"
)

func init() { runtime.LockOSThread() }

// Linux closes the window instead of minimizing it to the tray.
type gtkApp struct {
	opt    WindowOptions
	closed bool
	mu     sync.Mutex
	q      []func()
}

var gtkCurrent *gtkApp

func Native() bool { return true }

func New(opt WindowOptions) (App, error) {
	if opt.Width <= 0 {
		opt.Width = 1180
	}
	if opt.Height <= 0 {
		opt.Height = 780
	}
	title := C.CString(opt.Title)
	defer C.free(unsafe.Pointer(title))
	data := C.CString(opt.DataDir)
	defer C.free(unsafe.Pointer(data))
	if C.pb_desktop_open(title, C.int(opt.Width), C.int(opt.Height), data) == 0 {
		return nil, ErrNoNative
	}
	if len(windowIconPNG) > 0 {
		C.pb_desktop_set_icon_png((*C.uchar)(unsafe.Pointer(&windowIconPNG[0])), C.int(len(windowIconPNG)))
	}
	app := &gtkApp{opt: opt}
	gtkCurrent = app
	if opt.URL != "" {
		app.Navigate(opt.URL)
	}
	return app, nil
}

func (a *gtkApp) Run() error {
	if a == nil || C.pb_desktop_ready() == 0 {
		return ErrNoNative
	}
	C.pb_desktop_run()
	return nil
}

func (a *gtkApp) Close() {
	if a == nil || a.closed {
		return
	}
	a.closed = true
	if gtkCurrent == a {
		gtkCurrent = nil
	}
	if !gtkLoopRunning() {
		return
	}
	a.onUI(func() { C.pb_desktop_close() })
}

func (a *gtkApp) Dispatch(fn func()) {
	if a == nil || fn == nil {
		return
	}
	if C.pb_desktop_on_ui() != 0 {
		fn()
		return
	}
	a.mu.Lock()
	a.q = append(a.q, fn)
	a.mu.Unlock()
	C.pb_desktop_wake()
}

func (a *gtkApp) Terminate() {
	if a == nil || !gtkLoopRunning() {
		return
	}
	a.onUI(func() { C.pb_desktop_terminate() })
}

func gtkLoopRunning() bool {
	return C.pb_desktop_ready() != 0 && C.gtk_main_level() != 0
}

func (a *gtkApp) Show() {
	if a == nil {
		return
	}
	a.onUI(func() { C.pb_desktop_show() })
}

func (a *gtkApp) Hide() {
	if a == nil {
		return
	}
	a.onUI(func() { C.pb_desktop_hide() })
}

func (a *gtkApp) Navigate(url string) {
	if a == nil || url == "" {
		return
	}
	a.onUI(func() {
		cs := C.CString(url)
		C.pb_desktop_load(cs)
		C.free(unsafe.Pointer(cs))
	})
}

func (a *gtkApp) OpenFileDialog(title string, filters []FileFilter) (string, error) {
	if manualPaths {
		return "", ErrManualPath
	}
	if a == nil {
		return "", ErrFileDialog
	}
	var path string
	var err error
	a.onUI(func() {
		path, err = chooseLinux(title, filters)
	})
	return path, err
}

func (a *gtkApp) Alert(title, message string, isError bool) {
	Alert(title, message, isError)
}

func (a *gtkApp) onUI(fn func()) {
	if a == nil || fn == nil {
		return
	}
	if C.pb_desktop_on_ui() != 0 {
		fn()
		return
	}
	done := make(chan struct{})
	a.Dispatch(func() {
		fn()
		close(done)
	})
	<-done
}

func Alert(title, message string, isError bool) {
	if manualPaths {
		fmt.Fprintf(os.Stderr, "%s\n%s\n", title, message)
		return
	}
	run := func() {
		ct := C.CString(title)
		cm := C.CString(message)
		flag := C.int(0)
		if isError {
			flag = 1
		}
		if C.pb_desktop_alert(ct, cm, flag) == 0 {
			fmt.Fprintf(os.Stderr, "%s\n%s\n", title, message)
		}
		C.free(unsafe.Pointer(ct))
		C.free(unsafe.Pointer(cm))
	}
	if gtkCurrent != nil {
		gtkCurrent.onUI(run)
		return
	}
	run()
}

func Browse(title string, filters []FileFilter) (string, error) {
	if manualPaths {
		return "", ErrManualPath
	}
	if gtkCurrent == nil {
		return "", ErrFileDialog
	}
	return gtkCurrent.OpenFileDialog(title, filters)
}

func chooseLinux(title string, filters []FileFilter) (string, error) {
	if C.pb_desktop_ready() == 0 {
		return "", ErrFileDialog
	}
	ct := C.CString(title)
	defer C.free(unsafe.Pointer(ct))
	C.pb_choose_begin(ct)
	for _, f := range filters {
		name := f.Name
		if name == "" {
			name = f.Pattern
		}
		cn := C.CString(name)
		C.pb_choose_begin_filter(cn)
		C.free(unsafe.Pointer(cn))
		for _, pat := range splitGlobs(f.Pattern) {
			cp := C.CString(pat)
			C.pb_choose_add_pattern(cp)
			C.free(unsafe.Pointer(cp))
		}
	}
	p := C.pb_choose_run()
	if p == nil {
		return "", nil
	}
	defer C.pb_desktop_gfree(unsafe.Pointer(p))
	return C.GoString(p), nil
}

var _ App = (*gtkApp)(nil)
