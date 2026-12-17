//go:build linux || darwin

package tunservice

import (
	"os"
	"path/filepath"
	"testing"
)

func checkPrivateStage(t *testing.T, path string) {
	t.Helper()
	dirInfo, err := os.Lstat(filepath.Dir(path))
	if err != nil || !dirInfo.IsDir() || dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("not a 0700 stage: %v, %v", dirInfo, err)
	}
	fileInfo, err := os.Lstat(path)
	if err != nil || fileInfo.Mode() != 0o500 {
		t.Fatalf("not a regular, owner-only 0500 executable: %v, %v", fileInfo, err)
	}
	if parent := filepath.Dir(filepath.Dir(path)); parent != coreStageBase(os.Geteuid()) {
		t.Fatalf("unexpected staging base: %s", parent)
	}
}
