package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"proxy-box/internal/brand"
	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/detector"
	"proxy-box/internal/mihomo"
)

func TestChainNodeDelayUsesSelectedSubscription(t *testing.T) {
	useTempConfig(t)
	const probeURL = "https://example.test/check"
	if err := configstore.UpdateConfig(func(cfg *configstore.AppConfig) error {
		cfg.DelayTestURL = probeURL
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Query().Get("url") != probeURL {
			t.Errorf("unexpected probe: %s %s", r.Method, r.URL)
		}
		switch r.URL.Path {
		case "/providers/proxies/west/[West] 美国 01/healthcheck":
			io.WriteString(w, `{"delay":73}`)
		case "/providers/proxies/east/美国 01/healthcheck":
			io.WriteString(w, `{"delay":45}`)
		default:
			t.Errorf("unexpected provider or node %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	rt := &appRuntime{core: &fakeCore{running: true, ports: core.Ports{Controller: mustPort(t, srv.URL)}}}
	subs := []configstore.Subscription{{ID: "east", Name: "East", Enabled: true}, {ID: "west", Name: "West", Enabled: true}}
	for _, tc := range []struct {
		provider    string
		westEnabled bool
		want        int
	}{
		{"west", true, 73},
		{"east", false, 45},
		{"west", false, 0},
	} {
		subs[1].Enabled = tc.westEnabled
		if err := configstore.SaveSubscriptions(subs); err != nil {
			t.Fatal(err)
		}
		rec := postJSON(rt.handleNodesTest, `{"nodeName":"美国 01","provider":"`+tc.provider+`"}`)
		if tc.want == 0 {
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("disabled subscription: %s", rec.Body)
			}
			continue
		}
		var got nodeDelayResponse
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.DelayMs != tc.want || got.NodeName != "美国 01" {
			t.Fatalf("probe %s: %s", tc.provider, rec.Body)
		}
	}
}

func TestGlobalFollowsProxySelection(t *testing.T) {
	useTempConfig(t)
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodPut {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.URL.Path == "/providers/proxies" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `{
			"proxies": {
				"PROXY": {"name":"PROXY","type":"Selector","now":"alpha","all":["alpha","DIRECT"]},
				"GLOBAL": {"name":"GLOBAL","type":"Selector","now":"DIRECT","all":["alpha","PROXY","DIRECT"]},
				"`+mihomo.AIGroupName+`": {"name":"`+mihomo.AIGroupName+`","type":"Selector","now":"beta","all":["beta","DIRECT"]},
				"alpha": {"name":"alpha","type":"HTTP"},
				"beta": {"name":"beta","type":"HTTP"},
				"DIRECT": {"name":"DIRECT","type":"Direct"}
			}
		}`)
	}))
	defer srv.Close()

	client := detector.ProxyClientInfo{
		ID:                 "builtin",
		Name:               "内置内核",
		Running:            true,
		ExternalController: strings.TrimPrefix(srv.URL, "http://"),
		Secret:             "not-in-the-response",
	}
	proxyList, err := listClientGroup(client, "PROXY", false)
	if err != nil {
		t.Fatal(err)
	}
	if proxyList.CurrentSelect != "alpha" {
		t.Fatalf("PROXY now = %s", proxyList.CurrentSelect)
	}
	aiList, err := listClientGroup(client, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if aiList.CurrentSelect != "beta" {
		t.Fatalf("AI now = %s", aiList.CurrentSelect)
	}

	rt := &appRuntime{core: &fakeCore{mode: core.ModeGlobal, ports: core.Ports{Controller: mustPort(t, srv.URL)}}}
	if _, err := rt.selectClientGroup(client, "PROXY", "alpha"); err != nil {
		t.Fatal(err)
	}
	if !containsStr(hits, "PUT /proxies/PROXY") || !containsStr(hits, "PUT /proxies/GLOBAL") {
		t.Fatalf("hits = %v", hits)
	}

	hits = nil
	req := httptest.NewRequest(http.MethodPost, "/api/core/mode", strings.NewReader(`{"mode":"global"}`))
	rec := httptest.NewRecorder()
	rt.handleCoreMode(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("mode %s", rec.Body.String())
	}
	var mode modeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &mode); err != nil {
		t.Fatal(err)
	}
	if mode.Mode != "global" || mode.Global != "alpha" {
		t.Fatalf("mode response = %+v", mode)
	}
	if strings.Contains(rec.Body.String(), "not-in-the-response") || strings.Contains(rec.Body.String(), `"secret"`) {
		t.Fatalf("mode response leaked secret %s", rec.Body.String())
	}
}

func TestGlobalFallsBackToProxyGroupForProviderNode(t *testing.T) {
	useTempConfig(t)
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodPut {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.URL.Path == "/providers/proxies" {
			_, _ = io.WriteString(w, `{"providers":{"sub":{"proxies":[{"name":"hk-1","type":"Shadowsocks","provider-name":"sub"}]}}}`)
			return
		}
		_, _ = io.WriteString(w, `{"proxies":{
			"PROXY": {"name":"PROXY","type":"Selector","now":"DIRECT","all":["hk-1","DIRECT"]},
			"GLOBAL": {"name":"GLOBAL","type":"Selector","now":"DIRECT","all":["PROXY","DIRECT"]},
			"DIRECT": {"name":"DIRECT","type":"Direct"}
		}}`)
	}))
	defer srv.Close()

	client := detector.ProxyClientInfo{ID: "builtin", Name: "内置内核", ExternalController: strings.TrimPrefix(srv.URL, "http://")}
	rt := &appRuntime{core: &fakeCore{mode: core.ModeGlobal, ports: core.Ports{Controller: mustPort(t, srv.URL)}}}
	if _, err := rt.selectClientGroup(client, "PROXY", "hk-1"); err != nil {
		t.Fatal(err)
	}
	if !containsStr(hits, "PUT /proxies/PROXY") || !containsStr(hits, "PUT /proxies/GLOBAL") {
		t.Fatalf("hits = %v", hits)
	}
}

func TestNodesUseBuiltinActiveClient(t *testing.T) {
	useTempConfig(t)
	var hits []string
	srv := httptest.NewServer(selectorHandler("builtin-node", &hits))
	defer srv.Close()

	builtinOn := detector.ProxyClientInfo{
		ID:                 "builtin",
		Name:               "内置内核",
		Running:            true,
		ExternalController: strings.TrimPrefix(srv.URL, "http://"),
		Secret:             "builtin-secret-marker",
	}
	snap := detector.SystemSnapshot{ActiveClient: builtinOn}
	rt := &appRuntime{
		core:   &fakeCore{mode: core.ModeRule},
		detect: func() detector.SystemSnapshot { return snap },
	}

	rec := postJSON(rt.handleNodesList, `{"group":"PROXY","client":"other"}`)
	assertListedNode(t, rec, "builtin-node")
	if !containsStr(hits, "GET /proxies") {
		t.Fatalf("hits %v", hits)
	}
	if strings.Contains(rec.Body.String(), "builtin-secret-marker") {
		t.Fatalf("secret in list %s", rec.Body.String())
	}

	hits = nil
	rec = postJSON(rt.handleNodesSelect, `{"group":"PROXY","nodeName":"builtin-node"}`)
	if rec.Code != http.StatusOK || !containsStr(hits, "PUT /proxies/PROXY") {
		t.Fatalf("select code %d hits %v body %s", rec.Code, hits, rec.Body.String())
	}

	snap.ActiveClient.Running = false
	hits = nil
	rec = postJSON(rt.handleNodesList, `{"group":"PROXY"}`)
	if rec.Code == http.StatusOK || !strings.Contains(rec.Body.String(), "内置内核未运行") || len(hits) != 0 {
		t.Fatalf("stopped list hits %v body %s", hits, rec.Body.String())
	}
}

func selectorHandler(now string, hits *[]string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		*hits = append(*hits, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodPut {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.URL.Path == "/providers/proxies" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `{"proxies":{"PROXY":{"name":"PROXY","type":"Selector","now":"`+now+`","all":["`+now+`","DIRECT"]},"`+now+`":{"name":"`+now+`","type":"HTTP"},"DIRECT":{"name":"DIRECT","type":"Direct"}}}`)
	}
}

func assertListedNode(t *testing.T, rec *httptest.ResponseRecorder, now string) {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("list %s", rec.Body.String())
	}
	var res mihomo.NodeListResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.CurrentSelect != now {
		t.Fatalf("current = %s body %s", res.CurrentSelect, rec.Body.String())
	}
}

func TestNodeDelayUsesProviderHealthcheck(t *testing.T) {
	useTempConfig(t)
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.URL.Path)
		switch {
		case r.URL.Path == "/proxies":
			_, _ = io.WriteString(w, `{"proxies":{}}`)
		case r.URL.Path == "/providers/proxies":
			_, _ = io.WriteString(w, `{"providers":{"sub":{"proxies":[{"name":"US01","type":"Vless","provider-name":"sub"}]}}}`)
		case r.URL.Path == "/proxies/US01/delay":
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Path == "/providers/proxies/sub/US01/healthcheck":
			if r.URL.Query().Get("url") != mihomo.TestURL || r.URL.Query().Get("timeout") == "" || r.URL.Query().Get("timeout") == "0" {
				t.Errorf("healthcheck query = %s", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"delay":42}`)
		case r.URL.Path == "/proxies/dead/delay":
			w.WriteHeader(http.StatusGatewayTimeout)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	builtin := detector.ProxyClientInfo{
		ID:                 "builtin",
		Name:               "内置内核",
		Running:            true,
		ExternalController: strings.TrimPrefix(srv.URL, "http://"),
		Secret:             "delay-secret-marker",
	}
	rt := &appRuntime{detect: func() detector.SystemSnapshot {
		return detector.SystemSnapshot{ActiveClient: builtin}
	}}

	rec := postJSON(rt.handleNodesTest, `{"client":"builtin","nodeName":" US01 "}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("test %s", rec.Body.String())
	}
	var body nodeDelayResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.OK || !body.Tested || body.NodeName != "US01" || body.DelayMs != 42 {
		t.Fatalf("delay = %+v", body)
	}
	if !containsStr(hits, "/proxies/US01/delay") || !containsStr(hits, "/providers/proxies/sub/US01/healthcheck") {
		t.Fatalf("hits = %v", hits)
	}
	if strings.Contains(rec.Body.String(), "delay-secret-marker") || strings.Contains(rec.Body.String(), `"secret"`) {
		t.Fatalf("secret in delay response %s", rec.Body.String())
	}

	hits = nil
	rec = postJSON(rt.handleNodesTest, `{"client":"builtin","nodeName":"dead"}`)
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || !body.Tested || body.DelayMs != 0 || body.NodeName != "dead" {
		t.Fatalf("timeout = %d %+v", rec.Code, body)
	}
	if containsStr(hits, "/providers/proxies/dead/healthcheck") || containsStr(hits, "/providers/proxies/sub/dead/healthcheck") {
		t.Fatalf("timeout took a healthcheck: %v", hits)
	}

	builtin.Running = false
	rec = postJSON(rt.handleNodesTest, `{"client":"builtin","nodeName":"US01"}`)
	if rec.Code == http.StatusOK || !strings.Contains(rec.Body.String(), "内置内核未运行") {
		t.Fatalf("stopped %s", rec.Body.String())
	}
}

func TestNodeSelectMessageUsesSwitchedNode(t *testing.T) {
	live := &mihomo.LiveNodeStatus{ResolvedNode: "SG03", ExternalNode: "HK01"}
	if got := nodeSelectMessage("PROXY", "alpha", live); got != "已切换 PROXY 节点：alpha" {
		t.Fatalf("PROXY leaf = %s", got)
	}
	if got := nodeSelectMessage("PROXY", core.BrowsingAutoName, live); got != "已切换 PROXY 节点：HK01" {
		t.Fatalf("PROXY auto = %s", got)
	}
	if got := nodeSelectMessage("PROXY", core.BrowsingAutoName, &mihomo.LiveNodeStatus{ResolvedNode: "SG03"}); got != "已切换 PROXY 节点："+core.BrowsingAutoName {
		t.Fatalf("PROXY auto fallback = %s", got)
	}
	if got := nodeSelectMessage("PROXY", "alpha", nil); got != "已切换 PROXY 节点：alpha" {
		t.Fatalf("nil live = %s", got)
	}
	if got := nodeSelectMessage(mihomo.AIGroupName, "US01", live); got != brand.Current().AppName+" 专属通道已锁定节点：SG03" {
		t.Fatalf("AI = %s", got)
	}
	if got := nodeSelectMessage("", mihomo.AIAutoName, live); got != brand.Current().AppName+" 专属通道已切回自动优选：SG03" {
		t.Fatalf("AI auto = %s", got)
	}
}
