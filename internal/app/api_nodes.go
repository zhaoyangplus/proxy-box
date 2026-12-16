package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"proxy-box/internal/brand"
	"proxy-box/internal/clashscript"
	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/detector"
	"proxy-box/internal/mihomo"
	"proxy-box/internal/web"
)

type nodeDelayResponse struct {
	OK       bool   `json:"ok"`
	NodeName string `json:"nodeName"`
	DelayMs  int    `json:"delayMs"`
	Tested   bool   `json:"tested"`
}

func (a *appRuntime) handleNodesList(rw http.ResponseWriter, r *http.Request) {
	var req struct {
		TestDelay bool   `json:"testDelay"`
		Group     string `json:"group"`
		Client    string `json:"client"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	snap := a.snapshot()
	client, err := nodeClient(snap, req.Client)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	res, err := listClientGroup(client, req.Group, req.TestDelay)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	if strings.HasPrefix(res.CurrentSelect, clashscript.ChainPrefix) {
		views, e := a.listChains(r.Context())
		if e == nil {
			for _, v := range views {
				if v.Group == res.CurrentSelect {
					res.ChainName = v.Name
					res.ChainIssue = v.Issue
					for _, h := range v.Hops {
						res.ChainPath = append(res.ChainPath, h.Node)
					}
					break
				}
			}
		}
	}
	mergeSpeedCache(res, a.speedCache())
	web.WriteJSON(rw, http.StatusOK, res)
}

func (a *appRuntime) handleNodesTest(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeUserErr(rw, errors.New("请使用 POST"))
		return
	}
	var req struct {
		Client   string `json:"client"`
		NodeName string `json:"nodeName"`
		Provider string `json:"provider"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeUserErr(rw, err)
		return
	}
	name := strings.TrimSpace(req.NodeName)
	if name == "" {
		writeUserErr(rw, errors.New("请指定节点"))
		return
	}
	if req.Provider != "" {
		delay, err := a.providerNodeDelay(r.Context(), req.Provider, req.NodeName)
		if err != nil {
			writeUserErr(rw, err)
			return
		}
		web.WriteJSON(rw, http.StatusOK, nodeDelayResponse{OK: true, NodeName: req.NodeName, DelayMs: delay, Tested: true})
		return
	}
	client, err := nodeClient(a.snapshot(), req.Client)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	mc, err := groupClient(client)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	web.WriteJSON(rw, http.StatusOK, nodeDelayResponse{
		OK:       true,
		NodeName: name,
		DelayMs:  mc.TestNodeDelay(name),
		Tested:   true,
	})
}

func (a *appRuntime) providerNodeDelay(ctx context.Context, provider, name string) (int, error) {
	if !subIDRe.MatchString(provider) || !clashscript.ValidNode(name) {
		return 0, errors.New("请选择有效节点")
	}
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		return 0, err
	}
	specs := providerSpecs(subs)
	for _, spec := range specs {
		if spec.ID != provider {
			continue
		}
		mc, err := a.controller()
		if err != nil {
			return 0, err
		}
		cfg, _ := configstore.LoadConfig()
		mc.SetDelayTestURL(cfg.DelayTestURL)
		return mc.TestProviderNodeDelay(ctx, provider, spec.NodePrefix(len(specs))+name), nil
	}
	return 0, errors.New("订阅已停用或删除，请更换节点")
}

func (a *appRuntime) handleNodesSelect(rw http.ResponseWriter, r *http.Request) {
	var req struct {
		NodeName string `json:"nodeName"`
		Group    string `json:"group"`
		Client   string `json:"client"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeUserErr(rw, err)
		return
	}
	msg, live, fresh, err := a.selectRequestedNode(req.Client, req.Group, req.NodeName)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	web.WriteJSON(rw, http.StatusOK, map[string]any{
		"ok":       true,
		"message":  msg,
		"live":     live,
		"snapshot": fresh,
	})
}

func (a *appRuntime) selectRequestedNode(clientID, group, node string) (string, *mihomo.LiveNodeStatus, detector.SystemSnapshot, error) {
	group = strings.TrimSpace(group)
	node = strings.TrimSpace(node)
	if group == "" {
		group = mihomo.AIGroupName
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()
	var chainName string
	if id, ok := strings.CutPrefix(node, clashscript.ChainPrefix); ok {
		cfg, err := configstore.LoadConfig()
		if err != nil {
			return "", nil, detector.SystemSnapshot{}, err
		}
		c, found := clashscript.FindChain(cfg.ProxyChains, id)
		if !found {
			return "", nil, detector.SystemSnapshot{}, errors.New("找不到此链路")
		}
		v, err := a.validateChain(context.Background(), c)
		if err != nil {
			return "", nil, detector.SystemSnapshot{}, err
		}
		if group == mihomo.AIGroupName && v.Restricted {
			return "", nil, detector.SystemSnapshot{}, errors.New("此出口地区不适用于专属通道")
		}
		chainName = c.Name
	}
	picker := a.picker(group)
	picker.mu.Lock()
	defer picker.mu.Unlock()
	client, err := nodeClient(a.snapshot(), clientID)
	if err != nil {
		return "", nil, detector.SystemSnapshot{}, err
	}
	live, err := a.selectClientGroup(client, group, node)
	if err != nil {
		return "", nil, detector.SystemSnapshot{}, err
	}
	if group == core.ProxyGroupName || group == mihomo.AIGroupName {
		daily := group == core.ProxyGroupName
		manual := strings.TrimSpace(node)
		if (daily && manual == core.BrowsingAutoName) || (!daily && manual == clashscript.AIAutoName) {
			manual = ""
		}
		if err := configstore.UpdateConfig(func(cfg *configstore.AppConfig) error {
			cfg.SetManualNode(daily, manual)
			return nil
		}); err != nil {
			return "", live, detector.SystemSnapshot{}, err
		}
		picker.lastSwitch = time.Now()
	}
	fresh := a.snapshot()
	msg := nodeSelectMessage(group, node, live)
	if chainName != "" {
		msg = "已切换到链路「" + chainName + "」"
	}
	if a.hub != nil {
		a.hub.broadcast(sseEvent{
			Type:       "sync",
			Reason:     msg,
			ShouldDiag: true,
			Snapshot:   &fresh,
		})
	}
	a.invalidateTrayState()
	return msg, live, fresh, nil
}

func nodeClient(snap detector.SystemSnapshot, _ string) (detector.ProxyClientInfo, error) {
	client := snap.ActiveClient
	if client.ID != "builtin" || !client.Running {
		return detector.ProxyClientInfo{}, errors.New("内置内核未运行")
	}
	return client, nil
}

func listClientGroup(client detector.ProxyClientInfo, group string, testDelay bool) (*mihomo.NodeListResult, error) {
	group = strings.TrimSpace(group)
	if group == "" || group == mihomo.AIGroupName {
		return detector.ListClientNodes(client, testDelay)
	}
	mc, err := groupClient(client)
	if err != nil {
		return nil, err
	}
	return mc.ListGroupNodes(group, testDelay)
}

func (a *appRuntime) selectClientGroup(client detector.ProxyClientInfo, group, node string) (*mihomo.LiveNodeStatus, error) {
	node = strings.TrimSpace(node)
	if node == "" {
		return nil, errors.New("请指定节点")
	}
	group = strings.TrimSpace(group)
	if group == "" {
		group = mihomo.AIGroupName
	}
	mc, err := groupClient(client)
	if err != nil {
		return nil, err
	}
	if err := mc.SelectGroupNode(group, node); err != nil {
		return nil, err
	}
	if group == core.ProxyGroupName && a.coreMode() == core.ModeGlobal {
		if err := mc.SelectGroupNode("GLOBAL", node); err != nil {
			if err2 := mc.SelectGroupNode("GLOBAL", core.ProxyGroupName); err2 != nil {
				return nil, err
			}
		}
	}
	live := mc.GetLiveStatus()
	return &live, nil
}

func groupClient(client detector.ProxyClientInfo) (*mihomo.Client, error) {
	mc := mihomo.NewClient(client.ExternalController, client.Secret)
	delayCfg, _ := configstore.LoadConfig()
	mc.SetDelayTestURL(delayCfg.DelayTestURL)
	if !mc.Available() {
		return nil, fmt.Errorf("未能连接到 %s 内核控制接口", client.Name)
	}
	return mc, nil
}

func nodeSelectMessage(group, node string, live *mihomo.LiveNodeStatus) string {
	if group == "" || group == mihomo.AIGroupName {
		resolved := node
		if live != nil && live.ResolvedNode != "" {
			resolved = live.ResolvedNode
		}
		if node == clashscript.AIAutoName {
			return fmt.Sprintf("%s 专属通道已切回自动优选：%s", brand.Current().AppName, resolved)
		}
		return fmt.Sprintf("%s 专属通道已锁定节点：%s", brand.Current().AppName, resolved)
	}
	shown := node
	if node == core.BrowsingAutoName && live != nil && live.ExternalNode != "" {
		shown = live.ExternalNode
	}
	return fmt.Sprintf("已切换 %s 节点：%s", group, shown)
}
