//go:build stealth

package core

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPrivacyStartsCoreWithoutModifyingIt(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), BinaryFileName)
	if err := os.WriteFile(path, original, 0755); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PROXYBOX_FAKE_CORE", "1")
	m := NewManager(t.TempDir())
	t.Cleanup(func() { _ = m.Stop() })
	st, err := m.Start(t.Context(), path, fakeCoreParams(), nil)
	if err != nil || !st.Running || st.BinaryPath != path {
		t.Fatalf("start: %+v, %v", st, err)
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) || before.Mode() != after.Mode() {
		t.Fatalf("core was replaced or its permissions changed: %v", err)
	}
	current, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(current, original) {
		t.Fatalf("core executable bytes changed: %v", err)
	}
	info, err := os.Stat(st.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		t.Fatalf("controller config is not owner-only: %04o", info.Mode().Perm())
	}
}
