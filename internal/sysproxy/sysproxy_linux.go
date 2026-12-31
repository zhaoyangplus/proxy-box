//go:build linux

package sysproxy

import (
	"os"
	"sync"
)

// linuxLive guards the backup file and the desktop tools against overlapping calls.
var linuxLive sync.Mutex
var linuxStatusCache cmdStatusCache

func Check(port int) Status {
	linuxLive.Lock()
	defer linuxLive.Unlock()
	return linuxStatusCache.check(port, func(run cmdRun) (cmdBackup, error) {
		env := linuxHost()
		env.Run = run
		family, _ := classifyDesktop(env.Getenv("XDG_CURRENT_DESKTOP"), env.Getenv("DESKTOP_SESSION"))
		return readLinux(env, family)
	})
}

func linuxHost() linuxCmds {
	return linuxCmds{Run: runHost, LookPath: lookHost, Getenv: os.Getenv}
}

// Set enables the Linux desktop proxy for GNOME-family or KDE sessions.
func Set(host string, port int, bypass string) error {
	linuxLive.Lock()
	defer linuxLive.Unlock()
	linuxStatusCache = cmdStatusCache{}
	path, err := unixBackupPath()
	if err != nil {
		return err
	}
	return setLinux(linuxHost(), path, host, port, bypass)
}

// Restore writes the backed up GNOME or KDE proxy settings back.
func Restore() error {
	linuxLive.Lock()
	defer linuxLive.Unlock()
	linuxStatusCache = cmdStatusCache{}
	path, err := unixBackupPath()
	if err != nil {
		return err
	}
	return restoreLinux(linuxHost(), path)
}

// RecoverIfStale restores a leftover Linux backup when the core is not running.
func RecoverIfStale(coreRunning bool) error {
	linuxLive.Lock()
	defer linuxLive.Unlock()
	path, err := unixBackupPath()
	if err != nil {
		return err
	}
	env := linuxHost()
	return restoreUnlessCoreRunning(coreRunning, func() error {
		return restoreLinux(env, path)
	})
}

// ActiveProxyURL returns "" on Linux; callers also inspect environment proxy variables.
func ActiveProxyURL() string {
	return ""
}
