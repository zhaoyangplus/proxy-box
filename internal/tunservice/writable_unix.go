//go:build !windows

package tunservice

import "os"

func worldWritable(path string, mode os.FileMode) bool {
	_ = path
	return mode&0o002 != 0
}
