package core

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"proxy-box/internal/clashscript"
	"proxy-box/internal/mihomo"
)

// RoutePreview describes a hypothetical TCP connection. Target is the
// internal selector used to look up its current choice, never a URL to dial.
type RoutePreview struct {
	Mode        string       `json:"mode"`
	Channel     string       `json:"channel"`
	Port        int          `json:"port"`
	Host        string       `json:"host"`
	Process     string       `json:"process"`
	Policy      string       `json:"policy"`
	Uncertain   bool         `json:"uncertain"`
	Matches     []RouteMatch `json:"matches"`
	Notes       []string     `json:"notes"`
	Target      string       `json:"-"`
	PinProvider string       `json:"-"`
}

type RouteMatch struct {
	Order    int    `json:"order"`
	Source   string `json:"source"`
	Rule     string `json:"rule"`
	Policy   string `json:"policy"`
	State    string `json:"state"`
	Reason   string `json:"reason"`
	Conflict bool   `json:"conflict"`
}

func previewHost(raw string) (string, error) {
	invalid := errors.New("请输入有效域名、IP 或不含账号密码的 HTTP(S) 地址")
	if utf8.RuneCountInString(raw) > 2048 || strings.IndexFunc(raw, unicode.IsControl) >= 0 {
		return "", invalid
	}
	raw = strings.TrimSpace(raw)
	if ip, err := netip.ParseAddr(raw); err == nil && ip.Zone() == "" {
		return ip.Unmap().String(), nil
	}
	if !strings.Contains(raw, "://") {
		raw = "//" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https" || strings.HasSuffix(u.Host, ":") {
		return "", invalid
	}
	if u.Port() != "" {
		if n, err := strconv.ParseUint(u.Port(), 10, 16); err != nil || n == 0 {
			return "", invalid
		}
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if ip, err := netip.ParseAddr(host); err == nil && ip.Zone() == "" {
		return ip.Unmap().String(), nil
	}
	if strings.HasPrefix(u.Host, "[") || strings.HasSuffix(host, ".") || strings.Trim(host, ".0123456789") == "" {
		return "", invalid
	}
	if host == "localhost" {
		return host, nil
	}
	if _, err := clashscript.Domain(host); err != nil {
		return "", invalid
	}
	return host, nil
}

// A preview can be submitted from another OS. Normalize drive and UNC paths
// independently of the host, without resolving files on the local machine.
// Relative paths supply only a process name, never evidence of an app root.
func previewProcess(raw string) (exe, full string, err error) {
	if utf8.RuneCountInString(raw) > 2048 || strings.IndexFunc(raw, unicode.IsControl) >= 0 {
		return "", "", errors.New("请输入有效进程名或可执行文件路径")
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", nil
	}
	p := strings.ReplaceAll(raw, "\\", "/")
	volume := ""
	switch {
	case len(p) >= 2 && p[1] == ':' && ('a' <= p[0] && p[0] <= 'z' || 'A' <= p[0] && p[0] <= 'Z'):
		volume, p = p[:2], p[2:]
	case strings.HasPrefix(p, "//"):
		parts := strings.SplitN(p[2:], "/", 3)
		if len(parts) != 3 || parts[0] == "" || parts[1] == "" {
			return "", "", errors.New("请填写完整的网络共享路径")
		}
		volume, p = "//"+parts[0]+"/"+parts[1], "/"+parts[2]
	}
	exe = p[strings.LastIndexByte(p, '/')+1:]
	if exe == "" || exe == "." || exe == ".." {
		return "", "", errors.New("请在路径末尾填写可执行文件名")
	}
	if strings.HasPrefix(p, "/") {
		switch {
		case volume != "":
			full = strings.ReplaceAll(volume+path.Clean(p), "/", "\\")
		case strings.HasPrefix(raw, "/"):
			full = path.Clean(p)
		}
	}
	return exe, full, nil
}

// Evaluate the same ordered matchers used by renderConfig. The generated
// PROCESS-PATH-REGEX is matched locally and never sent to the browser.
func PreviewRoute(p ConfigParams, channel, target, process string) (RoutePreview, error) {
	var out RoutePreview
	if channel != "daily" && channel != "ai" {
		return out, errors.New("请选择日常或专属入口")
	}
	host, err := previewHost(target)
	if err != nil {
		return out, err
	}
	exe, fullPath, err := previewProcess(process)
	if err != nil {
		return out, err
	}
	mode, err := normalizeMode(p.Mode, true)
	if err != nil {
		return out, err
	}
	out = RoutePreview{Mode: mode, Host: host, Process: exe, Channel: channel, Port: p.MixedPort, Notes: []string{}}
	if channel == "ai" {
		out.Port = p.AIDedicatedPort
	}
	if out.Port == 0 {
		out.Port = DefaultMixedPort
		if channel == "ai" {
			out.Port = DefaultAIDedicatedPort
		}
	}

	custom, pins, err := customRouting(p)
	if err != nil {
		return out, err
	}
	destinations := map[string]string{DirectName: "直连", ProxyGroupName: "日常代理", mihomo.AIGroupName: "专属通道", "REJECT": "阻止连接（链路已缺失）", "GLOBAL": "全局代理"}
	for _, pin := range pins {
		destinations[pin.group()] = "指定节点 · " + clashscript.DiagnosticLabel(pin.node, p.Secret)
	}
	for _, chain := range p.Chains {
		destinations[chain.Group()] = "链式代理 · " + clashscript.DiagnosticLabel(chain.Name, p.Secret)
	}

	rules := dedicatedRules(mode, custom)
	start := 0
	if mode != ModeRule || (channel == "ai" && len(rules) == 0) {
		out.Target, out.Policy = "GLOBAL", destinations["GLOBAL"]
		explanation := "全局模式由 GLOBAL 策略组选择出口，应用和网站规则不生效。"
		if mode == ModeDirect {
			out.Target, out.Policy = DirectName, destinations[DirectName]
			explanation = "全部直连模式跳过应用和网站规则。"
		}
		if channel == "ai" {
			out.Target, out.Policy = mihomo.AIGroupName, destinations[mihomo.AIGroupName]
			explanation = "专属入口已固定到专属通道，不经过日常入口的规则。"
		}
		out.Matches = []RouteMatch{{Order: 1, Source: "入口与模式", Rule: out.Policy, Policy: out.Policy, State: "hit", Reason: explanation}}
		if mode == ModeRule {
			return out, nil
		}
		// Show why otherwise applicable user rules are inactive.
		rules = custom
	} else if channel == "daily" {
		start = len(localRules())
		rules = rulesWithCustom(p.EnabledAIApps, custom, p.BypassCN, p.GeoReady)
		if p.BypassCN && !p.GeoReady {
			out.Notes = append(out.Notes, "地理数据尚未就绪，当前配置未加入地区分流规则。")
		}
	}
	if mode == ModeRule && exe == "" {
		out.Notes = append(out.Notes, "未指定进程，按无进程信息推演。实际应用规则可能改变结果。")
	}

	ip, _ := netip.ParseAddr(host)
	var first RouteMatch
	offset := len(out.Matches)
	directoryUnknown := false
	for i, line := range rules {
		kind, rest, _ := strings.Cut(line, ",")
		value, dest, _ := strings.Cut(rest, ",")
		dest, _, _ = strings.Cut(dest, ",")
		m := RouteMatch{Order: i + offset + 1, Rule: kind + " · " + value}
		switch kind {
		case "MATCH":
			if out.Target != "" {
				continue
			}
			dest = value
			m.Source, m.Rule = "默认规则", "MATCH"
		case "IP-CIDR", "IP-CIDR6":
			prefix, err := netip.ParsePrefix(value)
			if err != nil || !prefix.Contains(ip) {
				continue
			}
			m.Source = "本机与局域网"
		case "PROCESS-NAME":
			if !strings.EqualFold(exe, value) {
				continue
			}
			switch {
			case i < start:
				m.Source = "程序自身"
			case i < start+len(custom):
				m.Source = "应用规则"
			default:
				m.Source = "内置应用"
			}
		case "PROCESS-PATH-REGEX":
			if exe == "" {
				continue
			}
			if fullPath == "" {
				if out.Target == "" && !directoryUnknown {
					directoryUnknown = true
					out.Uncertain = true
					out.Notes = append(out.Notes, "存在优先的安装目录规则。请补充完整进程路径以确认是否命中。")
				}
				continue
			}
			ok, err := regexp.MatchString(value, fullPath)
			if err != nil || !ok {
				continue
			}
			m.Source, m.Rule = "应用规则", "安装目录 · "+exe
		case "DOMAIN", "DOMAIN-SUFFIX":
			if host != value && (kind != "DOMAIN-SUFFIX" || !strings.HasSuffix(host, "."+value)) {
				continue
			}
			m.Source = "网站规则"
			if i >= start+len(custom) {
				m.Source = "内置域名"
			}
		case "GEOSITE", "GEOIP":
			if out.Target != "" || (kind == "GEOSITE" && ip.IsValid()) {
				continue
			}
			m.Source, m.State = "地区规则", "possible"
			m.Reason = "需由内核结合地理库或实际解析结果判断。"
			out.Uncertain = true
		default:
			return RoutePreview{}, errors.New("当前规则类型暂不支持模拟")
		}
		m.Policy = destinations[dest]
		if m.State == "possible" {
			out.Matches = append(out.Matches, m)
			continue
		}
		switch {
		case mode != ModeRule:
			m.State, m.Reason = "shadowed", "当前模式未启用自定义分流规则。"
		case out.Target == "":
			m.State, m.Reason = "hit", "按配置顺序首先命中，后续规则不再执行。"
			if m.Source == "默认规则" {
				m.Reason = "没有更早的规则命中，使用此入口的默认策略。"
			}
			if out.Uncertain {
				m.State, m.Reason = "possible", "仅当前面的待确认规则都未命中时生效。"
			}
			out.Target, out.Policy, first = dest, m.Policy, m
		default:
			m.State, m.Conflict = "shadowed", dest != out.Target
			m.Reason = shadowReason(first, m)
		}
		out.Matches = append(out.Matches, m)
	}
	for _, pin := range pins {
		if pin.group() == out.Target {
			out.PinProvider = pin.provider
			break
		}
	}
	if out.Uncertain {
		out.Policy = "需进一步确认"
		out.Target = ""
	}
	return out, nil
}

func shadowReason(first, later RouteMatch) string {
	why := "按配置顺序优先"
	switch {
	case first.Source == "应用规则" && later.Source == "网站规则":
		why = "应用规则优先于网站规则"
	case first.Source == "网站规则" && later.Source == "网站规则":
		_, a, _ := strings.Cut(first.Rule, " · ")
		_, b, _ := strings.Cut(later.Rule, " · ")
		why = "更具体的子域名优先"
		if a == b {
			why = "同一域名的精确匹配优先于后缀匹配"
		}
	case strings.HasPrefix(later.Source, "内置") && (first.Source == "应用规则" || first.Source == "网站规则"):
		why = "自定义规则优先于内置规则"
	case first.Source == "本机与局域网" || first.Source == "程序自身":
		why = "日常入口优先处理本机、局域网和程序自身的流量"
	}
	return fmt.Sprintf("被第 %d 条规则覆盖，%s。", first.Order, why)
}
