//go:build !windows

package tunservice

import (
	"os"
	"path/filepath"
)

func WriteTokenFile(path string, token []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, token, 0o600); err != nil {
		return err
	}
	if os.Geteuid() == 0 {
		if uid := ownerUID(filepath.Dir(path)); uid >= 0 {
			_ = os.Chown(path, uid, -1)
		}
	}
	return nil
}
