package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/detector"
	"proxy-box/internal/mihomo"
	"proxy-box/internal/tray"
)

const watchTick = 1200 * time.Millisecond

type liveWatcher struct {
	rt                  *appRuntime
	hub                 *sseHub
	lastScan, lastPorts time.Time
	status              core.Status
	epoch               uint64
	stamp               string
	previous            detector.SystemSnapshot
}

func startLiveWatcher(ctx context.Context, hub *sseHub, _ *tray.Manager, rt *appRuntime) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil || rt == nil || rt.core == nil || hub == nil {
		return
	}
	// Node health and automatic selection have independent deadlines.
	go rt.watchSelection(ctx, core.ProxyGroupName)
	go rt.watchSelection(ctx, mihomo.AIGroupName)

	w := liveWatcher{rt: rt, hub: hub}
	w.check(ctx, time.Now(), detector.FastConfigStamp(), false)
	ticker := time.NewTicker(watchTick)
	defer ticker.Stop()
	for {
		wake := false
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-hub.wakeWatcher:
			wake = true
		case <-rt.visibilityChanged:
			if rt.trayHidden.Load() {
				continue
			}
			wake = true
		}
		if ctx.Err() != nil {
			return
		}
		w.check(ctx, time.Now(), detector.FastConfigStamp(), wake)
	}
}

// The cheap file stamp and in-memory core state stay on the original tick.
// A slower fallback catches changes made outside the app (including selection
// changes by the controller). Reopening the window never waits for that timer.
func (w *liveWatcher) check(ctx context.Context, now time.Time, stamp string, wake bool) {
	rt, hub := w.rt, w.hub
	status, epoch := rt.core.Status(), rt.routingEpoch.Load()
	first := w.lastScan.IsZero()
	changed := stamp != w.stamp || status != w.status || epoch != w.epoch
	fallback := 15 * time.Second
	if !status.Running {
		fallback = 2 * time.Minute
	} else if rt.trayHidden.Load() || !hub.hasClients() {
		fallback = time.Minute
	}
	prevSnap := w.previous
	if !first && !wake && !changed && now.Sub(w.lastScan) < fallback {
		// Three 1.2s ticks, with room for scheduling jitter.
		if rt.serverMode || !status.Running || now.Sub(w.lastPorts) < 3*time.Second {
			return
		}
		w.lastPorts = now
		cfg := prevSnap.AppConfig
		if !cfg.IsAutoSyncEnabled() || len(cfg.EnabledAppIDs()) == 0 || !detector.BuiltinPortsChanged(prevSnap.ActiveClient) {
			return
		}
	}

	curr := rt.snapshot()
	cfg := curr.AppConfig
	if ctx.Err() != nil {
		return
	}
	// Store the pre-scan stamp so an edit during detection is seen next tick.
	w.lastScan, w.lastPorts = now, now
	w.stamp, w.status, w.epoch, w.previous = stamp, status, epoch, curr
	if first && !wake {
		return
	}
	prevClient := prevSnap.ActiveClient
	currClient := curr.ActiveClient

	clientOrPortChanged := currClient.ID != prevClient.ID || currClient.ProxyURL != prevClient.ProxyURL || currClient.DedicatedPortActive != prevClient.DedicatedPortActive || currClient.DedicatedPort != prevClient.DedicatedPort
	profileChanged := currClient.ActiveProfileUID != prevClient.ActiveProfileUID ||
		currClient.ActiveProfileName != prevClient.ActiveProfileName ||
		(currClient.ConfigModUnix != 0 && currClient.ConfigModUnix != prevClient.ConfigModUnix)
	tunChanged := currClient.TunEnabled != prevClient.TunEnabled
	nodeChanged := currClient.ActiveNode != prevClient.ActiveNode
	extNodeChanged := currClient.ExternalNode != prevClient.ExternalNode
	reachChanged := currClient.PortReachable != prevClient.PortReachable

	var reasons []string
	shouldDiag := false

	// 1. Auto-sync IDE proxy ports when active client, mixed port, or dedicated isolated port changes
	if !rt.serverMode && clientOrPortChanged && currClient.PortReachable && cfg.IsAutoSyncEnabled() {
		subs, subErr := configstore.LoadSubscriptions()
		_, reason, err := rt.syncLiveApps(cfg, currClient, subs, subErr)
		if err != nil {
			reasons = append(reasons, err.Error())
		} else if reason != "" {
			reasons = append(reasons, reason)
		}
		shouldDiag = true
	}

	if profileChanged {
		reasons = append(reasons, fmt.Sprintf("检测到订阅/配置更新（%s）", currClient.ActiveProfileName))
		shouldDiag = true
	}

	if tunChanged && len(reasons) == 0 {
		if curr.ActiveClient.TunEnabled {
			reasons = append(reasons, fmt.Sprintf("%s 已切换为 TUN 模式", curr.ActiveClient.Name))
		} else {
			reasons = append(reasons, fmt.Sprintf("%s 已切换为免 TUN 模式", curr.ActiveClient.Name))
		}
	}

	if nodeChanged || reachChanged {
		shouldDiag = true
	}

	anythingChanged := wake || changed || clientOrPortChanged || profileChanged || tunChanged || nodeChanged || extNodeChanged || reachChanged
	if anythingChanged && hub.hasClients() {
		reasonText := strings.Join(reasons, "；")
		hub.broadcast(sseEvent{
			Type:       "sync",
			Reason:     reasonText,
			ShouldDiag: shouldDiag,
			Snapshot:   &curr,
		})
	}
}
