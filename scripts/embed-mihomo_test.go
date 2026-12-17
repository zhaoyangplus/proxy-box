//go:build ignore

package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"proxy-box/internal/core"
)

func TestVerifiedPayloadIsDeterministic(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "official source data")
	body := bytes.Repeat([]byte("arbitrary pinned fixture\x00"), 64)
	if err := os.WriteFile(source, body, 0600); err != nil {
		t.Fatal(err)
	}
	asset := core.AssetSpec{GOOS: "linux", GOARCH: "arm64", BinarySHA256: fmt.Sprintf("%x", sha256.Sum256(body))}
	var baseline []byte
	for i := range 2 {
		out := filepath.Join(dir, fmt.Sprintf("payload-%d.gz", i))
		if err := writePayload(source, out, asset); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		if i > 0 && !bytes.Equal(data, baseline) {
			t.Fatal("gzip payload differs across runs")
		}
		baseline = data
		mockHost := append([]byte("before gzip"), data...)
		mockHost = append(mockHost, "after gzip"...)
		if err := verifyEmbeddedPayload(mockHost, asset); err != nil {
			t.Fatal(err)
		}
		if err := verifyEmbeddedPayload(data[:len(data)-3], asset); err == nil {
			t.Fatal("truncated member passed verification")
		}
		wrongTarget := asset
		wrongTarget.GOARCH = "amd64"
		if err := verifyEmbeddedPayload(mockHost, wrongTarget); err == nil {
			t.Fatal("another target passed verification")
		}
		wrongDigest := asset
		wrongDigest.BinarySHA256 = strings.Repeat("0", 64)
		if err := verifyEmbeddedPayload(mockHost, wrongDigest); err == nil {
			t.Fatal("wrong plain-byte SHA256 passed verification")
		}
	}
}

func TestPrivacyBuildRejectsUnverifiedInputBeforePublishing(t *testing.T) {
	dir := t.TempDir()
	source, output := filepath.Join(dir, "other core"), filepath.Join(dir, "existing host.exe")
	if err := os.WriteFile(source, bytes.Repeat([]byte("not the official core"), 128), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(output, []byte("previous build"), 0600); err != nil {
		t.Fatal(err)
	}
	asset, _ := core.LookupAsset("windows", "amd64")
	if err := buildPrivacyHost(asset, source, output, ""); err == nil || !strings.Contains(err.Error(), "SHA256 mismatch") {
		t.Fatalf("unverified build: %v", err)
	}
	if data, err := os.ReadFile(output); err != nil || string(data) != "previous build" {
		t.Fatalf("failed build replaced output: %q, %v", data, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Fatalf("temporary build data left behind: %v (%v)", entries, err)
	}
}
