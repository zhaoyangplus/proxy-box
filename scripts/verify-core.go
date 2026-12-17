//go:build ignore

// Command verify-core checks the exact staged or unpacked mihomo binary.
// Usage: go run ./scripts/verify-core.go <goos> <goarch> <path>
package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"log"
	"os"

	"proxy-box/internal/core"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) != 4 {
		log.Fatal("usage: go run ./scripts/verify-core.go <goos> <goarch> <path>")
	}
	goos, goarch, path := os.Args[1], os.Args[2], os.Args[3]
	asset, ok := core.LookupAsset(goos, goarch)
	if !ok {
		log.Fatalf("unsupported mihomo target %s/%s", goos, goarch)
	}
	if err := verifyCore(path, asset); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("verified mihomo %s/%s SHA256 %s\n", goos, goarch, asset.BinarySHA256)
}

func verifyCore(path string, asset core.AssetSpec) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if got := fmt.Sprintf("%x", h.Sum(nil)); got != asset.BinarySHA256 {
		return fmt.Errorf("mihomo %s/%s SHA256 mismatch for %s: got %s, want %s", asset.GOOS, asset.GOARCH, path, got, asset.BinarySHA256)
	}
	return nil
}
