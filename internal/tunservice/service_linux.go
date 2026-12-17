//go:build linux

package tunservice

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"proxy-box/internal/brand"
)

var systemdUnitName = brand.Current().TunServiceName + ".service"

func serviceStatus(ctx context.Context) Status {
	st := Status{Mode: "systemd"}
	out, err := exec.CommandContext(ctx, "systemctl", "show", systemdUnitName, "--property=LoadState,ActiveState").Output()
	if err == nil {
		state := string(out)
		st.Known = strings.Contains(state, "LoadState=")
		st.Installed = st.Known && !strings.Contains(state, "LoadState=not-found")
		st.Running = strings.Contains(state, "ActiveState=active")
	} else {
		_, err = os.Stat(filepath.Join("/etc/systemd/system", systemdUnitName))
		st.Installed = err == nil
		st.Known = os.IsNotExist(err)
	}
	if !st.Installed {
		if mode, err := InstallPlan(""); err == nil {
			st.Mode = mode
		}
	}
	return st
}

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
	if plan == "setcap" {
		bin, err := locateMihomo(coreDir)
		if err != nil {
			return err
		}
		if brand.Stealth() {
			root, err := filepath.Abs(coreDir)
			if err != nil {
				return err
			}
			bin = filepath.Join(root, BinaryName())
			if err := ValidateLaunch(bin, root, []string{root}, nil); err != nil {
				return errors.Join(errors.New("TUN 需要缓存目录内的官方内核"), err)
			}
		}
		return exec.Command("pkexec", "setcap", "cap_net_admin,cap_net_bind_service,cap_dac_read_search+ep", bin).Run()
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	body := "[Unit]\nDescription=" + brand.Current().TunDisplayName + "\n[Service]\nExecStart=" + systemdQuote(exe) + " --tun-service --service-core " + systemdQuote(coreDir) + "\n[Install]\nWantedBy=multi-user.target\n"
	tmp := filepath.Join(os.TempDir(), systemdUnitName)
	if err := os.WriteFile(tmp, []byte(body), 0o644); err != nil {
		return err
	}
	unit := filepath.Join("/etc/systemd/system", systemdUnitName)
	if err := exec.Command("pkexec", "cp", tmp, unit).Run(); err != nil {
		return err
	}
	if err := exec.Command("pkexec", "systemctl", "daemon-reload").Run(); err != nil {
		return err
	}
	return exec.Command("pkexec", "systemctl", "enable", "--now", systemdUnitName).Run()
}

func systemdQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

func Uninstall(coreDir string) error {
	if bin, err := locateMihomo(coreDir); err == nil {
		_ = exec.Command("pkexec", "setcap", "-r", bin).Run()
	}
	_ = exec.Command("pkexec", "systemctl", "disable", "--now", systemdUnitName).Run()
	_ = exec.Command("pkexec", "rm", "-f", filepath.Join("/etc/systemd/system", systemdUnitName), filepath.Join("/run", brand.Current().TunSocketName)).Run()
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
