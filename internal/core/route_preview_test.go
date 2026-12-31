package core

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"proxy-box/internal/clashscript"
	"proxy-box/internal/mihomo"
)

func TestPreviewRuleOrderMatchesConfig(t *testing.T) {
	p := ConfigParams{Mode: ModeRule, AppRoutes: []AppRoute{
		{Enabled: false, ExeName: "editor", Policy: "proxy"},
		{Enabled: true, ExeName: "editor", Policy: "dedicated"},
	}, SiteRoutes: []clashscript.SiteRoute{
		{Enabled: true, Domain: "openai.com", MatchMode: "suffix", Policy: "dedicated"},
		{Enabled: true, Domain: "api.openai.com", MatchMode: "suffix", Policy: "proxy"},
		{Enabled: true, Domain: "API.OPENAI.COM.", MatchMode: "exact", Policy: "direct"},
	}}
	raw, err := Render(p, nil)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Rules []string
		Sub   map[string][]string `yaml:"sub-rules"`
	}
	if err := yaml.Unmarshal([]byte(raw), &config); err != nil {
		t.Fatal(err)
	}
	for _, ch := range []string{"daily", "ai"} {
		got, err := PreviewRoute(p, ch, "https://API.OpenAI.com.:443/a?secret=hidden", "Editor")
		if err != nil {
			t.Fatal(err)
		}
		rules := config.Rules
		if ch == "ai" {
			rules = config.Sub["pb-dedicated"]
		}
		if got.Host != "api.openai.com" || got.Target != mihomo.AIGroupName || got.Uncertain || len(got.Matches) < 4 {
			t.Fatal(got)
		}
		for _, m := range got.Matches {
			if !strings.HasPrefix(rules[m.Order-1], strings.Replace(m.Rule, " · ", ",", 1)+",") {
				t.Fatalf("out of sync: %+v / %v", m, rules)
			}
		}
		if got.Matches[0].State != "hit" || got.Matches[1].State != "shadowed" || !got.Matches[1].Conflict || !strings.Contains(got.Matches[1].Reason, "应用规则优先") || got.Matches[3].Conflict {
			t.Fatal(got.Matches)
		}
		if data, _ := json.Marshal(got); strings.Contains(string(data), "hidden") {
			t.Fatal(string(data))
		}
	}
	got, err := PreviewRoute(p, "daily", "api.openai.com:443", "browser")
	if err != nil || got.Target != "DIRECT" || len(got.Matches) != 4 || !strings.Contains(got.Matches[1].Reason, "精确") || !strings.Contains(got.Matches[2].Reason, "子域名") || !strings.Contains(got.Matches[3].Reason, "自定义") {
		t.Fatal(got, err)
	}
}

func TestPreviewEntryAndMode(t *testing.T) {
	self := clashscript.OwnProcess(runtime.GOOS, runtime.GOARCH)
	for _, tc := range []struct{ mode, channel, host, process, want string }{
		{ModeRule, "daily", "example.org", "", "PROXY"},
		{ModeRule, "daily", "badopenai.com", "", "PROXY"},
		{ModeRule, "daily", "deep.openai.com", "", mihomo.AIGroupName},
		{ModeRule, "daily", "example.org", self, mihomo.AIGroupName},
		{ModeRule, "daily", "[::1]:443", self, "DIRECT"},
		{ModeRule, "daily", "::ffff:127.0.0.1", "browser", "DIRECT"},
		{ModeRule, "daily", "192.168.0.5", "editor", "DIRECT"},
		{ModeRule, "ai", "192.168.0.5", "editor", "PROXY"},
		{ModeRule, "ai", "example.org", "", mihomo.AIGroupName},
		{ModeGlobal, "daily", "api.openai.com", "editor", "GLOBAL"},
		{ModeDirect, "daily", "example.org", "editor", "DIRECT"},
		{ModeGlobal, "ai", "example.org", "editor", mihomo.AIGroupName},
		{ModeDirect, "ai", "example.org", "editor", mihomo.AIGroupName},
	} {
		p := ConfigParams{Mode: tc.mode, AppRoutes: []AppRoute{{Enabled: true, ExeName: "editor", Policy: "proxy"}}}
		got, err := PreviewRoute(p, tc.channel, tc.host, tc.process)
		if err != nil || got.Target != tc.want || got.Uncertain || len(got.Matches) == 0 || got.Matches[0].State != "hit" {
			t.Fatalf("%+v got %+v %v", tc, got, err)
		}
		if tc.mode != ModeRule && (len(got.Matches) != 2 || got.Matches[1].State != "shadowed") {
			t.Errorf("inactive %v", got)
		}
	}
}

func TestPreviewDirectoryAndUncertainty(t *testing.T) {
	p := ConfigParams{AppRoutes: []AppRoute{{Enabled: true, AppRoot: `C:\private\tools (1)`, MatchMode: "dir", Policy: "direct"}}}
	got, err := PreviewRoute(p, "daily", "api.openai.com", `C:\private\Tools (1)\bin\editor.exe`)
	b, _ := json.Marshal(got)
	if err != nil || got.Target != "DIRECT" || got.Process != "editor.exe" || strings.Contains(string(b), "private") {
		t.Fatal(string(b), err)
	}
	got, err = PreviewRoute(p, "daily", "api.openai.com", `C:\private\tools (1)more\editor.exe`)
	if err != nil || got.Target != mihomo.AIGroupName {
		t.Fatal(got, err)
	}
	got, err = PreviewRoute(p, "daily", "api.openai.com", "editor.exe")
	if err != nil || !got.Uncertain || got.Target != "" || got.Matches[0].State != "possible" || !strings.Contains(strings.Join(got.Notes, ""), "完整进程路径") {
		t.Fatal(got, err)
	}
	p = ConfigParams{BypassCN: true, GeoReady: true}
	for _, host := range []string{"example.org", "203.0.113.1"} {
		got, err = PreviewRoute(p, "daily", host, "")
		if err != nil || !got.Uncertain || got.Target != "" || len(got.Matches) < 2 {
			t.Fatal(got, err)
		}
		for _, m := range got.Matches {
			if m.State != "possible" {
				t.Fatal(m)
			}
		}
	}
	got, err = PreviewRoute(p, "daily", "api.openai.com", "browser")
	if err != nil || got.Uncertain || got.Target != mihomo.AIGroupName {
		t.Fatal(got, err)
	}
}

func TestPreviewProcessPathsAcrossPlatforms(t *testing.T) {
	for _, tc := range []struct {
		root, process, want string
	}{
		{`C:\Apps\Acme`, "c:/apps/acme/bin/editor.exe", DirectName},
		{`C:\Apps\Acme`, `C:\Apps\Acme\..\Other\editor.exe`, ProxyGroupName},
		{`C:\Apps\Acme`, `C:/Apps/Other/../Acme/./editor.exe`, DirectName},
		{`\\server\share\Acme`, `//server/share/Acme/bin/editor.exe`, DirectName},
		{"/opt/Acme", "/opt/Acme/../Other/editor.exe", ProxyGroupName},
		{"/opt/Acme", "/opt/./Acme/bin/editor.exe", DirectName},
		{"/opt/Acme", "Acme/bin/editor.exe", ""},
		{"/opt/Acme", "../Acme/editor.exe", ""},
		{`C:\Apps\Acme`, `C:Apps\Acme\editor.exe`, ""},
		{`C:\Apps\Acme`, `\Apps\Acme\editor.exe`, ""},
	} {
		p := ConfigParams{AppRoutes: []AppRoute{{Enabled: true, AppRoot: tc.root, MatchMode: "dir", Policy: "direct"}}}
		got, err := PreviewRoute(p, "daily", "example.org", tc.process)
		if err != nil || got.Process != "editor.exe" || got.Target != tc.want || got.Uncertain != (tc.want == "") {
			t.Errorf("process=%q route=%+v err=%v", tc.process, got, err)
		}
	}
}

func TestPreviewHidesPrivateSelectedAndShadowedLabels(t *testing.T) {
	p := ConfigParams{
		Secret:    "private-secret",
		Chains:    []clashscript.Chain{{ID: "example", Name: "private-secret"}},
		AppRoutes: []AppRoute{{Enabled: true, ExeName: "editor", Policy: "node", Node: `C:\private\node`, Provider: "demo"}},
		SiteRoutes: []clashscript.SiteRoute{
			{Enabled: true, MatchMode: "exact", Domain: "api.example.org", Policy: "chain", ChainID: "example"},
			{Enabled: true, MatchMode: "suffix", Domain: "example.org", Policy: "node", Node: "user@private", Provider: "demo"},
		},
	}
	for _, process := range []string{"editor", "browser"} {
		got, err := PreviewRoute(p, "daily", "api.example.org", process)
		if err != nil || !strings.Contains(got.Policy, "名称已隐藏") || len(got.Matches) < 2 {
			t.Fatal(got, err)
		}
		if data, _ := json.Marshal(got); strings.Contains(string(data), "private") {
			t.Fatal("a policy disclosed a private label")
		}
	}
}

func TestPreviewRejectsInvalidInputs(t *testing.T) {
	for _, raw := range []string{"", "*", "*.example.org", "https://user:pw@example.org", "ftp://example.com", "bad..org", "a.b..", "127.0.0.999", "http://foo.com:65536", "localhost:0", "example.org\n", "[::1", "[fe80::1%25en0]", strings.Repeat("t", 2049)} {
		if h, err := previewHost(raw); err == nil {
			t.Errorf("accepted %q as %q", raw, h)
		}
	}
	for _, raw := range []string{"localhost", "example.org", "https://example.org:80/x", "2001:db8::1", "[2001:db8::1]:443"} {
		if _, err := previewHost(raw); err != nil {
			t.Errorf("%q: %v", raw, err)
		}
	}
	if _, err := PreviewRoute(ConfigParams{}, "wrong", "localhost", ""); err == nil {
		t.Fatal("invalid channel")
	}
	if _, err := PreviewRoute(ConfigParams{}, "daily", "localhost", "x\n"); err == nil {
		t.Fatal("invalid process")
	}
}
