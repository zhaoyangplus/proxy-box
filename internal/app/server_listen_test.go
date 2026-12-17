package app

import (
	"crypto/sha256"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"proxy-box/internal/brand"
	"proxy-box/internal/web"
)

func TestDefaultServerListenFollowsProfile(t *testing.T) {
	want := "127.0.0.1:8787"
	if brand.Current().RandomServerPort {
		want = "127.0.0.1:0"
	}
	if got := defaultServerListen(); got != want {
		t.Fatalf("default listen = %q, want %q", got, want)
	}
}

func TestAutomaticManagementPortServesItsOrigin(t *testing.T) {
	o := serverOptions{listen: "127.0.0.1:0"}
	ln, origin, err := o.openServerListener()
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	addr := ln.Addr().(*net.TCPAddr)
	if !addr.IP.IsLoopback() || addr.Port == 0 || origin.String() != "http://"+addr.String() {
		t.Fatalf("origin %v does not match loopback listener %v", origin, addr)
	}
	other, external, err := (serverOptions{listen: o.listen, origin: "https://box.example"}).openServerListener()
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if other.Addr().String() == addr.String() || external.String() != "https://box.example" {
		t.Fatalf("second listener %v, origin %v", other.Addr(), external)
	}
	if invalid, _, err := (serverOptions{listen: "0.0.0.0:0", cert: "cert", key: "key", origin: external.String()}).openServerListener(); err == nil {
		invalid.Close()
		t.Fatal("accepted an automatic port on a non-loopback address")
	}

	handler, err := web.NewServerHandler(origin, sha256.Sum256([]byte(testAdminPassword)), http.NewServeMux())
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: time.Second}
	done := make(chan struct{})
	go func() { _ = srv.Serve(ln); close(done) }()
	defer func() { _ = srv.Close(); <-done }()
	client := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequest(http.MethodPost, origin.String()+"/login", strings.NewReader(url.Values{"password": {testAdminPassword}}.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", origin.String())
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || len(resp.Cookies()) != 1 {
		t.Fatalf("login through actual listener: %v", resp.Status)
	}
}
