//go:build linux

package core

import (
	"context"
	"os/exec"
	"syscall"
	"time"

	"proxy-box/internal/brand"
	"proxy-box/internal/masq"
)

func commandHidden(ctx context.Context, name string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, name, args...)
}

func startChild(binary, workDir, logPath string, args []string) (*running, error) {
	logf, err := openLog(logPath)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(binary, args...)
	cmd.Dir = workDir
	attachLog(cmd, logf)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid:   true,
		Pdeathsig: syscall.SIGKILL,
	}
	if err := cmd.Start(); err != nil {
		closeLog(logf)
		return nil, err
	}
	r := beginRun(cmd, workDir, logPath, logf, 0)
	masq.KeepChildComm(cmd.Process.Pid, brand.Current().CoreCommName, r.done)
	return r, nil
}

func cleanupRun(r *running) {
	if r == nil {
		return
	}
	r.stopMonitor()
	if r.cmd != nil && r.cmd.Process != nil && r.done != nil {
		pid := r.cmd.Process.Pid
		_ = syscall.Kill(-pid, syscall.SIGTERM)
		select {
		case <-r.done:
		case <-time.After(2 * time.Second):
			_ = syscall.Kill(-pid, syscall.SIGKILL)
			waitRun(r, 5*time.Second)
		}
	}
	closeRunLog(r)
}

func visibleWindowCount(pid int) int { return 0 }

func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}
