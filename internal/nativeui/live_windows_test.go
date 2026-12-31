//go:build windows && gio && !webonly

package nativeui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"gioui.org/app"
	"golang.org/x/sys/windows"

	"proxy-box/internal/mihomo"
	"proxy-box/internal/tray"
)

// Run on an interactive Windows desktop. Gio's app.Main never returns on
// Windows, so only the disposable child enters it. This host has no proxy
// runtime, network client, system settings or real subscription data.
func TestLiveGio(t *testing.T) {
	if os.Getenv("PROXYBOX_LIVE_GIO") != "1" {
		t.Skip("set PROXYBOX_LIVE_GIO=1 on an interactive Windows desktop")
	}
	if os.Getenv("PROXYBOX_GIO_TEST_CHILD") == "1" {
		go func() {
			if err := runLiveGio(); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			os.Exit(0)
		}()
		app.Main()
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 75*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLiveGio$", "-test.v", "-test.timeout=70s")
	child.Dir = t.TempDir()
	child.Env = append(os.Environ(), "PROXYBOX_GIO_TEST_CHILD=1", "PROXYBOX_HOME="+child.Dir)
	data, err := child.CombinedOutput()
	t.Log(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "Gio lifecycle complete") {
		t.Fatal("child exited before completing lifecycle checks")
	}
}

func runLiveGio() error {
	var hidden atomic.Bool
	var requests, traffic, restores atomic.Int64
	var handle atomic.Uintptr
	m := tray.NewManager(nil, nil)
	m.UseNativeClose()
	nodes := mihomo.NodeListResult{TotalCount: 1000, AliveCount: 1000, CurrentSelect: "JP 0000", ResolvedNode: "JP 0000"}
	for i := 0; i < 1000; i++ {
		nodes.Nodes = append(nodes.Nodes, mihomo.NodeOption{Name: fmt.Sprintf("JP %04d", i), Type: "Http", DelayMs: 30 + i%80, Alive: true, Selected: i == 0})
	}
	fixture, err := json.Marshal(nodes)
	if err != nil {
		return err
	}
	started := time.Now()
	u := New(Host{
		Title: "Proxy Box · Gio 本机验证", Version: "test", Tray: true, Hidden: hidden.Load,
		Attach: func(hwnd uintptr) {
			if handle.Load() != hwnd {
				m.AttachMainWindow(hwnd)
				handle.Store(hwnd)
			}
		},
		Call: func(_ context.Context, method, path string, _ []byte) ([]byte, error) {
			requests.Add(1)
			switch method + " " + path {
			case "GET /api/core/status":
				return []byte(`{"running":true,"mode":"rule","mixedPort":27890,"aiDedicatedPort":27892}`), nil
			case "GET /api/gio/overview":
				return []byte(`{"daily":"JP 0000","ai":"JP 0001","feeds":1,"nodes":1000}`), nil
			case "GET /api/connections?summary=1":
				traffic.Add(1)
				return []byte(`{"count":3,"uploadTotal":1000,"downloadTotal":8000}`), nil
			case "POST /api/nodes/list":
				return fixture, nil
			case "GET /api/speedtest/status":
				return []byte(`{}`), nil
			default:
				return nil, fmt.Errorf("unexpected UI request: %s %s", method, path)
			}
		},
	})
	m.SetOnShow(func() {
		if hidden.Swap(false) {
			restores.Add(1)
			u.Wake()
		}
	})
	m.Start("Proxy Box · Gio 本机验证")
	defer m.Cleanup()
	stopped := make(chan error, 1)
	go func() { stopped <- u.Run() }()
	visible := func() bool {
		h := handle.Load()
		if h == 0 {
			return false
		}
		v, _, _ := windows.NewLazySystemDLL("user32.dll").NewProc("IsWindowVisible").Call(h)
		return v != 0
	}
	// Evaluate each predicate on the UI thread. No injected frames during
	// CPU measurements or while the native window is hidden.
	wait := func(label string, ready func() bool) error {
		deadline := time.NewTimer(12 * time.Second)
		defer deadline.Stop()
		for {
			reply := make(chan bool, 1)
			u.results <- func() { reply <- ready() }
			u.win.Invalidate()
			select {
			case ok := <-reply:
				if ok {
					return nil
				}
			case err := <-stopped:
				return fmt.Errorf("Gio closed before %s: %v", label, err)
			case <-deadline.C:
				return fmt.Errorf("timeout waiting for %s; API requests=%d", label, requests.Load())
			}
			time.Sleep(40 * time.Millisecond)
		}
	}
	home := func() bool {
		return visible() && u.Page == "overview" && u.Core.Running && u.overview.latest.Nodes == 1000 && u.frame > 1
	}
	if err := wait("overview", home); err != nil {
		return err
	}
	fmt.Printf("Gio window + initial overview ready_ms=%d\n", time.Since(started).Milliseconds())
	if err := gioMemory("startup"); err != nil {
		return err
	}
	if err := measureGio("overview"); err != nil {
		return err
	}
	if traffic.Load() == 0 {
		return errors.New("visible overview made no traffic request")
	}
	if err := wait("1000 nodes", func() bool {
		u.Go("nodes")
		return len(u.nodes.visible) == 1000 && u.nodes.list.Position.Count > 0 && u.nodes.list.Position.Count < 1000
	}); err != nil {
		return err
	}
	if err := measureGio("nodes_1000"); err != nil {
		return err
	}
	if err := wait("return to overview", func() bool {
		u.Go("overview")
		return home() && !u.Busy("home.state") && !u.Busy("home.traffic")
	}); err != nil {
		return err
	}
	// The real tray must have a registered icon before hiding, so there is
	// always a way back to the application. Do not bypass this safety check.
	trayDeadline := time.Now().Add(5 * time.Second)
	for !m.Ready() && time.Now().Before(trayDeadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if !m.Ready() {
		m.HideMainWindow()
		if !visible() {
			return errors.New("window hidden despite tray registration failure")
		}
		return errors.New("tray unavailable; window correctly stayed visible, restore not exercised")
	}
	hidden.Store(true)
	m.HideMainWindow()
	if visible() {
		return errors.New("native window still visible after hide")
	}
	time.Sleep(300 * time.Millisecond)
	prev := requests.Load()
	if err := measureGio("hidden"); err != nil {
		return err
	}
	fmt.Printf("hidden requests=%d\n", requests.Load()-prev)
	if requests.Load() != prev || !hidden.Load() || visible() {
		return errors.New("hidden window still polling or became visible")
	}
	before := traffic.Load()
	m.ShowMainWindow()
	// Let the real WM_SHOWWINDOW callback invalidate the window first.
	deadline := time.Now().Add(8 * time.Second)
	for traffic.Load() == before && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if restores.Load() == 0 || hidden.Load() || !visible() || traffic.Load() == before {
		return errors.New("show did not restore the window and resume traffic polling")
	}
	if err := wait("restored overview", home); err != nil {
		return err
	}
	if err := gioMemory("restored"); err != nil {
		return err
	}
	u.Quit()
	select {
	case err := <-stopped:
		if err != nil {
			return err
		}
	case <-time.After(5 * time.Second):
		return errors.New("Gio failed to exit")
	}
	fmt.Printf("Gio lifecycle complete; restored=%d, WebView2 children=0\n", restores.Load())
	return nil
}

func gioCPUTime() (time.Duration, error) {
	var created, exited, kernel, user windows.Filetime
	err := windows.GetProcessTimes(windows.CurrentProcess(), &created, &exited, &kernel, &user)
	ticks := func(v windows.Filetime) uint64 { return uint64(v.HighDateTime)<<32 | uint64(v.LowDateTime) }
	return time.Duration(ticks(kernel)+ticks(user)) * 100 * time.Nanosecond, err
}

func measureGio(label string) error {
	start, err := gioCPUTime()
	if err != nil {
		return err
	}
	at := time.Now()
	time.Sleep(3 * time.Second)
	end, err := gioCPUTime()
	if err != nil {
		return err
	}
	elapsed := time.Since(at)
	fmt.Printf("%s cpu_ms=%d elapsed_ms=%d idle_cpu_one_core=%.2f%%\n", label,
		(end - start).Milliseconds(), elapsed.Milliseconds(), 100*float64(end-start)/float64(elapsed))
	return gioMemory(label)
}

func gioMemory(label string) error {
	// PROCESS_MEMORY_COUNTERS_EX2. PrivateUsage is private commit, not
	// resident memory. The Go heap sample does not force a collection.
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	var m struct {
		Size, Faults                    uint32
		PeakWorkingSet, WorkingSet      uintptr
		Other                           [6]uintptr
		PrivateUsage, PrivateWorkingSet uintptr
		SharedCommit                    uint64
	}
	m.Size = uint32(unsafe.Sizeof(m))
	info := windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")
	ok, _, err := info.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&m)), uintptr(m.Size))
	if ok == 0 {
		return err
	}
	if m.PrivateWorkingSet == 0 || m.PrivateWorkingSet > m.WorkingSet {
		return fmt.Errorf("invalid private working set: %+v", m)
	}
	const mib = 1 << 20
	fmt.Printf("%s source=K32GetProcessMemoryInfo/EX2 private_ws_mib=%.2f private_commit_mib=%.2f ws_mib=%.2f HeapAlloc_MiB=%.2f Sys_MiB=%.2f HeapReleased_MiB=%.2f NumGC=%d\n",
		label, float64(m.PrivateWorkingSet)/mib, float64(m.PrivateUsage)/mib, float64(m.WorkingSet)/mib,
		float64(stats.HeapAlloc)/mib, float64(stats.Sys)/mib, float64(stats.HeapReleased)/mib, stats.NumGC)
	return noGioWebViewChild()
}

func noGioWebViewChild() error {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snap)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	children := map[uint32][]uint32{}
	webview := map[uint32]bool{}
	for err = windows.Process32First(snap, &entry); err == nil; err = windows.Process32Next(snap, &entry) {
		children[entry.ParentProcessID] = append(children[entry.ParentProcessID], entry.ProcessID)
		if strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), "msedgewebview2.exe") {
			webview[entry.ProcessID] = true
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return err
	}
	queue := children[uint32(os.Getpid())]
	for len(queue) > 0 {
		pid := queue[0]
		if webview[pid] {
			return errors.New("Gio started a WebView2 descendant")
		}
		queue = append(queue[1:], children[pid]...)
		delete(children, pid)
	}
	return nil
}
