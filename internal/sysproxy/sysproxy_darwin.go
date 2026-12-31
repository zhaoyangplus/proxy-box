//go:build darwin

package sysproxy

import "sync"

// darwinLive guards the backup file and networksetup against overlapping calls.
var darwinLive sync.Mutex
var darwinStatusCache cmdStatusCache

func Check(port int) Status {
	darwinLive.Lock()
	defer darwinLive.Unlock()
	return darwinStatusCache.check(port, readDarwin)
}

// Set enables the macOS system proxy for each active network service.
func Set(host string, port int, bypass string) error {
	darwinLive.Lock()
	defer darwinLive.Unlock()
	darwinStatusCache = cmdStatusCache{}
	path, err := unixBackupPath()
	if err != nil {
		return err
	}
	return setDarwin(runHost, path, host, port, bypass)
}

// Restore writes the backed up network services back through networksetup.
func Restore() error {
	darwinLive.Lock()
	defer darwinLive.Unlock()
	darwinStatusCache = cmdStatusCache{}
	path, err := unixBackupPath()
	if err != nil {
		return err
	}
	return restoreDarwin(runHost, path)
}

// RecoverIfStale restores a leftover macOS backup when the core is not running.
func RecoverIfStale(coreRunning bool) error {
	darwinLive.Lock()
	defer darwinLive.Unlock()
	path, err := unixBackupPath()
	if err != nil {
		return err
	}
	return restoreUnlessCoreRunning(coreRunning, func() error {
		return restoreDarwin(runHost, path)
	})
}

// ActiveProxyURL returns "" on macOS; callers also inspect environment proxy variables.
func ActiveProxyURL() string {
	return ""
}
