//go:build windows && !webonly && !gio

package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"proxy-box/internal/desktop"
	"proxy-box/internal/tray"
	"proxy-box/internal/web"
	"proxy-box/ui"
)

// Opt in on a Windows desktop. The real WebView loads embedded resources and
// loopback fixtures. No system proxy, external services or user profile.
func TestLiveTrayWebView(t *testing.T) {
	if os.Getenv("PROXYBOX_LIVE_TRAY") != "1" {
		t.Skip("set PROXYBOX_LIVE_TRAY=1 on a Windows desktop")
	}
	// WebView2 holds profile files until its host exits. A parent test owns
	// the temporary directory so cleanup happens after the UI process ends.
	dir := os.Getenv("PROXYBOX_TEST_PANEL_DIR")
	if dir == "" {
		root := t.TempDir()
		profile := filepath.Join(root, "profile")
		child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestLiveTrayWebView$", "-test.v", "-test.timeout=115s")
		child.Env = append(os.Environ(), "PROXYBOX_TEST_PANEL_DIR="+profile)
		output, err := child.CombinedOutput()
		t.Log(string(output))
		// Renderer processes can keep cache files open briefly after their
		// host exits. Only retry cleanup on the profile created by this test.
		if !filepath.IsAbs(root) || filepath.Dir(profile) != root {
			t.Fatal("unexpected temporary profile path")
		}
		deadline := time.Now().Add(12 * time.Second)
		for {
			if e := os.RemoveAll(profile); e == nil {
				break
			} else if time.Now().After(deadline) {
				t.Fatal(e)
			}
			time.Sleep(200 * time.Millisecond)
		}
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	win, err := desktop.New(desktop.WindowOptions{Title: "Proxy Box UI test", Width: 900, Height: 620, DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer closeDesktop(win)
	hub := newSSEHub()
	rt := &appRuntime{hub: hub, visibilityChanged: make(chan struct{}, 1)}
	p := &trayPanel{rt: rt, view: win}
	rt.panel = p
	manager := tray.NewManager(nil, func() bool { p.hide(); return true })
	manager.SetOnShow(func() { p.restore(false) })
	manager.AttachMainWindow(win.(interface{ Handle() uintptr }).Handle())
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(ui.Files)))
	mux.HandleFunc("/api/events", handleEvents(hub, rt))
	mux.HandleFunc("/api/tray/park", p.handlePark)
	var loads, requests, nodeViews atomic.Int32
	nodes := make([]map[string]any, 1000)
	for i := range nodes {
		nodes[i] = map[string]any{"name": fmt.Sprintf("JP %04d", i), "type": "http", "delayMs": 35, "alive": true}
	}
	data, _ := json.Marshal(map[string]any{"nodes": nodes, "currentSelect": "JP 0000", "resolvedNode": "JP 0000"})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		switch r.URL.Path {
		case "/api/core/status":
			fmt.Fprint(w, `{"running":true,"mode":"rule","mixedPort":27890,"aiDedicatedPort":27892,"settings":{}}`)
		case "/api/speedtest/status":
			nodeViews.Add(1)
			fmt.Fprint(w, "{}")
		case "/api/nodes/list":
			loads.Add(1)
			w.Write(data)
		case "/api/connections":
			fmt.Fprint(w, `{"count":0,"uploadTotal":0,"downloadTotal":0,"connections":[]}`)
		case "/api/chains":
			fmt.Fprint(w, `{"chains":[]}`)
		default:
			fmt.Fprint(w, "{}")
		}
	})
	p.url, err = web.StartLocal(mux)
	if err != nil {
		t.Fatal(err)
	}
	win.Navigate(p.url + "#resume-nodes")
	go func() {
		defer win.Dispatch(win.Terminate)
		wait := func(label string, d time.Duration, ready func() bool) bool {
			deadline := time.Now().Add(d)
			for time.Now().Before(deadline) {
				if ready() {
					return true
				}
				time.Sleep(100 * time.Millisecond)
			}
			t.Errorf("timed out waiting for %s, requests=%d lists=%d", label, requests.Load(), loads.Load())
			return false
		}
		if !wait("first render", 15*time.Second, func() bool { return hub.hasClients() && loads.Load() > 0 }) {
			return
		}
		time.Sleep(3 * time.Second)
		visible := webViewPrivateBytes()
		win.Dispatch(func() { p.hide(); win.Hide() })
		time.Sleep(3 * time.Second)
		if !rt.trayHidden.Load() {
			t.Error("hide failed")
			return
		}
		hidden := webViewPrivateBytes()
		prev := requests.Load()
		if !wait("idle unload", 70*time.Second, func() bool { return !hub.hasClients() }) {
			return
		}
		time.Sleep(3 * time.Second)
		idle := webViewPrivateBytes()
		t.Logf("1000 nodes, WebView child private bytes visible=%d hidden=%d unloaded=%d, hidden refresh requests=%d", visible, hidden, idle, requests.Load()-prev)
		if requests.Load() != prev {
			t.Error("page still polling while hidden")
		}
		old, views := loads.Load(), nodeViews.Load()
		if views == 0 {
			t.Error("node view did not initialize")
		}
		win.Dispatch(win.Show)
		if !wait("restore", 15*time.Second, func() bool {
			return !rt.trayHidden.Load() && hub.hasClients() && loads.Load() > old && nodeViews.Load() > views
		}) {
			return
		}
		t.Logf("restored and reloaded node list")
	}()
	if err := win.Run(); err != nil {
		t.Fatal(err)
	}
}

// Sum private commit for this test's descendants, excluding the Go host.
// This is an observation for benchmarks, not a hardware-dependent threshold.
func webViewPrivateBytes() uintptr {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(snap)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	children := map[uint32][]uint32{}
	for err := windows.Process32First(snap, &entry); err == nil; err = windows.Process32Next(snap, &entry) {
		children[entry.ParentProcessID] = append(children[entry.ParentProcessID], entry.ProcessID)
	}
	info := windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")
	var total uintptr
	queue := children[uint32(os.Getpid())]
	for len(queue) > 0 {
		pid := queue[0]
		queue = append(queue[1:], children[pid]...)
		delete(children, pid)
		proc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_VM_READ, false, pid)
		if err != nil {
			continue
		}
		var m struct {
			Size, Faults uint32
			Counters     [8]uintptr
			Private      uintptr
		}
		m.Size = uint32(unsafe.Sizeof(m))
		if ok, _, _ := info.Call(uintptr(proc), uintptr(unsafe.Pointer(&m)), uintptr(m.Size)); ok != 0 {
			total += m.Private
		}
		windows.CloseHandle(proc)
	}
	return total
}
