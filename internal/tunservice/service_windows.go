//go:build windows

package tunservice

import (
	"os"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const ServiceName = "ProxyBoxTunService"

func InstallPlan(string) (string, error) { return "service", nil }

func Install(coreDir string) error {
	if !elevated() {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		verb, _ := windows.UTF16PtrFromString("runas")
		file, _ := windows.UTF16PtrFromString(exe)
		args, _ := windows.UTF16PtrFromString("--service-install --service-core " + coreDir)
		return windows.ShellExecute(0, verb, file, args, nil, windows.SW_HIDE)
	}
	return installElevated(coreDir)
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

func Uninstall() error {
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
