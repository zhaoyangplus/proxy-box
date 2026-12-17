package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"proxy-box/internal/clashscript"
	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
)

// reloadLive loads settings, copies the running core mode, applies mutate, and reloads when the core is running.
// A nil mutate does not save settings. A non-nil mutate saves before the reload.
// The caller holds opMu.
func (a *appRuntime) reloadLive(ctx context.Context, mutate func(*configstore.CoreSettings) error) error {
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		return err
	}
	if a != nil && a.core != nil {
		if mode := strings.TrimSpace(a.core.Status().Mode); mode != "" {
			settings.Mode = mode
		}
	}
	if mutate != nil {
		if err := mutate(&settings); err != nil {
			return err
		}
		if err := configstore.SaveCoreSettings(settings); err != nil {
			return err
		}
	}
	if a == nil || a.core == nil || !a.core.Status().Running {
		return nil
	}
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		return err
	}
	params, specs := a.coreParams(settings), providerSpecs(subs)
	if err := a.core.Reload(ctx, params, specs); err != nil {
		return err
	}
	if err := a.syncChainUDP(ctx, params, specs); err != nil {
		return err
	}
	a.routingEpoch.Add(1)
	a.kickGeoDownload()
	return nil
}

// Caller holds opMu. Only the running core knows the capabilities of nodes
// parsed from all supported subscription formats. Apply at most one correction.
func (a *appRuntime) syncChainUDP(ctx context.Context, params core.ConfigParams, specs []core.ProviderSpec) error {
	auto := func(c clashscript.Chain) bool { return c.UDPMode == "" || c.UDPMode == "auto" }
	if !slices.ContainsFunc(params.Chains, auto) {
		return nil
	}
	targets, err := a.routeTargets(ctx)
	if err != nil {
		return err
	}
	params.Chains = slices.Clone(params.Chains)
	changed := false
	for i, c := range params.Chains {
		if auto(c) {
			next := inspectChain(c, targets).AutoTCPOnly
			if next != c.AutoTCPOnly {
				params.Chains[i].AutoTCPOnly = next
				changed = true
			}
		}
	}
	if !changed {
		return nil
	}
	if err := a.core.Reload(ctx, params, specs); err != nil {
		return err
	}
	return configstore.UpdateConfig(func(cfg *configstore.AppConfig) error {
		for i, c := range cfg.ProxyChains {
			next, ok := clashscript.FindChain(params.Chains, c.ID)
			if ok && auto(c) && slices.Equal(c.Hops, next.Hops) {
				cfg.ProxyChains[i].AutoTCPOnly = next.AutoTCPOnly
			}
		}
		return nil
	})
}

// Caller holds opMu and has restored the last known good configuration.
func (a *appRuntime) reapplyLive(ctx context.Context) error {
	recoverCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	return a.reloadLive(recoverCtx, nil)
}

func (a *appRuntime) coreMode() string {
	if a != nil && a.core != nil {
		if mode := strings.TrimSpace(a.core.Status().Mode); mode != "" {
			return mode
		}
	}
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		return ""
	}
	return settings.Mode
}

func (a *appRuntime) coreParams(settings configstore.CoreSettings) core.ConfigParams {
	dir := ""
	if a != nil {
		dir = a.coreDir
	}
	cfg, _ := configstore.LoadConfig()
	var exeName string
	if exe, err := os.Executable(); err == nil && exe != "" {
		exeName = filepath.Base(exe)
	}
	return core.ConfigParams{
		MixedPort:       settings.MixedPort,
		ControllerPort:  settings.ControllerPort,
		AIDedicatedPort: settings.AIDedicatedPort,
		SpeedTestPort:   settings.SpeedTestPort,
		FixedPorts:      settings.FixedPorts,
		Secret:          settings.Secret,
		Mode:            settings.Mode,
		BypassCN:        settings.BypassCN,
		GeoReady:        core.GeoFilesReady(dir),
		EnabledAIApps:   cfg.EnabledAppIDs(),
		HostProcessName: exeName,
		TunEnabled:      (a == nil || !a.serverMode) && settings.TunEnabled,
		TunStack:        settings.TunStack,
		DNSMode:         settings.DNSMode,
		StoreSelected:   settings.StoreSelected,
		Chains:          cfg.ProxyChains,
		AppRoutes:       coreAppRoutes(cfg.AppRoutes),
		SiteRoutes:      cfg.SiteRoutes,
	}
}

func coreAppRoutes(in []configstore.AppRouteRule) []core.AppRoute {
	if len(in) == 0 {
		return nil
	}
	out := make([]core.AppRoute, 0, len(in))
	for _, rule := range in {
		out = append(out, core.AppRoute{
			ID: rule.ID, Name: rule.Name, ExeName: rule.ExeName, AppRoot: rule.AppRoot,
			MatchMode: rule.MatchMode, Policy: rule.Policy, Enabled: rule.Enabled, Node: rule.Node, Provider: rule.Provider, ChainID: rule.ChainID,
		})
	}
	return out
}
