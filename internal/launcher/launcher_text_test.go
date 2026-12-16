package launcher

import (
	"strings"
	"testing"

	"proxy-box/internal/brand"
)

func TestValidateHTTPURL(t *testing.T) {
	for _, raw := range []string{"", "   ", "ftp://example.com", "file:///C:/Windows", "HTTPS://example.com", "javascript:alert(1)"} {
		got, err := validateHTTPURL(raw)
		if err == nil || got != "" || !strings.Contains(err.Error(), "仅支持打开 http/https 链接") {
			t.Fatalf("%q: %q %v", raw, got, err)
		}
	}
	got, err := validateHTTPURL("  http://example.com/a  ")
	if err != nil || got != "http://example.com/a" {
		t.Fatalf("%q %v", got, err)
	}
	got, err = validateHTTPURL("https://example.com/a/b")
	if err != nil || got != "https://example.com/a/b" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestDesktopEntryText(t *testing.T) {
	got := DesktopEntryText("Cursor (免TUN代理)", `/opt/Proxy Box/ProxyBox`, "cursor", `/opt/Proxy Box`, "/opt/cursor.png")
	want := "" +
		"[Desktop Entry]\n" +
		"Type=Application\n" +
		"Version=1.0\n" +
		"Name=Cursor (免TUN代理)\n" +
		"Comment=通过 " + brand.Current().AppName + " 自动读取本地代理端口免 TUN 启动\n" +
		"Exec=\"/opt/Proxy Box/ProxyBox\" \"--launch\" \"cursor\"\n" +
		"Path=/opt/Proxy Box\n" +
		"Icon=/opt/cursor.png\n" +
		"Terminal=false\n" +
		"Categories=Development;\n"
	if got != want {
		t.Fatalf("desktop entry:\n%s", got)
	}

	escaped := DesktopEntryText("N", `/opt/a$b\c"d`, "id", "", "")
	wantExec := "Exec=\"/opt/a\\$b\\\\c\\\"d\" \"--launch\" \"id\"\n"
	if !strings.Contains(escaped, wantExec) {
		t.Fatalf("exec line missing from:\n%s", escaped)
	}
	if strings.Contains(escaped, "Path=") || strings.Contains(escaped, "Icon=") {
		t.Fatalf("empty path or icon was written:\n%s", escaped)
	}
}

func TestCommandLauncherText(t *testing.T) {
	got := CommandLauncherText(`/Users/a/My Apps/ProxyBox`, "cursor")
	want := "#!/bin/bash\nexec '/Users/a/My Apps/ProxyBox' --launch 'cursor'\n"
	if got != want {
		t.Fatalf("%q", got)
	}
	quoted := CommandLauncherText(`/tmp/it's`, "cursor")
	wantQuoted := "#!/bin/bash\nexec '/tmp/it'\\''s' --launch 'cursor'\n"
	if quoted != wantQuoted {
		t.Fatalf("%q", quoted)
	}
}
