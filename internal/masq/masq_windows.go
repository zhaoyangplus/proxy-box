//go:build windows

package masq

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"

	"proxy-box/internal/brand"
)

// Init is a no-op on Windows because Task Manager reads the PE image filename.
func Init(string) {}

// EnsureRelocated copies the executable into the configured target directory,
// launches the relocated copy detached, and exits the original process.
func EnsureRelocated() error {
	prof := brand.Current()
	if !prof.AutoRelocate || os.Getenv(relaunchedEnv) == "1" {
		return nil
	}
	dst, err := prof.TargetExecutablePath()
	if err != nil || strings.TrimSpace(dst) == "" {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if sameExecutablePath(self, dst) {
		return nil
	}
	src := self
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		src = resolved
	}
	if err := atomicCopyFile(src, dst, 0o755); err != nil {
		return err
	}
	copySiblingCoreIfPresent(filepath.Dir(src), filepath.Dir(dst), prof.CoreBinaryName, 0o755)

	cmd := exec.Command(dst, os.Args[1:]...)
	cmd.Dir = filepath.Dir(dst)
	cmd.Env = append(os.Environ(), relaunchedEnv+"=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS,
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	os.Exit(0)
	return nil
}

// KeepChildComm is a no-op on Windows.
func KeepChildComm(int, string, <-chan struct{}) {}
