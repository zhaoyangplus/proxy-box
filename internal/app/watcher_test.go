package app

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/detector"
)

func TestLiveWatcherSteadyState(t *testing.T) {
	// Five minutes on a simulated 1.2s clock. The old every-third-tick
	// schedule did 84 scans including startup, regardless of visibility.
	for _, tc := range []struct {
		name                               string
		running, connected, hidden, server bool
		want                               int
	}{
		{"visible", true, true, false, false, 20},
		{"tray", true, true, true, false, 6},
		{"no-browser", true, false, false, false, 6},
		{"server", true, false, false, true, 6},
		{"stopped", false, true, false, false, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var scans int
			hub := newSSEHub()
			if tc.connected {
				ch := hub.subscribe()
				defer hub.unsubscribe(ch)
			}
			rt := &appRuntime{core: &fakeCore{running: tc.running}, serverMode: tc.server, detect: func() detector.SystemSnapshot {
				scans++
				return detector.SystemSnapshot{}
			}}
			rt.trayHidden.Store(tc.hidden)
			w := liveWatcher{rt: rt, hub: hub}
			start := time.Unix(100, 0)
			for elapsed := time.Duration(0); elapsed <= 5*time.Minute; elapsed += watchTick {
				w.check(t.Context(), start.Add(elapsed), "same", false)
			}
			if scans != tc.want {
				t.Fatalf("scans %d want %d", scans, tc.want)
			}
		})
	}
}

func TestLiveWatcherEventsAndFallback(t *testing.T) {
	hub := newSSEHub()
	fc := &fakeCore{running: true}
	var scans int
	node := "first"
	rt := &appRuntime{core: fc, hub: hub, serverMode: true, detect: func() detector.SystemSnapshot {
		scans++
		return detector.SystemSnapshot{ActiveClient: detector.ProxyClientInfo{ActiveNode: node}}
	}}
	w := liveWatcher{rt: rt, hub: hub}
	at := time.Unix(100, 0)
	check := func(stamp string, wake bool, expected int) {
		t.Helper()
		w.check(t.Context(), at, stamp, wake)
		if scans != expected {
			t.Fatalf("got %d scans, want %d", scans, expected)
		}
		at = at.Add(watchTick)
	}
	check("old", false, 1)
	check("new", false, 2)
	check("new", false, 2)
	fc.ports.Mixed = 29000
	check("new", false, 3)
	rt.routingEpoch.Add(1)
	check("new", false, 4)
	client := hub.subscribe()
	defer hub.unsubscribe(client)
	requireWake := func() {
		t.Helper()
		select {
		case <-hub.wakeWatcher:
		default:
			t.Fatal("missing immediate wakeup")
		}
	}
	requireWake()
	second := hub.subscribe()
	hub.unsubscribe(second)
	select {
	case <-hub.wakeWatcher:
		t.Fatal("extra scan for another subscriber")
	default:
	}
	check("new", true, 5)
	if len(client) != 1 {
		t.Fatal("no snapshot on reconnect")
	}
	rt.trayHidden.Store(true)
	at = at.Add(20 * time.Second)
	check("new", false, 5)
	rt.trayHidden.Store(false)
	check("new", true, 6)
	if len(client) != 2 {
		t.Fatal("no snapshot on restore")
	}
	node = "externally-changed"
	at = at.Add(16 * time.Second)
	check("new", false, 7)
	if len(client) != 3 || w.previous.ActiveClient.ActiveNode != node {
		t.Fatal("missed external update")
	}
	fc.running = false
	rt.broadcastCore("stopped", "", 0, 0)
	requireWake()
	check("new", true, 8)
}

func TestLiveWatcherKeepsManagedPortCadence(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	port := mustPort(t, srv.URL)
	scans := 0
	rt := &appRuntime{core: &fakeCore{running: true}, detect: func() detector.SystemSnapshot {
		scans++
		return detector.SystemSnapshot{
			AppConfig:    configstore.AppConfig{ManagedApps: map[string]bool{"cursor": true}},
			ActiveClient: detector.ProxyClientInfo{ID: "builtin", Running: true, ProxyHost: "127.0.0.1", DedicatedPort: port},
		}
	}}
	w := liveWatcher{rt: rt, hub: newSSEHub()}
	at := time.Unix(100, 0)
	for i := 0; i < 3; i++ {
		w.check(t.Context(), at.Add(time.Duration(i)*watchTick), "cfg", false)
	}
	if scans != 1 {
		t.Fatal(scans)
	}
	w.check(t.Context(), at.Add(3*watchTick), "cfg", false)
	if scans != 2 {
		t.Fatal("runtime listener change did not trigger detection")
	}
}

// One iteration represents a minute of ticks without sleeping. The server
// detector uses real process/file inspection in an isolated config directory.
func BenchmarkWatcherIdleMinute(b *testing.B) {
	dir := b.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "LOCALAPPDATA", "XDG_DATA_HOME", "PROXYBOX_HOME"} {
		b.Setenv(key, dir)
	}
	configstore.SetBaseDir(dir)
	b.Cleanup(func() { configstore.SetBaseDir("") })
	rt := &appRuntime{core: &fakeCore{running: true}, serverMode: true, detect: detector.DetectServer}
	start := time.Unix(100, 0)
	prev := rt.snapshot()
	stamp := detector.FastConfigStamp()
	b.Run("previous", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			for n := 1; n <= 50; n++ {
				if detector.FastConfigStamp() != stamp || n%3 == 0 {
					_ = rt.snapshot()
				}
			}
		}
	})
	b.Run("no-clients", func(b *testing.B) {
		hub := newSSEHub()
		b.ReportAllocs()
		for b.Loop() {
			w := liveWatcher{rt: rt, hub: hub, previous: prev, stamp: stamp, status: rt.core.Status(), lastScan: start}
			for n := 1; n <= 50; n++ {
				w.check(b.Context(), start.Add(time.Duration(n)*watchTick), detector.FastConfigStamp(), false)
			}
		}
	})
}
