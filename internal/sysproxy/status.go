package sysproxy

import "strings"

// Status describes the desktop's current proxy relative to the running core.
// Never expose proxy addresses, credentials or PAC URLs through the status API.
type Status string

const (
	Active   Status = "active"
	Disabled Status = "disabled"
	Other    Status = "other"
	Unknown  Status = "unknown"
)

func (c *Client) check(port int) Status {
	expected, err := proxyServer("127.0.0.1", port)
	if err != nil || c.reg == nil {
		return Unknown
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	state, err := c.snapshot()
	if err != nil {
		return Unknown
	}
	return state.status(expected)
}

func (b backup) status(expected string) Status {
	if strings.TrimSpace(b.AutoConfigURL.Value) != "" {
		return Other
	}
	if b.ProxyEnable.Value == 0 {
		return Disabled
	}
	if strings.TrimSpace(b.ProxyServer.Value) == "" {
		return Unknown
	}
	// A single matching entry in a protocol-specific configuration does not
	// establish that both HTTP and HTTPS still use the mixed listener.
	http, https := false, false
	for _, part := range strings.Split(b.ProxyServer.Value, ";") {
		part = strings.ToLower(strings.TrimSpace(part))
		if part == "" {
			continue
		}
		protocol, addr, keyed := strings.Cut(part, "=")
		if !keyed {
			addr = part
		}
		if strings.TrimPrefix(strings.TrimSpace(addr), "http://") != expected {
			return Other
		}
		http = http || !keyed || protocol == "http"
		https = https || !keyed || protocol == "https"
	}
	if http && https {
		return Active
	}
	return Other
}
