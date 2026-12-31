package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"proxy-box/internal/clashscript"
	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/diagnostics"
	"proxy-box/internal/sysproxy"
)

func TestDiagnosticsChannel(t *testing.T) {
	var ports []int
	rt := &appRuntime{
		core: &fakeCore{running: true, ports: core.Ports{Mixed: 27890, AIDedicated: 27892}},
		runDiag: func(name, host string, port int) diagnostics.DiagnosticReport {
			ports = append(ports, port)
			if name != "内置内核" || host != "127.0.0.1" {
				t.Errorf("diag %s %s", name, host)
			}
			return diagnostics.DiagnosticReport{ClientName: name, ProxyURL: "http://" + host}
		},
	}
	assertDiag := func(method, target, body, channel string, port int) {
		t.Helper()
		rec := callDiag(rt.handleDiagnostics, method, target, body)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s -> %d %s", method, target, rec.Code, rec.Body.String())
		}
		var got diagnostics.DiagnosticReport
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Channel != channel || got.Port != port {
			t.Fatalf("channel %s port %d body %s", got.Channel, got.Port, rec.Body.String())
		}
	}
	assertDiag(http.MethodGet, "/api/diagnostics", "", "ai", 27892)
	assertDiag(http.MethodGet, "/api/diagnostics?channel=daily", "", "daily", 27890)
	assertDiag(http.MethodPost, "/api/diagnostics", `{"channel":"ai"}`, "ai", 27892)
	assertDiag(http.MethodPost, "/api/diagnostics", `{"channel":"daily"}`, "daily", 27890)
	if len(ports) != 4 || ports[0] != 27892 || ports[1] != 27890 || ports[2] != 27892 || ports[3] != 27890 {
		t.Fatalf("ports %v", ports)
	}

	bad := callDiag(rt.handleDiagnostics, http.MethodGet, "/api/diagnostics?channel=other", "")
	if bad.Code != http.StatusBadRequest || !strings.Contains(bad.Body.String(), "诊断通道只能是 ai 或 daily") {
		t.Fatalf("bad channel %d %s", bad.Code, bad.Body.String())
	}
	rt.core = &fakeCore{}
	stopped := callDiag(rt.handleDiagnostics, http.MethodGet, "/api/diagnostics", "")
	if stopped.Code != http.StatusBadRequest || !strings.Contains(stopped.Body.String(), "内核未运行") {
		t.Fatalf("stopped %d %s", stopped.Code, stopped.Body.String())
	}
	if len(ports) != 4 {
		t.Fatal("diagnostics ran while the core was stopped")
	}
}

func TestDiagnosticsLocalChannelAndStoppedCore(t *testing.T) {
	useTempConfig(t)
	if err := configstore.UpdateCoreSettings(func(s *configstore.CoreSettings) error {
		s.TunEnabled, s.SystemProxy, s.TunStack, s.DNSMode = true, true, "gvisor", "redir-host"
		s.Mode, s.AIDedicatedPort = "direct", 22112
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := configstore.UpdateConfig(func(cfg *configstore.AppConfig) error {
		cfg.ProxyChains = []clashscript.Chain{{ID: "test", Name: "旅行", Hops: []clashscript.Hop{
			{Provider: "private-id", Node: "A"}, {Provider: "private-id", Node: "B"},
		}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.RequestURI() != "/proxies" {
			t.Errorf("unexpected controller action %s %s", r.Method, r.URL)
		}
		_, _ = w.Write([]byte(`{"proxies":{
			"PROXY":{"type":"Selector","now":"Auto"},
			"Auto":{"type":"URLTest","now":"[private-id] Tokyo"},
			"🤖 AI-IDE":{"type":"Selector","now":"PB-CHAIN-test"}
		}}`))
	}))
	defer srv.Close()
	fc := &fakeCore{running: true, mode: "rule", ports: core.Ports{Mixed: 32110, Controller: mustPort(t, srv.URL), AIDedicated: 32112}}
	rt := &appRuntime{core: fc, proxyStatus: func(port int) sysproxy.Status {
		if port != 32110 {
			t.Fatalf("wrong mixed port %d", port)
		}
		return sysproxy.Other
	}, runDiag: func(string, string, int) diagnostics.DiagnosticReport {
		t.Fatal("a local snapshot must not run network probes")
		return diagnostics.DiagnosticReport{}
	}}
	read := func(channel string) localDiagnostic {
		t.Helper()
		rec := callDiag(rt.handleDiagnostics, "GET", "/api/diagnostics?local=1&channel="+channel, "")
		var got localDiagnostic
		if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.Channel != channel {
			t.Fatalf("local response %d %s", rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "private-id") || strings.Contains(rec.Body.String(), configstoreSecret(t)) {
			t.Fatal("response contains private configuration")
		}
		return got
	}
	rt.setChannelHealth(core.ProxyGroupName, "[private-id] Tokyo", 52, time.Now())
	if d := read("daily"); d.Node != "Tokyo" || d.Health == nil || d.Health.DelayMs != 52 || d.Health.Node != d.Node || d.Mode != "rule" || d.Port != 32110 || d.SystemProxyStatus != "other" || d.DNSMode != "redir-host" || d.TunStack != "gvisor" {
		t.Fatalf("daily: %+v", d)
	}
	rt.setChannelHealth(core.ProxyGroupName, "previous", 100, time.Now())
	if read("daily").Health != nil {
		t.Fatal("previous node health leaked")
	}
	if d := read("ai"); d.Port != 32112 || d.ChainName != "旅行" || strings.Join(d.ChainPath, ",") != "A,B" || d.Node != "" {
		t.Fatalf("chain: %+v", d)
	}
	rt.serverMode = true
	if d := read("daily"); !d.Server || d.TunEnabled || d.DNSMode != "" || d.SystemProxyStatus != "" {
		t.Fatalf("server: %+v", d)
	}
	rt.serverMode = false
	fc.running, fc.mode = false, ""
	if d := read("ai"); d.Running || d.Port != 22112 || d.Mode != "direct" || d.Health != nil || d.ChainName != "" || !d.TunEnabled {
		t.Fatalf("stopped: %+v", d)
	}
}

func TestDiagnosticsDiscardChangedRoute(t *testing.T) {
	rt := &appRuntime{core: &fakeCore{running: true, ports: core.Ports{Mixed: 32112}}}
	rt.runDiag = func(string, string, int) diagnostics.DiagnosticReport {
		rt.routingEpoch.Add(1)
		return diagnostics.DiagnosticReport{ExitIP: "192.0.2.12"}
	}
	rec := callDiag(rt.handleDiagnostics, "POST", "/api/diagnostics", `{"channel":"daily"}`)
	if rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "192.0.2.12") {
		t.Fatalf("stale measurements: %s", rec.Body.String())
	}
}

func callDiag(h http.HandlerFunc, method, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}
