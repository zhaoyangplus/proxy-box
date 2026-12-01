package tunservice

import (
	"os"
	"path/filepath"
	"strings"
)

// DefaultRoots are the directories a resident helper may launch mihomo from.
func DefaultRoots(coreDir string) []string {
	exe, _ := os.Executable()
	return rootsFor(coreDir, exe)
}

func rootsFor(coreDir, exe string) []string {
	var roots []string
	if strings.TrimSpace(coreDir) != "" {
		roots = append(roots, coreDir, filepath.Dir(coreDir))
	}
	if strings.TrimSpace(exe) == "" {
		return roots
	}
	dir := filepath.Dir(exe)
	roots = append(roots, dir)
	parent := filepath.Dir(dir)
	if strings.EqualFold(filepath.Base(dir), "MacOS") && strings.EqualFold(filepath.Base(parent), "Contents") {
		roots = append(roots, filepath.Join(parent, "Resources"))
	}
	return roots
}

// Open reads the address and token written by the resident helper.
func Open(coreDir string) (Client, error) {
	token, err := os.ReadFile(filepath.Join(coreDir, "tun-token"))
	if err != nil || len(token) != 32 {
		return Client{}, ErrNotReady
	}
	addr, err := os.ReadFile(filepath.Join(coreDir, "tun-addr"))
	if err != nil || len(strings.TrimSpace(string(addr))) == 0 {
		return Client{}, ErrNotReady
	}
	return Client{BaseURL: strings.TrimSpace(string(addr)), Token: token}, nil
}

// Probe reports whether the helper is reachable and whether mihomo is running.
// Linux capabilities without a helper count as installed but not running.
func Probe(coreDir string) (installed bool, running bool) {
	client, err := Open(coreDir)
	if err == nil {
		on, err := client.Running(background())
		if err == nil {
			return true, on
		}
	}
	if path, err := locateMihomo(coreDir); err == nil && CapsReady(path) {
		return true, false
	}
	return false, false
}

// Ready reports whether TUN can be started without another install.
func Ready(coreDir string) bool {
	installed, _ := Probe(coreDir)
	return installed
}
