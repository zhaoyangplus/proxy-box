package app

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"proxy-box/internal/configstore"
)

func useTempConfig(t *testing.T) {
	t.Helper()
	configstore.SetBaseDir(t.TempDir())
	t.Cleanup(func() { configstore.SetBaseDir("") })
}

func testAppRuntime(t *testing.T) *appRuntime {
	t.Helper()
	base := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "XDG_DATA_HOME", "LOCALAPPDATA"} {
		t.Setenv(key, base)
	}
	rt, err := newAppRuntime(nil)
	if err != nil {
		t.Fatal(err)
	}
	return rt
}

func mustAppConfig(t *testing.T) configstore.AppConfig {
	t.Helper()
	cfg, err := configstore.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func postJSON(h http.HandlerFunc, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(body))
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func mustPort(t *testing.T, raw string) int {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func configstoreSecret(t *testing.T) string {
	t.Helper()
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	return settings.Secret
}

func containsStr(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
