package tunservice

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// resolveMihomo prefers the binary shipped beside Proxy Box, then coreDir.
func resolveMihomo(coreDir, exe string) string {
	name := BinaryName()
	if strings.TrimSpace(exe) != "" {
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
