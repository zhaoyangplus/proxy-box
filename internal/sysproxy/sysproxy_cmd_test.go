package sysproxy

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"proxy-box/internal/brand"
)

func TestUnixBackupPath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(brand.Current().HomeEnvVar, dir)
	got, err := unixBackupPath()
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(dir, backupName) {
		t.Fatalf("backup path = %s", got)
	}
}

func TestRecoverUnlessRunning(t *testing.T) {
	called := false
	if err := restoreUnlessCoreRunning(true, func() error {
		called = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("restore ran while the core was running")
	}
	err := restoreUnlessCoreRunning(false, func() error {
		called = true
		return errors.New("restore failed")
	})
	if err == nil || !called {
		t.Fatalf("stopped core: called=%v err=%v", called, err)
	}
}

func TestDarwinSetRestore(t *testing.T) {
	osBox := newDarwinOS()
	original := osBox.clone()
	path := filepath.Join(t.TempDir(), backupName)

	if err := setDarwin(osBox.run, path, "127.0.0.1", 27890, ""); err != nil {
		t.Fatal(err)
	}
	wifiSet := callPos(osBox.calls, networksetupBin, "-setwebproxy", "Wi-Fi", "127.0.0.1", "27890", "off")
	ethSet := callPos(osBox.calls, networksetupBin, "-setwebproxy", "Ethernet", "127.0.0.1", "27890", "off")
	usbSet := callPos(osBox.calls, networksetupBin, "-setwebproxy", "USB 10/100/1000 LAN", "127.0.0.1", "27890", "off")
	if wifiSet < 0 || ethSet < 0 || usbSet < 0 || wifiSet > ethSet || ethSet > usbSet {
		t.Fatalf("proxy set order = wifi %d ethernet %d usb %d", wifiSet, ethSet, usbSet)
	}
	if callPos(osBox.calls, networksetupBin, "-setsocksfirewallproxy", "Wi-Fi", "127.0.0.1", "27890", "off") < 0 {
		t.Fatal("socks proxy was not enabled")
	}
	assertBypassCall(t, osBox.calls, "Wi-Fi")
	for _, call := range osBox.calls {
		for _, arg := range call {
			if strings.Contains(arg, "Bluetooth") || arg == "<local>" {
				t.Fatalf("unexpected arg %q in %q", arg, call)
			}
		}
	}
	if osBox.svc["Wi-Fi"].http.Server != "127.0.0.1" || osBox.svc["Wi-Fi"].http.Port != "27890" || !osBox.svc["Wi-Fi"].http.Enabled {
		t.Fatalf("live Wi-Fi HTTP = %+v", osBox.svc["Wi-Fi"].http)
	}

	saved, ok, err := loadCmdBackup(path)
	if err != nil || !ok {
		t.Fatalf("backup ok=%v err=%v", ok, err)
	}
	if saved.Platform != platformDarwin || saved.Applied != "127.0.0.1:27890" {
		t.Fatalf("backup header = %+v", saved)
	}
	if len(saved.Services) != 3 || saved.Services[0].Name != "Wi-Fi" || saved.Services[1].Name != "Ethernet" || saved.Services[2].Name != "USB 10/100/1000 LAN" {
		t.Fatalf("backed up services = %+v", serviceNames(saved.Services))
	}
	if saved.Services[0].HTTP != original["Wi-Fi"].http || saved.Services[0].HTTPS != original["Wi-Fi"].https {
		t.Fatalf("Wi-Fi backup = HTTP %+v HTTPS %+v", saved.Services[0].HTTP, saved.Services[0].HTTPS)
	}

	osBox.calls = nil
	if err := setDarwin(osBox.run, path, "127.0.0.1", 27891, "only.example"); err != nil {
		t.Fatal(err)
	}
	saved, ok, err = loadCmdBackup(path)
	if err != nil || !ok {
		t.Fatal(err)
	}
	if saved.Applied != "127.0.0.1:27891" || saved.Services[0].HTTP != original["Wi-Fi"].http {
		t.Fatalf("second backup changed the original: applied=%s http=%+v", saved.Applied, saved.Services[0].HTTP)
	}
	if osBox.svc["Ethernet"].http.Port != "27891" {
		t.Fatalf("second set port = %s", osBox.svc["Ethernet"].http.Port)
	}

	osBox.calls = nil
	if err := restoreDarwin(osBox.run, path); err != nil {
		t.Fatal(err)
	}
	for name, want := range original {
		got := osBox.svc[name]
		if got.http != want.http || got.https != want.https || got.socks != want.socks || !sameStrings(got.bypass, want.bypass) {
			t.Fatalf("%s after restore = HTTP %+v HTTPS %+v SOCKS %+v bypass %q, want HTTP %+v HTTPS %+v SOCKS %+v bypass %q",
				name, got.http, got.https, got.socks, got.bypass, want.http, want.https, want.socks, want.bypass)
		}
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Fatalf("backup still present: %v", statErr)
	}
	if err := restoreDarwin(osBox.run, path); err != nil {
		t.Fatal(err)
	}
}

func TestDarwinPermissionAndCommandFailure(t *testing.T) {
	t.Run("permission", func(t *testing.T) {
		osBox := newDarwinOS()
		osBox.fail = func(args []string) error {
			return errors.New("Command requires admin privileges.")
		}
		path := filepath.Join(t.TempDir(), backupName)
		err := setDarwin(osBox.run, path, "127.0.0.1", 27890, "localhost")
		if err == nil || !strings.Contains(err.Error(), "系统代理权限被拒绝") {
			t.Fatalf("err = %v", err)
		}
		if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
			t.Fatalf("backup after permission failure: %v", statErr)
		}
		if osBox.svc["Wi-Fi"].http.Server != "10.0.0.1" {
			t.Fatal("permission failure changed Wi-Fi")
		}
	})

	t.Run("command failure", func(t *testing.T) {
		osBox := newDarwinOS()
		osBox.fail = func(args []string) error {
			if len(args) > 0 && args[0] == "-setwebproxy" {
				return errors.New("setwebproxy failed")
			}
			return nil
		}
		path := filepath.Join(t.TempDir(), backupName)
		err := setDarwin(osBox.run, path, "127.0.0.1", 27890, "localhost")
		if err == nil || !strings.Contains(err.Error(), "系统代理命令失败") {
			t.Fatalf("err = %v", err)
		}
		saved, ok, loadErr := loadCmdBackup(path)
		if loadErr != nil || !ok || saved.Services[0].HTTP.Server != "10.0.0.1" {
			t.Fatalf("backup after command failure ok=%v err=%v saved=%+v", ok, loadErr, saved.Services)
		}
	})
}

func TestDarwinRejectsBadEndpoint(t *testing.T) {
	osBox := newDarwinOS()
	path := filepath.Join(t.TempDir(), backupName)
	if err := setDarwin(osBox.run, path, "bad host", 27890, "localhost"); err == nil {
		t.Fatal("expected invalid host")
	}
	if len(osBox.calls) != 0 {
		t.Fatalf("commands ran: %q", osBox.calls)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Fatal("backup created for an invalid endpoint")
	}
}

func TestLinuxUnsupportedDesktop(t *testing.T) {
	cases := []struct {
		xdg, session, want string
	}{
		{xdg: "Hyprland", want: "Hyprland"},
		{xdg: "sway", want: "不支持"},
		{session: "i3", want: "i3"},
		{xdg: "XFCE", session: "xubuntu", want: "不支持"},
		{want: "未检测到桌面环境"},
	}
	for _, tc := range cases {
		name := tc.xdg + "/" + tc.session
		t.Run(name, func(t *testing.T) {
			var calls int
			env := linuxCmds{
				Run: func(string, ...string) (string, error) {
					calls++
					return "", nil
				},
				Getenv: deskEnv(tc.xdg, tc.session),
			}
			err := setLinux(env, filepath.Join(t.TempDir(), backupName), "127.0.0.1", 27890, "")
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "不支持") {
				t.Fatalf("err = %v", err)
			}
			if calls != 0 {
				t.Fatalf("unsupported desktop ran %d commands", calls)
			}
		})
	}
}

func TestLinuxGNOMEFamilies(t *testing.T) {
	families := []struct{ xdg, session string }{
		{"GNOME", ""},
		{"ubuntu:GNOME", "ubuntu"},
		{"Budgie:GNOME", ""},
		{"X-Cinnamon", ""},
		{"MATE", "mate"},
	}
	for _, family := range families {
		t.Run(family.xdg, func(t *testing.T) {
			var calls [][]string
			env := linuxCmds{
				Run: func(name string, args ...string) (string, error) {
					calls = append(calls, append([]string{name}, args...))
					if name == "gsettings" && len(args) > 0 && args[0] == "get" {
						return "'old'", nil
					}
					return "", nil
				},
				Getenv: deskEnv(family.xdg, family.session),
			}
			if err := setLinux(env, filepath.Join(t.TempDir(), backupName), "127.0.0.1", 27890, "localhost"); err != nil {
				t.Fatal(err)
			}
			if callPos(calls, "gsettings", "set", "org.gnome.system.proxy", "mode", "'manual'") < 0 {
				t.Fatal("gsettings did not switch the proxy to manual")
			}
		})
	}
}

func TestLinuxGNOMESetRestore(t *testing.T) {
	box := newGNOMEOS()
	original := box.clone()
	path := filepath.Join(t.TempDir(), backupName)
	env := linuxCmds{Run: box.run, Getenv: deskEnv("ubuntu:GNOME", "ubuntu")}

	if err := setLinux(env, path, "127.0.0.1", 27890, ""); err != nil {
		t.Fatal(err)
	}
	if box.vals[gnomeID("org.gnome.system.proxy", "mode")] != "'manual'" {
		t.Fatalf("mode = %s", box.vals[gnomeID("org.gnome.system.proxy", "mode")])
	}
	if box.vals[gnomeID("org.gnome.system.proxy.http", "host")] != "'127.0.0.1'" || box.vals[gnomeID("org.gnome.system.proxy.http", "port")] != "27890" {
		t.Fatalf("http = %s %s", box.vals[gnomeID("org.gnome.system.proxy.http", "host")], box.vals[gnomeID("org.gnome.system.proxy.http", "port")])
	}
	if box.vals[gnomeID("org.gnome.system.proxy.socks", "port")] != "27890" {
		t.Fatal("socks port was not set")
	}
	ignore := box.vals[gnomeID("org.gnome.system.proxy", "ignore-hosts")]
	if !strings.Contains(ignore, "'localhost'") || !strings.Contains(ignore, "'*.local'") || strings.Contains(ignore, "<local>") {
		t.Fatalf("ignore-hosts = %s", ignore)
	}
	saved, ok, err := loadCmdBackup(path)
	if err != nil || !ok {
		t.Fatal(err)
	}
	if saved.Platform != platformGNOME || saved.Applied != "127.0.0.1:27890" || saved.Values[gnomeID("org.gnome.system.proxy", "mode")] != "'none'" {
		t.Fatalf("backup = %+v", saved)
	}

	if err := setLinux(env, path, "127.0.0.1", 27891, "only.example"); err != nil {
		t.Fatal(err)
	}
	saved, _, err = loadCmdBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Values[gnomeID("org.gnome.system.proxy.http", "host")] != "'10.0.0.1'" || saved.Applied != "127.0.0.1:27891" {
		t.Fatalf("second backup = %+v", saved.Values)
	}

	if err := restoreLinux(env, path); err != nil {
		t.Fatal(err)
	}
	for key, want := range original {
		if box.vals[key] != want {
			t.Fatalf("%s = %s, want %s", key, box.vals[key], want)
		}
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Fatalf("backup still present: %v", statErr)
	}
}

func TestLinuxGNOMEPermission(t *testing.T) {
	path := filepath.Join(t.TempDir(), backupName)
	env := linuxCmds{
		Run: func(string, ...string) (string, error) {
			return "", errors.New("GDBus.Error: Permission denied")
		},
		Getenv: deskEnv("GNOME", ""),
	}
	err := setLinux(env, path, "127.0.0.1", 27890, "")
	if err == nil || !strings.Contains(err.Error(), "系统代理权限被拒绝") {
		t.Fatalf("err = %v", err)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Fatalf("backup after permission failure: %v", statErr)
	}
}

func TestLinuxKDESetRestore(t *testing.T) {
	t.Run("kwriteconfig6", func(t *testing.T) {
		assertKDESetRestore(t, true)
	})
	t.Run("fallback to kwriteconfig5", func(t *testing.T) {
		assertKDESetRestore(t, false)
	})
}

func TestLinuxKDERefreshFailure(t *testing.T) {
	box := newKDEOS()
	box.dbusErr = errors.New("Failed to connect to session bus")
	original := box.clone()
	path := filepath.Join(t.TempDir(), backupName)
	env := kdeEnv(box, false)
	err := setLinux(env, path, "127.0.0.1", 27890, "localhost")
	if err == nil || !strings.Contains(err.Error(), "系统代理命令失败") {
		t.Fatalf("err = %v", err)
	}
	if _, statErr := os.Stat(path); statErr != nil {
		t.Fatal(statErr)
	}
	box.dbusErr = nil
	if err := restoreLinux(env, path); err != nil {
		t.Fatal(err)
	}
	for key, want := range original {
		if box.vals[key] != want {
			t.Fatalf("%s = %s, want %s", key, box.vals[key], want)
		}
	}
}

func assertKDESetRestore(t *testing.T, prefer6 bool) {
	t.Helper()
	box := newKDEOS()
	original := box.clone()
	path := filepath.Join(t.TempDir(), backupName)
	env := kdeEnv(box, prefer6)
	if err := setLinux(env, path, "127.0.0.1", 27890, ""); err != nil {
		t.Fatal(err)
	}
	writeTool := "kwriteconfig5"
	readTool := "kreadconfig5"
	if prefer6 {
		writeTool = "kwriteconfig6"
		readTool = "kreadconfig6"
	}
	if callPos(box.calls, writeTool, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", "ProxyType", "1") < 0 {
		t.Fatalf("missing %s ProxyType write: %q", writeTool, box.calls)
	}
	if callPos(box.calls, writeTool, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", "httpProxy", "http://127.0.0.1:27890") < 0 {
		t.Fatal("httpProxy was not set")
	}
	if callPos(box.calls, writeTool, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", "socksProxy", "socks://127.0.0.1:27890") < 0 {
		t.Fatal("socksProxy was not set")
	}
	if callPos(box.calls, "dbus-send", "--session", "--type=signal", "/KIO/Scheduler", "org.kde.KIO.Scheduler.reparseSlaveConfiguration", "string:") < 0 {
		t.Fatal("KDE was not refreshed")
	}
	otherWrite := "kwriteconfig6"
	otherRead := "kreadconfig6"
	if prefer6 {
		otherWrite = "kwriteconfig5"
		otherRead = "kreadconfig5"
	}
	if callPos(box.calls, otherWrite) >= 0 || callPos(box.calls, otherRead) >= 0 || callPos(box.calls, readTool) < 0 {
		t.Fatalf("tool choice = %q", box.calls)
	}
	saved, ok, err := loadCmdBackup(path)
	if err != nil || !ok || saved.Values["httpProxy"] != original["httpProxy"] || saved.Platform != platformKDE {
		t.Fatalf("backup ok=%v err=%v values=%v", ok, err, saved.Values)
	}
	if err := restoreLinux(env, path); err != nil {
		t.Fatal(err)
	}
	for key, want := range original {
		if box.vals[key] != want {
			t.Fatalf("%s = %s, want %s", key, box.vals[key], want)
		}
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Fatalf("backup still present: %v", statErr)
	}
}

func deskEnv(xdg, session string) func(string) string {
	return func(key string) string {
		switch key {
		case "XDG_CURRENT_DESKTOP":
			return xdg
		case "DESKTOP_SESSION":
			return session
		default:
			return ""
		}
	}
}

func kdeEnv(box *kdeOS, prefer6 bool) linuxCmds {
	return linuxCmds{
		Run:    box.run,
		Getenv: deskEnv("KDE", "plasma"),
		LookPath: func(file string) (string, error) {
			switch file {
			case "kwriteconfig6", "kreadconfig6":
				if prefer6 {
					return file, nil
				}
				return "", errors.New("executable file not found")
			case "kwriteconfig5", "kreadconfig5":
				return file, nil
			default:
				return "", errors.New("executable file not found")
			}
		},
	}
}

func callPos(calls [][]string, parts ...string) int {
	for i, call := range calls {
		if len(call) < len(parts) {
			continue
		}
		match := true
		for j, part := range parts {
			if call[j] != part {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

func assertBypassCall(t *testing.T, calls [][]string, service string) {
	t.Helper()
	for _, call := range calls {
		if len(call) < 4 || call[0] != networksetupBin || call[1] != "-setproxybypassdomains" || call[2] != service {
			continue
		}
		got := strings.Join(call[3:], " ")
		if !strings.Contains(got, "localhost") || !strings.Contains(got, "127.*") || !strings.Contains(got, "*.local") || strings.Contains(got, "<local>") {
			t.Fatalf("bypass = %q", call[3:])
		}
		return
	}
	t.Fatalf("missing bypass for %s", service)
}

func serviceNames(services []serviceSnapshot) []string {
	names := make([]string, len(services))
	for i, svc := range services {
		names[i] = svc.Name
	}
	return names
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

type darwinSvc struct {
	http, https, socks proxyEndpoint
	bypass             []string
}

type darwinOS struct {
	order []string
	svc   map[string]*darwinSvc
	calls [][]string
	fail  func(args []string) error
}

func newDarwinOS() *darwinOS {
	box := &darwinOS{
		order: []string{"USB 10/100/1000 LAN", "Ethernet", "*Bluetooth PAN", "Wi-Fi"},
		svc: map[string]*darwinSvc{
			"Wi-Fi": {
				http:   proxyEndpoint{Server: "10.0.0.1", Port: "8888"},
				https:  proxyEndpoint{Enabled: true, Server: "10.0.0.2", Port: "8443"},
				socks:  proxyEndpoint{Server: "10.0.0.3", Port: "1080"},
				bypass: []string{"*.local", "169.254/16"},
			},
			"Ethernet": {
				http:   proxyEndpoint{Server: "10.1.0.1", Port: "8888"},
				https:  proxyEndpoint{Enabled: true, Server: "10.1.0.2", Port: "8443"},
				socks:  proxyEndpoint{Server: "10.1.0.3", Port: "1080"},
				bypass: []string{"*.local"},
			},
			"USB 10/100/1000 LAN": {
				http:  proxyEndpoint{Server: "10.2.0.1", Port: "8888"},
				https: proxyEndpoint{Enabled: true, Server: "10.2.0.2", Port: "8443"},
				socks: proxyEndpoint{Server: "10.2.0.3", Port: "1080"},
			},
		},
	}
	return box
}

func (d *darwinOS) clone() map[string]darwinSvc {
	out := make(map[string]darwinSvc, len(d.svc))
	for name, svc := range d.svc {
		item := *svc
		item.bypass = append([]string(nil), svc.bypass...)
		out[name] = item
	}
	return out
}

func (d *darwinOS) run(name string, args ...string) (string, error) {
	d.calls = append(d.calls, append([]string{name}, append([]string(nil), args...)...))
	if name != networksetupBin {
		return "", fmt.Errorf("unexpected command %s", name)
	}
	if d.fail != nil {
		if err := d.fail(args); err != nil {
			return "", err
		}
	}
	if len(args) == 0 {
		return "", errors.New("missing networksetup args")
	}
	switch args[0] {
	case "-listallnetworkservices":
		var b strings.Builder
		b.WriteString("An asterisk (*) denotes that a network service is disabled.\n")
		for _, line := range d.order {
			b.WriteString(line)
			b.WriteByte('\n')
		}
		return b.String(), nil
	case "-getwebproxy", "-getsecurewebproxy", "-getsocksfirewallproxy":
		svc, err := d.service(args)
		if err != nil {
			return "", err
		}
		ep := endpointFor(svc, args[0])
		if ep == nil {
			return "", fmt.Errorf("unknown get %s", args[0])
		}
		return formatProxy(*ep), nil
	case "-getproxybypassdomains":
		svc, err := d.service(args)
		if err != nil {
			return "", err
		}
		if len(svc.bypass) == 0 {
			return "There aren't any bypass domains set on " + args[1] + ".", nil
		}
		return strings.Join(svc.bypass, "\n"), nil
	case "-setwebproxy", "-setsecurewebproxy", "-setsocksfirewallproxy":
		svc, err := d.service(args)
		if err != nil {
			return "", err
		}
		if len(args) < 5 {
			return "", fmt.Errorf("short %s", args[0])
		}
		ep := endpointFor(svc, args[0])
		ep.Server = args[2]
		ep.Port = args[3]
		ep.Enabled = true
		return "", nil
	case "-setwebproxystate", "-setsecurewebproxystate", "-setsocksfirewallproxystate":
		svc, err := d.service(args)
		if err != nil {
			return "", err
		}
		if len(args) < 3 {
			return "", fmt.Errorf("short %s", args[0])
		}
		ep := endpointFor(svc, args[0])
		ep.Enabled = args[2] == "on"
		return "", nil
	case "-setproxybypassdomains":
		svc, err := d.service(args)
		if err != nil {
			return "", err
		}
		if len(args) == 3 && args[2] == "Empty" {
			svc.bypass = nil
			return "", nil
		}
		svc.bypass = append([]string(nil), args[2:]...)
		return "", nil
	default:
		return "", fmt.Errorf("unexpected networksetup %q", args)
	}
}

func (d *darwinOS) service(args []string) (*darwinSvc, error) {
	if len(args) < 2 {
		return nil, fmt.Errorf("missing service in %q", args)
	}
	svc := d.svc[args[1]]
	if svc == nil {
		return nil, fmt.Errorf("unknown service %s", args[1])
	}
	return svc, nil
}

func endpointFor(svc *darwinSvc, flag string) *proxyEndpoint {
	switch flag {
	case "-getwebproxy", "-setwebproxy", "-setwebproxystate":
		return &svc.http
	case "-getsecurewebproxy", "-setsecurewebproxy", "-setsecurewebproxystate":
		return &svc.https
	case "-getsocksfirewallproxy", "-setsocksfirewallproxy", "-setsocksfirewallproxystate":
		return &svc.socks
	default:
		return nil
	}
}

func formatProxy(ep proxyEndpoint) string {
	enabled := "No"
	if ep.Enabled {
		enabled = "Yes"
	}
	return fmt.Sprintf("Enabled: %s\nServer: %s\nPort: %s\nAuthenticated Proxy Enabled: 0\n", enabled, ep.Server, ep.Port)
}

type gnomeOS struct {
	vals  map[string]string
	calls [][]string
}

func newGNOMEOS() *gnomeOS {
	return &gnomeOS{vals: map[string]string{
		gnomeID("org.gnome.system.proxy", "mode"):         "'none'",
		gnomeID("org.gnome.system.proxy", "ignore-hosts"): "['localhost']",
		gnomeID("org.gnome.system.proxy.http", "enabled"): "false",
		gnomeID("org.gnome.system.proxy.http", "host"):    "'10.0.0.1'",
		gnomeID("org.gnome.system.proxy.http", "port"):    "8080",
		gnomeID("org.gnome.system.proxy.https", "host"):   "'10.0.0.2'",
		gnomeID("org.gnome.system.proxy.https", "port"):   "8443",
		gnomeID("org.gnome.system.proxy.socks", "host"):   "''",
		gnomeID("org.gnome.system.proxy.socks", "port"):   "0",
	}}
}

func (g *gnomeOS) clone() map[string]string {
	out := make(map[string]string, len(g.vals))
	for key, value := range g.vals {
		out[key] = value
	}
	return out
}

func (g *gnomeOS) run(name string, args ...string) (string, error) {
	g.calls = append(g.calls, append([]string{name}, append([]string(nil), args...)...))
	if name != "gsettings" || len(args) < 3 {
		return "", fmt.Errorf("unexpected %s %q", name, args)
	}
	id := gnomeID(args[1], args[2])
	switch args[0] {
	case "get":
		value, ok := g.vals[id]
		if !ok {
			return "", fmt.Errorf("unexpected get %s", id)
		}
		return value, nil
	case "set":
		if len(args) < 4 {
			return "", fmt.Errorf("short set %s", id)
		}
		if _, ok := g.vals[id]; !ok {
			return "", fmt.Errorf("unexpected set %s", id)
		}
		g.vals[id] = args[3]
		return "", nil
	default:
		return "", fmt.Errorf("unexpected gsettings %s", args[0])
	}
}

type kdeOS struct {
	vals    map[string]string
	calls   [][]string
	dbusErr error
}

func newKDEOS() *kdeOS {
	return &kdeOS{vals: map[string]string{
		"ProxyType":  "0",
		"httpProxy":  "http://10.0.0.1:8080",
		"httpsProxy": "http://10.0.0.2:8080",
		"socksProxy": "socks://10.0.0.3:1080",
		"NoProxyFor": "localhost",
	}}
}

func (k *kdeOS) clone() map[string]string {
	out := make(map[string]string, len(k.vals))
	for key, value := range k.vals {
		out[key] = value
	}
	return out
}

func (k *kdeOS) run(name string, args ...string) (string, error) {
	k.calls = append(k.calls, append([]string{name}, append([]string(nil), args...)...))
	base := filepath.Base(name)
	switch {
	case strings.HasPrefix(base, "kreadconfig"):
		key, err := kdeKey(args)
		if err != nil {
			return "", err
		}
		value, ok := k.vals[key]
		if !ok {
			return "", fmt.Errorf("unexpected read %s", key)
		}
		return value, nil
	case strings.HasPrefix(base, "kwriteconfig"):
		key, err := kdeKey(args)
		if err != nil {
			return "", err
		}
		if _, ok := k.vals[key]; !ok {
			return "", fmt.Errorf("unexpected write %s", key)
		}
		if len(args) == 0 {
			return "", errors.New("missing kwriteconfig value")
		}
		k.vals[key] = args[len(args)-1]
		return "", nil
	case base == "dbus-send":
		return "", k.dbusErr
	default:
		return "", fmt.Errorf("unexpected command %s", name)
	}
}

func kdeKey(args []string) (string, error) {
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "--key" {
			return args[i+1], nil
		}
	}
	return "", fmt.Errorf("missing --key in %q", args)
}
