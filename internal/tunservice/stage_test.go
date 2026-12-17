package tunservice

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPreparedCoreKeepsExactPrivateBytes(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, BinaryName())
	if err := os.WriteFile(path, []byte("MZ\x00approved fixture"), 0o700); err != nil {
		t.Fatal(err)
	}
	sum := fileSum(t, path)
	stage, err := prepareCore(path, root, []string{root}, []string{sum})
	if err != nil {
		t.Fatal(err)
	}
	cleaned := false
	t.Cleanup(func() {
		if !cleaned {
			stage.cleanup()
		}
	})
	if filepath.Dir(stage.path) == root || filepath.Base(stage.path) != BinaryName() {
		t.Fatalf("not a separate core staging location: %s", stage.path)
	}
	checkPrivateStage(t, stage.path)

	// Another well-formed fixture replaces the candidate, not the staged copy.
	if err := os.Rename(path, filepath.Join(root, "previous")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("MZ\x00modified fixture"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := fileSum(t, stage.path); got != sum {
		t.Fatalf("staged bytes changed: got %s want %s", got, sum)
	}
	if err := ValidateLaunch(path, root, []string{root}, []string{sum}); !errors.Is(err, ErrBadBinary) {
		t.Fatalf("diagnostic validation of different bytes: %v", err)
	}
	if invalid, err := prepareCore(path, root, []string{root}, []string{sum}); !errors.Is(err, ErrBadBinary) {
		if invalid != nil {
			invalid.cleanup()
		}
		t.Fatalf("staging of different bytes: %v", err)
	}
	stage.cleanup()
	cleaned = true
	if _, err := os.Lstat(filepath.Dir(stage.path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stage left after cleanup: %s: %v", stage.path, err)
	}
}

func TestResidentServicePinsConfiguredCoreDirectory(t *testing.T) {
	root := t.TempDir()
	state := filepath.Join(root, "configured")
	other := filepath.Join(root, "different")
	for _, path := range []string{state, other} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	s := Server{opt: Options{StateDir: state, AuthorizedRoots: []string{root}}}
	if got, err := s.launchCoreDir(state); err != nil || got != canonicalize(state) {
		t.Fatalf("configured directory rejected: %q %v", got, err)
	}
	if _, err := s.launchCoreDir(other); !errors.Is(err, ErrBadCoreDir) {
		t.Fatalf("request changed the service configuration directory: %v", err)
	}
}
