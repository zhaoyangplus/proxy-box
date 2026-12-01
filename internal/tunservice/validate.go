package tunservice

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"proxy-box/internal/core"
)

var (
	ErrDenied     = errors.New("tun request denied")
	ErrNotReady   = errors.New("tun service is not ready")
	ErrBadToken   = errors.New("tun service token rejected")
	ErrBadBinary  = errors.New("tun binary rejected")
	ErrBadCoreDir = errors.New("tun core dir rejected")
)

// BinaryName is the only executable name the service will start.
func BinaryName() string {
	if runtime.GOOS == "windows" {
		return "mihomo.exe"
	}
	return "mihomo"
}

// ValidateLaunch checks the mihomo path and core directory before exec.
// trusted lists extra SHA-256 hex digests, in addition to the official manifest.
func ValidateLaunch(binaryPath, coreDir string, roots []string, trusted []string) error {
	if err := validateCoreDir(coreDir, roots); err != nil {
		return err
	}
	if err := validateBinary(binaryPath, coreDir, roots, trusted); err != nil {
		return err
	}
	return nil
}

func validateCoreDir(coreDir string, roots []string) error {
	if strings.TrimSpace(coreDir) == "" || !filepath.IsAbs(coreDir) || hasDotDot(coreDir) {
		return ErrBadCoreDir
	}
	resolved, err := filepath.EvalSymlinks(coreDir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return ErrBadCoreDir
		}
		resolved = filepath.Clean(coreDir)
	}
	resolved = filepath.Clean(resolved)
	if !withinRoots(resolved, roots) {
		return ErrBadCoreDir
	}
	return nil
}

func validateBinary(binaryPath, coreDir string, roots []string, trusted []string) error {
	if strings.TrimSpace(binaryPath) == "" || !filepath.IsAbs(binaryPath) || hasDotDot(binaryPath) {
		return ErrBadBinary
	}
	if !strings.EqualFold(filepath.Base(binaryPath), BinaryName()) {
		return ErrBadBinary
	}
	info, err := os.Lstat(binaryPath)
	if err != nil || info.IsDir() {
		return ErrBadBinary
	}
	resolved := binaryPath
	if info.Mode()&os.ModeSymlink != 0 {
		resolved, err = filepath.EvalSymlinks(binaryPath)
		if err != nil {
			return ErrBadBinary
		}
	}
	resolved = filepath.Clean(resolved)
	if !withinRoots(resolved, append(append([]string{}, roots...), coreDir)) {
		return ErrBadBinary
	}
	st, err := os.Stat(resolved)
	if err != nil || !st.Mode().IsRegular() {
		return ErrBadBinary
	}
	if worldWritable(resolved, st.Mode()) {
		return ErrBadBinary
	}
	if !headerOK(resolved) {
		return ErrBadBinary
	}
	sum, err := fileSHA256(resolved)
	if err != nil {
		return ErrBadBinary
	}
	if !hashAllowed(sum, trusted) {
		return ErrBadBinary
	}
	return nil
}

func hashAllowed(sum string, trusted []string) bool {
	sum = strings.ToLower(sum)
	if asset, ok := core.LookupAsset(runtime.GOOS, runtime.GOARCH); ok && asset.BinarySHA256 != "" && strings.EqualFold(asset.BinarySHA256, sum) {
		return true
	}
	for _, item := range trusted {
		if strings.EqualFold(strings.TrimSpace(item), sum) {
			return true
		}
	}
	return false
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func headerOK(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var buf [4]byte
	n, err := f.Read(buf[:])
	if err != nil || n < 2 {
		return false
	}
	if buf[0] == 'M' && buf[1] == 'Z' {
		return true
	}
	if n >= 4 && buf[0] == 0x7f && buf[1] == 'E' && buf[2] == 'L' && buf[3] == 'F' {
		return true
	}
	if n >= 4 && buf[0] == 0xcf && buf[1] == 0xfa && buf[2] == 0xed && buf[3] == 0xfe {
		return true
	}
	if n >= 4 && buf[0] == 0xfe && buf[1] == 0xed && buf[2] == 0xfa {
		return true
	}
	if n >= 4 && buf[0] == 0xca && buf[1] == 0xfe && buf[2] == 0xba && buf[3] == 0xbe {
		return true
	}
	return false
}

func hasDotDot(path string) bool {
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if part == ".." {
			return true
		}
	}
	return false
}

func canonicalize(path string) string {
	if got, err := filepath.EvalSymlinks(path); err == nil {
		path = got
	}
	return strings.ToLower(filepath.Clean(path))
}

func withinRoots(path string, roots []string) bool {
	path = canonicalize(path)
	sep := strings.ToLower(string(filepath.Separator))
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		resolved := canonicalize(root)
		if path == resolved || strings.HasPrefix(path, resolved+sep) {
			return true
		}
	}
	return false
}
