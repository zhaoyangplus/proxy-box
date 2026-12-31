//go:build darwin && cgo && !webonly && !gio

package desktop

import "C"

//export pbDesktopDrain
func pbDesktopDrain() {
	if cocoaCurrent == nil {
		return
	}
	cocoaCurrent.mu.Lock()
	q := cocoaCurrent.q
	cocoaCurrent.q = nil
	cocoaCurrent.mu.Unlock()
	for _, fn := range q {
		if fn != nil {
			fn()
		}
	}
}

//export pbDesktopHideOnClose
func pbDesktopHideOnClose() C.int {
	if cocoaCurrent == nil || cocoaCurrent.opt.OnCloseHide == nil {
		return 0
	}
	if cocoaCurrent.opt.OnCloseHide() {
		return 1
	}
	return 0
}
