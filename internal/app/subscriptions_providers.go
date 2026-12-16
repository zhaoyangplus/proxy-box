package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
)

// noteProviderCounts asks the controller for provider sizes outside opMu, then merges those counts onto the current list.
func (a *appRuntime) noteProviderCounts(ctx context.Context) {
	if a == nil || a.core == nil || !a.core.Status().Running {
		return
	}
	epoch := a.routingEpoch.Load()
	st := a.core.Status()
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		return
	}
	counts, err := providerNodeCounts(ctx, st.Ports.Controller, settings.Secret)
	if err != nil {
		return
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()
	if epoch != a.routingEpoch.Load() || !a.core.Status().Running {
		return
	}
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		return
	}
	changed := false
	for i := range subs {
		n, ok := counts[subs[i].ID]
		if !ok || subs[i].NodeCount == n {
			continue
		}
		subs[i].NodeCount = n
		changed = true
	}
	if !changed {
		return
	}
	_ = configstore.SaveSubscriptions(subs)
}

func providerSpecs(subs []configstore.Subscription) []core.ProviderSpec {
	out := make([]core.ProviderSpec, 0, len(subs))
	for _, sub := range subs {
		if !sub.Enabled || strings.TrimSpace(sub.ID) == "" {
			continue
		}
		out = append(out, core.ProviderSpec{
			ID:      sub.ID,
			Name:    sub.Name,
			Filter:  sub.Filter,
			Enabled: true,
		})
	}
	return out
}

func providerNodeCounts(ctx context.Context, port int, secret string) (map[string]int, error) {
	if port <= 0 {
		return nil, fmt.Errorf("controller port is empty")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/providers/proxies", port), nil)
	if err != nil {
		return nil, err
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("provider http %d", resp.StatusCode)
	}
	var body struct {
		Providers map[string]struct {
			Proxies []struct {
				Name string `json:"name"`
			} `json:"proxies"`
		} `json:"providers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	counts := make(map[string]int, len(body.Providers))
	for id, provider := range body.Providers {
		counts[id] = len(provider.Proxies)
	}
	return counts, nil
}
