package sysproxy

import (
	"errors"
	"maps"
	"path/filepath"
	"testing"
	"time"
)

type brokenRegistry struct{ Registry }

func (brokenRegistry) GetString(string) (string, bool, error) {
	return "", false, errors.New("read error")
}

func TestWindowsCheckIsReadOnly(t *testing.T) {
	h := newHarness(t)
	for _, tc := range []struct {
		server string
		enable uint32
		want   Status
	}{
		{"127.0.0.1:27890", 1, Active},
		{"http=127.0.0.1:27890;https=127.0.0.1:27890", 1, Active},
		{"http=127.0.0.1:8888;https=127.0.0.1:27890", 1, Other},
		{"127.0.0.1:27890", 0, Disabled},
		{"127.0.0.1:8888", 1, Other},
		{"", 1, Unknown},
	} {
		h.reg.dword[nameProxyEnable] = tc.enable
		h.reg.strs[nameProxyServer] = tc.server
		before := h.reg.clone()
		if got := h.c.check(27890); got != tc.want || !h.reg.equal(before) {
			t.Fatalf("server=%q enabled=%d got=%s, want %s, unchanged=%v", tc.server, tc.enable, got, tc.want, h.reg.equal(before))
		}
	}
	h.reg.strs[nameAutoConfigURL] = "http://localhost/proxy.pac"
	if got := h.c.check(27890); got != Other {
		t.Fatalf("PAC = %s", got)
	}
	h.c.reg = brokenRegistry{h.reg}
	if got := h.c.check(27890); got != Unknown {
		t.Fatalf("read error = %s", got)
	}
	h.requireRefresh(t, 0)
	requireBackupGone(t, h.path)
}

func TestWindowsReenableRestoresReplacementSettings(t *testing.T) {
	for _, takeover := range []string{"disabled", "other", "pac", "other-new-port"} {
		t.Run(takeover, func(t *testing.T) {
			h := newHarness(t)
			seedAll(t, h.reg)
			must(t, h.c.Set("127.0.0.1", 27890, ""))
			switch takeover {
			case "disabled":
				h.reg.dword[nameProxyEnable] = 0
			case "other", "other-new-port":
				h.reg.strs[nameProxyServer] = "other:1234"
				h.reg.strs[nameProxyOverride] = "corp"
			case "pac":
				h.reg.strs[nameAutoConfigURL] = "http://localhost/proxy.pac"
			}
			changed := h.reg.clone()
			if takeover == "other-new-port" {
				must(t, h.c.Set("127.0.0.1", 27891, ""))
				requireApplied(t, h.reg, "127.0.0.1:27891", DefaultBypass)
			} else {
				must(t, h.c.Set("127.0.0.1", 27890, ""))
				requireApplied(t, h.reg, "127.0.0.1:27890", DefaultBypass)
			}
			must(t, h.c.Restore())
			if !h.reg.equal(changed) {
				t.Fatal("restore did not preserve replacement settings")
			}
			requireBackupGone(t, h.path)
		})
	}
}

type denyEnable struct{ Registry }

func (denyEnable) SetDWord(string, uint32) error { return errors.New("ProxyEnable write refused") }

func TestWindowsPartialChangesAreRetryable(t *testing.T) {
	h := newHarness(t)
	seedAll(t, h.reg)
	h.c.reg = denyEnable{h.reg}
	if h.c.Set("127.0.0.1", 27890, "") == nil {
		t.Fatal("expected failed enable")
	}
	requireOriginal(t, h.reg)
	h.c.reg = h.reg
	must(t, h.c.Set("127.0.0.1", 27890, "first"))
	notify := h.c.setOption
	h.c.setOption = func(uintptr) error {
		h.c.setOption = notify
		return errors.New("refresh failed")
	}
	if h.c.Set("127.0.0.1", 27891, "second") == nil {
		t.Fatal("expected failed port change")
	}
	requireApplied(t, h.reg, "127.0.0.1:27890", "first")
	h.c.reg = denyEnable{h.reg}
	if h.c.Restore() == nil {
		t.Fatal("expected failed disable")
	}
	requireApplied(t, h.reg, "127.0.0.1:27890", "first")
	h.c.reg = h.reg
	must(t, h.c.RecoverIfStale(false))
	requireOriginal(t, h.reg)
	requireBackupGone(t, h.path)
}

func TestLinuxPartialChangesAreRetryable(t *testing.T) {
	for _, desktop := range []string{platformGNOME, platformKDE} {
		t.Run(desktop, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), backupName)
			gnome, kde := newGNOMEOS(), newKDEOS()
			env := linuxCmds{Run: gnome.run, Getenv: deskEnv("GNOME", "")}
			vals := gnome.vals
			if desktop == platformKDE {
				env, vals = kdeEnv(kde, true), kde.vals
			}
			before := maps.Clone(vals)
			run := env.Run
			fail := true
			env.Run = func(name string, args ...string) (string, error) {
				if fail && (name == "gsettings" && args[0] == "set" && args[1] == "org.gnome.system.proxy.https" && args[2] == "port" ||
					name == "kwriteconfig6" && args[len(args)-2] == "httpsProxy") {
					return "", errors.New("HTTPS write failed")
				}
				return run(name, args...)
			}
			if setLinux(env, path, "127.0.0.1", 27890, "") == nil || !maps.Equal(before, vals) {
				t.Fatalf("partial enable left settings changed: %v", vals)
			}
			fail = false
			must(t, setLinux(env, path, "127.0.0.1", 27890, ""))
			active := maps.Clone(vals)
			fail = true
			if setLinux(env, path, "127.0.0.1", 27891, "") == nil || !maps.Equal(active, vals) {
				t.Fatalf("partial port change lost active settings: %v", vals)
			}
			if restoreLinux(env, path) == nil || !maps.Equal(active, vals) {
				t.Fatalf("partial restore lost active settings: %v", vals)
			}
			fail = false
			must(t, restoreLinux(env, path))
			if !maps.Equal(before, vals) {
				t.Fatalf("retry lost original settings: %v", vals)
			}
		})
	}
}

func TestDarwinPartialPortChangeRetainsOriginalServices(t *testing.T) {
	box := newDarwinOS()
	path := filepath.Join(t.TempDir(), backupName)
	original := box.clone()
	must(t, setDarwin(box.run, path, "127.0.0.1", 27890, "first"))
	box.fail = func(args []string) error {
		if args[0] == "-setsecurewebproxy" && args[1] == "Ethernet" {
			return errors.New("HTTPS write failed")
		}
		return nil
	}
	if setDarwin(box.run, path, "127.0.0.1", 27891, "second") == nil {
		t.Fatal("expected failed port change")
	}
	active, err := readDarwin(box.run)
	must(t, err)
	if active.status("127.0.0.1:27890") != Active {
		t.Fatal("failed change left mixed listeners")
	}
	if restoreDarwin(box.run, path) == nil {
		t.Fatal("expected interrupted restore")
	}
	box.fail = nil
	must(t, restoreDarwin(box.run, path))
	for name, want := range original {
		got := box.svc[name]
		if got.http != want.http || got.https != want.https || got.socks != want.socks || !sameStrings(got.bypass, want.bypass) {
			t.Fatalf("retry lost original settings for %q: %+v", name, got)
		}
	}
}

func TestDesktopStatusCache(t *testing.T) {
	var cache cmdStatusCache
	calls := 0
	read := func(cmdRun) (cmdBackup, error) {
		calls++
		if calls > 1 {
			return cmdBackup{}, errors.New("unavailable")
		}
		return cmdBackup{Platform: platformGNOME, Values: newGNOMEOS().vals}, nil
	}
	if cache.check(27890, read) != Disabled || cache.check(27890, read) != Disabled || calls != 1 {
		t.Fatal("expected cached disabled status")
	}
	cache.at = time.Now().Add(-time.Minute)
	if cache.check(27890, read) != Unknown || cache.check(27890, read) != Unknown || calls != 2 {
		t.Fatal("failed reads should be rate limited and reported as unknown")
	}
	if cache.check(27891, read) != Unknown || calls != 3 {
		t.Fatal("port change did not invalidate cache")
	}
}

func TestLinuxStatusAndTakeover(t *testing.T) {
	for _, desktop := range []string{platformGNOME, platformKDE} {
		t.Run(desktop, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), backupName)
			gnome, kde := newGNOMEOS(), newKDEOS()
			env := linuxCmds{Run: gnome.run, Getenv: deskEnv("GNOME", "")}
			vals := gnome.vals
			key, replacement := "org.gnome.system.proxy.https host", "'proxy.example'"
			if desktop == platformKDE {
				env = kdeEnv(kde, true)
				vals = kde.vals
				key, replacement = "httpsProxy", "http://proxy.example:1234"
			}
			status := func() Status {
				b, err := readLinux(env, desktop)
				must(t, err)
				return b.status("127.0.0.1:27890")
			}
			if status() != Disabled {
				t.Fatal("expected disabled")
			}
			original := maps.Clone(vals)
			must(t, setLinux(env, path, "127.0.0.1", 27890, ""))
			if status() != Active {
				t.Fatal("expected active")
			}
			vals[key] = replacement
			if status() != Other {
				t.Fatal("expected partial takeover")
			}
			must(t, setLinux(env, path, "127.0.0.1", 27890, ""))
			must(t, restoreLinux(env, path))
			if vals[key] != replacement || vals["httpProxy"] != original["httpProxy"] || vals["org.gnome.system.proxy.http host"] != original["org.gnome.system.proxy.http host"] {
				t.Fatalf("wrong endpoints after restore: %v", vals)
			}
		})
	}
}

func TestDarwinStatusAndTakeover(t *testing.T) {
	box := newDarwinOS()
	path := filepath.Join(t.TempDir(), backupName)
	status := func() Status {
		b, err := readDarwin(box.run)
		must(t, err)
		return b.status("127.0.0.1:27890")
	}
	original := box.clone()
	must(t, setDarwin(box.run, path, "127.0.0.1", 27890, ""))
	if status() != Active {
		t.Fatal("expected active")
	}
	foreign := proxyEndpoint{Enabled: true, Server: "other", Port: "1234"}
	box.svc["Ethernet"].https = foreign
	if status() != Other {
		t.Fatal("expected partial takeover")
	}
	must(t, setDarwin(box.run, path, "127.0.0.1", 27890, ""))
	must(t, restoreDarwin(box.run, path))
	if box.svc["Ethernet"].https != foreign || box.svc["Ethernet"].http != original["Ethernet"].http || box.svc["Wi-Fi"].https != original["Wi-Fi"].https {
		t.Fatal("restore did not preserve replacement proxy")
	}
	if _, err := parseProxyOutput("Enabled: ??"); err == nil {
		t.Fatal("unexpected output interpreted as disabled")
	}
}
