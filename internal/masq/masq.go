// Package masq provides runtime process title and executable relocation helpers.
package masq

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const relaunchedEnv = "SYS_HELPER_LAUNCHED"

func atomicCopyFile(src, dst string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp, err := os.CreateTemp(filepath.Dir(dst), ".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmp, in); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, mode); err != nil {
		return err
	}
	_ = os.Remove(dst)
	if err := os.Rename(tmpPath, dst); err != nil {
		return err
	}
	ok = true
	return nil
}

func copySiblingCoreIfPresent(srcDir, dstDir, coreName string, mode os.FileMode) {
	if strings.TrimSpace(coreName) == "" {
		return
	}
	srcCore := filepath.Join(srcDir, coreName)
	dstCore := filepath.Join(dstDir, coreName)
	if _, err := os.Stat(dstCore); err == nil {
		return
	}
	st, err := os.Stat(srcCore)
	if err != nil || st.IsDir() || !st.Mode().IsRegular() {
		return
	}
	_ = atomicCopyFile(srcCore, dstCore, mode)
}

func sameExecutablePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if ra, err := filepath.EvalSymlinks(a); err == nil {
		a = ra
	}
	if rb, err := filepath.EvalSymlinks(b); err == nil {
		b = rb
	}
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

func isValidProcName(name string) bool {
	return strings.TrimSpace(name) != "" && !strings.ContainsAny(name, "/\\\x00\r\n")
}
