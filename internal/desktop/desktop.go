package desktop

import (
	"errors"
	"strings"
)

// FileFilter is one name and pattern pair for a file dialog.
// Pattern uses Windows rules, for example "*.exe;*.zip".
type FileFilter struct {
	Name    string
	Pattern string
}

// WindowOptions is the native window definition.
// OnCloseHide reports whether closing the window should hide it.
type WindowOptions struct {
	Title       string
	Width       int
	Height      int
	URL         string
	DataDir     string
	OnCloseHide func() bool
}

// App is the native window. Web builds do not construct one.
type App interface {
	Run() error
	Dispatch(fn func())
	Terminate()
	Show()
	Hide()
	Navigate(url string)
	OpenFileDialog(title string, filters []FileFilter) (string, error)
	Alert(title, message string, isError bool)
}

var (
	ErrNoNative       = errors.New("native window is unavailable")
	ErrWebViewRuntime = errors.New("webview2 runtime is missing")
	ErrFileDialog     = errors.New("file dialog is unavailable")
	ErrManualPath     = errors.New("浏览器模式请手动粘贴路径")
)

func splitGlobs(pattern string) []string {
	var out []string
	for _, part := range strings.Split(pattern, ";") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func extensions(pattern string) []string {
	var out []string
	for _, glob := range splitGlobs(pattern) {
		ext := strings.TrimPrefix(glob, "*.")
		ext = strings.TrimPrefix(ext, ".")
		if ext == "" || ext == "*" || strings.Contains(ext, "*") {
			continue
		}
		out = append(out, ext)
	}
	return out
}
