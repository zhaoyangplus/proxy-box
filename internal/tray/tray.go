//go:build windows && !webonly

package tray

import (
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"proxy-box/internal/brandicon"
	"proxy-box/internal/singleinstance"

	"golang.org/x/sys/windows"
)

const (
	wmUser          = 0x0400
	wmTrayCallback  = wmUser + 20
	wmCommand       = 0x0111
	wmDestroy       = 0x0002
	wmClose         = 0x0010
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205
	wmEndSession    = 0x0016
	wmDpiChanged    = 0x02E0
	wmNCDestroy     = 0x0082
	wmRetireHidden  = 0x8000 + 0x352

	swpNoZOrder   = 0x0004
	swpNoActivate = 0x0010
	imageIcon     = 1
	smCXIcon      = 11
	smCYIcon      = 12
	smCXSMIcon    = 49
	smCYSMIcon    = 50

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	mfString     = 0x00000000
	mfChecked    = 0x00000008
	mfPopup      = 0x00000010
	mfSeparator  = 0x00000800
	tpmRightBtn  = 0x0002
	tpmBottomAlg = 0x0020
	tpmNoNotify  = 0x0080
	tpmReturnCmd = 0x0100

	swHide    = 0
	swRestore = 9

	gwlpWndProc = ^uintptr(3) // -4 as uintptr on Win64
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procRegisterMsgW        = user32.NewProc("RegisterWindowMessageW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procPostMessageW        = user32.NewProc("PostMessageW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	procAppendMenuW         = user32.NewProc("AppendMenuW")
	procTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	procDestroyMenu         = user32.NewProc("DestroyMenu")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procShowWindow          = user32.NewProc("ShowWindow")
	procIsWindowVisible     = user32.NewProc("IsWindowVisible")
	procSetWindowLongPtrW   = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW     = user32.NewProc("CallWindowProcW")
	procCreateIconIndirect  = user32.NewProc("CreateIconIndirect")
	procSendMessageW        = user32.NewProc("SendMessageW")
	procSetWindowPos        = user32.NewProc("SetWindowPos")
	procLoadImageW          = user32.NewProc("LoadImageW")
	procGetSystemMetrics    = user32.NewProc("GetSystemMetrics")
	procMoveMemory          = kernel32.NewProc("RtlMoveMemory")
	procShellNotifyIconW    = shell32.NewProc("Shell_NotifyIconW")
	procCreateBitmap        = gdi32.NewProc("CreateBitmap")
	procCreateDIBSection    = gdi32.NewProc("CreateDIBSection")
	procDeleteObject        = gdi32.NewProc("DeleteObject")
	procGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
)

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type point struct {
	X int32
	Y int32
}

type msg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type notifyIconDataW struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         windows.GUID
	HBalloonIcon     uintptr
}

type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type iconInfo struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

type Manager struct {
	trayHwnd        atomic.Uintptr
	mainHwnd        atomic.Uintptr
	origWndProc     atomic.Uintptr
	started         atomic.Bool
	registered      atomic.Bool
	taskbarCreated  uint32 // owned by the tray message thread
	tooltip         string
	onAction        func(menuID int, arg string)
	shouldHide      func() bool
	onShow          atomic.Pointer[func()]
	managedClose    atomic.Bool
	onShutdown      atomic.Pointer[func()]
	quitting        atomic.Bool
	hideSerial      atomic.Uintptr
	hidden          atomic.Pointer[hiddenWindow]
	forwardingClose atomic.Bool

	menuMu   sync.Mutex
	menuFn   func() []MenuItem
	menuArgs map[int]string
}

var activeManager atomic.Pointer[Manager]
var (
	smallAppIcon = sync.OnceValue(loadSmallAppIcon)
	bigAppIcon   = sync.OnceValue(loadBigAppIcon)
	mainCallback = sync.OnceValue(func() uintptr { return syscall.NewCallback(mainSubclassWndProc) })
	trayCallback = sync.OnceValue(func() uintptr { return syscall.NewCallback(trayWndProc) })
)

func NewManager(onAction func(menuID int, arg string), shouldHideOnClose func() bool) *Manager {
	m := &Manager{
		onAction:   onAction,
		shouldHide: shouldHideOnClose,
	}
	activeManager.Store(m)
	return m
}

// SetMenu rebuilds the right-click menu from fn each time it opens.
// A nil fn keeps the original static menu.
func (m *Manager) SetMenu(fn func() []MenuItem) {
	if m == nil {
		return
	}
	m.menuMu.Lock()
	m.menuFn = fn
	m.menuMu.Unlock()
}

// SetShutdown runs when the window really closes or Windows ends the session.
// Hiding to the tray does not call it.
func (m *Manager) SetShutdown(fn func()) {
	if m == nil {
		return
	}
	m.onShutdown.Store(&fn)
}

// Ready means a callback window and an actual notification icon are both
// available. Never hide the desktop while registration is pending or failed.
func (m *Manager) Ready() bool {
	return m != nil && !m.quitting.Load() && m.trayHwnd.Load() != 0 && m.registered.Load()
}

func (m *Manager) interceptClose() bool {
	if m.quitting.Load() {
		return false
	}
	if m.Ready() && m.shouldHide != nil && m.shouldHide() {
		return true
	}
	// Gio can still cancel the closing event. The WebView host expects
	// shutdown before its original window procedure handles WM_CLOSE.
	if !m.managedClose.Load() {
		m.callShutdown()
	}
	return false
}

func (m *Manager) registerIcon(hwnd uintptr) bool {
	return m.addIcon(hwnd, smallAppIcon(), func(nid *notifyIconDataW) bool {
		ok, _, _ := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(nid)))
		return ok != 0
	})
}

func (m *Manager) addIcon(hwnd, icon uintptr, add func(*notifyIconDataW) bool) bool {
	if hwnd == 0 || icon == 0 || m.quitting.Load() {
		return false
	}
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd, nid.UID = hwnd, 1
	nid.UFlags = nifMessage | nifIcon | nifTip
	nid.UCallbackMessage = wmTrayCallback
	nid.HIcon = icon
	copyTip(&nid.SzTip, m.tooltip)
	m.registered.Store(add(&nid))
	// Cleanup can race with Explorer processing NIM_ADD.
	if m.quitting.Load() {
		m.removeIcon(hwnd)
	}
	return m.Ready()
}

func (m *Manager) removeIcon(hwnd uintptr) {
	if !m.registered.Swap(false) {
		return
	}
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd, nid.UID = hwnd, 1
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

// Start launches the Win32 system tray icon and message pump on its own OS thread.
func (m *Manager) Start(tooltip string) {
	if m.quitting.Load() || !m.started.CompareAndSwap(false, true) {
		return
	}
	m.tooltip = tooltip
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		hInst, _, _ := procGetModuleHandleW.Call(0)
		clsName, _ := windows.UTF16PtrFromString(singleinstance.TrayWindowClass)
		taskbar, _ := windows.UTF16PtrFromString("TaskbarCreated")
		msgID, _, _ := procRegisterMsgW.Call(uintptr(unsafe.Pointer(taskbar)))
		m.taskbarCreated = uint32(msgID)

		wc := wndClassExW{
			CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			LpfnWndProc:   trayCallback(),
			HInstance:     hInst,
			LpszClassName: clsName,
		}
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

		hwnd, _, _ := procCreateWindowExW.Call(
			0,
			uintptr(unsafe.Pointer(clsName)),
			uintptr(unsafe.Pointer(clsName)),
			0, 0, 0, 0, 0,
			0, 0, hInst, 0,
		)
		if hwnd == 0 {
			return
		}
		m.trayHwnd.Store(hwnd)
		defer m.trayHwnd.Store(0)
		defer m.removeIcon(hwnd)
		if m.quitting.Load() {
			procPostMessageW.Call(hwnd, wmClose, 0, 0)
		} else {
			m.registerIcon(hwnd)
		}

		var message msg
		for {
			ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
			if int32(ret) <= 0 {
				break
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&message)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&message)))
		}
	}()
}

// AttachMainWindow runs on the UI thread for either WebView2 or Gio. A
// repeated view event must not install our subclass as its own predecessor.
func (m *Manager) AttachMainWindow(hwnd uintptr) {
	if hwnd == 0 || m.quitting.Load() || m.mainHwnd.Swap(hwnd) == hwnd {
		return
	}
	m.hidden.Store(nil)
	big := bigAppIcon()
	small := smallAppIcon()
	const (
		wmSetIcon = 0x0080
		iconSmall = 0
		iconBig   = 1
	)
	procSendMessageW.Call(hwnd, wmSetIcon, iconBig, big)
	procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, small)

	orig, _, _ := procSetWindowLongPtrW.Call(hwnd, gwlpWndProc, mainCallback())
	m.origWndProc.Store(orig)
}

// SetOnShow also catches restoration via a second instance using ShowWindow.
func (m *Manager) SetOnShow(fn func()) { m.onShow.Store(&fn) }

// Native toolkits handle DPI and decide whether to cancel a pending close.
func (m *Manager) UseNativeClose() { m.managedClose.Store(true) }

const (
	retireIdle = iota
	retirePosted
	retiring
)

// Each hide gets a fresh identity, even if Windows reuses the same HWND.
// No lock may span CallWindowProcW: it can dispatch WM_NCDESTROY recursively
// or wait for Gio to accept or abort a close.
type hiddenWindow struct {
	hwnd, serial uintptr
	phase        atomic.Uint32
	reopened     atomic.Bool
}

func (m *Manager) markHidden(hwnd uintptr) {
	if m.managedClose.Load() {
		m.hidden.Store(&hiddenWindow{hwnd: hwnd, serial: m.hideSerial.Add(1)})
	}
}

func (m *Manager) detached(hwnd uintptr) {
	if m.mainHwnd.CompareAndSwap(hwnd, 0) {
		if h := m.hidden.Load(); h != nil && h.hwnd == hwnd {
			m.hidden.CompareAndSwap(h, nil)
		}
	}
}

func (m *Manager) canRetire(h *hiddenWindow) bool {
	return h != nil && h.hwnd != 0 && m.managedClose.Load() && m.Ready() && m.mainHwnd.Load() == h.hwnd &&
		m.hidden.Load() == h && !h.reopened.Load()
}

// RetireHidden posts a request only. A close is never sent synchronously
// from the timer or tray thread.
func (m *Manager) RetireHidden() {
	m.postRetire(func(hwnd, serial uintptr) bool {
		ok, _, _ := procPostMessageW.Call(hwnd, wmRetireHidden, serial, 0)
		return ok != 0
	})
}

// Retiring distinguishes an idle close from an ordinary WM_CLOSE while the
// original procedure waits for Gio's ClosingEvent decision. A concurrent
// show can already have changed the host's visibility flag at this point.
func (m *Manager) Retiring() bool { return m.forwardingClose.Load() }

func (m *Manager) postRetire(post func(hwnd, serial uintptr) bool) {
	h := m.hidden.Load()
	if !m.canRetire(h) || !h.phase.CompareAndSwap(retireIdle, retirePosted) {
		return
	}
	if !post(h.hwnd, h.serial) {
		h.phase.CompareAndSwap(retirePosted, retireIdle)
	}
}

func (m *Manager) retire(hwnd, serial uintptr, visible func() bool, closeOriginal func() uintptr) uintptr {
	h := m.hidden.Load()
	if h == nil || h.hwnd != hwnd || h.serial != serial || !h.phase.CompareAndSwap(retirePosted, retiring) {
		return 0
	}
	defer func() {
		h.phase.Store(retireIdle)
		// A show may have arrived while Gio was handling ClosingEvent. If
		// Gio vetoed the close the old window, not a replacement, must show.
		if h.reopened.Load() && m.hidden.Load() == h && m.mainHwnd.Load() == hwnd && !visible() {
			go m.ShowMainWindow()
		}
	}()
	if visible() || !m.canRetire(h) {
		return 0
	}
	m.forwardingClose.Store(true)
	defer m.forwardingClose.Store(false)
	return closeOriginal()
}

func (m *Manager) cancelRetire() bool {
	if h := m.hidden.Load(); h != nil {
		h.reopened.Store(true)
		return h.phase.Load() == retiring
	}
	return false
}

func (m *Manager) notifyShow() {
	if fn := m.onShow.Load(); fn != nil && *fn != nil && !m.quitting.Load() {
		(*fn)()
	}
}

func (m *Manager) requestShow() {
	// Invalidate the pending close now, before scheduling cross-thread Win32 work.
	m.cancelRetire()
	go m.ShowMainWindow()
}

func (m *Manager) ShowMainWindow() {
	if m.quitting.Load() {
		return
	}
	closing := m.cancelRetire()
	hwnd := m.mainHwnd.Load()
	if hwnd == 0 || closing {
		if m.managedClose.Load() {
			m.notifyShow()
		}
		return
	}
	procShowWindow.Call(hwnd, swRestore)
	procSetForegroundWindow.Call(hwnd)
}

func (m *Manager) HideMainWindow() {
	hwnd := m.mainHwnd.Load()
	if hwnd == 0 || !m.Ready() {
		return
	}
	m.markHidden(hwnd)
	procShowWindow.Call(hwnd, swHide)
}

func (m *Manager) NotifyBalloon(title, info string) {
	hwnd := m.trayHwnd.Load()
	if hwnd == 0 || !m.Ready() {
		return
	}
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = hwnd
	nid.UID = 1
	nid.UFlags = nifInfo
	nid.DwInfoFlags = 0x00000001 // NIIF_INFO
	copyUTF16(nid.SzInfoTitle[:], title)
	copyUTF16(nid.SzInfo[:], info)
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (m *Manager) Cleanup() {
	if m.quitting.Swap(true) {
		return
	}
	if hwnd := m.trayHwnd.Load(); hwnd != 0 {
		m.removeIcon(hwnd)
		procPostMessageW.Call(hwnd, wmClose, 0, 0)
	}
}

func (m *Manager) callShutdown() {
	if m != nil {
		if fn := m.onShutdown.Load(); fn != nil && *fn != nil {
			(*fn)()
		}
	}
}

func mainSubclassWndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	m := activeManager.Load()
	var orig uintptr
	if m != nil {
		// Snapshot before detaching: the original handler must receive this
		// final message even if a replacement window is attached immediately.
		orig = m.origWndProc.Load()
		if uMsg == wmNCDestroy {
			m.detached(hwnd)
		}
		if uMsg == wmRetireHidden && m.managedClose.Load() {
			if orig == 0 || lParam != 0 {
				return 0
			}
			return m.retire(hwnd, wParam, func() bool {
				visible, _, _ := procIsWindowVisible.Call(hwnd)
				return visible != 0
			}, func() uintptr {
				ret, _, _ := procCallWindowProcW.Call(orig, hwnd, wmClose, 0, 0)
				return ret
			})
		}
	}
	const wmShowWindow = 0x0018
	const wmWindowPosChanged = 0x0047
	if m != nil && !m.quitting.Load() && (uMsg == wmShowWindow || uMsg == wmWindowPosChanged) {
		// SW_RESTORE need not issue WM_SHOWWINDOW on every Windows version.
		visible := wParam != 0
		if uMsg == wmWindowPosChanged {
			v, _, _ := procIsWindowVisible.Call(hwnd)
			visible = v != 0
		}
		if visible && m.mainHwnd.Load() == hwnd {
			m.cancelRetire()
			m.notifyShow()
		}
	}
	if m != nil && uMsg == wmEndSession {
		if wParam != 0 {
			m.callShutdown()
		}
		return 0
	}
	if uMsg == wmDpiChanged && lParam != 0 && (m == nil || !m.managedClose.Load()) {
		var rect struct{ Left, Top, Right, Bottom int32 }
		procMoveMemory.Call(uintptr(unsafe.Pointer(&rect)), lParam, unsafe.Sizeof(rect))
		procSetWindowPos.Call(hwnd, 0,
			uintptr(rect.Left), uintptr(rect.Top),
			uintptr(rect.Right-rect.Left), uintptr(rect.Bottom-rect.Top),
			swpNoZOrder|swpNoActivate)
		return 0
	}
	if m != nil && uMsg == wmClose && m.interceptClose() {
		m.markHidden(hwnd)
		procShowWindow.Call(hwnd, swHide)
		go m.NotifyBalloon("Proxy Box 仍在后台运行", "双击托盘图标可重新打开面板，右键可快速免 TUN 启动 IDE")
		return 0
	}
	if orig != 0 {
		ret, _, _ := procCallWindowProcW.Call(orig, hwnd, uintptr(uMsg), wParam, lParam)
		return ret
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
	return ret
}

func trayWndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	m := activeManager.Load()
	if m != nil && m.taskbarCreated != 0 && uMsg == m.taskbarCreated {
		// Explorer restarted. A failed re-registration must not strand a
		// hidden window. Show it from outside this window procedure.
		wasReady := m.registered.Swap(false)
		ready := m.registerIcon(hwnd)
		if !m.quitting.Load() && (!ready && wasReady || m.managedClose.Load() && m.mainHwnd.Load() == 0) {
			m.requestShow()
		}
		return 0
	}
	switch uMsg {
	case singleinstance.TrayActivateMessage:
		if m != nil && m.managedClose.Load() && m.trayHwnd.Load() == hwnd && wParam == 0 && lParam == 0 {
			m.requestShow()
		}
		return 0
	case wmClose:
		// This window may be the only live activation endpoint. Only the
		// native host's Cleanup should retire it, never an activation sender.
		if m != nil && m.managedClose.Load() && !m.quitting.Load() {
			return 0
		}
	case wmEndSession:
		if wParam != 0 {
			m.callShutdown()
		}
		return 0
	case wmTrayCallback:
		switch uint32(lParam) {
		case wmLButtonUp, wmLButtonDblClk:
			if m != nil {
				m.requestShow()
			}
			return 0
		case wmRButtonUp:
			showContextMenu(hwnd)
			return 0
		}
	case wmCommand:
		if m != nil && !m.managedClose.Load() {
			m.menuAction(int(wParam & 0xffff))
		}
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
	return ret
}

func showContextMenu(hwnd uintptr) {
	items := StandardItems()
	m := activeManager.Load()
	if m != nil {
		m.menuMu.Lock()
		fn := m.menuFn
		m.menuMu.Unlock()
		if fn != nil {
			if built := fn(); len(built) > 0 {
				items = built
			}
		}
		m.rememberArgs(items)
	}

	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)
	appendMenuItems(hMenu, items)

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(hwnd)
	flags := uintptr(tpmRightBtn | tpmBottomAlg)
	managed := m != nil && m.managedClose.Load()
	if managed {
		// Only selections made in this popup can dispatch native actions.
		flags |= tpmReturnCmd | tpmNoNotify
	}
	id, _, _ := procTrackPopupMenu.Call(hMenu, flags, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	if managed && id != 0 {
		m.menuAction(int(id))
	}
}

func (m *Manager) menuAction(id int) {
	if m.quitting.Load() || m.onAction == nil {
		return
	}
	if id == MenuShowWindow || id == MenuQuit {
		m.cancelRetire()
	}
	m.menuMu.Lock()
	arg := m.menuArgs[id]
	m.menuMu.Unlock()
	go m.onAction(id, arg)
}

func (m *Manager) rememberArgs(items []MenuItem) {
	args := map[int]string{}
	collectMenuArgs(items, args)
	m.menuMu.Lock()
	m.menuArgs = args
	m.menuMu.Unlock()
}

func appendMenuItems(hMenu uintptr, items []MenuItem) {
	for _, item := range items {
		if item.Separator {
			procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
			continue
		}
		if len(item.Children) > 0 {
			sub, _, _ := procCreatePopupMenu.Call()
			if sub == 0 {
				continue
			}
			appendMenuItems(sub, item.Children)
			ptr, _ := windows.UTF16PtrFromString(item.Label)
			procAppendMenuW.Call(hMenu, mfPopup|mfString, sub, uintptr(unsafe.Pointer(ptr)))
			continue
		}
		flags := uintptr(mfString)
		if item.Checked {
			flags |= mfChecked
		}
		ptr, _ := windows.UTF16PtrFromString(item.Label)
		procAppendMenuW.Call(hMenu, flags, uintptr(item.ID), uintptr(unsafe.Pointer(ptr)))
	}
}

func copyTip(dst *[128]uint16, s string) {
	copyUTF16(dst[:], s)
}

func copyUTF16(dst []uint16, s string) {
	u := windows.StringToUTF16(s)
	n := len(u)
	if n > len(dst)-1 {
		n = len(dst) - 1
	}
	copy(dst[:n], u[:n])
	dst[n] = 0
}

func loadBigAppIcon() uintptr {
	hinst, _, _ := procGetModuleHandleW.Call(0)
	cx, _, _ := procGetSystemMetrics.Call(smCXIcon)
	cy, _, _ := procGetSystemMetrics.Call(smCYIcon)
	big := loadResourceIcon(hinst, cx, cy)
	if big == 0 {
		big = createBrandIcon(metricOr(cx, 32))
	}
	return big
}

func loadSmallAppIcon() uintptr {
	hinst, _, _ := procGetModuleHandleW.Call(0)
	sx, _, _ := procGetSystemMetrics.Call(smCXSMIcon)
	sy, _, _ := procGetSystemMetrics.Call(smCYSMIcon)
	small := loadResourceIcon(hinst, sx, sy)
	if small == 0 {
		small = createBrandIcon(metricOr(sy, 16))
	}
	return small
}

func metricOr(v uintptr, fallback int) int {
	if v == 0 {
		return fallback
	}
	return int(v)
}

func loadResourceIcon(instance, cx, cy uintptr) uintptr {
	if instance == 0 {
		return 0
	}
	h, _, _ := procLoadImageW.Call(instance, 1, imageIcon, cx, cy, 0)
	return h
}

// createBrandIcon renders the sidebar mark when the exe has no embedded icon.
func createBrandIcon(size int) uintptr {
	if size < 16 {
		size = 16
	}
	img := brandicon.Draw(size)
	bih := bitmapInfoHeader{
		BiSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		BiWidth:       int32(size),
		BiHeight:      -int32(size), // top-down DIB
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: 0, // BI_RGB
	}
	var bits unsafe.Pointer
	hColor, _, _ := procCreateDIBSection.Call(0, uintptr(unsafe.Pointer(&bih)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hColor == 0 || bits == nil {
		return 0
	}

	pixels := unsafe.Slice((*uint32)(bits), size*size)
	for y := 0; y < size; y++ {
		row := img.Pix[y*img.Stride:]
		for x := 0; x < size; x++ {
			i := x * 4
			pixels[y*size+x] = uint32(row[i+3])<<24 | uint32(row[i])<<16 | uint32(row[i+1])<<8 | uint32(row[i+2])
		}
	}

	maskBytes := make([]byte, ((size+31)/32)*4*size)
	hMask, _, _ := procCreateBitmap.Call(uintptr(size), uintptr(size), 1, 1, uintptr(unsafe.Pointer(&maskBytes[0])))

	ii := iconInfo{
		FIcon:    1,
		HbmMask:  hMask,
		HbmColor: hColor,
	}
	hIcon, _, _ := procCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	if hMask != 0 {
		procDeleteObject.Call(hMask)
	}
	if hColor != 0 {
		procDeleteObject.Call(hColor)
	}
	return hIcon
}
