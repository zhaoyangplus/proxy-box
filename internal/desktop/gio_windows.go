//go:build windows && gio && !webonly

package desktop

// Gio owns its own window. Keep the Win32 file picker and alert helpers.
func Native() bool                   { return false }
func New(WindowOptions) (App, error) { return nil, ErrNoNative }
