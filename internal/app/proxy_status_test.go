package app

import (
	"encoding/json"
	"strings"
	"testing"

	"proxy-box/internal/core"
	"proxy-box/internal/sysproxy"
	"proxy-box/internal/tray"
)

func TestProxyStatusReportsDriftWithoutChangingPreferences(t *testing.T) {
	useTempConfig(t)
	const port = 33456
	observed := sysproxy.Active
	reads, sets, restores := 0, 0, 0
	fc := &fakeCore{running: true, ports: core.Ports{Mixed: port}}
	rt := &appRuntime{
		core: fc,
		proxyStatus: func(actual int) sysproxy.Status {
			if actual != port {
				t.Fatalf("checked stale port %d", actual)
			}
			reads++
			return observed
		},
		setProxy: func(_ string, actual int, _ string) error {
			if actual != port {
				t.Fatalf("set stale port %d", actual)
			}
			sets++
			return nil
		},
		restore: func() error { restores++; return nil },
	}
	checkSkipped := func() {
		t.Helper()
		before := reads
		rec := postJSON(rt.handleCoreStatus, "")
		if reads != before || strings.Contains(rec.Body.String(), "systemProxyStatus") || !strings.Contains(rec.Body.String(), `"systemProxyActive":false`) {
			t.Fatalf("unexpected proxy lookup or status %s", rec.Body.String())
		}
	}
	checkSkipped()
	if _, err := rt.applySystemProxy(true); err != nil {
		t.Fatal(err)
	}
	for _, state := range []sysproxy.Status{sysproxy.Active, sysproxy.Other, sysproxy.Disabled, sysproxy.Unknown} {
		observed = state
		rec := postJSON(rt.handleCoreStatus, "")
		var body coreStatusResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		wantOn := state == sysproxy.Active || state == sysproxy.Unknown
		if body.SystemProxyActive != wantOn || body.SystemProxyStatus != state || !body.Settings.SystemProxy {
			t.Fatalf("expected %s, got %s", state, rec.Body.String())
		}
		item, ok := findTrayItem(buildTrayMenu(rt.loadTrayMenuState()), tray.MenuSysProxy)
		if !ok || item.Checked != wantOn || (item.Arg == "1") == wantOn || !wantOn && !strings.Contains(item.Label, "重新启用") {
			t.Fatalf("unexpected tray for %s: %+v", state, item)
		}
	}
	fc.running = false
	checkSkipped()
	fc.running = true
	rt.serverMode = true
	checkSkipped()
	rt.serverMode = false
	if sets != 1 || restores != 0 || !rt.proxyActive.Load() {
		t.Fatal("observation changed proxy ownership")
	}
	observed = sysproxy.Other
	if _, err := rt.applySystemProxy(false); err != nil || restores != 1 {
		t.Fatalf("cancel management: %v, restores=%d", err, restores)
	}
	checkSkipped()
}
