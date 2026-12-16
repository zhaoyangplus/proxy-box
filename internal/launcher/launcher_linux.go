//go:build linux

package launcher

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

var xdgOpenCommand = "xdg-open"

func LaunchTargetWithProxy(targetID, exePath, proxyURL string, restartIfRunning bool) error {
	proxyURL, err := prepareLaunch(targetID, exePath, proxyURL)
	if err != nil {
		return err
	}
	if restartIfRunning {
		stopMatchingExe(exePath)
		time.Sleep(650 * time.Millisecond)
	}
	return runCommand(command{
		Name:       exePath,
		Args:       []string{"--proxy-server=" + proxyURL},
		Dir:        filepath.Dir(exePath),
		Env:        unixProxyEnviron(proxyURL),
		Setsid:     true,
		Background: true,
	})
}

func stopMatchingExe(exePath string) {
	base := filepath.Base(exePath)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return
	}
	self := os.Getpid()
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return
	}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 1 || pid == self {
			continue
		}
		link, err := os.Readlink(filepath.Join("/proc", entry.Name(), "exe"))
		if err != nil || filepath.Base(link) != base {
			continue
		}
		_ = syscall.Kill(pid, syscall.SIGTERM)
	}
}

func CreateProxyDesktopShortcut(targetID, shortcutTitle, targetExePath string) (string, error) {
	selfExe, err := os.Executable()
	if err != nil {
		return "", err
	}
	desktop, err := userDesktop()
	if err != nil {
		return "", err
	}
	icon := selfExe
	if targetExePath != "" {
		icon = targetExePath
	}
	path := filepath.Join(desktop, shortcutPrefix()+shortcutTitle+".desktop")
	text := DesktopEntryText(shortcutTitle, selfExe, targetID, filepath.Dir(selfExe), icon)
	if err := writeExecFile(path, text); err != nil {
		return "", fmt.Errorf("创建桌面快捷方式失败: %w", err)
	}
	return path, nil
}

func openExternal(target string) error {
	return runCommand(command{Name: xdgOpenCommand, Args: []string{target}})
}

func openDirectory(path string) error { return openExternal(path) }

func openHTTPURL(rawURL string) error { return openExternal(rawURL) }

func openFile(path string) error { return openExternal(path) }
