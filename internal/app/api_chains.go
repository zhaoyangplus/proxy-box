package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	"proxy-box/internal/clashscript"
	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/mihomo"
	"proxy-box/internal/web"
)

type chainView struct {
	clashscript.Chain
	Group      string   `json:"group"`
	Issue      string   `json:"issue,omitempty"`
	FailedStep int      `json:"failedStep,omitempty"`
	Restricted bool     `json:"restricted"`
	Uses       []string `json:"uses,omitempty"`
	TCPOnly    bool     `json:"tcpOnly"`
}

// Some controller versions omit the original dialer from their proxy inventory.
func (a *appRuntime) nodesWithDialer(id string) map[string]bool {
	if a.coreDir == "" || !subIDRe.MatchString(id) {
		return nil
	}
	data, err := configstore.ReadProvider(filepath.Join(a.coreDir, "providers", id+".txt"))
	if err != nil || !bytes.Contains(data, []byte("dialer-proxy")) {
		return nil
	}
	var feed struct {
		Proxies []struct {
			Name   string `yaml:"name"`
			Dialer string `yaml:"dialer-proxy"`
		} `yaml:"proxies"`
	}
	if yaml.Unmarshal(data, &feed) != nil {
		return nil
	}
	out := map[string]bool{}
	for _, p := range feed.Proxies {
		if p.Dialer != "" {
			out[p.Name] = true
		}
	}
	return out
}

func (t *routeTarget) checkProtocol(nested bool) {
	switch strings.ToLower(t.Type) {
	case "http", "socks5", "ss", "shadowsocks", "shadowsocksr", "ssr", "vmess", "vless", "trojan", "snell", "anytls", "ssh":
	case "hysteria", "hysteria2", "tuic", "wireguard":
		t.NeedsUDP = true
	default:
		t.Disabled = "此协议暂不支持链式代理"
	}
	if nested {
		t.Disabled = "该节点已配置中转，不能重复串联"
	}
	if strings.HasPrefix(t.Node, clashscript.ChainPrefix) {
		t.Disabled = "不能嵌套链路"
	}
}

func chainReferences(cfg configstore.AppConfig, id string) []string {
	var refs []string
	if cfg.ChannelChain(true) == id {
		refs = append(refs, "日常代理")
	}
	if cfg.ChannelChain(false) == id {
		refs = append(refs, "专属通道")
	}
	for _, app := range cfg.AppRoutes {
		if app.Policy == "chain" && app.ChainID == id {
			refs = append(refs, firstNonEmpty(app.Name, app.ExeName, app.ID))
		}
	}
	for _, site := range cfg.SiteRoutes {
		if site.Policy == "chain" && site.ChainID == id {
			refs = append(refs, site.Domain)
		}
	}
	return refs
}

func inspectChain(c clashscript.Chain, targets []routeTarget) chainView {
	auto := c.UDPMode == "auto" || c.UDPMode == ""
	// A stored decision is only a startup hint. An incomplete automatic
	// chain remains TCP-only until every current hop reports UDP support.
	c.AutoTCPOnly = auto && (targets != nil || c.AutoTCPOnly)
	v := chainView{Chain: c, Group: c.Group(), TCPOnly: c.UDPMode == "off" || c.AutoTCPOnly}
	if err := c.Validate(); err != nil {
		v.Issue = err.Error()
		return v
	}
	v.Restricted = mihomo.IsRestrictedNodeName(c.Hops[len(c.Hops)-1].Node)
	if targets == nil {
		return v
	}
	udp := true
	for i, h := range c.Hops {
		idx := slices.IndexFunc(targets, func(t routeTarget) bool { return t.Node == h.Node && t.Provider == h.Provider })
		if idx < 0 {
			v.Issue = fmt.Sprintf("第 %d 跳节点缺失，请替换或恢复订阅", i+1)
			v.FailedStep = i + 1
			return v
		}
		node := targets[idx]
		switch {
		case node.Disabled != "":
			v.Issue = node.Disabled
		case node.NeedsUDP && !udp:
			v.Issue = "前面的节点不支持 UDP，无法连接该节点"
		case c.UDPMode == "on" && !node.UDP:
			v.Issue = "该节点不支持 UDP，请更换或选择自动"
		}
		if v.Issue != "" {
			v.FailedStep = i + 1
			return v
		}
		udp = udp && node.UDP
	}
	v.AutoTCPOnly = auto && !udp
	v.TCPOnly = c.UDPMode == "off" || v.AutoTCPOnly
	return v
}

func (a *appRuntime) listChains(ctx context.Context) ([]chainView, error) {
	cfg, err := configstore.LoadConfig()
	if err != nil {
		return nil, err
	}
	var targets []routeTarget
	if len(cfg.ProxyChains) > 0 && a.core != nil && a.core.Status().Running {
		targets, err = a.routeTargets(ctx)
		if err != nil {
			return nil, err
		}
	}
	views := make([]chainView, 0, len(cfg.ProxyChains))
	for _, c := range cfg.ProxyChains {
		v := inspectChain(c, targets)
		v.Uses = chainReferences(cfg, c.ID)
		views = append(views, v)
	}
	return views, nil
}

func (a *appRuntime) validateChain(ctx context.Context, c clashscript.Chain) (chainView, error) {
	if err := c.Validate(); err != nil {
		return chainView{}, err
	}
	targets, err := a.routeTargets(ctx)
	if err != nil {
		return chainView{}, err
	}
	v := inspectChain(c, targets)
	if v.Issue != "" {
		return v, errors.New(v.Issue)
	}
	return v, nil
}

func (a *appRuntime) handleChains(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		views, err := a.listChains(r.Context())
		if err != nil {
			writeUserErr(w, err)
			return
		}
		web.WriteJSON(w, 200, map[string]any{"chains": views})
		return
	}
	var c clashscript.Chain
	if err := json.NewDecoder(io.LimitReader(r.Body, 32768)).Decode(&c); err != nil {
		writeUserErr(w, errors.New("链路数据不完整"))
		return
	}
	create := r.Method == http.MethodPost
	remove := r.Method == http.MethodDelete
	if !create && !remove && r.Method != http.MethodPut {
		http.Error(w, "method", 405)
		return
	}
	if create {
		var key [12]byte
		rand.Read(key[:])
		c.ID = hex.EncodeToString(key[:])
	}
	c.Name = strings.TrimSpace(c.Name)
	if c.UDPMode == "" {
		c.UDPMode = "auto"
	}
	epoch := a.routingEpoch.Load()
	var view chainView
	if !remove {
		c.AutoTCPOnly = false
		var err error
		view, err = a.validateChain(r.Context(), c)
		if err != nil {
			writeUserErr(w, err)
			return
		}
	}
	c.AutoTCPOnly = c.UDPMode == "auto" && view.TCPOnly
	_, err := a.changeRoutes(r.Context(), func(cfg *configstore.AppConfig) error {
		if !remove && epoch != a.routingEpoch.Load() {
			return errors.New("节点列表已变化，请重新确认链路")
		}
		next := slices.Clone(cfg.ProxyChains)
		index := slices.IndexFunc(next, func(x clashscript.Chain) bool { return x.ID == c.ID })
		if !create && index < 0 {
			return errors.New("此链路已删除")
		}
		if remove {
			if refs := chainReferences(*cfg, c.ID); len(refs) > 0 {
				return fmt.Errorf("请先更换以下项目的链路：%s", strings.Join(refs, "、"))
			}
			cfg.ProxyChains = slices.Delete(next, index, index+1)
			return nil
		}
		if view.Restricted && cfg.ChannelChain(false) == c.ID {
			return errors.New("此链路正在用于专属通道，请选择支持的出口地区")
		}
		for _, x := range next {
			if x.ID != c.ID && strings.EqualFold(x.Name, c.Name) {
				return errors.New("已有同名链路，请换一个名称")
			}
		}
		if create {
			next = append(next, c)
		} else {
			next[index] = c
		}
		cfg.ProxyChains = next
		return nil
	})
	if err != nil {
		writeUserErr(w, err)
		return
	}
	a.invalidateTrayState()
	if a.hub != nil {
		a.hub.broadcast(sseEvent{Type: "sync", Reason: "链路已更新"})
	}
	web.WriteJSON(w, 200, map[string]any{"ok": true, "id": c.ID, "group": c.Group()})
}

// Restore explicit chain selections even if mihomo's own selection cache was lost.
func (a *appRuntime) restoreChains() error {
	cfg, err := configstore.LoadConfig()
	if len(cfg.ProxyChains) == 0 {
		return nil
	}
	if err != nil {
		return err
	}
	for _, daily := range []bool{true, false} {
		id := cfg.ChannelChain(daily)
		if id == "" {
			continue
		}
		mc, err := a.controller()
		if err != nil {
			return err
		}
		group := mihomo.AIGroupName
		if daily {
			group = core.ProxyGroupName
		}
		if err := mc.SelectGroupNode(group, clashscript.ChainPrefix+id); err != nil {
			return err
		}
		if daily && a.coreMode() == core.ModeGlobal {
			if err := mc.SelectGroupNode("GLOBAL", core.ProxyGroupName); err != nil {
				return err
			}
		}
	}
	return nil
}
