//go:build windows

package tunservice

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const ServiceName = "ProxyBoxTunService"

func InstallPlan(string) (string, error) { return "service", nil }

func Install(coreDir string) error {
	if err := os.MkdirAll(coreDir, 0o755); err != nil {
		return err
	}
	if err := noteOwner(coreDir); err != nil {
		return err
	}
	if _, err := loadOrCreateToken(filepath.Join(coreDir, "tun-token")); err != nil {
		return err
	}
	if !elevated() {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		verb, _ := windows.UTF16PtrFromString("runas")
		file, _ := windows.UTF16PtrFromString(exe)
		args, _ := windows.UTF16PtrFromString("--service-install --service-core " + quoteWindows(coreDir))
		return windows.ShellExecute(0, verb, file, args, nil, windows.SW_HIDE)
	}
	return installElevated(coreDir)
}

func quoteWindows(s string) string {
	if s == "" {
		return `""`
	}
	if !strings.ContainsAny(s, " \t\"") {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}

func installElevated(coreDir string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	cfg := mgr.Config{
		DisplayName: "Proxy Box TUN",
		StartType:   mgr.StartAutomatic,
	}
	s, err := m.CreateService(ServiceName, exe, cfg, "--tun-service", "--service-core", coreDir)
	if err != nil {
		return err
	}
	defer s.Close()
	return s.Start()
}

func Uninstall(string) error {
	if !elevated() {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		verb, _ := windows.UTF16PtrFromString("runas")
		file, _ := windows.UTF16PtrFromString(exe)
		args, _ := windows.UTF16PtrFromString("--service-uninstall")
		return windows.ShellExecute(0, verb, file, args, nil, windows.SW_HIDE)
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(ServiceName)
	if err != nil {
		return err
	}
	defer s.Close()
	_, _ = s.Control(svc.Stop)
	return s.Delete()
}

func CapsReady(string) bool { return false }

func elevated() bool {
	var token windows.Token
	err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token)
	if err != nil {
		return false
	}
	defer token.Close()
	return token.IsElevated()
}
