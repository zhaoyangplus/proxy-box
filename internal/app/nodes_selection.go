package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/mihomo"
)

const (
	channelCheckInterval = 15 * time.Second
	groupRetryBackoff    = time.Minute
)

// One per selector. Probes never hold the switch lock, so a manual selection
// can finish even if the previous automatic probe is still in flight.
type channelPicker struct {
	mu         sync.Mutex
	lastSwitch time.Time
}

// Both workers share only the provider lookup table, never selector choices
// or probe results. Reloads and restarts advance the routing epoch.
type probeController struct {
	mu     sync.Mutex
	client *mihomo.Client
	epoch  uint64
	url    string
}

func (a *appRuntime) probeClient(epoch uint64, url string) (*mihomo.Client, error) {
	p := &a.probes
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.client != nil && p.epoch == epoch && p.url == url {
		return p.client, nil
	}
	mc, err := a.controller()
	if err != nil {
		return nil, err
	}
	mc.SetDelayTestURL(url)
	p.client, p.epoch, p.url = mc, epoch, url
	return mc, nil
}

func (a *appRuntime) picker(group string) *channelPicker {
	if group == core.ProxyGroupName {
		return &a.dailyPicker
	}
	return &a.aiPicker
}

type selectionVersion struct {
	epoch    uint64
	switched time.Time
}

func (a *appRuntime) selectionVersion(group string) (selectionVersion, bool) {
	picker := a.picker(group)
	if !picker.mu.TryLock() {
		return selectionVersion{}, false
	}
	defer picker.mu.Unlock()
	return selectionVersion{a.routingEpoch.Load(), picker.lastSwitch}, true
}

// Each worker owns its schedule. The heartbeat does not advance either the
// full-group sampling clock or the regular optimization clock.
type selectionSchedule struct {
	epoch                   uint64
	url, failedNode         string
	probed, picked, checked time.Time
	retryAt, backoffUntil   time.Time
	switched                time.Time
	delays                  map[string]int
}

func (a *appRuntime) watchSelection(ctx context.Context, group string) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var s selectionSchedule
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !a.core.Status().Running {
				s = selectionSchedule{}
				continue
			}
			cfg, err := configstore.LoadConfig()
			if err != nil {
				continue
			}
			a.runSelection(ctx, group, &s, cfg, time.Now)
		}
	}
}

func (a *appRuntime) runSelection(ctx context.Context, group string, s *selectionSchedule, cfg configstore.AppConfig, now func() time.Time) {
	st := a.core.Status()
	if !st.Running || st.Mode == core.ModeDirect || cfg.ChannelChain(group == core.ProxyGroupName) != "" {
		*s = selectionSchedule{}
		a.setChannelHealth(group, "", 0, time.Time{})
		return
	}
	version, ok := a.selectionVersion(group)
	if !ok || ctx.Err() != nil {
		return
	}
	if version.epoch != s.epoch || cfg.DelayTestURL != s.url {
		*s = selectionSchedule{epoch: version.epoch, url: cfg.DelayTestURL}
		a.setChannelHealth(group, "", 0, time.Time{})
	}
	if version.switched != s.switched {
		s.switched = version.switched
		s.failedNode = ""
		s.retryAt, s.backoffUntil = time.Time{}, time.Time{}
		// A manual switch clears health. Check the new incumbent before
		// allowing a cached ranking to bypass its cooldown as "offline".
		if a.channelHealthSnapshot(true)[channelKey(group)].CheckedAt != version.switched {
			s.checked = time.Time{}
		}
	}
	policy, enabled, manual := cfg.Selection(group == core.ProxyGroupName)
	canPick := enabled && !(manual && policy.RespectManual)
	if !canPick {
		s.picked = time.Time{}
	}
	at := now()
	if at.Before(s.retryAt) {
		return
	}
	throttled := at.Before(s.backoffUntil)
	full := !throttled && (s.probed.IsZero() || at.Sub(s.probed) >= time.Duration(policy.DelayMinutes)*time.Minute)
	pick := canPick && !throttled && (s.picked.IsZero() || at.Sub(s.picked) >= time.Duration(policy.OptimizeMinutes)*time.Minute)
	check := s.checked.IsZero() || at.Sub(s.checked) >= channelCheckInterval || s.failedNode != ""
	// A missed heartbeat gets one cheap confirmation for the same node before
	// a fresh group scan. A scheduled group sample can satisfy either check.
	failover := false
	for full || check {
		sample, err := a.probeSelection(ctx, group, s.url, full, version, now)
		if errors.Is(err, errSelectionChanged) || ctx.Err() != nil {
			return
		}
		if err != nil {
			// Controller errors are not evidence that a specific node failed.
			s.retryAt = now().Add(time.Duration(policy.RetrySeconds) * time.Second)
			if full {
				s.backoffUntil = now().Add(groupRetryBackoff)
			}
			return
		}
		s.checked = now()
		if full {
			s.probed, s.delays = s.checked, sample.Delays
			if a.hub != nil && sample.Delays != nil {
				a.hub.broadcast(sseEvent{Type: "latency"})
			}
		}
		if sample.Node == "" {
			// A kernel-managed automatic group may have changed while probing.
			// Start with a fresh group sample once there is a measurable route.
			s.failedNode, s.delays = "", nil
			s.probed = time.Time{}
			s.retryAt = s.checked.Add(channelCheckInterval)
			return
		}
		if sample.Delay > 0 {
			s.failedNode = ""
			if s.delays != nil {
				s.delays[sample.Node] = sample.Delay
			}
			break
		}
		confirmed := s.failedNode == sample.Node
		s.failedNode = sample.Node
		if !canPick || !confirmed || throttled {
			s.retryAt = s.checked.Add(time.Duration(policy.RetrySeconds) * time.Second)
			return
		}
		if full {
			failover, pick = true, true
			break
		}
		full = true
	}
	if !pick || (len(s.delays) == 0 && !failover) || ctx.Err() != nil {
		return
	}
	result, err := a.pickWithDelays(ctx, version, cfg, mihomo.PickOptions{
		Group: group, Automatic: true, Delays: s.delays, FreshDelays: full,
	})
	if errors.Is(err, errSelectionDisabled) || errors.Is(err, errSelectionChanged) || errors.Is(err, mihomo.ErrInactiveRoute) || ctx.Err() != nil {
		s.retryAt = now().Add(time.Duration(policy.RetrySeconds) * time.Second)
		return
	}
	if failover && err == nil && result.Switched {
		result.Reason = "当前节点连续检测失败，已切换至可用节点"
	}
	if err != nil || result.PreviousNode != result.SelectedNode {
		a.recordSelection(group, result, err)
	}
	s.picked = now()
	if err != nil {
		// A whole offline pool must not trigger a group sweep every few seconds.
		s.backoffUntil = s.picked.Add(groupRetryBackoff)
		s.retryAt = s.picked.Add(time.Duration(policy.RetrySeconds) * time.Second)
		s.delays = nil
		s.probed = time.Time{}
		return
	}
	s.failedNode = ""
	if result.Switched && a.hub != nil {
		label := "专属通道"
		if group == core.ProxyGroupName {
			label = "日常代理"
		}
		a.hub.broadcast(sseEvent{Type: "sync", Reason: label + "已优选 " + result.Message, ShouldDiag: true})
	}
}

func (a *appRuntime) probeSelection(ctx context.Context, group, url string, full bool, version selectionVersion, now func() time.Time) (mihomo.ChannelProbe, error) {
	mc, err := a.probeClient(version.epoch, url)
	if err != nil {
		return mihomo.ChannelProbe{}, err
	}
	sample, err := mc.ProbeChannel(ctx, group, full)
	if err != nil || ctx.Err() != nil {
		return mihomo.ChannelProbe{}, err
	}
	cfg, err := configstore.LoadConfig()
	if err != nil {
		return mihomo.ChannelProbe{}, err
	}
	if cfg.DelayTestURL != url {
		return mihomo.ChannelProbe{}, errSelectionChanged
	}
	picker := a.picker(group)
	if !picker.mu.TryLock() {
		return mihomo.ChannelProbe{}, errSelectionChanged
	}
	defer picker.mu.Unlock()
	st := a.core.Status()
	if !st.Running || st.Mode == core.ModeDirect || picker.lastSwitch != version.switched || a.routingEpoch.Load() != version.epoch {
		return mihomo.ChannelProbe{}, errSelectionChanged
	}
	a.saveChannelHealth(group, sample.Node, sample.Delay, now(), version.epoch)
	return sample, nil
}
