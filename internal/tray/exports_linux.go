//go:build linux && cgo && !webonly && !gio

package tray

import "C"

//export pbTrayWake
func pbTrayWake(kind C.int) {
	if active == nil {
		return
	}
	if kind == 2 {
		popMenu(active)
		return
	}
	active.host.Invoke(MenuShowWindow)
}

//export pbTrayClicked
func pbTrayClicked(id C.int) {
	if active != nil {
		active.host.Invoke(int(id))
	}
}
