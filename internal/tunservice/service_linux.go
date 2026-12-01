//go:build linux

package tunservice

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func InstallPlan(coreDir string) (string, error) {
	if _, err := exec.LookPath("setcap"); err == nil {
		if _, err := exec.LookPath("pkexec"); err == nil {
			return "setcap", nil
		}
	}
	if _, err := exec.LookPath("systemctl"); err == nil {
		return "systemd", nil
	}
	return "", errors.New("没有 setcap 或 systemd")
}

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
	plan, err := InstallPlan(coreDir)
	if err != nil {
		return err
	}
	bin := filepath.Join(coreDir, BinaryName())
	if plan == "setcap" {
		return exec.Command("pkexec", "setcap", "cap_net_admin,cap_net_bind_service,cap_dac_read_search+ep", bin).Run()
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	body := "[Unit]\nDescription=Proxy Box TUN\n[Service]\nExecStart=" + systemdQuote(exe) + " --tun-service --service-core " + systemdQuote(coreDir) + "\n[Install]\nWantedBy=multi-user.target\n"
	tmp := filepath.Join(os.TempDir(), "proxybox-tun.service")
	if err := os.WriteFile(tmp, []byte(body), 0o644); err != nil {
		return err
	}
	unit := "/etc/systemd/system/proxybox-tun.service"
	if err := exec.Command("pkexec", "cp", tmp, unit).Run(); err != nil {
		return err
	}
	if err := exec.Command("pkexec", "systemctl", "daemon-reload").Run(); err != nil {
		return err
	}
	return exec.Command("pkexec", "systemctl", "enable", "--now", "proxybox-tun.service").Run()
}

func systemdQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

func Uninstall(coreDir string) error {
	if coreDir != "" {
		bin := filepath.Join(coreDir, BinaryName())
		if _, err := os.Stat(bin); err == nil {
			_ = exec.Command("pkexec", "setcap", "-r", bin).Run()
		}
	}
	_ = exec.Command("pkexec", "systemctl", "disable", "--now", "proxybox-tun.service").Run()
	_ = exec.Command("pkexec", "rm", "-f", "/etc/systemd/system/proxybox-tun.service", "/run/proxybox-tun.sock").Run()
	return exec.Command("pkexec", "systemctl", "daemon-reload").Run()
}

func CapsReady(path string) bool {
	out, err := exec.Command("getcap", path).CombinedOutput()
	if err != nil {
		return false
	}
	text := string(out)
	return strings.Contains(text, "cap_net_admin") && strings.Contains(text, "cap_net_bind_service")
}
