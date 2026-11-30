//go:build darwin || linux

package configurator

import (
	"os"
	"strings"
	"time"

	"proxy-box/internal/configstore"
)

func applyUserEnv(proxyURL string, st *configstore.StateManifest) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	path := ShellRCFile(os.Getenv("SHELL"), home)
	if err := UpsertManagedEnv(path, proxyURL, proxyURL, DefaultNoProxy); err != nil {
		return err
	}
	st.UserEnvManaged = true
	return nil
}

func restoreUserEnv(st *configstore.StateManifest) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if err := RemoveManagedEnv(ShellRCFile(os.Getenv("SHELL"), home)); err != nil {
		return err
	}
	st.UserEnvManaged = false
	return nil
}

func applyCodexTarget(path, proxyURL string, st *configstore.StateManifest) error {
	_, existed, err := ReadEnvFile(path)
	if err != nil {
		return err
	}
	tb, already := st.Targets["codex"]
	sessionStart := !already || !tb.Managed
	saveOriginalBackup("codex_env", path, sessionStart)
	if sessionStart {
		tb = configstore.TargetBackupState{
			Managed:     true,
			FileExisted: existed,
			Keys:        map[string]configstore.KeySnapshot{},
			EnvKeys:     map[string]configstore.KeySnapshot{},
		}
	}
	if err := upsertManagedBlock(path, commentedProxyLines(proxyURL, proxyURL, DefaultNoProxy)); err != nil {
		return err
	}
	tb.Managed = true
	tb.AppliedProxy = proxyURL
	tb.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	st.Targets["codex"] = tb
	return nil
}

func restoreCodexTarget(path string, st *configstore.StateManifest) error {
	tb := st.Targets["codex"]
	if err := RemoveManagedEnv(path); err != nil {
		return err
	}
	if !tb.FileExisted {
		if raw, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(raw)) == "" {
			_ = os.Remove(path)
		}
	}
	tb.Managed = false
	st.Targets["codex"] = tb
	return nil
}

func userEnvAppliedSummary() string {
	return "Shell 环境变量: 已同步 HTTP_PROXY / HTTPS_PROXY / NO_PROXY"
}

func userEnvRestoredSummary() string {
	return "Shell 环境变量: 已删除托管区块"
}

func codexAppliedSummary() string {
	return "OpenAI Codex: 已写入 ~/.codex/config.toml 代理标记"
}

func codexRestoredSummary() string {
	return "OpenAI Codex: 已删除 ~/.codex/config.toml 代理标记"
}
