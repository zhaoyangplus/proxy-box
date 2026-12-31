//go:build gio && !webonly

package nativeui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"proxy-box/internal/clashscript"
	"proxy-box/internal/mihomo"
)

func monitorFixture(id string) mihomo.Connection {
	return mihomo.Connection{ID: id, Host: "api.example.org", Port: "443", Process: "Editor", Rule: "Match", Inbound: "Mixed", Chains: []string{"JP", "PROXY"}, Upload: 100, Download: 250}
}

func TestNativeMonitorUniqueHitsAndDrill(t *testing.T) {
	var b connectionBook
	a, second, third, other := monitorFixture("1"), monitorFixture("2"), monitorFixture("3"), monitorFixture("4")
	second.Rule = " MATCH "
	third.Inbound = clashscript.DedicatedListenerName
	other.Rule = ""
	x, y := monitorFixture("x"), monitorFixture("y")
	x.Rule, y.Rule = "ProcessPathRegex", "ProcessPathRegex"
	x.RuleID, y.RuleID = "path-a", "path-b"
	s := mihomo.Snapshot{Connections: []mihomo.Connection{a, second, a, third, other, x, y}}
	at := time.Unix(1000, 0)
	b.capture(s, at)
	b.capture(s, at.Add(time.Second))
	if len(b.samples) != 6 || len(b.live) != 6 || len(b.recent) != 0 {
		t.Fatal("duplicate sample or closed row")
	}
	s.Connections = []mihomo.Connection{a, third, x}
	b.capture(s, at.Add(2*time.Second))
	defaults := b.table(monitorFilter{view: "defaults", query: "editor", channel: "日常"})
	if len(defaults) != 2 || defaults[0].count != 2 || defaults[0].active != 1 || defaults[0].sample.ID != "1" {
		t.Fatalf("defaults %+v", defaults)
	}
	if defaults[1].sample.entry() != "ai" || defaults[1].sample.channel != "日常" {
		t.Fatal("preview listener and actual channel were confused")
	}
	hits := b.table(monitorFilter{view: "hits"})
	if len(hits) != 4 || hits[0].count != 3 {
		t.Fatalf("hits %+v", hits)
	}
	drill := b.table(monitorFilter{view: "hits", drill: true, key: hits[0].sample.group("hits")})
	if len(drill) != 3 || drill[2].sample.ended.IsZero() {
		t.Fatal(drill)
	}
	apps := b.table(monitorFilter{view: "apps"})
	if len(apps) != 1 || apps[0].count != 3 || apps[0].up != 300 || apps[0].down != 750 {
		t.Fatal(apps)
	}
	b.clearSamples()
	b.capture(s, at.Add(3*time.Second))
	if len(b.samples) != 0 || len(b.recent) != 3 {
		t.Fatal("clear recounted active rows or removed separate history")
	}
	s.Connections[0].Start = "new"
	b.capture(s, at.Add(4*time.Second))
	if len(b.samples) != 1 || b.samples[0].Start != "new" {
		t.Fatal("reused id ignored")
	}
}

func TestNativeMonitorLimitsRatesAndChannels(t *testing.T) {
	var b connectionBook
	now := time.Unix(8000, 0)
	var rows []mihomo.Connection
	for i := range 1800 {
		rows = append(rows, monitorFixture(fmt.Sprint(i)))
	}
	b.capture(mihomo.Snapshot{UploadTotal: 20, DownloadTotal: 30, Connections: rows}, now)
	b.capture(mihomo.Snapshot{UploadTotal: 40, DownloadTotal: 130}, now.Add(2*time.Second))
	if len(b.recent) != 300 || len(b.samples) != 1000 || len(b.points) != 1 || b.points[0].up != 10 || b.points[0].down != 50 {
		t.Fatalf("recent %d samples %d rates %+v", len(b.recent), len(b.samples), b.points)
	}
	b.capture(mihomo.Snapshot{UploadTotal: 50, DownloadTotal: 180}, now.Add(19*time.Second))
	if len(b.points) != 0 {
		t.Fatal("long gap produced rates")
	}
	b.capture(mihomo.Snapshot{UploadTotal: 10, DownloadTotal: 5}, now.Add(20*time.Second))
	if len(b.points) != 0 {
		t.Fatal("counter reset produced rates")
	}
	for _, tc := range []struct{ chain, want string }{{"DIRECT", "直连"}, {"REJECT", "阻止"}, {"PB-PIN-node", "指定节点"}, {clashscript.AIGroupName, "专属"}, {clashscript.SpeedTestGroupName, "测速"}, {"GLOBAL", "全局"}, {"PROXY", "日常"}} {
		if got := routeChannel(mihomo.Connection{Chains: []string{tc.chain}}); got != tc.want {
			t.Fatal(got)
		}
	}
	for _, tc := range []struct {
		host          string
		preview, site bool
	}{{"abc.example.org", true, true}, {"127.0.0.1", true, false}, {"localhost", true, false}, {"::1", true, false}, {"invalid..org", false, false}, {"10.1.2.999", false, false}} {
		if a, b := monitorHost(tc.host); a != tc.preview || b != tc.site {
			t.Fatal(tc.host, a, b)
		}
	}
}

func finishRoutingJobs(t *testing.T, u *Window) {
	t.Helper()
	timeout := time.After(3 * time.Second)
	for len(u.jobs) > 0 {
		select {
		case f := <-u.results:
			f()
		case <-timeout:
			t.Fatalf("stalled jobs %v", u.jobs)
		}
	}
}

func TestNativeMonitorPauseResumeStopAndCancellation(t *testing.T) {
	u := New(Host{Call: func(ctx context.Context, m, path string, body []byte) ([]byte, error) {
		if m != "GET" || path != "/api/connections" {
			return nil, errors.New("unexpected request")
		}
		return json.Marshal(mihomo.Snapshot{Connections: []mihomo.Connection{monitorFixture("sample")}})
	}})
	t.Cleanup(u.cancel)
	u.Core.Running = true
	u.Go("monitor")
	p := &u.monitor
	finishRoutingJobs(t, u)
	p.pause(u)
	p.tick(u)
	if u.Busy("monitor.load") || !p.paused {
		t.Fatal("paused request")
	}
	p.pause(u)
	finishRoutingJobs(t, u)
	p.leave(u)
	p.enter(u)
	finishRoutingJobs(t, u)
	if len(p.book.samples) != 1 {
		t.Fatal("duplicate on navigation")
	}
	p.tick(u)
	p.reset()
	finishRoutingJobs(t, u)
	if len(p.book.live)+len(p.book.samples) != 0 {
		t.Fatal("late response survived stop")
	}
}

func drawRoutingTest(t *testing.T, u *Window, p page) {
	t.Helper()
	var ops op.Ops
	size := image.Pt(720, 470)
	gtx := layout.Context{Ops: &ops, Now: time.Now(), Constraints: layout.Exact(size)}
	d := p.layout(u, gtx)
	if d.Size.X <= 0 || d.Size.Y <= 0 || d.Size.X > size.X || d.Size.Y > size.Y {
		t.Fatalf("unexpected page dimensions %v", d)
	}
}
func TestNativeMonitorVirtualListAndDetails(t *testing.T) {
	u := New(Host{})
	t.Cleanup(u.cancel)
	u.Core.Running = true
	p := &u.monitor
	s := mihomo.Snapshot{}
	for i := range 2500 {
		s.Connections = append(s.Connections, monitorFixture(fmt.Sprint(i)))
	}
	now := time.Now()
	for i := range 3 {
		s.DownloadTotal += 1024
		p.book.capture(s, now.Add(time.Duration(i)*time.Second))
	}
	for _, v := range []string{"live", "apps", "recent", "defaults", "hits"} {
		p.filter.view = v
		drawRoutingTest(t, u, p)
	}
	if len(u.buttons) > 100 {
		t.Fatalf("all rows created controls: %d", len(u.buttons))
	}
	p.detail = &p.book.live[0]
	drawRoutingTest(t, u, p)
	p.detail = nil
	p.pickScope = true
	drawRoutingTest(t, u, p)
}
