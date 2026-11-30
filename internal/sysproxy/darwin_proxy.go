package sysproxy

import (
	"errors"
	"sort"
	"strconv"
	"strings"
)

const networksetupBin = "/usr/sbin/networksetup"

func setDarwin(run cmdRun, backupPath, host string, port int, bypass string) error {
	if err := readyPath(run, backupPath); err != nil {
		return err
	}
	applied, err := proxyServer(host, port)
	if err != nil {
		return err
	}
	b, err := beginCmdBackup(backupPath, platformDarwin, applied, func() (cmdBackup, error) {
		services, err := readDarwinServices(run)
		if err != nil {
			return cmdBackup{}, err
		}
		return cmdBackup{Services: services}, nil
	})
	if err != nil {
		return err
	}
	if len(b.Services) == 0 {
		return errors.New("没有可设置的网络服务")
	}
	domains := splitBypass(bypass)
	portText := strconv.Itoa(port)
	for _, svc := range b.Services {
		if err := enableDarwinService(run, svc.Name, host, portText, domains); err != nil {
			return err
		}
	}
	return nil
}

func restoreDarwin(run cmdRun, backupPath string) error {
	if err := readyPath(run, backupPath); err != nil {
		return err
	}
	b, exists, err := openCmdBackup(backupPath)
	if err != nil || !exists {
		return err
	}
	if b.Platform != platformDarwin {
		return errors.New("系统代理备份与当前平台不一致")
	}
	if err := restoreDarwinServices(run, b.Services); err != nil {
		return err
	}
	return removeBackup(backupPath)
}

func readDarwinServices(run cmdRun) ([]serviceSnapshot, error) {
	out, err := call(run, networksetupBin, "-listallnetworkservices")
	if err != nil {
		return nil, err
	}
	names := preferNetworkServices(parseNetworkServices(out))
	if len(names) == 0 {
		return nil, errors.New("没有可设置的网络服务")
	}
	services := make([]serviceSnapshot, 0, len(names))
	for _, name := range names {
		svc, err := readDarwinService(run, name)
		if err != nil {
			return nil, err
		}
		services = append(services, svc)
	}
	return services, nil
}

func readDarwinService(run cmdRun, name string) (serviceSnapshot, error) {
	var svc serviceSnapshot
	svc.Name = name
	var err error
	if svc.HTTP, err = readDarwinEndpoint(run, "-getwebproxy", name); err != nil {
		return svc, err
	}
	if svc.HTTPS, err = readDarwinEndpoint(run, "-getsecurewebproxy", name); err != nil {
		return svc, err
	}
	if svc.SOCKS, err = readDarwinEndpoint(run, "-getsocksfirewallproxy", name); err != nil {
		return svc, err
	}
	out, err := call(run, networksetupBin, "-getproxybypassdomains", name)
	if err != nil {
		return svc, err
	}
	svc.Bypass = parseBypassOutput(out)
	return svc, nil
}

func readDarwinEndpoint(run cmdRun, flag, name string) (proxyEndpoint, error) {
	out, err := call(run, networksetupBin, flag, name)
	if err != nil {
		return proxyEndpoint{}, err
	}
	return parseProxyOutput(out)
}

func enableDarwinService(run cmdRun, name, host, port string, domains []string) error {
	protos := []struct{ set, state string }{
		{"-setwebproxy", "-setwebproxystate"},
		{"-setsecurewebproxy", "-setsecurewebproxystate"},
		{"-setsocksfirewallproxy", "-setsocksfirewallproxystate"},
	}
	for _, proto := range protos {
		if _, err := call(run, networksetupBin, proto.set, name, host, port, "off"); err != nil {
			return err
		}
		if _, err := call(run, networksetupBin, proto.state, name, "on"); err != nil {
			return err
		}
	}
	return setDarwinBypass(run, name, domains)
}

func restoreDarwinServices(run cmdRun, services []serviceSnapshot) error {
	if len(services) == 0 {
		return errors.New("没有可设置的网络服务")
	}
	for _, svc := range services {
		if err := restoreDarwinEndpoint(run, "-setwebproxy", "-setwebproxystate", svc.Name, svc.HTTP); err != nil {
			return err
		}
		if err := restoreDarwinEndpoint(run, "-setsecurewebproxy", "-setsecurewebproxystate", svc.Name, svc.HTTPS); err != nil {
			return err
		}
		if err := restoreDarwinEndpoint(run, "-setsocksfirewallproxy", "-setsocksfirewallproxystate", svc.Name, svc.SOCKS); err != nil {
			return err
		}
		if err := setDarwinBypass(run, svc.Name, svc.Bypass); err != nil {
			return err
		}
	}
	return nil
}

func restoreDarwinEndpoint(run cmdRun, setFlag, stateFlag, name string, ep proxyEndpoint) error {
	if ep.Server != "" {
		port := ep.Port
		if port == "" {
			port = "0"
		}
		if _, err := call(run, networksetupBin, setFlag, name, ep.Server, port, "off"); err != nil {
			return err
		}
	}
	state := "off"
	if ep.Enabled {
		state = "on"
	}
	_, err := call(run, networksetupBin, stateFlag, name, state)
	return err
}

func setDarwinBypass(run cmdRun, name string, domains []string) error {
	args := []string{"-setproxybypassdomains", name}
	if len(domains) == 0 {
		args = append(args, "Empty")
	} else {
		args = append(args, domains...)
	}
	_, err := call(run, networksetupBin, args...)
	return err
}

func parseNetworkServices(out string) []string {
	var names []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(strings.TrimRight(line, "\r"))
		if line == "" || strings.Contains(line, "*") {
			continue
		}
		names = append(names, line)
	}
	return names
}

func preferNetworkServices(names []string) []string {
	out := append([]string(nil), names...)
	sort.SliceStable(out, func(i, j int) bool {
		return networkServiceRank(out[i]) < networkServiceRank(out[j])
	})
	return out
}

func networkServiceRank(name string) int {
	switch strings.ToLower(name) {
	case "wi-fi", "wifi":
		return 0
	case "ethernet":
		return 1
	default:
		return 2
	}
}

func parseProxyOutput(out string) (proxyEndpoint, error) {
	var ep proxyEndpoint
	sawEnabled := false
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(strings.TrimRight(line, "\r"))
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		val = strings.TrimSpace(val)
		switch key {
		case "enabled":
			sawEnabled = true
			ep.Enabled = strings.EqualFold(val, "yes") || strings.EqualFold(val, "true") || val == "1"
		case "server":
			ep.Server = val
		case "port":
			ep.Port = val
		}
	}
	if !sawEnabled {
		return proxyEndpoint{}, errors.New("无法解析网络代理状态")
	}
	return ep, nil
}

func parseBypassOutput(out string) []string {
	if strings.Contains(strings.ToLower(out), "aren't any") || strings.Contains(strings.ToLower(out), "there are no") {
		return nil
	}
	var domains []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(strings.TrimRight(line, "\r"))
		if line == "" {
			continue
		}
		domains = append(domains, line)
	}
	return domains
}
