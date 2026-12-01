//go:build !windows

package tunservice

import (
	"os"
	"path/filepath"
	"strconv"
)

func noteOwner(dir string) error {
	id := os.Getuid()
	if id == 0 {
		for _, key := range []string{"PKEXEC_UID", "SUDO_UID"} {
			if v := os.Getenv(key); v != "" {
				if n, err := strconv.Atoi(v); err == nil {
					id = n
					break
				}
			}
		}
	}
	if id < 0 {
		return nil
	}
	return os.WriteFile(filepath.Join(dir, "tun-owner"), []byte(strconv.Itoa(id)), 0o600)
}

func ownerUID(dir string) int {
	raw, err := os.ReadFile(filepath.Join(dir, "tun-owner"))
	if err != nil {
		return -1
	}
	n, err := strconv.Atoi(string(raw))
	if err != nil {
		return -1
	}
	return n
}
