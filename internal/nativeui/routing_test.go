//go:build gio && !webonly

package nativeui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"proxy-box/internal/clashscript"
	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
)

func TestNativeRoutingPayload(t *testing.T) {
	draft := routeDraft{site: true, enabled: true, match: "suffix", policy: "node", provider: "sub", node: "same"}
	data, err := draft.payload("Example.org.")
	if err != nil {
		t.Fatal(err)
	}
	s := data.(clashscript.SiteRoute)
	if s.Domain != "example.org" || s.Provider != "sub" || s.Node != "same" || s.MatchMode != "suffix" || !s.Enabled {
		t.Fatal(s)
	}
	if _, err = draft.payload("https://example.org"); err == nil {
		t.Fatal("URL passed as site")
	}
	draft.policy = "chain"
	if _, err = draft.payload("example.org"); err == nil {
		t.Fatal("no chain chosen")
	}
	draft.chainID = "demo"
	data, err = draft.payload("example.org")
	if err != nil {
		t.Fatal(err)
	}
	s = data.(clashscript.SiteRoute)
	if s.ChainID != "demo" || s.Node != "" || s.Provider != "" {
		t.Fatal("stale pin", s)
	}
	draft = routeDraft{policy: "direct", enabled: true, match: "name"}
	data, err = draft.payload("test-editor.exe")
	if err != nil {
		t.Fatal(err)
	}
	a := data.(configstore.AppRouteRule)
	if a.ID == "" || a.ExeName != "test-editor.exe" || a.Policy != "direct" || len(configstore.NormalizeAppRoutes([]configstore.AppRouteRule{a})) != 1 {
		t.Fatal(a)
	}
	draft.match = "dir"
	for _, input := range []string{"editor.exe", "../editor.exe", "bad,name.exe", ""} {
		if _, err = draft.payload(input); err == nil {
			t.Fatalf("accepted unsafe directory %q", input)
		}
	}
}

func TestNativeRoutingActionsAndLocalPreview(t *testing.T) {
	var requests []string
	var body map[string]any
	u := New(Host{Call: func(ctx context.Context, method, path string, b []byte) ([]byte, error) {
		switch method + " " + path {
		case "GET /api/apps/discover":
			return []byte(`{"apps":[{"id":"code","name":"Code","exeName":"code.exe","matchMode":"name","running":true,"processCount":3,"policy":"proxy","enabled":true}]}`), nil
		case "GET /api/routes/sites":
			return []byte(`{"sites":[{"domain":"example.org","matchMode":"suffix","policy":"direct","enabled":true}]}`), nil
		case "GET /api/tun/status":
			return []byte(`{"ok":true,"ready":true,"stack":"mixed","message":"TUN 已关闭","serviceKnown":true}`), nil
		case "GET /api/chains":
			return []byte(`{"chains":[{"id":"demo","name":"中转"}]}`), nil
		case "GET /api/routes/targets":
			return []byte(`{"targets":[{"node":"JP","subscription":"one","provider":"alpha","delayMs":60}]}`), nil
		case "GET /api/core/status":
			return []byte(`{"running":true,"mode":"rule"}`), nil
		case "POST /api/routes/preview":
			var req previewInput
			if json.Unmarshal(b, &req) != nil || req.Channel != "ai" || req.Process != "code.exe" || req.Target != "api.example.org" {
				return nil, errors.New("wrong preview")
			}
			out, err := core.PreviewRoute(core.ConfigParams{Mode: "rule", AppRoutes: []core.AppRoute{{Enabled: true, Policy: "dedicated", ExeName: "code.exe"}}, SiteRoutes: []clashscript.SiteRoute{{Domain: "example.org", Policy: "direct", Enabled: true, MatchMode: "suffix"}}}, req.Channel, req.Target, req.Process)
			if err != nil {
				return nil, err
			}
			return json.Marshal(previewReply{RoutePreview: out, Running: true})
		case "POST /api/routes/sites", "POST /api/apps/routes", "POST /api/tun/set", "DELETE /api/apps/routes", "DELETE /api/routes/sites":
			requests = append(requests, method+" "+path)
			body = nil
			return []byte(`{"ok":true}`), json.Unmarshal(b, &body)
		default:
			return nil, errors.New("unexpected endpoint " + path)
		}
	}})
	t.Cleanup(u.cancel)
	u.Core.Running = true
	u.Go("tools")
	p := &u.routing
	finishRoutingJobs(t, u)
	if len(p.apps) != 1 || len(p.sites) != 1 || len(p.chains) != 1 || !p.tun.Ready || p.apps[0].ExeName != "code.exe" {
		t.Fatal("missing route data")
	}
	drawRoutingTest(t, u, p)
	p.editApp(p.apps[0])
	p.draft.policy = "node"
	p.openChoices(u)
	finishRoutingJobs(t, u)
	if len(p.targets) != 1 || p.targets[0].Provider != "alpha" {
		t.Fatal(p.targets)
	}
	drawRoutingTest(t, u, p)
	p.screen = "edit"
	p.draft.node, p.draft.provider = "JP", "alpha"
	drawRoutingTest(t, u, p)
	p.submitRule(u)
	finishRoutingJobs(t, u)
	if body["id"] != "code" || body["node"] != "JP" || body["provider"] != "alpha" || body["enabled"] != true {
		t.Fatal(body)
	}
	p.editApp(p.apps[0])
	p.removeRule(u)
	if u.confirm == nil || len(requests) != 1 {
		t.Fatal("delete needs confirmation")
	}
	u.confirm.fn()
	u.confirm = nil
	finishRoutingJobs(t, u)
	if requests[1] != "DELETE /api/apps/routes" || body["id"] != "code" {
		t.Fatal(requests, body)
	}
	p.editSite("news.example.org")
	p.submitRule(u)
	finishRoutingJobs(t, u)
	if requests[2] != "POST /api/routes/sites" || body["domain"] != "news.example.org" || body["matchMode"] != "exact" {
		t.Fatal(requests, body)
	}
	p.beginSite(p.sites[0], true)
	p.removeRule(u)
	u.confirm.fn()
	u.confirm = nil
	finishRoutingJobs(t, u)
	if requests[3] != "DELETE /api/routes/sites" || body["matchMode"] != "suffix" || body["domain"] != "example.org" {
		t.Fatal(requests, body)
	}
	p.screen = "tun"
	drawRoutingTest(t, u, p)
	p.changeTun(u, "enable", "mixed", true)
	if len(requests) != 4 || u.confirm == nil || !strings.Contains(u.confirm.body, "重启") {
		t.Fatal("TUN needs restart confirmation")
	}
	u.confirm.fn()
	u.confirm = nil
	finishRoutingJobs(t, u)
	if requests[4] != "POST /api/tun/set" || body["enabled"] != true || body["stack"] != "mixed" {
		t.Fatal(requests, body)
	}
	u.Preview("api.example.org", "code.exe", "ai")
	finishRoutingJobs(t, u)
	reply := p.preview.result
	if reply == nil || len(reply.Matches) < 2 || !reply.Matches[1].Conflict || reply.Port != core.DefaultAIDedicatedPort {
		t.Fatal(reply, p.preview.issue)
	}
	drawRoutingTest(t, u, p)
}

func TestNativeRoutingLargeApplicationList(t *testing.T) {
	u := New(Host{})
	t.Cleanup(u.cancel)
	p := &u.routing
	for i := range 2000 {
		a := routingApp{Running: true}
		a.ID = fmt.Sprintf("app-%04d", i)
		a.Name = a.ID
		a.Policy = "default"
		p.apps = append(p.apps, a)
	}
	p.apps[0].Policy = "dedicated"
	drawRoutingTest(t, u, p)
	if len(u.buttons) > 100 || len(p.filtered) != 2000 {
		t.Fatal(len(u.buttons), len(p.filtered))
	}
	p.query.SetText("APP-1900")
	p.filterRows()
	if len(p.filtered) != 1 || p.filtered[0] != 1900 {
		t.Fatal(p.filtered)
	}
	p.query.SetText("")
	p.configured = true
	p.filterRows()
	if len(p.filtered) != 1 || p.filtered[0] != 0 {
		t.Fatal(p.filtered)
	}
}
