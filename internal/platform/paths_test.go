package platform

import (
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
