package platform

import (
	"os"
	"path/filepath"
	"runtime"

	"proxy-box/internal/brand"
)

// Info describes the machine the UI and updater should target.
type Info struct {
	OS    string       `json:"os"`
	Arch  string       `json:"arch"`
	Shell string       `json:"shell"`
	Caps  Capabilities `json:"capabilities"`
}

// Capabilities tells the UI which desktop features this build can actually perform.
type Capabilities struct {
	Sysproxy   bool `json:"sysproxy"`
	Tray       bool `json:"tray"`
	Shortcut   bool `json:"shortcut"`
	SelfUpdate bool `json:"selfUpdate"`
}

// Current reports the running OS, architecture, and shell family.
func Current() Info {
	shell := "posix"
	if runtime.GOOS == "windows" {
		shell = "powershell"
	}
	return Info{
		OS:    runtime.GOOS,
		Arch:  runtime.GOARCH,
		Shell: shell,
		Caps:  currentCapabilities(),
	}
}

func homeDir() (string, error) {
	return os.UserHomeDir()
}

func overrideConfigDir() (string, bool, error) {
	dir := os.Getenv(brand.Current().HomeEnvVar)
	if dir == "" {
		return "", false, nil
	}
	got, err := ensure(dir)
	return got, true, err
}

func ensure(dir string) (string, error) {
	mode := os.FileMode(0755)
	if brand.Stealth() {
		mode = 0700
	}
	if err := os.MkdirAll(dir, mode); err != nil {
		return "", err
	}
	return dir, nil
}

func joinHome(elem ...string) (string, error) {
	home, err := homeDir()
	if err != nil {
		return "", err
	}
	parts := append([]string{home}, elem...)
	return ensure(filepath.Join(parts...))
}

func configLockFile() (string, error) {
	dir, err := ConfigBaseDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, brand.Current().LockFileName), nil
}
