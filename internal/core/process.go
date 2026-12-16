package core

import (
	"os"
	"os/exec"
	"sync"
	"time"
)

const maxLogBytes = 2 * 1024 * 1024

type running struct {
	cmd      *exec.Cmd
	job      uintptr
	workDir  string
	logFile  *os.File
	stopLog  chan struct{}
	stopOnce sync.Once
	done     chan struct{}
}

func (r *running) watchLog(path string) {
	if path == "" {
		return
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.stopLog:
			return
		case <-tick.C:
			_ = trimLogIfLarge(path, maxLogBytes)
		}
	}
}

func attachLog(cmd *exec.Cmd, logf *os.File) {
	if logf == nil {
		return
	}
	cmd.Stdout = logf
	cmd.Stderr = logf
}

func closeLog(logf *os.File) {
	if logf != nil {
		_ = logf.Close()
	}
}

func beginRun(cmd *exec.Cmd, workDir, logPath string, logf *os.File, job uintptr) *running {
	r := &running{
		cmd:     cmd,
		job:     job,
		workDir: workDir,
		logFile: logf,
		stopLog: make(chan struct{}),
		done:    make(chan struct{}),
	}
	go r.watchLog(logPath)
	go func() {
		_ = cmd.Wait()
		close(r.done)
	}()
	return r
}

func (r *running) stopMonitor() {
	if r == nil || r.stopLog == nil {
		return
	}
	r.stopOnce.Do(func() { close(r.stopLog) })
}

func waitRun(r *running, d time.Duration) {
	if r == nil || r.done == nil {
		return
	}
	select {
	case <-r.done:
	case <-time.After(d):
	}
}

func closeRunLog(r *running) {
	if r == nil || r.logFile == nil {
		return
	}
	_ = r.logFile.Close()
	r.logFile = nil
}

// openLog opens the kernel log for appending. An empty path disables log output:
// the child starts with nil Stdout/Stderr, which os/exec sends to the null device.
func openLog(path string) (*os.File, error) {
	if path == "" {
		return nil, nil
	}
	if err := trimLogIfLarge(path, maxLogBytes); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
}

func trimLogIfLarge(path string, max int64) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	if st.Size() <= max {
		return nil
	}
	return os.Truncate(path, 0)
}
