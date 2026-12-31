//go:build gio && !webonly

package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/mihomo"
	"proxy-box/internal/nativeui"
	"proxy-box/internal/updater"
)

func testNativeMux(rt *appRuntime) *http.ServeMux {
	outer := http.NewServeMux()
	outer.HandleFunc("/api/gio/overview", rt.gioOverview)
	outer.Handle("/", newWebMux(rt.hub, rt, updater.New(Version("v3.0.5")), nil, nil))
	return outer
}

func TestGioBridge(t *testing.T) {
	useTempConfig(t)
	rt := &appRuntime{core: &fakeCore{}, hub: newSSEHub(), coreDir: t.TempDir()}
	call := nativeCall(testNativeMux(rt))
	for _, path := range []string{"/", "http://untrusted.invalid", "/api/events", "/api/update/apply", "/api/update/check"} {
		if _, err := call(t.Context(), "POST", path, nil); err == nil {
			t.Fatalf("accepted %v", path)
		}
	}
	data, err := call(t.Context(), "GET", "/api/version", nil)
	if err != nil || !strings.Contains(string(data), "v3.0.5-gio.1") {
		t.Fatal(err, string(data))
	}
	if _, err := call(t.Context(), "POST", "/api/save-config", []byte(`{"minimizeToTray":false}`)); err != nil || mustAppConfig(t).MinimizeToTray {
		t.Fatal(err)
	}
	if _, err := call(t.Context(), "POST", "/api/routes/preview", []byte(`{"channel":"daily","target":"http://user:secret@example.com"}`)); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatal(err)
	}
}

func TestGioOverviewUsesOnlySelectors(t *testing.T) {
	useTempConfig(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/proxies" || r.Method != "GET" {
			t.Errorf("unexpected call %s", r.URL)
		}
		w.Write([]byte(`{"proxies":{"PROXY":{"type":"Selector","now":"Europe"},"🤖 AI-IDE":{"type":"Selector","now":"Tokyo"}}}`))
	}))
	defer server.Close()
	if err := configstore.SaveSubscriptions([]configstore.Subscription{{ID: "test", Enabled: true, NodeCount: 5000, URL: "http://private.invalid"}, {ID: "off", NodeCount: 300}}); err != nil {
		t.Fatal(err)
	}
	rt := &appRuntime{core: &fakeCore{running: true, ports: core.Ports{Controller: mustPort(t, server.URL)}}, hub: newSSEHub()}
	data, err := nativeCall(testNativeMux(rt))(t.Context(), "GET", "/api/gio/overview", nil)
	var info nativeui.Overview
	if err != nil || json.Unmarshal(data, &info) != nil || info.Daily != "Europe" || info.AI != "Tokyo" || info.Feeds != 1 || info.Nodes != 5000 || strings.Contains(string(data), "private") {
		t.Fatal(err, string(data))
	}
}

func TestLiveGioBridge(t *testing.T) {
	rt, _, _ := chainFixture(t)
	call := nativeCall(testNativeMux(rt))
	mc, err := rt.controller()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mc.ProviderNodes(t.Context(), "demo"); err != nil {
		t.Fatal(err)
	}
	req := func(method, path, body string, out any) {
		t.Helper()
		data, err := call(t.Context(), method, path, []byte(body))
		if err != nil {
			t.Fatal(path, err)
		}
		if out != nil {
			if err := json.Unmarshal(data, out); err != nil {
				t.Fatal(err)
			}
		}
	}
	var status nativeui.CoreStatus
	req("GET", "/api/core/status", "", &status)
	if !status.Running || status.MixedPort == 0 {
		t.Fatal(status)
	}
	var nodes mihomo.NodeListResult
	req("POST", "/api/nodes/list", `{"group":"PROXY","client":"builtin"}`, &nodes)
	if len(nodes.Nodes) == 0 {
		t.Fatal("no nodes")
	}
	req("POST", "/api/nodes/select", `{"client":"builtin","group":"PROXY","nodeName":"东京 03"}`, nil)
	var ov nativeui.Overview
	req("GET", "/api/gio/overview", "", &ov)
	if ov.Daily != "东京 03" {
		t.Fatal(ov)
	}
	req("POST", "/api/routes/sites", `{"domain":"site.example","policy":"direct","enabled":true,"matchMode":"suffix"}`, nil)
	var preview core.RoutePreview
	req("POST", "/api/routes/preview", `{"channel":"daily","target":"sub.site.example"}`, &preview)
	if preview.Policy != "直连" {
		t.Fatal(preview)
	}
	req("GET", "/api/connections?summary=1", "", &mihomo.ConnectionSummary{})
	req("GET", "/api/diagnostics?local=1&channel=ai", "", &localDiagnostic{})
}

func TestGioWindowWake(t *testing.T) {
	s := gioSession{rt: &appRuntime{visibilityChanged: make(chan struct{}, 1)}, delay: time.Hour, reopen: make(chan struct{}, 1)}
	s.visibility(true)
	s.visibility(false)
	s.visibility(false)
	if s.rt.trayHidden.Load() || len(s.reopen) != 1 {
		t.Fatal("missed wake")
	}
	s.visibility(true)
	if !s.rt.trayHidden.Load() || len(s.reopen) != 0 {
		t.Fatal("old wake crossed hides")
	}
	s.visibility(false)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := nativeCall(testNativeMux(&appRuntime{core: &fakeCore{}, hub: newSSEHub()}))(ctx, "GET", "/api/nodes/history", nil); err == nil {
		t.Fatal("ignored cancellation")
	}
}
