//go:build gio && !webonly

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	gio "gioui.org/app"
	"proxy-box/internal/clashscript"
	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/desktop"
	"proxy-box/internal/mihomo"
	"proxy-box/internal/nativeui"
	"proxy-box/internal/singleinstance"
	"proxy-box/internal/tray"
	"proxy-box/internal/updater"
	"proxy-box/internal/web"
)

const gioDesktop = true

// Adapt the existing handlers in process. No listener, cookie or JSON round
// trip through the network is needed to run the native controls.
type nativeResponse struct {
	bytes.Buffer
	header http.Header
	status int
}

func (w *nativeResponse) Header() http.Header { return w.header }
func (w *nativeResponse) WriteHeader(n int)   { w.status = n }

func nativeCall(mux *http.ServeMux) func(context.Context, string, string, []byte) ([]byte, error) {
	return func(ctx context.Context, method, path string, body []byte) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !strings.HasPrefix(path, "/api/") || path == "/api/events" {
			return nil, errors.New("无效请求")
		}
		req, err := http.NewRequestWithContext(ctx, method, path, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		res := &nativeResponse{header: make(http.Header), status: 200}
		mux.ServeHTTP(res, req)
		if res.status/100 != 2 {
			var e struct{ Error string }
			if json.Unmarshal(res.Bytes(), &e) == nil && e.Error != "" {
				return nil, errors.New(e.Error)
			}
			return nil, errors.New("操作失败，请刷新后重试")
		}
		return res.Bytes(), ctx.Err()
	}
}

// Read both channel choices from a single selector snapshot. Never retain
// the entire node catalog just to display the two current exits.
func (a *appRuntime) gioOverview(w http.ResponseWriter, r *http.Request) {
	var result nativeui.Overview
	subs, err := configstore.LoadSubscriptions()
	if err != nil && !errors.Is(err, configstore.ErrSubscriptionsLocked) {
		writeUserErr(w, err)
		return
	}
	result.Locked = errors.Is(err, configstore.ErrSubscriptionsLocked)
	for _, sub := range subs {
		if sub.Enabled {
			result.Feeds++
			result.Nodes += sub.NodeCount
		}
	}
	if mc, err := a.controller(); err == nil {
		ctx, cancel := context.WithTimeout(r.Context(), 1700*time.Millisecond)
		defer cancel()
		choices, err := mc.RouteSnapshot(ctx)
		if err == nil {
			label := func(group string) string {
				c := choices[group]
				if id, ok := strings.CutPrefix(c.Selected, clashscript.ChainPrefix); ok {
					cfg, err := configstore.LoadConfig()
					if chain, found := clashscript.FindChain(cfg.ProxyChains, id); err == nil && found {
						return "链路 · " + chain.Name
					}
				}
				if c.Leaf == "DIRECT" {
					return "直连"
				}
				if c.Leaf == "REJECT" {
					return "连接被阻止"
				}
				return c.Leaf
			}
			result.Daily, result.AI = label(core.ProxyGroupName), label(mihomo.AIGroupName)
		}
	}
	web.WriteJSON(w, 200, result)
}

// The runtime, tray and optional browser listener outlive each Gio window.
// Only a small identity (tab and channel) survives a successful idle close.
type gioSession struct {
	rt         *appRuntime
	host       nativeui.Host
	current    atomic.Pointer[nativeui.Window]
	reopen     chan struct{}
	stopParked atomic.Bool
	mu         sync.Mutex
	timer      *time.Timer
	delay      time.Duration
	retire     func()
}

func (s *gioSession) wake() {
	if w := s.current.Load(); w != nil && !s.rt.trayHidden.Load() {
		w.Wake()
	}
}

func (s *gioSession) visibility(hidden bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rt.trayHidden.Swap(hidden) == hidden {
		return
	}
	select {
	case s.rt.visibilityChanged <- struct{}{}:
	default:
	}
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if hidden {
		select {
		case <-s.reopen:
		default:
		}
		s.stopParked.Store(false)
		s.arm()
	} else {
		select {
		case s.reopen <- struct{}{}:
		default:
		}
		s.wake()
	}
}

func (s *gioSession) arm() {
	if s.retire == nil {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(s.delay, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.timer != timer || !s.rt.trayHidden.Load() || s.current.Load() == nil {
			return
		}
		// The native handler validates visibility again before passing the
		// close to Gio. Recheck after a delay if an unfinished form vetoes it.
		s.retire()
		s.arm()
	})
	s.timer = timer
}

func (s *gioSession) run(ctx context.Context) error {
	var page, channel string
	for {
		w := nativeui.New(s.host)
		if channel != "" {
			w.Channel = channel
		}
		if page != "" {
			w.Go(page)
		}
		s.current.Store(w)
		err := w.Run()
		s.current.Store(nil)
		if err != nil || !w.Parked() {
			return err
		}
		page, channel = w.Page, w.Channel
		w = nil
		// The OS window thread and the UI clock can still own the last
		// frame when DestroyEvent arrives. Give them time to unwind, and
		// skip the trim entirely if the panel is already being reopened.
		select {
		case <-ctx.Done():
			return nil
		case <-s.reopen:
			if s.stopParked.Load() {
				return nil
			}
			continue
		case <-time.After(500 * time.Millisecond):
			debug.FreeOSMemory()
		}
		select {
		case <-ctx.Done():
			return nil
		case <-s.reopen:
			if s.stopParked.Load() {
				return nil
			}
		}
	}
}

func runGio(ctx context.Context, rt *appRuntime, updates *updater.Updater, lock *singleinstance.Lock, stop func()) {
	// Only open a browser listener if the user explicitly requests the Web UI.
	mux := newWebMux(rt.hub, rt, updates, nil, nil)
	private := http.NewServeMux()
	private.HandleFunc("/api/gio/overview", rt.gioOverview)
	private.Handle("/", mux)
	var browserURL string
	var browserMu sync.Mutex
	openWeb := func() error {
		browserMu.Lock()
		defer browserMu.Unlock()
		if browserURL == "" {
			target, err := web.StartLocal(mux)
			if err != nil {
				return err
			}
			browserURL = target
		}
		return desktop.OpenPanel(browserURL)
	}
	session := &gioSession{rt: rt, reopen: make(chan struct{}, 1), delay: 30 * time.Second}
	var manager *tray.Manager
	hasTray := runtime.GOOS == "windows"
	var retiring func() bool
	if hasTray {
		manager = tray.NewManager(func(id int, arg string) {
			switch id {
			case tray.MenuShowWindow:
				manager.ShowMainWindow()
			case tray.MenuQuit:
				session.stopParked.Store(true)
				manager.ShowMainWindow()
				if w := session.current.Load(); w != nil {
					w.RequestQuit()
				}
			default:
				if trayMenuCommand(id) {
					rt.handleTrayCommand(id, arg, manager.NotifyBalloon)
				} else {
					rt.trayUtility(id, manager)
				}
				session.wake()
			}
		}, func() bool {
			cfg, err := configstore.LoadConfig()
			window := session.current.Load()
			if err != nil || !cfg.MinimizeToTray || window == nil || window.Exiting() {
				return false
			}
			session.visibility(true)
			return true
		})
		manager.SetMenu(func() []tray.MenuItem {
			return slices.DeleteFunc(buildTrayMenu(rt.cachedTrayState()), func(m tray.MenuItem) bool { return m.ID == tray.MenuCheckUpdate })
		})
		if m, ok := any(manager).(interface {
			SetOnShow(func())
			UseNativeClose()
			RetireHidden()
			Retiring() bool
		}); ok {
			m.UseNativeClose()
			session.retire = m.RetireHidden
			retiring = m.Retiring
			m.SetOnShow(func() { session.visibility(false) })
		}
		manager.SetShutdown(stop)
	}
	session.host = nativeui.Host{Title: appWindowTitle, Version: updates.CurrentVersion, Call: nativeCall(private), OpenWeb: openWeb, Tray: hasTray,
		Hidden: rt.trayHidden.Load, Retiring: retiring, Attach: func(h uintptr) {
			if hasTray {
				manager.AttachMainWindow(h)
			}
		}}
	show := func() {
		if hasTray {
			manager.ShowMainWindow()
		} else if window := session.current.Load(); window != nil {
			window.Raise()
		}
	}
	lock.SetActivate(show)
	if hasTray {
		manager.Start(appWindowTitle)
	}
	go rt.bootCore()
	go startLiveWatcher(ctx, rt.hub, manager, rt)
	// Coalesce native refreshes on the Gio event loop. Notifications are
	// independent from browser sessions and from the real-time traffic timer.
	events := rt.hub.subscribe()
	go func() {
		defer rt.hub.unsubscribe(events)
		for {
			select {
			case <-ctx.Done():
				return
			case raw := <-events:
				if rt.trayHidden.Load() {
					continue
				}
				var notice struct{ Type string }
				if json.Unmarshal(raw, &notice) == nil {
					switch notice.Type {
					case "sync", "subs", "core", "latency":
						session.wake()
					}
				}
			}
		}
	}()
	go func() {
		err := session.run(ctx)
		if hasTray {
			manager.Cleanup()
		}
		stop()
		lock.Release()
		if err != nil {
			desktop.Alert("Proxy Box", "无法启动 Gio 窗口，请使用 --web 启动网页版。\n"+err.Error(), true)
			os.Exit(1)
		}
		os.Exit(0)
	}()
	gio.Main()
}
