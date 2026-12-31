package app

import (
	"context"
	"fmt"
	"os"
	"strings"

	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/detector"
	"proxy-box/internal/sysproxy"
)

// systemProxyView observes the desktop independently of the saved preference.
// A failed read leaves the switch usable without reporting a takeover.
func (a *appRuntime) systemProxyView(st core.Status, settings configstore.CoreSettings) (bool, sysproxy.Status) {
	if a == nil || a.serverMode || !st.Running {
		return false, ""
	}
	active := a.proxyActive.Load()
	if !settings.SystemProxy && !active {
		return false, ""
	}
	port := st.Ports.Mixed
	if port <= 0 {
		port = settings.MixedPort
	}
	if a.proxyStatus != nil && port > 0 {
		switch observed := a.proxyStatus(port); observed {
		case sysproxy.Active, sysproxy.Disabled, sysproxy.Other:
			return observed == sysproxy.Active, observed
		}
	}
	return active, sysproxy.Unknown
}

func (a *appRuntime) enableSystemProxy(ctx context.Context, port int) error {
	a.shutdownMu.Lock()
	defer a.shutdownMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if a.core == nil || !a.core.Status().Running || a.setProxy == nil || port <= 0 {
		return core.ErrNotRunning
	}
	if err := a.setProxy("127.0.0.1", port, ""); err != nil {
		return err
	}
	a.proxyActive.Store(true)
	return nil
}

func (a *appRuntime) candidateProxies() []string {
	if a != nil && a.proxyURLs != nil {
		return a.proxyURLs()
	}
	return reachableProxyURLs()
}

func reachableProxyURLs() []string {
	var builtinURL string
	client := detector.DetectAll().ActiveClient
	if client.ID == "builtin" && client.Running && client.MixedPort > 0 {
		host := client.ProxyHost
		if host == "" {
			host = "127.0.0.1"
		}
		builtinURL = fmt.Sprintf("http://%s:%d", host, client.MixedPort)
	}
	return collectCandidateProxies(builtinURL, sysproxy.ActiveProxyURL(), os.Getenv)
}

func collectCandidateProxies(builtinURL, activeSysProxy string, getenv func(string) string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(raw string) {
		s := strings.TrimSpace(raw)
		if s == "" {
			return
		}
		if !strings.Contains(s, "://") {
			s = "http://" + s
		}
		key := strings.ToLower(strings.TrimRight(s, "/"))
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, s)
	}
	add(builtinURL)
	add(activeSysProxy)
	if getenv != nil {
		for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
			add(getenv(k))
		}
	}
	return out
}
