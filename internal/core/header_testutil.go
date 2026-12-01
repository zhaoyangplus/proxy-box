package core

import (
	"os"
	"path/filepath"
	"testing"
)

func writeHeaderBinary(t *testing.T, dir string) string {
	t.Helper()
	var prefix []byte
	switch currentCore.Format {
	case formatPE:
		prefix = []byte{'M', 'Z', 0, 0}
	case formatELF:
		prefix = []byte{0x7f, 'E', 'L', 'F', 0}
	default:
		prefix = []byte{0xCF, 0xFA, 0xED, 0xFE}
	}
	path := filepath.Join(dir, "mihomo-test")
	if err := os.WriteFile(path, prefix, 0o755); err != nil {
		t.Fatal(err)
	}
	if !binaryHeaderOK(path) {
		t.Fatalf("header rejected for %v", currentCore.Format)
	}
	return path
}
