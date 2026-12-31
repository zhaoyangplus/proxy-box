package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/configurator"
	"proxy-box/internal/desktop"
	"proxy-box/internal/detector"
	"proxy-box/internal/platform"
	"proxy-box/internal/singleinstance"
	"proxy-box/internal/sysproxy"
	"proxy-box/internal/tray"
	"proxy-box/internal/updater"
)

const appWindowTitle = "Proxy Box - 本地代理工作台"

func runDesktop(version string, webMode, restarted bool) {
	native := !webMode && (desktop.Native() || gioDesktop)
	if native {
		runtime.LockOSThread()
	}

	lock, err := singleinstance.Acquire(singleinstance.Options{
		Title:     appWindowTitle,
		Restarted: restarted,
	})
	if errors.Is(err, singleinstance.ErrAlreadyRunning) {
		return
	}
	if err != nil {
		showMessageBox("Proxy Box 启动失败", err.Error(), 0x10)
		return
	}
	defer lock.Release()
	_ = sysproxy.RecoverIfStale(false)
	if settings, err := configstore.LoadCoreSettings(); err == nil && !settings.Enabled {
		_, _ = configurator.RestoreAll()
	}

	appUpdater := updater.New(version)
	hub := newSSEHub()
	rt, err := newAppRuntime(hub)
	if err != nil {
		showMessageBox("Proxy Box 启动失败", err.Error(), 0x10)
		return
	}
	sched := startSubScheduler(rt)
	watchCtx, stopWatch := context.WithCancel(context.Background())
	stopRuntime := sync.OnceFunc(func() {
		stopWatch()
		sched.Stop()
		rt.Shutdown()
	})
	defer stopRuntime()

	if native && gioDesktop {
		runGio(watchCtx, rt, appUpdater, lock, stopRuntime)
		return
	}

	if !native {
		desktop.UseManualPaths()
		srvURL, err := startLocalAPIServer(hub, rt, appUpdater, func() {
			stopRuntime()
			lock.Release()
		}, func() {
			requestUITerminate(nil, lock.Release, os.Exit, 3*time.Second)
		})
		if err != nil {
			showMessageBox("Proxy Box 启动失败", "无法启动本地控制服务: "+err.Error(), 0x10)
			return
		}
		go rt.bootCore()
		go startLiveWatcher(watchCtx, hub, nil, rt)
		if err := desktop.OpenBrowser(srvURL, stopRuntime); err != nil {
			showMessageBox("Proxy Box 启动失败", err.Error(), 0x10)
		}
		return
	}

	dataDir, err := platform.WebViewDataDir()
	if err != nil {
		showMessageBox("Proxy Box 启动失败", err.Error(), 0x10)
		return
	}
	var trayMgr *tray.Manager
	panel := &trayPanel{rt: rt}
	hide := func() bool {
		cfg, _ := configstore.LoadConfig()
		if !cfg.MinimizeToTray || trayMgr == nil {
			return false
		}
		if linux, ok := any(trayMgr).(interface{ Ready() bool }); ok && !linux.Ready() {
			return false
		}
		panel.hide()
		return true
	}
	app, err := desktop.New(desktop.WindowOptions{
		Title:       appWindowTitle,
		Width:       1180,
		Height:      780,
		DataDir:     dataDir,
		OnCloseHide: hide,
	})
	if err != nil {
		if errors.Is(err, desktop.ErrWebViewRuntime) {
			showMessageBox("缺少 WebView2 运行时", "未检测到 Microsoft Edge WebView2 Runtime，请安装后再运行。", 0x10)
			return
		}
		showMessageBox("Proxy Box 启动失败", err.Error(), 0x10)
		return
	}
	defer closeDesktop(app)
	rt.panel = panel
	panel.view = app
	show := func(update bool) {
		app.Dispatch(func() {
			panel.restore(update)
			app.Show()
		})
	}
	lock.SetActivate(func() { show(false) })

	var quitApp *quitSeq
	trayMgr = tray.NewManager(func(menuID int, arg string) {
		if trayMenuCommand(menuID) {
			rt.handleTrayCommand(menuID, arg, trayMgr.NotifyBalloon)
			return
		}
		switch menuID {
		case tray.MenuShowWindow:
			show(false)
		case tray.MenuCheckUpdate:
			show(true)
		case tray.MenuQuit:
			quitApp.run()
		default:
			rt.trayUtility(menuID, trayMgr)
		}
	}, hide)
	if win, ok := any(trayMgr).(interface{ SetOnShow(func()) }); ok {
		win.SetOnShow(func() { panel.restore(false) })
	}

	trayMgr.SetMenu(func() []tray.MenuItem {
		return buildTrayMenu(rt.cachedTrayState())
	})
	trayMgr.SetShutdown(stopRuntime)
	quitApp = &quitSeq{
		shutdown: stopRuntime,
		cleanup:  trayMgr.Cleanup,
		release:  lock.Release,
		win: func() uiQuitter {
			return app
		},
		exit:    os.Exit,
		timeout: 3 * time.Second,
	}

	srvURL, err := startLocalAPIServer(hub, rt, appUpdater, func() {
		stopRuntime()
		lock.Release()
		trayMgr.Cleanup()
	}, func() {
		requestUITerminate(app, lock.Release, os.Exit, 3*time.Second)
	})
	if err != nil {
		showMessageBox("Proxy Box 启动失败", "无法启动本地控制服务: "+err.Error(), 0x10)
		return
	}
	panel.url = srvURL
	go rt.bootCore()
	trayMgr.Start(appWindowTitle)
	defer trayMgr.Cleanup()

	go startLiveWatcher(watchCtx, hub, trayMgr, rt)

	app.Dispatch(func() {
		if h, ok := app.(interface{ Handle() uintptr }); ok {
			trayMgr.AttachMainWindow(h.Handle())
		}
	})
	app.Navigate(srvURL)
	_ = app.Run()
}

func (rt *appRuntime) trayUtility(menuID int, trayMgr *tray.Manager) {
	switch menuID {
	case tray.MenuLaunchAntigrav:
		snap := detector.DetectAll()
		if err := quickSyncAndLaunch("antigravity", false); err != nil {
			trayMgr.NotifyBalloon("启动 Antigravity 失败", err.Error())
		} else {
			trayMgr.NotifyBalloon("已代理启动 Antigravity", fmt.Sprintf("已对接 %s (%s)", snap.ActiveClient.Name, snap.ActiveClient.ProxyURL))
		}
	case tray.MenuLaunchCursor:
		snap := detector.DetectAll()
		if err := quickSyncAndLaunch("cursor", false); err != nil {
			trayMgr.NotifyBalloon("启动 Cursor 失败", err.Error())
		} else {
			trayMgr.NotifyBalloon("已代理启动 Cursor", fmt.Sprintf("已禁用 HTTP/2 并对接 %s (%s)", snap.ActiveClient.Name, snap.ActiveClient.ProxyURL))
		}
	case tray.MenuApplyAll:
		rt.applyEnabledFromTray(trayMgr.NotifyBalloon)
	case tray.MenuRestoreAll:
		msg, err := rt.restoreAllManaged(context.Background())
		if err != nil {
			trayMgr.NotifyBalloon("还原失败", err.Error())
		} else {
			trayMgr.NotifyBalloon("已还原默认配置", msg)
		}
	}
}

func closeDesktop(app desktop.App) {
	c, ok := app.(interface{ Close() })
	if ok {
		c.Close()
	}
}
