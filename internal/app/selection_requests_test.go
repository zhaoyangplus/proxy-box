package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"proxy-box/internal/core"
	"proxy-box/internal/mihomo"
)

func TestSelectionHeartbeatRequests(t *testing.T) {
	useTempConfig(t)
	const provider = "feed /1"
	const daily, ai = "东京 +%/1 ?#", "B"
	groups := map[string]string{core.ProxyGroupName: daily, mihomo.AIGroupName: ai}
	var total, full, providers, single, fallback, selectors atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		total.Add(1)
		selector := func(node string) any { return map[string]string{"type": "Selector", "now": node} }
		switch r.URL.EscapedPath() {
		case "/proxies":
			full.Add(1)
			json.NewEncoder(w).Encode(map[string]any{"proxies": map[string]any{
				core.ProxyGroupName: selector(daily), mihomo.AIGroupName: selector(ai),
			}})
		case "/providers/proxies":
			providers.Add(1)
			proxies := []map[string]string{{"name": daily, "provider-name": provider}, {"name": ai, "provider-name": provider}}
			json.NewEncoder(w).Encode(map[string]any{"providers": map[string]any{provider: map[string]any{"proxies": proxies}}})
		case "/proxies/" + url.PathEscape(core.ProxyGroupName), "/proxies/" + url.PathEscape(mihomo.AIGroupName):
			selectors.Add(1)
			json.NewEncoder(w).Encode(selector(groups[strings.TrimPrefix(r.URL.Path, "/proxies/")]))
		case "/proxies/" + url.PathEscape(daily) + "/delay", "/proxies/B/delay":
			single.Add(1)
			http.NotFound(w, r)
		case "/providers/proxies/" + url.PathEscape(provider) + "/" + url.PathEscape(daily) + "/healthcheck",
			"/providers/proxies/" + url.PathEscape(provider) + "/B/healthcheck":
			fallback.Add(1)
			json.NewEncoder(w).Encode(map[string]int{"delay": 25})
		default:
			t.Errorf("unexpected request %s", r.URL.EscapedPath())
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	rt := &appRuntime{core: &fakeCore{running: true, mode: core.ModeRule, ports: core.Ports{Controller: mustPort(t, srv.URL)}}}
	for range 4 {
		var wg sync.WaitGroup
		for group, node := range groups {
			wg.Go(func() {
				version, _ := rt.selectionVersion(group)
				sample, err := rt.probeSelection(t.Context(), group, "", false, version, time.Now)
				if err != nil || sample.Node != node || sample.Delay != 25 {
					t.Errorf("group=%s sample=%+v err=%v", group, sample, err)
				}
			})
		}
		wg.Wait()
	}
	t.Logf("requests=%d /proxies=%d /providers/proxies=%d selectors=%d single=%d fallback=%d",
		total.Load(), full.Load(), providers.Load(), selectors.Load(), single.Load(), fallback.Load())
	if total.Load() != 19 || full.Load() != 0 || providers.Load() != 1 || selectors.Load() != 8 || single.Load() != 2 || fallback.Load() != 8 {
		t.Fatal("heartbeat loaded redundant selector or subscription data")
	}
	rt.routingEpoch.Add(1)
	version, _ := rt.selectionVersion(core.ProxyGroupName)
	if _, err := rt.probeSelection(t.Context(), core.ProxyGroupName, "", false, version, time.Now); err != nil || providers.Load() != 2 || single.Load() != 3 {
		t.Fatalf("provider mapping survived a reload: providers=%d primary=%d err=%v", providers.Load(), single.Load(), err)
	}
}
