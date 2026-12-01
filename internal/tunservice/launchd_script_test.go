package tunservice

import (
	"strings"
	"testing"
)

func TestLaunchdScriptBootsOutBeforeBootstrap(t *testing.T) {
	plist := "/Library/LaunchDaemons/app.proxybox.tun.plist"
	script := launchdInstallScript(plist, "/Applications/ProxyBox.app/Contents/MacOS/ProxyBox", "/Users/me/.proxy-box/core")
	if strings.Count(script, "launchctl bootstrap") != 1 {
		t.Fatalf("bootstrap count\n%s", script)
	}
	bootout := "launchctl bootout system " + plist + " >/dev/null 2>&1 || true"
	if !strings.Contains(script, bootout) {
		t.Fatalf("bootout missing\n%s", script)
	}
	if strings.Index(script, "launchctl bootout") > strings.Index(script, "launchctl bootstrap") {
		t.Fatal("bootout follows bootstrap")
	}
	if !strings.Contains(script, "<string>--service-core</string><string>/Users/me/.proxy-box/core</string>") {
		t.Fatalf("core arg missing\n%s", script)
	}
}
