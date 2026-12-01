//go:build darwin

package tunservice

import (
	"fmt"
	"os"
	"os/exec"
)

func InstallPlan(string) (string, error) { return "launchd", nil }

func Install(coreDir string) error {
	_ = coreDir
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	plist := "/Library/LaunchDaemons/app.proxybox.tun.plist"
	script := fmt.Sprintf("cat > %s <<'EOF'\n<?xml version=\"1.0\"?>\n<plist version=\"1.0\"><dict><key>Label</key><string>app.proxybox.tun</string><key>ProgramArguments</key><array><string>%s</string><string>--tun-service</string></array><key>RunAtLoad</key><true/></dict></plist>\nEOF\nlaunchctl bootstrap system %s\nchmod 0660 /var/run/proxybox-tun.sock || true\n", plist, exe, plist)
	return exec.Command("osascript", "-e", "do shell script \""+escapeApple(script)+"\" with administrator privileges").Run()
}

func Uninstall() error {
	script := "launchctl bootout system /Library/LaunchDaemons/app.proxybox.tun.plist; rm -f /Library/LaunchDaemons/app.proxybox.tun.plist /var/run/proxybox-tun.sock"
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
