//go:build !windows

package tunservice

import "os"

func WriteTokenFile(path string, token []byte) error {
	return os.WriteFile(path, token, 0o600)
}
