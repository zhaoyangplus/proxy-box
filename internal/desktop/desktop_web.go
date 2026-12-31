//go:build webonly || (darwin && !cgo) || (linux && !cgo) || (gio && !windows)

package desktop

import (
	"fmt"
	"os"
)

func Native() bool { return false }

func New(WindowOptions) (App, error) {
	return nil, ErrNoNative
}

func Alert(title, message string, isError bool) {
	kind := "notice"
	if isError {
		kind = "error"
	}
	fmt.Fprintf(os.Stderr, "%s: %s: %s\n", kind, title, message)
}

func Browse(string, []FileFilter) (string, error) {
	return "", ErrManualPath
}
