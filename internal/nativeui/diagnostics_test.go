//go:build gio && !webonly

package nativeui

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestDiagnosticsCurrentChannelHealth(t *testing.T) {
	var d diagLocal
	if err := json.Unmarshal([]byte(`{"running":true,"mode":"rule","channel":"ai","node":"Tokyo","health":{"node":"Osaka","delayMs":42,"checkedAt":"2026-12-22T08:00:00Z"}}`), &d); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(d.healthText(), "42 ms") {
		t.Fatal("stale health shown")
	}
	d.Health.Node = d.Node
	if !strings.Contains(d.healthText(), "42 ms") {
		t.Fatal("current health missing")
	}
	d.Mode = "direct"
	if !strings.Contains(d.note(), "专属入口") {
		t.Fatal("daily direct mode applied to fixed dedicated listener")
	}
	d.Channel = "daily"
	if !strings.Contains(d.note(), "直连") {
		t.Fatal("direct route missing")
	}
	d.Running = false
	if !strings.Contains(d.healthText(), "已停止") || !strings.Contains(d.note(), "配置") {
		t.Fatal("stopped core looks live")
	}
}

func TestDiagnosticsLocalFirstAndInvalidateChangedRoute(t *testing.T) {
	calls := 0
	node := "Tokyo"
	u := New(Host{Call: func(_ context.Context, method, path string, body []byte) ([]byte, error) {
		switch method + " " + path {
		case "GET /api/diagnostics?local=1&channel=ai":
			return json.Marshal(diagLocal{Running: true, Channel: "ai", Mode: "rule", Port: 27892, Node: node})
		case "POST /api/diagnostics":
			calls++
			if string(body) != `{"channel":"ai"}` {
				return nil, errors.New("wrong channel")
			}
			return []byte(`{"channel":"ai","port":27892,"items":[{"id":"local_port","status":"error","detail":"检查端口"}]}`), nil
		}
		return nil, errors.New("unexpected operation")
	}})
	t.Cleanup(u.cancel)
	u.Channel = "ai"
	p := &u.diag
	p.enter(u)
	deliverSettingsOrDiag(t, u, "diag.local")
	if p.local == nil || p.local.Node != node || calls != 0 {
		t.Fatal("opening the page should read local state only")
	}
	p.probe(u)
	deliverSettingsOrDiag(t, u, "diag.probe")
	deliverSettingsOrDiag(t, u, "diag.local")
	if calls != 1 || p.report == nil || len(p.report.Items) != 1 || p.report.Items[0].Detail != "检查端口" {
		t.Fatalf("missing result %+v", p.report)
	}
	node = "Osaka"
	p.refresh(u)
	deliverSettingsOrDiag(t, u, "diag.local")
	if p.report != nil || p.message == "" || p.local.Node != node || calls != 1 {
		t.Fatal("route change retained the old report")
	}
}

func TestDiagnosticsLeaveCancelsProbes(t *testing.T) {
	canceled := make(chan struct{})
	u := New(Host{Call: func(ctx context.Context, method, path string, body []byte) ([]byte, error) {
		<-ctx.Done()
		close(canceled)
		return nil, ctx.Err()
	}})
	t.Cleanup(u.cancel)
	p := &u.diag
	p.local = &diagLocal{Running: true, Channel: "daily", Port: 27890}
	p.probe(u)
	p.leave(u)
	select {
	case <-canceled:
	case <-time.After(3 * time.Second):
		t.Fatal("probe was not canceled")
	}
	u.drain()
	if p.report != nil || p.local != nil || u.Busy("diag.probe") {
		t.Fatal("canceled report leaked")
	}
}
