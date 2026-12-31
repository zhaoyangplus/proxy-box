// Package sysproxy sets and restores the system proxy.
// Windows writes the per-user Internet Settings registry.
// macOS and Linux call the desktop tools. Each platform stores the previous
// values in sysproxy-backup.json so RecoverIfStale can put them back.
package sysproxy

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"proxy-box/internal/configstore"
)

// DefaultBypass is the ProxyOverride value used for a normal system proxy.
// It is the v2rayN Windows exception list followed by <local>.
const DefaultBypass = "localhost;127.*;10.*;172.16.*;172.17.*;172.18.*;172.19.*;172.20.*;172.21.*;172.22.*;172.23.*;172.24.*;172.25.*;172.26.*;172.27.*;172.28.*;172.29.*;172.30.*;172.31.*;192.168.*;<local>"

const backupName = "sysproxy-backup.json"

const (
	nameProxyEnable   = "ProxyEnable"
	nameProxyServer   = "ProxyServer"
	nameProxyOverride = "ProxyOverride"
	nameAutoConfigURL = "AutoConfigURL"
)

// InternetSetOptionW flags. 39 notifies settings listeners. 37 reloads WinINet.
const (
	internetOptionSettingsChanged uintptr = 39
	internetOptionRefresh         uintptr = 37
)

// Registry reads and writes values under
// HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings.
// DeleteValue succeeds when the value is already absent.
type Registry interface {
	GetString(name string) (value string, exists bool, err error)
	GetDWord(name string) (value uint32, exists bool, err error)
	SetString(name, value string) error
	SetDWord(name string, value uint32) error
	DeleteValue(name string) error
}

type dwordState struct {
	Existed bool   `json:"existed"`
	Value   uint32 `json:"value"`
}

type stringState struct {
	Existed bool   `json:"existed"`
	Value   string `json:"value"`
}

// backup is the on-disk record for one period of proxy ownership.
// AppliedServer is the ProxyServer value this program wrote.
type backup struct {
	ProxyEnable   dwordState  `json:"proxyEnable"`
	ProxyServer   stringState `json:"proxyServer"`
	ProxyOverride stringState `json:"proxyOverride"`
	AutoConfigURL stringState `json:"autoConfigURL"`
	AppliedServer string      `json:"appliedServer"`
}

// Client sets and restores the system proxy through an injected registry and
// an injected InternetSetOptionW callback.
type Client struct {
	mu        sync.Mutex
	reg       Registry
	setOption func(option uintptr) error
	path      string
}

// New returns a Client that stores its backup at backupPath.
// setOption receives InternetSetOptionW option flags. Tests pass a fake.
func New(reg Registry, setOption func(option uintptr) error, backupPath string) *Client {
	return &Client{reg: reg, setOption: setOption, path: backupPath}
}

// BackupPath is ~/.proxy-box/sysproxy-backup.json, beside the configstore files.
func BackupPath() (string, error) {
	dir, err := configstore.BaseDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, backupName), nil
}

// Set writes ProxyEnable=1, ProxyServer=host:port, and ProxyOverride=bypass,
// then deletes AutoConfigURL and refreshes WinINet. An empty bypass uses
// DefaultBypass. Port changes keep the previous values only while we own the
// old listener. Re-enabling after a takeover starts a new backup.
func (c *Client) Set(host string, port int, bypass string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.set(host, port, bypass)
}

// Restore is idempotent. With no backup it returns nil.
// When the current ProxyServer differs from AppliedServer, another program
// owns the setting. Restore then deletes the backup and leaves the registry
// unchanged. Otherwise it restores each key, refreshes WinINet, and deletes
// the backup. Keys that did not exist are deleted rather than set to empty.
func (c *Client) Restore() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.restore()
}

// RecoverIfStale calls Restore when a backup exists and the core is not running.
func (c *Client) RecoverIfStale(coreRunning bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if coreRunning {
		return nil
	}
	return c.restore()
}

func (c *Client) set(host string, port int, bypass string) error {
	if err := c.ready(); err != nil {
		return err
	}
	server, err := proxyServer(host, port)
	if err != nil {
		return err
	}
	if bypass == "" {
		bypass = DefaultBypass
	}

	b, exists, err := loadBackup(c.path)
	if err != nil {
		return err
	}
	if exists && b.AppliedServer == "" {
		return fmt.Errorf("系统代理备份缺少 appliedServer")
	}
	now, err := c.snapshot()
	if err != nil {
		return err
	}
	previous := b
	if !exists || !now.ownedBy(b.AppliedServer) {
		b = now
	}
	b.AppliedServer = server
	if err := saveBackup(c.path, b); err != nil {
		return err
	}
	target := backup{
		ProxyEnable: dwordState{true, 1}, ProxyServer: stringState{true, server},
		ProxyOverride: stringState{true, bypass},
	}
	if err := c.change(now, target); err != nil {
		// A failed port change must leave the original listener recoverable.
		if exists && previous.AppliedServer != server {
			if current, readErr := c.snapshot(); readErr == nil && current == now {
				err = errors.Join(err, saveBackup(c.path, previous))
			}
		}
		return err
	}
	return nil
}

func (c *Client) restore() error {
	if err := c.ready(); err != nil {
		return err
	}
	b, exists, err := loadBackup(c.path)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	if b.AppliedServer == "" {
		return fmt.Errorf("系统代理备份缺少 appliedServer")
	}
	current, err := c.snapshot()
	if err != nil {
		return err
	}
	if !current.ownedBy(b.AppliedServer) {
		return removeBackup(c.path)
	}
	if err := c.change(current, b); err != nil {
		return err
	}
	return removeBackup(c.path)
}

func (b backup) ownedBy(server string) bool {
	return b.ProxyEnable.Value == 1 && b.ProxyServer.Value == server && strings.TrimSpace(b.AutoConfigURL.Value) == ""
}

func (c *Client) ready() error {
	if c.reg == nil {
		return fmt.Errorf("未配置注册表")
	}
	if c.path == "" {
		return fmt.Errorf("未配置系统代理备份路径")
	}
	return nil
}

func (c *Client) snapshot() (backup, error) {
	var b backup
	enable, ok, err := c.reg.GetDWord(nameProxyEnable)
	if err != nil {
		return b, err
	}
	b.ProxyEnable = dwordState{Existed: ok, Value: enable}

	server, ok, err := c.reg.GetString(nameProxyServer)
	if err != nil {
		return b, err
	}
	b.ProxyServer = stringState{Existed: ok, Value: server}

	override, ok, err := c.reg.GetString(nameProxyOverride)
	if err != nil {
		return b, err
	}
	b.ProxyOverride = stringState{Existed: ok, Value: override}

	auto, ok, err := c.reg.GetString(nameAutoConfigURL)
	if err != nil {
		return b, err
	}
	b.AutoConfigURL = stringState{Existed: ok, Value: auto}
	return b, nil
}

// A half-written setting (for example, our server with the original PAC)
// looks like an external takeover. Undo our own completed writes now, while
// the before and intended values are known, so a later retry is unambiguous.
func (c *Client) change(before, target backup) error {
	write := func(from, to backup) error {
		for _, item := range []struct {
			name     string
			from, to stringState
		}{
			{nameProxyServer, from.ProxyServer, to.ProxyServer},
			{nameProxyOverride, from.ProxyOverride, to.ProxyOverride},
			{nameAutoConfigURL, from.AutoConfigURL, to.AutoConfigURL},
		} {
			if item.from != item.to {
				if err := c.restoreString(item.name, item.to); err != nil {
					return err
				}
			}
		}
		if from.ProxyEnable != to.ProxyEnable {
			if err := c.restoreDWord(nameProxyEnable, to.ProxyEnable); err != nil {
				return err
			}
		}
		return c.notify()
	}
	err := write(before, target)
	if err == nil {
		return nil
	}
	current, readErr := c.snapshot()
	if readErr != nil || current == before {
		return errors.Join(err, readErr)
	}
	// Do not roll back an external change made during the failed write.
	if current.ProxyServer != target.ProxyServer || current.ProxyEnable != target.ProxyEnable && current.ProxyEnable != before.ProxyEnable ||
		current.AutoConfigURL != target.AutoConfigURL && current.AutoConfigURL != before.AutoConfigURL ||
		current.ProxyOverride != target.ProxyOverride && current.ProxyOverride != before.ProxyOverride {
		return err
	}
	return errors.Join(err, write(current, before))
}

func (c *Client) restoreDWord(name string, state dwordState) error {
	if !state.Existed {
		return c.reg.DeleteValue(name)
	}
	return c.reg.SetDWord(name, state.Value)
}

func (c *Client) restoreString(name string, state stringState) error {
	if !state.Existed {
		return c.reg.DeleteValue(name)
	}
	return c.reg.SetString(name, state.Value)
}

func (c *Client) notify() error {
	if c.setOption == nil {
		return fmt.Errorf("未配置 WinINet 刷新")
	}
	if err := c.setOption(internetOptionSettingsChanged); err != nil {
		return err
	}
	return c.setOption(internetOptionRefresh)
}

func proxyServer(host string, port int) (string, error) {
	if host == "" || strings.ContainsAny(host, " \t;:\\/") {
		return "", fmt.Errorf("系统代理主机无效")
	}
	if port < 1 || port > 65535 {
		return "", fmt.Errorf("系统代理端口无效")
	}
	return host + ":" + strconv.Itoa(port), nil
}

// ParseWindowsProxyServer normalizes a Windows Internet Settings ProxyServer
// value (e.g. "127.0.0.1:7897" or "http=127.0.0.1:7897;https=127.0.0.1:7897")
// into an HTTP proxy URL. Returns "" if empty or unusable.
func ParseWindowsProxyServer(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var httpsAddr, httpAddr, fallback string
	for _, part := range strings.Split(raw, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if k, v, ok := strings.Cut(part, "="); ok {
			k = strings.ToLower(strings.TrimSpace(k))
			v = strings.TrimSpace(v)
			if v == "" {
				continue
			}
			switch k {
			case "https":
				httpsAddr = v
			case "http":
				httpAddr = v
			case "socks":
				if fallback == "" {
					if !strings.Contains(v, "://") {
						v = "socks5://" + v
					}
					fallback = v
				}
			}
		} else if fallback == "" {
			fallback = part
		}
	}
	chosen := httpsAddr
	if chosen == "" {
		chosen = httpAddr
	}
	if chosen == "" {
		chosen = fallback
	}
	if chosen == "" {
		return ""
	}
	if !strings.Contains(chosen, "://") {
		chosen = "http://" + chosen
	}
	return chosen
}

func loadBackup(path string) (backup, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return backup{}, false, nil
		}
		return backup{}, false, err
	}
	var b backup
	if err := json.Unmarshal(data, &b); err != nil {
		return backup{}, false, fmt.Errorf("读取系统代理备份失败: %w", err)
	}
	return b, true, nil
}

func saveBackup(path string, b backup) error {
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := writeAtomic(path, data); err != nil {
		return fmt.Errorf("保存系统代理备份失败: %w", err)
	}
	return nil
}

func removeBackup(path string) error {
	err := os.Remove(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "sysproxy-backup-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
