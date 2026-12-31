//go:build gio && !webonly

package nativeui

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"reflect"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"

	"proxy-box/internal/configstore"
	"proxy-box/internal/diagnostics"
)

func TestSettingsDraftWritesOnlyChangedFields(t *testing.T) {
	saved := settingsFrom(configstore.AppConfig{
		AutoOptimizeDaily: configstore.BoolPtr(false), MinimizeToTray: true,
		ManualNodeName: "manual", NodeSelectionMode: "manual", DelayTestURL: "https://example.org/204",
	})
	if saved.limit != 10 || saved.policy[0].auto || !saved.policy[1].auto || !saved.autoSync || !saved.policy[0].respectManual {
		t.Fatalf("preferences and defaults %+v", saved)
	}
	next := saved
	next.limit = -1
	next.policy[0].auto = true
	next.policy[0].fields[3] = "0"
	next.policy[1].respectManual = false
	next.policy[1].fields[4] = "0"
	next.fields[0] = ""
	next.minimize = false
	got, err := next.changes(saved)
	want := map[string]any{
		"speedTestMaxMB": -1, "autoOptimizeDaily": true, "minimizeToTray": false, "delayTestURL": "",
		"dailyRouting": map[string]any{"cooldownMinutes": 0},
		"aiRouting":    map[string]any{"respectManual": false, "minGain": 0},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("patch=%+v err=%v", got, err)
	}
}

func TestSettingsAndDiagnosticsNarrowLayout(t *testing.T) {
	u := New(Host{})
	t.Cleanup(u.cancel)
	p := &u.settings
	p.loaded = true
	p.saved = settingsFrom(configstore.AppConfig{CustomCursorExe: `C:\Program Files\Cursor\Cursor.exe`, MinimizeToTray: true})
	p.reset()
	p.savedPorts = portValues(27890, 27892, 27891, 27893)
	p.setPorts(p.savedPorts)
	d := &u.diag
	d.channel = "ai"
	d.local = &diagLocal{Channel: "ai", Running: true, Mode: "rule", Node: "Tokyo", Port: 27892, SystemProxyStatus: "other"}
	d.report = &diagnostics.DiagnosticReport{ExitIP: "192.0.2.1", Items: []diagnostics.CheckItem{
		{ID: "local_port", Status: "ok", Name: "本机入口"},
		{ID: "openai_api", Status: "error", Name: "OpenAI", Detail: "请检查目标域名的分流规则。"},
	}}
	draw := func(pg page) {
		t.Helper()
		var ops op.Ops
		sz := image.Pt(720, 470)
		gtx := C{Ops: &ops, Now: time.Now(), Constraints: layout.Exact(sz)}
		if dim := pg.layout(u, gtx); dim.Size != sz {
			t.Fatalf("layout did not fill available space: %v", dim.Size)
		}
	}
	for i := settingsGeneral; i <= settingsAdvanced; i++ {
		p.section = i
		p.list.Position = layout.Position{}
		draw(p)
	}
	if u.buttons["settings.tray"] != nil {
		t.Fatal("unsupported tray toggle visible")
	}
	u.Tray = true
	p.section = settingsGeneral
	draw(p)
	if u.buttons["settings.tray"] == nil {
		t.Fatal("tray control not shown")
	}
	draw(d)
	d.onlyIssues = true
	draw(d)
	d.local = &diagLocal{Channel: "ai", Running: false}
	d.report = nil
	draw(d)
}

func TestSettingsValidation(t *testing.T) {
	saved := settingsFrom(configstore.AppConfig{})
	for _, bad := range []string{"x", "http://", "ftp://file.org", "https://example.org/wrong path", "https://example.org:99999"} {
		next := saved
		next.fields[1] = bad
		if _, err := next.changes(saved); err == nil {
			t.Fatalf("accepted URL %q", bad)
		}
	}
	for i, bad := range []string{"0", "61", "4", "-1", "1.5"} {
		next := saved
		next.policy[1].fields[i] = bad
		if _, err := next.changes(saved); err == nil {
			t.Fatalf("accepted policy field %d=%q", i, bad)
		}
	}
	for _, bad := range []string{"0", "65536", "-1", "1.5", "", "01"} {
		draft := portValues(1, 2, 3, 4)
		draft[1] = bad
		if _, err := draft.payload(); err == nil {
			t.Fatalf("accepted invalid or repeated port %q", bad)
		}
	}
	want := map[string]int{"mixedPort": 1, "aiDedicatedPort": 65535, "controllerPort": 123, "speedTestPort": 456}
	if got, err := portValues(1, 65535, 123, 456).payload(); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("incorrect port roles %v %v", got, err)
	}
}

// Drive the asynchronous response queue without creating an OS window.
func deliverSettingsOrDiag(t *testing.T, u *Window, key string) {
	t.Helper()
	deadline := time.After(4 * time.Second)
	for u.Busy(key) {
		select {
		case deliver := <-u.results:
			deliver()
		case <-deadline:
			t.Fatalf("waiting for %s", key)
		}
	}
}

func TestSettingsPreserveEditsAndRequirePortConfirmation(t *testing.T) {
	var saved map[string]any
	var applied map[string]int
	u := New(Host{Tray: true, Call: func(_ context.Context, method, path string, body []byte) ([]byte, error) {
		switch method + " " + path {
		case "GET /api/snapshot":
			return []byte(`{"appConfig":{"minimizeToTray":true,"autoOptimizeNode":false}}`), nil
		case "POST /api/save-config":
			return nil, json.Unmarshal(body, &saved)
		case "POST /api/core/ports":
			return nil, json.Unmarshal(body, &applied)
		case "GET /api/core/status":
			return []byte(`{"running":true,"mixedPort":30090,"controllerPort":27891,"aiDedicatedPort":27892,"speedTestPort":27893}`), nil
		}
		return nil, errors.New("unexpected operation")
	}})
	t.Cleanup(u.cancel)
	u.Core = CoreStatus{Running: true, MixedPort: 27890, AIDedicatedPort: 27892, ControllerPort: 27891, SpeedTestPort: 27893}
	p := &u.settings
	p.enter(u)
	deliverSettingsOrDiag(t, u, "settings.load")
	if !p.loaded || p.dirty() || !p.draft.minimize || p.draft.policy[1].auto {
		t.Fatal("initial draft")
	}
	p.ports[0].SetText("30090")
	p.fields[1].SetText(" https://example.org/download ")
	p.leave(u)
	p.enter(u)
	if !p.dirty() || u.Busy("settings.load") {
		t.Fatal("draft was replaced")
	}
	p.save(u)
	deliverSettingsOrDiag(t, u, "settings.save")
	if len(saved) != 1 || saved["speedTestURL"] != "https://example.org/download" || !p.portsChanged() {
		t.Fatalf("preferences save incorrectly affected port draft: %v", saved)
	}
	p.savePorts(u)
	if u.confirm == nil || u.Busy("settings.ports") {
		t.Fatal("missing restart confirmation")
	}
	u.confirm.fn()
	deliverSettingsOrDiag(t, u, "settings.ports")
	deliverSettingsOrDiag(t, u, "core.status")
	if p.dirty() || applied["mixedPort"] != 30090 || len(applied) != 4 {
		t.Fatalf("port save: %v", applied)
	}
}
