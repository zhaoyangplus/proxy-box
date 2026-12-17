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

	"proxy-box/internal/brand"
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
	return brand.Current().CoreBinaryName
}

// ValidateLaunch checks the current candidate for diagnostics. It does not
// authorize a later exec by path; the server uses prepareCore for that.
// trusted lists extra SHA-256 hex digests, in addition to the official manifest.
func ValidateLaunch(binaryPath, coreDir string, roots []string, trusted []string) error {
	if err := validateCoreDir(coreDir, roots); err != nil {
		return err
	}
	f, err := openCoreCandidate(binaryPath, coreDir, roots)
	if err != nil {
		return err
	}
	defer f.Close()
	return validateExactBinary(f, trusted)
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

func openCoreCandidate(binaryPath, coreDir string, roots []string) (*os.File, error) {
	if strings.TrimSpace(binaryPath) == "" || !filepath.IsAbs(binaryPath) || hasDotDot(binaryPath) {
		return nil, ErrBadBinary
	}
	if !strings.EqualFold(filepath.Base(binaryPath), BinaryName()) {
		return nil, ErrBadBinary
	}
	resolved, err := filepath.EvalSymlinks(binaryPath)
	if err != nil {
		return nil, ErrBadBinary
	}
	for _, root := range append(append([]string{}, roots...), coreDir) {
		root = canonicalize(root)
		rel, ok := pathWithinRoot(resolved, root)
		if !ok || rel == "." {
			continue
		}
		dir, err := os.OpenRoot(root)
		if err != nil {
			continue
		}
		f, err := openCoreInRoot(dir, rel, resolved)
		_ = dir.Close()
		return f, err
	}
	return nil, ErrBadBinary
}

func openCoreInRoot(dir *os.Root, rel, resolved string) (*os.File, error) {
	before, err := dir.Lstat(rel)
	if err != nil || !before.Mode().IsRegular() {
		return nil, ErrBadBinary
	}
	f, err := dir.OpenFile(rel, candidateOpenFlags, 0)
	if err != nil {
		return nil, ErrBadBinary
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(before, info) || worldWritable(resolved, info.Mode()) || info.Size() > maxCoreBytes {
		_ = f.Close()
		return nil, ErrBadBinary
	}
	return f, nil
}

func validateExactBinary(f *os.File, trusted []string) error {
	if !headerOK(f) {
		return ErrBadBinary
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maxCoreBytes+1))
	if err != nil || n > maxCoreBytes || !hashAllowed(hex.EncodeToString(h.Sum(nil)), trusted) {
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

func headerOK(f *os.File) bool {
	var buf [4]byte
	n, err := f.ReadAt(buf[:], 0)
	if err != nil && !errors.Is(err, io.EOF) || n < 2 {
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
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if got, err := filepath.EvalSymlinks(path); err == nil {
		path = got
	}
	return filepath.Clean(path)
}

func withinRoots(path string, roots []string) bool {
	for _, root := range roots {
		if _, ok := pathWithinRoot(path, canonicalize(root)); ok {
			return true
		}
	}
	return false
}

func pathWithinRoot(path, root string) (string, bool) {
	if !filepath.IsAbs(root) {
		return "", false
	}
	rel, err := filepath.Rel(root, path)
	return rel, err == nil && !hasDotDot(rel)
}
