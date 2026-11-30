//go:build linux

package updater

import (
	"os/exec"
	"path/filepath"
	"syscall"
)

func spawnUpdated(exePath string) error {
	cmd := exec.Command(exePath, "--restarted")
	cmd.Dir = filepath.Dir(exePath)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}
