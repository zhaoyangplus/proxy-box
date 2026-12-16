package masq

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"proxy-box/internal/brand"
)

func TestInitEmptyNoOp(t *testing.T) {
	Init("")
}

func TestEnsureRelocatedSkipsWhenDisabledOrRelaunched(t *testing.T) {
	t.Setenv(relaunchedEnv, "1")
	if err := EnsureRelocated(); err != nil {
		t.Fatalf("EnsureRelocated with env guard: %v", err)
	}
	if !brand.Stealth() {
		t.Setenv(relaunchedEnv, "")
		if err := EnsureRelocated(); err != nil {
			t.Fatalf("EnsureRelocated in official mode: %v", err)
		}
	}
}

func TestAtomicCopyAndSiblingCore(t *testing.T) {
	srcDir := t.TempDir()
	dstDir := filepath.Join(t.TempDir(), "nested", "bin")

	srcHost := filepath.Join(srcDir, "host-bin")
	if err := os.WriteFile(srcHost, []byte("host-payload"), 0o755); err != nil {
		t.Fatal(err)
	}
	srcCore := filepath.Join(srcDir, "core-bin")
	if err := os.WriteFile(srcCore, []byte("core-payload"), 0o755); err != nil {
		t.Fatal(err)
	}

	dstHost := filepath.Join(dstDir, "host-bin")
	if err := atomicCopyFile(srcHost, dstHost, 0o755); err != nil {
		t.Fatalf("atomicCopyFile: %v", err)
	}
	copySiblingCoreIfPresent(srcDir, dstDir, "core-bin", 0o755)

	gotHost, err := os.ReadFile(dstHost)
	if err != nil || string(gotHost) != "host-payload" {
		t.Fatalf("unexpected host file: %q, err=%v", gotHost, err)
	}
	gotCore, err := os.ReadFile(filepath.Join(dstDir, "core-bin"))
	if err != nil || string(gotCore) != "core-payload" {
		t.Fatalf("unexpected core file: %q, err=%v", gotCore, err)
	}
	if !sameExecutablePath(dstHost, dstHost) {
		t.Fatal("expected sameExecutablePath to match identical path")
	}
	if runtime.GOOS == "windows" {
		if !sameExecutablePath(dstHost, filepath.Join(dstDir, "HOST-BIN")) {
			t.Fatal("expected case-insensitive match on Windows")
		}
	}
}

func TestKeepChildCommExitsWhenDone(t *testing.T) {
	done := make(chan struct{})
	close(done)
	KeepChildComm(999999, "netd-core", done)
}
