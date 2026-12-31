//go:build windows && !webonly && !gio

package desktop

import "github.com/jchv/go-webview2"

type winApp struct {
	w   webview2.WebView
	opt WindowOptions
}

func Native() bool { return true }

func New(opt WindowOptions) (App, error) {
	enablePerMonitorV2()
	if opt.Width <= 0 {
		opt.Width = defaultWindowWidth
	}
	if opt.Height <= 0 {
		opt.Height = defaultWindowHeight
	}
	opt.Width, opt.Height = primaryWindowSize(opt.Width, opt.Height)
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  opt.DataDir,
		WindowOptions: webview2.WindowOptions{
			Title:  opt.Title,
			Width:  uint(opt.Width),
			Height: uint(opt.Height),
			IconId: 1,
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

var _ App = (*winApp)(nil)
