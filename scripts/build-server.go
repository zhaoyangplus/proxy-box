//go:build ignore

// Usage: go run ./scripts/build-server.go amd64 (or arm64).
// Run from the repository root, after scripts/fetch-mihomo.go.
// STEALTH=1 or -tags stealth selects the Privacy edition.
package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"proxy-box/internal/brand"
	"proxy-box/internal/core"
)

var versionPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)
var privacyVersionPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$`)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: go run ./scripts/build-server.go amd64|arm64")
	}
	if err := build(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}

func build(arch string) error {
	privacy := brand.Stealth() || os.Getenv("STEALTH") == "1"
	if os.Getenv("STEALTH_GARBLE") == "1" || (privacy && os.Getenv("GARBLE_BIN") != "") {
		return fmt.Errorf("STEALTH_GARBLE and GARBLE_BIN are no longer supported; remove them and use the standard Go builder")
	}
	if privacy && os.Getenv("STEALTH_VERSION") != "" {
		return fmt.Errorf("STEALTH_VERSION is no longer supported; the Privacy build version comes from PRIVACY_VERSION")
	}
	versionFile, pattern := "VERSION", versionPattern
	if privacy {
		versionFile, pattern = "PRIVACY_VERSION", privacyVersionPattern
	}
	rawVersion, err := os.ReadFile(versionFile)
	if err != nil {
		return err
	}
	version := strings.TrimSpace(string(rawVersion))
	if !pattern.MatchString(version) {
		return fmt.Errorf("invalid build version in %s", versionFile)
	}

	asset, ok := core.LookupAsset("linux", arch)
	if !ok {
		return fmt.Errorf("unsupported Linux architecture %q", arch)
	}
	dist := os.Getenv("PROXYBOX_DIST")
	if dist == "" {
		dist = "dist"
	}
	kernel := filepath.Join(dist, "mihomo-linux-"+arch)
	var kernelBytes []byte
	if privacy {
		if _, err := os.Stat(kernel); err != nil {
			return fmt.Errorf("read required mihomo for linux/%s at %s (see scripts/fetch-mihomo.go): %w", arch, kernel, err)
		}
	} else {
		kernelBytes, err = os.ReadFile(kernel)
		if err != nil {
			return fmt.Errorf("read required mihomo for linux/%s at %s (see scripts/fetch-mihomo.go): %w", arch, kernel, err)
		}
		if got := fmt.Sprintf("%x", sha256.Sum256(kernelBytes)); got != asset.BinarySHA256 {
			return fmt.Errorf("mihomo linux/%s SHA256 mismatch for %s: got %s, want %s", arch, kernel, got, asset.BinarySHA256)
		}
	}
	stage, err := os.MkdirTemp(dist, "server-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	serverName := brand.ProductID + "-server"
	archiveBase := serverName
	installDoc := "docs/server.md"
	if privacy {
		serverName = brand.ProductID + "-Privacy"
		archiveBase = serverName + "-server"
		installDoc = filepath.Join(stage, "INSTALL.txt")
		text := fmt.Sprintf(`Proxy Box Privacy Server (Linux)

Extract the archive. The host includes the official mihomo core and prepares it offline; no core download is needed.
Run ./%s as an unprivileged user. The server does not need a desktop environment.
Open the loopback address reported at startup and use the password file shown in the terminal.
For remote administration, prefer SSH port forwarding to that loopback address.
`, serverName)
		if err := os.WriteFile(installDoc, []byte(text), 0644); err != nil {
			return err
		}
	}
	ldflags := "-s -w -X main.defaultMode=server -X main.appVersion=" + version
	binary := filepath.Join(stage, serverName)
	var cmd *exec.Cmd
	if privacy {
		cmd = exec.Command("go", "run", "./scripts/embed-mihomo.go", "build", "linux", arch, kernel, binary, ldflags)
	} else {
		cmd = exec.Command("go", "build", "-trimpath", "-tags", "webonly", "-ldflags", ldflags, "-o", binary, ".")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+arch)
	}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	name := archiveBase + "-linux-" + arch
	output := filepath.Join(stage, name+".tar.gz")
	f, err := os.Create(output)
	if err != nil {
		return err
	}
	defer f.Close()
	archiveHash := sha256.New()
	gz := gzip.NewWriter(io.MultiWriter(f, archiveHash))
	tw := tar.NewWriter(gz)
	type archiveItem struct {
		path string
		mode int64
	}
	items := []archiveItem{{binary, 0755}}
	if privacy {
		items = append(items, archiveItem{"assets/MIHOMO_LICENSE.txt", 0644})
	} else {
		items = append(items, archiveItem{kernel, 0755})
	}
	items = append(items, archiveItem{"assets/MIHOMO_NOTICE.txt", 0644}, archiveItem{installDoc, 0644})
	for _, item := range items {
		target := filepath.Base(item.path)
		var data []byte
		if item.path == kernel {
			target = brand.MihomoBinaryName
			// Archive the exact bytes already verified above; do not reopen the source.
			data = kernelBytes
		} else {
			data, err = os.ReadFile(item.path)
			if err != nil {
				return err
			}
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
	if privacy {
		fmt.Printf("%x  %s\n", archiveHash.Sum(nil), dest)
	}
	return nil
}
