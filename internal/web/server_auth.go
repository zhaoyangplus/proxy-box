package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"proxy-box/internal/brand"
	"proxy-box/ui"
)

//go:embed server_login.html
var loginPage string
var loginForm = template.Must(template.New("login").Parse(loginPage))

const sessionLifetime = 12 * time.Hour

type adminSession struct {
	ctx    context.Context
	cancel context.CancelFunc
}

// ServerHandler authenticates remote requests and manages their sessions.
type ServerHandler struct {
	origin   *url.URL
	password [32]byte
	mux      *http.ServeMux
	index    []byte
	cookie   string
	mu       sync.Mutex
	sessions map[string]adminSession
	failures int
	window   time.Time
}

// NewServerHandler wraps the API mux with origin and session checks.
func NewServerHandler(origin *url.URL, password [32]byte, mux *http.ServeMux) (*ServerHandler, error) {
	index, err := ui.Files.ReadFile("index.html")
	if err != nil {
		return nil, err
	}
	index = bytes.Replace(index, []byte("<html "), []byte(`<html data-server="true" `), 1)
	name := brand.Current().CookiePrefix + "_admin"
	if origin.Scheme == "https" {
		name = "__Host-" + name
	}
	return &ServerHandler{origin: origin, password: password, mux: mux, index: index, cookie: name, sessions: make(map[string]adminSession)}, nil
}

func (s *ServerHandler) setCookie(w http.ResponseWriter, token string, age int) {
	http.SetCookie(w, &http.Cookie{Name: s.cookie, Value: token, Path: "/", HttpOnly: true,
		Secure: s.origin.Scheme == "https", SameSite: http.SameSiteStrictMode, MaxAge: age})
}

func (s *ServerHandler) login(w http.ResponseWriter, r *http.Request) {
	render := func(code int, message string) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(code)
		// Use a map rather than a struct: obfuscated builds may rename the Go
		// struct fields while the embedded template still addresses ".AppName".
		_ = loginForm.Execute(w, map[string]string{"AppName": brand.Current().AppName, "Error": message})
	}
	if r.Method == http.MethodGet {
		render(200, "")
		return
	}
	if r.Method != http.MethodPost {
		writeGuardError(w, 405, "请使用 POST")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		render(400, "请检查密码格式")
		return
	}
	digest := sha256.Sum256([]byte(r.PostForm.Get("password")))
	// A single administrator and one shared attempt budget, including behind a proxy.
	token, code := s.authenticate(digest)
	switch code {
	case 429:
		w.Header().Set("Retry-After", "60")
		render(429, "尝试次数过多，请稍后再试")
	case 401:
		render(401, "管理密码不正确")
	case 200:
		s.setCookie(w, token, int(sessionLifetime.Seconds()))
		http.Redirect(w, r, "/", http.StatusSeeOther)
	default:
		render(500, "无法创建会话")
	}
}

func (s *ServerHandler) authenticate(digest [32]byte) (string, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if now.Sub(s.window) >= time.Minute {
		s.window = now
		s.failures = 0
	}
	if s.failures >= 10 {
		return "", 429
	}
	if subtle.ConstantTimeCompare(digest[:], s.password[:]) != 1 {
		s.failures++
		return "", 401
	}
	token, err := NewSessionToken()
	if err != nil {
		return "", 500
	}
	s.failures = 0
	var oldest string
	var first time.Time
	for id, session := range s.sessions {
		if session.ctx.Err() != nil {
			delete(s.sessions, id)
			continue
		}
		deadline, _ := session.ctx.Deadline()
		if first.IsZero() || deadline.Before(first) {
			oldest = id
			first = deadline
		}
	}
	if len(s.sessions) >= 32 {
		s.sessions[oldest].cancel()
		delete(s.sessions, oldest)
	}
	ctx, cancel := context.WithTimeout(context.Background(), sessionLifetime)
	s.sessions[token] = adminSession{ctx, cancel}
	return token, 200
}

func (s *ServerHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; object-src 'none'; base-uri 'none'; form-action 'self'")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	origin := r.Header.Get("Origin")
	write := r.Method != http.MethodGet && r.Method != http.MethodHead
	if !strings.EqualFold(r.Host, s.origin.Host) || ((write || origin != "") && origin != s.origin.String()) ||
		strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		writeGuardError(w, 403, "请从配置的管理地址访问")
		return
	}
	path := r.URL.Path
	if path == "/mark.png" && r.Method == http.MethodGet {
		s.mux.ServeHTTP(w, r)
		return
	}
	if path == "/login" {
		s.login(w, r)
		return
	}
	var id string
	if c, err := r.Cookie(s.cookie); err == nil {
		id = c.Value
	}
	s.mu.Lock()
	session, ok := s.sessions[id]
	if ok && path == "/logout" && r.Method == http.MethodPost {
		session.cancel()
		delete(s.sessions, id)
	}
	s.mu.Unlock()
	if path == "/logout" && r.Method == http.MethodPost {
		s.setCookie(w, "", -1)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if !ok || session.ctx.Err() != nil {
		if (path == "/" || path == "/index.html") && r.Method == http.MethodGet {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
		} else {
			writeGuardError(w, 401, "登录已过期，请重新登录")
		}
		return
	}
	if (path == "/" || path == "/index.html") && r.Method == http.MethodGet {
		h.Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(s.index)
		return
	}
	if strings.HasPrefix(path, "/api/") {
		if code, msg := rejectAPIWrite(w, r); code != 0 {
			writeGuardError(w, code, msg)
			return
		}
		if _, pattern := s.mux.Handler(r); pattern != path {
			writeGuardError(w, 403, "服务器模式不支持此操作")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
		if path == "/api/events" {
			h.Set("X-Accel-Buffering", "no")
			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()
			stop := context.AfterFunc(session.ctx, cancel)
			defer stop()
			r = r.WithContext(ctx)
		}
	} else if write {
		writeGuardError(w, 405, "不允许该请求方法")
		return
	}
	s.mux.ServeHTTP(w, r)
}
