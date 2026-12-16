package launcher

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"proxy-box/internal/brand"
)

const noProxyList = "localhost,127.0.0.1,::1,.local"

func shortcutPrefix() string {
	if brand.Stealth() {
		return brand.Current().HostBinaryName + "-"
	}
	return "ProxyBox-"
}

func prepareLaunch(targetID, exePath, proxyURL string) (string, error) {
	if exePath == "" {
		return "", fmt.Errorf("未找到 %s 的可执行文件路径，请在路径设置中指定", targetID)
	}
	if _, err := os.Stat(exePath); err != nil {
		return "", fmt.Errorf("可执行文件不存在: %s", exePath)
	}
	proxyURL = strings.TrimSpace(proxyURL)
	if proxyURL == "" {
		return "", fmt.Errorf("代理地址为空")
	}
	return proxyURL, nil
}

func mergeEnv(base []string, override map[string]string) []string {
	filtered := make([]string, 0, len(base)+len(override))
	for _, entry := range base {
		eq := strings.IndexByte(entry, '=')
		if eq <= 0 {
			continue
		}
		key := entry[:eq]
		if _, replace := override[key]; replace {
			continue
		}
		if _, replace := override[strings.ToUpper(key)]; replace {
			continue
		}
		filtered = append(filtered, entry)
	}
	for k, v := range override {
		filtered = append(filtered, k+"="+v)
	}
	return filtered
}

func OpenAppOrPath(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("路径为空")
	}
	clean := filepath.Clean(path)
	st, err := os.Stat(clean)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("路径不存在: %s", clean)
		}
		if os.IsPermission(err) {
			return fmt.Errorf("拒绝访问: %s", clean)
		}
		return fmt.Errorf("无法访问路径: %s", clean)
	}
	if st.IsDir() {
		return openDirectory(clean)
	}
	return openFile(clean)
}

func OpenURL(rawURL string) error {
	rawURL, err := validateHTTPURL(rawURL)
	if err != nil {
		return err
	}
	return openHTTPURL(rawURL)
}

func validateHTTPURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "https://") && !strings.HasPrefix(raw, "http://") {
		return "", fmt.Errorf("仅支持打开 http/https 链接")
	}
	return raw, nil
}

func DesktopEntryText(name, exe, targetID, workDir, icon string) string {
	execLine := quoteDesktopArg(exe) + " " + quoteDesktopArg("--launch") + " " + quoteDesktopArg(targetID)
	var b strings.Builder
	b.WriteString("[Desktop Entry]\n")
	b.WriteString("Type=Application\n")
	b.WriteString("Version=1.0\n")
	b.WriteString("Name=" + name + "\n")
	b.WriteString("Comment=通过 " + brand.Current().AppName + " 自动读取本地代理端口免 TUN 启动\n")
	b.WriteString("Exec=" + execLine + "\n")
	if workDir != "" {
		b.WriteString("Path=" + workDir + "\n")
	}
	if icon != "" {
		b.WriteString("Icon=" + icon + "\n")
	}
	b.WriteString("Terminal=false\n")
	b.WriteString("Categories=Development;\n")
	return b.String()
}

func quoteDesktopArg(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\', '"', '`', '$':
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	b.WriteByte('"')
	return b.String()
}

func CommandLauncherText(exe, targetID string) string {
	return "#!/bin/bash\nexec " + shellSingleQuote(exe) + " --launch " + shellSingleQuote(targetID) + "\n"
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
