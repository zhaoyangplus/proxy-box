//go:build !windows

package core

import "os"

func moveReplace(src, dest string) error {
	return os.Rename(src, dest)
}
