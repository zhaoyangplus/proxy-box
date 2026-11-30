package detector

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadProcSnapshotUsesCommAndExe(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(t.TempDir(), "language_server_linux_x64")
	if err := os.WriteFile(bin, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	proc := filepath.Join(root, "42")
	if err := os.MkdirAll(proc, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proc, "comm"), []byte("language_serve\n"), 0644); err != nil {
		t.Fatal(err)
	}
	prev := readExeLink
	t.Cleanup(func() { readExeLink = prev })
	readExeLink = func(path string) (string, error) {
		if filepath.Base(filepath.Dir(path)) == "42" {
			return bin + " (deleted)", nil
		}
		return "", os.ErrNotExist
	}
	if err := os.MkdirAll(filepath.Join(root, "self"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "self", "comm"), []byte("skip\n"), 0644); err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(root, "7")
	if err := os.MkdirAll(plain, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plain, "comm"), []byte("mihomo\n"), 0644); err != nil {
		t.Fatal(err)
	}

	got := readProcSnapshot(root)
	if _, ok := got["skip"]; ok {
		t.Fatal("non-pid directory was recorded")
	}
	full := got["language_server_linux_x64"]
	short := got["language_serve"]
	if full == nil || short == nil {
		t.Fatalf("names = %#v", keysOf(got))
	}
	if len(full.Instances) != 1 || full.Instances[0].PID != 42 || !samePath(full.Instances[0].Path, bin) {
		t.Fatalf("full = %+v", full.Instances)
	}
	if len(short.Instances) != 1 || short.Instances[0].PID != 42 {
		t.Fatalf("short = %+v", short.Instances)
	}
	mihomo := got["mihomo"]
	if mihomo == nil || len(mihomo.Instances) != 1 || mihomo.Instances[0].PID != 7 || mihomo.Instances[0].Path != "" {
		t.Fatalf("mihomo = %+v", mihomo)
	}
}

func TestParsePSSnapshotKeepsHelperNames(t *testing.T) {
	out := "  10 Cursor\n  11 Cursor Helper\n  12 Cursor Helper (Plugin)\n\nbad line\n  13 /Applications/Cursor.app/Contents/MacOS/Cursor\n"
	got := parsePSSnapshot(out)
	if got["cursor"] == nil || len(got["cursor"].Instances) != 2 {
		t.Fatalf("cursor = %+v", got["cursor"])
	}
	if got["cursor helper"] == nil || got["cursor helper"].Instances[0].PID != 11 {
		t.Fatalf("helper = %+v", got["cursor helper"])
	}
	if got["cursor helper (plugin)"] == nil || got["cursor helper (plugin)"].Instances[0].PID != 12 {
		t.Fatalf("plugin = %+v", got["cursor helper (plugin)"])
	}
	var path string
	for _, inst := range got["cursor"].Instances {
		if inst.PID == 13 {
			path = inst.Path
		}
	}
	if path != "/Applications/Cursor.app/Contents/MacOS/Cursor" {
		t.Fatalf("path = %q", path)
	}
}

func TestFindDesktopAppAndBinDirs(t *testing.T) {
	root := t.TempDir()
	exe := filepath.Join(root, "Cursor.app", "Contents", "MacOS", "Cursor")
	if err := os.MkdirAll(filepath.Dir(exe), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := findDesktopApp([]string{root}, "cursor.app"); got != exe {
		t.Fatalf("app = %s", got)
	}
	if got := findDesktopApp([]string{root}, ""); got != "" {
		t.Fatalf("empty bundle = %s", got)
	}

	bin := filepath.Join(root, "bin", "claude")
	if err := os.MkdirAll(filepath.Dir(bin), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := searchBinDirs([]string{"claude"}, []string{filepath.Join(root, "bin")}); got != bin {
		t.Fatalf("bin = %s", got)
	}

	opt := filepath.Join(root, "opt", "Cursor", "bin", "cursor")
	if err := os.MkdirAll(filepath.Dir(opt), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(opt, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := searchUnderOpt(filepath.Join(root, "opt"), []string{"cursor"}); got != opt {
		t.Fatalf("opt = %s", got)
	}
}

func keysOf(m map[string]*procDetail) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
