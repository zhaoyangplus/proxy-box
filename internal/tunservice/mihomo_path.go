package tunservice

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"proxy-box/internal/brand"
)

// Only the standard profile may use a sibling executable for TUN setup.
func resolveMihomo(coreDir, exe string) string {
	name := BinaryName()
	if !brand.Stealth() && strings.TrimSpace(exe) != "" {
		beside := filepath.Join(filepath.Dir(exe), name)
		if isFile(beside) {
			return beside
		}
	}
	if strings.TrimSpace(coreDir) == "" {
		return ""
	}
	return filepath.Join(coreDir, name)
}

func locateMihomo(coreDir string) (string, error) {
	exe, _ := os.Executable()
	path := resolveMihomo(coreDir, exe)
	if path == "" || !isFile(path) {
		return "", fmt.Errorf("找不到 %s", BinaryName())
	}
	return path, nil
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
