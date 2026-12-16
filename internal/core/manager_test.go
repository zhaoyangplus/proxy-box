//go:build windows

package core

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestJobCloseKillsHiddenChild(t *testing.T) {
	comspec := os.Getenv("ComSpec")
	if comspec == "" {
		t.Fatal("ComSpec is empty")
	}
	dir := t.TempDir()
	logPath := filepath.Join(dir, testLogFileName())
	child, err := startChild(comspec, dir, logPath, []string{"/d", "/c", "ping", "-n", "40", "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cleanupRun(child) })
	attr := child.cmd.SysProcAttr
	if attr == nil || !attr.HideWindow || attr.CreationFlags&windows.CREATE_NO_WINDOW == 0 {
		t.Fatalf("flags %+v", attr)
	}
	if child.cmd.Stdout != child.logFile || child.cmd.Stderr != child.logFile {
		t.Fatalf("stdio %T", child.cmd.Stdout)
	}
	if _, isPipe := child.cmd.Stdout.(*os.File); !isPipe {
		t.Fatal("stdout is not the log file")
	}
	deadline := time.Now().Add(2 * time.Second)
	for !processAlive(child.cmd.Process.Pid) {
		if time.Now().After(deadline) {
			t.Fatal("child never became alive")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if n := visibleWindowCount(child.cmd.Process.Pid); n != 0 {
		t.Fatalf("visible windows %d", n)
	}
	if err := windows.CloseHandle(windows.Handle(child.job)); err != nil {
		t.Fatal(err)
	}
	child.job = 0
	select {
	case <-child.done:
	case <-time.After(3 * time.Second):
		t.Fatal("child still running after job close")
	}
	if processAlive(child.cmd.Process.Pid) {
		t.Fatal("pid still alive")
	}
}

func TestStopOverlapsChildExit(t *testing.T) {
	m := NewManager(t.TempDir())
	t.Cleanup(func() { _ = m.Stop() })
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PROXYBOX_FAKE_CORE", "1")
	t.Setenv("PROXYBOX_FAKE_EXIT", "")

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	first, err := m.Start(ctx, exe, stoppedOverlapParams(), nil)
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	done := m.run.done
	m.mu.Unlock()
	stopErr := make(chan error, 1)
	go func() {
		<-done
		stopErr <- m.Stop()
	}()
	out, killErr := exec.Command("taskkill", "/F", "/PID", strconv.Itoa(first.PID)).CombinedOutput()
	if killErr != nil {
		t.Fatalf("taskkill %v %s", killErr, out)
	}
	select {
	case err := <-stopErr:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stop hung")
	}
	waitNotRunning(t, m, 2*time.Second)

	ctx, cancel = context.WithTimeout(context.Background(), 8*time.Second)
	second, err := m.Start(ctx, exe, stoppedOverlapParams(), nil)
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	if !second.Running || second.PID == 0 || second.PID == first.PID {
		t.Fatalf("second %+v first pid %d", second, first.PID)
	}
}

func TestStaleExitLeavesCurrentRun(t *testing.T) {
	m := NewManager(t.TempDir())
	logf, err := os.Create(filepath.Join(t.TempDir(), "stale.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer logf.Close()
	job, err := newJob()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	close(done)
	run := &running{done: done, stopLog: make(chan struct{}), logFile: logf, job: uintptr(job)}
	m.mu.Lock()
	m.phase = phaseRunning
	m.generation = 2
	m.run = run
	m.mu.Unlock()

	m.watchDone(1, run)
	if !m.Status().Running {
		t.Fatal("stale exit stopped the run")
	}
	if !jobOpen(job) {
		t.Fatal("stale exit closed the job")
	}
	if _, err := logf.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}

	m.watchDone(2, run)
	if m.Status().Running {
		t.Fatal("current exit left the run up")
	}
	if jobOpen(job) {
		t.Fatal("job still open")
	}
	if _, err := logf.Write([]byte("y")); err == nil {
		t.Fatal("log still open")
	}
}

func jobOpen(h windows.Handle) bool {
	var dup windows.Handle
	err := windows.DuplicateHandle(windows.CurrentProcess(), h, windows.CurrentProcess(), &dup, 0, false, windows.DUPLICATE_SAME_ACCESS)
	if err != nil {
		return false
	}
	_ = windows.CloseHandle(dup)
	return true
}
