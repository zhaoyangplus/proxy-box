package web

import (
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const testAdminPassword = "server-only-test-password"

func testAdmin(t *testing.T) *ServerHandler {
	t.Helper()
	origin, _ := url.Parse("https://box.example")
	handler, err := NewServerHandler(origin, sha256.Sum256([]byte(testAdminPassword)), http.NewServeMux())
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

func adminRequest(s *ServerHandler, method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, s.origin.String()+path, strings.NewReader(body))
	req.Header.Set("Origin", s.origin.String())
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

func adminLogin(t *testing.T, s *ServerHandler) *http.Cookie {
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

func TestServerSessionExpiry(t *testing.T) {
	s := testAdmin(t)
	first, other := adminLogin(t, s), adminLogin(t, s)
	ctx := s.sessions[first.Value].ctx
	if rec := adminRequest(s, "POST", "/logout", "", first); rec.Code != 204 || rec.Result().Cookies()[0].MaxAge >= 0 || ctx.Err() == nil {
		t.Fatal("session not revoked")
	}
	s.sessions[other.Value].cancel()
	if adminRequest(s, "GET", "/api/version", "", other).Code != 401 {
		t.Fatal("expired session accepted")
	}
}

func TestServerRejectsCrossOriginAndLimitsAttempts(t *testing.T) {
	s := testAdmin(t)
	for _, origin := range []string{"", "null", "https://elsewhere.example"} {
		req := httptest.NewRequest("POST", "https://box.example/login", nil)
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		if rec.Code != 403 {
			t.Errorf("origin %q: %d", origin, rec.Code)
		}
	}
	req := httptest.NewRequest("GET", "https://elsewhere.example/login", nil)
	req.Header.Set("X-Forwarded-Host", "box.example")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatal("untrusted host accepted")
	}
	for i := 0; i < 10; i++ {
		adminRequest(s, "POST", "/login", "password=wrong", nil)
	}
	if rec := adminRequest(s, "POST", "/login", "password=wrong", nil); rec.Code != 429 {
		t.Fatal(rec.Code)
	}
	s.window = time.Now().Add(-2 * time.Minute)
	c := adminLogin(t, s)
	s.sessions[c.Value].cancel()
}
