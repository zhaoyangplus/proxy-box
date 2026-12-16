package app

import (
	"context"
	"strings"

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
	if err := a.core.Reload(ctx, a.coreParams(settings), providerSpecs(subs)); err != nil {
		return err
	}
	a.routingEpoch.Add(1)
	a.kickGeoDownload()
	return nil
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
		TunEnabled:      (a == nil || !a.serverMode) && settings.TunEnabled,
		TunStack:        settings.TunStack,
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
