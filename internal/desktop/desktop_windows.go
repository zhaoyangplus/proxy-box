//go:build windows && !webonly

package desktop

import (
	"unsafe"

	"github.com/jchv/go-webview2"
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
)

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

type winApp struct {
	w   webview2.WebView
	opt WindowOptions
}

func Native() bool { return true }

func New(opt WindowOptions) (App, error) {
	if opt.Width <= 0 {
		opt.Width = 1180
	}
	if opt.Height <= 0 {
		opt.Height = 780
	}
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  opt.DataDir,
		WindowOptions: webview2.WindowOptions{
			Title:  opt.Title,
			Width:  uint(opt.Width),
			Height: uint(opt.Height),
			Center: true,
		},
	})
	if w == nil {
		return nil, ErrWebViewRuntime
	}
	app := &winApp{w: w, opt: opt}
	if opt.URL != "" {
		w.Navigate(opt.URL)
	}
	return app, nil
}

func (a *winApp) Run() error {
	if a == nil || a.w == nil {
		return ErrNoNative
	}
	a.w.Run()
	a.Close()
	return nil
}

func (a *winApp) Close() {
	if a == nil || a.w == nil {
		return
	}
	w := a.w
	a.w = nil
	w.Destroy()
}

func (a *winApp) Dispatch(fn func()) {
	if a == nil || a.w == nil || fn == nil {
		return
	}
	a.w.Dispatch(fn)
}

func (a *winApp) Terminate() {
	if a == nil || a.w == nil {
		return
	}
	a.w.Terminate()
}

func (a *winApp) Show() { a.setVisible(swRestore, true) }

func (a *winApp) Hide() { a.setVisible(swHide, false) }

func (a *winApp) setVisible(cmd uintptr, focus bool) {
	hwnd := a.Handle()
	if hwnd == 0 {
		return
	}
	procShowWindow.Call(hwnd, cmd)
	if focus {
		procSetForegroundWindow.Call(hwnd)
	}
}

func (a *winApp) Navigate(url string) {
	if a == nil {
		return
	}
	a.opt.URL = url
	if a.w != nil && url != "" {
		a.w.Navigate(url)
	}
}

func (a *winApp) OpenFileDialog(title string, filters []FileFilter) (string, error) {
	return Browse(title, filters)
}

func (a *winApp) Alert(title, message string, isError bool) {
	Alert(title, message, isError)
}

// Handle is the HWND. The Win32 tray subclasses it to hide on close.
func (a *winApp) Handle() uintptr {
	if a == nil || a.w == nil {
		return 0
	}
	return uintptr(a.w.Window())
}

func Alert(title, message string, isError bool) {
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

func winFilter(filters []FileFilter) []uint16 {
	if len(filters) == 0 {
		return nil
	}
	var buf []uint16
	for _, f := range filters {
		name := f.Name
		if name == "" {
			name = f.Pattern
		}
		buf = append(buf, windows.StringToUTF16(name)...)
		buf = append(buf, windows.StringToUTF16(f.Pattern)...)
	}
	return append(buf, 0)
}

var _ App = (*winApp)(nil)
