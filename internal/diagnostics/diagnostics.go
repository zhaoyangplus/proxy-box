package diagnostics

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type CheckItem struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Target    string `json:"target"`
	Status    string `json:"status"` // "ok", "warn", "error"
	LatencyMs int64  `json:"latencyMs"`
	Detail    string `json:"detail"`
}

type DiagnosticReport struct {
	ClientName     string      `json:"clientName"`
	ProxyURL       string      `json:"proxyUrl"`
	ExitIP         string      `json:"exitIp"`
	ExitRegion     string      `json:"exitRegion"`
	ExitRegionName string      `json:"exitRegionName"`
	RegionAllowed  bool        `json:"regionAllowed"`
	Items          []CheckItem `json:"items"`
	CheckedAt      string      `json:"checkedAt"`
	Channel        string      `json:"channel,omitempty"`
	Port           int         `json:"port,omitempty"`
}

var restrictedRegions = map[string]string{
	"CN": "中国大陆 (受限)",
	"HK": "中国香港 (Claude/Google 受限)",
	"MO": "中国澳门 (受限)",
	"RU": "俄罗斯 (受限)",
	"BY": "白俄罗斯 (受限)",
	"IR": "伊朗 (受限)",
	"KP": "朝鲜 (受限)",
}

var friendlyRegions = map[string]string{
	"US": "美国",
	"JP": "日本",
	"SG": "新加坡",
	"TW": "台湾",
	"KR": "韩国",
	"GB": "英国",
	"UK": "英国",
	"DE": "德国",
	"NL": "荷兰",
	"FR": "法国",
	"CA": "加拿大",
	"AU": "澳大利亚",
}

func ParseTrace(body []byte) (ip, loc string) {
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "ip=") {
			ip = strings.TrimPrefix(line, "ip=")
		}
		if strings.HasPrefix(line, "loc=") {
			loc = strings.ToUpper(strings.TrimPrefix(line, "loc="))
		}
	}
	return ip, loc
}

func RunDiagnostics(clientName, proxyHost string, proxyPort int) DiagnosticReport {
	return RunDiagnosticsContext(context.Background(), clientName, proxyHost, proxyPort)
}

func RunDiagnosticsContext(ctx context.Context, clientName, proxyHost string, proxyPort int) DiagnosticReport {
	if clientName == "" {
		clientName = "本地代理"
	}
	proxyURLStr := fmt.Sprintf("http://%s:%d", proxyHost, proxyPort)
	report := DiagnosticReport{
		ClientName: clientName,
		ProxyURL:   proxyURLStr,
		CheckedAt:  time.Now().Format("15:04:05"),
		Items:      make([]CheckItem, 6),
	}

	portLabel := clientName + " 本地代理端口"

	// 1. Local TCP Handshake check
	startTCP := time.Now()
	dialer := net.Dialer{Timeout: 1200 * time.Millisecond}
	conn, err := dialer.DialContext(ctx, "tcp", fmt.Sprintf("%s:%d", proxyHost, proxyPort))
	if err != nil {
		report.Items[0] = CheckItem{
			ID:     "local_port",
			Name:   portLabel,
			Target: fmt.Sprintf("%s:%d", proxyHost, proxyPort),
			Status: "error",
			Detail: "无法连接本机入口。请在总览确认内核正在运行，再到设置检查端口是否被占用。",
		}
		for idx, item := range []struct{ id, name, target string }{
			{"exit_region", "出口 IP 与地区", "cloudflare.com/cdn-cgi/trace"},
			{"cursor_api", "Cursor 核心服务", "api2.cursor.sh"},
			{"claude_api", "Claude / Anthropic 服务", "api.anthropic.com"},
			{"openai_api", "OpenAI / Codex 服务", "api.openai.com"},
			{"antigravity_api", "Google Antigravity 服务", "antigravity.google"},
		} {
			report.Items[idx+1] = CheckItem{
				ID:     item.id,
				Name:   item.name,
				Target: item.target,
				Status: "error",
				Detail: "本机入口不可达，未向此服务发起请求。请先处理本机端口异常。",
			}
		}
		return report
	}
	_ = conn.Close()
	report.Items[0] = CheckItem{
		ID:        "local_port",
		Name:      portLabel,
		Target:    fmt.Sprintf("%s:%d", proxyHost, proxyPort),
		Status:    "ok",
		LatencyMs: time.Since(startTCP).Milliseconds(),
		Detail:    "本机端口已接受 TCP 连接。",
	}

	parsedProxy, _ := url.Parse(proxyURLStr)
	client := &http.Client{
		Timeout: 5500 * time.Millisecond,
		Transport: &http.Transport{
			Proxy: http.ProxyURL(parsedProxy),
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
			},
			DisableKeepAlives: true,
		},
		// Only contact the fixed targets below. A redirect is already a response.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	var wg sync.WaitGroup
	wg.Add(5)

	// 2. Exit IP & Region check (with fallback trace endpoint to prevent transient TLS EOF)
	go func() {
		defer wg.Done()
		traceURLs := []string{
			"https://www.cloudflare.com/cdn-cgi/trace",
			"https://1.1.1.1/cdn-cgi/trace",
		}
		var body []byte
		var lat int64
		var lastErr error
		for _, tu := range traceURLs {
			t0 := time.Now()
			req, _ := http.NewRequestWithContext(ctx, "GET", tu, nil)
			req.Header.Set("User-Agent", "ProxyBox-Diagnostics/1.3")
			resp, err := client.Do(req)
			lat = time.Since(t0).Milliseconds()
			if err != nil {
				lastErr = err
				continue
			}
			body, _ = io.ReadAll(io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			if len(body) > 0 {
				lastErr = nil
				break
			}
		}
		if lastErr != nil {
			report.Items[1] = CheckItem{
				ID:     "exit_region",
				Name:   "出口 IP 与地区",
				Target: "cloudflare.com/cdn-cgi/trace",
				Status: "error",
				Detail: failureAdvice(lastErr),
			}
			return
		}

		ip, loc := ParseTrace(body)
		if net.ParseIP(ip) == nil {
			ip = ""
		}
		if len(loc) != 2 || loc[0] < 'A' || loc[0] > 'Z' || loc[1] < 'A' || loc[1] > 'Z' {
			loc = ""
		}
		report.ExitIP = ip
		report.ExitRegion = loc

		if badDesc, isBad := restrictedRegions[loc]; isBad {
			report.ExitRegionName = badDesc
			report.RegionAllowed = false
			report.Items[1] = CheckItem{
				ID:        "exit_region",
				Name:      "出口 IP 与地区",
				Target:    fmt.Sprintf("%s (%s)", ip, loc),
				Status:    "warn",
				LatencyMs: lat,
				Detail:    fmt.Sprintf("探测请求的出口为 %s。请检查目标服务支持的地区，再用模拟分流核对该域名的规则。", badDesc),
			}
		} else if loc != "" {
			rName := friendlyRegions[loc]
			if rName == "" {
				rName = loc
			}
			report.ExitRegionName = rName + " (" + loc + ")"
			report.RegionAllowed = true
			report.Items[1] = CheckItem{
				ID:        "exit_region",
				Name:      "出口 IP 与地区",
				Target:    fmt.Sprintf("%s (%s)", ip, rName),
				Status:    "ok",
				LatencyMs: lat,
				Detail:    fmt.Sprintf("Cloudflare 探测请求的出口地区为 %s (%s)。其他服务可能命中不同规则。", rName, loc),
			}
		} else {
			report.Items[1] = CheckItem{
				ID:        "exit_region",
				Name:      "出口 IP 与地区",
				Target:    "cloudflare.com/cdn-cgi/trace",
				Status:    "warn",
				LatencyMs: lat,
				Detail:    "未能解析出口地区。请检查 Cloudflare 的分流规则，稍后重试。",
			}
		}
	}()

	// 3. Cursor API
	go func() {
		defer wg.Done()
		report.Items[2] = probeEndpoint(ctx, client, "cursor_api", "Cursor 核心服务", "https://api2.cursor.sh")
	}()

	// 4. Anthropic / Claude API
	go func() {
		defer wg.Done()
		report.Items[3] = probeEndpoint(ctx, client, "claude_api", "Claude / Anthropic 服务", "https://api.anthropic.com")
	}()

	// 5. OpenAI / Codex API
	go func() {
		defer wg.Done()
		report.Items[4] = probeEndpoint(ctx, client, "openai_api", "OpenAI / Codex 服务", "https://api.openai.com")
	}()

	// 6. Google Antigravity
	go func() {
		defer wg.Done()
		report.Items[5] = probeEndpoint(ctx, client, "antigravity_api", "Google Antigravity 服务", "https://antigravity.google")
	}()

	wg.Wait()
	return report
}

func probeEndpoint(ctx context.Context, client *http.Client, id, name, rawURL string) CheckItem {
	u, _ := url.Parse(rawURL)
	var resp *http.Response
	var err error
	var lat int64

	for attempt := 0; attempt < 2; attempt++ {
		t0 := time.Now()
		req, _ := http.NewRequestWithContext(ctx, "GET", rawURL, nil)
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) ProxyBox/1.3")
		resp, err = client.Do(req)
		lat = time.Since(t0).Milliseconds()
		if err == nil {
			break
		}
		if attempt == 0 && (strings.Contains(err.Error(), "EOF") || strings.Contains(err.Error(), "reset")) {
			continue
		}
		break
	}
	if err != nil {
		return CheckItem{
			ID:        id,
			Name:      name,
			Target:    u.Host,
			Status:    "error",
			LatencyMs: lat,
			Detail:    failureAdvice(err),
		}
	}
	defer resp.Body.Close()
	snippetBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	snippet := strings.ToLower(string(snippetBytes))

	status, detail := "ok", "服务已响应。此检查不验证账号权限或可用额度。"
	switch {
	case resp.StatusCode == 403 && (strings.Contains(snippet, "region") || strings.Contains(snippet, "country")):
		status, detail = "warn", "服务提示地区限制。请核对该域名命中的分流规则及服务支持地区。"
	case resp.StatusCode == 403:
		status, detail = "warn", "服务拒绝请求。请检查访问权限及该域名的分流规则。"
	case resp.StatusCode == 429:
		status, detail = "warn", "请求受到限流。请稍后重试，并检查服务额度。"
	case resp.StatusCode >= 500:
		status, detail = "warn", "服务或上游网关返回错误。请稍后重试，并对比另一通道的结果。"
	}

	return CheckItem{
		ID:        id,
		Name:      name,
		Target:    u.Host,
		Status:    status,
		LatencyMs: lat,
		Detail:    fmt.Sprintf("HTTP %d · %s", resp.StatusCode, detail),
	}
}

// Do not echo transport errors: they can include request URLs and local paths.
func failureAdvice(err error) string {
	var dns *net.DNSError
	var network net.Error
	s := strings.ToLower(err.Error())
	switch {
	case errors.As(err, &dns) || strings.Contains(s, "no such host"):
		return "域名解析失败。请检查系统 DNS 或 TUN 的 DNS 配置，再对比另一通道。"
	case strings.Contains(s, "tls") || strings.Contains(s, "certificate"):
		return "安全连接未建立。请检查系统时间及证书信任设置，确认网络是否需要登录。"
	case errors.As(err, &network) && network.Timeout():
		return "连接超时。请先查看节点最近的健康检查，再用另一通道对比。"
	default:
		return "连接失败。请检查节点或链路是否可用，再用模拟分流核对目标域名。"
	}
}
