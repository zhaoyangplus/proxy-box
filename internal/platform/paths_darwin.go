//go:build darwin

package platform

import "proxy-box/internal/brand"

// ConfigBaseDir is ~/.proxy-box, or PROXYBOX_HOME when that is set.
func ConfigBaseDir() (string, error) {
	if dir, ok, err := overrideConfigDir(); ok || err != nil {
		return dir, err
	}
	return joinHome(brand.Current().ConfigDirName)
}

// CoreDir is ~/Library/Application Support/ProxyBox/core.
func CoreDir() (string, error) {
	return joinHome("Library", "Application Support", brand.Current().DataDirName, "core")
}

// WebViewDataDir is ~/Library/Caches/ProxyBox/WebKit.
func WebViewDataDir() (string, error) {
	return joinHome("Library", "Caches", brand.Current().DataDirName, "WebKit")
}

// LockFilePath is the flock file under the config directory.
func LockFilePath() (string, error) {
	return configLockFile()
}

func currentCapabilities() Capabilities {
	return Capabilities{Sysproxy: true, Tray: true, Shortcut: true, SelfUpdate: !brand.Current().DisableUpdate}
}
