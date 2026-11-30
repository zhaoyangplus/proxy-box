//go:build windows

package configurator

import (
	"encoding/json"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"proxy-box/internal/configstore"
)

func applyUserEnv(proxyURL string, st *configstore.StateManifest) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()

	vars := map[string]string{
		"HTTP_PROXY":  proxyURL,
		"HTTPS_PROXY": proxyURL,
		"NO_PROXY":    DefaultNoProxy,
	}

	if !st.UserEnvManaged {
		st.PrevUserEnv = make(map[string]configstore.KeySnapshot)
		for name := range vars {
			val, _, err := k.GetStringValue(name)
			if err == nil {
				st.PrevUserEnv[name] = configstore.KeySnapshot{Existed: true, Value: rawJSON(val)}
			} else {
				st.PrevUserEnv[name] = configstore.KeySnapshot{Existed: false}
			}
		}
		st.UserEnvManaged = true
	}

	for name, val := range vars {
		if err := k.SetStringValue(name, val); err != nil {
			return err
		}
	}
	broadcastEnvChange()
	return nil
}

func restoreUserEnv(st *configstore.StateManifest) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()

	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY"} {
		if snap, ok := st.PrevUserEnv[name]; ok && snap.Existed {
			var s string
			_ = json.Unmarshal(snap.Value, &s)
			_ = k.SetStringValue(name, s)
		} else {
			_ = k.DeleteValue(name)
		}
	}
	st.UserEnvManaged = false
	broadcastEnvChange()
	return nil
}

func broadcastEnvChange() {
	user32 := windows.NewLazySystemDLL("user32.dll")
	sendMessageTimeout := user32.NewProc("SendMessageTimeoutW")
	envPtr, _ := windows.UTF16PtrFromString("Environment")
	const (
		HWND_BROADCAST   = 0xffff
		WM_SETTINGCHANGE = 0x001A
		SMTO_ABORTIFHUNG = 0x0002
	)
	var result uintptr
	_, _, _ = sendMessageTimeout.Call(
		HWND_BROADCAST,
		WM_SETTINGCHANGE,
		0,
		uintptr(unsafe.Pointer(envPtr)),
		SMTO_ABORTIFHUNG,
		1500,
		uintptr(unsafe.Pointer(&result)),
	)
}

func applyCodexTarget(path, proxyURL string, st *configstore.StateManifest) error {
	return applyCodexEnvConfig(path, proxyURL, st)
}

func restoreCodexTarget(path string, st *configstore.StateManifest) error {
	return restoreCodexEnvConfig(path, st)
}

func userEnvAppliedSummary() string {
	return "Windows 用户环境变量: 已同步 HTTP_PROXY / HTTPS_PROXY / NO_PROXY"
}

func userEnvRestoredSummary() string {
	return "Windows 用户环境变量: 已清理还原"
}

func codexAppliedSummary() string {
	return "OpenAI Codex: 已写入 ~/.codex/.env 代理与本地回环排除"
}

func codexRestoredSummary() string {
	return "OpenAI Codex: 已还原 ~/.codex/.env"
}
