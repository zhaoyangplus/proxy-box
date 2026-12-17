package tunservice

import (
	"os"
	"os/exec"
	"path/filepath"

	"proxy-box/internal/brand"
)

func commandForCore(binary, coreDir string) (*exec.Cmd, *os.File, error) {
	var logf *os.File
	if name := brand.Current().CoreLogName; name != "" {
		var err error
		logf, err = os.OpenFile(filepath.Join(coreDir, name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return nil, nil, err
		}
	}
	cmd := exec.Command(binary, "-d", coreDir, "-f", filepath.Join(coreDir, "config.yaml"))
	// Keep the process working directory private even though the core's data
	// and configuration are passed separately as absolute paths.
	cmd.Dir = filepath.Dir(binary)
	if logf != nil {
		cmd.Stdout = logf
		cmd.Stderr = logf
	}
	hideWindow(cmd)
	return cmd, logf, nil
}
