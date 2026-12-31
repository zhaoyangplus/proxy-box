//go:build darwin && cgo && !webonly && !gio

package tray

import "C"

//export pbTrayInvoke
func pbTrayInvoke(id C.int) {
	if active != nil {
		active.host.Invoke(int(id))
	}
}

//export pbTrayShow
func pbTrayShow() {
	if active != nil {
		active.host.Invoke(MenuShowWindow)
	}
}

//export pbTrayRebuild
func pbTrayRebuild() {
	if rebuilding || active == nil {
		return
	}
	rebuilding = true
	defer func() { rebuilding = false }()
	addDarwin(nil, active.host.Items())
}
