//go:build gio && !windows && !webonly

package nativeui

func (u *Window) platformEvent(any) {}
