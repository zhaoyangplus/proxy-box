package clashscript

import (
	"runtime"
	"testing"

	"proxy-box/internal/brand"
)

func TestAppRulesMatchTheV2Table(t *testing.T) {
	if got := join(AppIDs); got != "cursor,antigravity,claude_code,codex" {
		t.Fatalf("ids %s", got)
	}
	if InfoNodeExcludeFilter != `(?i)剩余|流量|到期|官网|套餐|重置|订阅|网址|失联|群|邀请|距离|下次|说明|过期|维护|故障|通知` {
		t.Fatalf("info filter %s", InfoNodeExcludeFilter)
	}
	p := brand.Current()
	if SpeedTestGroupName != p.SpeedTestGroupName || SpeedTestListenerName != p.SpeedTestListenerName || DedicatedListenerName != p.DedicatedListenerName {
		t.Fatalf("names %s %s %s", SpeedTestGroupName, SpeedTestListenerName, DedicatedListenerName)
	}
	cursor := AppRules["cursor"]
	if join(cursor.Processes) != join(ProcessNames(runtime.GOOS, runtime.GOARCH, "cursor")) || join(cursor.DomainSuffixes) != "cursor.sh,cursor.com,cursorapi.com,cursor-cdn.com" {
		t.Fatalf("cursor %+v", cursor)
	}
	anti := AppRules["antigravity"]
	if join(anti.Processes) != join(ProcessNames(runtime.GOOS, runtime.GOARCH, "antigravity")) {
		t.Fatalf("antigravity processes %v", anti.Processes)
	}
	if runtime.GOOS == "windows" && join(anti.Processes) != "Antigravity.exe,language_server_windows_x64.exe,language_server_windows_arm64.exe,agy.exe" {
		t.Fatalf("antigravity processes %v", anti.Processes)
	}
	n := 0
	for _, domain := range anti.DomainSuffixes {
		if domain == "googleapis.com" || domain == "generativelanguage.googleapis.com" {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("googleapis entries %d in %v", n, anti.DomainSuffixes)
	}
	if join(AppRules["claude_code"].Processes) != join(ProcessNames(runtime.GOOS, runtime.GOARCH, "claude_code")) || join(AppRules["codex"].Processes) != join(ProcessNames(runtime.GOOS, runtime.GOARCH, "codex")) {
		t.Fatal("claude or codex processes")
	}
	if runtime.GOOS == "windows" && (join(AppRules["claude_code"].Processes) != "claude.exe" || join(AppRules["codex"].Processes) != "codex.exe,Codex.exe,codex-plus-plus.exe" || join(cursor.Processes) != "Cursor.exe") {
		t.Fatal("windows process list")
	}
}

func TestProcessNames(t *testing.T) {
	checks := []struct {
		goos, goarch, id, want string
	}{
		{"windows", "amd64", "cursor", "Cursor.exe"},
		{"windows", "arm64", "antigravity", "Antigravity.exe,language_server_windows_x64.exe,language_server_windows_arm64.exe,agy.exe"},
		{"windows", "amd64", "claude_code", "claude.exe"},
		{"windows", "arm64", "codex", "codex.exe,Codex.exe,codex-plus-plus.exe"},
		{"darwin", "amd64", "cursor", "Cursor,Cursor Helper,Cursor Helper (Plugin)"},
		{"darwin", "arm64", "cursor", "Cursor,Cursor Helper,Cursor Helper (Plugin)"},
		{"darwin", "arm64", "antigravity", "Antigravity,Antigravity Helper,language_server_macos_arm,language_server_macos_x64,agy"},
		{"darwin", "amd64", "claude_code", "claude"},
		{"darwin", "arm64", "codex", "codex,Codex"},
		{"linux", "amd64", "cursor", "cursor"},
		{"linux", "arm64", "antigravity", "antigravity,language_server_linux_x64,language_server_linux_arm,agy"},
		{"linux", "amd64", "claude_code", "claude"},
		{"linux", "arm64", "codex", "codex"},
	}
	for _, tc := range checks {
		if got := join(ProcessNames(tc.goos, tc.goarch, tc.id)); got != tc.want {
			t.Fatalf("%s/%s %s: %s", tc.goos, tc.goarch, tc.id, got)
		}
	}
	if brand.Stealth() {
		if OwnProcess(runtime.GOOS, runtime.GOARCH) != brand.Current().HostBinaryName {
			t.Fatalf("stealth own process %q", OwnProcess(runtime.GOOS, runtime.GOARCH))
		}
	} else {
		if OwnProcess("windows", "amd64") != "ProxyBox.exe" || OwnProcess("windows", "arm64") != "ProxyBox.exe" {
			t.Fatal("windows own process")
		}
		if OwnProcess("darwin", "amd64") != "ProxyBox" || OwnProcess("darwin", "arm64") != "ProxyBox" {
			t.Fatal("darwin own process")
		}
		if OwnProcess("linux", "amd64") != "proxy-box" || OwnProcess("linux", "arm64") != "proxy-box" {
			t.Fatal("linux own process")
		}
	}
	if ProcessNames("windows", "386", "cursor") != nil || OwnProcess("freebsd", "amd64") != "" {
		t.Fatal("unknown target")
	}
}

func join(items []string) string {
	out := ""
	for i, item := range items {
		if i > 0 {
			out += ","
		}
		out += item
	}
	return out
}
