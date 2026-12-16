//go:build darwin

package launcher

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var (
	openCommand = "open"
	killCommand = "killall"
)

func LaunchTargetWithProxy(targetID, exePath, proxyURL string, restartIfRunning bool) error {
	proxyURL, err := prepareLaunch(targetID, exePath, proxyURL)
	if err != nil {
		return err
	}
	if restartIfRunning {
		stopDarwinApp(exePath)
		time.Sleep(650 * time.Millisecond)
	}
	if app := appBundlePath(exePath); app != "" {
		args := []string{"-na", app}
		for _, kv := range []string{
			"HTTP_PROXY=" + proxyURL,
			"HTTPS_PROXY=" + proxyURL,
			"NO_PROXY=" + noProxyList,
		} {
			args = append(args, "--env", kv)
		}
		args = append(args, "--args", "--proxy-server="+proxyURL)
		return runCommand(command{Name: openCommand, Args: args})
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

func stopDarwinApp(exePath string) {
	name := filepath.Base(exePath)
	if app := appBundlePath(exePath); app != "" {
		name = strings.TrimSuffix(filepath.Base(app), ".app")
	}
	if name == "" || name == string(filepath.Separator) {
		return
	}
	_ = runCommand(command{Name: killCommand, Args: []string{"-TERM", name}})
}

func appBundlePath(exePath string) string {
	clean := filepath.Clean(exePath)
	sep := byte(filepath.Separator)
	for i := 0; i+4 <= len(clean); i++ {
		if !strings.EqualFold(clean[i:i+4], ".app") {
			continue
		}
		end := i + 4
		if end == len(clean) || clean[end] == sep {
			return clean[:end]
		}
	}
	return ""
}

func CreateProxyDesktopShortcut(targetID, shortcutTitle, _ string) (string, error) {
	selfExe, err := os.Executable()
	if err != nil {
		return "", err
	}
	desktop, err := userDesktop()
	if err != nil {
		return "", err
	}
	path := filepath.Join(desktop, shortcutPrefix()+shortcutTitle+".command")
	if err := writeExecFile(path, CommandLauncherText(selfExe, targetID)); err != nil {
		return "", fmt.Errorf("创建桌面快捷方式失败: %w", err)
	}
	return path, nil
}

func openDirectory(path string) error {
	return runCommand(command{Name: openCommand, Args: []string{path}})
}

func openHTTPURL(rawURL string) error {
	return runCommand(command{Name: openCommand, Args: []string{rawURL}})
}

func openFile(path string) error {
	return runCommand(command{Name: openCommand, Args: []string{path}})
}
