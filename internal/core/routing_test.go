package core

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	"proxy-box/internal/clashscript"

	"gopkg.in/yaml.v3"
)

func TestPinnedSitesAndProcesses(t *testing.T) {
	node := "US [01] + | Test, O'Brien"
	p := ConfigParams{Mode: ModeRule, AppRoutes: []AppRoute{{Enabled: true, MatchMode: "name", ExeName: "editor", Policy: "node", Node: node, Provider: "first"}},
		SiteRoutes: []clashscript.SiteRoute{
			{Enabled: true, Domain: "openai.com", MatchMode: "suffix", Policy: "direct"},
			{Enabled: true, Domain: "api.openai.com", MatchMode: "suffix", Policy: "proxy"},
			{Enabled: true, Domain: "api.openai.com", MatchMode: "exact", Policy: "node", Node: node, Provider: "first"},
			{Enabled: false, Domain: "ignored.example", MatchMode: "exact", Policy: "direct"},
		}}
	providers := []ProviderSpec{{ID: "first", Name: "Office", Enabled: true}, {ID: "second", Enabled: true}}
	group := (nodePin{node, "first"}).group()
	raw, err := Render(p, providers)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Groups []struct {
			Name, Filter string
			Use          []string
			Empty        string `yaml:"empty-fallback"`
		} `yaml:"proxy-groups"`
		Rules []string
		Sub   map[string][]string `yaml:"sub-rules"`
	}
	if err := yaml.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Groups) != 6 {
		t.Fatalf("dedup failed: %d", len(out.Groups))
	}
	pin := out.Groups[5]
	if pin.Name != group || pin.Empty != "REJECT" || len(pin.Use) != 1 || pin.Use[0] != "first" {
		t.Fatalf("pin %+v", pin)
	}
	pattern := regexp.MustCompile(pin.Filter)
	if !pattern.MatchString("[Office] "+node) || pattern.MatchString("[Office] "+node+"1") {
		t.Fatal(pin.Filter)
	}
	expected := []string{"PROCESS-NAME,editor," + group, "DOMAIN,api.openai.com," + group, "DOMAIN-SUFFIX,api.openai.com,PROXY", "DOMAIN-SUFFIX,openai.com,DIRECT"}
	for i, s := range expected {
		if out.Rules[i+6] != s || out.Sub["pb-dedicated"][i] != s {
			t.Fatal(out.Rules, out.Sub)
		}
	}
	if strings.Contains(raw, "ignored.example") || parseDoc(t, raw).Listeners[0].Rule != "pb-dedicated" || out.Sub["pb-dedicated"][4] != "MATCH,"+clashscript.AIGroupName {
		t.Fatal(out.Sub)
	}
	raw, err = Render(p, providers[1:])
	if err != nil || !strings.Contains(raw, "name: '"+group+"'\n    type: select\n    proxies:\n      - 'REJECT'") {
		t.Fatal(err, raw)
	}
	p.Mode = ModeGlobal
	raw, err = Render(p, providers[:1])
	if err != nil || strings.Contains(raw, "sub-rules:") || strings.Contains(raw, "Office") {
		t.Fatal(err, raw)
	}
}

func TestProxyOnlyRulesPrecedeOtherRoutesOnAllListeners(t *testing.T) {
	params := ConfigParams{
		Mode:            ModeRule,
		BypassCN:        true,
		GeoReady:        true,
		EnabledAIApps:   []string{"cursor"},
		HostProcessName: "Editor.exe",
		AppRoutes: []AppRoute{
			{Enabled: true, Policy: "direct", MatchMode: "name", ExeName: "Editor.exe"},
			{Enabled: true, Policy: clashscript.PolicyProxyOnly, MatchMode: "name", ExeName: "Editor.exe"},
			{Enabled: true, Policy: clashscript.PolicyProxyOnly, MatchMode: "dir", AppRoot: `C:\Apps\Extra`},
			{Enabled: false, Policy: clashscript.PolicyProxyOnly, MatchMode: "name", ExeName: "Inactive.exe"},
		},
		SiteRoutes: []clashscript.SiteRoute{
			{Enabled: true, Policy: "direct", MatchMode: "exact", Domain: "www.local.example"},
			{Enabled: true, Policy: clashscript.PolicyProxyOnly, MatchMode: "suffix", Domain: "LOCAL.EXAMPLE."},
			{Enabled: false, Policy: clashscript.PolicyProxyOnly, MatchMode: "exact", Domain: "inactive.example"},
		},
	}
	for _, providers := range [][]ProviderSpec{nil, {{ID: "enabled", Enabled: true}, {ID: "disabled"}}} {
		raw, err := Render(params, providers)
		if err != nil {
			t.Fatal(err)
		}
		doc := parseDoc(t, raw)
		var protected []string
		for _, match := range []string{"PROCESS-NAME,Editor.exe", `PROCESS-PATH-REGEX,(?i)^C:\\Apps\\Extra[\\/].*`, "DOMAIN-SUFFIX,local.example"} {
			protected = append(protected, match+","+proxyOnlyGroupName, match+",REJECT")
		}
		for _, rules := range [][]string{doc.Rules, doc.SubRules["pb-dedicated"], doc.SubRules["pb-speedtest"]} {
			if len(rules) < len(protected) || !slices.Equal(rules[:len(protected)], protected) {
				t.Fatalf("missing leading protected match/reject pairs: %v", rules)
			}
		}
		if doc.Listeners[0].Rule != "pb-dedicated" || doc.Listeners[0].Proxy != "" ||
			doc.Listeners[1].Rule != "pb-speedtest" || doc.Listeners[1].Proxy != "" || doc.Listeners[1].UDP {
			t.Fatalf("listener bypass: %+v", doc.Listeners)
		}
		if doc.Rules[len(protected)] != "IP-CIDR,127.0.0.0/8,DIRECT,no-resolve" ||
			!slices.Equal(doc.SubRules["pb-dedicated"][len(protected):], []string{
				"PROCESS-NAME,Editor.exe,DIRECT", "DOMAIN,www.local.example,DIRECT", "MATCH," + clashscript.AIGroupName,
			}) || !slices.Equal(doc.SubRules["pb-speedtest"][len(protected):], []string{"MATCH," + clashscript.SpeedTestGroupName}) ||
			strings.Contains(raw, "Inactive.exe") || strings.Contains(raw, "inactive.example") {
			t.Fatalf("protected/unprotected route order: %v / %v", doc.Rules, doc.SubRules)
		}
		groupIndex := -1
		for i, group := range doc.ProxyGroups {
			if group.Name == proxyOnlyGroupName {
				groupIndex = i
				break
			}
		}
		if groupIndex == -1 {
			t.Fatal("missing dedicated proxy-only group")
		}
		group := doc.ProxyGroups[groupIndex]
		if group.Type != "select" || group.EmptyFallback != "REJECT" || group.URL != "" || !group.Hidden ||
			group.ExcludeType != "direct|dns|reject|rejectdrop|pass|passrule|compatible|rematch" {
			t.Fatalf("unsafe group: %+v", group)
		}
		if providers == nil {
			if !slices.Equal(group.Proxies, []string{"REJECT"}) || len(group.Use) != 0 {
				t.Fatalf("no-provider group: %+v", group)
			}
		} else if len(group.Proxies) != 0 || !slices.Equal(group.Use, []string{"enabled"}) {
			t.Fatalf("provider group: %+v", group)
		}
	}
}

func TestRenderGuardsProxyOnlyInNonRuleModes(t *testing.T) {
	app := AppRoute{Enabled: true, MatchMode: "name", ExeName: "Editor.exe", Policy: clashscript.PolicyProxyOnly}
	site := clashscript.SiteRoute{Enabled: true, MatchMode: "exact", Domain: "example.test", Policy: clashscript.PolicyProxyOnly}
	for _, mode := range []string{ModeGlobal, ModeDirect} {
		for _, p := range []ConfigParams{{Mode: mode, AppRoutes: []AppRoute{app}}, {Mode: mode, SiteRoutes: []clashscript.SiteRoute{site}}} {
			if _, err := Render(p, nil); !errors.Is(err, ErrProxyOnlyRequiresRule) {
				t.Fatalf("%s: got %v", mode, err)
			}
		}
	}
	app.Enabled, site.Enabled = false, false
	raw, err := Render(ConfigParams{Mode: ModeDirect, AppRoutes: []AppRoute{app}, SiteRoutes: []clashscript.SiteRoute{site}}, nil)
	if err != nil || strings.Contains(raw, proxyOnlyGroupName) || strings.Contains(raw, "sub-rules:") {
		t.Fatalf("disabled rules changed config: %v\n%s", err, raw)
	}
	app.Enabled, app.ExeName = true, ""
	if _, err := Render(ConfigParams{AppRoutes: []AppRoute{app}}, nil); err == nil {
		t.Fatal("invalid protected match was silently dropped")
	}
}
