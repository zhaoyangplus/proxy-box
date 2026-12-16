package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"proxy-box/internal/clashscript"
	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/diagnostics"
	"proxy-box/internal/mihomo"
	"proxy-box/internal/web"
)

type chainResult struct {
	OK         bool   `json:"ok"`
	Delay      int64  `json:"delayMs,omitempty"`
	ExitIP     string `json:"exitIP,omitempty"`
	Region     string `json:"region,omitempty"`
	FailedStep int    `json:"failedStep,omitempty"`
	Message    string `json:"message"`
}

func (a *appRuntime) handleChainTest(w http.ResponseWriter, r *http.Request) {
	var c clashscript.Chain
	if err := json.NewDecoder(io.LimitReader(r.Body, 32768)).Decode(&c); err != nil {
		writeUserErr(w, err)
		return
	}
	c.ID = "preview"
	if strings.TrimSpace(c.Name) == "" {
		c.Name = "测试链路"
	}
	if !a.chainProbe.TryLock() {
		writeUserErr(w, errors.New("已有链路正在测试，请稍后重试"))
		return
	}
	defer a.chainProbe.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 35*time.Second)
	defer cancel()
	result, err := a.probeChain(ctx, c, "https://www.cloudflare.com/cdn-cgi/trace")
	if err != nil {
		writeUserErr(w, err)
		return
	}
	web.WriteJSON(w, 200, result)
}

// Copy only referenced caches into a private, temporary core directory. The
// probe has separate ports, selection cache and controller, and never uses TUN.
func (a *appRuntime) probeChain(ctx context.Context, c clashscript.Chain, traceURL string) (chainResult, error) {
	var result chainResult
	epoch := a.routingEpoch.Load()
	view, err := a.validateChain(ctx, c)
	if err != nil {
		if view.FailedStep > 0 {
			return chainResult{FailedStep: view.FailedStep, Message: view.Issue}, nil
		}
		return result, err
	}
	c = view.Chain
	cfg, err := configstore.LoadConfig()
	if err != nil {
		return result, err
	}
	dir, err := os.MkdirTemp("", "proxybox-chain-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(dir)
	bin, specs, err := a.copyChainSources(c, epoch, dir)
	if err != nil {
		return result, err
	}
	secret, err := web.NewSessionToken()
	if err != nil {
		return result, err
	}
	manager := core.NewManager(dir)
	params := core.ConfigParams{Secret: secret, Chains: []clashscript.Chain{c}, MixedPort: 37890, ControllerPort: 37891, AIDedicatedPort: 37892, SpeedTestPort: 37893}
	startCtx, stopStart := context.WithTimeout(ctx, 6*time.Second)
	st, err := manager.Start(startCtx, bin, params, specs)
	stopStart()
	if err != nil {
		return result, errors.New("测试内核启动失败，请检查节点和本机端口")
	}
	defer manager.Stop()
	mc := mihomo.NewClient(fmt.Sprintf("127.0.0.1:%d", st.Ports.Controller), secret)
	providers := make([]string, len(c.Hops))
	for i := range c.Hops {
		providers[i] = core.ChainProvider(c, i)
	}
	nodes, err := mc.ProviderNodes(ctx, providers...)
	if err != nil {
		return result, err
	}
	for i, id := range providers {
		if len(nodes[id]) == 0 {
			result.FailedStep = i + 1
			result.Message = fmt.Sprintf("第 %d 跳节点未加载，请检查订阅或更换节点", i+1)
			return result, nil
		}
	}
	if err := mc.SelectGroupNode(clashscript.SpeedTestGroupName, c.Group()); err != nil {
		return result, errors.New("测试链路不可用，请重新选择节点")
	}
	endpoint := cfg.DelayTestURL
	if endpoint == "" {
		endpoint = mihomo.TestURL
	}
	mc.SetDelayTestURL(endpoint)
	proxy := &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", st.Ports.SpeedTest)}
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}, Timeout: 7 * time.Second}
	start := time.Now()
	_, err = probeRequest(ctx, client, endpoint)
	if err != nil {
		for i, h := range c.Hops {
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			if i == len(c.Hops)-1 || mc.TestGroupPath(ctx, core.ChainStep(c, i)) == 0 {
				result.FailedStep = i + 1
				result.Message = fmt.Sprintf("入口「%s」可能无法连接，请更换入口或检查测试网址", h.Node)
				if i > 0 {
					result.Message = fmt.Sprintf("第 %d 跳可能不通，请检查「%s」到「%s」的连接或测试网址", i+1, c.Hops[i-1].Node, h.Node)
				}
				break
			}
		}
		return result, nil
	}
	result.Delay = max(1, time.Since(start).Milliseconds())
	result.OK = true
	result.Message = "链路连接正常"
	traceCtx, stopTrace := context.WithTimeout(ctx, 4*time.Second)
	defer stopTrace()
	if body, err := probeRequest(traceCtx, client, traceURL); err == nil {
		ip, loc := diagnostics.ParseTrace(body)
		if net.ParseIP(ip) != nil {
			result.ExitIP = ip
			result.Region = loc
		}
	}
	if result.ExitIP == "" {
		result.Message = "链路正常，暂时无法获取出口 IP"
	}
	return result, nil
}

func probeRequest(ctx context.Context, client *http.Client, endpoint string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4096))
}

func (a *appRuntime) copyChainSources(c clashscript.Chain, epoch uint64, dir string) (string, []core.ProviderSpec, error) {
	a.opMu.Lock()
	defer a.opMu.Unlock()
	st := a.core.Status()
	if !st.Running || epoch != a.routingEpoch.Load() {
		return "", nil, errors.New("节点列表已变更，请重新测试")
	}
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		return "", nil, err
	}
	if err := os.Mkdir(filepath.Join(dir, "providers"), 0700); err != nil {
		return "", nil, err
	}
	need := map[string]bool{}
	for _, h := range c.Hops {
		need[h.Provider] = true
	}
	var specs []core.ProviderSpec
	for _, p := range providerSpecs(subs) {
		if !need[p.ID] {
			continue
		}
		path := filepath.Join("providers", p.ID+".txt")
		body, err := os.ReadFile(filepath.Join(a.coreDir, path))
		if err != nil {
			return "", nil, errors.New("找不到本地节点，请更新订阅")
		}
		if err := os.WriteFile(filepath.Join(dir, path), body, 0600); err != nil {
			return "", nil, err
		}
		specs = append(specs, p)
	}
	if len(specs) != len(need) {
		return "", nil, errors.New("订阅已停用，请替换节点")
	}
	return st.BinaryPath, specs, nil
}
