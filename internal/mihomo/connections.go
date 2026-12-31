package mihomo

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/maphash"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

type ProviderNode struct {
	Name, Type     string
	UDP, HasDialer bool
	Delay          int
}

// ProviderNodes allows a just-started controller a brief window to load known
// nonempty feeds. Return the actual inventory if a provider stays empty.
func (c *Client) ProviderNodes(ctx context.Context, expected ...string) (map[string][]ProviderNode, error) {
	nodes, err := c.readProviderNodes(ctx)
	for _, wait := range []time.Duration{25 * time.Millisecond, 75 * time.Millisecond, 200 * time.Millisecond} {
		if err != nil || !slices.ContainsFunc(expected, func(id string) bool { return len(nodes[id]) == 0 }) {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
			nodes, err = c.readProviderNodes(ctx)
		}
	}
	return nodes, err
}

func (c *Client) readProviderNodes(ctx context.Context) (map[string][]ProviderNode, error) {
	body, status, err := c.doRequest(ctx, http.MethodGet, "/providers/proxies", nil)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, fmt.Errorf("读取节点失败 (HTTP %d)", status)
	}
	var data providersResponse
	if err = json.Unmarshal(body, &data); err != nil {
		return nil, err
	}
	out := map[string][]ProviderNode{}
	for id, provider := range data.Providers {
		for _, p := range provider.Proxies {
			if !isGroupType(p.Type) && !isDirectOrReject(p.Name) && p.Name != "" {
				node := ProviderNode{Name: p.Name, Type: p.Type, UDP: p.UDP, HasDialer: p.Dialer != ""}
				if len(p.History) > 0 {
					node.Delay = p.History[len(p.History)-1].Delay
				}
				out[id] = append(out[id], node)
			}
		}
	}
	return out, nil
}

// Keep only fields needed by the local UI. In particular do not relay
// inbound credentials, full process paths, source addresses or headers.
type Connection struct {
	ID          string   `json:"id"`
	Process     string   `json:"process"`
	Host        string   `json:"host"`
	Port        string   `json:"port"`
	Network     string   `json:"network"`
	Inbound     string   `json:"inbound"`
	Start       string   `json:"start"`
	Upload      int64    `json:"upload"`
	Download    int64    `json:"download"`
	Chains      []string `json:"chains"`
	ChainName   string   `json:"chainName,omitempty"`
	ChainPath   []string `json:"chainPath,omitempty"`
	Rule        string   `json:"rule"`
	RulePayload string   `json:"rulePayload"`
	RuleID      string   `json:"ruleId,omitempty"`
}

// Distinguish redacted path rules for in-memory statistics only. The seed
// changes on restart so IDs cannot be correlated across sessions.
var ruleIDSeed = maphash.MakeSeed()

type Snapshot struct {
	UploadTotal   int64        `json:"uploadTotal"`
	DownloadTotal int64        `json:"downloadTotal"`
	Connections   []Connection `json:"connections"`
}

func (c *Client) readConnections(ctx context.Context, dest any) error {
	body, status, err := c.doRequest(ctx, http.MethodGet, "/connections", nil)
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("读取连接失败 (HTTP %d)", status)
	}
	if err := json.Unmarshal(body, dest); err != nil {
		return fmt.Errorf("无法解析内核连接数据")
	}
	return nil
}

type ConnectionSummary struct {
	UploadTotal   int64 `json:"uploadTotal"`
	DownloadTotal int64 `json:"downloadTotal"`
	Count         int   `json:"count"`
}

// encoding/json validates each complete value and advances the slice length.
// Zero-sized elements let us count rows without decoding or retaining fields.
type countOnly struct{}

func (*countOnly) UnmarshalJSON(data []byte) error {
	if data[0] != '{' && data[0] != 'n' {
		return fmt.Errorf("无效的连接记录")
	}
	return nil
}

func (c *Client) ConnectionSummary(ctx context.Context) (ConnectionSummary, error) {
	var raw struct {
		UploadTotal, DownloadTotal int64
		Connections                []countOnly
	}
	if err := c.readConnections(ctx, &raw); err != nil {
		return ConnectionSummary{}, err
	}
	return ConnectionSummary{UploadTotal: raw.UploadTotal, DownloadTotal: raw.DownloadTotal, Count: len(raw.Connections)}, nil
}

func (c *Client) Connections(ctx context.Context) (Snapshot, error) {
	var raw struct {
		UploadTotal, DownloadTotal int64
		Connections                []struct {
			Connection
			Metadata struct {
				Host, SniffHost, DestinationIP, Network, Process, ProcessPath, InboundName, Type string
				DestinationPort                                                                  json.Number
			}
		}
	}
	if err := c.readConnections(ctx, &raw); err != nil {
		return Snapshot{}, err
	}
	snap := Snapshot{UploadTotal: raw.UploadTotal, DownloadTotal: raw.DownloadTotal, Connections: make([]Connection, 0, len(raw.Connections))}
	for _, row := range raw.Connections {
		conn, m := row.Connection, row.Metadata
		conn.Host = m.Host
		if conn.Host == "" {
			conn.Host = m.SniffHost
		}
		if conn.Host == "" {
			conn.Host = m.DestinationIP
		}
		name := m.Process
		if name == "" {
			name = m.ProcessPath
		}
		conn.Process = name[strings.LastIndexAny(name, "/\\")+1:]
		conn.Port = m.DestinationPort.String()
		conn.Network = m.Network
		conn.Inbound = m.InboundName
		if conn.Inbound == "" {
			conn.Inbound = m.Type
		}
		conn.RuleID = ""
		rule := strings.ToUpper(strings.TrimSpace(conn.Rule))
		if strings.HasPrefix(rule, "PROCESSPATH") || strings.HasPrefix(rule, "PROCESS-PATH") {
			if conn.RulePayload != "" {
				conn.RuleID = strconv.FormatUint(maphash.String(ruleIDSeed, conn.RulePayload), 16)
			}
			conn.RulePayload = ""
		}
		snap.Connections = append(snap.Connections, conn)
	}
	return snap, nil
}
