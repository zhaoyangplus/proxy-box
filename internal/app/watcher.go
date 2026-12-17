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

func startLiveWatcher(ctx context.Context, hub *sseHub, trayMgr *tray.Manager, rt *appRuntime) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return
	}
	prevStamp := detector.FastConfigStamp()
	prevSnap := rt.snapshot()
	go rt.watchSelection(ctx, core.ProxyGroupName)
	go rt.watchSelection(ctx, mihomo.AIGroupName)

	ticker := time.NewTicker(1200 * time.Millisecond)
	defer ticker.Stop()
	tickCount := 0

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if ctx.Err() != nil {
			return
		}
		tickCount++
		currStamp := detector.FastConfigStamp()
		stampChanged := currStamp != prevStamp

		// Run full DetectAll immediately on any config/subscription file change, or every ~3.6s for live node/process changes
		if !stampChanged && tickCount%3 != 0 {
			continue
		}

		curr := rt.snapshot()
		cfg := curr.AppConfig
		if ctx.Err() != nil {
			return
		}
		prevClient := prevSnap.ActiveClient
		currClient := curr.ActiveClient

		clientOrPortChanged := currClient.ID != prevClient.ID || currClient.ProxyURL != prevClient.ProxyURL || currClient.DedicatedPortActive != prevClient.DedicatedPortActive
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

		anythingChanged := stampChanged || clientOrPortChanged || profileChanged || tunChanged || nodeChanged || extNodeChanged || reachChanged
		if anythingChanged {
			prevStamp = detector.FastConfigStamp()
			prevSnap = curr

			reasonText := strings.Join(reasons, "；")
			hub.broadcast(sseEvent{
				Type:       "sync",
				Reason:     reasonText,
				ShouldDiag: shouldDiag && cfg.BackgroundNetworkPermissions().HealthChecks,
				Snapshot:   &curr,
			})
		}
	}
}
