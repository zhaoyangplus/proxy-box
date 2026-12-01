package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"runtime"
	"sort"
	"strings"

	"proxy-box/internal/appdiscover"
	"proxy-box/internal/configstore"
)

type appRouteView struct {
	appdiscover.DiscoveredApp
	Policy  string `json:"policy"`
	Enabled bool   `json:"enabled"`
}

func (a *appRuntime) registerApps(mux *http.ServeMux) {
	mux.HandleFunc("/api/apps/discover", a.handleAppsDiscover)
	mux.HandleFunc("/api/apps/routes", a.handleAppRoutes)
	mux.HandleFunc("/api/apps/browse", a.handleAppsBrowse)
}

func (a *appRuntime) handleAppsDiscover(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeUserErr(rw, errors.New("请使用 GET"))
		return
	}
	procs, err := appdiscover.Scan()
	if err != nil {
		procs = nil
	}
	cfg, err := configstore.LoadConfig()
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	found := appdiscover.Merge(appdiscover.Aggregate(runtime.GOOS, procs), cfg.AppRoutes)
	saved := map[string]configstore.AppRouteRule{}
	for _, rule := range cfg.AppRoutes {
		saved[rule.ID] = rule
	}
	views := make([]appRouteView, 0, len(found))
	for _, app := range found {
		view := appRouteView{DiscoveredApp: app, Policy: "default"}
		if rule, ok := saved[app.ID]; ok {
			view.Policy = rule.Policy
			view.Enabled = rule.Enabled
		}
		views = append(views, view)
	}
	sort.SliceStable(views, func(i, j int) bool {
		ci := views[i].Enabled && views[i].Policy != "" && views[i].Policy != "default"
		cj := views[j].Enabled && views[j].Policy != "" && views[j].Policy != "default"
		if ci != cj {
			return ci
		}
		if views[i].Running != views[j].Running {
			return views[i].Running
		}
		return strings.ToLower(views[i].Name) < strings.ToLower(views[j].Name)
	})
	writeJSON(rw, http.StatusOK, map[string]any{"ok": true, "apps": views})
}

func (a *appRuntime) handleAppRoutes(rw http.ResponseWriter, r *http.Request) {
	var req configstore.AppRouteRule
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && r.ContentLength != 0 {
			writeUserErr(rw, err)
			return
		}
	}
	req.ID = strings.ToLower(strings.TrimSpace(req.ID))
	if req.ID == "" {
		app, err := appdiscover.FromPath(runtime.GOOS, firstNonEmpty(req.ExeName, req.AppRoot))
		if err != nil {
			writeUserErr(rw, errors.New("缺少应用标识"))
			return
		}
		req.ID = app.ID
		if req.ExeName == "" {
			req.ExeName = app.ExeName
		}
		if req.AppRoot == "" {
			req.AppRoot = app.AppRoot
		}
		if req.MatchMode == "" {
			req.MatchMode = app.MatchMode
		}
		if req.Name == "" {
			req.Name = app.Name
		}
	}
	remove := r.Method == http.MethodDelete || strings.EqualFold(req.Policy, "default")
	if r.Method != http.MethodPost && r.Method != http.MethodPut && r.Method != http.MethodDelete {
		writeUserErr(rw, errors.New("请使用 POST、PUT 或 DELETE"))
		return
	}
	err := configstore.UpdateConfig(func(cfg *configstore.AppConfig) error {
		next := make([]configstore.AppRouteRule, 0, len(cfg.AppRoutes))
		replaced := false
		for _, cur := range cfg.AppRoutes {
			if cur.ID == req.ID {
				if remove {
					replaced = true
					continue
				}
				cur.Name = firstNonEmpty(req.Name, cur.Name)
				cur.ExeName = firstNonEmpty(req.ExeName, cur.ExeName)
				cur.AppRoot = firstNonEmpty(req.AppRoot, cur.AppRoot)
				if req.MatchMode != "" {
					cur.MatchMode = req.MatchMode
				}
				if req.Policy != "" {
					cur.Policy = req.Policy
				}
				cur.Enabled = req.Enabled
				next = append(next, cur)
				replaced = true
				continue
			}
			next = append(next, cur)
		}
		if !replaced && !remove {
			if strings.TrimSpace(req.ExeName) == "" && strings.TrimSpace(req.AppRoot) == "" {
				return errors.New("应用路径不完整")
			}
			if req.Policy == "" {
				req.Policy = "dedicated"
			}
			if req.MatchMode == "" {
				req.MatchMode = "dir"
			}
			req.Enabled = true
			next = append(next, req)
		}
		cfg.AppRoutes = next
		return nil
	})
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	if a != nil && a.core != nil && a.core.Status().Running {
		a.opMu.Lock()
		err = a.reloadLive(r.Context(), nil)
		a.opMu.Unlock()
		if err != nil {
			writeUserErr(rw, err)
			return
		}
	}
	cfg, err := configstore.LoadConfig()
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	writeJSON(rw, http.StatusOK, map[string]any{"ok": true, "appRoutes": cfg.AppRoutes})
}

func (a *appRuntime) handleAppsBrowse(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeUserErr(rw, errors.New("请使用 POST"))
		return
	}
	path := strings.TrimSpace(openFileDialogExe())
	if path == "" {
		writeJSON(rw, http.StatusOK, map[string]any{"ok": false, "manual": true, "message": "当前模式请手动输入应用路径"})
		return
	}
	app, err := appdiscover.FromPath(runtime.GOOS, path)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	writeJSON(rw, http.StatusOK, map[string]any{"ok": true, "app": app})
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
