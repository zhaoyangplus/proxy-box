//go:build linux && cgo && !webonly

package desktop

import "C"

//export pbDesktopDrain
func pbDesktopDrain() {
	if gtkCurrent == nil {
		return
	}
	gtkCurrent.mu.Lock()
	q := gtkCurrent.q
	gtkCurrent.q = nil
	gtkCurrent.mu.Unlock()
	for _, fn := range q {
		if fn != nil {
			fn()
		}
	}
}
