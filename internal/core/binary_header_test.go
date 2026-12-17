package core

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"proxy-box/internal/brand"
)

func TestPublishedAssets(t *testing.T) {
	want := []struct {
		key, name, sum, file string
		size                 int64
		gz                   bool
	}{
		{"windows/amd64", "mihomo-windows-amd64-compatible-v1.19.34.zip", "cd6738d4648cc1a5f48049a1343b697ab510889d648f045c5c780fc1ab443a79", "mihomo.exe", 22417383, false},
		{"windows/arm64", "mihomo-windows-arm64-v1.19.34.zip", "076cb04a21377675bcf009b8d1dd83006ce2464aa537e37bce1faf6d3504f554", "mihomo.exe", 20065674, false},
		{"darwin/amd64", "mihomo-darwin-amd64-compatible-v1.19.34.gz", "703bceaa494732fa456f47e6ac2f06bf0bc5593d4c927d5f61e10f1a31039c37", "mihomo", 22213898, true},
		{"darwin/arm64", "mihomo-darwin-arm64-v1.19.34.gz", "1a7a20eca63fbbaec90137717465bfde488d0db2a3a79b8fadebf9b2545b6e4c", "mihomo", 20649699, true},
		{"linux/amd64", "mihomo-linux-amd64-compatible-v1.19.34.gz", "2763f5b414527f7baf6dc57e3f82f3ab561eedf34bfd7c2f2cde1f7e592efe06", "mihomo", 22766457, true},
		{"linux/arm64", "mihomo-linux-arm64-v1.19.34.gz", "daaf78a6240a282cdfd75bcbf98fe321f6bd52765cc29e79f344191198f0b50f", "mihomo", 20684679, true},
	}
	if len(coreAssets) != len(want) {
		t.Fatalf("assets %d", len(coreAssets))
	}
	for _, tc := range want {
		got, ok := coreAssets[tc.key]
		if !ok || got.Name != tc.name || got.SHA256 != tc.sum || got.Size != tc.size || got.FileName != coreBinaryNameFor(strings.SplitN(tc.key, "/", 2)[0]) {
			t.Fatalf("%s %+v", tc.key, got)
		}
		if tc.gz != (got.Archive == archiveGz) {
			t.Fatalf("%s archive %v", tc.key, got.Archive)
		}
	}
	if runtime.GOOS == "windows" && runtime.GOARCH == "amd64" {
		if AssetName != want[0].name || AssetSHA256 != want[0].sum || AssetSize != want[0].size || BinaryFileName != brand.Current().CoreBinaryName {
			t.Fatalf("exports %s %s %d %s", AssetName, AssetSHA256, AssetSize, BinaryFileName)
		}
		if AssetURL != "https://github.com/MetaCubeX/mihomo/releases/download/v1.19.34/"+AssetName {
			t.Fatal(AssetURL)
		}
	}
}

func TestFakeHeadersForSixTargets(t *testing.T) {
	cases := []struct {
		goos, arch string
		body       []byte
		ok         bool
	}{
		{"windows", "amd64", []byte("MZ..."), true},
		{"windows", "arm64", []byte("MZhello"), true},
		{"windows", "amd64", fakePE(0x8664), true},
		{"windows", "amd64", fakePE(0xAA64), false},
		{"windows", "arm64", fakePE(0xAA64), true},
		{"windows", "arm64", fakePE(0x8664), false},
		{"windows", "amd64", []byte("not-pe"), false},
		{"darwin", "amd64", fakeMachO(cpuTypeAMD64), true},
		{"darwin", "amd64", fakeMachO(cpuTypeARM64), false},
		{"darwin", "amd64", fakeFat(cpuTypeAMD64), true},
		{"darwin", "arm64", fakeMachO(cpuTypeARM64), true},
		{"darwin", "arm64", fakeMachO(cpuTypeAMD64), false},
		{"darwin", "arm64", fakeFat(cpuTypeARM64), true},
		{"linux", "amd64", fakeELF(0x3e), true},
		{"linux", "amd64", fakeELF(0xb7), false},
		{"linux", "arm64", fakeELF(0xb7), true},
		{"linux", "arm64", fakeELF(0x3e), false},
		{"linux", "amd64", fakeMachO(cpuTypeAMD64), false},
		{"darwin", "arm64", fakeELF(0xb7), false},
	}
	for _, tc := range cases {
		a, ok := lookupCoreAsset(tc.goos, tc.arch)
		if !ok {
			t.Fatalf("missing %s/%s", tc.goos, tc.arch)
		}
		if payloadMatches(a, tc.body) != tc.ok {
			t.Fatalf("%s/%s ok=%v len=%d", tc.goos, tc.arch, tc.ok, len(tc.body))
		}
	}
}

func TestGzipInstallAndLimit(t *testing.T) {
	dir := t.TempDir()
	gz := filepath.Join(dir, "core.gz")
	writeGz(t, gz, hostHeader())
	dest := filepath.Join(dir, BinaryFileName)
	if err := extractGz(gz, dest); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		st, err := os.Stat(dest)
		if err != nil || st.Mode().Perm() != 0755 {
			t.Fatalf("mode %v %v", st, err)
		}
	}

	old := maxEXEBytes
	maxEXEBytes = 8
	t.Cleanup(func() { maxEXEBytes = old })
	big := filepath.Join(dir, "big.gz")
	writeGz(t, big, bytes.Repeat([]byte("MZ"), 20))
	err := extractGz(big, filepath.Join(dir, "big.bin"))
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatal(err)
	}
}

func TestWindowsImportRejectsGzAndWrongArch(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip()
	}
	dir := t.TempDir()
	gz := filepath.Join(t.TempDir(), "m.gz")
	writeGz(t, gz, []byte("MZhello"))
	if _, err := importBinaryWithHash(gz, dir, ""); err == nil {
		t.Fatal("expected extension error")
	}
	wrong := uint16(0xAA64)
	if runtime.GOARCH == "arm64" {
		wrong = 0x8664
	}
	src := filepath.Join(t.TempDir(), "bad.exe")
	if err := os.WriteFile(src, fakePE(wrong), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := importBinaryWithHash(src, dir, ""); !errors.Is(err, ErrNoPE) {
		t.Fatalf("wrong arch %v", err)
	}
	good := filepath.Join(t.TempDir(), "good.exe")
	if err := os.WriteFile(good, hostHeader(), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := importBinaryWithHash(good, dir, ""); err != nil {
		t.Fatal(err)
	}
}

func hostHeader() []byte {
	switch runtime.GOOS {
	case "darwin":
		if runtime.GOARCH == "arm64" {
			return fakeMachO(cpuTypeARM64)
		}
		return fakeMachO(cpuTypeAMD64)
	case "linux":
		if runtime.GOARCH == "arm64" {
			return fakeELF(0xb7)
		}
		return fakeELF(0x3e)
	default:
		if runtime.GOARCH == "arm64" {
			return fakePE(0xAA64)
		}
		return fakePE(0x8664)
	}
}

func fakePE(machine uint16) []byte {
	buf := make([]byte, 0x88)
	buf[0] = 'M'
	buf[1] = 'Z'
	binary.LittleEndian.PutUint32(buf[0x3C:], 0x80)
	buf[0x80] = 'P'
	buf[0x81] = 'E'
	binary.LittleEndian.PutUint16(buf[0x84:], machine)
	return buf
}

func fakeMachO(cpu uint32) []byte {
	buf := make([]byte, 8)
	binary.LittleEndian.PutUint32(buf[0:], 0xFEEDFACF)
	binary.LittleEndian.PutUint32(buf[4:], cpu)
	return buf
}

func fakeFat(cpu uint32) []byte {
	buf := make([]byte, 28)
	binary.BigEndian.PutUint32(buf[0:], 0xCAFEBABE)
	binary.BigEndian.PutUint32(buf[4:], 1)
	binary.BigEndian.PutUint32(buf[8:], cpu)
	return buf
}

func fakeELF(machine uint16) []byte {
	buf := make([]byte, 20)
	buf[0] = 0x7f
	buf[1] = 'E'
	buf[2] = 'L'
	buf[3] = 'F'
	buf[4] = 2
	buf[5] = 1
	binary.LittleEndian.PutUint16(buf[18:], machine)
	return buf
}

func writeGz(t *testing.T, path string, body []byte) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := gzip.NewWriter(f)
	if _, err := zw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}
