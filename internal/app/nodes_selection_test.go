package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"proxy-box/internal/clashscript"
	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/detector"
	"proxy-box/internal/mihomo"
)

func TestSelectionSettingsPersistence(t *testing.T) {
	useTempConfig(t)
	cfg := mustAppConfig(t)
	defaults := configstore.DefaultSelectionPolicy()
	if defaults != (configstore.SelectionPolicy{DelayMinutes: 3, OptimizeMinutes: 5, RetrySeconds: 10, CooldownMinutes: 3, MinGain: 5, RespectManual: true}) {
		t.Fatal(defaults)
	}
	for _, daily := range []bool{false, true} {
		p, on, manual := cfg.Selection(daily)
		if p != defaults || !on || manual {
			t.Fatal(p, on, manual)
		}
	}
	cfg.AutoOptimizeNode = configstore.BoolPtr(false)
	cfg.CustomCursorExe = "preserve.exe"
	cfg.SetManualNode(false, "Tokyo")
	if err := configstore.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	rec := postJSON(handleSaveConfig, `{"dailyRouting":{"delayMinutes":60,"retrySeconds":5,"cooldownMinutes":0,"minGain":0,"respectManual":false},"aiRouting":{"optimizeMinutes":1,"cooldownMinutes":30},"autoOptimizeDaily":false}`)
	if rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	saved := mustAppConfig(t)
	d, on, manual := saved.Selection(true)
	if on || manual || d.DelayMinutes != 60 || d.OptimizeMinutes != 5 || d.RetrySeconds != 5 || d.RespectManual || d.CooldownMinutes != 0 || d.MinGain != 0 {
		t.Fatal(d, on, manual)
	}
	ai, on, manual := saved.Selection(false)
	if on || !manual || ai.OptimizeMinutes != 1 || ai.CooldownMinutes != 30 || ai.MinGain != 5 || !ai.RespectManual || saved.CustomCursorExe != "preserve.exe" {
		t.Fatal(ai, on, manual)
	}
	for _, body := range []string{
		`{"dailyRouting":{"delayMinutes":0}}`, `{"dailyRouting":{"optimizeMinutes":61}}`, `{"dailyRouting":{"retrySeconds":4}}`, `{"aiRouting":{"retrySeconds":61}}`,
		`{"aiRouting":{"cooldownMinutes":-1}}`, `{"aiRouting":{"minGain":31}}`, `{"dailyRouting":{"minGain":1.2}}`,
	} {
		if rec := postJSON(handleSaveConfig, body); rec.Code == 200 {
			t.Fatalf("accepted %s", body)
		}
	}
	if got := mustAppConfig(t); got.DailyRouting != d || got.AIRouting != ai {
		t.Fatal("invalid input changed saved policy")
	}
}

// The fake controller shares only atomic counters between test ticks and HTTP
// handlers. A test can pause a single recheck while a manual request completes.
type selectionController struct {
	a, b               atomic.Int32
	group, single, put atomic.Int32
	useB, direct       atomic.Bool
	beforeB            func()
}

func (c *selectionController) runtime(t *testing.T) *appRuntime {
	t.Helper()
	useTempConfig(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/proxies":
			active := "A"
			if c.useB.Load() {
				active = "B"
			}
			if c.direct.Load() {
				active = "DIRECT"
			}
			json.NewEncoder(w).Encode(map[string]any{"proxies": map[string]any{
				"PROXY": map[string]any{"name": "PROXY", "type": "Selector", "now": active, "all": []string{"A", "B", "DIRECT"}},
				"A":     map[string]string{"name": "A", "type": "Vless"},
				"B":     map[string]string{"name": "B", "type": "Vless"},
			}})
		case r.URL.Path == "/group/PROXY/delay":
			c.group.Add(1)
			json.NewEncoder(w).Encode(map[string]int32{"A": c.a.Load(), "B": c.b.Load()})
		case r.URL.Path == "/proxies/A/delay" || r.URL.Path == "/proxies/B/delay":
			c.single.Add(1)
			d := c.a.Load()
			if r.URL.Path == "/proxies/B/delay" {
				if c.beforeB != nil {
					c.beforeB()
				}
				d = c.b.Load()
			}
			json.NewEncoder(w).Encode(map[string]int32{"delay": d})
		case r.Method == http.MethodPut && r.URL.Path == "/proxies/PROXY":
			var req struct{ Name string }
			json.NewDecoder(r.Body).Decode(&req)
			c.useB.Store(req.Name == "B")
			c.put.Add(1)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return &appRuntime{core: &fakeCore{running: true, mode: core.ModeRule, ports: core.Ports{Controller: mustPort(t, srv.URL)}},
		detect: func() detector.SystemSnapshot {
			return detector.SystemSnapshot{ActiveClient: detector.ProxyClientInfo{ID: "builtin", Running: true, ExternalController: srv.URL}}
		}}
}

func TestSelectionRechecksBetweenDefaultGroupScans(t *testing.T) {
	var c selectionController
	rt := c.runtime(t)
	var schedule selectionSchedule
	tick := func(minute int, a, b int32) {
		c.a.Store(a)
		c.b.Store(b)
		at := time.Unix(1000+int64(minute)*60, 0)
		rt.runSelection(t.Context(), core.ProxyGroupName, &schedule, mustAppConfig(t), func() time.Time { return at })
	}
	tick(0, 30, 900)
	tick(3, 900, 30)
	tick(5, 900, 0) // B led the last scan but is now offline.
	if c.group.Load() != 2 || c.single.Load() != 2 || c.put.Load() != 0 || c.useB.Load() {
		t.Fatalf("group=%d single=%d writes=%d", c.group.Load(), c.single.Load(), c.put.Load())
	}
	history := rt.selectionLog.history
	if len(history) != 1 || history[0].From != "A" || history[0].To != "" || !strings.Contains(history[0].Reason, "复测") {
		t.Fatalf("failed recheck history: %+v", history)
	}
}

func TestSelectionHeartbeatFailoverAndOfflineBackoff(t *testing.T) {
	var c selectionController
	c.a.Store(20)
	c.b.Store(500)
	rt := c.runtime(t)
	var s selectionSchedule
	tick := func(seconds int64) {
		rt.runSelection(t.Context(), core.ProxyGroupName, &s, mustAppConfig(t), func() time.Time { return time.Unix(1000+seconds, 0) })
	}
	check := func(groups, singles, writes int32) {
		t.Helper()
		if c.group.Load() != groups || c.single.Load() != singles || c.put.Load() != writes {
			t.Fatalf("group/single/writes=%d/%d/%d, want %d/%d/%d", c.group.Load(), c.single.Load(), c.put.Load(), groups, singles, writes)
		}
	}
	tick(0)
	tick(14)
	check(1, 0, 0)
	c.a.Store(0)
	tick(15)
	tick(24)
	check(1, 1, 0)
	if h := rt.channelHealthSnapshot(true)["daily"]; h.Node != "A" || h.DelayMs != 0 {
		t.Fatal(h)
	}
	c.a.Store(15)
	tick(25)
	check(1, 2, 0) // recovered without a full scan
	c.a.Store(0)
	tick(40)
	tick(50)
	check(2, 4, 1)
	if h := rt.channelHealthSnapshot(true)["daily"]; h.Node != "B" || h.DelayMs != 500 {
		t.Fatal(h)
	}
	if list := rt.selectionLog.history; len(list) != 1 || list[0].From != "A" || list[0].To != "B" || !strings.Contains(list[0].Reason, "连续") {
		t.Fatal(list)
	}
	c.b.Store(0)
	tick(65)
	tick(75)
	check(3, 6, 1)
	if list := rt.selectionLog.history; len(list) != 2 || list[0].From != "B" || list[0].To != "" || !strings.Contains(list[0].Reason, "保留") {
		t.Fatal(list)
	}
	for i := int64(76); i < 135; i++ {
		tick(i)
	}
	check(3, 11, 1)
	c.a.Store(20)
	tick(135)
	check(4, 11, 2)
}

func TestSelectionInactiveAndProtectedRoutes(t *testing.T) {
	var c selectionController
	rt := c.runtime(t)
	var s selectionSchedule
	cfg := mustAppConfig(t)
	cfg.SetManualNode(true, "A")
	tick := func(seconds int64) {
		rt.runSelection(t.Context(), core.ProxyGroupName, &s, cfg, func() time.Time { return time.Unix(1000+seconds, 0) })
	}
	c.direct.Store(true)
	tick(0)
	if c.group.Load()+c.single.Load() != 0 || len(rt.channelHealthSnapshot(true)) != 0 {
		t.Fatal("DIRECT must not be measured")
	}
	c.direct.Store(false)
	c.b.Store(25)
	tick(15)
	tick(25)
	if c.group.Load() != 1 || c.single.Load() != 1 || c.put.Load() != 0 || rt.channelHealthSnapshot(true)["daily"].Node != "A" {
		t.Fatal("manual route must be monitored without switching")
	}
	rt.core.(*fakeCore).mode = core.ModeDirect
	tick(40)
	rt.core.(*fakeCore).mode = core.ModeRule
	cfg.ProxyChains = []clashscript.Chain{{ID: "chain"}}
	cfg.SetManualNode(true, clashscript.ChainPrefix+"chain")
	tick(60)
	if c.group.Load() != 1 || c.single.Load() != 1 || len(rt.channelHealthSnapshot(true)) != 0 || len(rt.selectionLog.history) != 0 {
		t.Fatal("direct mode or chain triggered a probe or kept stale health")
	}
}

func TestSelectionNewCurrentGetsHeartbeatBeforeCachedPick(t *testing.T) {
	var c selectionController
	c.a.Store(20)
	c.b.Store(60)
	c.useB.Store(true)
	rt := c.runtime(t)
	cfg := mustAppConfig(t)
	cfg.DailyRouting.RespectManual = false
	cfg.SetManualNode(true, "B")
	if err := configstore.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	rt.dailyPicker.lastSwitch = now
	// B was absent from the previous healthy set. A manual switch just
	// before the scheduled pick must still benefit from the cooldown.
	s := selectionSchedule{probed: now, checked: now, delays: map[string]int{"A": 20}}
	rt.runSelection(t.Context(), core.ProxyGroupName, &s, cfg, func() time.Time { return now })
	if c.put.Load() != 0 || c.group.Load() != 0 || c.single.Load() != 1 || s.delays["B"] != 60 {
		t.Fatalf("new selection ignored: writes=%d samples=%v", c.put.Load(), s.delays)
	}
}

func TestSelectionStaleRecheckCannotReplaceNewerRequest(t *testing.T) {
	for _, change := range []string{"manual", "epoch", "url"} {
		t.Run(change, func(t *testing.T) {
			started, release := make(chan struct{}), make(chan struct{})
			c := selectionController{beforeB: func() { close(started); <-release }}
			c.b.Store(10)
			rt := c.runtime(t)
			unblock := sync.OnceFunc(func() { close(release) })
			defer unblock()
			now := time.Now()
			s := selectionSchedule{checked: now, probed: now, delays: map[string]int{"A": 500, "B": 20}}
			cfg := mustAppConfig(t)
			done := make(chan struct{})
			go func() {
				defer close(done)
				rt.runSelection(t.Context(), core.ProxyGroupName, &s, cfg, func() time.Time { return now })
			}()
			select {
			case <-started:
			case <-time.After(2 * time.Second):
				t.Fatal("candidate recheck not started")
			}
			var writes int32
			switch change {
			case "manual":
				manual := make(chan error, 1)
				go func() {
					_, _, _, err := rt.selectRequestedNode("builtin", core.ProxyGroupName, "A")
					manual <- err
				}()
				select {
				case err := <-manual:
					if err != nil {
						t.Fatal(err)
					}
				case <-time.After(2 * time.Second):
					t.Fatal("manual selection blocked behind candidate probe")
				}
				writes = 1
			case "epoch":
				rt.routingEpoch.Add(1)
			case "url":
				if err := configstore.UpdateConfig(func(c *configstore.AppConfig) error {
					c.DelayTestURL = "https://changed.invalid/check"
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			}
			unblock()
			<-done
			if c.put.Load() != writes || c.useB.Load() || len(rt.selectionLog.history) != 0 {
				t.Fatalf("stale result committed after %s change", change)
			}
		})
	}
}

func TestIndependentSelectionSchedules(t *testing.T) {
	useTempConfig(t)
	const daily = core.ProxyGroupName
	const ai = mihomo.AIGroupName
	var mu sync.Mutex
	active := map[string]string{daily: "Slow", ai: "Slow"}
	probes := map[string]int{}
	switches := map[string]int{}
	failDaily := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.URL.Path == "/proxies":
			proxies := map[string]any{"Slow": map[string]any{"name": "Slow", "type": "Vless"}, "Fast": map[string]any{"name": "Fast", "type": "Vless"}}
			for group, now := range active {
				proxies[group] = map[string]any{"type": "Selector", "name": group, "now": now, "all": []string{"Slow", "Fast"}}
			}
			json.NewEncoder(w).Encode(map[string]any{"proxies": proxies})
		case strings.HasPrefix(r.URL.Path, "/group/"):
			group := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/group/"), "/delay")
			probes[group]++
			results := map[string]int{"Slow": 900, "Fast": 30}
			if failDaily && group == daily {
				delete(results, "Fast")
			}
			json.NewEncoder(w).Encode(results)
		case strings.HasSuffix(r.URL.Path, "/delay"):
			name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/proxies/"), "/delay")
			delay := map[string]int{"Slow": 900, "Fast": 30}[name]
			if failDaily && name == "Fast" {
				delay = 0
			}
			json.NewEncoder(w).Encode(map[string]int{"delay": delay})
		case r.Method == "PUT":
			group := strings.TrimPrefix(r.URL.Path, "/proxies/")
			var req struct{ Name string }
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
				return
			}
			active[group] = req.Name
			switches[group]++
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	rt := &appRuntime{core: &fakeCore{running: true, mode: core.ModeRule, ports: core.Ports{Controller: mustPort(t, srv.URL)}},
		detect: func() detector.SystemSnapshot {
			return detector.SystemSnapshot{ActiveClient: detector.ProxyClientInfo{ID: "builtin", Running: true, ExternalController: srv.URL}}
		}}
	save := func(s string) {
		t.Helper()
		if rec := postJSON(handleSaveConfig, s); rec.Code != 200 {
			t.Fatal(rec.Body.String())
		}
	}
	save(`{"autoOptimizeNode":false,"dailyRouting":{"delayMinutes":1,"optimizeMinutes":2,"retrySeconds":7,"minGain":0},"aiRouting":{"delayMinutes":3,"optimizeMinutes":1}}`)
	var d, a selectionSchedule
	start := time.Unix(1000, 0)
	tick := func(seconds int) {
		t.Helper()
		now := func() time.Time { return start.Add(time.Duration(seconds) * time.Second) }
		cfg := mustAppConfig(t)
		rt.runSelection(t.Context(), daily, &d, cfg, now)
		rt.runSelection(t.Context(), ai, &a, cfg, now)
	}
	check := func(pd, pa, sd, sa int) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if probes[daily] != pd || probes[ai] != pa || switches[daily] != sd || switches[ai] != sa {
			t.Fatalf("probes=%v switches=%v, want %d %d %d %d", probes, switches, pd, pa, sd, sa)
		}
	}
	tick(0)
	check(1, 1, 1, 0)
	tick(59)
	check(1, 1, 1, 0)
	tick(60)
	check(2, 1, 1, 0)
	save(`{"autoOptimizeNode":true}`)
	tick(61)
	check(2, 1, 1, 1) // Reuses the dedicated probe, independent of daily cooldown.
	mu.Lock()
	failDaily = true
	mu.Unlock()
	tick(120)
	check(3, 1, 1, 1)
	tick(126)
	check(3, 1, 1, 1)
	tick(127)
	check(4, 1, 2, 1) // Current failed twice. Failover bypasses cooldown.
	if _, _, _, err := rt.selectRequestedNode("builtin", ai, "Slow"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := rt.selectRequestedNode("builtin", daily, "Fast"); err != nil {
		t.Fatal(err)
	}
	tick(200)
	tick(260)
	check(6, 2, 3, 2) // Manual choices on both channels remain untouched.
	mu.Lock()
	failDaily = false // Fast must also pass the dedicated channel's live recheck.
	mu.Unlock()
	save(`{"aiRouting":{"respectManual":false,"cooldownMinutes":0,"minGain":0}}`)
	tick(261)
	check(6, 2, 3, 3)
	cfg := mustAppConfig(t)
	if cfg.DailyManualNode != "Fast" || cfg.NodeSelectionMode != "auto" {
		t.Fatal("channel locks not isolated")
	}

	// Both automatic workers can finish a scan on the same tick. Serializing
	// the two writes must not drop a result or repeat either group scan.
	cfg.SetManualNode(true, "")
	cfg.DailyRouting.CooldownMinutes = 0
	if err := configstore.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	active[daily], active[ai] = "Slow", "Slow"
	mu.Unlock()
	var workers sync.WaitGroup
	for _, group := range []string{daily, ai} {
		workers.Go(func() {
			rt.runSelection(t.Context(), group, &selectionSchedule{}, cfg, time.Now)
		})
	}
	workers.Wait()
	check(7, 3, 4, 4)
}
