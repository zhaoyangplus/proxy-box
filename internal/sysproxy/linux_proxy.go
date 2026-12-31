package sysproxy

import (
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
)

// linuxCmds is the injectable Linux command surface.
type linuxCmds struct {
	Run      cmdRun
	LookPath func(file string) (string, error)
	Getenv   func(key string) string
}

func readLinux(env linuxCmds, family string) (cmdBackup, error) {
	var vals map[string]string
	var err error
	switch family {
	case platformGNOME:
		vals, err = readGNOME(env.Run)
	case platformKDE:
		readTool, _, toolErr := resolveKDETools(env.LookPath)
		if toolErr != nil {
			return cmdBackup{}, toolErr
		}
		vals, err = readKDE(env.Run, readTool)
	default:
		return cmdBackup{}, errors.New("当前桌面环境不支持系统代理")
	}
	return cmdBackup{Platform: family, Values: vals}, err
}

func linuxStatus(family string, vals map[string]string, expected string) Status {
	if family == platformGNOME {
		switch vals["org.gnome.system.proxy mode"] {
		case "'none'":
			return Disabled
		case "'auto'":
			return Other
		case "'manual'":
		default:
			return Unknown
		}
		for _, proto := range []string{"http", "https", "socks"} {
			schema := "org.gnome.system.proxy." + proto
			host, port := vals[gnomeID(schema, "host")], vals[gnomeID(schema, "port")]
			if host == "" || port == "" {
				return Unknown
			}
			if strings.Trim(host, "'")+":"+port != expected {
				return Other
			}
		}
		return Active
	}
	switch vals["ProxyType"] {
	case "0":
		return Disabled
	case "1":
		if vals["httpProxy"] == "http://"+expected && vals["httpsProxy"] == "http://"+expected && vals["socksProxy"] == "socks://"+expected {
			return Active
		}
		return Other
	case "2", "3", "4":
		return Other
	default:
		return Unknown
	}
}

func (b cmdBackup) linuxRestoreTargets(current map[string]string) map[string]string {
	if linuxStatus(b.Platform, current, b.Applied) == Active {
		return b.Values
	}
	// Keep externally selected modes and proxies. A changed HTTPS proxy,
	// for instance, should not leave our HTTP or SOCKS listener behind.
	target := maps.Clone(current)
	for _, proto := range []string{"http", "https", "socks"} {
		if b.Platform == platformGNOME && current["org.gnome.system.proxy mode"] == "'manual'" {
			schema := "org.gnome.system.proxy." + proto
			host, port := gnomeID(schema, "host"), gnomeID(schema, "port")
			if strings.Trim(current[host], "'")+":"+current[port] == b.Applied {
				target[host], target[port] = b.Values[host], b.Values[port]
			}
		}
		if b.Platform == platformKDE && current["ProxyType"] == "1" {
			key := proto + "Proxy"
			if _, addr, ok := strings.Cut(current[key], "://"); ok && addr == b.Applied {
				target[key] = b.Values[key]
			}
		}
	}
	return target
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
	var target map[string]string
	switch family {
	case platformGNOME:
		target = gnomeSettings(host, strconv.Itoa(port), bypass)
	case platformKDE:
		target = kdeSettings(applied, bypass)
	case desktopNone:
		return errors.New("未检测到桌面环境，不支持系统代理")
	default:
		return fmt.Errorf("当前桌面环境不支持系统代理: %s", label)
	}
	current, err := readLinux(env, family)
	if err != nil {
		return err
	}
	undo, err := beginCmdBackup(backupPath, applied, current)
	if err != nil {
		return err
	}
	return changeLinux(env, current, target, undo)
}

func restoreLinux(env linuxCmds, backupPath string) error {
	if err := readyPath(env.Run, backupPath); err != nil {
		return err
	}
	b, exists, err := openCmdBackup(backupPath)
	if err != nil || !exists {
		return err
	}
	current, err := readLinux(env, b.Platform)
	if err != nil {
		return err
	}
	if current.status(b.Applied) == Unknown {
		return errors.New("无法确定当前系统代理，已保留原备份")
	}
	target := b.linuxRestoreTargets(current.Values)
	if maps.Equal(current.Values, target) {
		return removeBackup(backupPath)
	}
	if err := changeLinux(env, current, target, nil); err != nil {
		return err
	}
	return removeBackup(backupPath)
}

// A host and port are separate GNOME commands. If the second fails there
// is no complete endpoint to recognize on a later ownership check.
func changeLinux(env linuxCmds, before cmdBackup, target map[string]string, undo func() error) error {
	write := func(to, from map[string]string) error {
		if before.Platform == platformGNOME {
			return restoreGNOME(env.Run, to, from)
		}
		return restoreKDE(env, to, from)
	}
	err := write(target, before.Values)
	if err == nil {
		return nil
	}
	current, readErr := readLinux(env, before.Platform)
	if readErr != nil {
		return errors.Join(err, readErr)
	}
	for key, value := range current.Values {
		if value != before.Values[key] && value != target[key] {
			return err // external change during the failed operation
		}
	}
	if !maps.Equal(before.Values, current.Values) {
		if rollbackErr := write(before.Values, current.Values); rollbackErr != nil {
			return errors.Join(err, rollbackErr)
		}
	}
	if undo != nil {
		return errors.Join(err, undo())
	}
	return err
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

func gnomeSettings(host, port, bypass string) map[string]string {
	values := map[string]string{
		"org.gnome.system.proxy mode":         "'manual'",
		"org.gnome.system.proxy.http enabled": "true",
		"org.gnome.system.proxy ignore-hosts": gvariantArray(splitBypass(bypass)),
	}
	for _, proto := range []string{"http", "https", "socks"} {
		schema := "org.gnome.system.proxy." + proto
		values[gnomeID(schema, "host")] = gvariantString(host)
		values[gnomeID(schema, "port")] = port
	}
	return values
}

func restoreGNOME(run cmdRun, vals, current map[string]string) error {
	for _, key := range gnomeKeys() {
		value, ok := vals[gnomeID(key[0], key[1])]
		if !ok {
			return errors.New("系统代理备份不完整")
		}
		if value == current[gnomeID(key[0], key[1])] {
			continue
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

func restoreKDE(env linuxCmds, vals, current map[string]string) error {
	_, writeTool, err := resolveKDETools(env.LookPath)
	if err != nil {
		return err
	}
	for _, key := range kdeKeys() {
		value, ok := vals[key]
		if !ok {
			return errors.New("系统代理备份不完整")
		}
		if value == current[key] {
			continue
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

func kdeSettings(applied, bypass string) map[string]string {
	return map[string]string{
		"ProxyType":  "1",
		"httpProxy":  "http://" + applied,
		"httpsProxy": "http://" + applied,
		"socksProxy": "socks://" + applied,
		"NoProxyFor": strings.Join(splitBypass(bypass), ","),
	}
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
