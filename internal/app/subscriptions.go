package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/subscription"
)

// commitSubEdit publishes a URL and its provider together. Other subscriptions
// and completed background refreshes may have changed while fetching the URL.
func (a *appRuntime) commitSubEdit(ctx context.Context, old, next configstore.Subscription, data []byte) (configstore.Subscription, error) {
	a.opMu.Lock()
	defer a.opMu.Unlock()
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		return next, err
	}
	idx := subIndex(subs, old.ID)
	if idx < 0 {
		return next, errors.New("订阅不存在")
	}
	cur := subs[idx]
	if cur.URL != old.URL || cur.UserAgent != old.UserAgent || cur.Enabled != old.Enabled ||
		cur.Name != old.Name || cur.Filter != old.Filter || cur.UpdateIntervalMin != old.UpdateIntervalMin {
		return next, errors.New("订阅已被修改，请刷新后重试")
	}
	var undo func() error
	if data != nil {
		undo, err = a.replaceProvider(next.ID, data)
		if err != nil {
			return next, err
		}
	} else {
		next.NodeCount, next.Usage, next.UpdatedAt, next.LastError = cur.NodeCount, cur.Usage, cur.UpdatedAt, cur.LastError
	}
	subs[idx] = next
	if err = configstore.SaveSubscriptions(subs); err != nil {
		if undo != nil {
			err = errors.Join(err, undo())
		}
		return cur, err
	}
	if err = a.reloadLive(ctx, nil); err != nil {
		subs[idx] = cur
		return cur, errors.Join(err, a.restoreSubscriptions(ctx, subs, undo))
	}
	return next, nil
}

// A timeout can arrive after the controller accepted the new data. Restore
// the old files first, then reapply them even if the HTTP request was canceled.
// Caller holds opMu.
func (a *appRuntime) restoreSubscriptions(ctx context.Context, before []configstore.Subscription, undo func() error) error {
	var rollbackErr error
	if undo != nil {
		rollbackErr = undo()
	}
	if err := errors.Join(rollbackErr, configstore.SaveSubscriptions(before)); err != nil {
		return err
	}
	return a.reapplyLive(ctx)
}

// Caller holds opMu and passes the ID validated by subscription.Fetch.
// An unchanged provider needs neither a write nor an undo operation.
func (a *appRuntime) replaceProvider(id string, data []byte) (func() error, error) {
	path := filepath.Join(a.coreDir, "providers", id+".txt")
	// Compare normalized plaintext, but keep the original on-disk bytes for
	// rollback. A missing or damaged cache still needs a fresh copy.
	if current, err := configstore.ReadProvider(path); err == nil && bytes.Equal(current, data) {
		return nil, nil
	}
	old, err := os.ReadFile(path)
	missing := os.IsNotExist(err)
	if err != nil && !missing {
		return nil, err
	}
	if err := configstore.WriteProvider(path, data); err != nil {
		return nil, err
	}
	return func() error {
		if missing {
			return os.Remove(path)
		}
		return configstore.WriteAtomic(path, old)
	}, nil
}

type subDownload struct {
	sub     configstore.Subscription
	result  subscription.UpdateResult
	data    []byte
	err     error
	skipped bool
}

func (a *appRuntime) fetchSubscription(ctx context.Context, sub configstore.Subscription) *subDownload {
	res, data, err := subscription.Fetch(ctx, sub, a.candidateProxies())
	return &subDownload{sub: sub, result: res, data: data, err: safeSubscriptionError(err)}
}

func (a *appRuntime) updateSubscription(ctx context.Context, sub configstore.Subscription) (configstore.Subscription, error) {
	d := a.fetchSubscription(ctx, sub)
	if err := a.publishDownloads(ctx, []*subDownload{d}); err != nil {
		return d.sub, err
	}
	return d.sub, d.err
}

// Network I/O precedes opMu. Reload once if any provider changed, preserving
// edits made while the downloads were in flight.
func (a *appRuntime) publishDownloads(ctx context.Context, downloads []*subDownload) error {
	a.opMu.Lock()
	refreshCounts, err := a.commitDownloads(ctx, downloads)
	a.opMu.Unlock()
	if refreshCounts {
		a.noteProviderCounts(ctx)
	}
	return err
}

func (a *appRuntime) commitDownloads(ctx context.Context, downloads []*subDownload) (bool, error) {
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		return false, err
	}
	before := append([]configstore.Subscription(nil), subs...)
	var undos []func() error
	rollback := func() error {
		var cause error
		for i := len(undos) - 1; i >= 0; i-- {
			cause = errors.Join(cause, undos[i]())
		}
		return cause
	}
	var changed []int
	dirty := false
	refreshCounts := false
	for _, d := range downloads {
		idx := subIndex(subs, d.sub.ID)
		if idx < 0 {
			d.skipped = true
			continue
		}
		if d.skipped {
			continue
		}
		cur := &subs[idx]
		if cur.URL != d.sub.URL || cur.UserAgent != d.sub.UserAgent {
			d.err = errors.New("订阅地址或请求参数已变更，已丢弃旧下载")
			d.sub = *cur
			continue
		}
		dirty = true
		if d.err == nil {
			undo, err := a.replaceProvider(cur.ID, d.data)
			d.data = nil
			if err != nil {
				return false, errors.Join(err, rollback())
			}
			if undo != nil {
				undos = append(undos, undo)
				changed = append(changed, idx)
				cur.NodeCount = d.result.NodeCount
			}
			// Keep the core's filtered count on a cache hit. The core may
			// have started since the last refresh, so still ask it for counts.
			refreshCounts = true
			cur.Usage, cur.UpdatedAt = d.result.Usage, time.Now()
		} else {
			before[idx].LastError = publicErr(d.err)
		}
		cur.LastError = publicErr(d.err)
		d.sub = *cur
	}
	if !dirty {
		return false, nil
	}
	if err := configstore.SaveSubscriptions(subs); err != nil {
		return false, errors.Join(err, rollback())
	}
	if len(changed) == 0 {
		return refreshCounts, nil
	}
	if err := a.reloadLive(ctx, nil); err != nil {
		for _, i := range changed {
			before[i].LastError = "内核重载失败，未应用本次更新"
		}
		for _, d := range downloads {
			if idx := subIndex(before, d.sub.ID); idx >= 0 {
				d.sub = before[idx]
			}
		}
		return false, errors.Join(err, a.restoreSubscriptions(ctx, before, rollback))
	}
	return true, nil
}

// reloadSubs hot-reloads the running core from the saved subscriptions and returns the stored list.
func (a *appRuntime) reloadSubs(ctx context.Context) ([]configstore.Subscription, error) {
	a.opMu.Lock()
	err := a.reloadLive(ctx, nil)
	a.opMu.Unlock()
	if err != nil {
		return nil, err
	}
	a.noteProviderCounts(ctx)
	return configstore.LoadSubscriptions()
}
