package sysproxy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"proxy-box/internal/platform"
)

const (
	platformDarwin = "darwin"
	platformGNOME  = "gnome"
	platformKDE    = "kde"
	desktopNone    = "none"
	desktopOther   = "other"
)

// cmdRun executes one program. The returned error means the program failed.
type cmdRun func(name string, args ...string) (string, error)

// Cached only for display. Set/Restore invalidate this under the platform lock
// and always decide ownership from a fresh, uncached snapshot.
type cmdStatusCache struct {
	at     time.Time
	port   int
	status Status
}

func (c *cmdStatusCache) check(port int, read func(cmdRun) (cmdBackup, error)) Status {
	expected, err := proxyServer("127.0.0.1", port)
	if err != nil {
		return Unknown
	}
	if c.port == port && time.Since(c.at) < 10*time.Second {
		return c.status
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	current, err := read(func(name string, args ...string) (string, error) {
		return runHostContext(ctx, name, args...)
	})
	status := Unknown
	if err == nil {
		status = current.status(expected)
	}
	*c = cmdStatusCache{at: time.Now(), port: port, status: status}
	return status
}

// cmdBackup is the macOS and Linux record for one period of proxy ownership.
type cmdBackup struct {
	Platform string            `json:"platform"`
	Applied  string            `json:"applied"`
	Services []serviceSnapshot `json:"services,omitempty"`
	Values   map[string]string `json:"values,omitempty"`
}

type proxyEndpoint struct {
	Enabled bool   `json:"enabled"`
	Server  string `json:"server"`
	Port    string `json:"port"`
}

type serviceSnapshot struct {
	Name   string        `json:"name"`
	HTTP   proxyEndpoint `json:"http"`
	HTTPS  proxyEndpoint `json:"https"`
	SOCKS  proxyEndpoint `json:"socks"`
	Bypass []string      `json:"bypass"`
}

func (b cmdBackup) status(expected string) Status {
	switch b.Platform {
	case platformDarwin:
		return darwinStatus(b.Services, expected)
	case platformGNOME, platformKDE:
		return linuxStatus(b.Platform, b.Values, expected)
	default:
		return Unknown
	}
}

func unixBackupPath() (string, error) {
	dir, err := platform.ConfigBaseDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, backupName), nil
}

func restoreUnlessCoreRunning(coreRunning bool, restore func() error) error {
	if coreRunning {
		return nil
	}
	return restore()
}

func call(run cmdRun, name string, args ...string) (string, error) {
	out, err := run(name, args...)
	if err != nil {
		return out, wrapCmd(err)
	}
	return out, nil
}

func wrapCmd(err error) error {
	if err == nil {
		return nil
	}
	if permissionDenied(err) {
		return fmt.Errorf("系统代理权限被拒绝: %w", err)
	}
	return fmt.Errorf("系统代理命令失败: %w", err)
}

func permissionDenied(err error) bool {
	msg := strings.ToLower(err.Error())
	for _, part := range []string{
		"permission",
		"privilege",
		"not permitted",
		"authorization",
		"权限",
	} {
		if strings.Contains(msg, part) {
			return true
		}
	}
	return false
}

func loadCmdBackup(path string) (cmdBackup, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cmdBackup{}, false, nil
		}
		return cmdBackup{}, false, err
	}
	var b cmdBackup
	if err := json.Unmarshal(data, &b); err != nil {
		return cmdBackup{}, false, fmt.Errorf("读取系统代理备份失败: %w", err)
	}
	return b, true, nil
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := writeAtomic(path, data); err != nil {
		return fmt.Errorf("保存系统代理备份失败: %w", err)
	}
	return nil
}

// Re-enabling after a takeover must preserve the replacement proxy. For a
// partial takeover, keep the old backup for any listeners we still own.
// The returned function restores the previous backup if a port change fails.
func beginCmdBackup(path, applied string, current cmdBackup) (func() error, error) {
	b, exists, err := loadCmdBackup(path)
	if err != nil {
		return nil, err
	}
	previous := b
	if exists {
		if b.Applied == "" {
			return nil, errors.New("系统代理备份缺少 appliedServer")
		}
		if b.Platform != current.Platform {
			return nil, errors.New("系统代理备份与当前平台不一致")
		}
	}
	switch {
	case !exists:
		b = current
	case current.status(b.Applied) == Unknown:
		return nil, errors.New("无法确定当前系统代理，已保留原备份")
	case current.Platform == platformDarwin:
		b.Services = b.darwinRestoreTargets(current.Services)
	default:
		b.Values = b.linuxRestoreTargets(current.Values)
	}
	b.Applied = applied
	if err := writeJSON(path, b); err != nil {
		return nil, err
	}
	return func() error {
		if exists && previous.Applied != applied {
			return writeJSON(path, previous)
		}
		return nil
	}, nil
}

func openCmdBackup(path string) (cmdBackup, bool, error) {
	b, exists, err := loadCmdBackup(path)
	if err != nil || !exists {
		return b, exists, err
	}
	if b.Applied == "" {
		return b, true, errors.New("系统代理备份缺少 appliedServer")
	}
	return b, true, nil
}

func splitBypass(bypass string) []string {
	if strings.TrimSpace(bypass) == "" {
		bypass = DefaultBypass
	}
	var out []string
	seen := map[string]bool{}
	add := func(item string) {
		if item == "" || seen[item] {
			return
		}
		seen[item] = true
		out = append(out, item)
	}
	for _, part := range strings.Split(bypass, ";") {
		part = strings.TrimSpace(part)
		if part == "<local>" {
			add("localhost")
			add("*.local")
			add("127.0.0.1")
			continue
		}
		add(part)
	}
	return out
}

func readyPath(run cmdRun, backupPath string) error {
	if run == nil {
		return errors.New("未配置系统代理命令")
	}
	if backupPath == "" {
		return errors.New("未配置系统代理备份路径")
	}
	return nil
}
