package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"proxy-box/internal/brand"
	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/diagnostics"
)

func TestBackgroundNetworkDefaultsAndPartialEdits(t *testing.T) {
	useTempConfig(t)
	on := !brand.Stealth()
	if got := backgroundNetworkPermissions(); got.SubscriptionRefresh != on || got.GeoDownload != on || got.HealthChecks != on {
		t.Fatalf("defaults: %+v", got)
	}
	if rec := postJSON(handleSaveConfig, `{"backgroundNetwork":{"subscriptionRefresh":true,"geoDownload":false,"healthChecks":false}}`); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	if rec := postJSON(handleSaveConfig, `{"backgroundNetwork":{"geoDownload":true}}`); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	want := configstore.BackgroundNetworkPolicy{SubscriptionRefresh: true, GeoDownload: true}
	for _, body := range []string{`{"backgroundNetwork":null}`, `{"backgroundNetwork":{"healthChecks":null}}`, `{"backgroundNetwork":{"healthChecks":"true"}}`, `{"backgroundNetwork":{"extra":true}}`} {
		if rec := postJSON(handleSaveConfig, body); rec.Code == 200 {
			t.Fatalf("accepted %s", body)
		}
	}
	if got := backgroundNetworkPermissions(); got != want {
		t.Fatalf("unrelated grants lost or invalid grants saved: %+v", got)
	}
	dir, err := configstore.BaseDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := backgroundNetworkPermissions(); got != (configstore.BackgroundNetworkPolicy{}) {
		t.Fatalf("corrupt settings reused a grant: %+v", got)
	}
}

func TestBackgroundPolicyBlocksScheduledActionsButAllowsExplicitDiagnostics(t *testing.T) {
	rt, fc := newGeoRuntime(t)
	if rec := postJSON(handleSaveConfig, `{"backgroundNetwork":{"subscriptionRefresh":false,"geoDownload":false,"healthChecks":false}}`); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	if err := configstore.UpdateCoreSettings(func(s *configstore.CoreSettings) error { s.BypassCN = true; return nil }); err != nil {
		t.Fatal(err)
	}
	rt.kickGeoDownload()
	if _, busy, cause := rt.geoView(); busy || cause != "" {
		t.Fatalf("unapproved Geo refresh started: %v %q", busy, cause)
	}
	s := startSubScheduler(rt)
	s.Stop() // Drive the ticks without the timer.
	s.load = func() ([]configstore.Subscription, error) {
		return []configstore.Subscription{{ID: "one", Enabled: true, UpdateIntervalMin: 1}}, nil
	}
	refreshes := 0
	s.update = func(context.Context, configstore.Subscription) (configstore.Subscription, error) {
		refreshes++
		return configstore.Subscription{}, nil
	}
	s.RunOnce(t.Context())
	if refreshes != 0 {
		t.Fatal("unapproved subscription refresh ran")
	}
	if rec := postJSON(handleSaveConfig, `{"backgroundNetwork":{"subscriptionRefresh":true}}`); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	s.RunOnce(t.Context())
	if refreshes != 1 {
		t.Fatalf("authorized refreshes = %d", refreshes)
	}
	var controllerCalls atomic.Int32
	controller := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		controllerCalls.Add(1)
		http.Error(w, "test controller", http.StatusNotFound)
	}))
	defer controller.Close()
	fc.ports.Controller = mustPort(t, controller.URL)
	var state selectionSchedule
	rt.runSelection(t.Context(), core.ProxyGroupName, &state, mustAppConfig(t), time.Now)
	if controllerCalls.Load() != 0 {
		t.Fatal("unapproved health probe reached the controller")
	}
	diagnosticsCalls := 0
	rt.runDiag = func(string, string, int) diagnostics.DiagnosticReport {
		diagnosticsCalls++
		return diagnostics.DiagnosticReport{}
	}
	if rec := callDiag(rt.handleDiagnostics, http.MethodPost, "/api/diagnostics", `{"channel":"daily"}`); rec.Code != http.StatusForbidden || diagnosticsCalls != 0 {
		t.Fatalf("background diagnostics: %d / %d", rec.Code, diagnosticsCalls)
	}
	if rec := callDiag(rt.handleDiagnostics, http.MethodPost, "/api/diagnostics", `{"channel":"daily","userInitiated":true}`); rec.Code != http.StatusOK || diagnosticsCalls != 1 {
		t.Fatalf("explicit diagnostics: %d / %d", rec.Code, diagnosticsCalls)
	}
}
