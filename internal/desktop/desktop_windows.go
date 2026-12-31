//go:build windows && !webonly

package desktop

import (
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	swHide    = 0
	swRestore = 9

	mbIconError   = 0x10
	mbIconWarning = 0x30

	ofnExplorer      = 0x00080000
	ofnFileMustExist = 0x00001000
	ofnNoChangeDir   = 0x00000008
)

var (
	user32                  = windows.NewLazySystemDLL("user32.dll")
	comdlg32                = windows.NewLazySystemDLL("comdlg32.dll")
	procMessageBoxW         = user32.NewProc("MessageBoxW")
	procShowWindow          = user32.NewProc("ShowWindow")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procGetOpenFileNameW    = comdlg32.NewProc("GetOpenFileNameW")
	procSetDpiContext       = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetDpiAware         = user32.NewProc("SetProcessDPIAware")
	procGetDC               = user32.NewProc("GetDC")
	procReleaseDC           = user32.NewProc("ReleaseDC")
	procSystemParameters    = user32.NewProc("SystemParametersInfoW")
	gdi32                   = windows.NewLazySystemDLL("gdi32.dll")
	shcore                  = windows.NewLazySystemDLL("shcore.dll")
	procGetDeviceCaps       = gdi32.NewProc("GetDeviceCaps")
	procSetDpiAwareness     = shcore.NewProc("SetProcessDpiAwareness")
)

const (
	logPixelsX                = 88
	spiGetWorkArea            = 0x0030
	processPerMonitorDPIAware = 2
	dpiAwarenessPerMonitorV2  = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2
	defaultWindowWidth        = 1180
	defaultWindowHeight       = 780
)

var dpiOnce sync.Once

func init() { enablePerMonitorV2() }

func enablePerMonitorV2() {
	dpiOnce.Do(func() {
		if procSetDpiContext.Find() == nil {
			ret, _, _ := procSetDpiContext.Call(dpiAwarenessPerMonitorV2)
			if ret != 0 {
				return
			}
		}
		if procSetDpiAwareness.Find() == nil {
			// S_OK is 0. Find already rejected a missing export, which also returns 0.
			ret, _, _ := procSetDpiAwareness.Call(processPerMonitorDPIAware)
			if ret == 0 {
				return
			}
		}
		if procSetDpiAware.Find() == nil {
			procSetDpiAware.Call()
		}
	})
}

type winRect struct {
	Left, Top, Right, Bottom int32
}

func primaryWindowSize(logicalW, logicalH int) (int, int) {
	enablePerMonitorV2()
	dpi := 96
	hdc, _, _ := procGetDC.Call(0)
	if hdc != 0 {
		got, _, _ := procGetDeviceCaps.Call(hdc, logPixelsX)
		procReleaseDC.Call(0, hdc)
		if got > 0 {
			dpi = int(got)
		}
	}
	var area winRect
	procSystemParameters.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&area)), 0)
	workW := int(area.Right - area.Left)
	workH := int(area.Bottom - area.Top)
	return FitWindow(logicalW, logicalH, dpi, workW, workH)
}

type openFileNameW struct {
	LStructSize       uint32
	HwndOwner         uintptr
	HInstance         uintptr
	LpstrFilter       *uint16
	LpstrCustomFilter *uint16
	NMaxCustFilter    uint32
	NFilterIndex      uint32
	LpstrFile         *uint16
	NMaxFile          uint32
	LpstrFileTitle    *uint16
	NMaxFileTitle     uint32
	LpstrInitialDir   *uint16
	LpstrTitle        *uint16
	Flags             uint32
	NFileOffset       uint16
	NFileExtension    uint16
	LpstrDefExt       *uint16
	LCustData         uintptr
	LpfnHook          uintptr
	LpTemplateName    *uint16
	PvReserved        unsafe.Pointer
	DwReserved        uint32
	FlagsEx           uint32
}

func Alert(title, message string, isError bool) {
	enablePerMonitorV2()
	style := uintptr(mbIconWarning)
	if isError {
		style = mbIconError
	}
	tPtr, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	mPtr, err := windows.UTF16PtrFromString(message)
	if err != nil {
		return
	}
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(mPtr)), uintptr(unsafe.Pointer(tPtr)), style)
}

func Browse(title string, filters []FileFilter) (string, error) {
	if manualPaths {
		return "", ErrManualPath
	}
	return winBrowse(title, filters)
}

func winBrowse(titleText string, filters []FileFilter) (string, error) {
	filter := winFilter(filters)
	buf := make([]uint16, windows.MAX_PATH*2)
	title, err := windows.UTF16PtrFromString(titleText)
	if err != nil {
		return "", err
	}
	ofn := openFileNameW{
		LStructSize: uint32(unsafe.Sizeof(openFileNameW{})),
		LpstrFile:   &buf[0],
		NMaxFile:    uint32(len(buf)),
		LpstrTitle:  title,
		Flags:       ofnExplorer | ofnFileMustExist | ofnNoChangeDir,
	}
	if len(filter) > 0 {
		ofn.LpstrFilter = &filter[0]
	}
	ret, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if ret == 0 {
		return "", nil
	}
	return windows.UTF16ToString(buf), nil
}
