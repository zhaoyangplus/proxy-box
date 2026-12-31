package mihomo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sync"
)

// Only cache the endpoint for names that require a provider health check.
// The app creates a new client for each routing epoch.
type heartbeatProviders struct {
	load     sync.Mutex
	fallback map[string]string // guarded by Client.mu
}

func (c *Client) heartbeatDelay(ctx context.Context, node string) (int, error) {
	h := &c.heartbeat
	c.mu.Lock()
	provider := h.fallback[node]
	c.mu.Unlock()
	delay, err := c.nodeDelay(ctx, provider, node, 3000)
	if err == errNodeNotFound && provider == "" {
		// A full group scan normally populated the provider map already. On a
		// cold start both workers share a single fetch, never a delay request.
		provider, err = c.heartbeatProvider(ctx, node)
		if err != nil {
			return 0, err
		}
		delay, err = c.nodeDelay(ctx, provider, node, 3000)
	}
	if err == errNodeNotFound {
		// A provider can disappear independently of a configuration reload.
		c.mu.Lock()
		delete(h.fallback, node)
		delete(c.nodeProvider, node)
		c.mu.Unlock()
	}
	return delay, err
}

func (c *Client) heartbeatProvider(ctx context.Context, node string) (string, error) {
	h := &c.heartbeat
	h.load.Lock()
	defer h.load.Unlock()
	provider := c.lookupProvider(node)
	if provider == "" {
		data, status, err := c.doRequest(ctx, http.MethodGet, "/providers/proxies", nil)
		if err != nil {
			return "", err
		}
		if status != http.StatusOK {
			return "", fmt.Errorf("读取节点来源返回 HTTP %d", status)
		}
		_, names := mergeProviderProxies(nil, data)
		provider = names[node]
		c.setNodeProviders(names)
		if provider == "" {
			return "", errNodeNotFound
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if h.fallback == nil {
		h.fallback = make(map[string]string)
	}
	h.fallback[node] = provider
	return provider, nil
}

// Query only the selector and, for a built-in URL test group, its active
// member. The selector response's potentially large "all" array is ignored.
func (c *Client) heartbeatNode(ctx context.Context, group string) (string, bool, error) {
	name := group
	for {
		data, status, err := c.doRequest(ctx, http.MethodGet, "/proxies/"+url.PathEscape(name), nil)
		if err != nil {
			return "", false, err
		}
		if status == http.StatusNotFound {
			// Some compatible controllers only support the collection endpoint.
			all, err := c.readSelectors(ctx)
			if err != nil {
				return "", false, err
			}
			node, _ := resolveLeafNode(all, group, 6)
			if !selectableNode(all[group].Now) || !selectableNode(node) || isGroupType(all[node].Type) {
				return "", false, nil
			}
			return node, node != all[group].Now, nil
		}
		var item struct{ Now string }
		if status != http.StatusOK || json.Unmarshal(data, &item) != nil || item.Now == "" {
			return "", false, fmt.Errorf("无法读取当前节点 (HTTP %d)", status)
		}
		if !selectableNode(item.Now) {
			return "", false, nil
		}
		if name == group && (group == AIGroupName && item.Now == AIAutoName || group == "PROXY" && item.Now == "⚡ AUTO") {
			name = item.Now
			continue
		}
		return item.Now, name != group, nil
	}
}

func (c *Client) heartbeatSample(ctx context.Context, group string) (ChannelProbe, error) {
	node, auto, err := c.heartbeatNode(ctx, group)
	if err != nil || node == "" {
		return ChannelProbe{}, err
	}
	delay, err := c.heartbeatDelay(ctx, node)
	if err != nil {
		return ChannelProbe{}, err
	}
	if auto {
		// The kernel can change the leaf without a selector write by the app.
		if latest, _, err := c.heartbeatNode(ctx, group); err != nil || latest != node {
			return ChannelProbe{}, err
		}
	}
	return ChannelProbe{Node: node, Delay: delay}, nil
}
