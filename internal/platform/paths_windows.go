package platform

import (
	"os"
	"path/filepath"

	"proxy-box/internal/brand"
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
	prof := brand.Current()
	dir := filepath.Join(home, prof.ConfigDirName)
	if !brand.Stealth() {
		legacy := filepath.Join(home, ".cursor-box")
		if _, statErr := os.Stat(dir); os.IsNotExist(statErr) {
			if st, lErr := os.Stat(legacy); lErr == nil && st.IsDir() {
				_ = os.Rename(legacy, dir)
			}
		}
	}
	return ensure(dir)
}

// CoreDir is %LOCALAPPDATA%\ProxyBox\core.
func CoreDir() (string, error) {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		return joinHome("AppData", "Local", brand.Current().DataDirName, "core")
	}
	return ensure(filepath.Join(base, brand.Current().DataDirName, "core"))
}

// WebViewDataDir is %LOCALAPPDATA%\ProxyBox\WebView2Data.
func WebViewDataDir() (string, error) {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		return joinHome("AppData", "Local", brand.Current().DataDirName, "WebView2Data")
	}
	return ensure(filepath.Join(base, brand.Current().DataDirName, "WebView2Data"))
}

// LockFilePath is unused by the Windows mutex, but stays beside the config for diagnostics.
func LockFilePath() (string, error) {
	return configLockFile()
}

func currentCapabilities() Capabilities {
	return Capabilities{Sysproxy: true, Tray: true, Shortcut: true, SelfUpdate: !brand.Current().DisableUpdate}
}
