//go:build darwin

package masq

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"

	"proxy-box/internal/brand"
)

// Init is a no-op on macOS where process naming comes from the executable or bundle metadata.
func Init(string) {}

// EnsureRelocated relocates standalone CLI binaries to the target directory via unix.Exec.
// App bundles (.app/Contents/MacOS/...) are left in place.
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
	src := self
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		src = resolved
	}
	if strings.Contains(filepath.ToSlash(src), ".app/Contents/MacOS/") {
		return nil
	}
	if sameExecutablePath(src, dst) {
		return nil
	}
	if err := atomicCopyFile(src, dst, 0o755); err != nil {
		return err
	}
	copySiblingCoreIfPresent(filepath.Dir(src), filepath.Dir(dst), prof.CoreBinaryName, 0o755)
	_ = os.Setenv(relaunchedEnv, "1")
	title := strings.TrimSpace(prof.HostProcessTitle)
	if title == "" {
		title = filepath.Base(dst)
	}
	argv := append([]string{title}, os.Args[1:]...)
	return unix.Exec(dst, argv, os.Environ())
}

// KeepChildComm is a no-op on macOS.
func KeepChildComm(int, string, <-chan struct{}) {}
