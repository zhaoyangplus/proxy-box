//go:build darwin

package tunservice

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"proxy-box/internal/brand"
)

var launchdPlist = filepath.Join("/Library/LaunchDaemons", brand.Current().TunLaunchdLabel+".plist")

func InstallPlan(string) (string, error) { return "launchd", nil }

func serviceStatus(ctx context.Context) Status {
	_, err := os.Stat(launchdPlist)
	st := Status{Mode: "launchd", Known: os.IsNotExist(err), Installed: err == nil}
	if st.Installed {
		out, err := exec.CommandContext(ctx, "launchctl", "print", "system/"+brand.Current().TunLaunchdLabel).Output()
		st.Known = err == nil
		st.Running = strings.Contains(string(out), "state = running")
	}
	return st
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
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	script := launchdInstallScript(launchdPlist, xmlEscape(exe), xmlEscape(coreDir))
	return exec.Command("osascript", "-e", "do shell script \""+escapeApple(script)+"\" with administrator privileges").Run()
}

func xmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}

func Uninstall(string) error {
	script := "launchctl bootout system " + launchdPlist + "; rm -f " + launchdPlist + " " + filepath.Join("/var/run", brand.Current().TunSocketName)
	return exec.Command("osascript", "-e", "do shell script \""+escapeApple(script)+"\" with administrator privileges").Run()
}

func escapeApple(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' || s[i] == '"' {
			out = append(out, '\\')
		}
		out = append(out, s[i])
	}
	return string(out)
}

func CapsReady(string) bool { return false }
