//go:build ignore

// Run with go test ./scripts/fetch-mihomo.go ./scripts/fetch-mihomo_test.go.
package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"proxy-box/internal/core"
)

func TestInstallVerifiedReplacesOutputOnlyOnBinaryHashMatch(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "mihomo.gz")
	out := filepath.Join(dir, "mihomo")
	payload := bytes.Repeat([]byte("test binary payload\n"), 100)
	var compressed bytes.Buffer
	w := gzip.NewWriter(&compressed)
	if _, err := w.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archive, compressed.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	existing := []byte("existing output")
	if err := os.WriteFile(out, existing, 0600); err != nil {
		t.Fatal(err)
	}
	asset := core.AssetSpec{GOOS: "linux", GOARCH: "amd64", Archive: "gz",
		BinarySHA256: fmt.Sprintf("%x", sha256.Sum256(existing))}
	if _, err := installVerified(archive, out, asset); err == nil || !strings.Contains(err.Error(), "SHA256 mismatch") {
		t.Fatalf("expected binary SHA256 mismatch, got %v", err)
	}
	if got, err := os.ReadFile(out); err != nil || !bytes.Equal(got, existing) {
		t.Fatalf("output changed on failure: %q, %v", got, err)
	}
	asset.BinarySHA256 = fmt.Sprintf("%x", sha256.Sum256(payload))
	if n, err := installVerified(archive, out, asset); n != int64(len(payload)) || err != nil {
		t.Fatalf("install: %d bytes, %v", n, err)
	}
	if got, err := os.ReadFile(out); err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("output differs from the verified payload: %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Fatalf("unexpected temporary files: %v, %v", entries, err)
	}
}
