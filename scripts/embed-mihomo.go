//go:build ignore

// Command embed-mihomo builds and verifies a Privacy host with the pinned
// official executable in its own read-only Go data. It never fetches a core.
package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"

	"proxy-box/internal/core"
)

const (
	embedPath = "internal/core/mihomo-payload.gz"
	maxMihomo = 96 << 20
	usage     = "usage: go run ./scripts/embed-mihomo.go build <goos> <goarch> <core> <host> <ldflags>\n" +
		"       go run ./scripts/embed-mihomo.go verify <goos> <goarch> <host>"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) < 5 {
		log.Fatal(usage)
	}
	asset, ok := core.LookupAsset(os.Args[2], os.Args[3])
	if !ok || asset.BinarySHA256 == "" {
		log.Fatalf("missing official mihomo checksum for %s/%s", os.Args[2], os.Args[3])
	}
	switch os.Args[1] {
	case "build":
		if len(os.Args) != 7 {
			log.Fatal(usage)
		}
		if err := buildPrivacyHost(asset, os.Args[4], os.Args[5], os.Args[6]); err != nil {
			log.Fatal(err)
		}
		fmt.Fprintf(os.Stderr, "embedded official mihomo %s/%s SHA256 %s\n", asset.GOOS, asset.GOARCH, asset.BinarySHA256)
	case "verify":
		if len(os.Args) != 5 {
			log.Fatal(usage)
		}
		if err := verifyPrivacyHost(os.Args[4], asset); err != nil {
			log.Fatal(err)
		}
		fmt.Println(asset.BinarySHA256)
	default:
		log.Fatal(usage)
	}
}

func buildPrivacyHost(asset core.AssetSpec, source, output, ldflags string) error {
	output, err := filepath.Abs(output)
	if err != nil {
		return err
	}
	// Unique per compilation, even across parallel targets and packaging jobs;
	// the real module directory never gains or changes an embed input.
	stage, err := os.MkdirTemp(filepath.Dir(output), ".proxybox-embed-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	payload := filepath.Join(stage, "mihomo.gz")
	if err := writePayload(source, payload, asset); err != nil {
		return fmt.Errorf("prepare embedded core from %q: %w", source, err)
	}
	// A relative virtual key is resolved by the Go driver from the module
	// directory. In particular this avoids mixing Windows 8.3 and long paths.
	overlay := filepath.Join(stage, "overlay.json")
	raw, err := json.Marshal(struct{ Replace map[string]string }{map[string]string{embedPath: payload}})
	if err != nil {
		return err
	}
	if err := os.WriteFile(overlay, raw, 0600); err != nil {
		return err
	}
	tempHost := filepath.Join(stage, filepath.Base(output))
	cmd := exec.Command("go", "build", "-overlay", overlay, "-trimpath", "-tags", "webonly stealth mihomo_embed", "-ldflags", ldflags, "-o", tempHost, ".")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+asset.GOOS, "GOARCH="+asset.GOARCH)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("build Privacy host for %s/%s: %w", asset.GOOS, asset.GOARCH, err)
	}
	if err := verifyPrivacyHost(tempHost, asset); err != nil {
		return err
	}
	return os.Rename(tempHost, output)
}

// Write a deterministic gzip member and verify the very stream being embedded
// (not a second read of the build input). Never publish an unverified build.
func writePayload(source, dest string, asset core.AssetSpec) error {
	f, err := os.Open(source)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("not a regular executable file")
	}
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	zw := gzip.NewWriter(out)
	zw.Name = payloadName(asset)
	copyErr := copyVerified(zw, f, asset)
	return errors.Join(copyErr, zw.Close(), out.Close())
}

func payloadName(asset core.AssetSpec) string {
	return "proxybox-official-mihomo-" + asset.GOOS + "-" + asset.GOARCH
}

func copyVerified(out io.Writer, in io.Reader, asset core.AssetSpec) error {
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), io.LimitReader(in, maxMihomo+1))
	if err != nil {
		return err
	}
	if n < 1024 || n > maxMihomo {
		return fmt.Errorf("unexpected mihomo executable size: %d bytes", n)
	}
	if got := fmt.Sprintf("%x", h.Sum(nil)); got != asset.BinarySHA256 {
		return fmt.Errorf("mihomo %s/%s SHA256 mismatch: got %s, want %s", asset.GOOS, asset.GOARCH, got, asset.BinarySHA256)
	}
	return nil
}

// Inspect the linked host (or the unpacked signed host) without executing it.
// This verifies the asset on non-native architectures, too.
func verifyPrivacyHost(path string, asset core.AssetSpec) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	info, err := buildinfo.Read(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("read %q build information: %w", path, err)
	}
	settings := make(map[string]string)
	for _, kv := range info.Settings {
		settings[kv.Key] = kv.Value
	}
	if settings["GOOS"] != asset.GOOS || settings["GOARCH"] != asset.GOARCH {
		return fmt.Errorf("host target %s/%s does not match mihomo %s/%s", settings["GOOS"], settings["GOARCH"], asset.GOOS, asset.GOARCH)
	}
	if err := verifyEmbeddedPayload(data, asset); err != nil {
		return fmt.Errorf("verify embedded core in %q: %w", path, err)
	}
	return nil
}

func verifyEmbeddedPayload(data []byte, asset core.AssetSpec) error {
	// Our gzip member has a zero timestamp, no extensions, and the target as
	// its filename. Match the entire header, then check the exact plain bytes.
	header := []byte("\x1f\x8b\x08\x08\x00\x00\x00\x00\x00\xff" + payloadName(asset) + "\x00")
	i := bytes.Index(data, header)
	if i < 0 {
		return fmt.Errorf("embedded mihomo gzip member for %s/%s not found", asset.GOOS, asset.GOARCH)
	}
	r, err := gzip.NewReader(bytes.NewReader(data[i:]))
	if err != nil {
		return err
	}
	defer r.Close()
	r.Multistream(false) // Other host executable sections follow the gzip member.
	return copyVerified(io.Discard, r, asset)
}
