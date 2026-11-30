//go:build linux

package platform

import (
	"os"
	"path/filepath"
	"strings"
)

// ConfigBaseDir is ~/.proxy-box, or PROXYBOX_HOME when that is set.
func ConfigBaseDir() (string, error) {
	if dir, ok, err := overrideConfigDir(); ok || err != nil {
		return dir, err
	}
	return joinHome(".proxy-box")
}

// CoreDir is ${XDG_DATA_HOME:-~/.local/share}/proxy-box/core.
func CoreDir() (string, error) {
	if base := os.Getenv("XDG_DATA_HOME"); base != "" {
		return ensure(filepath.Join(base, "proxy-box", "core"))
	}
	return joinHome(".local", "share", "proxy-box", "core")
}

// WebViewDataDir is ${XDG_CACHE_HOME:-~/.cache}/proxy-box/webkit.
func WebViewDataDir() (string, error) {
	if base := os.Getenv("XDG_CACHE_HOME"); base != "" {
		return ensure(filepath.Join(base, "proxy-box", "webkit"))
	}
	return joinHome(".cache", "proxy-box", "webkit")
}

// LockFilePath prefers ${XDG_RUNTIME_DIR}/proxy-box.lock and falls back beside the config.
func LockFilePath() (string, error) {
	if base := os.Getenv("XDG_RUNTIME_DIR"); base != "" {
		if err := os.MkdirAll(base, 0700); err != nil {
			return "", err
		}
		return filepath.Join(base, "proxy-box.lock"), nil
	}
	dir, err := ConfigBaseDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "proxy-box.lock"), nil
}

func currentCapabilities() Capabilities {
	return Capabilities{Sysproxy: linuxDesktopProxy(), Tray: true, Shortcut: true, SelfUpdate: true}
}

func linuxDesktopProxy() bool {
	desk := strings.ToLower(os.Getenv("XDG_CURRENT_DESKTOP") + " " + os.Getenv("DESKTOP_SESSION"))
	for _, name := range []string{"gnome", "ubuntu", "budgie", "cinnamon", "mate", "kde", "plasma"} {
		if strings.Contains(desk, name) {
			return true
		}
	}
	return false
}
