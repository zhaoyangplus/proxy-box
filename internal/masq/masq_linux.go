//go:build linux

package masq

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"proxy-box/internal/brand"
)

// Init sets the Linux thread comm name and overwrites argv[0..n] in place before flag.Parse.
func Init(title string) {
	title = strings.TrimSpace(title)
	if title == "" {
		return
	}
	setComm(title)
	setArgv(title)
}

func setComm(name string) {
	var buf [16]byte
	copy(buf[:15], name)
	_ = unix.Prctl(unix.PR_SET_NAME, uintptr(unsafe.Pointer(&buf[0])), 0, 0, 0)
}

func setArgv(title string) {
	if len(os.Args) == 0 || len(os.Args[0]) == 0 {
		return
	}
	env := os.Environ()
	start := unsafe.Pointer(unsafe.StringData(os.Args[0]))

	total := 0
	for _, a := range os.Args {
		total += len(a) + 1
	}
	for _, e := range env {
		total += len(e) + 1
	}
	if total <= len(title)+1 {
		return
	}

	mem := unsafe.Slice((*byte)(start), total)
	clear(mem)
	copy(mem, title)

	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			_ = os.Setenv(k, v)
		}
	}
}

// EnsureRelocated copies the running executable to the configured target directory
// and replaces the current process image via execve while preserving PID.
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
	_ = os.Setenv(relaunchedEnv, "1")
	title := strings.TrimSpace(prof.HostProcessTitle)
	if title == "" {
		title = filepath.Base(dst)
	}
	argv := append([]string{title}, os.Args[1:]...)
	return unix.Exec(dst, argv, os.Environ())
}

// KeepChildComm writes name to /proc/<pid>/comm and refreshes it periodically until done closes.
func KeepChildComm(pid int, name string, done <-chan struct{}) {
	if pid <= 0 || !isValidProcName(name) {
		return
	}
	if len(name) > 15 {
		name = name[:15]
	}
	commPath := fmt.Sprintf("/proc/%d/comm", pid)
	payload := []byte(name + "\n")
	_ = os.WriteFile(commPath, payload, 0o644)

	go func() {
		tick := time.NewTicker(10 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				if err := os.WriteFile(commPath, payload, 0o644); err != nil {
					return
				}
			}
		}
	}()
}
