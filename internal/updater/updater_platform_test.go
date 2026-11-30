package updater

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSelectsAssetNameForSixPlatforms(t *testing.T) {
	assets := []ghAsset{
		{Name: "checksums.txt"},
		{Name: "ProxyBox.exe", BrowserDownloadURL: "legacy"},
		{Name: "ProxyBox-windows-amd64.exe", BrowserDownloadURL: "win64"},
		{Name: "ProxyBox-windows-arm64.exe", BrowserDownloadURL: "winarm"},
		{Name: "ProxyBox-darwin-amd64.zip", BrowserDownloadURL: "mac64"},
		{Name: "ProxyBox-darwin-arm64.zip", BrowserDownloadURL: "macarm"},
		{Name: "ProxyBox-linux-amd64.tar.gz", BrowserDownloadURL: "lin64"},
		{Name: "ProxyBox-linux-arm64.tar.gz", BrowserDownloadURL: "linarm"},
	}
	want := []struct {
		goos, goarch, name string
	}{
		{"windows", "amd64", "ProxyBox-windows-amd64.exe"},
		{"windows", "arm64", "ProxyBox-windows-arm64.exe"},
		{"darwin", "amd64", "ProxyBox-darwin-amd64.zip"},
		{"darwin", "arm64", "ProxyBox-darwin-arm64.zip"},
		{"linux", "amd64", "ProxyBox-linux-amd64.tar.gz"},
		{"linux", "arm64", "ProxyBox-linux-arm64.tar.gz"},
	}
	for _, tc := range want {
		got := selectReleaseAsset(assets, releaseAssetNames(tc.goos, tc.goarch))
		if got.Name != tc.name {
			t.Fatalf("%s/%s selected %q, want %q", tc.goos, tc.goarch, got.Name, tc.name)
		}
	}

	legacy := []ghAsset{{Name: "ProxyBox.exe", BrowserDownloadURL: "legacy"}}
	if got := selectReleaseAsset(legacy, releaseAssetNames("windows", "amd64")); got.Name != "ProxyBox.exe" {
		t.Fatalf("windows/amd64 fallback %q", got.Name)
	}
	if got := selectReleaseAsset(legacy, releaseAssetNames("windows", "arm64")); got.Name != "" {
		t.Fatalf("windows/arm64 used %q", got.Name)
	}
	if got := selectReleaseAsset(legacy, releaseAssetNames("linux", "amd64")); got.Name != "" {
		t.Fatalf("linux/amd64 used %q", got.Name)
	}
}

func TestRejectWrongBinaryMagic(t *testing.T) {
	mz := append([]byte("MZ"), bytes.Repeat([]byte{0}, 62)...)
	if err := checkELF(mz, "amd64"); err == nil || !strings.Contains(err.Error(), "校验失败") {
		t.Fatalf("ELF accepted MZ: %v", err)
	}
	if err := checkMachO(mz, "amd64"); err == nil || !strings.Contains(err.Error(), "校验失败") {
		t.Fatalf("Mach-O accepted MZ: %v", err)
	}

	amd64 := elfHeader(0x3E)
	arm64 := elfHeader(0xB7)
	if err := checkELF(amd64, "amd64"); err != nil {
		t.Fatal(err)
	}
	if err := checkELF(arm64, "arm64"); err != nil {
		t.Fatal(err)
	}
	if err := checkELF(arm64, "amd64"); err == nil || !strings.Contains(err.Error(), "不匹配") {
		t.Fatalf("amd64 accepted aarch64: %v", err)
	}
	if err := checkELF(amd64, "arm64"); err == nil || !strings.Contains(err.Error(), "不匹配") {
		t.Fatalf("arm64 accepted x86_64: %v", err)
	}
	bad := elfHeader(0x3E)
	bad[0] = 0
	if err := checkELF(bad, "amd64"); err == nil || !strings.Contains(err.Error(), "校验失败") {
		t.Fatalf("bad ELF magic: %v", err)
	}

	x64 := machoHeader(0x01000007)
	arm := machoHeader(0x0100000C)
	if err := checkMachO(x64, "amd64"); err != nil {
		t.Fatal(err)
	}
	if err := checkMachO(arm, "arm64"); err != nil {
		t.Fatal(err)
	}
	if err := checkMachO(arm, "amd64"); err == nil || !strings.Contains(err.Error(), "不匹配") {
		t.Fatalf("amd64 accepted arm64 Mach-O: %v", err)
	}
	if err := checkMachO(x64, "arm64"); err == nil || !strings.Contains(err.Error(), "不匹配") {
		t.Fatalf("arm64 accepted x86_64 Mach-O: %v", err)
	}
	fatArm := fatHeader(0x0100000C)
	fatX64 := fatHeader(0x01000007)
	if err := checkMachO(fatArm, "arm64"); err != nil {
		t.Fatal(err)
	}
	if err := checkMachO(fatX64, "arm64"); err == nil || !strings.Contains(err.Error(), "不匹配") {
		t.Fatalf("arm64 accepted x86_64 fat: %v", err)
	}

	archive := tarGz(t, "ProxyBox", mz)
	if _, err := extractProxyBoxELF(archive, "amd64"); err == nil || !strings.Contains(err.Error(), "校验失败") {
		t.Fatalf("tar.gz MZ: %v", err)
	}
	goodArchive := tarGz(t, "bin/ProxyBox", amd64)
	data, err := extractProxyBoxELF(goodArchive, "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, amd64) {
		t.Fatal("extracted ELF bytes differ")
	}
	slipped := tarGz(t, "../ProxyBox", amd64)
	if _, err := extractProxyBoxELF(slipped, "amd64"); err == nil || !strings.Contains(err.Error(), "不安全路径") {
		t.Fatalf("traversal: %v", err)
	}

	badZip := writeZip(t, map[string][]byte{
		"ProxyBox.app/Contents/MacOS/ProxyBox": mz,
	})
	if _, err := extractProxyBoxApp(badZip, "arm64"); err == nil || !strings.Contains(err.Error(), "校验失败") {
		t.Fatalf("zip MZ: %v", err)
	}
	goodZip := writeZip(t, map[string][]byte{
		"ProxyBox.app/Contents/MacOS/ProxyBox": arm,
		"ProxyBox.app/Contents/Info.plist":     []byte("plist"),
	})
	tmp, err := extractProxyBoxApp(goodZip, "arm64")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(tmp) })
	got, err := os.ReadFile(filepath.Join(tmp, "ProxyBox.app", "Contents", "MacOS", "ProxyBox"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, arm) {
		t.Fatal("extracted Mach-O bytes differ")
	}
}

func TestArchivePathRejectsTraversal(t *testing.T) {
	for _, name := range []string{"../x", "/etc/passwd", `C:/Windows/notepad.exe`, `foo/../../x`} {
		if _, err := safeRel(name); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
	got, err := safeRel("./ProxyBox.app/Contents/MacOS/ProxyBox")
	if err != nil || got != "ProxyBox.app/Contents/MacOS/ProxyBox" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestDarwinAppNotWritableExplainsManualReplace(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(parent, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	err := appNotWritableError(filepath.Join(parent, "ProxyBox.app"))
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	for _, part := range []string{"不可写", "Releases", "手动替换"} {
		if !strings.Contains(msg, part) {
			t.Fatalf("error %q missing %s", msg, part)
		}
	}

	dir := t.TempDir()
	app := filepath.Join(dir, "ProxyBox.app")
	if err := os.Mkdir(app, 0755); err != nil {
		t.Fatal(err)
	}
	if err := appNotWritableError(app); err != nil {
		t.Fatal(err)
	}
}

func TestReplaceAppDirSwapsBundle(t *testing.T) {
	root := t.TempDir()
	dest := filepath.Join(root, "ProxyBox.app")
	src := filepath.Join(t.TempDir(), "ProxyBox.app")
	oldBin := filepath.Join(dest, "Contents", "MacOS")
	newBin := filepath.Join(src, "Contents", "MacOS")
	if err := os.MkdirAll(oldBin, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(newBin, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldBin, "ProxyBox"), []byte("old"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newBin, "ProxyBox"), []byte("new"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := replaceAppDir(dest, src); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dest, "Contents", "MacOS", "ProxyBox"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new" {
		t.Fatalf("bundle contents %q", got)
	}
}

func elfHeader(machine uint16) []byte {
	buf := make([]byte, 64)
	buf[0], buf[1], buf[2], buf[3] = 0x7f, 'E', 'L', 'F'
	buf[4] = 2
	buf[5] = 1
	buf[6] = 1
	binary.LittleEndian.PutUint16(buf[18:20], machine)
	return buf
}

func machoHeader(cpu uint32) []byte {
	buf := make([]byte, 32)
	binary.LittleEndian.PutUint32(buf[0:4], 0xFEEDFACF)
	binary.LittleEndian.PutUint32(buf[4:8], cpu)
	return buf
}

func fatHeader(cpu uint32) []byte {
	buf := make([]byte, 28)
	binary.BigEndian.PutUint32(buf[0:4], 0xCAFEBABE)
	binary.BigEndian.PutUint32(buf[4:8], 1)
	binary.BigEndian.PutUint32(buf[8:12], cpu)
	return buf
}

func tarGz(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "update.tar.gz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0755, Size: int64(len(data))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeZip(t *testing.T, files map[string][]byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "update.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}
