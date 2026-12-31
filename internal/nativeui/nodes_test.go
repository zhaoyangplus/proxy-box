//go:build gio && !webonly

package nativeui

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"slices"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"proxy-box/internal/mihomo"
)

func settleNodeJobs(t *testing.T, u *Window) {
	t.Helper()
	wait := time.NewTimer(5 * time.Second)
	defer wait.Stop()
	for len(u.jobs) > 0 {
		select {
		case deliver := <-u.results:
			deliver()
		case <-wait.C:
			t.Fatalf("native jobs stalled: %v", u.jobs)
		}
	}
}

// Exercise real Gio widget layouts and button dispatch without a window or
// a proxy. The test viewport is slightly smaller than the minimum desktop.
func nodeFrame(t *testing.T, u *Window) {
	t.Helper()
	u.frame++
	ctx := layout.Context{Now: time.Now(), Ops: new(op.Ops), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(720, 470))}
	d := u.pages[u.Page].layout(u, ctx)
	if d.Size.X > 720 || d.Size.Y > 470 || d.Size.X <= 0 || d.Size.Y <= 0 {
		t.Fatalf("unexpected %s layout size %v", u.Page, d.Size)
	}
}

func clickNodeControl(t *testing.T, u *Window, id string) {
	t.Helper()
	nodeFrame(t, u)
	btn := u.buttons[id]
	if btn == nil || btn.seen != u.frame {
		t.Fatalf("missing visible button %q", id)
	}
	btn.Click()
	nodeFrame(t, u)
	action := u.action
	u.action = nil
	if action == nil {
		t.Fatalf("no action for %q", id)
	}
	action()
	settleNodeJobs(t, u)
}

func TestNativeNodeListVirtualizesAndFilters(t *testing.T) {
	u := New(Host{})
	defer u.cancel()
	u.Page = "nodes"
	u.Core.Running = true
	p := &u.nodes
	p.group = u.Group()
	p.dirty = true
	p.data.TotalCount = 5000
	for i := 0; i < p.data.TotalCount; i++ {
		p.data.Nodes = append(p.data.Nodes, mihomo.NodeOption{Name: fmt.Sprintf("US %04d", i), Type: "Vless", DelayMs: 5000 - i})
	}
	nodeFrame(t, u)
	if len(p.visible) != 5000 || len(u.buttons) > 65 || p.list.Position.Count == 0 {
		t.Fatalf("rows=%d drawn=%d buttons=%d", len(p.visible), p.list.Position.Count, len(u.buttons))
	}
	clickNodeControl(t, u, "nodes.sort")
	nodeFrame(t, u)
	if p.visible[0] != 4999 {
		t.Fatal("latency ordering")
	}
	p.search.SetText("us 112")
	nodeFrame(t, u)
	if len(p.visible) != 10 || p.visible[0] != 1129 {
		t.Fatalf("unexpected filtered indices: %v", p.visible)
	}
	p.data.Nodes[1129].DelayMs = 0
	clickNodeControl(t, u, "nodes.alive")
	nodeFrame(t, u)
	if len(p.visible) != 9 || slices.Contains(p.visible, 1129) {
		t.Fatal("offline node was not filtered")
	}
	p.speed.Running = true
	p.leave(u)
	if p.data.Nodes != nil || p.visible != nil || p.list.Position.Count != 0 || p.chains.targets != nil {
		t.Fatal("inactive page retained the previous node inventory")
	}
	if p.search.Text() != "us 112" || !p.alive || p.order != 1 || !p.speed.Running {
		t.Fatal("leaving node page discarded search, sort or speed state")
	}
}

func TestNativeNodeChannelSelectionAndSpeed(t *testing.T) {
	var selected, optimized, speedGroup string
	var speedNames []string
	var running bool
	u := New(Host{Call: func(_ context.Context, method, path string, body []byte) ([]byte, error) {
		var req struct {
			Group, NodeName string
			Nodes           []string
		}
		if len(body) > 0 {
			if err := json.Unmarshal(body, &req); err != nil {
				return nil, err
			}
		}
		switch method + " " + path {
		case "POST /api/nodes/list":
			return json.Marshal(mihomo.NodeListResult{CurrentSelect: selected, TotalCount: 1, Nodes: []mihomo.NodeOption{{Name: "US 01", Selected: selected == "US 01"}}})
		case "POST /api/nodes/select":
			if req.Group != mihomo.AIGroupName {
				return nil, fmt.Errorf("wrong selector %q", req.Group)
			}
			selected = req.NodeName
		case "POST /api/nodes/test":
			return []byte(`{"delayMs":36}`), nil
		case "POST /api/optimize-node":
			optimized = req.Group
		case "POST /api/speedtest/start":
			running, speedGroup, speedNames = true, req.Group, req.Nodes
			return []byte(`{"taskId":"task","total":1}`), nil
		case "POST /api/speedtest/stop":
			running = false
		case "GET /api/speedtest/status":
			if running {
				return []byte(`{"progress":{"running":true,"total":1,"currentNode":"US 01"}}`), nil
			}
			return []byte(`{"progress":{"running":false},"results":{"US 01":{"speedMBps":3.5}}}`), nil
		case "GET /api/core/status":
			return []byte(`{"running":true}`), nil
		default:
			return nil, fmt.Errorf("unexpected path %s", path)
		}
		return []byte(`{"ok":true,"message":"ok"}`), nil
	}})
	defer u.cancel()
	u.Core.Running = true
	u.Go("nodes")
	settleNodeJobs(t, u)
	clickNodeControl(t, u, "nodes.ai")
	id := "node." + mihomo.AIGroupName + ".US 01"
	clickNodeControl(t, u, id+".use")
	if selected != "US 01" || u.nodes.data.CurrentSelect != selected {
		t.Fatalf("wrong selected node: %q", selected)
	}
	clickNodeControl(t, u, id+".test")
	if u.nodes.data.Nodes[0].DelayMs != 36 {
		t.Fatal("missing delay")
	}
	clickNodeControl(t, u, id+".speed")
	if !u.nodes.speed.Running || speedGroup != mihomo.AIGroupName || !slices.Equal(speedNames, []string{"US 01"}) {
		t.Fatalf("speed %s %v", speedGroup, speedNames)
	}
	u.nodes.tick(u)
	settleNodeJobs(t, u)
	clickNodeControl(t, u, "nodes.stop")
	if u.nodes.speed.Running || u.nodes.data.Nodes[0].SpeedMBps != 3.5 {
		t.Fatal("speed not synchronized")
	}
	clickNodeControl(t, u, "nodes.optimize")
	if u.confirm == nil || optimized != "" {
		t.Fatal("optimization must wait for confirmation")
	}
	u.confirm.fn()
	settleNodeJobs(t, u)
	if optimized != mihomo.AIGroupName {
		t.Fatal("incorrect optimization group")
	}
}
