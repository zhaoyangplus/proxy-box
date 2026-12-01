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
	plan, err := InstallPlan(coreDir)
	if err != nil {
		return err
	}
	bin := filepath.Join(coreDir, BinaryName())
	if plan == "setcap" {
		return exec.Command("pkexec", "setcap", "cap_net_admin,cap_net_bind_service,cap_dac_read_search+ep", bin).Run()
	}
	unit := "/etc/systemd/system/proxybox-tun.service"
	body := "[Unit]\nDescription=Proxy Box TUN\n[Service]\nExecStart=" + bin + "\n[Install]\nWantedBy=multi-user.target\n"
	if err := os.WriteFile(unit, []byte(body), 0644); err != nil {
		return err
	}
	if err := exec.Command("systemctl", "daemon-reload").Run(); err != nil {
		return err
	}
	return exec.Command("systemctl", "enable", "--now", "proxybox-tun.service").Run()
}

func Uninstall() error {
	_ = exec.Command("systemctl", "disable", "--now", "proxybox-tun.service").Run()
	_ = os.Remove("/etc/systemd/system/proxybox-tun.service")
	_ = os.Remove("/run/proxybox-tun.sock")
	return exec.Command("systemctl", "daemon-reload").Run()
}

func CapsReady(path string) bool {
	out, err := exec.Command("getcap", path).CombinedOutput()
	if err != nil {
		return false
	}
	text := string(out)
	return strings.Contains(text, "cap_net_admin") && strings.Contains(text, "cap_net_bind_service")
}
