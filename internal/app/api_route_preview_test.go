package app

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"proxy-box/internal/clashscript"
	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/mihomo"
)

func TestRoutePreviewAPI(t *testing.T) {
	useTempConfig(t)
	var targetHits, reads atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { targetHits.Add(1) }))
	defer target.Close()
	controller := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RequestURI() != "/proxies" {
			t.Errorf("unexpected controller call %s %s", r.Method, r.URL)
			return
		}
		reads.Add(1)
		fmt.Fprint(w, `{"proxies":{"PROXY":{"type":"Selector","now":"⚡ AUTO"},"⚡ AUTO":{"type":"URLTest","now":"[private] Tokyo","password":"confidential"}}}`)
	}))
	defer controller.Close()
	coreStub := &fakeCore{running: true, mode: "global", ports: core.Ports{Mixed: 40071, Controller: mustPort(t, controller.URL)}}
	rt := &appRuntime{core: coreStub, serverMode: true}
	mux := newWebMux(nil, rt, nil, nil, nil)
	request := func(method, body string, code int) string {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, "/api/routes/preview", strings.NewReader(body)))
		data := rec.Body.String()
		if rec.Code != code || rec.Header().Get("Cache-Control") != "no-store" || strings.Contains(data, configstoreSecret(t)) || strings.Contains(data, "confidential") || strings.Contains(data, "private") {
			t.Fatalf("%d %s", rec.Code, data)
		}
		return data
	}
	request("GET", "", 405)
	for _, invalid := range []string{"{", `{"channel":"x","target":"example.org"}`, `{"channel":"daily","target":"https://user:private@example.org"}`, `{"channel":"daily","target":"` + strings.Repeat("a", 40<<10) + `"}`} {
		request("POST", invalid, 400)
	}
	data := request("POST", `{"channel":"daily","target":"`+target.URL+`/private?key=private","process":"/private/editor"}`, 200)
	if !strings.Contains(data, `"mode":"global"`) || !strings.Contains(data, `"port":40071`) || !strings.Contains(data, `"running":true`) {
		t.Fatal(data)
	}
	coreStub.mode = "rule"
	data = request("POST", `{"channel":"daily","target":"example.org"}`, 200)
	if !strings.Contains(data, "Tokyo") || !strings.Contains(data, `"rule":"MATCH"`) || reads.Load() != 2 || targetHits.Load() != 0 || coreStub.reloads != 0 {
		t.Fatal(data, reads.Load(), targetHits.Load())
	}
	coreStub.running = false
	cfg := mustAppConfig(t)
	cfg.SiteRoutes = []clashscript.SiteRoute{{Domain: "example.org", Policy: "node", Node: "Test", Provider: "absent", Enabled: true, MatchMode: "exact"}}
	if err := configstore.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	data = request("POST", `{"channel":"daily","target":"example.org"}`, 200)
	if !strings.Contains(data, "阻止连接") || !strings.Contains(data, `"running":false`) || reads.Load() != 2 || strings.Contains(data, "PB-PIN-") {
		t.Fatal(data)
	}
}

func TestPreviewBlockedHopAndPinnedNode(t *testing.T) {
	c := clashscript.Chain{ID: "test", Name: "出站", Hops: []clashscript.Hop{{Provider: "p", Node: "Entry"}, {Provider: "p", Node: "Exit"}}}
	groups := map[string]mihomo.RouteChoice{
		c.Group():            {Selected: "Exit", Leaf: "Exit"},
		core.ChainStep(c, 0): {Selected: "REJECT", Leaf: "REJECT"},
		"PROXY":              {Selected: c.Group(), Leaf: "Exit"},
		"GLOBAL":             {Selected: "PROXY", Leaf: "Exit"},
		"pin":                {Selected: "REJECT", Leaf: "REJECT"},
	}
	for _, group := range []string{c.Group(), "PROXY", "GLOBAL", "pin"} {
		out := core.RoutePreview{Target: group, Policy: "原策略"}
		explainRouteChoice(&out, core.ConfigParams{Chains: []clashscript.Chain{c}}, groups, true)
		if out.Policy != "阻止连接" {
			t.Fatal(out)
		}
	}
	groups[core.ChainStep(c, 0)] = mihomo.RouteChoice{Selected: "Entry", Leaf: "Entry"}
	out := core.RoutePreview{Target: c.Group(), Policy: "链式代理"}
	explainRouteChoice(&out, core.ConfigParams{Chains: []clashscript.Chain{c}}, groups, true)
	if !strings.Contains(strings.Join(out.Notes, ""), "Exit") {
		t.Fatal(out)
	}
	groups["PROXY"] = mihomo.RouteChoice{Selected: "GLOBAL", Leaf: "PROXY"}
	out = core.RoutePreview{Target: "GLOBAL", Policy: "全局代理"}
	explainRouteChoice(&out, core.ConfigParams{}, groups, true)
	if !strings.Contains(strings.Join(out.Notes, ""), "暂时无法确认") {
		t.Fatal("selector cycle should not report an exit", out)
	}
}

// Hold a loopback connection open while checking the controller's real
// connection chain. The fixture supplies only local nodes and a local target.
func TestLiveRoutePreview(t *testing.T) {
	rt, _, trace := chainFixture(t)
	u, _ := url.Parse(trace)
	mc, err := rt.controller()
	if err != nil {
		t.Fatal(err)
	}
	// The controller can become reachable before the file provider is ready.
	if _, err := mc.ProviderNodes(t.Context(), "demo"); err != nil {
		t.Fatal(err)
	}
	if err := mc.SelectGroupNode(mihomo.AIGroupName, "东京 03"); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{core.ModeRule, core.ModeDirect, core.ModeGlobal} {
		if err := rt.core.SwitchMode(t.Context(), mode); err != nil {
			t.Fatal(err)
		}
		if mode == core.ModeGlobal {
			if err := mc.SelectGroupNode("GLOBAL", core.ProxyGroupName); err != nil {
				t.Fatal(err)
			}
		}
		for _, ch := range []string{"daily", "ai"} {
			t.Run(mode+"-"+ch, func(t *testing.T) {
				rec := postJSON(rt.handleRoutePreview, fmt.Sprintf(`{"target":%q,"channel":%q}`, trace, ch))
				var out core.RoutePreview
				if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
					t.Fatal(rec.Body.String())
				}
				conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(out.Port)), 3*time.Second)
				if err != nil {
					t.Fatal(err)
				}
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(5 * time.Second))
				fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", u.Host, u.Host)
				reader := bufio.NewReader(conn)
				ack, err := http.ReadResponse(reader, &http.Request{Method: "CONNECT"})
				if err != nil || ack.StatusCode != 200 {
					t.Fatalf("connect failed: %v %v", ack, err)
				}
				fmt.Fprintf(conn, "GET / HTTP/1.1\r\nHost: %s\r\n\r\n", u.Host)
				res, err := http.ReadResponse(reader, nil)
				if err != nil {
					t.Fatal(err)
				}
				io.Copy(io.Discard, res.Body)
				res.Body.Close()
				ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
				defer cancel()
				snap, err := mc.Connections(ctx)
				if err != nil {
					t.Fatal(err)
				}
				want := map[string]string{"直连": "DIRECT", "专属通道": mihomo.AIGroupName, "全局代理": "GLOBAL"}[out.Policy]
				for _, row := range snap.Connections {
					if row.Port == u.Port() && slices.Contains(row.Chains, want) {
						return
					}
				}
				t.Fatalf("preview %+v vs live %+v", out, snap.Connections)
			})
		}
	}
}
