//go:build windows

package main

import "syscall"

func fileDialogFilter(desc, pattern string) []uint16 {
	return append(append(utf16Z(desc), utf16Z(pattern)...), 0)
}

func utf16Z(s string) []uint16 {
	u, err := syscall.UTF16FromString(s)
	if err != nil {
		return []uint16{0}
	}
	return u
}
