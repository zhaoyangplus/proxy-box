package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"proxy-box/internal/brand"
	"proxy-box/internal/platform"
	"proxy-box/internal/updater"
)

func TestHandleVersionIncludesPlatform(t *testing.T) {
	const appVersion = "v9.8.7"
	u := updater.New(appVersion)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/version", nil)
	handleVersion(u).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}

	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["version"] != appVersion {
		t.Fatalf("version %#v", body["version"])
	}
	if body["appName"] != brand.Current().AppName {
		t.Fatalf("appName %#v", body["appName"])
	}
	wantRepo, wantReleases := u.RepoURL(), u.ReleasesURL()
	if brand.Current().DisableUpdate {
		wantRepo, wantReleases = "", ""
	}
	if body["repoUrl"] != wantRepo || body["releasesUrl"] != wantReleases {
		t.Fatalf("urls %#v", body)
	}
	raw, ok := body["platform"].(map[string]any)
	if !ok {
		t.Fatalf("platform %#v", body["platform"])
	}
	want := platform.Current()
	if raw["os"] != want.OS || raw["arch"] != want.Arch || raw["shell"] != want.Shell {
		t.Fatalf("platform %#v want %+v", raw, want)
	}
	caps, ok := raw["capabilities"].(map[string]any)
	if !ok {
		t.Fatalf("capabilities %#v", raw["capabilities"])
	}
	checks := map[string]bool{
		"sysproxy":   want.Caps.Sysproxy,
		"tray":       want.Caps.Tray,
		"shortcut":   want.Caps.Shortcut,
		"selfUpdate": want.Caps.SelfUpdate,
	}
	if len(caps) != len(checks) {
		t.Fatalf("capabilities %#v", caps)
	}
	for key, value := range checks {
		got, exists := caps[key]
		if !exists || got != value {
			t.Fatalf("capability %s = %#v want %v", key, got, value)
		}
	}
}
