//go:build linux || darwin

package tunservice

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Don't block on a FIFO swapped in between Lstat and OpenFile.
const candidateOpenFlags = os.O_RDONLY | syscall.O_NONBLOCK

func createCoreStage() (string, *os.File, func(), error) {
	euid := os.Geteuid()
	base := coreStageBase(euid)
	if err := checkStageParents(base, euid); err != nil {
		return "", nil, nil, err
	}
	dir, err := os.MkdirTemp(base, "proxy-box-tun-")
	if err != nil {
		return "", nil, nil, err
	}
	path := filepath.Join(dir, BinaryName())
	remove := func() {
		_ = os.Remove(path)
		_ = os.Remove(dir)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		remove()
		return "", nil, nil, err
	}
	// Create a fresh inode and copy only bytes. No source metadata, including
	// set-ID bits and capabilities, is copied. Only the service can execute it.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o500)
	if err != nil {
		remove()
		return "", nil, nil, err
	}
	if err := f.Chmod(0o500); err != nil {
		_ = f.Close()
		remove()
		return "", nil, nil, err
	}
	return path, f, remove, nil
}

func openStagedCore(path string) (*os.File, error) { return os.Open(path) }

// Check every ancestor before using it as a path component. The standard
// non-root temp base may be sticky: only the temp owner (root) and the owner
// of our newly created entry can rename or remove that entry.
func checkStageParents(base string, euid int) error {
	path := string(filepath.Separator)
	check := func(path string) error {
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		stickyTemp := euid != 0 && path == base && info.Mode()&os.ModeSticky != 0
		if !ok || !info.IsDir() || st.Uid != 0 || (info.Mode().Perm()&0o022 != 0 && !stickyTemp) {
			return fmt.Errorf("unprotected staging directory %q", path)
		}
		return checkStageDirACL(path)
	}
	if err := check(path); err != nil {
		return err
	}
	for _, part := range strings.Split(strings.TrimPrefix(base, path), path) {
		path = filepath.Join(path, part)
		if err := check(path); err != nil {
			return err
		}
	}
	return nil
}
