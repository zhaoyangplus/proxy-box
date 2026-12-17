package platform

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"proxy-box/internal/brand"
)

func TestConfigBaseDirHonorsProxyBoxHome(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(brand.Current().HomeEnvVar, dir)
	got, err := ConfigBaseDir()
	if err != nil {
		t.Fatal(err)
	}
	want := dir
	if got != want {
		t.Fatalf("config %s want %s", got, want)
	}
}

func TestNewPrivacyConfigDirectoryIsOwnerOnlyOnPOSIX(t *testing.T) {
	if !brand.Stealth() || runtime.GOOS == "windows" {
		t.Skip("POSIX privacy default")
	}
	dir := filepath.Join(t.TempDir(), "private")
	t.Setenv(brand.Current().HomeEnvVar, dir)
	if _, err := ConfigBaseDir(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("config directory is not owner-only: %04o", info.Mode().Perm())
	}
}

func TestCurrentMatchesRuntime(t *testing.T) {
	info := Current()
	if info.OS != runtime.GOOS || info.Arch != runtime.GOARCH {
		t.Fatalf("info %+v", info)
	}
	if runtime.GOOS == "windows" && info.Shell != "powershell" {
		t.Fatalf("shell %s", info.Shell)
	}
	if runtime.GOOS != "windows" && info.Shell != "posix" {
		t.Fatalf("shell %s", info.Shell)
	}
}
