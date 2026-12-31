//go:build windows

package singleinstance

import (
	"errors"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const mutexName = `Local\ProxyBoxSingleInstanceMutex_v1`

// A Gio window can be unloaded while the instance and its notification
// icon stay alive. Activation is a standalone message with no command ID.
const (
	TrayWindowClass     = "ProxyBoxTrayClass"
	TrayActivateMessage = 0x8000 + 0x351
)

// ErrAlreadyRunning means another Proxy Box process owns the session.
var ErrAlreadyRunning = errors.New("proxy box is already running")

// Lock is the single-instance hold. Release is safe to call more than once.
type Lock struct {
	release func()
}

// Options controls how a second launch behaves.
type Options struct {
	Title     string
	Restarted bool
}

// Acquire takes the Windows mutex. A running instance is focused and reported as ErrAlreadyRunning.
func Acquire(opt Options) (*Lock, error) {
	name, err := windows.UTF16PtrFromString(mutexName)
	if err != nil {
		return nil, err
	}
	attempts := 1
	if opt.Restarted {
		attempts = 25
	}
	var handle windows.Handle
	for attempt := 0; attempt < attempts; attempt++ {
		handle, err = windows.CreateMutex(nil, false, name)
		if err != windows.ERROR_ALREADY_EXISTS {
			break
		}
		if handle != 0 {
			_ = windows.CloseHandle(handle)
			handle = 0
		}
		if attempt+1 < attempts {
			time.Sleep(150 * time.Millisecond)
		}
	}
	if err == windows.ERROR_ALREADY_EXISTS {
		focusWindow(opt.Title)
		return nil, ErrAlreadyRunning
	}
	if err != nil && handle == 0 {
		return nil, err
	}
	var once bool
	return &Lock{release: func() {
		if once || handle == 0 {
			return
		}
		once = true
		_ = windows.CloseHandle(handle)
		handle = 0
	}}, nil
}

// Release frees the mutex.
func (l *Lock) Release() {
	if l != nil && l.release != nil {
		l.release()
	}
}

// SetActivate is unused on Windows. The window and tray receive activation directly.
func (l *Lock) SetActivate(func()) {}

func focusWindow(title string) {
	if title == "" {
		return
	}
	user32 := windows.NewLazySystemDLL("user32.dll")
	findWindow := user32.NewProc("FindWindowW")
	showWindow := user32.NewProc("ShowWindow")
	setFg := user32.NewProc("SetForegroundWindow")
	titlePtr, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	hwnd, _, _ := findWindow.Call(0, uintptr(unsafe.Pointer(titlePtr)))
	if hwnd != 0 {
		showWindow.Call(hwnd, 9)
		setFg.Call(hwnd)
		// It may have been retired while ShowWindow waited for its thread.
		if visible, _, _ := user32.NewProc("IsWindowVisible").Call(hwnd); visible != 0 {
			return
		}
	}
	cls, _ := windows.UTF16PtrFromString(TrayWindowClass)
	tray, _, _ := findWindow.Call(uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(cls)))
	if tray != 0 {
		user32.NewProc("PostMessageW").Call(tray, TrayActivateMessage, 0, 0)
	}
}
