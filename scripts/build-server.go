//go:build ignore

// Usage: go run ./scripts/build-server.go amd64 (or arm64).
// Run from the repository root, after scripts/fetch-mihomo.go.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"

	"proxy-box/internal/brand"
	"proxy-box/internal/core"
)

// stripBuildInfo erases the Go build-info header used by `go version -m`.
func stripBuildInfo(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	magic := []byte("\xff Go buildinf:")
	if !bytes.Contains(data, magic) {
		return nil
	}
	patched := bytes.ReplaceAll(data, magic, bytes.Repeat([]byte{0xff}, len(magic)))
	return os.WriteFile(path, patched, 0o755)
}

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: go run ./scripts/build-server.go amd64|arm64")
	}
	if err := build(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}

func build(arch string) error {
	asset, ok := core.LookupAsset("linux", arch)
	if !ok {
		return fmt.Errorf("unsupported Linux architecture %q", arch)
	}
	dist := os.Getenv("PROXYBOX_DIST")
	if dist == "" {
		dist = "dist"
	}
	kernel := filepath.Join(dist, "mihomo-linux-"+arch)
	stage, err := os.MkdirTemp(dist, "server-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	stealth := brand.Stealth()
	tags := "webonly"
	serverName := brand.ProductID + "-server"
	ldflags := "-s -w -X main.defaultMode=server"
	buildArgs := []string{"build", "-trimpath"}
	if stealth {
		tags = "webonly stealth"
		serverName = brand.CurrentFor("linux").HostBinaryName
		version := os.Getenv("STEALTH_VERSION")
		if version == "" {
			version = "10.0.19041.1"
		}
		ldflags = "-s -w -buildid= -X main.defaultMode=server -X main.appVersion=" + version
		buildArgs = append(buildArgs, "-buildvcs=false")
	}
	buildArgs = append(buildArgs, "-tags", tags, "-ldflags", ldflags, "-o", filepath.Join(stage, serverName), ".")
	binary := filepath.Join(stage, serverName)
	cmd := exec.Command("go", buildArgs...)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+arch)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	if stealth {
		if err := stripBuildInfo(binary); err != nil {
			return err
		}
	}
	name := serverName + "-linux-" + arch
	output := filepath.Join(stage, name+".tar.gz")
	f, err := os.Create(output)
	if err != nil {
		return err
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	items := []struct {
		path string
		mode int64
	}{
		{binary, 0755}, {kernel, 0755}, {"assets/MIHOMO_NOTICE.txt", 0644}, {"docs/server.md", 0644},
	}
	if stealth {
		items = []struct {
			path string
			mode int64
		}{{binary, 0755}, {kernel, 0755}}
	}
	for _, item := range items {
		target := filepath.Base(item.path)
		if item.path == kernel {
			target = asset.FileName
		}
		data, err := os.ReadFile(item.path)
		if err != nil {
			return err
		}
		if item.path == kernel && fmt.Sprintf("%x", sha256.Sum256(data)) != asset.BinarySHA256 {
			return fmt.Errorf("invalid SHA256 for %s", kernel)
		}
		if err := tw.WriteHeader(&tar.Header{Name: name + "/" + target, Size: int64(len(data)), Mode: item.mode}); err != nil {
			return err
		}
		if _, err := tw.Write(data); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	dest := filepath.Join(dist, filepath.Base(output))
	if err := os.Rename(output, dest); err != nil {
		return err
	}
	fmt.Println(dest)
	return nil
}
