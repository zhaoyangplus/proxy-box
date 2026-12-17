package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
)

func TestAppRoutesAndTunAPI(t *testing.T) {
	useTempConfig(t)
	rt := &appRuntime{core: &fakeCore{running: true, mode: core.ModeRule}}
	rec := postJSON(rt.handleAppRoutes, `{"id":"windsurf","name":"Windsurf","exeName":"Windsurf.exe","appRoot":"C:\\Program Files\\Windsurf","matchMode":"dir","policy":"dedicated","enabled":true}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":"windsurf"`) {
		t.Fatalf("save %d %s", rec.Code, rec.Body.String())
	}
	if rt.core.(*fakeCore).reloads != 1 {
		t.Fatalf("reloads %d", rt.core.(*fakeCore).reloads)
	}
	rec = postJSON(rt.handleAppRoutes, `{"id":"Bad ID","policy":"nope"}`)
	cfg, err := configstore.LoadConfig()
	if err != nil || len(cfg.AppRoutes) != 1 || cfg.AppRoutes[0].Policy != "dedicated" {
		t.Fatalf("cfg %+v %v body %s", cfg.AppRoutes, err, rec.Body.String())
	}
	req := httptest.NewRequest(http.MethodDelete, "/api/apps/routes", strings.NewReader(`{"id":"windsurf"}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	rt.handleAppRoutes(rec, req)
	cfg, _ = configstore.LoadConfig()
	if len(cfg.AppRoutes) != 0 {
		t.Fatalf("left %+v", cfg.AppRoutes)
	}

	if err := configstore.UpdateCoreSettings(func(s *configstore.CoreSettings) error {
		s.Enabled = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	rt.ensureBinary = func(context.Context, string, []string, core.ProgressFunc) (string, error) {
		return "mihomo", nil
	}
	rt.core = &fakeCore{running: true, startErr: core.ErrTunServiceNotReady}
	rec = postJSON(rt.handleTunSet, `{"enabled":true,"stack":"gvisor"}`)
	if rec.Code == http.StatusOK {
		t.Fatalf("tun set should fail: %s", rec.Body.String())
	}
	settings, err := configstore.LoadCoreSettings()
	if err != nil || settings.TunEnabled {
		t.Fatalf("rolled back %+v %v", settings, err)
	}
}

func TestProxyOnlyAppPartialEnableCannotBypassModeCheck(t *testing.T) {
	useTempConfig(t)
	fc := &fakeCore{running: true, mode: core.ModeRule}
	a := &appRuntime{core: fc}
	for _, body := range []string{
		`{"id":"edit","exeName":"Editor.exe","matchMode":"name","policy":"proxy-only","enabled":true}`,
		`{"id":"edit","enabled":false}`,
	} {
		if rec := postJSON(a.handleAppRoutes, body); rec.Code != 200 {
			t.Fatal(rec.Body.String())
		}
	}
	if rec := postJSON(a.handleCoreMode, `{"mode":"direct"}`); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	reloads := fc.reloads
	if rec := postJSON(a.handleAppRoutes, `{"id":"edit","enabled":true}`); rec.Code == 200 || !strings.Contains(rec.Body.String(), core.ErrProxyOnlyRequiresRule.Error()) {
		t.Fatalf("partial update enabled protected app in direct: %d %s", rec.Code, rec.Body.String())
	}
	if cfg := mustAppConfig(t); cfg.AppRoutes[0].Enabled || fc.reloads != reloads {
		t.Fatalf("rejected partial update changed protection: %+v", cfg.AppRoutes)
	}
}

func TestLegacySharedFolderUsesNameOnly(t *testing.T) {
	got := configstore.NormalizeAppRoutes([]configstore.AppRouteRule{
		{ID: "legacy", MatchMode: "dir", AppRoot: `C:\Users\review`, ExeName: "Editor.exe", Policy: "dedicated", Enabled: true},
		{ID: "no_exe", MatchMode: "dir", AppRoot: `C:\Users\review\AppData\Local`, Policy: "direct", Enabled: true},
	})
	if len(got) != 1 || got[0].ID != "legacy" || got[0].MatchMode != "name" || got[0].AppRoot != "" || got[0].ExeName != "Editor.exe" || !got[0].Enabled {
		t.Fatalf("unsafe legacy rules: %+v", got)
	}
}

func TestCanceledTunChangeRestoresCoreUnlessStopped(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Run(map[bool]string{false: "disconnect", true: "stop"}[stop], func(t *testing.T) {
			useTempConfig(t)
			if err := configstore.UpdateCoreSettings(func(s *configstore.CoreSettings) error {
				s.Enabled = true
				s.TunEnabled = false
				s.TunStack = "system"
				s.BypassCN = false
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			fc := &fakeCore{running: true}
			calls := 0
			stopped := make(chan error, 1)
			rt := &appRuntime{core: fc, serverMode: true, tunReady: func() bool { return true }, proxyURLs: func() []string { return nil }}
			rt.ensureBinary = func(start context.Context, _ string, _ []string, _ core.ProgressFunc) (string, error) {
				calls++
				if calls == 1 {
					if stop {
						go func() { stopped <- rt.stopCore(true) }()
						select {
						case <-start.Done():
						case <-time.After(3 * time.Second):
							t.Fatal("stop did not cancel startup")
						}
					} else {
						cancel()
					}
				}
				return "mihomo", start.Err()
			}
			err := rt.applyTun(ctx, true, "gvisor")
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("change: %v", err)
			}
			if stop {
				if err := <-stopped; err != nil {
					t.Fatal(err)
				}
			}
			settings, err := configstore.LoadCoreSettings()
			if err != nil || settings.TunEnabled || settings.TunStack != "system" || fc.running == stop || settings.Enabled == stop || stop && calls != 1 || !stop && calls != 2 {
				t.Fatalf("calls=%d running=%v enabled=%v tun=%v stack=%s err=%v", calls, fc.running, settings.Enabled, settings.TunEnabled, settings.TunStack, err)
			}
		})
	}
}

func TestNormalizeAppRoutes(t *testing.T) {
	got := configstore.NormalizeAppRoutes([]configstore.AppRouteRule{
		{ID: "Windsurf", Policy: "dedicated", MatchMode: "", Enabled: true},
		{ID: "windsurf", Policy: "proxy", MatchMode: "dir"},
		{ID: "../x", Policy: "direct"},
		{ID: "ok", Policy: "nope"},
		{ID: "direct_app", Policy: "direct", MatchMode: "name", ExeName: "A.exe"},
	})
	if len(got) != 2 || got[0].ID != "windsurf" || got[0].MatchMode != "dir" || got[1].ID != "direct_app" {
		t.Fatalf("%+v", got)
	}
}

func TestTunStatusUsesLiveCoreInsteadOfPreference(t *testing.T) {
	useTempConfig(t)
	if err := configstore.UpdateCoreSettings(func(s *configstore.CoreSettings) error { s.TunEnabled = true; return nil }); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		body          string
		known, active bool
	}{
		{`{"tun":{"enable":false}}`, true, false},
		{`{"tun":{"enable":true}}`, true, true},
		{`{}`, false, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/configs" {
				t.Error(r.URL.Path)
			}
			w.Write([]byte(tc.body))
		}))
		rt := &appRuntime{coreDir: t.TempDir(), core: &fakeCore{running: true, ports: core.Ports{Controller: mustPort(t, srv.URL)}}}
		got := rt.tunStatus()
		srv.Close()
		if got["activeKnown"] != tc.known || got["active"] != tc.active || got["enabled"] != true {
			t.Fatalf("status %+v", got)
		}
	}
}

func TestManualRouteNameAndReloadRollback(t *testing.T) {
	useTempConfig(t)
	fc := &fakeCore{running: true}
	rt := &appRuntime{core: fc}
	path := "/usr/local/bin/sample"
	if runtime.GOOS == "windows" {
		path = "C:/Users/me/Downloads/sample.exe"
	}
	req, _ := json.Marshal(map[string]any{"exeName": path, "policy": "dedicated", "enabled": true})
	rec := postJSON(rt.handleAppRoutes, string(req))
	if rec.Code != 200 || len(fc.last.AppRoutes) != 1 {
		t.Fatal(rec.Body.String())
	}
	route := fc.last.AppRoutes[0]
	if route.MatchMode != "name" || route.ExeName != filepath.Base(path) {
		t.Fatalf("route %+v", route)
	}
	body, err := core.Render(fc.last, nil)
	if err != nil || !strings.Contains(body, "PROCESS-NAME,"+filepath.Base(path)+",") {
		t.Fatalf("render %v %s", err, body)
	}
	fc.failReloads = 1
	rec = postJSON(rt.handleAppRoutes, `{"id":"`+route.ID+`","policy":"direct","enabled":true}`)
	cfg := mustAppConfig(t)
	if rec.Code == 200 || len(cfg.AppRoutes) != 1 || cfg.AppRoutes[0].Policy != "dedicated" {
		t.Fatalf("status %d routes %+v", rec.Code, cfg.AppRoutes)
	}
}

func TestTunUninstallRestartFailureRestoresProxies(t *testing.T) {
	useTempConfig(t)
	if err := configstore.UpdateCoreSettings(func(s *configstore.CoreSettings) error {
		s.Enabled = true
		s.TunEnabled = true
		s.SystemProxy = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var calls []string
	f := &fakeCore{log: &calls, running: true, startErr: errors.New("restart failed")}
	rt := &appRuntime{core: f,
		restore:      func() error { calls = append(calls, "proxy"); return nil },
		restoreApps:  func() error { calls = append(calls, "apps"); return nil },
		uninstallTun: func() error { calls = append(calls, "uninstall"); return nil },
		proxyURLs:    func() []string { return nil },
		ensureBinary: func(context.Context, string, []string, core.ProgressFunc) (string, error) { return "fake", nil },
	}
	rec := postJSON(rt.handleTunUninstall, "{}")
	settings, err := configstore.LoadCoreSettings()
	if err != nil || settings.TunEnabled || f.running || rec.Code == 200 || !strings.Contains(rec.Body.String(), "重启失败") || strings.Join(calls, ",") != "proxy,apps,stop,uninstall" {
		t.Fatalf("status=%d %s calls=%v running=%v tun=%v err=%v", rec.Code, rec.Body.String(), calls, f.running, settings.TunEnabled, err)
	}
}
