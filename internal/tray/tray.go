//go:build windows && !webonly

package tray

import (
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"proxy-box/internal/brandicon"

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
	trayHwnd    uintptr
	mainHwnd    uintptr
	origWndProc uintptr
	hIcon       uintptr
	onAction    func(menuID int, arg string)
	shouldHide  func() bool
	onShow      func()
	onShutdown  func()
	quitting    bool

	menuMu   sync.Mutex
	menuFn   func() []MenuItem
	menuArgs map[int]string
}

var globalMgr *Manager

func NewManager(onAction func(menuID int, arg string), shouldHideOnClose func() bool) *Manager {
	m := &Manager{
		onAction:   onAction,
		shouldHide: shouldHideOnClose,
	}
	globalMgr = m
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
	m.onShutdown = fn
}

// Start launches the Win32 system tray icon and message pump on its own OS thread.
func (m *Manager) Start(tooltip string) {
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		hInst, _, _ := procGetModuleHandleW.Call(0)
		clsName, _ := windows.UTF16PtrFromString("ProxyBoxTrayClass")

		wc := wndClassExW{
			CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			LpfnWndProc:   syscall.NewCallback(trayWndProc),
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
		m.trayHwnd = hwnd
		m.hIcon = loadSmallAppIcon()

		var nid notifyIconDataW
		nid.CbSize = uint32(unsafe.Sizeof(nid))
		nid.HWnd = hwnd
		nid.UID = 1
		nid.UFlags = nifMessage | nifIcon | nifTip
		nid.UCallbackMessage = wmTrayCallback
		nid.HIcon = m.hIcon
		copyTip(&nid.SzTip, tooltip)

		procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))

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

// AttachMainWindow sets the custom icon on the WebView2 window and intercepts WM_CLOSE
// so clicking [X] hides to tray when MinimizeToTray is enabled.
func (m *Manager) AttachMainWindow(hwnd uintptr) {
	m.mainHwnd = hwnd
	if hwnd == 0 {
		return
	}
	big := loadBigAppIcon()
	small := m.hIcon
	if small == 0 {
		small = loadSmallAppIcon()
		m.hIcon = small
	}
	const (
		wmSetIcon = 0x0080
		iconSmall = 0
		iconBig   = 1
	)
	procSendMessageW.Call(hwnd, wmSetIcon, iconBig, big)
	procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, small)

	cb := syscall.NewCallback(mainSubclassWndProc)
	orig, _, _ := procSetWindowLongPtrW.Call(hwnd, gwlpWndProc, cb)
	m.origWndProc = orig
}

// SetOnShow also catches restoration via a second instance using ShowWindow.
func (m *Manager) SetOnShow(fn func()) { m.onShow = fn }

func (m *Manager) ShowMainWindow() {
	if m.mainHwnd == 0 {
		return
	}
	procShowWindow.Call(m.mainHwnd, swRestore)
	procSetForegroundWindow.Call(m.mainHwnd)
}

func (m *Manager) HideMainWindow() {
	if m.mainHwnd == 0 {
		return
	}
	procShowWindow.Call(m.mainHwnd, swHide)
}

func (m *Manager) NotifyBalloon(title, info string) {
	if m.trayHwnd == 0 {
		return
	}
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = m.trayHwnd
	nid.UID = 1
	nid.UFlags = nifInfo
	nid.DwInfoFlags = 0x00000001 // NIIF_INFO
	copyUTF16(nid.SzInfoTitle[:], title)
	copyUTF16(nid.SzInfo[:], info)
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (m *Manager) Cleanup() {
	m.quitting = true
	if m.trayHwnd != 0 {
		var nid notifyIconDataW
		nid.CbSize = uint32(unsafe.Sizeof(nid))
		nid.HWnd = m.trayHwnd
		nid.UID = 1
		procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
		procPostMessageW.Call(m.trayHwnd, wmDestroy, 0, 0)
	}
}

func callShutdown() {
	if globalMgr != nil && globalMgr.onShutdown != nil {
		globalMgr.onShutdown()
	}
}

func mainSubclassWndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	const wmShowWindow = 0x0018
	const wmWindowPosChanged = 0x0047
	if globalMgr != nil && globalMgr.onShow != nil && !globalMgr.quitting {
		// SW_RESTORE need not issue WM_SHOWWINDOW on every Windows version.
		if uMsg == wmShowWindow && wParam != 0 {
			globalMgr.onShow()
		} else if uMsg == wmWindowPosChanged {
			if visible, _, _ := procIsWindowVisible.Call(hwnd); visible != 0 {
				globalMgr.onShow()
			}
		}
	}
	if globalMgr != nil && uMsg == wmEndSession {
		if wParam != 0 {
			callShutdown()
		}
		return 0
	}
	if uMsg == wmDpiChanged && lParam != 0 {
		var rect struct{ Left, Top, Right, Bottom int32 }
		procMoveMemory.Call(uintptr(unsafe.Pointer(&rect)), lParam, unsafe.Sizeof(rect))
		procSetWindowPos.Call(hwnd, 0,
			uintptr(rect.Left), uintptr(rect.Top),
			uintptr(rect.Right-rect.Left), uintptr(rect.Bottom-rect.Top),
			swpNoZOrder|swpNoActivate)
		return 0
	}
	if globalMgr != nil && uMsg == wmClose && !globalMgr.quitting {
		if globalMgr.shouldHide != nil && globalMgr.shouldHide() {
			procShowWindow.Call(hwnd, swHide)
			globalMgr.NotifyBalloon("Proxy Box 仍在后台运行", "双击托盘图标可重新打开面板，右键可快速免 TUN 启动 IDE")
			return 0
		}
		callShutdown()
	}
	if globalMgr != nil && globalMgr.origWndProc != 0 {
		ret, _, _ := procCallWindowProcW.Call(globalMgr.origWndProc, hwnd, uintptr(uMsg), wParam, lParam)
		return ret
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
	return ret
}

func trayWndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	switch uMsg {
	case wmEndSession:
		if wParam != 0 {
			callShutdown()
		}
		return 0
	case wmTrayCallback:
		switch uint32(lParam) {
		case wmLButtonUp, wmLButtonDblClk:
			if globalMgr != nil {
				globalMgr.ShowMainWindow()
			}
			return 0
		case wmRButtonUp:
			showContextMenu(hwnd)
			return 0
		}
	case wmCommand:
		id := int(wParam & 0xffff)
		if globalMgr != nil && globalMgr.onAction != nil {
			globalMgr.menuMu.Lock()
			arg := globalMgr.menuArgs[id]
			fn := globalMgr.onAction
			globalMgr.menuMu.Unlock()
			go fn(id, arg)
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
	if globalMgr != nil {
		globalMgr.menuMu.Lock()
		fn := globalMgr.menuFn
		globalMgr.menuMu.Unlock()
		if fn != nil {
			if built := fn(); len(built) > 0 {
				items = built
			}
		}
		globalMgr.rememberArgs(items)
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
	procTrackPopupMenu.Call(hMenu, tpmRightBtn|tpmBottomAlg, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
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
