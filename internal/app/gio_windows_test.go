//go:build windows && gio && !webonly

package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	gio "gioui.org/app"
	"golang.org/x/sys/windows"

	"proxy-box/internal/nativeui"
	"proxy-box/internal/tray"
)

// Real notification icon, renderer, message pump and restart. Only the API
// data is synthetic. No proxy process is launched and no settings are changed.
func TestGioParkedDesktop(t *testing.T) {
	if os.Getenv("PROXYBOX_LIVE_GIO") != "1" {
		t.Skip("opt in on a Windows desktop with PROXYBOX_LIVE_GIO=1")
	}
	if os.Getenv("PROXYBOX_GIO_PARK_TEST") == "1" {
		go func() {
			if err := exerciseGioSession(); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			os.Exit(0)
		}()
		gio.Main()
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 65*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestGioParkedDesktop$", "-test.v", "-test.timeout=60s")
	child.Dir = t.TempDir()
	child.Env = append(os.Environ(), "PROXYBOX_GIO_PARK_TEST=1", "PROXYBOX_HOME="+child.Dir)
	out, err := child.CombinedOutput()
	t.Log(string(out))
	if err != nil {
		t.Fatal(err)
	}
}

func exerciseGioSession() error {
	rt := &appRuntime{visibilityChanged: make(chan struct{}, 1)}
	var initialized, traffic atomic.Int32
	m := tray.NewManager(nil, nil)
	m.UseNativeClose()
	s := &gioSession{rt: rt, delay: 1200 * time.Millisecond, reopen: make(chan struct{}, 1), retire: m.RetireHidden}
	m.SetOnShow(func() { s.visibility(false) })
	s.host = nativeui.Host{Title: "Gio · 托盘恢复验证", Tray: true, Version: "test", Hidden: rt.trayHidden.Load, Retiring: m.Retiring, Attach: func(hwnd uintptr) { m.AttachMainWindow(hwnd); initialized.Add(1) }, Call: func(_ context.Context, method, path string, _ []byte) ([]byte, error) {
		switch path {
		case "/api/core/status":
			return []byte(`{"running":true,"mode":"rule","mixedPort":27890,"aiDedicatedPort":27892}`), nil
		case "/api/gio/overview":
			return []byte(`{"daily":"JP 01","ai":"US 01","feeds":1,"nodes":500}`), nil
		case "/api/connections?summary=1":
			traffic.Add(1)
		}
		return []byte("{}"), nil
	}}
	m.Start("Gio · 托盘恢复验证")
	defer m.Cleanup()
	done := make(chan error, 1)
	go func() { done <- s.run(context.Background()) }()
	wait := func(reason string, test func() bool) error {
		timeout := time.After(9 * time.Second)
		for !test() {
			select {
			case err := <-done:
				return fmt.Errorf("session closed during %s: %v", reason, err)
			case <-timeout:
				return fmt.Errorf("%s timed out windows=%d requests=%d hidden=%t", reason, initialized.Load(), traffic.Load(), rt.trayHidden.Load())
			case <-time.After(30 * time.Millisecond):
			}
		}
		return nil
	}
	if err := wait("load", func() bool { return traffic.Load() > 0 && m.Ready() }); err != nil {
		return err
	}
	printWS := func(label string) {
		var mem struct {
			Size, Faults uint32
			Counters     [9]uintptr
			PrivateWS    uintptr
			Shared       uint64
		}
		mem.Size = uint32(unsafe.Sizeof(mem))
		ok, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo").Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&mem)), uintptr(mem.Size))
		if ok != 0 {
			fmt.Printf("%s private WS %.1f MiB\n", label, float64(mem.PrivateWS)/(1<<20))
		}
	}
	time.Sleep(500 * time.Millisecond)
	printWS("initial")
	s.visibility(true)
	m.HideMainWindow()
	time.Sleep(120 * time.Millisecond)
	m.ShowMainWindow()
	if err := wait("rapid restore", func() bool { return !rt.trayHidden.Load() }); err != nil {
		return err
	}
	time.Sleep(s.delay + 200*time.Millisecond)
	if initialized.Load() != 1 || s.current.Load() == nil {
		return errors.New("rapid restore lost window")
	}
	for cycle := 0; cycle < 3; cycle++ {
		s.visibility(true)
		m.HideMainWindow()
		if err := wait("retire", func() bool { return s.current.Load() == nil }); err != nil {
			return err
		}
		n := traffic.Load()
		time.Sleep(1100 * time.Millisecond)
		printWS("tray")
		if n != traffic.Load() {
			return errors.New("requests during sleep")
		}
		if cycle == 2 {
			s.stopParked.Store(true)
			m.ShowMainWindow()
			select {
			case err := <-done:
				return err
			case <-time.After(4 * time.Second):
				return errors.New("quit from tray failed")
			}
		}
		start := time.Now()
		m.ShowMainWindow()
		if err := wait("recreate", func() bool { return initialized.Load() == int32(cycle+2) && traffic.Load() > n }); err != nil {
			return err
		}
		fmt.Printf("reload %d took %dms\n", cycle+1, time.Since(start).Milliseconds())
		time.Sleep(500 * time.Millisecond)
		printWS("restored")
	}
	return errors.New("unreachable")
}
