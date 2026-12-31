//go:build gio && !webonly

package nativeui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"proxy-box/internal/configstore"
)

func TestNativeSubscriptionDraftAndProtection(t *testing.T) {
	var p subsPage
	p.edit(configstore.Subscription{})
	f := p.form
	f.address.SetText("ftp://example.com")
	if _, err := f.payload(false); err == nil {
		t.Fatal("accepted invalid subscription")
	}
	f.address.SetText("https://example.com/path?token=private")
	f.interval.SetText("120")
	f.filter.SetText("US|JP")
	body, err := f.payload(false)
	if err != nil || body["name"] != "example.com" || body["updateIntervalMin"] != 120 || body["filter"] != "US|JP" || body["enabled"] != true {
		t.Fatalf("invalid new subscription: %v", err)
	}
	p.edit(configstore.Subscription{ID: "one", Name: "Old", Enabled: true, UpdateIntervalMin: 10})
	p.form.name.SetText("New")
	body, err = p.form.payload(true)
	if err != nil || len(body) != 2 || body["id"] != "one" || body["name"] != "New" {
		t.Fatal("editing redacted subscription changed other fields")
	}
	p.password("enable", configstore.Subscription{})
	f = p.form
	if f.password.Mask == 0 || f.again.Mask == 0 {
		t.Fatal("passwords are visible")
	}
	f.password.SetText("1234567890")
	if f.checkPassword() == nil {
		t.Fatal("missing confirmation")
	}
	f.again.SetText("1234567890")
	if err := f.checkPassword(); err != nil {
		t.Fatal(err)
	}
}

func TestNativeSubscriptionAddRefreshDelete(t *testing.T) {
	created, updated, removed := false, false, false
	u := New(Host{Call: func(_ context.Context, method, path string, body []byte) ([]byte, error) {
		switch method + " " + path {
		case "GET /api/subs":
			if !created || removed {
				return []byte(`{"subscriptions":[]}`), nil
			}
			return []byte(`{"subscriptions":[{"id":"one","name":"Example","enabled":true,"lastError":"下载失败"}]}`), nil
		case "POST /api/subs":
			created = true
			return []byte(`{"ok":true,"subscription":{"id":"one"}}`), nil
		case "POST /api/subs/update":
			if string(body) != `{"id":"one"}` {
				return nil, errors.New("incorrect update scope")
			}
			updated = true
			return nil, errors.New("下载失败")
		case "DELETE /api/subs":
			removed = string(body) == `{"id":"one"}`
			return []byte(`{"ok":true}`), nil
		default:
			return nil, fmt.Errorf("unexpected path %s", path)
		}
	}})
	defer u.cancel()
	u.Go("subs")
	settleNodeJobs(t, u)
	clickNodeControl(t, u, "subs.add")
	u.subs.form.address.SetText("https://example.com")
	clickNodeControl(t, u, "subs.save")
	if !created || !updated || !u.bad || !strings.Contains(u.toast, "已添加") || u.subs.form != nil || len(u.subs.data.Subscriptions) != 1 {
		t.Fatal("failed refresh lost the newly created subscription")
	}
	clickNodeControl(t, u, "subs.one.delete")
	if removed || u.confirm == nil {
		t.Fatal("unexpected immediate deletion")
	}
	u.confirm.fn()
	settleNodeJobs(t, u)
	if !removed || len(u.subs.data.Subscriptions) != 0 {
		t.Fatal("subscription was not removed")
	}
}

func TestNativeSubscriptionCopyRequiresPassword(t *testing.T) {
	u := New(Host{Call: func(_ context.Context, method, path string, body []byte) ([]byte, error) {
		if method == "GET" && path == "/api/subs" {
			return []byte(`{"protected":true,"subscriptions":[{"id":"one","name":"Protected"}]}`), nil
		}
		var req struct{ ID, Action, Password string }
		if err := json.Unmarshal(body, &req); err != nil {
			return nil, err
		}
		if req.ID != "one" || req.Action != "copy" || req.Password != "test-password" {
			return nil, errors.New("密码不正确")
		}
		return []byte(`{"url":"https://example.test/private"}`), nil
	}})
	defer u.cancel()
	u.Go("subs")
	settleNodeJobs(t, u)
	clickNodeControl(t, u, "subs.one.copy")
	u.subs.form.password.SetText("incorrect")
	clickNodeControl(t, u, "subs.save")
	if u.clipboard != "" || u.subs.form.problem == "" {
		t.Fatal("copied link without verification")
	}
	u.subs.form.password.SetText("test-password")
	clickNodeControl(t, u, "subs.save")
	if u.clipboard != "https://example.test/private" || u.subs.form != nil {
		t.Fatal("verified copy failed")
	}
}
