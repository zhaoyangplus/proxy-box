package tunservice

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"proxy-box/internal/brand"
)

func TestRootsIncludeAppDirAndMacResources(t *testing.T) {
	if runtime.GOOS == "windows" {
		win := rootsFor(`C:\Users\me\AppData\Local\ProxyBox\core`, `C:\Program Files\ProxyBox\ProxyBox.exe`)
		if !containsPath(win, `C:\Program Files\ProxyBox`) || !containsPath(win, `C:\Users\me\AppData\Local\ProxyBox\core`) {
			t.Fatalf("windows roots %v", win)
		}
	}
	mac := rootsFor("/Users/me/.proxy-box/core", "/Applications/ProxyBox.app/Contents/MacOS/ProxyBox")
	if !containsPath(mac, "/Applications/ProxyBox.app/Contents/Resources") || !containsPath(mac, "/Applications/ProxyBox.app/Contents/MacOS") {
		t.Fatalf("mac roots %v", mac)
	}
}

func TestListenPublishesAddress(t *testing.T) {
	dir := t.TempDir()
	token := bytes32(9)
	srv, err := Listen(Options{Token: token, StateDir: dir, AuthorizedRoots: []string{dir}, WatchInterval: time.Hour, Grace: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	got, err := os.ReadFile(filepath.Join(dir, "tun-addr"))
	if err != nil || string(got) != srv.Addr() {
		t.Fatalf("addr %q err %v want %s", got, err, srv.Addr())
	}
	if err := os.WriteFile(filepath.Join(dir, "tun-token"), token, 0o600); err != nil {
		t.Fatal(err)
	}
	client, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	on, err := client.Running(background())
	if err != nil || on {
		t.Fatalf("running %v %v", on, err)
	}
	state := Inspect(dir)
	if !state.Ready || !state.Running {
		t.Fatalf("responsive helper without a managed core must still be ready: %+v", state)
	}
}

func TestResolveMihomoRespectsProfile(t *testing.T) {
	app := t.TempDir()
	core := t.TempDir()
	beside := filepath.Join(app, BinaryName())
	if err := os.WriteFile(beside, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	inCore := filepath.Join(core, BinaryName())
	if err := os.WriteFile(inCore, []byte("y"), 0o755); err != nil {
		t.Fatal(err)
	}
	got := resolveMihomo(core, filepath.Join(app, "ProxyBox"))
	want := beside
	if brand.Stealth() {
		want = inCore
	}
	if got != want {
		t.Fatalf("where to locate core: %q, want %q", got, want)
	}
	got = resolveMihomo(core, filepath.Join(t.TempDir(), "ProxyBox"))
	if got != inCore {
		t.Fatalf("core %s", got)
	}
}

func containsPath(list []string, want string) bool {
	for _, item := range list {
		if filepath.Clean(item) == filepath.Clean(want) {
			return true
		}
	}
	return false
}
