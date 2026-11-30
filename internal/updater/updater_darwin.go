//go:build darwin

package updater

import (
	"os/exec"
	"path/filepath"
)

func spawnUpdated(exePath string) error {
	if app := bundlePath(exePath); app != "" {
		return exec.Command("open", "-n", app).Start()
	}
	cmd := exec.Command(exePath, "--restarted")
	cmd.Dir = filepath.Dir(exePath)
	return cmd.Start()
}
