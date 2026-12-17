//go:build darwin

package core

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"proxy-box/internal/brand"
)

// corePIDFile lives in the active profile's core directory.
func corePIDFile() string { return brand.Current().CorePIDFileName }

func commandHidden(ctx context.Context, name string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, name, args...)
}

func startChild(binary, workDir, logPath string, args []string) (*running, error) {
	reapStaleMihomo(workDir)
	logf, err := openLog(logPath)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(binary, args...)
	cmd.Dir = workDir
	attachLog(cmd, logf)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		closeLog(logf)
		return nil, err
	}
	if err := writeMihomoPid(workDir, cmd.Process.Pid); err != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_, _ = cmd.Process.Wait()
		closeLog(logf)
		return nil, err
	}
	return beginRun(cmd, workDir, logPath, logf, 0), nil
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
	if r.workDir != "" {
		_ = os.Remove(filepath.Join(r.workDir, corePIDFile()))
	}
	closeRunLog(r)
}

func visibleWindowCount(pid int) int { return 0 }

func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

func writeMihomoPid(dir string, pid int) error {
	body := fmt.Sprintf("%d %d\n", pid, time.Now().Unix())
	return os.WriteFile(filepath.Join(dir, corePIDFile()), []byte(body), 0644)
}

func reapStaleMihomo(dir string) {
	path := filepath.Join(dir, corePIDFile())
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	pid, ok := parseMihomoPid(b)
	if !ok || !processAlive(pid) || !processIsMihomo(pid) {
		_ = os.Remove(path)
		return
	}
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && processAlive(pid) {
		time.Sleep(20 * time.Millisecond)
	}
	if processAlive(pid) {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
	_ = os.Remove(path)
}

func parseMihomoPid(data []byte) (int, bool) {
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0, false
	}
	pid, err := strconv.Atoi(fields[0])
	if err != nil || pid <= 0 {
		return 0, false
	}
	return pid, true
}

func processIsMihomo(pid int) bool {
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "comm=").Output()
	if err != nil {
		return false
	}
	base := filepath.Base(strings.TrimSpace(string(out)))
	return base == brand.Current().CoreBinaryName || base == brand.MihomoBinaryName
}
