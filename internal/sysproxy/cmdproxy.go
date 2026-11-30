package sysproxy

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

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

// cmdBackup is the macOS and Linux record. The first Set keeps Services or Values.
// Later Sets only replace Applied.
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

// beginCmdBackup saves the current settings on the first call and only updates Applied after that.
func beginCmdBackup(path, platformName, applied string, capture func() (cmdBackup, error)) (cmdBackup, error) {
	b, exists, err := loadCmdBackup(path)
	if err != nil {
		return cmdBackup{}, err
	}
	if exists {
		if b.Applied == "" {
			return cmdBackup{}, errors.New("系统代理备份缺少 appliedServer")
		}
		if b.Platform != platformName {
			return cmdBackup{}, errors.New("系统代理备份与当前平台不一致")
		}
	} else {
		b, err = capture()
		if err != nil {
			return cmdBackup{}, err
		}
		b.Platform = platformName
	}
	b.Applied = applied
	if err := writeJSON(path, b); err != nil {
		return cmdBackup{}, err
	}
	return b, nil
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
