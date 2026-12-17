//go:build !stealth

package core

import "context"

const hasEmbeddedBinary = false

// EnsureBinary finds a local core or downloads the pinned official asset.
func EnsureBinary(ctx context.Context, coreDir string, proxyURLs []string, onProgress ProgressFunc) (string, error) {
	return ensureStandardBinary(ctx, coreDir, proxyURLs, onProgress)
}

// ImportBinary copies a user-chosen binary into coreDir. Windows accepts .exe
// and .zip; other systems accept a bare executable, .gz and .zip.
func ImportBinary(srcPath, coreDir string) (string, error) {
	return importBinaryWithHash(srcPath, coreDir, "")
}
