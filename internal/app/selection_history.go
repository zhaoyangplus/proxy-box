package app

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"proxy-box/internal/core"
	"proxy-box/internal/mihomo"
	"proxy-box/internal/web"
)

const selectionHistoryLimit = 100

// Keep node names in memory only. The two channel workers and the API run concurrently.
type selectionLog struct {
	mu      sync.Mutex
	health  map[string]channelHealth
	history []selectionRecord
}

type channelHealth struct {
	Node      string    `json:"node"`
	DelayMs   int       `json:"delayMs"`
	CheckedAt time.Time `json:"checkedAt"`
	epoch     uint64
}

type selectionRecord struct {
	At      time.Time `json:"at"`
	Channel string    `json:"channel"`
	From    string    `json:"from"`
	To      string    `json:"to,omitempty"`
	DelayMs int       `json:"delayMs,omitempty"`
	Reason  string    `json:"reason"`
	Count   int       `json:"count"`
}

func channelKey(group string) string {
	if group == core.ProxyGroupName {
		return "daily"
	}
	return "ai"
}

func (a *appRuntime) setChannelHealth(group, node string, delay int, at time.Time) {
	a.saveChannelHealth(group, node, delay, at, a.routingEpoch.Load())
}

func (a *appRuntime) saveChannelHealth(group, node string, delay int, at time.Time, epoch uint64) {
	l := &a.selectionLog
	l.mu.Lock()
	defer l.mu.Unlock()
	if epoch != a.routingEpoch.Load() {
		return
	}
	key := channelKey(group)
	if node == "" || at.IsZero() {
		delete(l.health, key)
		return
	}
	if l.health == nil {
		l.health = make(map[string]channelHealth, 2)
	}
	l.health[key] = channelHealth{Node: node, DelayMs: delay, CheckedAt: at, epoch: epoch}
}

func (a *appRuntime) channelHealthSnapshot(running bool) map[string]channelHealth {
	if !running || a == nil {
		return nil
	}
	l := &a.selectionLog
	l.mu.Lock()
	defer l.mu.Unlock()
	epoch := a.routingEpoch.Load()
	maps.DeleteFunc(l.health, func(_ string, h channelHealth) bool { return h.epoch != epoch })
	return maps.Clone(l.health)
}

// Called only by the automatic picker. Never persist raw controller errors,
// which may include a URL, and omit routine decisions to stay on a healthy node.
func (a *appRuntime) recordSelection(group string, result *mihomo.OptimizeResult, err error) {
	if errors.Is(err, context.Canceled) || (err == nil && (result == nil || !result.Switched)) {
		return
	}
	l := &a.selectionLog
	l.mu.Lock()
	defer l.mu.Unlock()
	entry := selectionRecord{At: time.Now(), Channel: channelKey(group), Count: 1}
	if result != nil {
		entry.From, entry.Reason = result.PreviousNode, result.Reason
	}
	if entry.From == "" {
		entry.From = l.health[entry.Channel].Node
	}
	if err == nil {
		entry.To, entry.DelayMs = result.SelectedNode, result.DelayMs
		if entry.Reason == "" {
			entry.Reason = "自动优选"
		}
	} else {
		if entry.Reason == "" {
			entry.Reason = "未能确认自动切换结果"
		}
		// Merge recurring failures per channel, even if both are offline.
		for i, prev := range l.history {
			if prev.Channel != entry.Channel {
				continue
			}
			if prev.To == "" && prev.From == entry.From && prev.Reason == entry.Reason {
				entry.Count += prev.Count
				l.history = slices.Delete(l.history, i, i+1)
			}
			break
		}
	}
	if len(l.history) == selectionHistoryLimit {
		l.history = l.history[:selectionHistoryLimit-1]
	}
	l.history = slices.Insert(l.history, 0, entry)
}

func (a *appRuntime) handleSelectionHistory(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	l := &a.selectionLog
	l.mu.Lock()
	if r.Method == http.MethodDelete {
		l.history = nil
	}
	records := append([]selectionRecord{}, l.history...)
	l.mu.Unlock()
	web.WriteJSON(w, http.StatusOK, records)
}
