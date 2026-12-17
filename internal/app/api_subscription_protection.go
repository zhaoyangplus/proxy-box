package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"proxy-box/internal/configstore"
	"proxy-box/internal/web"
)

func (a *appRuntime) handleSubscriptionProtection(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		writeUserErr(w, errors.New("请使用 POST"))
		return
	}
	var req struct{ Action, Password, ID string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil || req.Password == "" {
		writeUserErr(w, errors.New("请输入订阅保护密码"))
		return
	}
	if req.Action == "copy" {
		link, err := configstore.ReadProtectedLink(req.ID, req.Password)
		if err != nil {
			writeUserErr(w, err)
			return
		}
		web.WriteJSON(w, 200, map[string]string{"url": link})
		return
	}
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	a.opMu.Lock()
	err := configstore.ChangeSubscriptionProtection(req.Action, req.Password, a.coreDir)
	var warning string
	if err == nil && req.Action != "unlock" && a.core != nil && a.core.Status().Running {
		if reloadErr := a.reloadLive(r.Context(), nil); reloadErr != nil {
			// Protection is already committed. Never revert to plaintext on an
			// interrupted controller request.
			warning = "已更改订阅保护状态，但内核重载失败，请重启内核"
		}
	}
	a.opMu.Unlock()
	if err != nil {
		writeUserErr(w, err)
		return
	}
	a.broadcastSubs()
	web.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "warning": warning})
	if req.Action == "unlock" && a.core != nil {
		go a.bootCore()
	}
}

// Even when updates are unlocked, listing and editing never need the original URL.
func subscriptionView(s configstore.Subscription, protected bool) configstore.Subscription {
	if protected {
		s.URL = ""
		s.UserAgent = ""
	}
	if strings.Contains(s.LastError, "://") {
		s.LastError = "订阅下载失败，请检查网络和订阅链接"
	}
	return s
}

func subscriptionResult(s configstore.Subscription) subResponse {
	return subResponse{OK: true, Subscription: subscriptionView(s, configstore.SubscriptionProtectionEnabled())}
}

// The UI replaces its entire list after both GET and batch refresh. Use the
// same protection state for the response flag and every item in that list.
func subscriptionListView(subs []configstore.Subscription) subsResponse {
	protected := configstore.SubscriptionProtectionEnabled()
	for i, s := range subs {
		subs[i] = subscriptionView(s, protected)
	}
	return subsResponse{Subscriptions: subs, Protected: protected}
}

func safeSubscriptionError(err error) error {
	if err != nil && strings.Contains(err.Error(), "://") {
		return errors.New("订阅下载失败，请检查网络和订阅链接")
	}
	return err
}
