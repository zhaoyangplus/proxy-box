package core

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"proxy-box/internal/brand"
	"proxy-box/internal/clashscript"
	"proxy-box/internal/mihomo"
)

func TestChainRender(t *testing.T) {
	c := clashscript.Chain{ID: "abc", Name: "小路", Hops: []clashscript.Hop{{Provider: "one", Node: "a.+[01]"}, {Provider: "two", Node: "b"}}}
	p := ConfigParams{Chains: []clashscript.Chain{c}, SiteRoutes: []clashscript.SiteRoute{{Enabled: true, Domain: "example.org", MatchMode: "suffix", Policy: "chain", ChainID: c.ID}}}
	providers := []ProviderSpec{{ID: "one", Enabled: true}, {ID: "two", Enabled: true}}
	raw, err := Render(p, providers)
	if err != nil {
		t.Fatal(err)
	}
	hop := brand.Current().HopPrefix + "abc-1"
	chain := clashscript.ChainPrefix + "abc"
	for _, want := range []string{"dialer-proxy: '" + hop + "'", "DOMAIN-SUFFIX,example.org," + chain, "DOMAIN-SUFFIX,example.org,REJECT", "MATCH,REJECT", "empty-fallback: REJECT", "a\\.\\+\\[01\\]"} {
		if !strings.Contains(raw, want) {
			t.Errorf("missing %s", want)
		}
	}
	raw, err = Render(p, providers[:1])
	if err != nil || !strings.Contains(raw, "name: '"+chain+"'\n    type: select\n    proxies:\n      - 'REJECT'") {
		t.Fatal("disabled provider must block its chain", err)
	}
	p.Chains[0].Hops = append(c.Hops, c.Hops[0])
	if _, err = Render(p, providers); err == nil {
		t.Fatal("accepted cycle")
	}
}

// A real core must traverse every local CONNECT endpoint, even across providers.
// This test never contacts a public address or changes the system proxy.
func TestLiveChain(t *testing.T) {
	bin := os.Getenv("PROXYBOX_CHAIN_BINARY")
	if bin == "" {
		t.Skip("set PROXYBOX_CHAIN_BINARY to a local mihomo binary")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "providers"), 0700); err != nil {
		t.Fatal(err)
	}
	var count [4]atomic.Int32
	var servers [4]*httptest.Server
	const target = "chain.example:443"
	for i := range servers {
		servers[i] = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "CONNECT" {
				http.Error(w, "connect only", 403)
				return
			}
			if r.Host != target && (i == 3 || r.Host != servers[i+1].Listener.Addr().String()) {
				http.Error(w, "unexpected next hop", 403)
				return
			}
			count[i].Add(1)
			in, _, _ := w.(http.Hijacker).Hijack()
			defer in.Close()
			in.SetDeadline(time.Now().Add(5 * time.Second))
			fmt.Fprint(in, "HTTP/1.1 200 OK\r\n\r\n")
			if r.Host == target {
				data := make([]byte, 4)
				if _, err := io.ReadFull(in, data); err == nil && string(data) == "ping" {
					fmt.Fprint(in, "pong")
				}
				return
			}
			next, err := net.DialTimeout("tcp", r.Host, time.Second)
			if err != nil {
				return
			}
			defer next.Close()
			next.SetDeadline(time.Now().Add(5 * time.Second))
			go io.Copy(next, in)
			io.Copy(in, next)
		}))
		defer servers[i].Close()
	}
	var providers []ProviderSpec
	c := clashscript.Chain{ID: "test", Name: "测试"}
	var feeds [2]string
	for i, s := range servers {
		n := i % 2
		id := fmt.Sprintf("s%d", n)
		name := fmt.Sprintf("node [%d].+", i)
		if i < 2 {
			providers = append(providers, ProviderSpec{ID: id, Name: id, Enabled: true})
			feeds[n] = "proxies:\n"
		}
		feeds[n] += fmt.Sprintf("  - {name: '%s', type: http, server: 127.0.0.1, port: %d}\n", name, s.Listener.Addr().(*net.TCPAddr).Port)
		c.Hops = append(c.Hops, clashscript.Hop{Provider: id, Node: name})
	}
	for i, feed := range feeds {
		if err := os.WriteFile(filepath.Join(dir, "providers", providers[i].ID+".txt"), []byte(feed), 0600); err != nil {
			t.Fatal(err)
		}
	}
	p := ConfigParams{Secret: "chain-test", Chains: []clashscript.Chain{c}}
	m := NewManager(dir)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	st, err := m.Start(ctx, bin, p, providers)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	mc := mihomo.NewClient(fmt.Sprintf("127.0.0.1:%d", st.Ports.Controller), p.Secret)
	if err := mc.SelectGroupNode(mihomo.AIGroupName, c.Group()); err != nil {
		t.Fatal(err)
	}
	send := func(port int) string {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", target, target)
		br := bufio.NewReader(conn)
		if _, err := http.ReadResponse(br, &http.Request{Method: "CONNECT"}); err != nil {
			t.Fatal(err)
		}
		fmt.Fprint(conn, "ping")
		b := make([]byte, 4)
		io.ReadFull(br, b)
		return string(b)
	}
	for n := 4; n >= 2; n-- {
		if n != 4 {
			p.Chains[0].Hops = c.Hops[:n]
			if err := m.Reload(ctx, p, providers); err != nil {
				t.Fatal(err)
			}
		}
		if send(st.Ports.AIDedicated) != "pong" {
			t.Fatalf("%d hops failed: %s", n, logTail(filepath.Join(dir, LogFileName)))
		}
		for i := range count {
			want := int32(0)
			if i < n {
				want = 1
			}
			if got := count[i].Swap(0); got != want {
				t.Fatalf("%d-hop chain: step %d saw %d requests, want %d", n, i, got, want)
			}
		}
	}
	// The daily selector still points at an ordinary node. The site must
	// independently force the two-hop path.
	p.SiteRoutes = []clashscript.SiteRoute{{Domain: "chain.example", MatchMode: "exact", Policy: "chain", ChainID: c.ID, Enabled: true}}
	if err := m.Reload(ctx, p, providers); err != nil {
		t.Fatal(err)
	}
	if send(st.Ports.Mixed) != "pong" || count[0].Swap(0) != 1 || count[1].Swap(0) != 1 {
		t.Fatal("website did not use both hops")
	}
	p.Chains[0].Hops[0].Node = "gone"
	if err := m.Reload(ctx, p, providers); err != nil {
		t.Fatal(err)
	}
	if send(st.Ports.Mixed) == "pong" || count[1].Load() != 0 {
		t.Fatal("missing entry bypassed")
	}
}
