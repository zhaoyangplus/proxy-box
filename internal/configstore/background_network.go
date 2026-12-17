package configstore

import "proxy-box/internal/brand"

// BackgroundNetworkPolicy authorizes tasks initiated by the application, not
// interactive actions or traffic a client intentionally sends to the proxy.
type BackgroundNetworkPolicy struct {
	SubscriptionRefresh bool `json:"subscriptionRefresh"`
	GeoDownload         bool `json:"geoDownload"`
	HealthChecks        bool `json:"healthChecks"`
}

func (c AppConfig) BackgroundNetworkPermissions() BackgroundNetworkPolicy {
	if c.BackgroundNetwork != nil {
		return *c.BackgroundNetwork
	}
	on := !brand.Stealth()
	return BackgroundNetworkPolicy{SubscriptionRefresh: on, GeoDownload: on, HealthChecks: on}
}
