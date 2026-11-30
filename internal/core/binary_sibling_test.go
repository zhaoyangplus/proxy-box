package core

import (
	"path/filepath"
	"testing"
)

func TestSiblingCandidatesIncludeMacOSResources(t *testing.T) {
	dir := filepath.Join("ProxyBox.app", "Contents", "MacOS")
	got := siblingCandidatePaths("darwin", dir, "mihomo")
	if len(got) != 2 {
		t.Fatalf("paths %v", got)
	}
	if got[0] != filepath.Join(dir, "mihomo") {
		t.Fatalf("beside exe %s", got[0])
	}
	want := filepath.Join(dir, "..", "Resources", "mihomo")
	if got[1] != want {
		t.Fatalf("resources %s want %s", got[1], want)
	}
	win := siblingCandidatePaths("windows", dir, "mihomo.exe")
	if len(win) != 1 || win[0] != filepath.Join(dir, "mihomo.exe") {
		t.Fatalf("windows paths %v", win)
	}
}
