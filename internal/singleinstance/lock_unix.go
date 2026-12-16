//go:build !windows

package singleinstance

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"proxy-box/internal/brand"
	"proxy-box/internal/platform"
)

// ErrAlreadyRunning means another Proxy Box process owns the session.
var ErrAlreadyRunning = errors.New("proxy box is already running")

// Lock is the single-instance hold. Release is safe to call more than once.
type Lock struct {
	file     *os.File
	listener net.Listener
	mu       sync.Mutex
	activate func()
	once     sync.Once
}

// Options controls how a second launch behaves.
type Options struct {
	Title     string
	Restarted bool
}

// Acquire locks the runtime file. A second process pings the Unix socket and returns ErrAlreadyRunning.
func Acquire(opt Options) (*Lock, error) {
	path, err := platform.LockFilePath()
	if err != nil {
		return nil, err
	}
	attempts := 1
	if opt.Restarted {
		attempts = 25
	}
	var last error
	for attempt := 0; attempt < attempts; attempt++ {
		lock, err := tryLock(path)
		if err == nil {
			return lock, nil
		}
		last = err
		if errors.Is(err, ErrAlreadyRunning) && attempt+1 < attempts {
			time.Sleep(150 * time.Millisecond)
			continue
		}
		if errors.Is(err, ErrAlreadyRunning) {
			ping(socketPath(path))
			return nil, ErrAlreadyRunning
		}
		return nil, err
	}
	if last == nil {
		last = ErrAlreadyRunning
	}
	return nil, last
}

func tryLock(path string) (*Lock, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
			return nil, ErrAlreadyRunning
		}
		return nil, err
	}
	ln, err := net.Listen("unix", socketPath(path))
	if err != nil {
		_ = os.Remove(socketPath(path))
		ln, err = net.Listen("unix", socketPath(path))
	}
	if err != nil {
		_ = unix.Flock(int(f.Fd()), unix.LOCK_UN)
		_ = f.Close()
		return nil, err
	}
	lock := &Lock{file: f, listener: ln}
	go lock.accept()
	return lock, nil
}

func (l *Lock) accept() {
	for {
		conn, err := l.listener.Accept()
		if err != nil {
			return
		}
		_ = conn.Close()
		l.mu.Lock()
		fn := l.activate
		l.mu.Unlock()
		if fn != nil {
			fn()
		}
	}
}

// SetActivate runs when another process asks this one to show its window.
func (l *Lock) SetActivate(fn func()) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.activate = fn
	l.mu.Unlock()
}

// Release unlocks the file and removes the socket.
func (l *Lock) Release() {
	if l == nil {
		return
	}
	l.once.Do(func() {
		if l.listener != nil {
			_ = l.listener.Close()
		}
		if l.file != nil {
			_ = unix.Flock(int(l.file.Fd()), unix.LOCK_UN)
			_ = l.file.Close()
		}
	})
}

func socketPath(lockPath string) string {
	return filepath.Join(filepath.Dir(lockPath), brand.Current().SockFileName)
}

func ping(path string) {
	conn, err := net.DialTimeout("unix", path, 300*time.Millisecond)
	if err != nil {
		return
	}
	_ = conn.Close()
}
