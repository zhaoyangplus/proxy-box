package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/mihomo"
	"proxy-box/internal/web"
)

var errSelectionChanged = errors.New("节点或选线设置已变化，请重试")
var errSelectionDisabled = errors.New("已关闭自动优选")

func (a *appRuntime) optimize(ctx context.Context, group string, automatic, service bool) (*mihomo.OptimizeResult, error) {
	version, ok := a.selectionVersion(group)
	if !ok {
		return nil, errors.New("已有节点操作进行中")
	}
	cfg, err := configstore.LoadConfig()
	if err != nil {
		return nil, err
	}
	return a.pickWithDelays(ctx, version, cfg, mihomo.PickOptions{
		Group: group, Automatic: automatic, CheckService: service && group == mihomo.AIGroupName,
	})
}

func (a *appRuntime) pickWithDelays(ctx context.Context, version selectionVersion, cfg configstore.AppConfig, opt mihomo.PickOptions) (*mihomo.OptimizeResult, error) {
	daily := opt.Group == core.ProxyGroupName
	policy, enabled, manual := cfg.Selection(daily)
	if opt.Automatic && (!enabled || (policy.RespectManual && manual)) {
		return nil, errSelectionDisabled
	}
	mc, err := a.controller()
	if err != nil {
		return nil, err
	}
	mc.SetDelayTestURL(cfg.DelayTestURL)
	opt.LastSwitch = version.switched
	opt.Cooldown = time.Duration(policy.CooldownMinutes) * time.Minute
	opt.MinGain = policy.MinGain
	opt.Speed = map[string]float64{}
	for name, s := range a.speedCache() {
		if s.Error == "" && time.Since(time.Unix(s.TestedAt, 0)) < 30*time.Minute {
			opt.Speed[name] = s.SpeedMBps
		}
	}
	res, prepErr := mc.PrepareSelection(ctx, opt)
	// Manual selections and live reloads take precedence over slow probes. Only
	// serialize the local controller write, confirmation and manual-lock update.
	a.opMu.Lock()
	defer a.opMu.Unlock()
	picker := a.picker(opt.Group)
	picker.mu.Lock()
	defer picker.mu.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if picker.lastSwitch != version.switched || a.routingEpoch.Load() != version.epoch || !a.core.Status().Running {
		return nil, errSelectionChanged
	}
	latest, err := configstore.LoadConfig()
	if err != nil {
		return nil, err
	}
	p, on, locked := latest.Selection(daily)
	if latest.DelayTestURL != cfg.DelayTestURL || (opt.Automatic && (p != policy || !on || locked != manual || a.coreMode() == core.ModeDirect)) {
		return nil, errSelectionChanged
	}
	if prepErr != nil {
		return res, prepErr
	}
	if opt.Automatic && res.PreviousNode == res.SelectedNode && !opt.FreshDelays {
		// A cached score is no reason to pin the current member of an auto group.
		res.Switched = false
		return res, nil
	}
	if err := mc.ApplySelection(ctx, res, daily && a.coreMode() == core.ModeGlobal); err != nil {
		return &mihomo.OptimizeResult{PreviousNode: res.PreviousNode}, err
	}
	if res.Switched {
		picker.lastSwitch = time.Now()
		a.setChannelHealth(opt.Group, res.SelectedNode, res.DelayMs, picker.lastSwitch)
	}
	if !opt.Automatic || (manual && res.Switched) {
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
