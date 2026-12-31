package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/mihomo"
	"proxy-box/internal/sysproxy"
	"proxy-box/internal/web"
)

type coreSettingsView struct {
	Enabled         bool   `json:"enabled"`
	MixedPort       int    `json:"mixedPort"`
	ControllerPort  int    `json:"controllerPort"`
	AIDedicatedPort int    `json:"aiDedicatedPort"`
	SpeedTestPort   int    `json:"speedTestPort"`
	Mode            string `json:"mode"`
	BypassCN        bool   `json:"bypassCN"`
	SystemProxy     bool   `json:"systemProxy"`
}

type coreStatusResponse struct {
	OK                bool                     `json:"ok"`
	Running           bool                     `json:"running"`
	PID               int                      `json:"pid"`
	Version           string                   `json:"version"`
	Mode              string                   `json:"mode"`
	MixedPort         int                      `json:"mixedPort"`
	ControllerPort    int                      `json:"controllerPort"`
	AIDedicatedPort   int                      `json:"aiDedicatedPort"`
	SpeedTestPort     int                      `json:"speedTestPort"`
	Settings          coreSettingsView         `json:"settings"`
	SystemProxyActive bool                     `json:"systemProxyActive"`
	SystemProxyStatus sysproxy.Status          `json:"systemProxyStatus,omitempty"`
	ChannelHealth     map[string]channelHealth `json:"channelHealth,omitempty"`
	GeoReady          bool                     `json:"geoReady"`
	GeoDownloading    bool                     `json:"geoDownloading"`
	GeoError          string                   `json:"geoError"`
	Warning           string                   `json:"warning,omitempty"`
}

type modeResponse struct {
	OK     bool   `json:"ok"`
	Mode   string `json:"mode"`
	Global string `json:"global,omitempty"`
}

type sysproxyResponse struct {
	OK          bool `json:"ok"`
	SystemProxy bool `json:"systemProxy"`
}

type importResponse struct {
	OK   bool   `json:"ok"`
	Path string `json:"path"`
}

type browseResponse struct {
	Path string `json:"path"`
}

func viewSettings(s configstore.CoreSettings) coreSettingsView {
	return coreSettingsView{
		Enabled:         s.Enabled,
		MixedPort:       s.MixedPort,
		ControllerPort:  s.ControllerPort,
		AIDedicatedPort: s.AIDedicatedPort,
		SpeedTestPort:   s.SpeedTestPort,
		Mode:            s.Mode,
		BypassCN:        s.BypassCN,
		SystemProxy:     s.SystemProxy,
	}
}

func (a *appRuntime) coreStatusResponse() (coreStatusResponse, error) {
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		return coreStatusResponse{}, err
	}
	st := core.Status{}
	if a != nil && a.core != nil {
		st = a.core.Status()
	}
	mode := settings.Mode
	mixed, ctrl, ai, speed := settings.MixedPort, settings.ControllerPort, settings.AIDedicatedPort, settings.SpeedTestPort
	if st.Mode != "" {
		mode = st.Mode
	}
	if st.Running {
		if st.Ports.Mixed > 0 {
			mixed = st.Ports.Mixed
		}
		if st.Ports.Controller > 0 {
			ctrl = st.Ports.Controller
		}
		if st.Ports.AIDedicated > 0 {
			ai = st.Ports.AIDedicated
		}
		if st.Ports.SpeedTest > 0 {
			speed = st.Ports.SpeedTest
		}
	}
	settings.Mode = mode
	ready, busy, geoErr := false, false, ""
	if a != nil {
		ready, busy, geoErr = a.geoView()
	}
	proxyActive, proxyStatus := a.systemProxyView(st, settings)
	return coreStatusResponse{
		OK:                true,
		Running:           st.Running,
		PID:               st.PID,
		Version:           st.Version,
		Mode:              mode,
		MixedPort:         mixed,
		ControllerPort:    ctrl,
		AIDedicatedPort:   ai,
		SpeedTestPort:     speed,
		Settings:          viewSettings(settings),
		SystemProxyActive: proxyActive,
		SystemProxyStatus: proxyStatus,
		ChannelHealth:     a.channelHealthSnapshot(st.Running),
		GeoReady:          ready,
		GeoDownloading:    busy,
		GeoError:          geoErr,
	}, nil
}

func (a *appRuntime) handleCoreStatus(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Cache-Control", "no-store")
	body, err := a.coreStatusResponse()
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	web.WriteJSON(rw, http.StatusOK, body)
}

func (a *appRuntime) handleCoreStart(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeUserErr(rw, errors.New("请使用 POST"))
		return
	}
	_, warn, err := a.startConfigured(r.Context(), true)
	if err != nil {
		if errors.Is(err, core.ErrAlreadyRunning) {
			body, statusErr := a.coreStatusResponse()
			if statusErr != nil {
				writeUserErr(rw, statusErr)
				return
			}
			web.WriteJSON(rw, http.StatusOK, body)
			return
		}
		if !errors.Is(err, context.Canceled) {
			a.broadcastCore("error", startFailure(err), 0, 0)
		}
		writeErr(rw, errors.New(startFailure(err)))
		return
	}
	body, err := a.coreStatusResponse()
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	body.Warning = warn
	web.WriteJSON(rw, http.StatusOK, body)
}

func (a *appRuntime) handleCoreStop(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeUserErr(rw, errors.New("请使用 POST"))
		return
	}
	if err := a.stopCore(true); err != nil {
		writeUserErr(rw, err)
		return
	}
	web.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true})
}

func (a *appRuntime) handleCoreMode(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodPatch {
		writeUserErr(rw, errors.New("请使用 POST"))
		return
	}
	var req struct {
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeUserErr(rw, err)
		return
	}
	resp, err := a.applyCoreMode(r.Context(), req.Mode)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	web.WriteJSON(rw, http.StatusOK, resp)
}

func (a *appRuntime) applyCoreMode(ctx context.Context, mode string) (modeResponse, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	a.opMu.Lock()
	err := a.core.SwitchMode(ctx, mode)
	if err != nil {
		a.opMu.Unlock()
		return modeResponse{}, err
	}
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		a.opMu.Unlock()
		return modeResponse{}, err
	}
	settings.Mode = mode
	err = configstore.SaveCoreSettings(settings)
	a.opMu.Unlock()
	if err != nil {
		return modeResponse{}, err
	}
	a.invalidateTrayState()
	resp := modeResponse{OK: true, Mode: mode}
	if mode == core.ModeGlobal {
		target, selErr := a.followGlobal()
		if selErr != nil {
			return modeResponse{}, selErr
		}
		resp.Global = target
	}
	return resp, nil
}

func (a *appRuntime) followGlobal() (string, error) {
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		return "", err
	}
	st := a.core.Status()
	mc := mihomo.NewClient(fmt.Sprintf("127.0.0.1:%d", st.Ports.Controller), settings.Secret)
	delayCfg, _ := configstore.LoadConfig()
	mc.SetDelayTestURL(delayCfg.DelayTestURL)
	if !mc.Available() {
		return "", errors.New("未能连接到内置内核")
	}
	target := core.ProxyGroupName
	if res, listErr := mc.ListGroupNodes(core.ProxyGroupName, false); listErr == nil && res != nil && strings.TrimSpace(res.CurrentSelect) != "" {
		target = res.CurrentSelect
	}
	if err := mc.SelectGroupNode("GLOBAL", target); err != nil {
		if target != core.ProxyGroupName {
			if err2 := mc.SelectGroupNode("GLOBAL", core.ProxyGroupName); err2 == nil {
				return core.ProxyGroupName, nil
			}
		}
		return "", err
	}
	return target, nil
}

func (a *appRuntime) handleImportBinary(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeUserErr(rw, errors.New("请使用 POST"))
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeUserErr(rw, err)
		return
	}
	if strings.TrimSpace(req.Path) == "" {
		writeUserErr(rw, errors.New("请选择 mihomo.exe 或 zip 压缩包"))
		return
	}
	path, err := a.importBinary(req.Path, a.coreDir)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	web.WriteJSON(rw, http.StatusOK, importResponse{OK: true, Path: path})
}

func (a *appRuntime) handleBrowseCore(rw http.ResponseWriter, r *http.Request) {
	web.WriteJSON(rw, http.StatusOK, browseResponse{Path: openFileDialogCore()})
}

func (a *appRuntime) handleSysproxySet(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeUserErr(rw, errors.New("请使用 POST"))
		return
	}
	var req struct {
		Enable bool `json:"enable"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeUserErr(rw, err)
		return
	}
	on, err := a.applySystemProxy(req.Enable)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	web.WriteJSON(rw, http.StatusOK, sysproxyResponse{OK: true, SystemProxy: on})
}

func (a *appRuntime) applySystemProxy(enable bool) (bool, error) {
	a.shutdownMu.Lock()
	defer a.shutdownMu.Unlock()
	if enable {
		if a.core == nil || !a.core.Status().Running || a.setProxy == nil {
			return false, errors.New("内核未运行，不能开启系统代理")
		}
		settings, err := configstore.LoadCoreSettings()
		if err != nil {
			return false, err
		}
		port := settings.MixedPort
		if st := a.core.Status(); st.Ports.Mixed > 0 {
			port = st.Ports.Mixed
		}
		if port <= 0 {
			return false, errors.New("内核未运行，不能开启系统代理")
		}
		if err := a.setProxy("127.0.0.1", port, ""); err != nil {
			return false, err
		}
	} else if a.restore != nil {
		if err := a.restore(); err != nil {
			return false, err
		}
	}
	a.proxyActive.Store(enable)
	a.invalidateTrayState()
	if err := configstore.UpdateCoreSettings(func(settings *configstore.CoreSettings) error {
		settings.SystemProxy = enable
		return nil
	}); err != nil {
		return false, err
	}
	return enable, nil
}
