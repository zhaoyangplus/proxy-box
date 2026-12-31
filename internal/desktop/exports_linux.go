//go:build linux && cgo && !webonly && !gio

package desktop

import "C"

//export pbDesktopHideOnClose
func pbDesktopHideOnClose() C.int {
	if gtkCurrent != nil && gtkCurrent.opt.OnCloseHide != nil && gtkCurrent.opt.OnCloseHide() {
		return 1
	}
	return 0
}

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
