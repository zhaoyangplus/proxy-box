package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"proxy-box/internal/clashscript"
	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/detector"
	"proxy-box/internal/mihomo"
	"proxy-box/internal/updater"
)

func TestAutoUDPTracksCurrentProviderInBothDirections(t *testing.T) {
	useTempConfig(t)
	var supported atomic.Bool
	supported.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"providers":{"a":{"proxies":[{"name":"entry","type":"Vless","udp":%t},{"name":"exit","type":"Vless","udp":true}]}}}`, supported.Load())
	}))
	defer srv.Close()
	if err := configstore.SaveSubscriptions([]configstore.Subscription{{ID: "a", Enabled: true, NodeCount: 2}}); err != nil {
		t.Fatal(err)
	}
	c := clashscript.Chain{ID: "route", Name: "链路", UDPMode: "auto", AutoTCPOnly: true, Hops: []clashscript.Hop{{Provider: "a", Node: "entry"}, {Provider: "a", Node: "exit"}}}
	if err := configstore.UpdateConfig(func(cfg *configstore.AppConfig) error { cfg.ProxyChains = []clashscript.Chain{c}; return nil }); err != nil {
		t.Fatal(err)
	}
	fc := &fakeCore{mode: "rule", ports: core.Ports{Controller: mustPort(t, srv.URL)}}
	rt := &appRuntime{core: fc, serverMode: true, proxyURLs: func() []string { return nil }, ensureBinary: func(context.Context, string, []string, core.ProgressFunc) (string, error) { return "mihomo", nil }}
	if err := configstore.UpdateCoreSettings(func(s *configstore.CoreSettings) error { s.BypassCN = false; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, _, err := rt.startConfigured(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	if fc.reloads != 1 || fc.last.Chains[0].AutoTCPOnly || mustAppConfig(t).ProxyChains[0].AutoTCPOnly {
		t.Fatal("stale TCP restriction after restart")
	}
	for _, udp := range []bool{false, true, true} {
		supported.Store(udp)
		previous := fc.reloads
		if err := rt.reloadLive(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
		views, err := rt.listChains(t.Context())
		if err != nil || len(views) != 1 || views[0].TCPOnly == udp || fc.last.Chains[0].AutoTCPOnly == udp || mustAppConfig(t).ProxyChains[0].AutoTCPOnly == udp || fc.reloads-previous > 2 {
			t.Fatalf("udp=%v views=%+v reloads=%d err=%v", udp, views, fc.reloads-previous, err)
		}
	}
	if fc.reloads != 6 {
		t.Fatalf("unnecessary reloads: %d", fc.reloads)
	}
	targets, err := rt.routeTargets(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"off", "on", "auto"} {
		c.UDPMode = mode
		if v := inspectChain(c, targets); v.TCPOnly != (mode == "off") {
			t.Fatalf("mode=%s view=%+v", mode, v)
		}
	}
}

func TestChainAPI(t *testing.T) {
	useTempConfig(t)
	if err := configstore.SaveSubscriptions([]configstore.Subscription{{ID: "a", Enabled: true}}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"providers":{"a":{"proxies":[{"name":"Tokyo","type":"Vless","udp":true},{"name":"USA","type":"Http"},{"name":"Osaka","type":"Hysteria2","udp":true},{"name":"nested","type":"Http","dialer-proxy":"PROXY"}]}}}`)
	}))
	defer srv.Close()
	fc := &fakeCore{running: true, mode: "rule", ports: core.Ports{Controller: mustPort(t, srv.URL)}}
	rt := &appRuntime{core: fc}
	mux := http.NewServeMux()
	rt.registerRuntimeRoutes(mux)
	call := func(method, path string, body any, ok bool) string {
		t.Helper()
		b, _ := json.Marshal(body)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(string(b))))
		if (rec.Code == 200) != ok {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	const path = "/api/chains"
	missing := call("POST", path+"/test", map[string]any{
		"hops": []clashscript.Hop{{Provider: "a", Node: "Tokyo"}, {Provider: "a", Node: "gone"}},
	}, true)
	var failure chainResult
	if err := json.Unmarshal([]byte(missing), &failure); err != nil || failure.OK || failure.FailedStep != 2 || !strings.Contains(failure.Message, "缺失") {
		t.Fatalf("missing node must identify the hop to replace: %s", missing)
	}
	for _, names := range [][]string{{"Tokyo"}, {"Tokyo", "USA", "Tokyo"}, {"gone", "USA"}, {"USA", "Osaka"}, {"nested", "USA"}} {
		c := clashscript.Chain{Name: "bad"}
		for _, n := range names {
			c.Hops = append(c.Hops, clashscript.Hop{Provider: "a", Node: n})
		}
		call("POST", path, c, false)
	}
	c := clashscript.Chain{Name: "主链", UDPMode: "on", Hops: []clashscript.Hop{{Provider: "a", Node: "Tokyo"}, {Provider: "a", Node: "USA"}}}
	call("POST", path, c, false)
	c.UDPMode = "auto"
	call("POST", path, c, true)
	c = mustAppConfig(t).ProxyChains[0]
	c.Name = "renamed"
	fc.failReloads = 1
	call("PUT", path, c, false)
	if mustAppConfig(t).ProxyChains[0].Name != "主链" {
		t.Fatal("reload rollback lost original")
	}
	call("POST", "/api/routes/sites", clashscript.SiteRoute{Domain: "example.org", MatchMode: "exact", Policy: "chain", ChainID: c.ID, Enabled: true}, true)
	call("POST", "/api/apps/routes", configstore.AppRouteRule{ID: "editor", ExeName: "editor", MatchMode: "name", Enabled: true, Policy: "chain", ChainID: c.ID}, true)
	call("PUT", path, c, true)
	cfg := mustAppConfig(t)
	if cfg.ProxyChains[0].Name != c.Name || cfg.SiteRoutes[0].ChainID != c.ID || cfg.AppRoutes[0].ChainID != c.ID {
		t.Fatal("broken references after rename")
	}
	call("DELETE", path, c, false)
	call("DELETE", "/api/routes/sites", cfg.SiteRoutes[0], true)
	call("DELETE", "/api/apps/routes", cfg.AppRoutes[0], true)
	call("DELETE", path, c, true)
	if len(mustAppConfig(t).ProxyChains) != 0 {
		t.Fatal("chain not deleted")
	}
}

// Serve each test hop as a loopback-only HTTP proxy. No external dialing.
func chainFixture(t *testing.T) (*appRuntime, *http.ServeMux, string) {
	t.Helper()
	bin := os.Getenv("PROXYBOX_CHAIN_BINARY")
	if bin == "" {
		t.Skip("set PROXYBOX_CHAIN_BINARY to a local mihomo binary")
	}
	useTempConfig(t)
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "providers"), 0700); err != nil {
		t.Fatal(err)
	}
	trace := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "ip=192.0.2.1\nloc=JP\n")
	}))
	t.Cleanup(trace.Close)
	if err := configstore.UpdateConfig(func(cfg *configstore.AppConfig) error { cfg.DelayTestURL = trace.URL; return nil }); err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{trace.Listener.Addr().String(): true}
	var feed strings.Builder
	feed.WriteString("proxies:\n")
	for _, name := range []string{"香港 01", "美国 02", "东京 03", "新加坡 04"} {
		hop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "CONNECT" || !allowed[r.Host] {
				http.Error(w, "unavailable", 403)
				return
			}
			next, err := net.DialTimeout("tcp", r.Host, time.Second)
			if err != nil {
				http.Error(w, "unavailable", 502)
				return
			}
			defer next.Close()
			conn, _, _ := w.(http.Hijacker).Hijack()
			defer conn.Close()
			conn.SetDeadline(time.Now().Add(8 * time.Second))
			next.SetDeadline(time.Now().Add(8 * time.Second))
			fmt.Fprint(conn, "HTTP/1.1 200 OK\r\n\r\n")
			go io.Copy(next, conn)
			io.Copy(conn, next)
		}))
		t.Cleanup(hop.Close)
		allowed[hop.Listener.Addr().String()] = true
		fmt.Fprintf(&feed, "  - {name: '%s', type: http, server: 127.0.0.1, port: %d}\n", name, hop.Listener.Addr().(*net.TCPAddr).Port)
	}
	if err := os.WriteFile(filepath.Join(dir, "providers", "demo.txt"), []byte(feed.String()), 0600); err != nil {
		t.Fatal(err)
	}
	subs := []configstore.Subscription{{ID: "demo", Name: "本地测试", Enabled: true, NodeCount: 4}}
	if err := configstore.SaveSubscriptions(subs); err != nil {
		t.Fatal(err)
	}
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.BypassCN = false
	settings.TunEnabled = false
	settings.MixedPort = 39890
	settings.ControllerPort = 39891
	settings.AIDedicatedPort = 39892
	settings.SpeedTestPort = 39893
	if err := configstore.SaveCoreSettings(settings); err != nil {
		t.Fatal(err)
	}
	hub := newSSEHub()
	mgr := core.NewManager(dir)
	rt := &appRuntime{hub: hub, core: mgr, coreDir: dir, serverMode: true}
	st, err := mgr.Start(t.Context(), bin, rt.coreParams(settings), providerSpecs(subs))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { mgr.Stop() })
	rt.detect = func() detector.SystemSnapshot {
		cfg, _ := configstore.LoadConfig()
		return detector.SystemSnapshot{AppConfig: cfg, ActiveClient: detector.ProxyClientInfo{ID: "builtin", Running: true, Secret: settings.Secret, ExternalController: fmt.Sprintf("127.0.0.1:%d", st.Ports.Controller)}}
	}
	mux := newWebMux(hub, rt, updater.New("v1.2.3"), nil, nil)
	return rt, mux, trace.URL
}

func TestLiveChainWorkflow(t *testing.T) {
	rt, mux, trace := chainFixture(t)
	c := clashscript.Chain{ID: "preview", Name: "跨区", UDPMode: "auto", Hops: []clashscript.Hop{{Provider: "demo", Node: "香港 01"}, {Provider: "demo", Node: "美国 02"}}}
	result, err := rt.probeChain(t.Context(), c, trace)
	if err != nil || !result.OK || result.Delay < 1 || result.ExitIP != "192.0.2.1" {
		t.Fatalf("isolated test: %+v %v", result, err)
	}
	body, _ := json.Marshal(c)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/chains", strings.NewReader(string(body))))
	if rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	c = mustAppConfig(t).ProxyChains[0]
	if _, _, _, err := rt.selectRequestedNode("builtin", core.ProxyGroupName, c.Group()); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := rt.selectRequestedNode("builtin", mihomo.AIGroupName, "东京 03"); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.optimize(t.Context(), core.ProxyGroupName, true, false); err == nil {
		t.Fatal("automatic optimization must respect chain")
	}
	// The probe reaches the last hop but its test endpoint is refused by
	// our local proxies. Neither live selection may move on a failed test.
	if err := configstore.UpdateConfig(func(cfg *configstore.AppConfig) error { cfg.DelayTestURL = "http://127.0.0.1:1"; return nil }); err != nil {
		t.Fatal(err)
	}
	result, err = rt.probeChain(t.Context(), c, trace)
	if err != nil || result.OK || result.FailedStep != 1 || !strings.Contains(result.Message, "入口") {
		t.Fatalf("first hop diagnosis: %+v %v", result, err)
	}
	if err := configstore.UpdateConfig(func(cfg *configstore.AppConfig) error { cfg.DelayTestURL = trace; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := rt.core.Stop(); err != nil {
		t.Fatal(err)
	}
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.core.Start(t.Context(), os.Getenv("PROXYBOX_CHAIN_BINARY"), rt.coreParams(settings), providerSpecs(subs)); err != nil {
		t.Fatal(err)
	}
	if err := rt.restoreChains(); err != nil {
		t.Fatal(err)
	}
	mc, err := rt.controller()
	if err != nil {
		t.Fatal(err)
	}
	for group, want := range map[string]string{core.ProxyGroupName: c.Group(), mihomo.AIGroupName: "东京 03"} {
		nodes, err := mc.ListGroupNodes(group, false)
		if err != nil || nodes.CurrentSelect != want {
			t.Fatalf("selection after restart: %s %+v %v", group, nodes, err)
		}
	}
	file := filepath.Join(rt.coreDir, "providers", "demo.txt")
	original, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strings.ReplaceAll(string(original), "香港 01", "香港 05")), 0600); err != nil {
		t.Fatal(err)
	}
	if err := rt.reloadLive(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	views, err := rt.listChains(t.Context())
	if err != nil || views[0].FailedStep != 1 {
		t.Fatalf("missing entry %+v %v", views, err)
	}
	c.Hops[0].Node = "香港 05"
	body, _ = json.Marshal(c)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/chains", strings.NewReader(string(body))))
	views, err = rt.listChains(t.Context())
	if rec.Code != 200 || err != nil || views[0].Issue != "" {
		t.Fatalf("replacement failed: %s %+v %v", rec.Body, views, err)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("DELETE", "/api/subs?id=demo", nil))
	if rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	views, err = rt.listChains(t.Context())
	if err != nil || len(views) != 1 || views[0].FailedStep != 1 {
		t.Fatalf("deleted subscription %+v %v", views, err)
	}
	list, err := mc.ListGroupNodes(core.ProxyGroupName, false)
	if err != nil || list.CurrentSelect != c.Group() || list.ResolvedNode != "REJECT" {
		t.Fatalf("missing chain must remain selected and block: %+v %v", list, err)
	}
}

func TestLiveEncryptedChain(t *testing.T) {
	rt, _, trace := chainFixture(t)
	cache := filepath.Join(rt.coreDir, "providers", "demo.txt")
	raw, err := os.ReadFile(cache)
	if err != nil {
		t.Fatal(err)
	}
	raw = []byte(strings.ReplaceAll(string(raw), "type: http,", "type: http, username: local, password: local-only-credential,"))
	if err := configstore.WriteProvider(cache, raw); err != nil {
		t.Fatal(err)
	}
	res := postJSON(rt.handleSubscriptionProtection, `{"action":"enable","password":"local-testing-password"}`)
	if res.Code != 200 {
		t.Fatal(res.Body.String())
	}
	c := clashscript.Chain{ID: "preview", Name: "加密测试", UDPMode: "auto", Hops: []clashscript.Hop{{Provider: "demo", Node: "香港 01"}, {Provider: "demo", Node: "美国 02"}}}
	result, err := rt.probeChain(t.Context(), c, trace)
	if err != nil || !result.OK {
		t.Fatalf("encrypted chain: %+v %v", result, err)
	}
	if _, err := rt.replaceProvider("demo", raw); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.reloadSubs(t.Context()); err != nil {
		t.Fatal(err)
	}
	if nodes, err := rt.routeTargets(t.Context()); err != nil || len(nodes) != 4 {
		t.Fatalf("encrypted reload: %d nodes, %v", len(nodes), err)
	}
	if err := rt.core.Stop(); err != nil {
		t.Fatal(err)
	}
	dir, err := configstore.BaseDir()
	if err != nil {
		t.Fatal(err)
	}
	configstore.SetBaseDir(dir)
	if err := configstore.ChangeSubscriptionProtection("unlock", "local-testing-password", rt.coreDir); err != nil {
		t.Fatal(err)
	}
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.core.Start(t.Context(), os.Getenv("PROXYBOX_CHAIN_BINARY"), rt.coreParams(settings), providerSpecs(subs)); err != nil {
		t.Fatal(err)
	}
	if nodes, err := rt.routeTargets(t.Context()); err != nil || len(nodes) != 4 {
		t.Fatalf("encrypted restart: %d nodes, %v", len(nodes), err)
	}
	for _, path := range []string{cache, filepath.Join(rt.coreDir, core.ConfigFileName)} {
		data, err := os.ReadFile(path)
		if err != nil || strings.Contains(string(data), "香港 01") || strings.Contains(string(data), "local-only-credential") || strings.Contains(string(data), "AGE-SECRET-KEY-") {
			t.Fatalf("unsafe file %s: %v", path, err)
		}
	}
}
