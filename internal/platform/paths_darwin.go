//go:build darwin

package platform

import "path/filepath"

// ConfigBaseDir is ~/.proxy-box, or PROXYBOX_HOME when that is set.
func ConfigBaseDir() (string, error) {
	if dir, ok, err := overrideConfigDir(); ok || err != nil {
		return dir, err
	}
	return joinHome(".proxy-box")
}

// CoreDir is ~/Library/Application Support/ProxyBox/core.
func CoreDir() (string, error) {
	return joinHome("Library", "Application Support", "ProxyBox", "core")
}

// WebViewDataDir is ~/Library/Caches/ProxyBox/WebKit.
func WebViewDataDir() (string, error) {
	return joinHome("Library", "Caches", "ProxyBox", "WebKit")
}

// LockFilePath is the flock file under the config directory.
func LockFilePath() (string, error) {
	dir, err := ConfigBaseDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "proxy-box.lock"), nil
}

func currentCapabilities() Capabilities {
	return Capabilities{Sysproxy: true, Tray: true, Shortcut: true, SelfUpdate: true}
}
