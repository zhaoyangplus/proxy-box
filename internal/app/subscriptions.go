package app

import (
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
	err = configstore.SaveSubscriptions(subs)
	if err == nil {
		err = a.reloadLive(ctx, nil)
		if err != nil {
			subs[idx] = cur
			err = errors.Join(err, configstore.SaveSubscriptions(subs))
		}
	}
	if err != nil && undo != nil {
		err = errors.Join(err, undo())
	}
	return next, err
}

// Caller holds opMu and passes the ID validated by subscription.Fetch.
func (a *appRuntime) replaceProvider(id string, data []byte) (func() error, error) {
	path := filepath.Join(a.coreDir, "providers", id+".txt")
	old, err := os.ReadFile(path)
	missing := os.IsNotExist(err)
	if err != nil && !missing {
		return nil, err
	}
	if err := configstore.WriteAtomic(path, data); err != nil {
		return nil, err
	}
	return func() error {
		if missing {
			return os.Remove(path)
		}
		return configstore.WriteAtomic(path, old)
	}, nil
}

// updateSubscription downloads one subscription, writes its provider file, and stores the node count.
// A download failure is saved on LastError and returned. A save failure is a subPersistError.
// Only the result fields are written back. A subscription deleted during the download stays deleted.
func (a *appRuntime) updateSubscription(ctx context.Context, sub configstore.Subscription) (configstore.Subscription, error) {
	res, data, fetchErr := subscription.Fetch(ctx, sub, a.candidateProxies())
	a.opMu.Lock()
	defer a.opMu.Unlock()
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		return sub, &subPersistError{err: err}
	}
	idx := subIndex(subs, sub.ID)
	if idx < 0 {
		return sub, fetchErr
	}
	cur := subs[idx]
	if cur.URL != sub.URL || cur.UserAgent != sub.UserAgent {
		cur.LastError = "订阅地址或请求参数已变更，已丢弃旧下载"
		return cur, errors.New(cur.LastError)
	}
	var undo func() error
	if fetchErr == nil {
		undo, err = a.replaceProvider(sub.ID, data)
		if err != nil {
			return cur, &subPersistError{err: err}
		}
		cur.NodeCount, cur.Usage, cur.UpdatedAt = res.NodeCount, res.Usage, time.Now()
	}
	cur.LastError = publicErr(fetchErr)
	subs[idx] = cur
	if err := configstore.SaveSubscriptions(subs); err != nil {
		if undo != nil {
			err = errors.Join(err, undo())
		}
		return cur, &subPersistError{err: err}
	}
	return cur, fetchErr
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
