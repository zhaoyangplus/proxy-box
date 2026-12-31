package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/configurator"
	"proxy-box/internal/core"
	"proxy-box/internal/detector"
	"proxy-box/internal/diagnostics"
	"proxy-box/internal/platform"
	"proxy-box/internal/speedtest"
	"proxy-box/internal/sysproxy"
)

type coreController interface {
	Start(ctx context.Context, binaryPath string, params core.ConfigParams, providers []core.ProviderSpec) (core.Status, error)
	Stop() error
	Reload(ctx context.Context, params core.ConfigParams, providers []core.ProviderSpec) error
	SwitchMode(ctx context.Context, mode string) error
	Status() core.Status
}

// Locking:
//
// mu guards cancelStart, pendingStops and the speed runner pointer.
// shutdownMu guards system-proxy enable/restore and Shutdown's restore-then-stop section.
// opMu guards core configuration: mode switches, reloads, subscription list edits, and app switches that reload the core.
//
// lifecycleMu serializes starts, stops and TUN transitions. Cancel before waiting for it.
// Lock order: lifecycleMu, opMu, shutdownMu. mu is independent.
// Binary download, subscription download, controller network checks, and delay tests run outside opMu.
// reloadLive is the one load-settings, copy-live-mode, Reload sequence. Callers hold opMu.
type appRuntime struct {
	serverMode   bool
	hub          *sseHub
	core         coreController
	speed        *speedtest.Runner
	coreDir      string
	restore      func() error
	restoreApps  func() error
	setProxy     func(host string, port int, bypass string) error
	proxyStatus  func(port int) sysproxy.Status
	ensureBinary func(ctx context.Context, coreDir string, proxyURLs []string, onProgress core.ProgressFunc) (string, error)
	importBinary func(srcPath, coreDir string) (string, error)
	proxyURLs    func() []string
	detect       func() detector.SystemSnapshot
	runDiag      func(clientName, proxyHost string, proxyPort int) diagnostics.DiagnosticReport

	mu                    sync.Mutex
	cancelStart           context.CancelFunc
	pendingStops          int
	lifecycleMu           sync.Mutex
	proxyActive           atomic.Bool
	trayHidden            atomic.Bool
	panel                 *trayPanel
	visibilityChanged     chan struct{}
	dailyPicker, aiPicker channelPicker
	selectionLog          selectionLog
	probes                probeController
	routingEpoch          atomic.Uint64
	chainProbe            sync.Mutex
	shutdownMu            sync.Mutex
	opMu                  sync.Mutex

	geoOnce      sync.Once
	geo          *geoCtl
	downloadGeo  func(context.Context, string, string, core.ProgressFunc) error
	preflightGeo func(context.Context, string, string, string) error
	flight       *subFlight
	trayState    trayStateCache
	tunReady     func() bool
	installTun   func() error
	uninstallTun func() error
}

func newAppRuntime(hub *sseHub) (*appRuntime, error) {
	dir, err := platform.CoreDir()
	if err != nil {
		return nil, fmt.Errorf("无法创建内核目录: %w", err)
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("无法解析内核目录: %w", err)
	}
	mgr := core.NewManager(dir)
	a := &appRuntime{
		visibilityChanged: make(chan struct{}, 1),
		hub:               hub,
		core:              mgr,
		coreDir:           dir,
		restore:           sysproxy.Restore,
		restoreApps: func() error {
			_, err := configurator.RestoreAll()
			return err
		},
		setProxy:     sysproxy.Set,
		proxyStatus:  sysproxy.Check,
		ensureBinary: core.EnsureBinary,
		importBinary: core.ImportBinary,
		flight:       newSubFlight(),
	}
	bindCoreExit(a)
	wireTun(a, mgr)
	return a, nil
}

// handleCoreExit runs after mihomo exits by itself. A deliberate Stop does not call it.
func (a *appRuntime) handleCoreExit() {
	if a == nil {
		return
	}
	if a.serverMode {
		a.broadcastCore("error", "内核意外退出，请在总览重新启动", 0, 0)
		return
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()
	a.shutdownMu.Lock()
	defer a.shutdownMu.Unlock()
	err := a.restoreLocked()
	err = errors.Join(err, configstore.UpdateCoreSettings(func(settings *configstore.CoreSettings) error {
		settings.SystemProxy = false
		return nil
	}))
	msg := "内核意外退出，已还原系统代理"
	if err != nil {
		msg = "内核意外退出，代理设置未能完全还原，请检查系统和应用代理"
	}
	a.broadcastCore("error", msg, 0, 0)
	a.invalidateTrayState()
}

// Caller holds shutdownMu. Attempt both restores even if one fails.
func (a *appRuntime) restoreLocked() error {
	var err error
	if a.restore != nil {
		err = a.restore()
	}
	if err == nil {
		a.proxyActive.Store(false)
	}
	if a.restoreApps != nil {
		err = errors.Join(err, a.restoreApps())
	}
	return err
}

func bindCoreExit(a *appRuntime) {
	if a == nil || a.core == nil {
		return
	}
	hook, ok := a.core.(interface{ SetExitHook(func()) })
	if !ok {
		return
	}
	hook.SetExitHook(func() {
		a.lifecycleMu.Lock()
		defer a.lifecycleMu.Unlock()
		// An old exit callback may have queued behind a successful restart.
		if !a.core.Status().Running {
			a.handleCoreExit()
		}
	})
}

// Shutdown preserves the startup preference when quitting the application.
func (a *appRuntime) Shutdown() {
	if a != nil {
		_ = a.stopCore(false)
	}
}

func (a *appRuntime) stopCore(disable bool) error {
	a.mu.Lock()
	a.pendingStops++
	if a.cancelStart != nil {
		a.cancelStart()
	}
	a.mu.Unlock()
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	defer func() {
		a.mu.Lock()
		a.pendingStops--
		a.mu.Unlock()
	}()
	err := a.stopRuntimeLocked()
	if disable {
		err = errors.Join(err, configstore.UpdateCoreSettings(func(s *configstore.CoreSettings) error {
			s.Enabled = false
			return nil
		}))
		a.broadcastCore("stopped", "内核已停止", 0, 0)
	}
	return err
}

// Caller holds lifecycleMu. TUN transitions also use this restore-before-stop sequence.
func (a *appRuntime) stopRuntimeLocked() error {
	a.mu.Lock()
	speed := a.speed
	a.mu.Unlock()
	if speed != nil {
		speed.Stop()
	}
	a.cancelGeo()
	a.opMu.Lock()
	defer a.opMu.Unlock()
	a.shutdownMu.Lock()
	defer a.shutdownMu.Unlock()
	err := a.restoreLocked()
	if a.core != nil {
		err = errors.Join(err, a.core.Stop())
	}
	a.invalidateTrayState()
	return err
}

func (a *appRuntime) bootCore() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if _, _, err := a.StartEnabled(ctx); err != nil && !errors.Is(err, context.Canceled) {
		a.broadcastCore("error", startFailure(err), 0, 0)
	}
}

func (a *appRuntime) StartEnabled(ctx context.Context) (core.Status, string, error) {
	return a.startConfigured(ctx, false)
}

func (a *appRuntime) startConfigured(ctx context.Context, force bool) (core.Status, string, error) {
	a.lifecycleMu.Lock()
	defer a.lifecycleMu.Unlock()
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		return core.Status{}, "", err
	}
	if !force && !settings.Enabled {
		return core.Status{}, "", nil
	}
	if st := a.core.Status(); st.Running {
		return st, "", nil
	}
	if _, err := configstore.LoadSubscriptions(); errors.Is(err, configstore.ErrSubscriptionsLocked) {
		if !force {
			return core.Status{}, "", nil
		}
		return core.Status{}, "", err
	}
	return a.startCore(ctx, settings)
}

// Caller holds lifecycleMu. opMu stays available during downloads and startup.
func (a *appRuntime) startCore(ctx context.Context, settings configstore.CoreSettings) (core.Status, string, error) {
	runCtx, cancel := a.replaceStart(ctx)
	defer cancel()
	if err := runCtx.Err(); err != nil {
		return core.Status{}, "", err
	}

	a.broadcastCore("download", "正在准备内核", 0, 0)
	path, err := a.ensureBinary(runCtx, a.coreDir, a.candidateProxies(), func(downloaded, total int64) {
		a.broadcastCore("download", "正在下载内核", downloaded, total)
	})
	if err != nil {
		return core.Status{}, "", err
	}
	if err := runCtx.Err(); err != nil {
		return core.Status{}, "", err
	}
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		return core.Status{}, "", err
	}
	if err := runCtx.Err(); err != nil {
		return core.Status{}, "", err
	}
	params, specs := a.coreParams(settings), providerSpecs(subs)
	st, err := a.core.Start(runCtx, path, params, specs)
	if err != nil {
		return core.Status{}, "", err
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()
	if err := runCtx.Err(); err != nil {
		return core.Status{}, "", errors.Join(err, a.core.Stop())
	}
	st = a.core.Status()
	if !st.Running {
		return core.Status{}, "", core.ErrNotRunning
	}
	if err := a.syncChainUDP(runCtx, params, specs); err != nil {
		return core.Status{}, "", errors.Join(err, a.core.Stop())
	}
	a.routingEpoch.Add(1)
	settings.Enabled = true
	settings.MixedPort = st.Ports.Mixed
	settings.ControllerPort = st.Ports.Controller
	settings.AIDedicatedPort = st.Ports.AIDedicated
	settings.SpeedTestPort = st.Ports.SpeedTest
	if st.Mode != "" {
		settings.Mode = st.Mode
	}
	var warns []string
	if err := configstore.SaveCoreSettings(settings); err != nil {
		warns = append(warns, "内核已启动，但保存设置失败")
	}
	if err := a.restoreChains(); err != nil {
		return core.Status{}, "", errors.Join(err, a.core.Stop())
	}
	if err := a.applyEnabledTargetsLocked(st.Ports.AIDedicated); err != nil {
		warns = append(warns, "内核已启动，但应用代理未能生效")
	}
	a.kickGeoDownload()
	if !a.serverMode && settings.SystemProxy {
		if err := a.enableSystemProxy(runCtx, st.Ports.Mixed); err != nil {
			warns = append(warns, "内核已启动，但系统代理未能开启")
		}
	}
	warn := strings.Join(warns, "；")
	msg := "内核已启动"
	if warn != "" {
		msg = warn
	}
	a.invalidateTrayState()
	a.routingEpoch.Add(1)
	a.broadcastCore("running", msg, 0, 0)
	return st, warn, nil
}

func (a *appRuntime) replaceStart(parent context.Context) (context.Context, context.CancelFunc) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancelStart != nil {
		a.cancelStart()
	}
	ctx, cancel := context.WithCancel(parent)
	a.cancelStart = cancel
	if a.pendingStops > 0 {
		cancel()
	}
	return ctx, cancel
}

func (a *appRuntime) snapshot() detector.SystemSnapshot {
	if a != nil && a.detect != nil {
		return a.detect()
	}
	return detector.DetectAll()
}
