package app

import (
	"net/http"

	"proxy-box/internal/updater"
	"proxy-box/internal/web"
	"proxy-box/ui"
)

func startLocalAPIServer(hub *sseHub, rt *appRuntime, appUpdater *updater.Updater, onBeforeRestart func(), onAfterRestart func()) (string, error) {
	return web.StartLocal(newWebMux(hub, rt, appUpdater, onBeforeRestart, onAfterRestart))
}

func newWebMux(hub *sseHub, rt *appRuntime, appUpdater *updater.Updater, onBeforeRestart, onAfterRestart func()) *http.ServeMux {
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(ui.Files)))
	mux.HandleFunc("/mark.png", handleActiveMark)
	mux.HandleFunc("/api/events", handleEvents(hub))
	mux.HandleFunc("/api/version", handleVersion(appUpdater))
	mux.HandleFunc("/api/snapshot", func(w http.ResponseWriter, r *http.Request) {
		web.WriteJSON(w, http.StatusOK, rt.snapshot())
	})
	if rt != nil {
		rt.registerRuntimeRoutes(mux)
		mux.HandleFunc("/api/diagnostics", rt.handleDiagnostics)
		mux.HandleFunc("/api/optimize-node", rt.handleOptimizeNode)
		if rt.serverMode {
			mux.HandleFunc("/api/save-config", web.RestrictSettings(handleSaveConfig))
			return mux
		}
		mux.HandleFunc("/api/tools/toggle", rt.handleToolsToggle)
		mux.HandleFunc("/api/one-click", rt.handleOneClick)
		mux.HandleFunc("/api/restore-all", rt.handleRestoreAll)
	}
	mux.HandleFunc("/api/launch", handleLaunch)
	mux.HandleFunc("/api/shortcut", handleShortcut)
	mux.HandleFunc("/api/open-backups", handleOpenBackups)
	mux.HandleFunc("/api/open-path", handleOpenPath)
	mux.HandleFunc("/api/browse-exe", handleBrowseExe)
	mux.HandleFunc("/api/save-config", handleSaveConfig)
	mux.HandleFunc("/api/open-url", handleOpenURL)
	registerUpdateRoutes(mux, hub, appUpdater, onBeforeRestart, onAfterRestart)
	return mux
}

// handleActiveMark serves the build profile's mark. Keeping it out of the
// embedded Files set prevents stealth binaries from carrying official artwork.
func handleActiveMark(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/png")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(ui.Mark())
}

// registerRuntimeRoutes exposes core and routing controls on both hosts.
// Operations that modify the local desktop are restricted to the desktop host.
func (a *appRuntime) registerRuntimeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/subs", a.handleSubs)
	mux.HandleFunc("/api/subs/update", a.handleSubsUpdate)
	mux.HandleFunc("/api/subs/protection", a.handleSubscriptionProtection)
	mux.HandleFunc("/api/core/status", a.handleCoreStatus)
	mux.HandleFunc("/api/core/bypass-cn", a.handleBypassCN)
	mux.HandleFunc("/api/core/start", a.handleCoreStart)
	mux.HandleFunc("/api/core/stop", a.handleCoreStop)
	mux.HandleFunc("/api/core/ports", a.handleCorePorts)
	mux.HandleFunc("/api/core/mode", a.handleCoreMode)
	if !a.serverMode {
		mux.HandleFunc("/api/core/import-binary", a.handleImportBinary)
		mux.HandleFunc("/api/browse-core", a.handleBrowseCore)
		mux.HandleFunc("/api/sysproxy/set", a.handleSysproxySet)
		a.registerTun(mux)
	}
	mux.HandleFunc("/api/nodes/list", a.handleNodesList)
	mux.HandleFunc("/api/nodes/select", a.handleNodesSelect)
	mux.HandleFunc("/api/nodes/test", a.handleNodesTest)
	mux.HandleFunc("/api/connections", a.handleConnections)
	a.registerSpeedTest(mux)
	a.registerRouting(mux)
}

func (a *appRuntime) registerRouting(mux *http.ServeMux) {
	mux.HandleFunc("/api/chains", a.handleChains)
	mux.HandleFunc("/api/chains/test", a.handleChainTest)
	mux.HandleFunc("/api/routes/sites", a.handleSites)
	mux.HandleFunc("/api/routes/targets", a.handleRouteTargets)
	mux.HandleFunc("/api/apps/discover", a.handleAppsDiscover)
	mux.HandleFunc("/api/apps/routes", a.handleAppRoutes)
	if !a.serverMode {
		mux.HandleFunc("/api/apps/browse", a.handleAppsBrowse)
	}
}

func (a *appRuntime) registerSpeedTest(mux *http.ServeMux) {
	mux.HandleFunc("/api/speedtest/start", a.handleSpeedTestStart)
	mux.HandleFunc("/api/speedtest/stop", a.handleSpeedTestStop)
	mux.HandleFunc("/api/speedtest/status", a.handleSpeedTestStatus)
}

func (a *appRuntime) registerTun(mux *http.ServeMux) {
	mux.HandleFunc("/api/tun/status", a.handleTunStatus)
	mux.HandleFunc("/api/tun/service/install", a.handleTunInstall)
	mux.HandleFunc("/api/tun/service/uninstall", a.handleTunUninstall)
	mux.HandleFunc("/api/tun/set", a.handleTunSet)
}
