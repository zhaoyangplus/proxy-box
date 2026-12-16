package app

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/subscription"
	"proxy-box/internal/web"
)

var subIDRe = regexp.MustCompile(`^[a-z0-9_-]+$`)

type subsResponse struct {
	Subscriptions []configstore.Subscription `json:"subscriptions"`
	Protected     bool                       `json:"protected,omitempty"`
	Locked        bool                       `json:"locked,omitempty"`
}

type subUpdateItem struct {
	ID    string `json:"id"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

type subsUpdateResponse struct {
	Subscriptions []configstore.Subscription `json:"subscriptions"`
	Results       []subUpdateItem            `json:"results"`
}

type subResponse struct {
	OK           bool                     `json:"ok"`
	Subscription configstore.Subscription `json:"subscription"`
}

func (a *appRuntime) handleSubs(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet:
		subs, err := configstore.LoadSubscriptions()
		if errors.Is(err, configstore.ErrSubscriptionsLocked) {
			web.WriteJSON(rw, http.StatusOK, subsResponse{Subscriptions: []configstore.Subscription{}, Protected: true, Locked: true})
			return
		}
		if err != nil {
			writeUserErr(rw, err)
			return
		}
		web.WriteJSON(rw, http.StatusOK, subsResponse{Subscriptions: subscriptionViews(subs), Protected: configstore.SubscriptionProtectionEnabled()})
	case http.MethodPost:
		a.createSub(rw, r)
	case http.MethodPut:
		a.updateSubFields(rw, r)
	case http.MethodDelete:
		a.deleteSub(rw, r)
	default:
		writeUserErr(rw, errors.New("不支持的请求方法"))
	}
}

func (a *appRuntime) createSub(rw http.ResponseWriter, r *http.Request) {
	var req struct {
		Name              string `json:"name"`
		URL               string `json:"url"`
		UserAgent         string `json:"userAgent"`
		Filter            string `json:"filter"`
		Enabled           *bool  `json:"enabled"`
		UpdateIntervalMin int    `json:"updateIntervalMin"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeUserErr(rw, err)
		return
	}
	if err := validateSubURL(req.URL); err != nil {
		writeUserErr(rw, err)
		return
	}
	id, err := configstore.NewSubscriptionID()
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "订阅"
	}
	sub := configstore.Subscription{
		ID:                id,
		Name:              name,
		URL:               strings.TrimSpace(req.URL),
		UserAgent:         strings.TrimSpace(req.UserAgent),
		Filter:            req.Filter,
		Enabled:           enabled,
		UpdateIntervalMin: nonNegative(req.UpdateIntervalMin),
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	subs = append(subs, sub)
	if err := configstore.SaveSubscriptions(subs); err != nil {
		writeUserErr(rw, err)
		return
	}
	web.WriteJSON(rw, http.StatusOK, subResponse{OK: true, Subscription: subscriptionView(sub)})
}

func (a *appRuntime) updateSubFields(rw http.ResponseWriter, r *http.Request) {
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rawBody, &raw); err != nil {
		writeUserErr(rw, err)
		return
	}
	var id string
	if v, ok := raw["id"]; ok {
		if err := json.Unmarshal(v, &id); err != nil {
			writeUserErr(rw, err)
			return
		}
	}
	id = strings.TrimSpace(id)
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	idx := subIndex(subs, id)
	if idx < 0 {
		writeUserErr(rw, errors.New("订阅不存在"))
		return
	}
	sub := subs[idx]
	if v, ok := raw["name"]; ok {
		if err := json.Unmarshal(v, &sub.Name); err != nil {
			writeUserErr(rw, err)
			return
		}
	}
	if v, ok := raw["url"]; ok {
		var next string
		if err := json.Unmarshal(v, &next); err != nil {
			writeUserErr(rw, err)
			return
		}
		if err := validateSubURL(next); err != nil {
			writeUserErr(rw, err)
			return
		}
		sub.URL = strings.TrimSpace(next)
	}
	if v, ok := raw["userAgent"]; ok {
		var ua string
		if err := json.Unmarshal(v, &ua); err != nil {
			writeUserErr(rw, err)
			return
		}
		sub.UserAgent = strings.TrimSpace(ua)
	}
	if v, ok := raw["filter"]; ok {
		if err := json.Unmarshal(v, &sub.Filter); err != nil {
			writeUserErr(rw, err)
			return
		}
	}
	if v, ok := raw["enabled"]; ok {
		if err := json.Unmarshal(v, &sub.Enabled); err != nil {
			writeUserErr(rw, err)
			return
		}
	}
	if v, ok := raw["updateIntervalMin"]; ok {
		if err := json.Unmarshal(v, &sub.UpdateIntervalMin); err != nil {
			writeUserErr(rw, err)
			return
		}
		sub.UpdateIntervalMin = nonNegative(sub.UpdateIntervalMin)
	}
	var data []byte
	if sub.URL != subs[idx].URL {
		var result subscription.UpdateResult
		result, data, err = subscription.Fetch(r.Context(), sub, a.candidateProxies())
		if err != nil {
			writeUserErr(rw, safeSubscriptionError(err))
			return
		}
		sub.NodeCount, sub.Usage, sub.UpdatedAt, sub.LastError = result.NodeCount, result.Usage, time.Now(), ""
	}
	sub, err = a.commitSubEdit(r.Context(), subs[idx], sub, data)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	a.noteProviderCounts(r.Context())
	web.WriteJSON(rw, http.StatusOK, subResponse{OK: true, Subscription: subscriptionView(sub)})
}

func (a *appRuntime) deleteSub(rw http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		var req struct {
			ID string `json:"id"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
		id = strings.TrimSpace(req.ID)
	}
	if !subIDRe.MatchString(id) {
		writeUserErr(rw, errors.New("订阅标识无效"))
		return
	}
	a.opMu.Lock()
	locked := true
	defer func() {
		if locked {
			a.opMu.Unlock()
		}
	}()
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	idx := subIndex(subs, id)
	if idx < 0 {
		writeUserErr(rw, errors.New("订阅不存在"))
		return
	}
	oldSubs := slices.Clone(subs)
	subs = slices.Delete(subs, idx, idx+1)
	if err := configstore.SaveSubscriptions(subs); err != nil {
		writeUserErr(rw, err)
		return
	}
	if err := a.reloadLive(r.Context(), nil); err != nil {
		writeUserErr(rw, errors.Join(err, a.restoreSubscriptions(r.Context(), oldSubs, nil)))
		return
	}
	_ = os.Remove(filepath.Join(a.coreDir, "providers", id+".txt"))
	a.opMu.Unlock()
	locked = false
	a.noteProviderCounts(r.Context())
	web.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true})
}

func (a *appRuntime) handleSubsUpdate(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		writeUserErr(rw, errors.New("请使用 POST"))
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
	}
	id := strings.TrimSpace(req.ID)
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	var targets []configstore.Subscription
	for _, sub := range subs {
		if (id == "" && sub.Enabled) || (id != "" && sub.ID == id) {
			targets = append(targets, sub)
		}
	}
	if id != "" && len(targets) == 0 {
		writeUserErr(rw, errors.New("订阅不存在"))
		return
	}
	if len(targets) == 0 {
		writeUserErr(rw, errors.New("没有启用的订阅"))
		return
	}
	downloads := make([]*subDownload, 0, len(targets))
	for _, sub := range targets {
		done := a.beginSub(sub.ID)
		if done == nil {
			downloads = append(downloads, &subDownload{sub: sub, err: errors.New("订阅正在更新"), skipped: true})
			continue
		}
		defer done() // keep this subscription reserved through the batch commit
		downloads = append(downloads, a.fetchSubscription(r.Context(), sub))
	}
	if err := a.publishDownloads(r.Context(), downloads); err != nil {
		writeUserErr(rw, err)
		return
	}
	subs, err = configstore.LoadSubscriptions()
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	if id != "" {
		if err := downloads[0].err; err != nil {
			writeUserErr(rw, err)
			return
		}
		if idx := subIndex(subs, id); idx >= 0 {
			web.WriteJSON(rw, http.StatusOK, subResponse{OK: true, Subscription: subscriptionView(subs[idx])})
			return
		}
		writeUserErr(rw, errors.New("订阅已删除"))
		return
	}
	results := make([]subUpdateItem, 0, len(downloads))
	for _, d := range downloads {
		if d.skipped && d.err == nil {
			d.err = errors.New("订阅已删除")
		}
		results = append(results, subUpdateItem{ID: d.sub.ID, OK: d.err == nil, Error: publicErr(d.err)})
	}
	web.WriteJSON(rw, http.StatusOK, subsUpdateResponse{Subscriptions: subscriptionViews(subs), Results: results})
}

func validateSubURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("订阅地址无效，需要 http 或 https 链接")
	}
	return nil
}

func subIndex(subs []configstore.Subscription, id string) int {
	for i := range subs {
		if subs[i].ID == id {
			return i
		}
	}
	return -1
}

func nonNegative(n int) int {
	if n < 0 {
		return 0
	}
	return n
}
