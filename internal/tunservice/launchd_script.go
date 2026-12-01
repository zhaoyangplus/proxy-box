package tunservice

import "fmt"

func launchdInstallScript(plist, exe, coreDir string) string {
	return fmt.Sprintf("cat > %s <<'EOF'\n<?xml version=\"1.0\"?>\n<plist version=\"1.0\"><dict><key>Label</key><string>app.proxybox.tun</string><key>ProgramArguments</key><array><string>%s</string><string>--tun-service</string><string>--service-core</string><string>%s</string></array><key>RunAtLoad</key><true/></dict></plist>\nEOF\nlaunchctl bootout system %s >/dev/null 2>&1 || true\nlaunchctl bootstrap system %s\n", plist, exe, coreDir, plist, plist)
}
