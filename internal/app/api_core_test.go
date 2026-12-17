package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"proxy-box/internal/clashscript"
	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/detector"
)

func TestResponsesOmitSecret(t *testing.T) {
	useTempConfig(t)
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	secret := settings.Secret
	if secret == "" {
		t.Fatal("empty secret")
	}
	status, err := (&appRuntime{core: &fakeCore{running: true, mode: core.ModeRule}}).coreStatusResponse()
	if err != nil {
		t.Fatal(err)
	}
	sub := configstore.Subscription{ID: "abc", Name: "local", URL: "http://127.0.0.1/sub", Enabled: true}
	snap := detector.SystemSnapshot{
		ActiveClient: detector.ProxyClientInfo{ID: "builtin", Name: "内置内核", Secret: secret},
	}
	values := []any{
		status,
		subsResponse{Subscriptions: []configstore.Subscription{sub}},
		subResponse{OK: true, Subscription: sub},
		modeResponse{OK: true, Mode: "global", Global: "alpha"},
		sysproxyResponse{OK: true, SystemProxy: false},
		importResponse{OK: true, Path: `D:\core\mihomo.exe`},
		browseResponse{},
		nodeDelayResponse{OK: true, NodeName: "US01", DelayMs: 42, Tested: true},
		subsUpdateResponse{
			subsResponse: subsResponse{Subscriptions: []configstore.Subscription{sub}},
			Results:      []subUpdateItem{{ID: "abc", OK: false, Error: "订阅下载失败"}},
		},
		snap,
		sseEvent{Type: "sync", Snapshot: &snap, Core: &coreEvent{Phase: "running", Message: "内核已启动"}},
	}
	for _, value := range values {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		if strings.Contains(text, secret) || strings.Contains(text, `"secret"`) {
			t.Fatalf("%T contains secret: %s", value, text)
		}
	}
}

func TestCoreStatusSystemProxyActiveFollowsRunningCore(t *testing.T) {
	useTempConfig(t)
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.SystemProxy = true
	if err := configstore.SaveCoreSettings(settings); err != nil {
		t.Fatal(err)
	}
	rt := &appRuntime{core: &fakeCore{}}
	rec := postJSON(rt.handleCoreStatus, "")
	var body coreStatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || body.SystemProxyActive || !body.Settings.SystemProxy {
		t.Fatalf("stopped code %d body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"systemProxyActive":false`) || !strings.Contains(rec.Body.String(), `"systemProxy":true`) {
		t.Fatalf("stopped body %s", rec.Body.String())
	}

	rt.core = &fakeCore{running: true}
	rt.setProxy = func(string, int, string) error { return nil }
	rt.restore = func() error { return nil }
	if _, err := rt.applySystemProxy(true); err != nil {
		t.Fatal(err)
	}
	rec = postJSON(rt.handleCoreStatus, "")
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.SystemProxyActive || !body.Settings.SystemProxy {
		t.Fatalf("running body %s", rec.Body.String())
	}

	if _, err := rt.applySystemProxy(false); err != nil {
		t.Fatal(err)
	}
	rec = postJSON(rt.handleCoreStatus, "")
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.SystemProxyActive || body.Settings.SystemProxy {
		t.Fatalf("preference off body %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), configstoreSecret(t)) || strings.Contains(rec.Body.String(), `"secret"`) {
		t.Fatalf("secret in status %s", rec.Body.String())
	}
}

func TestSysproxyEnableRejectedWhenCoreStopped(t *testing.T) {
	called := false
	rt := &appRuntime{
		core: &fakeCore{},
		setProxy: func(string, int, string) error {
			called = true
			return nil
		},
		restore: func() error {
			t.Fatal("restore ran")
			return nil
		},
	}
	rec := postJSON(rt.handleSysproxySet, `{"enable":true}`)
	if rec.Code == http.StatusOK || called {
		t.Fatalf("code %d called %v body %s", rec.Code, called, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "内核未运行") {
		t.Fatalf("body %s", rec.Body.String())
	}
}

func TestCoreStopClearsEnabledAndKeepsOrder(t *testing.T) {
	useTempConfig(t)
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.Enabled = true
	settings.SystemProxy = true
	if err := configstore.SaveCoreSettings(settings); err != nil {
		t.Fatal(err)
	}
	var log []string
	rt := &appRuntime{
		restore: func() error {
			log = append(log, "restore")
			return nil
		},
		core: &fakeCore{log: &log, running: true},
	}
	rec := postJSON(rt.handleCoreStop, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("body %s", rec.Body.String())
	}
	if strings.Join(log, ",") != "restore,stop" {
		t.Fatalf("log = %v", log)
	}
	stored, err := configstore.LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	if stored.Enabled {
		t.Fatal("enabled stayed true")
	}
	if !stored.SystemProxy {
		t.Fatal("system proxy preference was cleared")
	}
	if strings.Contains(rec.Body.String(), stored.Secret) {
		t.Fatalf("secret in stop response %s", rec.Body.String())
	}
}

func TestStartFailureTellsUserToImport(t *testing.T) {
	useTempConfig(t)
	rt := &appRuntime{
		core: &fakeCore{},
		ensureBinary: func(ctx context.Context, coreDir string, proxyURLs []string, onProgress core.ProgressFunc) (string, error) {
			return "", errors.New("download failed")
		},
		proxyURLs: func() []string { return nil },
	}
	rec := postJSON(rt.handleCoreStart, "")
	if rec.Code == http.StatusOK || !strings.Contains(rec.Body.String(), "mihomo.exe/.zip") {
		t.Fatalf("body %s", rec.Body.String())
	}
}

func TestCoreStartFailureBroadcastsError(t *testing.T) {
	useTempConfig(t)
	hub := newSSEHub()
	ch := hub.subscribe()
	defer hub.unsubscribe(ch)
	rt := &appRuntime{
		hub:  hub,
		core: &fakeCore{},
		ensureBinary: func(context.Context, string, []string, core.ProgressFunc) (string, error) {
			return "", errors.New("download failed")
		},
		proxyURLs: func() []string { return nil },
	}
	rec := postJSON(rt.handleCoreStart, "")
	if rec.Code == http.StatusOK {
		t.Fatalf("body %s", rec.Body.String())
	}
	sawError := false
	for {
		select {
		case payload := <-ch:
			var ev sseEvent
			if err := json.Unmarshal(payload, &ev); err != nil {
				t.Fatal(err)
			}
			if ev.Type == "core" && ev.Core != nil && ev.Core.Phase == "error" && containsChinese(ev.Core.Message) {
				sawError = true
			}
		default:
			if !sawError {
				t.Fatal("start failure did not broadcast an error")
			}
			return
		}
	}
}

func TestCoreStartKeepsRunningWhenFollowUpFails(t *testing.T) {
	useTempConfig(t)
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.SystemProxy = true
	if err := configstore.SaveCoreSettings(settings); err != nil {
		t.Fatal(err)
	}
	hub := newSSEHub()
	ch := hub.subscribe()
	defer hub.unsubscribe(ch)
	fc := &fakeCore{ports: core.Ports{Mixed: 27890, Controller: 27891, AIDedicated: 27892}}
	rt := &appRuntime{
		hub:  hub,
		core: fc,
		ensureBinary: func(context.Context, string, []string, core.ProgressFunc) (string, error) {
			return "mihomo.exe", nil
		},
		setProxy: func(string, int, string) error {
			return errors.New("access denied")
		},
		proxyURLs: func() []string { return nil },
	}
	rec := postJSON(rt.handleCoreStart, "")
	if rec.Code != http.StatusOK || !fc.running {
		t.Fatalf("code %d running %v body %s", rec.Code, fc.running, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"warning"`) || !strings.Contains(rec.Body.String(), "系统代理") {
		t.Fatalf("body %s", rec.Body.String())
	}
	status, err := rt.coreStatusResponse()
	if err != nil || status.SystemProxyActive || !status.Settings.SystemProxy || rt.loadTrayMenuState().SystemProxyActive {
		t.Fatalf("failed proxy reported as active: %+v %v", status, err)
	}
	var sawRunning bool
	for {
		select {
		case payload := <-ch:
			var ev sseEvent
			if err := json.Unmarshal(payload, &ev); err != nil {
				t.Fatal(err)
			}
			if ev.Core != nil && ev.Core.Phase == "running" {
				sawRunning = true
			}
			if ev.Core != nil && ev.Core.Phase == "error" {
				t.Fatalf("follow-up was broadcast as start failure: %s", ev.Core.Message)
			}
		default:
			if !sawRunning {
				t.Fatal("running was not broadcast")
			}
			return
		}
	}
}

func TestApplySystemProxyRefusesWhenCoreStopped(t *testing.T) {
	useTempConfig(t)
	called := false
	restored := false
	rt := &appRuntime{
		core: &fakeCore{},
		setProxy: func(string, int, string) error {
			called = true
			return nil
		},
		restore: func() error {
			restored = true
			return nil
		},
	}
	if _, err := rt.applySystemProxy(true); err == nil || err.Error() != "内核未运行，不能开启系统代理" || called {
		t.Fatalf("err %v called %v", err, called)
	}
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings.SystemProxy {
		t.Fatal("stopped core enabled the system proxy")
	}

	rt.core = &fakeCore{running: true, ports: core.Ports{Mixed: 27890}}
	on, err := rt.applySystemProxy(true)
	if err != nil || !on || !called {
		t.Fatalf("enable on %v err %v called %v", on, err, called)
	}
	on, err = rt.applySystemProxy(false)
	if err != nil || on || !restored {
		t.Fatalf("disable on %v err %v restored %v", on, err, restored)
	}
	settings, err = configstore.LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings.SystemProxy {
		t.Fatal("system proxy stayed on")
	}
}

func TestCoreModeAPICannotBypassSavedProxyOnlyRules(t *testing.T) {
	for _, policyKind := range []string{"site", "app"} {
		t.Run(policyKind, func(t *testing.T) {
			useTempConfig(t)
			if err := configstore.UpdateConfig(func(cfg *configstore.AppConfig) error {
				if policyKind == "site" {
					cfg.SiteRoutes = []clashscript.SiteRoute{{Enabled: true, Domain: "private.example", MatchMode: "exact", Policy: clashscript.PolicyProxyOnly}}
				} else {
					cfg.AppRoutes = []configstore.AppRouteRule{{Enabled: true, ID: "edit", ExeName: "Editor.exe", MatchMode: "name", Policy: clashscript.PolicyProxyOnly}}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			// The application must guard the persisted config even if the core
			// has not loaded those rules yet (e.g. during startup).
			fc := &fakeCore{mode: core.ModeRule}
			a := &appRuntime{core: fc}
			for _, body := range []string{`{"mode":" DIRECT "}`, `{"mode":"global"}`} {
				rec := postJSON(a.handleCoreMode, body)
				if rec.Code == http.StatusOK || !strings.Contains(rec.Body.String(), core.ErrProxyOnlyRequiresRule.Error()) {
					t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
				}
			}
			s, err := configstore.LoadCoreSettings()
			if err != nil || s.Mode != core.ModeRule || len(fc.modes) != 0 {
				t.Fatalf("blocked switches affected core/disk: %+v %v modes=%v", viewSettings(s), err, fc.modes)
			}
		})
	}
}
