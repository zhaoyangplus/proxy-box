//go:build gio && !webonly

package nativeui

import (
	"cmp"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"proxy-box/internal/clashscript"
	"proxy-box/internal/mihomo"
)

const archiveLimit = 1000
const recentLimit = 300

type sampleID struct{ id, start string }
type sampledConnection struct {
	mihomo.Connection
	channel     string
	seen, ended time.Time
}

func (c sampledConnection) key() sampleID { return sampleID{c.ID, c.Start} }
func (c sampledConnection) target() string {
	if c.Host == "" {
		return "未知目标"
	}
	if c.Port != "" {
		return net.JoinHostPort(c.Host, c.Port)
	}
	return c.Host
}
func (c sampledConnection) node() string {
	if c.ChainName != "" {
		return c.ChainName
	}
	if len(c.Chains) > 0 {
		return c.Chains[0]
	}
	return "未知节点"
}
func (c sampledConnection) rule() string {
	name := strings.TrimSpace(c.Rule)
	if name == "" {
		name = "未知规则"
	}
	if c.RulePayload != "" {
		name += " · " + c.RulePayload
	}
	return name
}
func (c sampledConnection) application() string {
	if c.Process == "" {
		return "未知应用"
	}
	return c.Process
}
func (c sampledConnection) defaultRule() bool {
	switch strings.ToUpper(strings.TrimSpace(c.Rule)) {
	case "MATCH", "FINAL":
		return true
	}
	return false
}
func (c sampledConnection) entry() string {
	if c.Inbound == clashscript.DedicatedListenerName {
		return "ai"
	}
	return "daily"
}

func monitorHost(host string) (simulate, site bool) {
	if ip, err := netip.ParseAddr(host); err == nil && ip.Zone() == "" {
		return true, false
	}
	if strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
		return true, false
	}
	if strings.Trim(host, ".0123456789") == "" {
		return false, false
	}
	_, err := clashscript.Domain(host)
	return err == nil, err == nil
}

func routeChannel(c mihomo.Connection) string {
	paths := c.Chains
	switch {
	case c.ChainName != "":
		return "链式代理"
	case len(paths) > 0 && paths[0] == "DIRECT":
		return "直连"
	case len(paths) > 0 && paths[0] == "REJECT":
		return "阻止"
	case slices.ContainsFunc(paths, func(s string) bool { return strings.HasPrefix(s, "PB-PIN-") }):
		return "指定节点"
	case slices.Contains(paths, clashscript.AIGroupName) || slices.Contains(paths, clashscript.AIAutoName):
		return "专属"
	case slices.Contains(paths, clashscript.SpeedTestGroupName):
		return "测速"
	case slices.Contains(paths, "PROXY") || slices.Contains(paths, "⚡ AUTO"):
		return "日常"
	case slices.Contains(paths, "GLOBAL"):
		return "全局"
	}
	return "其他"
}

type trafficPoint struct {
	at       time.Time
	up, down float64
}
type connectionBook struct {
	live, recent, samples []sampledConnection
	ignored               map[sampleID]bool
	last                  time.Time
	up, down              int64
	points                []trafficPoint
}

// Only a complete sample can close connections. ID plus start time de-duplicates
// long-running connections without conflating reused IDs after a restart.
func (b *connectionBook) capture(s mihomo.Snapshot, now time.Time) {
	dt := now.Sub(b.last).Seconds()
	if dt <= 0 || dt >= 6 || s.UploadTotal < b.up || s.DownloadTotal < b.down {
		b.points = nil
	} else {
		for len(b.points) >= 60 || len(b.points) > 0 && now.Sub(b.points[0].at) > time.Minute {
			b.points = b.points[1:]
		}
		b.points = append(b.points, trafficPoint{now, float64(s.UploadTotal-b.up) / dt, float64(s.DownloadTotal-b.down) / dt})
	}
	b.last, b.up, b.down = now, s.UploadTotal, s.DownloadTotal
	active := make(map[sampleID]bool, len(s.Connections))
	next := make([]sampledConnection, 0, len(s.Connections))
	for _, c := range s.Connections {
		k := sampleID{c.ID, c.Start}
		if c.ID != "" && active[k] {
			continue
		}
		if c.ID != "" {
			active[k] = true
		}
		next = append(next, sampledConnection{Connection: c, channel: routeChannel(c), seen: now})
	}
	slices.SortStableFunc(next, func(a, b sampledConnection) int { return strings.Compare(b.Start, a.Start) })
	closed := appendEnded(nil, b.live, active, now, recentLimit)
	if len(closed) > 0 {
		b.recent = append(closed, b.recent[:min(len(b.recent), recentLimit-len(closed))]...)
	}
	b.live = next
	for k := range b.ignored {
		if !active[k] {
			delete(b.ignored, k)
		}
	}
	samples := make([]sampledConnection, 0, min(archiveLimit, len(next)+len(b.samples)))
	for _, c := range next {
		if c.ID != "" && !b.ignored[c.key()] {
			samples = append(samples, c)
		}
		if len(samples) == archiveLimit {
			b.samples = samples
			return
		}
	}
	b.samples = appendEnded(samples, b.samples, active, now, archiveLimit)
}

func appendEnded(result, previous []sampledConnection, active map[sampleID]bool, now time.Time, limit int) []sampledConnection {
	for _, c := range previous {
		if c.ID == "" || active[c.key()] {
			continue
		}
		if c.ended.IsZero() {
			c.ended = now
		}
		result = append(result, c)
		if len(result) == limit {
			return result
		}
	}
	return result
}

func (b *connectionBook) clearSamples() {
	b.samples = nil
	b.ignored = make(map[sampleID]bool, len(b.live))
	for _, c := range b.live {
		if c.ID != "" {
			b.ignored[c.key()] = true
		}
	}
}

type monitorKey struct{ channel, inbound, host, port, process, rule, value string }

func (c sampledConnection) group(view string) monitorKey {
	switch view {
	case "defaults":
		return monitorKey{channel: c.channel, inbound: c.Inbound, host: strings.ToLower(c.Host), port: c.Port, process: c.Process}
	case "hits":
		value := c.RuleID
		if value == "" {
			value = c.RulePayload
		}
		return monitorKey{channel: c.channel, rule: strings.ToUpper(strings.TrimSpace(c.Rule)), value: value}
	default:
		return monitorKey{process: c.application()}
	}
}

type monitorItem struct {
	sample        *sampledConnection
	count, active int
	up, down      int64
	channels      []string
}

type monitorFilter struct {
	view, channel, query string
	drill                bool
	key                  monitorKey
}

func (f monitorFilter) grouped() bool {
	return !f.drill && (f.view == "apps" || f.view == "hits" || f.view == "defaults")
}
func (f monitorFilter) match(c *sampledConnection) bool {
	if f.channel != "" && c.channel != f.channel || f.view == "defaults" && !c.defaultRule() || f.drill && c.group(f.view) != f.key {
		return false
	}
	if f.query == "" {
		return true
	}
	for _, s := range []string{c.application(), c.target(), c.Inbound, c.rule(), c.channel, c.node(), c.Network} {
		if strings.Contains(strings.ToLower(s), f.query) {
			return true
		}
	}
	return false
}

func (b *connectionBook) table(f monitorFilter) []monitorItem {
	source := b.live
	switch f.view {
	case "recent":
		source = b.recent
	case "defaults", "hits":
		source = b.samples
	}
	var positions map[monitorKey]int
	if f.grouped() {
		positions = make(map[monitorKey]int)
	}
	result := make([]monitorItem, 0, min(len(source), 128))
	for i := range source {
		c := &source[i]
		if !f.match(c) {
			continue
		}
		if positions == nil {
			result = append(result, monitorItem{sample: c})
			continue
		}
		k := c.group(f.view)
		j, ok := positions[k]
		if !ok {
			j = len(result)
			positions[k] = j
			result = append(result, monitorItem{sample: c})
		}
		item := &result[j]
		item.count++
		if c.ended.IsZero() {
			item.active++
		}
		if c.seen.After(item.sample.seen) {
			item.sample = c
		}
		item.up += c.Upload
		item.down += c.Download
		if f.view == "apps" && !slices.Contains(item.channels, c.channel) {
			item.channels = append(item.channels, c.channel)
		}
	}
	if positions != nil {
		slices.SortStableFunc(result, func(a, b monitorItem) int {
			if f.view == "apps" {
				return cmp.Compare(b.up+b.down, a.up+a.down)
			}
			if f.view == "hits" && a.count != b.count {
				return b.count - a.count
			}
			if cmp := b.sample.seen.Compare(a.sample.seen); cmp != 0 {
				return cmp
			}
			return b.count - a.count
		})
	}
	return result
}

func monitorBytes(n float64) string {
	if n < 1024 {
		return fmt.Sprintf("%.0f B", n)
	}
	for _, u := range []string{"KB", "MB", "GB", "TB"} {
		n /= 1024
		if n < 1024 || u == "TB" {
			return fmt.Sprintf("%.1f %s", n, u)
		}
	}
	return ""
}
