package tunservice

import (
	"os"
	"os/exec"
	"path/filepath"
)

func commandForCore(binary, coreDir string) (*exec.Cmd, *os.File, error) {
	logf, err := os.OpenFile(filepath.Join(coreDir, "mihomo.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, nil, err
	}
	cmd := exec.Command(binary, "-d", coreDir, "-f", filepath.Join(coreDir, "config.yaml"))
	cmd.Dir = coreDir
	cmd.Stdout = logf
	cmd.Stderr = logf
	hideWindow(cmd)
	return cmd, logf, nil
}
