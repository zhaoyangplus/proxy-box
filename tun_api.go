package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"runtime"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/tunservice"
)

func (a *appRuntime) registerTun(mux *http.ServeMux) {
	mux.HandleFunc("/api/tun/status", a.handleTunStatus)
	mux.HandleFunc("/api/tun/service/install", a.handleTunInstall)
	mux.HandleFunc("/api/tun/service/uninstall", a.handleTunUninstall)
	mux.HandleFunc("/api/tun/set", a.handleTunSet)
}

func (a *appRuntime) handleTunStatus(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeUserErr(rw, errors.New("请使用 GET"))
		return
	}
	writeJSON(rw, http.StatusOK, a.tunStatus())
}

func (a *appRuntime) tunStatus() map[string]any {
	settings, _ := configstore.LoadCoreSettings()
	installed, running := false, false
	if a != nil && a.coreDir != "" {
		installed, running = tunservice.Probe(a.coreDir)
	} else if a != nil && a.tunReady != nil {
		installed = a.tunReady()
		running = installed
	}
	mode := "process"
	if runtime.GOOS == "linux" {
		mode = "setcap"
	} else if runtime.GOOS == "darwin" {
		mode = "launchd"
	} else if runtime.GOOS == "windows" {
		mode = "service"
	}
	stack := settings.TunStack
	if stack == "" {
		stack = "mixed"
	}
	msg := "免 TUN 精准模式"
	if settings.TunEnabled {
		msg = "TUN 全协议接管"
	}
	needs := settings.TunEnabled && !running && runtime.GOOS != "linux"
	return map[string]any{
		"ok":               true,
		"enabled":          settings.TunEnabled,
		"stack":            stack,
		"mode":             mode,
		"serviceInstalled": installed,
		"serviceRunning":   running,
		"needsInstall":     needs,
		"message":          msg,
	}
}

func (a *appRuntime) handleTunInstall(rw http.ResponseWriter, r *http.Request) {
	if a == nil || a.installTun == nil {
		writeUserErr(rw, core.ErrTunServiceNotReady)
		return
	}
	if err := a.installTun(); err != nil {
		writeUserErr(rw, err)
		return
	}
	writeJSON(rw, http.StatusOK, a.tunStatus())
}

func (a *appRuntime) handleTunUninstall(rw http.ResponseWriter, r *http.Request) {
	old, _ := configstore.LoadCoreSettings()
	wasRunning := a != nil && a.core != nil && a.core.Status().Running
	if wasRunning && old.TunEnabled {
		_ = a.core.Stop()
	}
	if a != nil && a.uninstallTun != nil {
		if err := a.uninstallTun(); err != nil {
			if wasRunning && old.TunEnabled {
				startCtx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
				_, _, _ = a.StartEnabled(startCtx)
				cancel()
			}
			writeUserErr(rw, err)
			return
		}
	}
	_ = configstore.UpdateCoreSettings(func(s *configstore.CoreSettings) error {
		s.TunEnabled = false
		return nil
	})
	if wasRunning && old.TunEnabled {
		startCtx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
		_, _, _ = a.StartEnabled(startCtx)
		cancel()
		a.notifyTunSync("已切换为免 TUN 精准模式")
	}
	writeJSON(rw, http.StatusOK, a.tunStatus())
}

func (a *appRuntime) notifyTunSync(reason string) {
	if a == nil {
		return
	}
	a.invalidateTrayState()
	if a.hub != nil {
		snap := a.snapshot()
		a.hub.broadcast(sseEvent{
			Type:       "sync",
			Reason:     reason,
			ShouldDiag: true,
			Snapshot:   &snap,
		})
	}
}

func (a *appRuntime) handleTunSet(rw http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool   `json:"enabled"`
		Stack   string `json:"stack"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeUserErr(rw, err)
		return
	}
	if err := a.applyTun(r.Context(), req.Enabled, req.Stack); err != nil {
		writeUserErr(rw, err)
		return
	}
	writeJSON(rw, http.StatusOK, a.tunStatus())
}

func (a *appRuntime) applyTun(ctx context.Context, enabled bool, stack string) error {
	old, err := configstore.LoadCoreSettings()
	if err != nil {
		return err
	}
	if enabled {
		ready := a != nil && a.tunReady != nil && a.tunReady()
		if !ready && runtime.GOOS != "linux" {
			return core.ErrTunServiceNotReady
		}
	}
	if err := configstore.UpdateCoreSettings(func(s *configstore.CoreSettings) error {
		s.TunEnabled = enabled
		if stack != "" {
			s.TunStack = stack
		}
		return nil
	}); err != nil {
		return err
	}
	running := a != nil && a.core != nil && a.core.Status().Running
	if !running {
		return nil
	}
	_ = a.core.Stop()
	startCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	if _, _, err := a.StartEnabled(startCtx); err != nil {
		_ = configstore.UpdateCoreSettings(func(s *configstore.CoreSettings) error {
			s.TunEnabled = old.TunEnabled
			s.TunStack = old.TunStack
			return nil
		})
		if old.Enabled {
			_, _, _ = a.StartEnabled(startCtx)
		}
		return err
	}
	reason := "已切换为免 TUN 精准模式"
	if enabled {
		reason = "TUN 全协议接管已开启"
	}
	a.notifyTunSync(reason)
	return nil
}
