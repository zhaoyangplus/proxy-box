package app

import (
	"errors"
	"strings"
	"testing"

	"proxy-box/internal/core"
)

func TestPublicErrIsChinese(t *testing.T) {
	cases := []error{
		core.ErrNotRunning,
		core.ErrAlreadyRunning,
		core.ErrHashMismatch,
		core.ErrNoPE,
		errors.New(`subscription url "ftp://x"`),
		errors.New("subscription body is empty"),
		errors.New("subscription body is html"),
		errors.New("subscription has no nodes"),
		errors.New("subscription body exceeds 16MB"),
		errors.New("subscription status 500"),
		errors.New("providers dir is empty"),
		errors.New(`subscription id "../x"`),
		errors.New("mihomo not ready: timeout\nsecret=hidden"),
		errors.New("mixed, controller, and ai ports must differ"),
		errors.New("no free port from 27890"),
		errors.New("port 70000 out of range"),
		errors.New("mode is empty"),
		errors.New(`mode "tun"`),
		errors.New("import note.txt: want .exe or .zip"),
		errors.New("download failed"),
		errors.New("download stalled after 30s"),
		core.ErrGeoHTML,
		core.ErrGeoTooSmall,
		core.ErrGeoPreflight,
		errors.New("geo download: timeout"),
		errors.New("127.0.0.1:7897: unreachable"),
	}
	for _, err := range cases {
		got := publicErr(err)
		if !containsChinese(got) {
			t.Fatalf("%v -> %s", err, got)
		}
		if strings.Contains(got, "secret=") || strings.Contains(got, "hidden") {
			t.Fatalf("mapped error kept the log: %s", got)
		}
	}
	got := startFailure(errors.New("download failed"))
	if !strings.Contains(got, "请手动导入 mihomo.exe/.zip") {
		t.Fatalf("start failure = %s", got)
	}
}

func TestPublicErrModeMatchIgnoresUnrelatedText(t *testing.T) {
	const modeText = "模式只能是 rule、global 或 direct"
	unrelated := []error{
		errors.New("failed to switch mode for the user"),
		errors.New("the mode is not available right now"),
		errors.New("switch mode http 500: bad gateway"),
	}
	for _, err := range unrelated {
		got := publicErr(err)
		if got == modeText {
			t.Fatalf("%v mapped to %s", err, got)
		}
	}
	if got, want := publicErr(errors.New("subscription status 403")), "订阅下载失败（HTTP 403）"; got != want {
		t.Fatalf("status = %s", got)
	}
	if got, want := publicErr(errors.New("get subscription status 520: cloudflare")), "订阅下载失败（HTTP 520）"; got != want {
		t.Fatalf("wrapped status = %s", got)
	}
	if got := publicErr(errors.New("subscription status")); got != "订阅下载失败，服务器返回错误" {
		t.Fatalf("status without code = %s", got)
	}
	if publicErr(errors.New("mode is empty")) != modeText || publicErr(errors.New(`mode "tun"`)) != modeText {
		t.Fatal("exact mode errors were not translated")
	}
	if publicErr(&core.InvalidModeError{Mode: "tun"}) != modeText || publicErr(&core.InvalidModeError{}) != modeText {
		t.Fatal("typed invalid mode was not translated")
	}
}
