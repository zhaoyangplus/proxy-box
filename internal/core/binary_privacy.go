//go:build stealth

package core

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// EnsureBinary prepares the official core offline. Proxy URLs and download
// progress callbacks are deliberately unused in every Privacy build.
func EnsureBinary(ctx context.Context, coreDir string, _ []string, _ ProgressFunc) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !haveCore || currentCore.BinarySHA256 == "" {
		return "", fmt.Errorf("no trusted mihomo checksum for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	if hasEmbeddedBinary {
		path, err := ensureEmbeddedBinary(ctx, coreDir, embeddedMihomo, currentCore.BinarySHA256)
		if err != nil {
			return "", fmt.Errorf("%w: %w", ErrEmbeddedBinaryInstall, err)
		}
		return path, nil
	}
	return ensureLocalPrivacyBinary(ctx, coreDir, currentCore.BinarySHA256)
}

// ImportBinary allows explicit local import only in a source-only Privacy build,
// and only if the executable matches the official checksum for this target.
func ImportBinary(srcPath, coreDir string) (string, error) {
	if hasEmbeddedBinary {
		return "", ErrEmbeddedBinaryManaged
	}
	if !haveCore || currentCore.BinarySHA256 == "" {
		return "", fmt.Errorf("no trusted mihomo checksum for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	return importBinaryWithHash(srcPath, coreDir, currentCore.BinarySHA256)
}

func ensureLocalPrivacyBinary(ctx context.Context, coreDir, expected string) (string, error) {
	if coreDir == "" {
		return "", ErrPrivacyCoreUnavailable
	}
	path, err := filepath.Abs(filepath.Join(coreDir, BinaryFileName))
	if err != nil {
		return "", err
	}
	localErr := verifyPrivacyBinary(ctx, path, expected)
	if localErr == nil {
		return path, nil
	}
	if exe, err := currentExecutable(); err == nil {
		for _, candidate := range siblingCandidatePaths(runtime.GOOS, filepath.Dir(exe), BinaryFileName) {
			p, err := filepath.Abs(candidate)
			if err == nil && p != path && verifyPrivacyBinary(ctx, p, expected) == nil {
				return p, nil
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("%w: %w", ErrPrivacyCoreUnavailable, localErr)
}

func ensureEmbeddedBinary(ctx context.Context, coreDir, payload, expected string) (string, error) {
	if coreDir == "" {
		return "", errors.New("core directory is empty")
	}
	if expected == "" {
		return "", errors.New("missing trusted core executable checksum")
	}
	dir, err := filepath.Abs(coreDir)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	lock, err := lockMihomoInstall(ctx, dir)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	// Keep the verification and possible rename under one cross-process lock,
	// including on Windows where another reader can prevent file replacement.
	dest := filepath.Join(dir, BinaryFileName)
	if verifyPrivacyBinary(ctx, dest, expected) == nil {
		// Reuse the file, including any Linux file capabilities. Do not chmod,
		// replace or change the bytes of an already verified core.
		return dest, nil
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	zr, err := gzip.NewReader(strings.NewReader(payload))
	if err != nil {
		return "", err
	}
	defer zr.Close()
	if err := installBinaryAndPublish(dest, privacyContextReader{ctx, zr}, expected, func(tmp, dest string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		// The temporary file is already synced and beside the destination.
		// os.Rename also handles long Windows paths.
		return os.Rename(tmp, dest)
	}); err != nil {
		return "", err
	}
	return dest, nil
}

func verifyPrivacyBinary(ctx context.Context, path, expected string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if expected == "" {
		return errors.New("missing trusted core executable checksum")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() < 2 || info.Size() > maxEXEBytes {
		return fmt.Errorf("invalid core file %q", path)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0100 == 0 {
		return fmt.Errorf("core file is not executable: %q", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if opened, err := f.Stat(); err != nil || !os.SameFile(info, opened) {
		return fmt.Errorf("core changed while opening %q", path)
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(privacyContextReader{ctx, f}, maxEXEBytes+1))
	if err != nil {
		return err
	}
	if n != info.Size() || hex.EncodeToString(h.Sum(nil)) != expected {
		return fmt.Errorf("core %q: %w", path, ErrHashMismatch)
	}
	if after, err := os.Lstat(path); err != nil || !os.SameFile(info, after) || after.Size() != n || after.ModTime() != info.ModTime() {
		return fmt.Errorf("core changed while verifying %q", path)
	}
	return ctx.Err()
}

type privacyContextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r privacyContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

// Keep the lock file (closing its descriptor releases the OS lock). Deleting it
// would allow future callers to lock a different file while a writer is active.
func lockMihomoInstall(ctx context.Context, dir string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, ".mihomo-install.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		if err := ctx.Err(); err != nil {
			_ = f.Close()
			return nil, err
		}
		locked, err := tryMihomoInstallLock(f)
		if err != nil {
			_ = f.Close()
			return nil, err
		}
		if locked {
			return f, nil
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, ctx.Err()
		case <-tick.C:
		}
	}
}
