package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"proxy-box/internal/clashscript"
)

// TestProxyOnlyLive uses only loopback, with no TUN or system proxy changes.
// Set PROXYBOX_PROXY_ONLY_CORE to the pinned native mihomo executable.
func TestProxyOnlyLive(t *testing.T) {
	binary := os.Getenv("PROXYBOX_PROXY_ONLY_CORE")
	if binary == "" {
		t.Skip("set PROXYBOX_PROXY_ONLY_CORE to the pinned native mihomo executable")
	}
	binary, err := filepath.Abs(binary)
	if err != nil || assetBinarySHA == "" || !strings.EqualFold(hashFile(t, binary), assetBinarySHA) {
		t.Fatalf("expected the pinned mihomo binary: %v", err)
	}
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "loopback origin")
	}))
	defer origin.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "expected CONNECT", http.StatusMethodNotAllowed)
			return
		}
		// The fixture only acknowledges CONNECT and returns a distinct body;
		// it never dials the requested destination.
		c, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(2 * time.Second))
		_, _ = rw.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
		if rw.Flush() != nil {
			return
		}
		inner, err := http.ReadRequest(rw.Reader)
		if err != nil {
			return
		}
		_ = inner.Body.Close()
		_, _ = fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nContent-Length: 14\r\nConnection: close\r\n\r\nloopback proxy")
	}))
	defer upstream.Close()
	upstreamPort := upstream.Listener.Addr().(*net.TCPAddr).Port
	const actions = `proxies:
  - {name: provider-direct, type: direct, udp: true}
  - {name: provider-dns, type: dns}
  - {name: provider-reject, type: reject}
`
	providerWithProxy := actions + fmt.Sprintf("  - {name: loopback-http, type: http, server: 127.0.0.1, port: %d}\n", upstreamPort)
	originPort := origin.Listener.Addr().(*net.TCPAddr).Port
	exeName, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, provider string
		viaProxy, app  bool
	}{
		{name: "no provider"},
		{name: "provider action types only", provider: actions},
		{name: "website rule with HTTP exit", provider: providerWithProxy, viaProxy: true},
		{name: "process rule on LAN target", provider: providerWithProxy, viaProxy: true, app: true},
		{name: "unavailable HTTP exit", provider: providerWithProxy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "unavailable HTTP exit" {
				upstream.Close()
			}
			params := ConfigParams{Secret: "test-proxy-only", Mode: ModeRule}
			target := fmt.Sprintf("http://api.protected.test:%d/", originPort)
			if tc.app {
				params.AppRoutes = []AppRoute{{Enabled: true, ExeName: filepath.Base(exeName), MatchMode: "name", Policy: clashscript.PolicyProxyOnly}}
				target = origin.URL
			} else {
				params.SiteRoutes = []clashscript.SiteRoute{
					{Enabled: true, Domain: "api.protected.test", MatchMode: "exact", Policy: "direct"},
					{Enabled: true, Domain: "protected.test", MatchMode: "suffix", Policy: clashscript.PolicyProxyOnly},
					{Enabled: true, Domain: "ordinary.test", MatchMode: "exact", Policy: "direct"},
				}
			}
			ports := startProxyOnlyLive(t, binary, params, tc.provider, origin.URL)
			ordinary := fmt.Sprintf("http://ordinary.test:%d/", originPort)
			if tc.app {
				waitProxyOnlyHTTP(t, ports.Mixed, target, "loopback proxy")
			} else {
				waitProxyOnlyHTTP(t, ports.Mixed, ordinary, "loopback origin")
			}
			wantCandidate := "REJECT"
			if tc.provider == providerWithProxy {
				wantCandidate = "loopback-http"
			}
			checkProxyOnlyCandidates(t, ports.Controller, params.Secret, wantCandidate)
			for _, listener := range []int{ports.Mixed, ports.AIDedicated, ports.SpeedTest} {
				if !tc.app {
					body, err := getViaProxyOnlyListener(listener, ordinary)
					if err != nil || body != "loopback origin" {
						t.Fatalf("ordinary port %d: %q, %v", listener, body, err)
					}
				}
				body, err := getViaProxyOnlyListener(listener, target)
				if tc.viaProxy {
					if err != nil || body != "loopback proxy" {
						t.Fatalf("protected port %d did not use the proxy: %q, %v", listener, body, err)
					}
				} else if err == nil || body == "loopback origin" {
					t.Fatalf("protected port %d was not blocked: %q, %v", listener, body, err)
				}
			}
			if tc.viaProxy && !tc.app {
				for _, listener := range []int{ports.Mixed, ports.AIDedicated} {
					probeProxyOnlyUDP(t, listener, "ordinary.test", true)
					probeProxyOnlyUDP(t, listener, "api.protected.test", false)
				}
			}
		})
	}
}

func startProxyOnlyLive(t *testing.T, binary string, params ConfigParams, provider, origin string) Ports {
	t.Helper()
	var ports Ports
	var reserved []net.Listener
	for _, port := range []*int{&ports.Mixed, &ports.Controller, &ports.AIDedicated, &ports.SpeedTest} {
		l, err := net.Listen("tcp4", addr(0))
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		reserved = append(reserved, l)
		*port = l.Addr().(*net.TCPAddr).Port
	}
	params.MixedPort, params.ControllerPort = ports.Mixed, ports.Controller
	params.AIDedicatedPort, params.SpeedTestPort = ports.AIDedicated, ports.SpeedTest
	dir := t.TempDir()
	var providers []ProviderSpec
	if provider != "" {
		providers = []ProviderSpec{{ID: "loopback", Enabled: true}}
		if err := os.Mkdir(filepath.Join(dir, "providers"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "providers", "loopback.txt"), []byte(provider), 0600); err != nil {
			t.Fatal(err)
		}
	}
	body, err := Render(params, providers)
	if err != nil {
		t.Fatal(err)
	}
	// Even in a standard build, no fixture traffic or kernel URL tests go off host.
	body = strings.ReplaceAll(body, yamlSingle(healthURL), yamlSingle(origin))
	body += "hosts:\n  api.protected.test: 127.0.0.1\n  ordinary.test: 127.0.0.1\n"
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	for _, l := range reserved {
		_ = l.Close()
	}
	logPath := filepath.Join(dir, "mihomo-test.log")
	child, err := startChild(binary, dir, logPath, []string{"-d", dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cleanupRun(child) })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := waitReady(ctx, ports.Controller, params.Secret); err != nil {
		t.Fatalf("core not ready: %v\n%s", err, logTail(logPath))
	}
	if err := ports.waitListeners(ctx); err != nil {
		t.Fatalf("listeners not ready: %v\n%s", err, logTail(logPath))
	}
	return ports
}

func checkProxyOnlyCandidates(t *testing.T, port int, secret, want string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	body, status, err := controllerDo(ctx, http.MethodGet, "http://"+addr(port)+"/proxies/"+proxyOnlyGroupName, secret, nil)
	var result struct {
		All           []string `json:"all"`
		Now           string   `json:"now"`
		EmptyFallback string   `json:"emptyFallback"`
	}
	if err != nil || status != http.StatusOK || json.Unmarshal(body, &result) != nil ||
		!slices.Equal(result.All, []string{want}) || result.Now != want || result.EmptyFallback != "REJECT" {
		t.Fatalf("proxy-only candidates: expected %s, status %d, body %s, err %v", want, status, body, err)
	}
}

// The controller and TCP listener can be ready while mihomo is still suspending
// external route handling to load providers. Establish readiness positively.
func waitProxyOnlyHTTP(t *testing.T, port int, target, want string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		body, err := getViaProxyOnlyListener(port, target)
		if err == nil || time.Now().After(deadline) {
			if err != nil || body != want {
				t.Fatalf("loopback readiness through %d: %q, %v", port, body, err)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func getViaProxyOnlyListener(port int, target string) (string, error) {
	proxyURL := &url.URL{Scheme: "http", Host: addr(port)}
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL), DisableKeepAlives: true}, Timeout: 1500 * time.Millisecond}
	res, err := client.Get(target)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 256))
	if res.StatusCode != http.StatusOK {
		err = fmt.Errorf("http %d", res.StatusCode)
	}
	return string(body), err
}

func probeProxyOnlyUDP(t *testing.T, port int, domain string, wantArrival bool) {
	t.Helper()
	receiver, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer receiver.Close()
	socks, err := net.DialTimeout("tcp4", addr(port), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer socks.Close()
	_ = socks.SetDeadline(time.Now().Add(time.Second))
	var auth [2]byte
	if _, err := socks.Write([]byte{5, 1, 0}); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(socks, auth[:]); err != nil || auth != [2]byte{5, 0} {
		t.Fatalf("SOCKS auth: %v %v", auth, err)
	}
	var associate [10]byte
	if _, err := socks.Write([]byte{5, 3, 0, 1, 0, 0, 0, 0, 0, 0}); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(socks, associate[:]); err != nil || associate[0] != 5 || associate[1] != 0 || associate[3] != 1 {
		t.Fatalf("SOCKS UDP associate: %v %v", associate, err)
	}
	relay := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(associate[8])<<8 | int(associate[9])}
	client, err := net.DialUDP("udp4", nil, relay)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	dstPort := receiver.LocalAddr().(*net.UDPAddr).Port
	packet := append([]byte{0, 0, 0, 3, byte(len(domain))}, domain...)
	packet = append(packet, byte(dstPort>>8), byte(dstPort), 'p')
	if _, err := client.Write(packet); err != nil {
		t.Fatal(err)
	}
	_ = receiver.SetReadDeadline(time.Now().Add(600 * time.Millisecond))
	var one [1]byte
	n, _, err := receiver.ReadFromUDP(one[:])
	if wantArrival {
		if err != nil || n != 1 || one[0] != 'p' {
			t.Fatalf("normal UDP did not reach port %d: %v", port, err)
		}
	} else if netErr, ok := err.(net.Error); !ok || !netErr.Timeout() {
		t.Fatalf("protected UDP reached the direct origin via port %d: %v", port, err)
	}
}
