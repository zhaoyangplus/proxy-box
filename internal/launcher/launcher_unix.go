//go:build darwin || linux

package launcher

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

type command struct {
	Name       string
	Args       []string
	Dir        string
	Env        []string
	Setsid     bool
	Background bool
}

var runCommand = defaultRunCommand

func defaultRunCommand(c command) error {
	cmd := exec.Command(c.Name, c.Args...)
	if c.Dir != "" {
		cmd.Dir = c.Dir
	}
	if c.Env != nil {
		cmd.Env = c.Env
	}
	if c.Setsid {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	}
	if c.Background {
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("执行 %s 失败: %w", c.Name, err)
		}
		go func() { _ = cmd.Wait() }()
		return nil
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return fmt.Errorf("执行 %s 失败: %w", c.Name, err)
		}
		return fmt.Errorf("执行 %s 失败: %v (%s)", c.Name, err, msg)
	}
	return nil
}

func unixProxyEnviron(proxyURL string) []string {
	return mergeEnv(os.Environ(), map[string]string{
		"HTTP_PROXY":  proxyURL,
		"HTTPS_PROXY": proxyURL,
		"NO_PROXY":    noProxyList,
	})
}

func userDesktop() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Desktop"), nil
}

func writeExecFile(path, content string) error {
	if err := os.WriteFile(path, []byte(content), 0755); err != nil {
		return err
	}
	return os.Chmod(path, 0755)
}
