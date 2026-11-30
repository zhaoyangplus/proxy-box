package sysproxy

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// linuxCmds is the injectable Linux command surface.
type linuxCmds struct {
	Run      cmdRun
	LookPath func(file string) (string, error)
	Getenv   func(key string) string
}

func setLinux(env linuxCmds, backupPath, host string, port int, bypass string) error {
	if err := readyPath(env.Run, backupPath); err != nil {
		return err
	}
	if env.Getenv == nil {
		return errors.New("未配置桌面环境")
	}
	applied, err := proxyServer(host, port)
	if err != nil {
		return err
	}
	family, label := classifyDesktop(env.Getenv("XDG_CURRENT_DESKTOP"), env.Getenv("DESKTOP_SESSION"))
	portText := strconv.Itoa(port)
	switch family {
	case platformGNOME:
		return setGNOME(env.Run, backupPath, applied, host, portText, bypass)
	case platformKDE:
		return setKDE(env, backupPath, applied, host, portText, bypass)
	case desktopNone:
		return errors.New("未检测到桌面环境，不支持系统代理")
	default:
		return fmt.Errorf("当前桌面环境不支持系统代理: %s", label)
	}
}

func restoreLinux(env linuxCmds, backupPath string) error {
	if err := readyPath(env.Run, backupPath); err != nil {
		return err
	}
	b, exists, err := openCmdBackup(backupPath)
	if err != nil || !exists {
		return err
	}
	switch b.Platform {
	case platformGNOME:
		err = restoreGNOME(env.Run, b.Values)
	case platformKDE:
		err = restoreKDE(env, b.Values)
	default:
		return errors.New("系统代理备份与当前平台不一致")
	}
	if err != nil {
		return err
	}
	return removeBackup(backupPath)
}

func classifyDesktop(xdg, session string) (family, label string) {
	label = strings.TrimSpace(xdg)
	if label == "" {
		label = strings.TrimSpace(session)
	}
	tokens := desktopTokens(xdg, session)
	if len(tokens) == 0 {
		return desktopNone, label
	}
	for _, token := range tokens {
		switch token {
		case "gnome", "ubuntu", "budgie", "cinnamon", "mate":
			return platformGNOME, label
		case "kde", "plasma":
			return platformKDE, label
		}
	}
	return desktopOther, label
}

func desktopTokens(xdg, session string) []string {
	raw := strings.ToLower(strings.TrimSpace(xdg) + " " + strings.TrimSpace(session))
	return strings.FieldsFunc(raw, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	})
}

func gnomeKeys() [][2]string {
	return [][2]string{
		{"org.gnome.system.proxy", "mode"},
		{"org.gnome.system.proxy", "ignore-hosts"},
		{"org.gnome.system.proxy.http", "enabled"},
		{"org.gnome.system.proxy.http", "host"},
		{"org.gnome.system.proxy.http", "port"},
		{"org.gnome.system.proxy.https", "host"},
		{"org.gnome.system.proxy.https", "port"},
		{"org.gnome.system.proxy.socks", "host"},
		{"org.gnome.system.proxy.socks", "port"},
	}
}

func gnomeID(schema, key string) string {
	return schema + " " + key
}

func setGNOME(run cmdRun, backupPath, applied, host, port, bypass string) error {
	if _, err := beginCmdBackup(backupPath, platformGNOME, applied, func() (cmdBackup, error) {
		vals, err := readGNOME(run)
		if err != nil {
			return cmdBackup{}, err
		}
		return cmdBackup{Values: vals}, nil
	}); err != nil {
		return err
	}
	return writeGNOME(run, host, port, bypass)
}

func readGNOME(run cmdRun) (map[string]string, error) {
	vals := make(map[string]string, len(gnomeKeys()))
	for _, key := range gnomeKeys() {
		out, err := call(run, "gsettings", "get", key[0], key[1])
		if err != nil {
			return nil, err
		}
		vals[gnomeID(key[0], key[1])] = strings.TrimSpace(out)
	}
	return vals, nil
}

func writeGNOME(run cmdRun, host, port, bypass string) error {
	values := []struct{ schema, key, value string }{
		{"org.gnome.system.proxy", "mode", "'manual'"},
		{"org.gnome.system.proxy.http", "enabled", "true"},
		{"org.gnome.system.proxy.http", "host", gvariantString(host)},
		{"org.gnome.system.proxy.http", "port", port},
		{"org.gnome.system.proxy.https", "host", gvariantString(host)},
		{"org.gnome.system.proxy.https", "port", port},
		{"org.gnome.system.proxy.socks", "host", gvariantString(host)},
		{"org.gnome.system.proxy.socks", "port", port},
		{"org.gnome.system.proxy", "ignore-hosts", gvariantArray(splitBypass(bypass))},
	}
	for _, item := range values {
		if _, err := call(run, "gsettings", "set", item.schema, item.key, item.value); err != nil {
			return err
		}
	}
	return nil
}

func restoreGNOME(run cmdRun, vals map[string]string) error {
	for _, key := range gnomeKeys() {
		value, ok := vals[gnomeID(key[0], key[1])]
		if !ok {
			return errors.New("系统代理备份不完整")
		}
		if _, err := call(run, "gsettings", "set", key[0], key[1], value); err != nil {
			return err
		}
	}
	return nil
}

func gvariantString(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `\'`) + "'"
}

func gvariantArray(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	var b strings.Builder
	b.WriteByte('[')
	for i, item := range items {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(gvariantString(item))
	}
	b.WriteByte(']')
	return b.String()
}

func kdeKeys() []string {
	return []string{"ProxyType", "httpProxy", "httpsProxy", "socksProxy", "NoProxyFor"}
}

func setKDE(env linuxCmds, backupPath, applied, host, port, bypass string) error {
	readTool, writeTool, err := resolveKDETools(env.LookPath)
	if err != nil {
		return err
	}
	if _, err := beginCmdBackup(backupPath, platformKDE, applied, func() (cmdBackup, error) {
		vals, err := readKDE(env.Run, readTool)
		if err != nil {
			return cmdBackup{}, err
		}
		return cmdBackup{Values: vals}, nil
	}); err != nil {
		return err
	}
	return writeKDE(env.Run, writeTool, host, port, bypass)
}

func restoreKDE(env linuxCmds, vals map[string]string) error {
	_, writeTool, err := resolveKDETools(env.LookPath)
	if err != nil {
		return err
	}
	for _, key := range kdeKeys() {
		value, ok := vals[key]
		if !ok {
			return errors.New("系统代理备份不完整")
		}
		if err := writeKDEKey(env.Run, writeTool, key, value); err != nil {
			return err
		}
	}
	return refreshKDE(env.Run)
}

func readKDE(run cmdRun, readTool string) (map[string]string, error) {
	vals := make(map[string]string, len(kdeKeys()))
	for _, key := range kdeKeys() {
		out, err := call(run, readTool, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", key)
		if err != nil {
			return nil, err
		}
		vals[key] = strings.TrimSpace(out)
	}
	return vals, nil
}

func writeKDE(run cmdRun, writeTool, host, port, bypass string) error {
	values := []struct{ key, value string }{
		{"ProxyType", "1"},
		{"httpProxy", "http://" + host + ":" + port},
		{"httpsProxy", "http://" + host + ":" + port},
		{"socksProxy", "socks://" + host + ":" + port},
		{"NoProxyFor", strings.Join(splitBypass(bypass), ",")},
	}
	for _, item := range values {
		if err := writeKDEKey(run, writeTool, item.key, item.value); err != nil {
			return err
		}
	}
	return refreshKDE(run)
}

func writeKDEKey(run cmdRun, writeTool, key, value string) error {
	_, err := call(run, writeTool, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", key, value)
	return err
}

func refreshKDE(run cmdRun) error {
	_, err := call(run, "dbus-send", "--session", "--type=signal", "/KIO/Scheduler", "org.kde.KIO.Scheduler.reparseSlaveConfiguration", "string:")
	return err
}

func resolveKDETools(look func(string) (string, error)) (readTool, writeTool string, err error) {
	if look == nil {
		return "", "", errors.New("未配置系统代理命令")
	}
	if write, lookErr := look("kwriteconfig6"); lookErr == nil {
		read, readErr := look("kreadconfig6")
		if readErr != nil {
			return "", "", errors.New("未找到 kreadconfig6")
		}
		return read, write, nil
	}
	if write, lookErr := look("kwriteconfig5"); lookErr == nil {
		read, readErr := look("kreadconfig5")
		if readErr != nil {
			return "", "", errors.New("未找到 kreadconfig5")
		}
		return read, write, nil
	}
	return "", "", errors.New("未找到 kwriteconfig6 或 kwriteconfig5")
}
