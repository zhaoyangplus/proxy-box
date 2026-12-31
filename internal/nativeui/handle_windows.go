//go:build gio && windows && !webonly

package nativeui

import "gioui.org/app"

func (u *Window) platformEvent(ev any) {
	if e, ok := ev.(app.Win32ViewEvent); ok && e.HWND != 0 && u.host.Attach != nil {
		u.win.Run(func() { u.host.Attach(e.HWND) })
	}
}
