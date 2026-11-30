//go:build ignore

// Command fetch-mihomo downloads and verifies the official MetaCubeX/mihomo
// release binary for a target OS/arch using internal/core's pinned manifest.
//
// Usage: go run ./scripts/fetch-mihomo.go <goos> <goarch> <out-path>
package main

import (
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"proxy-box/internal/core"
)

const (
	maxArchiveBytes = 64 << 20
	maxBinaryBytes  = 96 << 20
)

func main() {
	if len(os.Args) != 4 {
		fatal("usage: go run ./scripts/fetch-mihomo.go <goos> <goarch> <out-path>")
	}
	goos := strings.TrimSpace(os.Args[1])
	goarch := strings.TrimSpace(os.Args[2])
	outPath := strings.TrimSpace(os.Args[3])

	spec, ok := core.LookupAsset(goos, goarch)
	if !ok {
		fatal(fmt.Sprintf("unsupported target %s/%s", goos, goarch))
	}

	tmpDir, err := os.MkdirTemp("", "fetch-mihomo-")
	if err != nil {
		fatal(err.Error())
	}
	defer os.RemoveAll(tmpDir)

	archivePath := filepath.Join(tmpDir, spec.Name)
	urls := candidateURLs(spec.URL)
	var lastErr error
	for _, u := range urls {
		if err := downloadVerified(u, archivePath, spec.SHA256); err != nil {
			lastErr = fmt.Errorf("%s: %w", u, err)
			_ = os.Remove(archivePath)
			continue
		}
		lastErr = nil
		break
	}
	if lastErr != nil {
		fatal(fmt.Sprintf("download %s/%s failed: %v", goos, goarch, lastErr))
	}

	if err := os.MkdirAll(filepath.Dir(outPath), 0755); err != nil {
		fatal(err.Error())
	}
	tmpOut := outPath + ".tmp"
	switch spec.Archive {
	case "zip":
		err = extractZip(archivePath, tmpOut, goos == "windows")
	case "gz":
		err = extractGz(archivePath, tmpOut)
	default:
		err = fmt.Errorf("unsupported archive format %q", spec.Archive)
	}
	if err != nil {
		_ = os.Remove(tmpOut)
		fatal(err.Error())
	}
	if err := os.Chmod(tmpOut, 0755); err != nil && goos != "windows" {
		_ = os.Remove(tmpOut)
		fatal(err.Error())
	}
	_ = os.Remove(outPath)
	if err := os.Rename(tmpOut, outPath); err != nil {
		_ = os.Remove(tmpOut)
		fatal(err.Error())
	}
	st, err := os.Stat(outPath)
	if err != nil {
		fatal(err.Error())
	}
	fmt.Printf("fetched %s/%s -> %s (%d bytes, sha256 verified)\n", goos, goarch, outPath, st.Size())
}

func candidateURLs(primary string) []string {
	var out []string
	if mirror := strings.TrimSpace(os.Getenv("PROXYBOX_MIRROR")); mirror != "" {
		if !strings.HasSuffix(mirror, "/") {
			mirror += "/"
		}
		out = append(out, mirror+primary)
	}
	out = append(out, primary)
	return out
}

func downloadVerified(rawURL, dest, wantSHA string) error {
	client := &http.Client{Timeout: 3 * time.Minute}
	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		if attempt > 1 {
			time.Sleep(time.Duration(attempt) * time.Second)
		}
		req, err := http.NewRequest(http.MethodGet, rawURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", "proxy-box-release-builder")
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			lastErr = fmt.Errorf("http %d", resp.StatusCode)
			continue
		}
		f, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644)
		if err != nil {
			resp.Body.Close()
			return err
		}
		h := sha256.New()
		n, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, maxArchiveBytes+1))
		closeBodyErr := resp.Body.Close()
		closeFileErr := f.Close()
		if copyErr != nil || closeBodyErr != nil || closeFileErr != nil {
			lastErr = fmt.Errorf("copy=%v body=%v file=%v", copyErr, closeBodyErr, closeFileErr)
			continue
		}
		if n > maxArchiveBytes {
			return fmt.Errorf("archive exceeds %d bytes", maxArchiveBytes)
		}
		got := hex.EncodeToString(h.Sum(nil))
		if !strings.EqualFold(got, wantSHA) {
			return fmt.Errorf("sha256 mismatch: got %s want %s", got, wantSHA)
		}
		return nil
	}
	return lastErr
}

func extractZip(zipPath, dest string, wantExe bool) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	var chosen *zip.File
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		base := strings.ToLower(filepath.Base(f.Name))
		if wantExe && !strings.HasSuffix(base, ".exe") {
			continue
		}
		if strings.Contains(base, "mihomo") {
			chosen = f
			break
		}
		if chosen == nil {
			chosen = f
		}
	}
	if chosen == nil {
		return fmt.Errorf("zip %s contains no executable", zipPath)
	}
	rc, err := chosen.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	return writeLimited(dest, rc)
}

func extractGz(gzPath, dest string) error {
	f, err := os.Open(gzPath)
	if err != nil {
		return err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer zr.Close()
	return writeLimited(dest, zr)
}

func writeLimited(dest string, r io.Reader) error {
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0755)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(out, io.LimitReader(r, maxBinaryBytes+1))
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if n > maxBinaryBytes {
		return fmt.Errorf("binary exceeds %d bytes", maxBinaryBytes)
	}
	if n < 1024 {
		return fmt.Errorf("binary unexpectedly small (%d bytes)", n)
	}
	return nil
}

func fatal(msg string) {
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(1)
}
