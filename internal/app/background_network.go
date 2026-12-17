package app

import "proxy-box/internal/configstore"

// Disk errors are not consent: do not reuse the last known grant when the
// settings can no longer be read. Call immediately before starting background work.
func backgroundNetworkPermissions() configstore.BackgroundNetworkPolicy {
	cfg, err := configstore.LoadConfig()
	if err != nil {
		return configstore.BackgroundNetworkPolicy{}
	}
	return cfg.BackgroundNetworkPermissions()
}
