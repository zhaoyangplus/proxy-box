package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"proxy-box/internal/clashscript"
	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/diagnostics"
	"proxy-box/internal/mihomo"
	"proxy-box/internal/sysproxy"
	"proxy-box/internal/web"
)

func (a *appRuntime) handleDiagnostics(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Cache-Control", "no-store")
	channel, err := diagChannel(r)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	var st core.Status
	if a != nil && a.core != nil {
		st = a.core.Status()
	}
	if r.URL.Query().Get("local") == "1" {
		a.localDiagnostics(r.Context(), rw, channel, st)
		return
	}
	if !st.Running {
		writeUserErr(rw, errors.New("内核未运行，无法诊断"))
		return
	}
	port := st.Ports.AIDedicated
	if channel == "daily" {
		port = st.Ports.Mixed
	}
	if port <= 0 {
		writeUserErr(rw, errors.New("内核端口未知，无法诊断"))
		return
	}
	group := mihomo.AIGroupName
	if channel == "daily" {
		group = core.ProxyGroupName
	}
	before, stable := a.selectionVersion(group)
	var rep diagnostics.DiagnosticReport
	if a.runDiag != nil {
		rep = a.runDiag("内置内核", "127.0.0.1", port)
	} else {
		rep = diagnostics.RunDiagnosticsContext(r.Context(), "内置内核", "127.0.0.1", port)
	}
	if r.Context().Err() != nil {
		return
	}
	after, ok := a.selectionVersion(group)
	now := a.core.Status()
	if !stable || !ok || before != after || !now.Running || now.Ports != st.Ports || now.Mode != st.Mode {
		writeUserErr(rw, errors.New("诊断期间通道状态已变化，请重新诊断"))
		return
	}
	rep.Channel = channel
	rep.Port = port
	web.WriteJSON(rw, http.StatusOK, rep)
}

// This view never runs network probes or returns the controller, provider or
// application configuration. A stopped core has configured ports only.
type localDiagnostic struct {
	Channel           string          `json:"channel"`
	Running           bool            `json:"running"`
	Server            bool            `json:"server"`
	Port              int             `json:"port"`
	Mode              string          `json:"mode"`
	SystemProxyStatus sysproxy.Status `json:"systemProxyStatus,omitempty"`
	TunEnabled        bool            `json:"tunEnabled"`
	TunStack          string          `json:"tunStack,omitempty"`
	DNSMode           string          `json:"dnsMode,omitempty"`
	Node              string          `json:"node,omitempty"`
	ChainName         string          `json:"chainName,omitempty"`
	ChainPath         []string        `json:"chainPath,omitempty"`
	Health            *channelHealth  `json:"health,omitempty"`
}

func (a *appRuntime) localDiagnostics(ctx context.Context, w http.ResponseWriter, channel string, st core.Status) {
	s, err := configstore.LoadCoreSettings()
	if err != nil {
		writeUserErr(w, errors.New("无法读取内核配置，请在设置中检查端口分配"))
		return
	}
	d := localDiagnostic{Channel: channel, Running: st.Running, Server: a != nil && a.serverMode}
	group, port, configured := mihomo.AIGroupName, st.Ports.AIDedicated, s.AIDedicatedPort
	if channel == "daily" {
		group, port, configured = core.ProxyGroupName, st.Ports.Mixed, s.MixedPort
	}
	d.Port = port
	if !st.Running {
		d.Port = configured
	}
	switch mode := firstNonEmpty(st.Mode, s.Mode); mode {
	case core.ModeRule, core.ModeGlobal, core.ModeDirect:
		d.Mode = mode
	}
	_, d.SystemProxyStatus = a.systemProxyView(st, s)
	if !d.Server && s.TunEnabled {
		d.TunEnabled, d.TunStack = true, firstNonEmpty(s.TunStack, "mixed")
		switch strings.ToLower(strings.TrimSpace(s.DNSMode)) {
		case "", "fake-ip":
			d.DNSMode = "fake-ip"
		case "redir-host":
			d.DNSMode = "redir-host"
		}
	}
	if st.Running {
		if mc, err := a.controller(); err == nil {
			ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
			defer cancel()
			if result, err := mc.RouteSnapshot(ctx); err == nil {
				d.setSelection(result[group], a.channelHealthSnapshot(true)[channel], s.Secret)
			}
		}
	}
	web.WriteJSON(w, http.StatusOK, d)
}

func (d *localDiagnostic) setSelection(result mihomo.RouteChoice, health channelHealth, secret string) {
	if id, chain := strings.CutPrefix(result.Selected, clashscript.ChainPrefix); chain {
		cfg, err := configstore.LoadConfig()
		if c, ok := clashscript.FindChain(cfg.ProxyChains, id); err == nil && ok {
			d.ChainName = clashscript.DiagnosticLabel(c.Name, secret)
			for _, hop := range c.Hops {
				d.ChainPath = append(d.ChainPath, clashscript.DiagnosticLabel(hop.Node, secret))
			}
		}
		return
	}
	node := firstNonEmpty(result.Leaf, result.Selected)
	if node == "" || node == core.ProxyGroupName || node == mihomo.AIGroupName {
		return
	}
	d.Node = clashscript.DiagnosticLabel(node, secret)
	if health.Node == node && !health.CheckedAt.IsZero() {
		health.Node = d.Node
		d.Health = &health
	}
}

func diagChannel(r *http.Request) (string, error) {
	ch := ""
	if r != nil && r.URL != nil {
		ch = strings.TrimSpace(r.URL.Query().Get("channel"))
	}
	if ch == "" && r != nil && r.Body != nil && (r.Method == http.MethodPost || r.Method == http.MethodPut) {
		var body struct {
			Channel string `json:"channel"`
		}
		err := json.NewDecoder(r.Body).Decode(&body)
		if err != nil && !errors.Is(err, io.EOF) {
			return "", errors.New("请求格式不正确")
		}
		ch = body.Channel
	}
	switch strings.ToLower(strings.TrimSpace(ch)) {
	case "", "ai":
		return "ai", nil
	case "daily":
		return "daily", nil
	default:
		return "", errors.New("诊断通道只能是 ai 或 daily")
	}
}
