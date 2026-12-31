//go:build gio && !webonly

package nativeui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"proxy-box/internal/mihomo"
)

func demoCall(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	switch path {
	case "/api/gio/overview":
		return []byte(`{"Daily":"日本 · 东京 01","AI":"美国 · 西雅图 02","Feeds":2,"Nodes":128}`), nil
	case "/api/core/status":
		return []byte(`{"running":true,"version":"v1.19.34","mixedPort":27890,"aiDedicatedPort":27892,"controllerPort":27891,"speedTestPort":27893,"mode":"rule","settings":{"bypassCN":true},"systemProxyActive":true,"channelHealth":{"daily":{"node":"日本 · 东京 01","delayMs":48},"ai":{"node":"美国 · 西雅图 02","delayMs":117}}}`), nil
	case "/api/nodes/list":
		r := mihomo.NodeListResult{CurrentSelect: "日本 · 东京 01", ResolvedNode: "日本 · 东京 01", TotalCount: 120, AliveCount: 120}
		for i := range 120 {
			name := fmt.Sprintf("%s %02d", []string{"日本 · 东京", "美国 · 西雅图", "新加坡", "中国台湾 · 台北", "德国 · 法兰克福", "英国 · 伦敦"}[i%6], i+1)
			r.Nodes = append(r.Nodes, mihomo.NodeOption{Name: name, Selected: i == 0, Alive: true, Provider: "home", Type: "VLESS", DelayMs: 47 + i*16})
		}
		return json.Marshal(r)
	case "/api/subs":
		return []byte(`{"subscriptions":[{"id":"home","name":"日常线路","enabled":true,"nodeCount":96},{"id":"office","name":"工作线路","enabled":true,"nodeCount":32}]}`), nil
	case "/api/tun/status":
		return []byte(`{"ok":true,"enabled":false,"message":"TUN 已关闭，当前使用系统代理。","stack":"mixed"}`), nil
	case "/api/apps/discover":
		return []byte(`{"apps":[{"id":"one","name":"编辑器","exeName":"Editor.exe","enabled":true,"running":true,"policy":"dedicated"},{"id":"two","name":"浏览器","exeName":"Browser.exe","running":true,"policy":"default"}]}`), nil
	case "/api/connections":
		return []byte(`{"connections":[{"id":"one","process":"Editor.exe","host":"api.openai.com","port":"443","rule":"ProcessName","rulePayload":"Editor.exe","chains":["美国 · 西雅图 02","🤖 AI-IDE"],"download":23411},{"id":"two","process":"Browser.exe","host":"docs.example.org","port":"443","rule":"Match","chains":["日本 · 东京 01","PROXY"],"download":81821}]}`), nil
	case "/api/diagnostics?local=1&channel=daily":
		return []byte(`{"channel":"daily","running":true,"mode":"rule","node":"日本 · 东京 01","port":27890,"systemProxyStatus":"active"}`), nil
	case "/api/diagnostics?local=1&channel=ai":
		return []byte(`{"channel":"ai","running":true,"mode":"rule","node":"美国 · 西雅图 02","port":27892,"systemProxyStatus":"active"}`), nil
	}
	return []byte("{}"), nil
}
func demoWindow(t *testing.T) *Window {
	u := New(Host{Title: "Proxy Box", Version: "v3.0.5-gio.1", Call: demoCall, Tray: true})
	t.Cleanup(u.cancel)
	u.Refresh()
	settleNodeJobs(t, u)
	u.Go("overview")
	settleNodeJobs(t, u)
	ts := time.Unix(1800000000, 0)
	for i := range 61 {
		p := float64(i)
		u.overview.sample(mihomo.ConnectionSummary{Count: 42, UploadTotal: u.overview.totals.UploadTotal + int64(10000+500000*math.Pow(math.Sin(p/6), 4)), DownloadTotal: u.overview.totals.DownloadTotal + int64(1500000+8000000*math.Abs(math.Sin(p/7)*math.Sin(p/4)))}, ts.Add(time.Second*time.Duration(i)))
	}
	return u
}
func renderShell(u *Window, sz image.Point, scale float32) *op.Ops {
	ops := new(op.Ops)
	var router input.Router
	u.frame++
	gtx := layout.Context{Ops: ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: scale, PxPerSp: scale}, Constraints: layout.Exact(sz)}
	gtx.Source = router.Source()
	u.layout(gtx)
	return ops
}
func TestDesktopTabLifecycle(t *testing.T) {
	u := demoWindow(t)
	for _, entry := range entries {
		renderShell(u, image.Pt(960, 610), 1)
		btn := u.buttons["nav."+entry.id]
		if btn == nil {
			t.Fatal(entry.id)
		}
		btn.Click()
		renderShell(u, image.Pt(960, 610), 1)
		fn := u.action
		if fn == nil {
			t.Fatalf("missing action %s", entry.id)
		}
		u.action = nil
		fn()
		settleNodeJobs(t, u)
		if u.Page != entry.id {
			t.Fatal(u.Page)
		}
		renderShell(u, image.Pt(1440, 915), 1.5)
	}
}
func TestDraftAndIdleClose(t *testing.T) {
	hidden := true
	u := New(Host{Hidden: func() bool { return hidden }, Call: demoCall})
	defer u.cancel()
	if !u.allowIdleClose() {
		t.Fatal("idle window retained")
	}
	u.Page = "subs"
	u.subs.form = &subForm{}
	u.navigate("nodes")
	if u.Page != "subs" || u.confirm == nil || u.allowIdleClose() {
		t.Fatal("lost subscription editor")
	}
	u.confirm = nil
	u.subs.form = nil
	u.nodes.chains.view = "edit"
	if u.allowIdleClose() {
		t.Fatal("lost chain form")
	}
	u.nodes.chains.view = ""
	u.routing.screen = "choices"
	if u.allowIdleClose() {
		t.Fatal("lost policy choice")
	}
	u.routing.screen = ""
	u.settings.loaded = true
	u.settings.draft.minimize = true
	if u.allowIdleClose() {
		t.Fatal("lost settings draft")
	}
	u.settings.draft.minimize = false
	u.jobs["saving"] = &job{}
	if u.allowIdleClose() {
		t.Fatal("closed mid-operation")
	}
	delete(u.jobs, "saving")
	hidden = false
	if u.allowIdleClose() {
		t.Fatal("closed a restored window")
	}
}

func TestNativeCancel(t *testing.T) {
	ready := make(chan struct{})
	u := New(Host{Call: func(ctx context.Context, method, path string, body []byte) ([]byte, error) {
		close(ready)
		<-ctx.Done()
		return nil, errors.New("cancelled")
	}})
	defer u.cancel()
	u.Do("cancel", "GET", "/api/test", nil, nil, func(err error) { t.Fatal("stale result") })
	<-ready
	if u.Do("cancel", "GET", "/api/test", nil, nil, nil) {
		t.Fatal("duplicate in-flight job")
	}
	u.Cancel("cancel")
	u.drain()
	if u.Busy("cancel") {
		t.Fatal("stale lock")
	}
}

// Render deterministic demo data with the actual GPU renderer. Opt in on
// machines with a supported graphics device; CI also lays out every page.
func TestRenderGioScreens(t *testing.T) {
	dir := os.Getenv("PROXYBOX_GIO_RENDER_DIR")
	if dir == "" {
		t.Skip("set PROXYBOX_GIO_RENDER_DIR for a visual review")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, sz := range []image.Point{image.Pt(1140, 760), image.Pt(960, 610)} {
		u := demoWindow(t)
		w, err := headless.NewWindow(sz.X, sz.Y)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			u.Go(entry.id)
			settleNodeJobs(t, u)
			ops := renderShell(u, sz, 1)
			if err := w.Frame(ops); err != nil {
				t.Fatal(err)
			}
			img := image.NewRGBA(image.Rectangle{Max: sz})
			if err := w.Screenshot(img); err != nil {
				t.Fatal(err)
			}
			f, err := os.Create(filepath.Join(dir, fmt.Sprintf("%s-%d.png", entry.id, sz.X)))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(f, img)
			_ = f.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
		w.Release()
	}
}
