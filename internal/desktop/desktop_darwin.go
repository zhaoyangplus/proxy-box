//go:build darwin && cgo && !webonly

package desktop

/*
#cgo darwin LDFLAGS: -framework Cocoa -framework WebKit
#cgo CFLAGS: -x objective-c -fno-objc-arc
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#include <stdlib.h>
#include <string.h>

extern int pbDesktopHideOnClose(void);
extern void pbDesktopDrain(void);

static NSWindow *gWindow;
static WKWebView *gWeb;
static id gDelegate;
static int gReady;
static NSString *gPanelTitle;
static NSMutableArray *gTypes;

static void pb_stop_app(void) {
	[NSApp stop:nil];
	NSEvent *ev = [NSEvent otherEventWithType:NSEventTypeApplicationDefined
		location:NSMakePoint(0, 0)
		modifierFlags:0
		timestamp:0
		windowNumber:0
		context:nil
		subtype:0
		data1:0
		data2:0];
	[NSApp postEvent:ev atStart:YES];
}

@interface PBWindowDelegate : NSObject <NSWindowDelegate>
@end

@implementation PBWindowDelegate
- (BOOL)windowShouldClose:(id)sender {
	(void)sender;
	if (pbDesktopHideOnClose()) {
		dispatch_async(dispatch_get_main_queue(), ^{
			if (gWindow) [gWindow orderOut:nil];
		});
		return NO;
	}
	return YES;
}
- (void)windowWillClose:(NSNotification *)note {
	(void)note;
	dispatch_async(dispatch_get_main_queue(), ^{
		pb_stop_app();
	});
}
@end

int pb_on_main(void) {
	return [NSThread isMainThread] ? 1 : 0;
}

void pb_desktop_wake(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		pbDesktopDrain();
	});
}

static NSMenuItem *pb_edit_item(NSString *title, SEL action, NSString *key) {
	NSMenuItem *item = [[NSMenuItem alloc] initWithTitle:title action:action keyEquivalent:key];
	return item;
}

static void pb_install_menu(void) {
	NSMenu *bar = [[NSMenu alloc] init];
	NSMenuItem *appItem = [[NSMenuItem alloc] init];
	NSMenu *appMenu = [[NSMenu alloc] init];
	NSMenuItem *quit = pb_edit_item(@"Quit", @selector(terminate:), @"q");
	NSMenuItem *closeItem = pb_edit_item(@"Close", @selector(performClose:), @"w");
	[appMenu addItem:quit];
	[appMenu addItem:closeItem];
	[quit release];
	[closeItem release];
	[appItem setSubmenu:appMenu];
	[bar addItem:appItem];
	[appMenu release];
	[appItem release];

	NSMenuItem *editItem = [[NSMenuItem alloc] init];
	NSMenu *edit = [[NSMenu alloc] initWithTitle:@"Edit"];
	NSMenuItem *undo = pb_edit_item(@"Undo", @selector(undo:), @"z");
	NSMenuItem *redo = pb_edit_item(@"Redo", @selector(redo:), @"Z");
	[redo setKeyEquivalentModifierMask:NSEventModifierFlagCommand | NSEventModifierFlagShift];
	NSMenuItem *cut = pb_edit_item(@"Cut", @selector(cut:), @"x");
	NSMenuItem *copy = pb_edit_item(@"Copy", @selector(copy:), @"c");
	NSMenuItem *paste = pb_edit_item(@"Paste", @selector(paste:), @"v");
	NSMenuItem *selectAll = pb_edit_item(@"Select All", @selector(selectAll:), @"a");
	[edit addItem:undo];
	[edit addItem:redo];
	[edit addItem:[NSMenuItem separatorItem]];
	[edit addItem:cut];
	[edit addItem:copy];
	[edit addItem:paste];
	[edit addItem:selectAll];
	[undo release];
	[redo release];
	[cut release];
	[copy release];
	[paste release];
	[selectAll release];
	[editItem setSubmenu:edit];
	[bar addItem:editItem];
	[edit release];
	[editItem release];
	[NSApp setMainMenu:bar];
	[bar release];
}

int pb_desktop_open(const char *title, int width, int height) {
	NSAutoreleasePool *pool = [[NSAutoreleasePool alloc] init];
	[NSApplication sharedApplication];
	[NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
	pb_install_menu();
	if (width < 1) width = 1180;
	if (height < 1) height = 780;
	NSRect frame = NSMakeRect(0, 0, (CGFloat)width, (CGFloat)height);
	NSUInteger style = NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable;
	gWindow = [[NSWindow alloc] initWithContentRect:frame styleMask:style backing:NSBackingStoreBuffered defer:NO];
	if (!gWindow) {
		[pool drain];
		return 0;
	}
	[gWindow setReleasedWhenClosed:NO];
	NSString *t = [[NSString alloc] initWithUTF8String:title ? title : "Proxy Box"];
	if (t) {
		[gWindow setTitle:t];
		[t release];
	}
	[gWindow center];
	WKWebViewConfiguration *cfg = [[WKWebViewConfiguration alloc] init];
	gWeb = [[WKWebView alloc] initWithFrame:frame configuration:cfg];
	[cfg release];
	if (!gWeb) {
		[gWindow release];
		gWindow = nil;
		[pool drain];
		return 0;
	}
	[gWindow setContentView:gWeb];
	gDelegate = [[PBWindowDelegate alloc] init];
	[gWindow setDelegate:gDelegate];
	[gWindow makeKeyAndOrderFront:nil];
	gReady = 1;
	[pool drain];
	return 1;
}

void pb_desktop_close(void) {
	gReady = 0;
	if (gWindow) {
		[gWindow setDelegate:nil];
		[gWindow orderOut:nil];
	}
	if (gDelegate) {
		[gDelegate release];
		gDelegate = nil;
	}
	if (gWeb) {
		[gWeb release];
		gWeb = nil;
	}
	if (gWindow) {
		[gWindow release];
		gWindow = nil;
	}
	if (gPanelTitle) {
		[gPanelTitle release];
		gPanelTitle = nil;
	}
	if (gTypes) {
		[gTypes release];
		gTypes = nil;
	}
}

void pb_desktop_run(void) {
	[NSApp run];
}

void pb_desktop_terminate(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		if (gWindow) [gWindow orderOut:nil];
		pb_stop_app();
	});
}

void pb_desktop_show(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		if (!gWindow) return;
		[gWindow makeKeyAndOrderFront:nil];
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
		[NSApp activateIgnoringOtherApps:YES];
#pragma clang diagnostic pop
	});
}

void pb_desktop_hide(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		if (gWindow) [gWindow orderOut:nil];
	});
}

void pb_desktop_load(const char *url) {
	if (!gWeb || !url || !url[0]) return;
	NSAutoreleasePool *pool = [[NSAutoreleasePool alloc] init];
	NSString *s = [[NSString alloc] initWithUTF8String:url];
	if (s) {
		NSURL *u = [NSURL URLWithString:s];
		if (u) [gWeb loadRequest:[NSURLRequest requestWithURL:u]];
		[s release];
	}
	[pool drain];
}

void pb_desktop_alert(const char *title, const char *message, int isError) {
	NSAutoreleasePool *pool = [[NSAutoreleasePool alloc] init];
	[NSApplication sharedApplication];
	NSAlert *alert = [[NSAlert alloc] init];
	NSString *t = [[NSString alloc] initWithUTF8String:title ? title : ""];
	NSString *m = [[NSString alloc] initWithUTF8String:message ? message : ""];
	if (t) [alert setMessageText:t];
	if (m) [alert setInformativeText:m];
	[alert setAlertStyle:isError ? NSAlertStyleCritical : NSAlertStyleWarning];
	[alert addButtonWithTitle:@"确定"];
	[alert runModal];
	if (t) [t release];
	if (m) [m release];
	[alert release];
	[pool drain];
}

int pb_desktop_ready(void) {
	return gReady;
}

void pb_desktop_panel_begin(const char *title) {
	if (gPanelTitle) {
		[gPanelTitle release];
		gPanelTitle = nil;
	}
	gPanelTitle = [[NSString alloc] initWithUTF8String:title ? title : ""];
	if (gTypes) {
		[gTypes release];
		gTypes = nil;
	}
	gTypes = [[NSMutableArray alloc] init];
}

void pb_desktop_panel_type(const char *ext) {
	if (!gTypes || !ext || !ext[0]) return;
	NSString *s = [[NSString alloc] initWithUTF8String:ext];
	if (!s) return;
	[gTypes addObject:s];
	[s release];
}

char *pb_desktop_panel_run(void) {
	NSAutoreleasePool *pool = [[NSAutoreleasePool alloc] init];
	NSOpenPanel *panel = [NSOpenPanel openPanel];
	if (gPanelTitle) [panel setTitle:gPanelTitle];
	[panel setCanChooseFiles:YES];
	[panel setCanChooseDirectories:NO];
	[panel setAllowsMultipleSelection:NO];
	if (gTypes && [gTypes count] > 0) {
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
		[panel setAllowedFileTypes:gTypes];
#pragma clang diagnostic pop
	}
	char *out = NULL;
	if ([panel runModal] == NSModalResponseOK) {
		const char *p = [[panel URL] fileSystemRepresentation];
		if (p) out = strdup(p);
	}
	[pool drain];
	if (gPanelTitle) {
		[gPanelTitle release];
		gPanelTitle = nil;
	}
	if (gTypes) {
		[gTypes release];
		gTypes = nil;
	}
	return out;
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

// WKWebView uses the process default data store. DataDir stays on the options for callers.
type cocoaApp struct {
	opt    WindowOptions
	closed bool
	mu     sync.Mutex
	q      []func()
}

var cocoaCurrent *cocoaApp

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
	if C.pb_desktop_open(title, C.int(opt.Width), C.int(opt.Height)) == 0 {
		return nil, ErrNoNative
	}
	app := &cocoaApp{opt: opt}
	cocoaCurrent = app
	if opt.URL != "" {
		app.Navigate(opt.URL)
	}
	return app, nil
}

func (a *cocoaApp) Run() error {
	if a == nil || C.pb_desktop_ready() == 0 {
		return ErrNoNative
	}
	C.pb_desktop_run()
	return nil
}

func (a *cocoaApp) Close() {
	if a == nil || a.closed {
		return
	}
	a.closed = true
	C.pb_desktop_close()
	if cocoaCurrent == a {
		cocoaCurrent = nil
	}
}

func (a *cocoaApp) Dispatch(fn func()) {
	if a == nil || fn == nil {
		return
	}
	if C.pb_on_main() != 0 {
		fn()
		return
	}
	a.mu.Lock()
	a.q = append(a.q, fn)
	a.mu.Unlock()
	C.pb_desktop_wake()
}

func (a *cocoaApp) Terminate() {
	if a == nil {
		return
	}
	C.pb_desktop_terminate()
}

func (a *cocoaApp) Show() {
	if a == nil {
		return
	}
	C.pb_desktop_show()
}

func (a *cocoaApp) Hide() {
	if a == nil {
		return
	}
	C.pb_desktop_hide()
}

func (a *cocoaApp) Navigate(url string) {
	if a == nil || url == "" {
		return
	}
	a.onUI(func() {
		cs := C.CString(url)
		C.pb_desktop_load(cs)
		C.free(unsafe.Pointer(cs))
	})
}

func (a *cocoaApp) OpenFileDialog(title string, filters []FileFilter) (string, error) {
	if manualPaths {
		return "", ErrManualPath
	}
	if a == nil {
		return "", ErrFileDialog
	}
	var path string
	var err error
	a.onUI(func() {
		path, err = chooseDarwin(title, filters)
	})
	return path, err
}

func (a *cocoaApp) Alert(title, message string, isError bool) {
	Alert(title, message, isError)
}

func (a *cocoaApp) onUI(fn func()) {
	if a == nil || fn == nil {
		return
	}
	if C.pb_on_main() != 0 {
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
		C.pb_desktop_alert(ct, cm, flag)
		C.free(unsafe.Pointer(ct))
		C.free(unsafe.Pointer(cm))
	}
	if cocoaCurrent != nil {
		cocoaCurrent.onUI(run)
		return
	}
	run()
}

func Browse(title string, filters []FileFilter) (string, error) {
	if manualPaths {
		return "", ErrManualPath
	}
	if cocoaCurrent == nil {
		return "", ErrFileDialog
	}
	return cocoaCurrent.OpenFileDialog(title, filters)
}

func chooseDarwin(title string, filters []FileFilter) (string, error) {
	if C.pb_desktop_ready() == 0 {
		return "", ErrFileDialog
	}
	ct := C.CString(title)
	defer C.free(unsafe.Pointer(ct))
	C.pb_desktop_panel_begin(ct)
	for _, f := range filters {
		for _, ext := range extensions(f.Pattern) {
			ce := C.CString(ext)
			C.pb_desktop_panel_type(ce)
			C.free(unsafe.Pointer(ce))
		}
	}
	p := C.pb_desktop_panel_run()
	if p == nil {
		return "", nil
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoString(p), nil
}

//export pbDesktopDrain
func pbDesktopDrain() {
	if cocoaCurrent == nil {
		return
	}
	cocoaCurrent.mu.Lock()
	q := cocoaCurrent.q
	cocoaCurrent.q = nil
	cocoaCurrent.mu.Unlock()
	for _, fn := range q {
		if fn != nil {
			fn()
		}
	}
}

//export pbDesktopHideOnClose
func pbDesktopHideOnClose() C.int {
	if cocoaCurrent == nil || cocoaCurrent.opt.OnCloseHide == nil {
		return 0
	}
	if cocoaCurrent.opt.OnCloseHide() {
		return 1
	}
	return 0
}

var _ App = (*cocoaApp)(nil)
