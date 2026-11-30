//go:build darwin && cgo && !webonly

package tray

/*
#cgo darwin LDFLAGS: -framework Cocoa
#cgo CFLAGS: -x objective-c -fno-objc-arc
#import <Cocoa/Cocoa.h>
#include <stdlib.h>
#include <string.h>

extern void pbTrayInvoke(int id);
extern void pbTrayShow(void);
extern void pbTrayRebuild(void);

static NSStatusItem *gItem;
static NSMenu *gMenu;
static id gTarget;

static NSMenu *menuFrom(void *parent) {
	if (parent) return (NSMenu *)parent;
	return gMenu;
}

@interface PBTray : NSObject <NSMenuDelegate>
- (void)showWindow:(id)sender;
- (void)clicked:(id)sender;
@end

@implementation PBTray
- (void)menuNeedsUpdate:(NSMenu *)menu {
	(void)menu;
	pbTrayRebuild();
}
- (void)showWindow:(id)sender {
	(void)sender;
	dispatch_async(dispatch_get_main_queue(), ^{
		pbTrayShow();
	});
}
- (void)clicked:(id)sender {
	NSMenuItem *it = (NSMenuItem *)sender;
	int mid = (int)[it tag];
	dispatch_async(dispatch_get_main_queue(), ^{
		pbTrayInvoke(mid);
	});
}
@end

static void pb_tray_balloon_main(const char *title, const char *info) {
	if (!gItem) return;
	NSString *t = [[NSString alloc] initWithUTF8String:title ? title : ""];
	NSString *b = [[NSString alloc] initWithUTF8String:info ? info : ""];
	NSString *tip = [[NSString alloc] initWithFormat:@"%@\n%@", t ? (id)t : (id)@"", b ? (id)b : (id)@""];
	[[gItem button] setToolTip:tip];
	if (t) [t release];
	if (b) [b release];
	[tip release];
}

void pb_tray_balloon(const char *title, const char *info) {
	char *tcopy = strdup(title ? title : "");
	char *bcopy = strdup(info ? info : "");
	if (!tcopy || !bcopy) {
		free(tcopy);
		free(bcopy);
		return;
	}
	dispatch_async(dispatch_get_main_queue(), ^{
		pb_tray_balloon_main(tcopy, bcopy);
		free(tcopy);
		free(bcopy);
	});
}

static void pb_tray_start_main(const char *tip) {
	NSAutoreleasePool *pool = [[NSAutoreleasePool alloc] init];
	[NSApplication sharedApplication];
	gTarget = [[PBTray alloc] init];
	gMenu = [[NSMenu alloc] initWithTitle:@"Proxy Box"];
	[gMenu setAutoenablesItems:NO];
	[gMenu setDelegate:gTarget];
	NSStatusItem *item = [[NSStatusBar systemStatusBar] statusItemWithLength:NSVariableStatusItemLength];
	gItem = [item retain];
	[gItem setMenu:gMenu];
	NSString *tipStr = [[NSString alloc] initWithUTF8String:tip ? tip : "Proxy Box"];
	if (tipStr) {
		[[gItem button] setToolTip:tipStr];
		[tipStr release];
	}
	NSImage *img = [NSImage imageWithSystemSymbolName:@"network" accessibilityDescription:@"Proxy Box"];
	if (img) {
		[img setTemplate:YES];
		[[gItem button] setImage:img];
	} else {
		[[gItem button] setTitle:@"PB"];
	}
	[[gItem button] setTarget:gTarget];
	[[gItem button] setAction:@selector(showWindow:)];
	[pool drain];
}

void pb_tray_start(const char *tip) {
	if (![NSThread isMainThread]) {
		dispatch_sync(dispatch_get_main_queue(), ^{
			pb_tray_start_main(tip);
		});
		return;
	}
	pb_tray_start_main(tip);
}

static void pb_tray_remove_main(void) {
	if (gMenu) [gMenu setDelegate:nil];
	if (gItem) {
		[gItem setMenu:nil];
		[[NSStatusBar systemStatusBar] removeStatusItem:gItem];
		[gItem release];
		gItem = nil;
	}
	if (gMenu) {
		[gMenu release];
		gMenu = nil;
	}
	if (gTarget) {
		[gTarget release];
		gTarget = nil;
	}
}

void pb_tray_remove(void) {
	if (![NSThread isMainThread]) {
		dispatch_async(dispatch_get_main_queue(), ^{
			pb_tray_remove_main();
		});
		return;
	}
	pb_tray_remove_main();
}

void pb_tray_clear(void) {
	if (gMenu) [gMenu removeAllItems];
}

void pb_tray_add_sep(void *parent) {
	NSMenu *menu = menuFrom(parent);
	if (!menu) return;
	[menu addItem:[NSMenuItem separatorItem]];
}

void *pb_tray_add_sub(void *parent, const char *label) {
	NSMenu *menu = menuFrom(parent);
	if (!menu) return NULL;
	NSString *title = [[NSString alloc] initWithUTF8String:label ? label : ""];
	if (!title) return NULL;
	NSMenuItem *item = [[NSMenuItem alloc] initWithTitle:title action:NULL keyEquivalent:@""];
	NSMenu *sub = [[NSMenu alloc] initWithTitle:title];
	[sub setAutoenablesItems:NO];
	[item setSubmenu:sub];
	[menu addItem:item];
	[item release];
	[sub release];
	[title release];
	return sub;
}

void pb_tray_add_item(void *parent, int mid, const char *label, int checked) {
	NSMenu *menu = menuFrom(parent);
	if (!menu || !gTarget) return;
	NSString *title = [[NSString alloc] initWithUTF8String:label ? label : ""];
	if (!title) return;
	NSMenuItem *item = [[NSMenuItem alloc] initWithTitle:title action:@selector(clicked:) keyEquivalent:@""];
	[item setTarget:gTarget];
	[item setTag:mid];
	[item setState:checked ? 1 : 0];
	[menu addItem:item];
	[item release];
	[title release];
}
*/
import "C"

import (
	"sync"
	"unsafe"
)

type Manager struct {
	host MenuHost
	once sync.Once
}

var active *Manager

func NewManager(onAction func(int, string), _ func() bool) *Manager {
	m := &Manager{}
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
	cs := C.CString(tooltip)
	C.pb_tray_start(cs)
	C.free(unsafe.Pointer(cs))
}

func (m *Manager) AttachMainWindow(uintptr) {}

func (m *Manager) ShowMainWindow() {
	if m != nil {
		m.host.Invoke(MenuShowWindow)
	}
}

func (m *Manager) HideMainWindow() {}

func (m *Manager) NotifyBalloon(title, info string) {
	if m == nil {
		return
	}
	ct := C.CString(title)
	ci := C.CString(info)
	C.pb_tray_balloon(ct, ci)
	C.free(unsafe.Pointer(ct))
	C.free(unsafe.Pointer(ci))
}

func (m *Manager) Cleanup() {
	if m == nil {
		return
	}
	m.once.Do(func() { C.pb_tray_remove() })
}

//export pbTrayInvoke
func pbTrayInvoke(id C.int) {
	if active != nil {
		active.host.Invoke(int(id))
	}
}

//export pbTrayShow
func pbTrayShow() {
	if active != nil {
		active.host.Invoke(MenuShowWindow)
	}
}

//export pbTrayRebuild
func pbTrayRebuild() {
	if rebuilding || active == nil {
		return
	}
	rebuilding = true
	defer func() { rebuilding = false }()
	addDarwin(nil, active.host.Items())
}

var rebuilding bool

func addDarwin(parent unsafe.Pointer, items []MenuItem) {
	C.pb_tray_clear()
	addDarwinItems(parent, items)
}

func addDarwinItems(parent unsafe.Pointer, items []MenuItem) {
	for _, item := range items {
		if item.Separator {
			C.pb_tray_add_sep(parent)
			continue
		}
		label := C.CString(item.Label)
		if len(item.Children) > 0 {
			sub := C.pb_tray_add_sub(parent, label)
			C.free(unsafe.Pointer(label))
			if sub != nil {
				addDarwinItems(sub, item.Children)
			}
			continue
		}
		checked := C.int(0)
		if item.Checked {
			checked = 1
		}
		C.pb_tray_add_item(parent, C.int(item.ID), label, checked)
		C.free(unsafe.Pointer(label))
	}
}
