//go:build gio && !webonly

package nativeui

// The desktop owns a single Gio event loop. All view state and JSON delivery
// stay on that loop; operations with the core run off the drawing thread.
import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gioui.org/app"
	"gioui.org/io/clipboard"
	"gioui.org/io/key"
	"gioui.org/io/system"
	"gioui.org/op"
	"gioui.org/widget/material"
	"proxy-box/internal/mihomo"
)

type Host struct {
	Title, Version string
	Call           func(context.Context, string, string, []byte) ([]byte, error)
	OpenWeb        func() error
	Attach         func(uintptr)
	Hidden         func() bool
	Retiring       func() bool
	Tray           bool
}

type CoreStatus struct {
	Running, SystemProxyActive, GeoReady, GeoDownloading      bool
	Mode, Version, SystemProxyStatus, GeoError, Warning       string
	MixedPort, ControllerPort, AIDedicatedPort, SpeedTestPort int
	Settings                                                  struct{ BypassCN, SystemProxy bool }
	ChannelHealth                                             map[string]struct {
		Node      string
		DelayMs   int
		CheckedAt time.Time
	}
}

type page interface {
	enter(*Window)
	leave(*Window)
	tick(*Window)
	layout(*Window, C) D
}

type Window struct {
	Th                     *material.Theme
	Channel, Page, Version string
	Tray                   bool
	Core                   CoreStatus
	host                   Host
	ctx                    context.Context
	cancel                 context.CancelFunc
	win                    *app.Window
	jobs                   map[string]*job
	results                chan func()
	dirty                  atomic.Bool
	quit                   atomic.Bool
	requestQuit            atomic.Bool
	parked                 bool
	raise                  atomic.Bool
	frame                  uint64
	buttons                map[string]*buttonState
	action                 func()
	lastTick, lastCore     time.Time
	clipboard              string
	toast                  string
	bad                    bool
	until                  time.Time
	confirm                *confirmation
	pages                  map[string]page
	overview               overviewPage
	nodes                  nodesPage
	subs                   subsPage
	routing                routingPage
	monitor                monitorPage
	diag                   diagPage
	settings               settingsPage
	art                    artwork
}

func (u *Window) Exiting() bool { return u.quit.Load() }

// Parked may only be read after Run has returned.
func (u *Window) Parked() bool { return u.parked }

func (u *Window) keepDraft() bool {
	return u.settings.dirty() || u.routing.screen == "edit" || u.routing.screen == "choices" || u.transientForm()
}

func (u *Window) transientForm() bool {
	return u.subs.form != nil || u.nodes.chains.view == "edit" || u.nodes.chains.view == "pick"
}

func (u *Window) navigate(name string) {
	if name != u.Page && u.transientForm() {
		u.Confirm("离开当前编辑页？", "切换页面将清除这份未保存的表单。", func() { u.Go(name) })
		return
	}
	u.Go(name)
}

type confirmation struct {
	title, body string
	fn          func()
}
type job struct{ cancel context.CancelFunc }

func New(h Host) *Window {
	ctx, cancel := context.WithCancel(context.Background())
	u := &Window{ctx: ctx, cancel: cancel, host: h, Version: h.Version, Tray: h.Tray, win: new(app.Window), Th: newTheme(), Channel: "daily", jobs: make(map[string]*job), results: make(chan func(), 32)}
	u.pages = map[string]page{"overview": &u.overview, "nodes": &u.nodes, "subs": &u.subs, "tools": &u.routing, "monitor": &u.monitor, "diag": &u.diag, "settings": &u.settings}
	u.initArt()
	return u
}

func (u *Window) Group() string {
	if u.Channel == "ai" {
		return mihomo.AIGroupName
	}
	return "PROXY"
}
func (u *Window) Go(name string) {
	next := u.pages[name]
	if next == nil || u.Page == name {
		return
	}
	if active := u.pages[u.Page]; active != nil {
		active.leave(u)
	}
	u.Page = name
	u.toast = ""
	next.enter(u)
	u.win.Invalidate()
}
func (u *Window) Busy(k string) bool { return u.jobs[k] != nil }
func (u *Window) Cancel(k string) {
	if j := u.jobs[k]; j != nil {
		delete(u.jobs, k)
		j.cancel()
	}
}

func (u *Window) start(key string, run func(context.Context) ([]byte, error), out any, done func(error)) bool {
	if u.Busy(key) || u.ctx.Err() != nil {
		return false
	}
	ctx, cancel := context.WithCancel(u.ctx)
	j := &job{cancel: cancel}
	u.jobs[key] = j
	go func() {
		data, err := run(ctx)
		deliver := func() {
			if u.jobs[key] != j {
				return
			}
			delete(u.jobs, key)
			cancel()
			if err == nil && out != nil && len(data) > 0 {
				if json.Unmarshal(data, out) != nil {
					err = errors.New("无法读取响应数据，请刷新后重试")
				}
			}
			if done != nil {
				done(err)
			} else if err != nil {
				u.Notify(err.Error(), true)
			}
		}
		select {
		case u.results <- deliver:
			u.win.Invalidate()
		case <-ctx.Done():
		}
	}()
	return true
}

func (u *Window) Do(key, method, path string, body, out any, done func(error)) bool {
	if u.Busy(key) {
		return false
	}
	// Freeze editor values and slices before the worker can race with new input.
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			u.Notify("无法编码参数", true)
			return false
		}
	}
	return u.start(key, func(ctx context.Context) ([]byte, error) {
		return u.host.Call(ctx, method, path, raw)
	}, out, done)
}

func (u *Window) Refresh() {
	var next CoreStatus
	u.Do("core.status", "GET", "/api/core/status", nil, &next, func(err error) {
		if err != nil {
			u.Notify("读取内核状态失败", true)
			return
		}
		changed := next.Running != u.Core.Running
		u.Core = next
		if !next.Running {
			u.monitor.reset()
		}
		if changed && u.Page != "" {
			u.pages[u.Page].tick(u)
		}
	})
}
func (u *Window) Web() {
	if u.host.OpenWeb == nil {
		return
	}
	u.start("web.open", func(ctx context.Context) ([]byte, error) { return nil, u.host.OpenWeb() }, nil, func(err error) {
		if err != nil {
			u.Notify("打开网页版失败，请检查默认浏览器", true)
		} else {
			u.Notify("已在系统浏览器打开完整面板", false)
		}
	})
}
func (u *Window) Copy(value string) { u.clipboard = value; u.Notify("已复制到剪贴板", false) }
func (u *Window) Notify(message string, bad bool) {
	u.toast = message
	u.bad = bad
	u.until = time.Now().Add(3800 * time.Millisecond)
	u.win.Invalidate()
}
func (u *Window) Confirm(title, message string, fn func()) {
	u.confirm = &confirmation{title, message, fn}
	u.win.Invalidate()
}

func (u *Window) hidden() bool { return u.host.Hidden != nil && u.host.Hidden() }
func (u *Window) Wake()        { u.dirty.Store(true); u.win.Invalidate() }
func (u *Window) Raise()       { u.raise.Store(true); u.Wake() }
func (u *Window) Quit()        { u.quit.Store(true); u.win.Invalidate() }
func (u *Window) RequestQuit() { u.requestQuit.Store(true); u.win.Invalidate() }
func (u *Window) confirmQuit() {
	u.Confirm("放弃未保存的更改？", "退出后，当前表单中尚未保存的内容会丢失。", u.Quit)
}
func (u *Window) drain() {
	for i := 0; i < cap(u.results); i++ {
		select {
		case f := <-u.results:
			f()
		default:
			return
		}
	}
}
func (u *Window) handleKeys(gtx C) {
	for {
		e, ok := gtx.Event(key.Filter{Name: key.NameEscape}, key.Filter{Required: key.ModShortcut, Name: "1"}, key.Filter{Required: key.ModShortcut, Name: "2"}, key.Filter{Required: key.ModShortcut, Name: "3"}, key.Filter{Required: key.ModShortcut, Name: "4"}, key.Filter{Required: key.ModShortcut, Name: "5"}, key.Filter{Required: key.ModShortcut, Name: "6"}, key.Filter{Required: key.ModShortcut, Name: "7"})
		if !ok {
			return
		}
		k, ok := e.(key.Event)
		if !ok || k.State != key.Press {
			continue
		}
		if k.Name == key.NameEscape {
			u.confirm = nil
			u.toast = ""
			continue
		}
		if u.confirm == nil && len(k.Name) == 1 && k.Name[0] >= '1' && k.Name[0] <= '7' {
			u.navigate([...]string{"overview", "nodes", "subs", "tools", "diag", "settings", "monitor"}[k.Name[0]-'1'])
		}
	}
}
func (u *Window) draw(gtx C) {
	u.drain()
	if u.requestQuit.Swap(false) {
		if u.keepDraft() {
			u.confirmQuit()
		} else {
			u.Quit()
		}
	}
	u.frame++
	u.handleKeys(gtx)
	now := gtx.Now
	changed := u.dirty.Swap(false)
	if !u.hidden() && (changed || now.Sub(u.lastCore) >= 10*time.Second) {
		u.lastCore = now
		u.Refresh()
		if changed && u.Page == "overview" {
			u.overview.snapshot(u)
		}
	}
	if u.Page == "" {
		u.Go("overview")
	}
	if !u.hidden() && now.Sub(u.lastTick) >= 950*time.Millisecond {
		u.lastTick = now
		u.pages[u.Page].tick(u)
	}
	if !now.Before(u.until) {
		u.toast = ""
	}
	u.layout(gtx)
	if u.frame%120 == 0 {
		for k, b := range u.buttons {
			if u.frame-b.seen > 120 {
				delete(u.buttons, k)
			}
		}
	}
	if u.clipboard != "" {
		gtx.Execute(clipboard.WriteCmd{Type: "text/plain", Data: io.NopCloser(strings.NewReader(u.clipboard))})
		u.clipboard = ""
	}
}

// A restoring window can race the queued close. Check again on the event
// loop, including any form state delivered since the hide request.
func (u *Window) allowIdleClose() bool {
	u.drain()
	return u.hidden() && !u.keepDraft() && u.confirm == nil && len(u.jobs) == 0 && !u.requestQuit.Load()
}

func (u *Window) Run() error {
	defer u.cancel()
	w := u.win
	w.Option(app.Title(u.host.Title), app.Size(1140, 760), app.MinSize(960, 610))
	var ops op.Ops
	var start sync.Once
	for {
		event := w.Event()
		switch e := event.(type) {
		case app.DestroyEvent:
			return e.Err
		case *app.ClosingEvent:
			if !u.quit.Load() && u.host.Retiring != nil && u.host.Retiring() {
				if !u.allowIdleClose() {
					e.Abort()
				} else {
					u.parked = true
				}
			} else if !u.quit.Load() && u.keepDraft() {
				e.Abort()
				u.confirmQuit()
			}
		case app.FrameEvent:
			start.Do(func() { go u.clock() })
			gtx := app.NewContext(&ops, e)
			u.draw(gtx)
			e.Frame(gtx.Ops)
			if f := u.action; f != nil {
				u.action = nil
				f()
				w.Invalidate()
			}
			if u.raise.Swap(false) {
				w.Perform(system.ActionRaise)
			}
			if u.quit.Load() {
				w.Perform(system.ActionClose)
			}
		default:
			u.platformEvent(event)
		}
	}
}
func (u *Window) clock() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-u.ctx.Done():
			return
		case <-ticker.C:
			if !u.hidden() {
				u.win.Invalidate()
			}
		}
	}
}
