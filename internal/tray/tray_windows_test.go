//go:build windows && !webonly

package tray

import (
	"sync/atomic"
	"testing"
	"time"

	"proxy-box/internal/singleinstance"
)

// Exercise the actual registration result and WM_CLOSE decision without
// creating a window, touching Explorer, or changing user preferences.
func TestTrayRequiresSuccessfulNotificationRegistration(t *testing.T) {
	for _, native := range []bool{false, true} {
		t.Run(map[bool]string{false: "WebView", true: "Gio"}[native], func(t *testing.T) {
			hides, shutdowns := 0, 0
			m := &Manager{shouldHide: func() bool { hides++; return true }}
			m.SetShutdown(func() { shutdowns++ })
			if native {
				m.UseNativeClose()
			}
			if m.Ready() || m.interceptClose() || hides != 0 {
				t.Fatal("hid while notification area was still starting")
			}
			m.trayHwnd.Store(123)
			if m.addIcon(123, 0, nil) || m.addIcon(0, 456, nil) {
				t.Fatal("accepted a missing icon or callback window")
			}
			ok := false
			add := func(icon *notifyIconDataW) bool {
				if icon.HWnd != 123 || icon.HIcon != 456 || icon.UCallbackMessage != wmTrayCallback {
					t.Fatal("notification icon cannot restore the window")
				}
				return ok
			}
			if m.addIcon(123, 456, add) || m.Ready() || m.interceptClose() || hides != 0 {
				t.Fatal("failed registration allowed the window to disappear")
			}
			ok = true
			if !m.addIcon(123, 456, add) || !m.Ready() || !m.interceptClose() || hides != 1 {
				t.Fatal("registered icon did not honor hide preference")
			}
			m.registered.Store(false) // Explorer lost the previous icon.
			ok = false
			if m.addIcon(123, 456, add) || m.interceptClose() || hides != 1 {
				t.Fatal("continued hiding after lost registration")
			}
			want := 3
			if native {
				want = 0
			}
			if shutdowns != want {
				t.Fatalf("shutdown calls %d, want %d", shutdowns, want)
			}
		})
	}
}

func TestTrayDoesNotBlockOrHideDuringRegistration(t *testing.T) {
	var called atomic.Bool
	m := &Manager{shouldHide: func() bool { called.Store(true); return true }}
	m.UseNativeClose()
	m.trayHwnd.Store(111)
	pending, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		m.addIcon(111, 222, func(*notifyIconDataW) bool {
			close(pending)
			<-release
			return false
		})
	}()
	<-pending
	if m.interceptClose() || called.Load() {
		t.Error("close intercepted before registration completed")
	}
	// No real window was created in this test.
	m.trayHwnd.Store(0)
	m.Cleanup()
	m.Cleanup()
	close(release)
	<-done
	if m.Ready() || m.interceptClose() || m.addIcon(111, 222, nil) || called.Load() {
		t.Fatal("late registration re-enabled hiding after cleanup")
	}
}

func hiddenFixture() *Manager {
	m := new(Manager)
	m.trayHwnd.Store(100)
	m.mainHwnd.Store(200)
	m.registered.Store(true)
	m.UseNativeClose()
	m.markHidden(200)
	return m
}

func queuedRetirement(t *testing.T, m *Manager) uintptr {
	t.Helper()
	var serial uintptr
	m.postRetire(func(hwnd, n uintptr) bool {
		if hwnd != 200 || n == 0 {
			t.Fatalf("wrong window or serial %d/%d", hwnd, n)
		}
		serial = n
		return true
	})
	if serial == 0 {
		t.Fatal("hidden Gio window was not scheduled")
	}
	return serial
}

func TestRetireRequiresCurrentHiddenWindowAndReadyTray(t *testing.T) {
	for _, mode := range []string{"shown", "reopening", "tray lost", "quitting", "new hide", "detached", "new window", "wrong serial"} {
		t.Run(mode, func(t *testing.T) {
			m := hiddenFixture()
			serial := queuedRetirement(t, m)
			m.postRetire(func(uintptr, uintptr) bool { t.Fatal("duplicate retire request"); return false })
			switch mode {
			case "reopening":
				m.cancelRetire()
			case "tray lost":
				m.registered.Store(false)
			case "quitting":
				m.quitting.Store(true)
			case "new hide":
				m.markHidden(200)
			case "detached":
				m.detached(200)
			case "new window":
				m.mainHwnd.Store(201)
			case "wrong serial":
				serial++
			}
			reads := 0
			m.retire(200, serial, func() bool {
				reads++
				return mode == "shown" || mode == "reopening" && reads > 1
			}, func() uintptr {
				t.Fatal("unsafe close")
				return 0
			})
		})
	}
	m := hiddenFixture()
	m.managedClose.Store(false)
	m.postRetire(func(uintptr, uintptr) bool { t.Fatal("WebView posted retirement"); return false })
	m.markHidden(200)
	m.retire(200, 1, func() bool { return false }, func() uintptr { t.Fatal("unsolicited retirement"); return 0 })
}

func TestRetireRetriesAfterAbortAndDetachesOnlyItsOwnWindow(t *testing.T) {
	m := hiddenFixture()
	m.origWndProc.Store(123)
	m.shouldHide = func() bool { t.Fatal("retirement invoked hide callback"); return false }
	m.SetShutdown(func() { t.Fatal("retirement invoked shutdown callback") })
	m.postRetire(func(uintptr, uintptr) bool { return false })
	serial := queuedRetirement(t, m)
	invisible := func() bool { return false }
	if m.Retiring() {
		t.Fatal("queued close should not be in flight")
	}
	if got := m.retire(200, serial, invisible, func() uintptr {
		if !m.Retiring() {
			t.Fatal("Gio cannot identify the idle close")
		}
		return 7
	}); got != 7 || m.mainHwnd.Load() != 200 || m.Retiring() {
		t.Fatal("Gio veto was not respected")
	}
	var shows atomic.Int32
	m.SetOnShow(func() { shows.Add(1) })
	serial = queuedRetirement(t, m)
	m.retire(200, serial, invisible, func() uintptr {
		// Simulate a show request while the original WndProc is handling
		// WM_CLOSE, followed by a nested WM_NCDESTROY on that thread.
		m.ShowMainWindow()
		if shows.Load() != 1 {
			t.Fatal("lost a show request during teardown")
		}
		m.detached(200)
		if !m.Retiring() {
			t.Fatal("nested destruction lost the active close")
		}
		return 0
	})
	if m.mainHwnd.Load() != 0 || m.origWndProc.Load() != 123 || m.hidden.Load() != nil || !m.Ready() || m.Retiring() {
		t.Fatal("window did not detach cleanly")
	}
	m.ShowMainWindow()
	if shows.Load() != 2 {
		t.Fatal("missing host wake after retirement")
	}
	m.mainHwnd.Store(300)
	m.detached(200)
	if m.mainHwnd.Load() != 300 {
		t.Fatal("old WM_NCDESTROY detached a new window")
	}
}

func TestTrayActivationMessagesCanOnlyWakeNativeHost(t *testing.T) {
	m := hiddenFixture()
	m.detached(200)
	old := activeManager.Swap(m)
	t.Cleanup(func() { activeManager.Store(old) })
	shown := make(chan struct{}, 4)
	m.SetOnShow(func() { shown <- struct{}{} })
	actions := make(chan int, 4)
	m.onAction = func(id int, arg string) { actions <- id }
	m.SetShutdown(func() { actions <- MenuQuit })
	trayWndProc(100, singleinstance.TrayActivateMessage, MenuQuit, 0)
	trayWndProc(100, wmCommand, MenuQuit, 0)
	trayWndProc(100, wmClose, 0, 0)
	trayWndProc(101, singleinstance.TrayActivateMessage, 0, 0)
	for _, event := range []struct {
		msg uint32
		arg uintptr
	}{
		{singleinstance.TrayActivateMessage, 0}, {wmTrayCallback, wmLButtonDblClk},
	} {
		trayWndProc(100, event.msg, 0, event.arg)
		select {
		case <-shown:
		case action := <-actions:
			t.Fatalf("activation invoked menu action %d", action)
		case <-time.After(time.Second):
			t.Fatal("tray activation did not wake the host")
		}
	}
	m.menuAction(MenuShowWindow)
	select {
	case id := <-actions:
		if id != MenuShowWindow {
			t.Fatalf("unexpected action %d", id)
		}
	case <-time.After(time.Second):
		t.Fatal("native popup menu failed to dispatch")
	}
}
