package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
)

// Exercise the real controller without forwarding traffic. A answers the
// local probe inside its CONNECT tunnel, while B refuses every request.
func TestLiveSelection(t *testing.T) {
	bin := os.Getenv("PROXYBOX_SELECTION_BINARY")
	if bin == "" {
		t.Skip("set PROXYBOX_SELECTION_BINARY to a trusted local mihomo binary")
	}
	useTempConfig(t)
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer b.Close()
	var offline atomic.Bool
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if offline.Load() || r.Method != http.MethodConnect || r.Host != b.Listener.Addr().String() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		fmt.Fprint(conn, "HTTP/1.1 200 OK\r\n\r\n")
		for {
			if _, err := http.ReadRequest(rw.Reader); err != nil {
				return
			}
			time.Sleep(5 * time.Millisecond) // a zero-millisecond sample means failure
			fmt.Fprint(conn, "HTTP/1.1 204 No Content\r\n\r\n")
		}
	}))
	defer a.Close()
	body := fmt.Sprintf(`proxies:
  - {name: A, type: http, server: 127.0.0.1, port: %d}
  - {name: B, type: http, server: 127.0.0.1, port: %d}
`, mustPort(t, a.URL), mustPort(t, b.URL))
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, body) }))
	defer feed.Close()
	subs := []configstore.Subscription{{ID: "local", URL: feed.URL, Enabled: true}}
	if err := configstore.SaveSubscriptions(subs); err != nil {
		t.Fatal(err)
	}
	cfg := mustAppConfig(t)
	cfg.DelayTestURL = b.URL + "/ping"
	if err := configstore.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	setPorts(&settings, unusedPorts(t))
	settings.BypassCN, settings.TunEnabled, settings.SystemProxy = false, false, false
	if err := configstore.SaveCoreSettings(settings); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	mgr := core.NewManager(dir)
	rt := &appRuntime{core: mgr, coreDir: dir, serverMode: true, proxyURLs: func() []string { return nil }}
	if _, err := rt.updateSubscription(t.Context(), subs[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Start(t.Context(), bin, rt.coreParams(settings), providerSpecs(subs)); err != nil {
		t.Fatal(err)
	}
	defer mgr.Stop()
	mc, err := rt.controller()
	if err != nil {
		t.Fatal(err)
	}
	const group = core.ProxyGroupName
	if err := mc.SelectGroupNode(group, "B"); err != nil {
		t.Fatal(err)
	}
	var schedule selectionSchedule
	at := time.Now()
	check := func(advance time.Duration, want string, records int) {
		t.Helper()
		at = at.Add(advance)
		rt.runSelection(t.Context(), group, &schedule, cfg, func() time.Time { return at })
		nodes, err := mc.ListGroupNodes(group, false)
		if err != nil {
			t.Fatal(err)
		}
		if nodes.CurrentSelect != want || len(rt.selectionLog.history) != records {
			t.Fatalf("selected=%q history=%+v, want %q and %d records", nodes.CurrentSelect, rt.selectionLog.history, want, records)
		}
	}
	policy, _, _ := cfg.Selection(true)
	retry := time.Duration(policy.RetrySeconds) * time.Second
	check(0, "B", 0)
	check(retry, "A", 1)
	if record := rt.selectionLog.history[0]; record.From != "B" || record.To != "A" || record.DelayMs <= 0 {
		t.Fatalf("failover: %+v", record)
	}
	epoch := rt.routingEpoch.Load()
	if _, err := rt.updateSubscription(t.Context(), subs[0]); err != nil || rt.routingEpoch.Load() != epoch {
		t.Fatalf("identical refresh: epoch=%d err=%v", rt.routingEpoch.Load(), err)
	}
	offline.Store(true)
	check(channelCheckInterval, "A", 1)
	check(retry, "A", 2)
	if record := rt.selectionLog.history[0]; record.From != "A" || record.To != "" || record.Reason == "" {
		t.Fatalf("all offline: %+v", record)
	}
}
