package mihomo

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"proxy-box/internal/clashscript"
)

type PickOptions struct {
	Group        string
	Speed        map[string]float64 // recent completed measurements, MB/s
	CheckService bool
	Automatic    bool
	LastSwitch   time.Time
	Cooldown     time.Duration
	MinGain      int
	// Automatic runs reuse this channel's latest probe instead of forcing
	// its detection interval to match the optimization interval.
	Delays      map[string]int
	FreshDelays bool // the entire group was just measured in this pass
	Global      bool
}

type Rank struct {
	Name    string  `json:"name"`
	Score   float64 `json:"score"`
	Delay   int     `json:"delay"`
	Success int     `json:"success"`
	Samples int     `json:"samples"`
	Jitter  int     `json:"jitter"`
	Speed   float64 `json:"speed,omitempty"`
	Service string  `json:"service,omitempty"`
}

func rankNode(name string, p proxyItem, delay int, opt PickOptions) Rank {
	r := Rank{Name: name, Delay: delay, Speed: opt.Speed[name]}
	// Use the controller's recent probes, including timeouts. Weight recent
	// results more heavily and give an unmeasured line a neutral prior.
	good, total, weight := 1., 1., .85
	prev, jitter, count := delay, 0, 0
	for i := len(p.History) - 1; i >= 0 && r.Samples < 10; i-- {
		d := p.History[i].Delay
		r.Samples++
		total += weight
		if d > 0 {
			r.Success++
			good += weight
			jitter += int(math.Abs(float64(d - prev)))
			count++
			prev = d
		}
		weight *= .85
	}
	if count > 0 {
		r.Jitter = jitter / count
	}
	stability := (good + 2) / (total + 3) * 200 / (200 + float64(r.Jitter))
	latency := 220 / (220 + float64(delay))
	speed := .5
	if r.Speed > 0 {
		speed = r.Speed / (r.Speed + 5)
	}
	if opt.Group == AIGroupName {
		r.Score = 25*latency + 55*stability + 10*speed + 10
		if IsPreferredNodeName(name) {
			r.Score += 1
		}
	} else {
		r.Score = 35*latency + 35*stability + 30*speed
	}
	r.Score = math.Min(100, math.Round(r.Score*10)/10)
	return r
}

func sortRanking(ranks []Rank) {
	sort.SliceStable(ranks, func(i, j int) bool {
		if ranks[i].Score != ranks[j].Score {
			return ranks[i].Score > ranks[j].Score
		}
		if ranks[i].Delay != ranks[j].Delay {
			return ranks[i].Delay < ranks[j].Delay
		}
		return ranks[i].Name < ranks[j].Name
	})
}

// Explicit dedicated-channel picks can check the best few through the
// controller. This is reachability only, not account or model availability.
func (c *Client) checkService(ctx context.Context, ranks []Rank) {
	probe := NewClient(c.httpBase, c.secret)
	probe.SetDelayTestURL("https://api.openai.com/")
	shortlist := ranks[:min(3, len(ranks))]
	providers := make(map[string]string, len(shortlist))
	for _, v := range shortlist {
		providers[v.Name] = c.lookupProvider(v.Name)
	}
	probe.setNodeProviders(providers)
	var wg sync.WaitGroup
	for i := range shortlist {
		name := ranks[i].Name
		wg.Add(1)
		go func() {
			defer wg.Done()
			if probe.testSingleNodeDelay(ctx, name, 3000) > 0 {
				ranks[i].Service = "ok"
			} else {
				ranks[i].Service = "failed"
				ranks[i].Score = math.Max(0, ranks[i].Score-35)
			}
		}()
	}
	wg.Wait()
	sortRanking(ranks)
}

func winner(ranks []Rank, current string, opt PickOptions) (Rank, string) {
	best := ranks[0]
	if opt.CheckService {
		for _, v := range ranks {
			if v.Service == "ok" {
				best = v
				break
			}
		}
	}
	for _, v := range ranks {
		if v.Name != current {
			continue
		}
		if current == best.Name {
			return v, "当前节点表现最佳"
		}
		if v.Service == "failed" && best.Service == "ok" {
			break
		}
		if opt.Automatic && time.Since(opt.LastSwitch) < opt.Cooldown {
			return v, "切换冷却中，保留当前可用节点"
		}
		if opt.Automatic && math.Round((best.Score-v.Score)*10) < float64(opt.MinGain*10) {
			return v, fmt.Sprintf("提升不足 %d 分，保留当前节点", opt.MinGain)
		}
	}
	return best, "根据延迟、稳定性和近期测速综合选择"
}

func candidates(proxies map[string]proxyItem, group string) []string {
	var names []string
	for _, name := range proxies[group].All {
		p, ok := proxies[name]
		if !ok || isGroupType(p.Type) || !selectableNode(name) {
			continue
		}
		if group == AIGroupName && IsRestrictedNodeName(name) {
			continue
		}
		names = append(names, name)
	}
	return names
}

func selectableNode(name string) bool {
	return name != "" && !isDirectOrReject(name) && !strings.EqualFold(name, "COMPATIBLE") &&
		name != clashscript.SpeedTestGroupName && !strings.HasPrefix(name, clashscript.ChainPrefix)
}

func (c *Client) measureGroup(ctx context.Context, group string, proxies map[string]proxyItem, names []string) ([]string, map[string]int, error) {
	probe := delayProbeGroup(proxies, group)
	if _, ok := proxies["⚡ AUTO"]; group == "PROXY" && ok {
		probe = "⚡ AUTO"
	}
	delays, groupErr := c.testGroupDelay(ctx, probe, groupDelayTimeoutMs)
	// Keep the current node inside the fallback probe budget.
	if len(delays) == 0 {
		current, _ := resolveLeafNode(proxies, group, 6)
		for i, name := range names {
			if name == current {
				names[0], names[i] = names[i], names[0]
				break
			}
		}
		names = names[:min(35, len(names))]
		delays = c.testNodesConcurrently(ctx, names, singleNodeDelayMs)
	}
	return names, delays, groupErr
}

var ErrInactiveRoute = errors.New("当前通道未使用可优选的节点")

type ChannelProbe struct {
	Node   string // empty for a direct, rejected or otherwise unmeasurable route
	Delay  int
	Delays map[string]int // populated only by a full group probe
}

// ProbeChannel never switches selectors. A regular group sample also serves
// as the current node's heartbeat, avoiding a duplicate outbound request.
func (c *Client) ProbeChannel(ctx context.Context, group string, full bool) (ChannelProbe, error) {
	if !full {
		ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		return c.heartbeatSample(ctx, group)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	proxies, err := c.getProxies(ctx)
	if err != nil {
		return ChannelProbe{}, err
	}
	g, ok := proxies[group]
	if !ok {
		return ChannelProbe{}, fmt.Errorf("代理组 %s 不存在", group)
	}
	node, _ := resolveLeafNode(proxies, group, 6)
	if !selectableNode(g.Now) || !selectableNode(node) || isGroupType(proxies[node].Type) {
		return ChannelProbe{}, nil
	}
	probe := ChannelProbe{Node: node}
	names := candidates(proxies, group)
	if len(names) == 0 {
		return ChannelProbe{}, nil
	}
	// Leave time to resolve an automatic selector again even when all
	// fallbacks time out. An empty scan then takes the offline backoff.
	scan, stop := context.WithTimeout(ctx, 12*time.Second)
	_, probe.Delays, err = c.measureGroup(scan, group, proxies, names)
	stop()
	probe.Delay = probe.Delays[node]
	if err != nil && probe.Delay <= 0 {
		// A broken controller endpoint must not count as a failed heartbeat.
		// A real group timeout (504) is reported as an empty successful scan.
		return ChannelProbe{}, err
	}
	if ctx.Err() != nil {
		return ChannelProbe{}, ctx.Err()
	}
	if g.Now != node {
		// A URLTest group can change members without an application request.
		latest, err := c.readSelectors(ctx)
		if err != nil {
			return ChannelProbe{}, err
		}
		if active, _ := resolveLeafNode(latest, group, 6); active != node {
			if !selectableNode(active) || !selectableNode(latest[group].Now) || isGroupType(latest[active].Type) {
				return ChannelProbe{}, nil
			}
			probe.Node, probe.Delay = active, probe.Delays[active]
		}
	}
	return probe, nil
}

func (c *Client) Optimize(parent context.Context, opt PickOptions) (*OptimizeResult, error) {
	result, err := c.PrepareSelection(parent, opt)
	if err != nil {
		return result, err
	}
	if err := c.ApplySelection(parent, result, opt.Global); err != nil {
		return nil, err
	}
	return result, nil
}

// PrepareSelection runs the potentially slow probes without holding a selector
// lock. The caller must validate the selection epoch before applying the result.
func (c *Client) PrepareSelection(parent context.Context, opt PickOptions) (*OptimizeResult, error) {
	group := opt.Group
	if group != AIGroupName && group != "PROXY" {
		return nil, fmt.Errorf("未知通道")
	}
	ctx, cancel := context.WithTimeout(parent, 18*time.Second)
	defer cancel()
	proxies, err := c.getProxies(ctx)
	if err != nil {
		return nil, err
	}
	g, ok := proxies[group]
	if !ok {
		return nil, fmt.Errorf("代理组 %s 不存在", group)
	}
	current, _ := resolveLeafNode(proxies, group, 6)
	if opt.Automatic && (!selectableNode(g.Now) || !selectableNode(current) || isGroupType(proxies[current].Type)) {
		return nil, ErrInactiveRoute
	}
	failure := func(reason string) (*OptimizeResult, error) {
		return &OptimizeResult{GroupName: group, PreviousNode: current, Reason: reason}, errors.New(reason)
	}
	names := candidates(proxies, group)
	if len(names) == 0 {
		return failure("当前通道没有可参与优选的节点")
	}
	delays := opt.Delays
	if delays == nil {
		names, delays, _ = c.measureGroup(ctx, group, proxies, names)
	}
	var ranks []Rank
	for _, name := range names {
		if delays[name] > 0 {
			ranks = append(ranks, rankNode(name, proxies[name], delays[name], opt))
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(ranks) == 0 {
		return failure("当前通道没有测试成功的节点，已保留原选择")
	}
	sortRanking(ranks)
	if opt.CheckService && group == AIGroupName {
		c.checkService(ctx, ranks)
		passed := false
		for _, v := range ranks {
			if v.Service == "ok" {
				passed = true
				break
			}
		}
		if !passed {
			return nil, fmt.Errorf("候选节点均未通过 OpenAI 连通性检查，已保留原选择")
		}
	}
	best, reason := winner(ranks, current, opt)
	if opt.Automatic && opt.Delays != nil && !opt.FreshDelays && best.Name != current {
		ranks = c.recheckCandidates(ctx, proxies, ranks, current, opt)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(ranks) == 0 {
			return failure("候选节点均未通过复测，已保留原选择")
		}
		best, reason = winner(ranks, current, opt)
		if best.Name != current {
			reason = "候选节点复测通过，综合评分更高"
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	msg := fmt.Sprintf("%s · %d ms · %.1f 分", best.Name, best.Delay, best.Score)
	return &OptimizeResult{
		GroupName: group, PreviousNode: current, SelectedNode: best.Name, DelayMs: best.Delay,
		TestedCount: len(names), AliveCount: len(ranks), Switched: g.Now != best.Name,
		Message: msg, Reason: reason, Ranking: ranks[:min(5, len(ranks))],
	}, nil
}

// Re-rank only verified alternatives and the current node. In particular, an
// untested fourth candidate must not win just because the top three timed out.
func (c *Client) recheckCandidates(ctx context.Context, proxies map[string]proxyItem, ranks []Rank, current string, opt PickOptions) []Rank {
	var names []string
	var incumbent []Rank
	for _, v := range ranks {
		if v.Name == current {
			incumbent = append(incumbent, v)
		} else if len(names) < 3 {
			names = append(names, v.Name)
		}
	}
	fresh := c.testNodesConcurrently(ctx, names, 3000)
	if len(fresh) == 0 {
		return nil
	}
	checked := incumbent
	for name, delay := range fresh {
		checked = append(checked, rankNode(name, proxies[name], delay, opt))
	}
	sortRanking(checked)
	return checked
}

// ApplySelection only writes and confirms controller state. Keep the local
// operation bounded so manual changes do not wait for a slow network probe.
func (c *Client) ApplySelection(parent context.Context, result *OptimizeResult, global bool) error {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	group := result.GroupName
	if result.Switched {
		if err := c.selectProxy(ctx, group, result.SelectedNode); err != nil {
			return err
		}
	}
	if group == "PROXY" && global {
		if err := c.selectProxy(ctx, "GLOBAL", group); err != nil {
			return err
		}
	}
	actual, err := c.readSelectors(ctx)
	if err != nil {
		return fmt.Errorf("无法确认切换结果，请刷新节点列表")
	}
	if actual[group].Now != result.SelectedNode || (global && group == "PROXY" && actual["GLOBAL"].Now != group) {
		return fmt.Errorf("内核未确认节点选择，请刷新后重试")
	}
	return nil
}
