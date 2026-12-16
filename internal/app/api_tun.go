package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/tunservice"
	"proxy-box/internal/web"
)

func (a *appRuntime) handleTunStatus(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeUserErr(rw, errors.New("请使用 GET"))
		return
	}
	web.WriteJSON(rw, http.StatusOK, a.tunStatus())
}

func (a *appRuntime) tunStatus() map[string]any {
	settings, err := configstore.LoadCoreSettings()
	state := tunservice.Inspect(a.coreDir)
	running := a.core != nil && a.core.Status().Running
	active, known := false, !running
	if running {
		ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
		defer cancel()
		if mc, e := a.controller(); e == nil {
			active, e = mc.TunActive(ctx)
			known = e == nil
		}
	}
	msg := "TUN 已关闭"
	switch {
	case !known:
		msg = "无法确认 TUN 状态"
	case active:
		msg = "TUN 已开启"
	case settings.TunEnabled && !running:
		msg = "TUN 等待内核启动"
	case settings.TunEnabled:
		msg = "TUN 尚未运行"
	}
	return map[string]any{
		"ok":               err == nil,
		"enabled":          settings.TunEnabled,
		"active":           active,
		"activeKnown":      known,
		"coreRunning":      running,
		"stack":            firstNonEmpty(settings.TunStack, "mixed"),
		"mode":             state.Mode,
		"serviceInstalled": state.Installed,
		"serviceRunning":   state.Running,
		"serviceKnown":     state.Known,
		"ready":            state.Ready,
		"needsInstall":     state.Known && !state.Installed && !state.Ready,
		"message":          msg,
	}
}

func (a *appRuntime) handleTunInstall(rw http.ResponseWriter, r *http.Request) {
	if a == nil || a.installTun == nil {
		writeUserErr(rw, core.ErrTunServiceNotReady)
		return
	}
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	if err := a.installTun(); err != nil {
		writeUserErr(rw, err)
		return
	}
	web.WriteJSON(rw, http.StatusOK, a.tunStatus())
}

func (a *appRuntime) handleTunUninstall(rw http.ResponseWriter, r *http.Request) {
	if err := a.changeTun(r.Context(), false, "", true); err != nil {
		writeUserErr(rw, err)
		return
	}
	web.WriteJSON(rw, http.StatusOK, a.tunStatus())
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
	web.WriteJSON(rw, http.StatusOK, a.tunStatus())
}

func (a *appRuntime) applyTun(ctx context.Context, enabled bool, stack string) error {
	return a.changeTun(ctx, enabled, stack, false)
}

// Restore the user's proxies before taking the old listeners offline.
// An uninstalled service cannot be used as a rollback target.
func (a *appRuntime) changeTun(ctx context.Context, enabled bool, stack string, uninstall bool) error {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	old, err := configstore.LoadCoreSettings()
	if err != nil {
		return err
	}
	if uninstall && a.uninstallTun == nil {
		return core.ErrTunServiceNotReady
	}
	if enabled && (a.tunReady == nil || !a.tunReady()) {
		return core.ErrTunServiceNotReady
	}
	restart := a.core != nil && a.core.Status().Running && (!uninstall || old.TunEnabled)
	if restart {
		if err := a.stopRuntimeLocked(); err != nil {
			if !a.core.Status().Running {
				return errors.Join(err, a.recoverTunCore(ctx))
			}
			return err
		}
	}
	if uninstall {
		if err := a.uninstallTun(); err != nil {
			if restart {
				return errors.Join(err, a.recoverTunCore(ctx))
			}
			return err
		}
	}
	if err := configstore.UpdateCoreSettings(func(s *configstore.CoreSettings) error {
		s.TunEnabled = enabled
		if stack != "" {
			s.TunStack = stack
		}
		return nil
	}); err != nil {
		if restart && !uninstall {
			return errors.Join(err, a.recoverTunCore(ctx))
		}
		return err
	}
	if !restart {
		return nil
	}
	if uninstall {
		// The service is already gone. Finish starting the non-TUN core even
		// if the HTTP client disconnected during the uninstall.
		ctx = context.WithoutCancel(ctx)
	}
	if err := a.restartTunCore(ctx); err != nil {
		if uninstall {
			return errors.New("TUN 服务已卸载，但内核重启失败，" + publicErr(err))
		}
		rollbackErr := configstore.UpdateCoreSettings(func(s *configstore.CoreSettings) error {
			s.TunEnabled = old.TunEnabled
			s.TunStack = old.TunStack
			return nil
		})
		if rollbackErr == nil {
			rollbackErr = a.recoverTunCore(ctx)
		}
		if rollbackErr != nil {
			return errors.New("TUN 切换失败，原配置恢复失败，" + publicErr(rollbackErr))
		}
		return err
	}
	reason := "TUN 已关闭"
	if enabled {
		reason = "已请求开启 TUN"
	}
	a.notifyTunSync(reason)
	return nil
}

func (a *appRuntime) recoverTunCore(ctx context.Context) error {
	// Rollback outlives the request, but an explicit stop still takes priority.
	a.mu.Lock()
	stopping := a.pendingStops > 0
	a.mu.Unlock()
	if stopping {
		return nil
	}
	recoverCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	return a.restartTunCore(recoverCtx)
}

func (a *appRuntime) restartTunCore(ctx context.Context) error {
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		return err
	}
	startCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	_, _, err = a.startCore(startCtx, settings)
	if err != nil {
		a.broadcastCore("error", "内核重启失败，"+publicErr(err), 0, 0)
	}
	return err
}
