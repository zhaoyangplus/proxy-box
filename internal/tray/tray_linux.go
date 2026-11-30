//go:build linux && cgo && !webonly

package tray

/*
#cgo pkg-config: dbus-1 gtk+-3.0
#include <dbus/dbus.h>
#include <gtk/gtk.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

extern void pbTrayWake(int kind);
extern void pbTrayClicked(int id);

static DBusConnection *conn;
static char gTitle[256];

static const char *pb_prop(const char *name) {
	if (!name) return NULL;
	if (strcmp(name, "Category") == 0) return "ApplicationStatus";
	if (strcmp(name, "Id") == 0) return "proxy-box";
	if (strcmp(name, "Title") == 0) return gTitle[0] ? gTitle : "Proxy Box";
	if (strcmp(name, "Status") == 0) return "Active";
	if (strcmp(name, "IconName") == 0) return "network-vpn";
	return NULL;
}

static void pb_set_title(const char *tip) {
	if (!tip || !tip[0]) tip = "Proxy Box";
	snprintf(gTitle, sizeof gTitle, "%s", tip);
}

static void reply_empty(DBusConnection *c, DBusMessage *msg) {
	DBusMessage *reply = dbus_message_new_method_return(msg);
	if (!reply) return;
	dbus_connection_send(c, reply, NULL);
	dbus_message_unref(reply);
}

static void reply_unknown(DBusConnection *c, DBusMessage *msg) {
	const char *member = dbus_message_get_member(msg);
	DBusMessage *reply = dbus_message_new_error(msg, "org.freedesktop.DBus.Error.UnknownMethod", member ? member : "unknown");
	if (!reply) return;
	dbus_connection_send(c, reply, NULL);
	dbus_message_unref(reply);
}

static void reply_string(DBusConnection *c, DBusMessage *msg, const char *value) {
	DBusMessage *reply = dbus_message_new_method_return(msg);
	if (!reply) return;
	const char *v = value ? value : "";
	dbus_message_append_args(reply, DBUS_TYPE_STRING, &v, DBUS_TYPE_INVALID);
	dbus_connection_send(c, reply, NULL);
	dbus_message_unref(reply);
}

static void reply_variant_string(DBusConnection *c, DBusMessage *msg, const char *value) {
	DBusMessage *reply = dbus_message_new_method_return(msg);
	if (!reply) return;
	DBusMessageIter iter, variant;
	const char *v = value ? value : "";
	dbus_message_iter_init_append(reply, &iter);
	if (dbus_message_iter_open_container(&iter, DBUS_TYPE_VARIANT, "s", &variant)) {
		dbus_message_iter_append_basic(&variant, DBUS_TYPE_STRING, &v);
		dbus_message_iter_close_container(&iter, &variant);
	}
	dbus_connection_send(c, reply, NULL);
	dbus_message_unref(reply);
}

static void append_prop(DBusMessageIter *arr, const char *key, const char *val) {
	DBusMessageIter entry, variant;
	if (!key || !val) return;
	if (!dbus_message_iter_open_container(arr, DBUS_TYPE_DICT_ENTRY, NULL, &entry)) return;
	dbus_message_iter_append_basic(&entry, DBUS_TYPE_STRING, &key);
	if (dbus_message_iter_open_container(&entry, DBUS_TYPE_VARIANT, "s", &variant)) {
		dbus_message_iter_append_basic(&variant, DBUS_TYPE_STRING, &val);
		dbus_message_iter_close_container(&entry, &variant);
	}
	dbus_message_iter_close_container(arr, &entry);
}

static void reply_all(DBusConnection *c, DBusMessage *msg) {
	DBusMessage *reply = dbus_message_new_method_return(msg);
	if (!reply) return;
	DBusMessageIter iter, arr;
	dbus_message_iter_init_append(reply, &iter);
	if (dbus_message_iter_open_container(&iter, DBUS_TYPE_ARRAY, "{sv}", &arr)) {
		append_prop(&arr, "Category", "ApplicationStatus");
		append_prop(&arr, "Id", "proxy-box");
		append_prop(&arr, "Title", pb_prop("Title"));
		append_prop(&arr, "Status", "Active");
		append_prop(&arr, "IconName", "network-vpn");
		dbus_message_iter_close_container(&iter, &arr);
	}
	dbus_connection_send(c, reply, NULL);
	dbus_message_unref(reply);
}

static int is_call(DBusMessage *msg, const char *iface, const char *member) {
	if (dbus_message_is_method_call(msg, iface, member)) return 1;
	const char *got = dbus_message_get_member(msg);
	const char *gif = dbus_message_get_interface(msg);
	if (got && strcmp(got, member) == 0 && (gif == NULL || (iface && strcmp(gif, iface) == 0))) return 1;
	return 0;
}

static gboolean pb_tray_idle(gpointer data);

static void pb_tray_post(int kind) {
	g_idle_add(pb_tray_idle, GINT_TO_POINTER(kind));
}

static gboolean pb_tray_idle(gpointer data) {
	pbTrayWake(GPOINTER_TO_INT(data));
	return G_SOURCE_REMOVE;
}

static const char *sni_xml =
	"<!DOCTYPE node PUBLIC \"-//freedesktop//DTD D-BUS Object Introspection 1.0//EN\" \"http://www.freedesktop.org/standards/dbus/1.0/introspect.dtd\">"
	"<node>"
	"<interface name=\"org.kde.StatusNotifierItem\">"
	"<property name=\"Category\" type=\"s\" access=\"read\"/>"
	"<property name=\"Id\" type=\"s\" access=\"read\"/>"
	"<property name=\"Title\" type=\"s\" access=\"read\"/>"
	"<property name=\"Status\" type=\"s\" access=\"read\"/>"
	"<property name=\"IconName\" type=\"s\" access=\"read\"/>"
	"<method name=\"Activate\"><arg name=\"x\" type=\"i\" direction=\"in\"/><arg name=\"y\" type=\"i\" direction=\"in\"/></method>"
	"<method name=\"SecondaryActivate\"><arg name=\"x\" type=\"i\" direction=\"in\"/><arg name=\"y\" type=\"i\" direction=\"in\"/></method>"
	"<method name=\"ContextMenu\"><arg name=\"x\" type=\"i\" direction=\"in\"/><arg name=\"y\" type=\"i\" direction=\"in\"/></method>"
	"<method name=\"Scroll\"><arg name=\"delta\" type=\"i\" direction=\"in\"/><arg name=\"orientation\" type=\"s\" direction=\"in\"/></method>"
	"</interface>"
	"<interface name=\"org.freedesktop.DBus.Properties\">"
	"<method name=\"Get\"><arg type=\"s\" direction=\"in\"/><arg type=\"s\" direction=\"in\"/><arg type=\"v\" direction=\"out\"/></method>"
	"<method name=\"GetAll\"><arg type=\"s\" direction=\"in\"/><arg type=\"a{sv}\" direction=\"out\"/></method>"
	"</interface>"
	"<interface name=\"org.freedesktop.DBus.Introspectable\">"
	"<method name=\"Introspect\"><arg type=\"s\" direction=\"out\"/></method>"
	"</interface>"
	"<interface name=\"org.freedesktop.DBus.Peer\"><method name=\"Ping\"/></interface>"
	"</node>";

static DBusHandlerResult pb_tray_message(DBusConnection *c, DBusMessage *msg, void *data) {
	(void)data;
	if (dbus_message_get_type(msg) != DBUS_MESSAGE_TYPE_METHOD_CALL) {
		return DBUS_HANDLER_RESULT_NOT_YET_HANDLED;
	}
	if (is_call(msg, "org.freedesktop.DBus.Introspectable", "Introspect")) {
		reply_string(c, msg, sni_xml);
		return DBUS_HANDLER_RESULT_HANDLED;
	}
	if (is_call(msg, "org.freedesktop.DBus.Peer", "Ping")) {
		reply_empty(c, msg);
		return DBUS_HANDLER_RESULT_HANDLED;
	}
	if (is_call(msg, "org.freedesktop.DBus.Properties", "Get")) {
		DBusError err;
		const char *iface = NULL;
		const char *prop = NULL;
		dbus_error_init(&err);
		if (!dbus_message_get_args(msg, &err, DBUS_TYPE_STRING, &iface, DBUS_TYPE_STRING, &prop, DBUS_TYPE_INVALID)) {
			if (dbus_error_is_set(&err)) dbus_error_free(&err);
			reply_unknown(c, msg);
			return DBUS_HANDLER_RESULT_HANDLED;
		}
		const char *value = pb_prop(prop);
		if (!value) reply_unknown(c, msg);
		else reply_variant_string(c, msg, value);
		return DBUS_HANDLER_RESULT_HANDLED;
	}
	if (is_call(msg, "org.freedesktop.DBus.Properties", "GetAll")) {
		reply_all(c, msg);
		return DBUS_HANDLER_RESULT_HANDLED;
	}
	if (is_call(msg, "org.kde.StatusNotifierItem", "Activate")) {
		reply_empty(c, msg);
		pb_tray_post(1);
		return DBUS_HANDLER_RESULT_HANDLED;
	}
	if (is_call(msg, "org.kde.StatusNotifierItem", "ContextMenu") || is_call(msg, "org.kde.StatusNotifierItem", "SecondaryActivate")) {
		reply_empty(c, msg);
		pb_tray_post(2);
		return DBUS_HANDLER_RESULT_HANDLED;
	}
	if (is_call(msg, "org.kde.StatusNotifierItem", "Scroll")) {
		reply_empty(c, msg);
		return DBUS_HANDLER_RESULT_HANDLED;
	}
	reply_unknown(c, msg);
	return DBUS_HANDLER_RESULT_HANDLED;
}

static DBusObjectPathVTable pb_tray_vtable = {
	NULL,
	pb_tray_message,
	NULL,
	NULL,
	NULL,
	NULL
};

int pb_tray_connect(const char *tip) {
	DBusError err;
	dbus_error_init(&err);
	conn = dbus_bus_get_private(DBUS_BUS_SESSION, &err);
	if (dbus_error_is_set(&err) || !conn) {
		if (dbus_error_is_set(&err)) dbus_error_free(&err);
		conn = NULL;
		return 0;
	}
	dbus_connection_set_exit_on_disconnect(conn, FALSE);
	pb_set_title(tip);
	if (!dbus_connection_try_register_object_path(conn, "/StatusNotifierItem", &pb_tray_vtable, NULL, &err)) {
		if (dbus_error_is_set(&err)) dbus_error_free(&err);
		dbus_connection_close(conn);
		dbus_connection_unref(conn);
		conn = NULL;
		return 0;
	}
	const char *service = dbus_bus_get_unique_name(conn);
	DBusMessage *call = dbus_message_new_method_call(
		"org.kde.StatusNotifierWatcher",
		"/StatusNotifierWatcher",
		"org.kde.StatusNotifierWatcher",
		"RegisterStatusNotifierItem");
	int registered = 0;
	if (call && service && dbus_message_append_args(call, DBUS_TYPE_STRING, &service, DBUS_TYPE_INVALID)) {
		DBusError werr;
		dbus_error_init(&werr);
		DBusMessage *reply = dbus_connection_send_with_reply_and_block(conn, call, 500, &werr);
		if (!dbus_error_is_set(&werr) && reply) registered = 1;
		if (dbus_error_is_set(&werr)) dbus_error_free(&werr);
		if (reply) dbus_message_unref(reply);
	}
	if (call) dbus_message_unref(call);
	if (!registered) {
		dbus_connection_unregister_object_path(conn, "/StatusNotifierItem");
		dbus_connection_close(conn);
		dbus_connection_unref(conn);
		conn = NULL;
		return 0;
	}
	return 1;
}

int pb_tray_iterate(int timeout_ms) {
	if (!conn) return 0;
	if (!dbus_connection_read_write_dispatch(conn, timeout_ms)) return 0;
	return 1;
}

void pb_tray_shutdown(void) {
	if (!conn) return;
	dbus_connection_close(conn);
	dbus_connection_unref(conn);
	conn = NULL;
}

void pb_tray_notify(const char *title, const char *body) {
	if (!conn) return;
	DBusMessage *msg = dbus_message_new_method_call(
		"org.freedesktop.Notifications",
		"/org/freedesktop/Notifications",
		"org.freedesktop.Notifications",
		"Notify");
	if (!msg) return;
	const char *app = "Proxy Box";
	dbus_uint32_t replaces = 0;
	const char *icon = "dialog-information";
	const char *summary = title ? title : "";
	const char *text = body ? body : "";
	dbus_int32_t expire = 5000;
	DBusMessageIter args, actions, hints;
	dbus_message_iter_init_append(msg, &args);
	dbus_message_iter_append_basic(&args, DBUS_TYPE_STRING, &app);
	dbus_message_iter_append_basic(&args, DBUS_TYPE_UINT32, &replaces);
	dbus_message_iter_append_basic(&args, DBUS_TYPE_STRING, &icon);
	dbus_message_iter_append_basic(&args, DBUS_TYPE_STRING, &summary);
	dbus_message_iter_append_basic(&args, DBUS_TYPE_STRING, &text);
	if (dbus_message_iter_open_container(&args, DBUS_TYPE_ARRAY, "s", &actions)) {
		dbus_message_iter_close_container(&args, &actions);
	}
	if (dbus_message_iter_open_container(&args, DBUS_TYPE_ARRAY, "{sv}", &hints)) {
		dbus_message_iter_close_container(&args, &hints);
	}
	dbus_message_iter_append_basic(&args, DBUS_TYPE_INT32, &expire);
	dbus_connection_send(conn, msg, NULL);
	dbus_message_unref(msg);
}

static void pb_tray_on_item(GtkMenuItem *item, gpointer data) {
	(void)item;
	pbTrayClicked(GPOINTER_TO_INT(data));
}

static void pb_menu_done(GtkWidget *menu, gpointer data) {
	(void)data;
	gtk_widget_destroy(menu);
	g_object_unref(menu);
}

void *pb_tray_menu_new(void) {
	if (!gtk_init_check(NULL, NULL)) return NULL;
	GtkWidget *menu = gtk_menu_new();
	if (!menu) return NULL;
	g_object_ref_sink(menu);
	g_signal_connect(menu, "selection-done", G_CALLBACK(pb_menu_done), NULL);
	return menu;
}

void pb_tray_menu_popup(void *menu) {
	if (!menu) return;
	gtk_widget_show_all(GTK_WIDGET(menu));
	gtk_menu_popup_at_pointer(GTK_MENU(menu), NULL);
}

void pb_tray_menu_sep(void *menu) {
	if (!menu) return;
	gtk_menu_shell_append(GTK_MENU_SHELL(menu), gtk_separator_menu_item_new());
}

void *pb_tray_menu_sub(void *menu, const char *label) {
	if (!menu) return NULL;
	GtkWidget *item = gtk_menu_item_new_with_label(label ? label : "");
	GtkWidget *sub = gtk_menu_new();
	gtk_menu_item_set_submenu(GTK_MENU_ITEM(item), sub);
	gtk_menu_shell_append(GTK_MENU_SHELL(menu), item);
	return sub;
}

void pb_tray_menu_item(void *menu, int id, const char *label, int checked) {
	if (!menu) return;
	GtkWidget *item;
	if (checked < 0) {
		item = gtk_menu_item_new_with_label(label ? label : "");
	} else {
		item = gtk_check_menu_item_new_with_label(label ? label : "");
		gtk_check_menu_item_set_active(GTK_CHECK_MENU_ITEM(item), checked ? TRUE : FALSE);
	}
	g_signal_connect(item, "activate", G_CALLBACK(pb_tray_on_item), GINT_TO_POINTER(id));
	gtk_menu_shell_append(GTK_MENU_SHELL(menu), item);
}
*/
import "C"

import (
	"runtime"
	"sync/atomic"
	"unsafe"
)

type note struct {
	title string
	body  string
}

type Manager struct {
	host  MenuHost
	stop  int32
	notes chan note
}

var active *Manager

func NewManager(onAction func(int, string), _ func() bool) *Manager {
	m := &Manager{notes: make(chan note, 4)}
	m.host.onAction = onAction
	active = m
	return m
}

func (m *Manager) SetMenu(fn func() []MenuItem) {
	if m != nil {
		m.host.SetMenu(fn)
	}
}

func (m *Manager) SetShutdown(fn func()) {
	if m != nil {
		m.host.SetShutdown(fn)
	}
}

func (m *Manager) Start(tooltip string) {
	if m == nil {
		return
	}
	tip := C.CString(tooltip)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer C.free(unsafe.Pointer(tip))
		if C.pb_tray_connect(tip) == 0 {
			return
		}
		for atomic.LoadInt32(&m.stop) == 0 {
			if C.pb_tray_iterate(200) == 0 {
				break
			}
			m.flushNotes()
		}
		C.pb_tray_shutdown()
	}()
}

func (m *Manager) AttachMainWindow(uintptr) {}

func (m *Manager) ShowMainWindow() {
	if m != nil {
		m.host.Invoke(MenuShowWindow)
	}
}

func (m *Manager) HideMainWindow() {}

func (m *Manager) NotifyBalloon(title, info string) {
	if m == nil || m.notes == nil {
		return
	}
	select {
	case m.notes <- note{title: title, body: info}:
	default:
	}
}

func (m *Manager) Cleanup() {
	if m == nil {
		return
	}
	atomic.StoreInt32(&m.stop, 1)
}

func (m *Manager) flushNotes() {
	for {
		select {
		case n := <-m.notes:
			title := C.CString(n.title)
			body := C.CString(n.body)
			C.pb_tray_notify(title, body)
			C.free(unsafe.Pointer(title))
			C.free(unsafe.Pointer(body))
		default:
			return
		}
	}
}

//export pbTrayWake
func pbTrayWake(kind C.int) {
	if active == nil {
		return
	}
	if kind == 2 {
		popMenu(active)
		return
	}
	active.host.Invoke(MenuShowWindow)
}

//export pbTrayClicked
func pbTrayClicked(id C.int) {
	if active != nil {
		active.host.Invoke(int(id))
	}
}

func popMenu(m *Manager) {
	menu := C.pb_tray_menu_new()
	if menu == nil {
		m.host.Invoke(MenuShowWindow)
		return
	}
	addLinux(menu, m.host.Items())
	C.pb_tray_menu_popup(menu)
}

func addLinux(menu unsafe.Pointer, items []MenuItem) {
	for _, item := range items {
		if item.Separator {
			C.pb_tray_menu_sep(menu)
			continue
		}
		label := C.CString(item.Label)
		if len(item.Children) > 0 {
			sub := C.pb_tray_menu_sub(menu, label)
			C.free(unsafe.Pointer(label))
			if sub != nil {
				addLinux(sub, item.Children)
			}
			continue
		}
		state := C.int(-1)
		if itemCheckable(item.ID) {
			state = 0
			if item.Checked {
				state = 1
			}
		}
		C.pb_tray_menu_item(menu, C.int(item.ID), label, state)
		C.free(unsafe.Pointer(label))
	}
}

func itemCheckable(id int) bool {
	switch id {
	case MenuSysProxy, MenuModeRule, MenuModeGlobal, MenuModeDirect:
		return true
	default:
		return id >= MenuNodeBase && id < MenuNodeBase+MenuNodeLimit
	}
}
