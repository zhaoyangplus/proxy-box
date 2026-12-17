package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"proxy-box/internal/clashscript"
	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/mihomo"
	"proxy-box/internal/web"
)

type routeTarget struct {
	Node         string `json:"node"`
	Provider     string `json:"provider"`
	Subscription string `json:"subscription"`
	Type         string `json:"type"`
	UDP          bool   `json:"udp"`
	NeedsUDP     bool   `json:"needsUDP"`
	Delay        int    `json:"delayMs"`
	Disabled     string `json:"disabled,omitempty"`
	Restricted   bool   `json:"restricted,omitempty"`
}

func (a *appRuntime) controller() (*mihomo.Client, error) {
	if a.core == nil {
		return nil, core.ErrNotRunning
	}
	st := a.core.Status()
	if !st.Running || st.Ports.Controller <= 0 {
		return nil, core.ErrNotRunning
	}
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		return nil, err
	}
	return mihomo.NewClient(fmt.Sprintf("127.0.0.1:%d", st.Ports.Controller), settings.Secret), nil
}

func (a *appRuntime) routeTargets(ctx context.Context) ([]routeTarget, error) {
	mc, err := a.controller()
	if err != nil {
		return nil, err
	}
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		return nil, err
	}
	specs := providerSpecs(subs)
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var expected []string
	for _, sub := range subs {
		if sub.Enabled && sub.NodeCount > 0 {
			expected = append(expected, sub.ID)
		}
	}
	nodes, err := mc.ProviderNodes(ctx, expected...)
	if err != nil {
		return nil, err
	}
	targets := []routeTarget{}
	for _, spec := range specs {
		title := spec.Name
		if title == "" {
			title = spec.ID
		}
		chained := a.nodesWithDialer(spec.ID)
		prefix := spec.NodePrefix(len(specs))
		for _, n := range nodes[spec.ID] {
			name, ok := strings.CutPrefix(n.Name, prefix)
			if !ok || !clashscript.ValidNode(name) {
				continue
			}
			target := routeTarget{Node: name, Provider: spec.ID, Subscription: title, Type: n.Type, UDP: n.UDP, Delay: n.Delay}
			target.Restricted = mihomo.IsRestrictedNodeName(name)
			target.checkProtocol(n.HasDialer || chained[name])
			targets = append(targets, target)
		}
	}
	sort.SliceStable(targets, func(i, j int) bool { return targets[i].Node < targets[j].Node })
	return targets, nil
}

func (a *appRuntime) checkPin(ctx context.Context, node, provider string) error {
	if !clashscript.ValidNode(node) || !subIDRe.MatchString(provider) {
		return errors.New("请选择有效节点")
	}
	targets, err := a.routeTargets(ctx)
	if err != nil {
		return err
	}
	for _, target := range targets {
		if target.Node == node && target.Provider == provider {
			return nil
		}
	}
	return errors.New("未找到此订阅中的节点，请刷新后重试")
}

func (a *appRuntime) handleRouteTargets(w http.ResponseWriter, r *http.Request) {
	targets, err := a.routeTargets(r.Context())
	if err != nil {
		writeUserErr(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, map[string]any{"targets": targets})
}

func hasProxyOnlyRoutes(cfg *configstore.AppConfig) bool {
	return (core.ConfigParams{AppRoutes: coreAppRoutes(cfg.AppRoutes), SiteRoutes: cfg.SiteRoutes}).HasProxyOnlyRoutes()
}

// Only restore the routing fields, leaving unrelated preferences untouched.
func (a *appRuntime) changeRoutes(ctx context.Context, edit func(*configstore.AppConfig) error) (configstore.AppConfig, error) {
	// Startup can already have read the old rules without reporting Running yet.
	// Do not acknowledge a protection change that would miss that core's reload.
	lifecycleReady := a.lifecycleMu.TryLock()
	if lifecycleReady {
		defer a.lifecycleMu.Unlock()
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()
	settings, settingsErr := configstore.LoadCoreSettings()
	var old configstore.AppConfig
	err := configstore.UpdateConfig(func(cfg *configstore.AppConfig) error {
		old = *cfg
		if err := edit(cfg); err != nil {
			return err
		}
		protected := hasProxyOnlyRoutes(cfg)
		if !lifecycleReady && (protected || hasProxyOnlyRoutes(&old)) {
			return errors.New("内核正在启动或停止，请稍后更改仅走代理规则")
		}
		if protected {
			if settingsErr != nil {
				return settingsErr
			}
			if strings.TrimSpace(settings.Mode) != core.ModeRule {
				return core.ErrProxyOnlyRequiresRule
			}
			if a.core != nil {
				st := a.core.Status()
				if mode := strings.TrimSpace(st.Mode); st.Running && mode != "" && mode != core.ModeRule {
					return core.ErrProxyOnlyRequiresRule
				}
			}
		}
		return nil
	})
	if err != nil {
		return old, err
	}
	if a.core != nil && a.core.Status().Running {
		if err := a.reloadLive(ctx, nil); err != nil {
			rollbackErr := configstore.UpdateConfig(func(cfg *configstore.AppConfig) error {
				cfg.ProxyChains = old.ProxyChains
				cfg.AppRoutes = old.AppRoutes
				cfg.SiteRoutes = old.SiteRoutes
				return nil
			})
			if rollbackErr == nil {
				rollbackErr = a.reapplyLive(ctx)
			}
			return old, errors.Join(err, rollbackErr)
		}
	}
	return configstore.LoadConfig()
}

func (a *appRuntime) handleSites(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		cfg, err := configstore.LoadConfig()
		if err != nil {
			writeUserErr(w, err)
			return
		}
		web.WriteJSON(w, 200, map[string]any{"sites": cfg.SiteRoutes})
		return
	}
	var body struct {
		clashscript.SiteRoute
		Enabled *bool `json:"enabled"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&body); err != nil {
		writeUserErr(w, err)
		return
	}
	req := body.SiteRoute
	if body.Enabled != nil {
		req.Enabled = *body.Enabled
	}
	remove := r.Method == http.MethodDelete
	if remove {
		req.Policy = "direct"
	}
	if err := req.Normalize(); err != nil {
		writeUserErr(w, err)
		return
	}
	if req.Policy == "node" && req.Enabled {
		if err := a.checkPin(r.Context(), req.Node, req.Provider); err != nil {
			writeUserErr(w, err)
			return
		}
	}
	cfg, err := a.changeRoutes(r.Context(), func(cfg *configstore.AppConfig) error {
		if !remove && req.Policy == "chain" && req.Enabled {
			if _, ok := clashscript.FindChain(cfg.ProxyChains, req.ChainID); !ok {
				return errors.New("链路已删除，请重新选择")
			}
		}
		next := make([]clashscript.SiteRoute, 0, len(cfg.SiteRoutes)+1)
		for _, site := range cfg.SiteRoutes {
			if site.Domain != req.Domain || site.MatchMode != req.MatchMode {
				next = append(next, site)
			} else if site.Policy == clashscript.PolicyProxyOnly && req.Policy == clashscript.PolicyProxyOnly && body.Enabled == nil {
				// A partial update of a protected rule keeps its enabled state.
				req.Enabled = site.Enabled
			}
		}
		if !remove {
			next = append(next, req)
		}
		cfg.SiteRoutes = next
		return nil
	})
	if err != nil {
		writeUserErr(w, err)
		return
	}
	web.WriteJSON(w, 200, map[string]any{"ok": true, "sites": cfg.SiteRoutes})
}
