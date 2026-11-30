package platform

import (
	"os"
	"path/filepath"
)

// ConfigBaseDir is %USERPROFILE%\.proxy-box, or PROXYBOX_HOME when that is set.
func ConfigBaseDir() (string, error) {
	if dir, ok, err := overrideConfigDir(); ok || err != nil {
		return dir, err
	}
	home, err := homeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".proxy-box")
	legacy := filepath.Join(home, ".cursor-box")
	if _, statErr := os.Stat(dir); os.IsNotExist(statErr) {
		if st, lErr := os.Stat(legacy); lErr == nil && st.IsDir() {
			_ = os.Rename(legacy, dir)
		}
	}
	return ensure(dir)
}

// CoreDir is %LOCALAPPDATA%\ProxyBox\core.
func CoreDir() (string, error) {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		return joinHome("AppData", "Local", "ProxyBox", "core")
	}
	return ensure(filepath.Join(base, "ProxyBox", "core"))
}

// WebViewDataDir is %LOCALAPPDATA%\ProxyBox\WebView2Data.
func WebViewDataDir() (string, error) {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		return joinHome("AppData", "Local", "ProxyBox", "WebView2Data")
	}
	return ensure(filepath.Join(base, "ProxyBox", "WebView2Data"))
}

// LockFilePath is unused by the Windows mutex, but stays beside the config for diagnostics.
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
