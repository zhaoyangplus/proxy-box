package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/mihomo"
	"proxy-box/internal/web"
)

func (a *appRuntime) optimize(ctx context.Context, group string, automatic, service bool) (*mihomo.OptimizeResult, error) {
	return a.pickWithDelays(ctx, group, automatic, service, nil)
}

func (a *appRuntime) pickWithDelays(ctx context.Context, group string, automatic, service bool, delays map[string]int) (*mihomo.OptimizeResult, error) {
	picker := a.picker(group)
	if !picker.mu.TryLock() {
		return nil, errors.New("已有节点操作进行中")
	}
	defer picker.mu.Unlock()
	cfg, err := configstore.LoadConfig()
	if err != nil {
		return nil, err
	}
	daily := group == "PROXY"
	policy, enabled, manual := cfg.Selection(daily)
	if automatic && (!cfg.BackgroundNetworkPermissions().HealthChecks || !enabled || (policy.RespectManual && manual)) {
		return nil, errors.New("已关闭自动优选")
	}
	mc, err := a.controller()
	if err != nil {
		return nil, err
	}
	mc.SetDelayTestURL(cfg.DelayTestURL)
	opt := mihomo.PickOptions{
		Group:        group,
		CheckService: service && group == mihomo.AIGroupName,
		Automatic:    automatic,
		LastSwitch:   picker.lastSwitch,
		Cooldown:     time.Duration(policy.CooldownMinutes) * time.Minute,
		MinGain:      policy.MinGain,
		Delays:       delays,
		Global:       group == "PROXY" && a.coreMode() == "global",
		Speed:        map[string]float64{},
	}
	for name, s := range a.speedCache() {
		if s.Error == "" && time.Since(time.Unix(s.TestedAt, 0)) < 30*time.Minute {
			opt.Speed[name] = s.SpeedMBps
		}
	}
	res, err := mc.Optimize(ctx, opt)
	if err != nil {
		return nil, err
	}
	if res.Switched {
		picker.lastSwitch = time.Now()
	}
	if !automatic || (manual && res.Switched) {
		if err := configstore.UpdateConfig(func(cfg *configstore.AppConfig) error {
			cfg.SetManualNode(daily, "")
			return nil
		}); err != nil {
			return nil, err
		}
	}
	a.invalidateTrayState()
	return res, nil
}

func (a *appRuntime) handleOptimizeNode(rw http.ResponseWriter, r *http.Request) {
	var req struct {
		Group        string `json:"group"`
		CheckService bool   `json:"checkService"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeUserErr(rw, err)
		return
	}
	if req.Group == "" {
		req.Group = mihomo.AIGroupName
	}
	res, err := a.optimize(r.Context(), req.Group, false, req.CheckService)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	fresh := a.snapshot()
	if a.hub != nil {
		a.hub.broadcast(sseEvent{Type: "sync", Reason: res.Message, ShouldDiag: true, Snapshot: &fresh})
	}
	web.WriteJSON(rw, 200, map[string]any{"ok": true, "result": res, "message": res.Message, "snapshot": fresh})
}
