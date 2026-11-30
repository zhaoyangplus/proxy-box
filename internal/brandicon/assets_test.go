package brandicon

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller")
	}
	return filepath.Join(filepath.Dir(file), "..", "..")
}

func TestIconFiles(t *testing.T) {
	root := repoRoot(t)
	checkPNG(t, filepath.Join(root, "assets", "icon-1024.png"), 1024)
	checkPNG(t, filepath.Join(root, "assets", "icon-256.png"), 256)
	ico, err := os.ReadFile(filepath.Join(root, "assets", "icon.ico"))
	if err != nil {
		t.Fatal(err)
	}
	if binary.LittleEndian.Uint16(ico[2:4]) != 1 {
		t.Fatal("not an icon")
	}
	n := int(binary.LittleEndian.Uint16(ico[4:6]))
	want := []byte{16, 24, 32, 48, 64, 128, 0}
	if n != len(want) {
		t.Fatalf("frames %d", n)
	}
	for i, dim := range want {
		got := ico[6+16*i]
		if got != dim {
			t.Fatalf("frame %d dim %d want %d", i, got, dim)
		}
	}
	manifest, err := os.ReadFile(filepath.Join(root, "assets", "ProxyBox.manifest"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.HasPrefix(manifest, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatal("manifest has a BOM")
	}
	text := string(manifest)
	for _, needle := range []string{"PerMonitorV2", "true/pm", "asInvoker", "Microsoft.Windows.Common-Controls", "6.0.0.0"} {
		if !strings.Contains(text, needle) {
			t.Fatalf("manifest missing %s", needle)
		}
	}
	checkSyso(t, filepath.Join(root, "rsrc_windows_amd64.syso"), 0x8664)
	checkSyso(t, filepath.Join(root, "rsrc_windows_arm64.syso"), 0xAA64)
}

func checkPNG(t *testing.T, path string, size int) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cfg, err := png.DecodeConfig(f)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != size || cfg.Height != size {
		t.Fatalf("%s is %dx%d", path, cfg.Width, cfg.Height)
	}
}

func checkSyso(t *testing.T, path string, machine uint16) {
	t.Helper()
	f, err := pe.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if f.Machine != machine {
		t.Fatalf("%s machine %#x", path, f.Machine)
	}
	found := false
	for _, sect := range f.Sections {
		if sect.Name == ".rsrc" {
			found = true
			data, err := sect.Data()
			if err != nil || len(data) < 16 {
				t.Fatalf("%s rsrc %v", path, err)
			}
		}
	}
	if !found {
		t.Fatalf("%s has no .rsrc", path)
	}
}
