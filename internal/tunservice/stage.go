package tunservice

import (
	"fmt"
	"io"
)

// The upstream cores are much smaller. Keep an authorized IPC caller from
// filling the staging volume with a single oversized or growing candidate.
const maxCoreBytes = 256 << 20

type preparedCore struct {
	path    string
	cleanup func()
}

// prepareCore copies from one open source handle. Only the finished, private
// copy is authorized, and only its path may be passed to exec.
func prepareCore(binaryPath, coreDir string, roots, trusted []string) (*preparedCore, error) {
	if err := validateCoreDir(coreDir, roots); err != nil {
		return nil, err
	}
	src, err := openCoreCandidate(binaryPath, coreDir, roots)
	if err != nil {
		return nil, err
	}
	defer src.Close()

	path, out, remove, err := createCoreStage()
	if err != nil {
		return nil, fmt.Errorf("create private TUN executable: %w", err)
	}
	keep := false
	defer func() {
		if !keep {
			remove()
		}
	}()
	n, copyErr := io.Copy(out, io.LimitReader(src, maxCoreBytes+1))
	closeErr := out.Close()
	if copyErr != nil || n > maxCoreBytes {
		return nil, ErrBadBinary
	}
	if closeErr != nil {
		return nil, fmt.Errorf("finish private TUN executable: %w", closeErr)
	}

	// Re-read the actual bytes from the closed output, not the source stream.
	// On Windows this read handle also locks the image against writes/deletes.
	checked, err := openStagedCore(path)
	if err != nil {
		return nil, fmt.Errorf("open private TUN executable: %w", err)
	}
	if err := validateExactBinary(checked, trusted); err != nil {
		_ = checked.Close()
		return nil, err
	}
	keep = true
	return &preparedCore{path: path, cleanup: func() {
		_ = checked.Close()
		remove()
	}}, nil
}
