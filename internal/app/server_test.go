package app

import (
	"context"
	"crypto/sha256"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/updater"
	"proxy-box/internal/web"
)

const testAdminPassword = "server-only-test-password"

func TestBrowserOrigin(t *testing.T) {
	for _, tc := range []struct {
		options serverOptions
		want    string
	}{
		{serverOptions{listen: "127.0.0.1:8787"}, "http://127.0.0.1:8787"},
		{serverOptions{listen: "[::1]:8787"}, "http://[::1]:8787"},
		{serverOptions{listen: "127.0.0.1:8787", origin: "https://Box.example:443/"}, "https://box.example"},
		{serverOptions{listen: "0.0.0.0:8787", origin: "https://box.example:8787", cert: "cert", key: "key"}, "https://box.example:8787"},
		{serverOptions{listen: "192.0.2.1:443", cert: "cert", key: "key"}, "https://192.0.2.1"},
		{serverOptions{listen: "127.0.0.1:0"}, ""},
		{serverOptions{listen: "0.0.0.0:8787", origin: "https://box.example"}, ""},
		{serverOptions{listen: "[::]:8787", cert: "cert", key: "key"}, ""},
		{serverOptions{listen: "127.0.0.1:8787", cert: "cert"}, ""},
		{serverOptions{listen: "127.0.0.1:8787", origin: "https://box.example/path"}, ""},
		{serverOptions{listen: "127.0.0.1:8787", origin: "http://box.example"}, ""},
	} {
		origin, err := tc.options.browserOrigin()
		if tc.want == "" {
			if err == nil {
				t.Errorf("accepted %+v", tc.options)
			}
			continue
		}
		if err != nil || origin.String() != tc.want {
			t.Errorf("%+v => %v %v", tc.options, origin, err)
		}
	}
}

func TestServerPassword(t *testing.T) {
	useTempConfig(t)
	dir, err := configstore.BaseDir()
	if err != nil {
		t.Fatal(err)
	}
	first, err := serverPassword("")
	if err != nil {
		t.Fatal(err)
	}
	again, err := serverPassword("")
	if err != nil || first != again {
		t.Fatal("password changed across restarts")
	}
	file := filepath.Join(dir, "server-password")
	if runtime.GOOS != "windows" {
		if err := os.Chmod(file, 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := serverPassword(file); err == nil {
			t.Error("accepted public password file")
		}
		if err := os.Chmod(file, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(file, []byte("short"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := serverPassword(file); err == nil {
		t.Error("accepted weak password")
	}
}

func testAdmin(t *testing.T) http.Handler {
	t.Helper()
	useTempConfig(t)
	origin, _ := url.Parse("https://box.example")
	hub := newSSEHub()
	rt := &appRuntime{serverMode: true, hub: hub, core: &fakeCore{}, coreDir: t.TempDir()}
	mux := newWebMux(hub, rt, updater.New("v1.2.3"), nil, nil)
	handler, err := web.NewServerHandler(origin, sha256.Sum256([]byte(testAdminPassword)), mux)
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

func adminRequest(s http.Handler, method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "https://box.example"+path, strings.NewReader(body))
	req.Header.Set("Origin", "https://box.example")
	req.Header.Set("Content-Type", "application/json")
	if path == "/login" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func adminLogin(t *testing.T, s http.Handler) *http.Cookie {
	t.Helper()
	rec := adminRequest(s, "POST", "/login", "password="+testAdminPassword, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != "/" {
		t.Fatal(rec.Code)
	}
	cookie := rec.Result().Cookies()[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode || cookie.MaxAge != 43200 || cookie.Value == testAdminPassword {
		t.Fatal("unsafe cookie")
	}
	return cookie
}

func TestServerAuthAndRoutes(t *testing.T) {
	s := testAdmin(t)
	for _, path := range []string{"/api/version", "/api/subs", "/api/events", "/app.js", "/api/core/status"} {
		if rec := adminRequest(s, "GET", path, "", nil); rec.Code != 401 {
			t.Fatalf("%s returned %d", path, rec.Code)
		}
	}
	if rec := adminRequest(s, "GET", "/?t="+testAdminPassword, "", nil); rec.Header().Get("Location") != "/login" || len(rec.Result().Cookies()) != 0 {
		t.Fatal("unexpected bootstrap login")
	}
	if rec := adminRequest(s, "POST", "/login", "password=wrong", nil); rec.Code != 401 || !strings.Contains(rec.Body.String(), "管理密码不正确") {
		t.Fatal("invalid password")
	}
	first := adminLogin(t, s)
	other := adminLogin(t, s)
	if rec := adminRequest(s, "GET", "/", "", first); rec.Code != 200 || !strings.Contains(rec.Body.String(), `data-server="true"`) {
		t.Fatal("server shell")
	}
	for _, path := range []string{"/api/version", "/api/subs", "/api/core/status", "/api/routes/sites", "/app.js", "/appearance.js"} {
		if rec := adminRequest(s, "GET", path, "", first); rec.Code != 200 {
			t.Errorf("%s returned %d", path, rec.Code)
		}
	}
	for _, path := range []string{"/api/launch", "/api/sysproxy/set", "/api/core/import-binary", "/api/tun/service/install", "/api/update/apply", "/api/open-path", "/api/apps/browse", "/api/shortcut", "/api/tools/toggle"} {
		if rec := adminRequest(s, "POST", path, "{}", first); rec.Code != 403 {
			t.Errorf("desktop route %s: %d", path, rec.Code)
		}
	}
	for _, body := range []string{`{"managedApps":{"cursor":true}}`, `{"syncUserEnv":true}`, `{"customCursorExe":"test"}`} {
		if rec := adminRequest(s, "POST", "/api/save-config", body, first); rec.Code != 403 {
			t.Fatal(rec.Code)
		}
	}
	if rec := adminRequest(s, "POST", "/api/save-config", `{"autoOptimizeDaily":false,"speedTestMaxMB":25}`, first); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	cfg, err := configstore.LoadConfig()
	if err != nil || cfg.AutoOptimizeDaily == nil || *cfg.AutoOptimizeDaily || cfg.SpeedTestMaxMB != 25 {
		t.Fatal("server settings not saved")
	}

	if rec := adminRequest(s, "POST", "/logout", "", first); rec.Code != 204 || rec.Result().Cookies()[0].MaxAge >= 0 {
		t.Fatal("session not revoked")
	}
	if adminRequest(s, "GET", "/api/version", "", first).Code != 401 || adminRequest(s, "GET", "/api/version", "", other).Code != 200 {
		t.Fatal("logout isolation")
	}
}

func TestServerLogoutStopsEvents(t *testing.T) {
	s := testAdmin(t)
	cookie := adminLogin(t, s)
	srv := httptest.NewServer(s)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/events", nil)
	req.Host = "box.example"
	req.AddCookie(cookie)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatal(resp.Status)
	}
	adminRequest(s, "POST", "/logout", "", cookie)
	data, err := io.ReadAll(resp.Body)
	if err != nil || !strings.Contains(string(data), "connected") {
		t.Fatalf("events: %v", err)
	}
}
