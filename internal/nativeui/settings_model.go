//go:build gio && !webonly

package nativeui

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/speedtest"
)

var policyFields = [...]struct{ key, title, limits string }{
	{"delayMinutes", "整组延迟检测", "1～60 分钟"},
	{"optimizeMinutes", "智能优选周期", "1～60 分钟"},
	{"retrySeconds", "故障重试间隔", "5～60 秒"},
	{"cooldownMinutes", "节点切换冷却", "0～30 分钟"},
	{"minGain", "最低评分提升", "0～30 分"},
}

var policyChannels = [...]struct{ key, auto, title string }{
	{"dailyRouting", "autoOptimizeDaily", "日常代理"},
	{"aiRouting", "autoOptimizeNode", "专属通道"},
}

var prefFields = [...]struct{ key, title string }{
	{"delayTestURL", "延迟测试地址"},
	{"speedTestURL", "下载测速地址"},
	{"customCursorExe", "Cursor"},
	{"customAntigravityExe", "Antigravity"},
	{"customCodexExe", "Codex"},
}

var portFields = [...]struct {
	key, title string
	initial    int
}{
	{"mixedPort", "日常代理", core.DefaultMixedPort},
	{"aiDedicatedPort", "专属通道", core.DefaultAIDedicatedPort},
	{"controllerPort", "控制接口", core.DefaultControllerPort},
	{"speedTestPort", "独立测速", core.DefaultSpeedTestPort},
}

type policyDraft struct {
	auto, respectManual bool
	fields              [len(policyFields)]string
}

func policyFrom(c configstore.SelectionPolicy, auto bool) policyDraft {
	if c.Validate() != nil {
		c = configstore.DefaultSelectionPolicy()
	}
	return policyDraft{auto: auto, respectManual: c.RespectManual, fields: [len(policyFields)]string{
		strconv.Itoa(c.DelayMinutes), strconv.Itoa(c.OptimizeMinutes), strconv.Itoa(c.RetrySeconds),
		strconv.Itoa(c.CooldownMinutes), strconv.Itoa(c.MinGain),
	}}
}

type settingsDraft struct {
	minimize, autoSync, userEnv bool
	limit                       int
	fields                      [len(prefFields)]string
	policy                      [len(policyChannels)]policyDraft
}

func settingsFrom(cfg configstore.AppConfig) settingsDraft {
	s := settingsDraft{
		minimize: cfg.MinimizeToTray, autoSync: cfg.IsAutoSyncEnabled(), userEnv: cfg.SyncUserEnv,
		limit:  cfg.SpeedTestMaxMB,
		fields: [len(prefFields)]string{cfg.DelayTestURL, cfg.SpeedTestURL, cfg.CustomCursorExe, cfg.CustomAntigravityExe, cfg.CustomCodexExe},
		policy: [len(policyChannels)]policyDraft{
			policyFrom(cfg.DailyRouting, cfg.AutoOptimizeDaily == nil || *cfg.AutoOptimizeDaily),
			policyFrom(cfg.AIRouting, cfg.IsAutoOptimizeEnabled()),
		},
	}
	if s.limit == 0 {
		s.limit = 10
	}
	for i, field := range s.fields {
		s.fields[i] = strings.TrimSpace(field)
	}
	return s
}

func validTestURL(raw string) bool {
	if raw == "" {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		strings.IndexFunc(raw, unicode.IsSpace) >= 0 || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if u.Port() != "" {
		n, err := strconv.ParseUint(u.Port(), 10, 16)
		if err != nil || n == 0 {
			return false
		}
	}
	return true
}

// Only write changed settings, including individual fields within each
// channel policy. Other clients may have changed unrelated fields meanwhile.
func (s settingsDraft) changes(saved settingsDraft) (map[string]any, error) {
	patch := make(map[string]any)
	if s.minimize != saved.minimize {
		patch["minimizeToTray"] = s.minimize
	}
	if s.autoSync != saved.autoSync {
		patch["autoSyncOnChange"] = s.autoSync
	}
	if s.userEnv != saved.userEnv {
		patch["syncUserEnv"] = s.userEnv
	}
	if s.limit != saved.limit {
		if _, err := speedtest.DownloadLimit(s.limit); err != nil {
			return nil, err
		}
		patch["speedTestMaxMB"] = s.limit
	}
	for i, field := range prefFields {
		if s.fields[i] == saved.fields[i] {
			continue
		}
		if i < 2 && !validTestURL(s.fields[i]) {
			return nil, fmt.Errorf("%s需填写 HTTP 或 HTTPS 地址，留空可用默认值", field.title)
		}
		patch[field.key] = s.fields[i]
	}
	for i, ch := range policyChannels {
		cur, old := s.policy[i], saved.policy[i]
		if cur.auto != old.auto {
			patch[ch.auto] = cur.auto
		}
		if cur == old {
			continue
		}
		delta := make(map[string]any)
		if cur.respectManual != old.respectManual {
			delta["respectManual"] = cur.respectManual
		}
		var policy configstore.SelectionPolicy
		numbers := [...]*int{&policy.DelayMinutes, &policy.OptimizeMinutes, &policy.RetrySeconds, &policy.CooldownMinutes, &policy.MinGain}
		for j, f := range policyFields {
			n, err := strconv.ParseUint(cur.fields[j], 10, 16)
			if err != nil {
				return nil, fmt.Errorf("%s的%s应为 %s 的整数", ch.title, f.title, f.limits)
			}
			*numbers[j] = int(n)
			if cur.fields[j] != old.fields[j] {
				delta[f.key] = int(n)
			}
		}
		if err := policy.Validate(); err != nil {
			return nil, fmt.Errorf("%s的%w", ch.title, err)
		}
		if len(delta) > 0 {
			patch[ch.key] = delta
		}
	}
	return patch, nil
}

type portDraft [len(portFields)]string

func (v portDraft) payload() (map[string]int, error) {
	body := make(map[string]int, len(v))
	seen := make(map[int]string, len(v))
	for i, field := range portFields {
		n, err := strconv.ParseUint(v[i], 10, 16)
		if err != nil || n == 0 || len(v[i]) > 5 {
			return nil, fmt.Errorf("%s端口应为 1～65535 的整数", field.title)
		}
		if prev := seen[int(n)]; prev != "" {
			return nil, fmt.Errorf("%s与%s的端口不能相同", field.title, prev)
		}
		seen[int(n)] = field.title
		body[field.key] = int(n)
	}
	return body, nil
}

func portValues(mixed, ai, controller, speed int) portDraft {
	return portDraft{strconv.Itoa(mixed), strconv.Itoa(ai), strconv.Itoa(controller), strconv.Itoa(speed)}
}
