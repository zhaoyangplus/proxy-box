//go:build !linux

package core

func tunCapsReady(string) bool { return false }
