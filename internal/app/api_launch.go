package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"proxy-box/internal/configurator"
	"proxy-box/internal/detector"
	"proxy-box/internal/launcher"
	"proxy-box/internal/web"
)

var detectSnapshot = detector.DetectAll

var launchWithProxy = launcher.LaunchTargetWithProxy

func quickSyncAndLaunch(targetID string, restartIfRunning bool) error {
	snap := detectSnapshot()
	var exePath string
	for _, t := range snap.Targets {
		if t.ID == targetID {
			exePath = t.ExePath
			break
		}
	}
	port := snap.ActiveClient.DedicatedPort
	if port <= 0 {
		port = 27892
	}
	proxyURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	if snap.AppConfig.IsAppEnabled(targetID) {
		_, _ = configurator.ApplyTarget(targetID, proxyURL)
	}
	return launchWithProxy(targetID, exePath, proxyURL, restartIfRunning)
}

func handleLaunch(rw http.ResponseWriter, r *http.Request) {
	var req struct {
		TargetID         string `json:"targetId"`
		RestartIfRunning bool   `json:"restartIfRunning"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(rw, err)
		return
	}
	snap := detector.DetectAll()
	if err := quickSyncAndLaunch(req.TargetID, req.RestartIfRunning); err != nil {
		writeErr(rw, err)
		return
	}
	web.WriteJSON(rw, http.StatusOK, map[string]any{
		"ok":      true,
		"message": fmt.Sprintf("已携带 %s (%s) 代理参数免 TUN 启动 %s", snap.ActiveClient.Name, snap.ActiveClient.ProxyURL, strings.ToUpper(req.TargetID[:1])+req.TargetID[1:]),
	})
}

func handleShortcut(rw http.ResponseWriter, r *http.Request) {
	var req struct {
		TargetID string `json:"targetId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	snap := detector.DetectAll()
	var exePath, title string
	for _, t := range snap.Targets {
		if t.ID == req.TargetID {
			exePath = t.ExePath
			break
		}
	}
	if req.TargetID == "cursor" {
		title = "Cursor (免TUN代理)"
	} else if req.TargetID == "antigravity" {
		title = "Antigravity (免TUN代理)"
	} else if req.TargetID == "codex" {
		title = "Codex (免TUN代理)"
	} else {
		writeErr(rw, fmt.Errorf("不支持的目标类型"))
		return
	}
	lnk, err := launcher.CreateProxyDesktopShortcut(req.TargetID, title, exePath)
	if err != nil {
		writeErr(rw, err)
		return
	}
	web.WriteJSON(rw, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "已在桌面生成快捷方式: " + filepath.Base(lnk),
	})
}

func handleBrowseExe(rw http.ResponseWriter, r *http.Request) {
	p := openFileDialogExe()
	web.WriteJSON(rw, http.StatusOK, map[string]any{"path": p})
}
