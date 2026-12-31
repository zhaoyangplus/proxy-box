//go:build gio && !webonly

package nativeui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"gioui.org/widget"
	"proxy-box/internal/diagnostics"
)

// This is the local-only response. A network report is valid only for the
// route that was selected when the user started the check.
type diagLocal struct {
	Channel, Mode, Node, ChainName       string
	Port                                 int
	Running, Server, TunEnabled          bool
	SystemProxyStatus, TunStack, DNSMode string
	ChainPath                            []string
	Health                               *struct {
		Node      string
		DelayMs   int
		CheckedAt time.Time
	}
}

func (d *diagLocal) sameRoute(other *diagLocal) bool {
	return d != nil && other != nil && d.Channel == other.Channel && d.Running == other.Running &&
		d.Port == other.Port && d.Mode == other.Mode && d.Node == other.Node &&
		d.ChainName == other.ChainName && slices.Equal(d.ChainPath, other.ChainPath) &&
		d.TunEnabled == other.TunEnabled && d.TunStack == other.TunStack && d.DNSMode == other.DNSMode
}

func (d *diagLocal) healthText() string {
	switch {
	case !d.Running:
		return "内核已停止"
	case d.ChainName != "":
		return "请在代理节点中测试链路"
	case d.Mode == "direct":
		return "全部直连模式暂停后台检测"
	case d.Node == "DIRECT":
		return "直连不检测节点"
	case d.Health == nil || d.Health.Node != d.Node || d.Health.CheckedAt.IsZero():
		return "暂无当前节点的记录"
	}
	result := "未通过"
	if d.Health.DelayMs > 0 {
		result = fmt.Sprintf("%d ms", d.Health.DelayMs)
	}
	return result + " · " + d.Health.CheckedAt.Local().Format("15:04:05")
}

func (d *diagLocal) note() string {
	switch {
	case !d.Running:
		return "当前显示已保存的配置。启动内核后可检测本机入口、出口地区及服务连通性。"
	case d.Channel == "ai" && d.Mode != "rule":
		return "专属入口固定使用专属通道，日常入口的路由模式不影响它。"
	case d.Mode == "direct":
		return "日常入口当前全部直连，所选节点不参与转发。"
	case d.Mode == "global":
		return "当前使用全局策略组，通道节点仅供参考。"
	default:
		return "各域名可能匹配不同规则。请在实时连接中核对实际出口。"
	}
}

type diagPage struct {
	channel    string
	local      *diagLocal
	report     *diagnostics.DiagnosticReport
	message    string
	onlyIssues bool
	expanded   string
	lastRead   time.Time
	list       widget.List
}

func (p *diagPage) enter(u *Window) {
	if p.channel == "" {
		p.channel = "ai"
		if u.Channel == "daily" {
			p.channel = "daily"
		}
	}
	p.refresh(u)
}

func (p *diagPage) leave(u *Window) {
	u.Cancel("diag.local")
	u.Cancel("diag.probe")
	p.local, p.report = nil, nil
	p.expanded, p.message = "", ""
	p.list.Position.First, p.list.Position.Offset = 0, 0
}

func (p *diagPage) tick(u *Window) {
	if u.Busy("diag.local") {
		return
	}
	port := u.Core.MixedPort
	if p.channel == "ai" {
		port = u.Core.AIDedicatedPort
	}
	changed := p.local != nil && (p.local.Running != u.Core.Running || p.local.Mode != u.Core.Mode || port > 0 && p.local.Port != port)
	if changed || time.Since(p.lastRead) >= 10*time.Second {
		p.refresh(u)
	}
}

func (p *diagPage) refresh(u *Window) {
	ch := p.channel
	p.lastRead = time.Now()
	var data diagLocal
	u.Do("diag.local", "GET", "/api/diagnostics?local=1&channel="+ch, nil, &data, func(err error) {
		if ch != p.channel {
			return
		}
		if err != nil || data.Channel != ch {
			u.Cancel("diag.probe")
			p.report, p.local = nil, nil
			p.message = "无法读取本机状态，请检查内核配置。"
			return
		}
		if p.local == nil {
			p.message = ""
		} else if !p.local.sameRoute(&data) {
			if p.report != nil || u.Busy("diag.probe") {
				p.message = "通道或节点已变化，请重新诊断。"
			}
			u.Cancel("diag.probe")
			p.report, p.expanded = nil, ""
		}
		p.local = &data
	})
}

func (p *diagPage) probe(u *Window) {
	start := p.local
	if start == nil || !start.Running || u.Busy("diag.probe") {
		return
	}
	p.report, p.expanded, p.message = nil, "", ""
	var result diagnostics.DiagnosticReport
	u.Do("diag.probe", "POST", "/api/diagnostics", map[string]string{"channel": start.Channel}, &result, func(err error) {
		if err != nil {
			p.message = err.Error()
			return
		}
		if !start.sameRoute(p.local) || result.Channel != start.Channel || result.Port != start.Port {
			p.message = "通道或节点已变化，请重新诊断。"
			return
		}
		p.report = &result
		p.refresh(u)
	})
}

func (p *diagPage) layout(u *Window, gtx C) D {
	switcher := func(ch, label string) W {
		kind := "normal"
		if ch == p.channel {
			kind = "selected"
		}
		return u.Button("diag."+ch, label, kind, func() {
			if ch != p.channel {
				p.leave(u)
				p.channel = ch
				p.refresh(u)
			}
		})
	}
	var action func()
	label := "开始诊断"
	if p.local != nil && p.local.Running {
		action = func() { p.probe(u) }
	}
	if p.report != nil {
		label = "重新诊断"
	}
	busy := u.Busy("diag.probe")
	if busy {
		label = "取消诊断"
		action = func() { u.Cancel("diag.probe"); p.message = "" }
	}
	header := Between(Row(switcher("daily", "日常代理"), switcher("ai", "专属通道")),
		Row(u.Button("diag.preview", "模拟分流", "normal", func() { u.Preview("", "", p.channel) }),
			u.Button("diag.run", label, "primary", action)))
	var rows []W
	if p.local != nil {
		rows = append(rows, p.local.card(u))
	} else if p.message == "" {
		rows = append(rows, u.Text("正在读取本机状态…", 14, Muted))
	}
	switch {
	case p.message != "":
		rows = append(rows, Between(u.Text(p.message, 14, Amber), u.Button("diag.reload", "刷新状态", "normal", func() { p.refresh(u) })))
	case busy:
		rows = append(rows, u.Card(u.Bold("正在检测连通性…", 16, Accent), u.Text("正在检查本机入口、出口地区及常用服务。", 14, Muted)))
	case p.report != nil:
		rows = append(rows, p.results(u))
	case p.local != nil && p.local.Running:
		rows = append(rows, u.Card(u.Bold("连通性实测", 16, Ink), u.Text("开始后将通过所选入口访问 Cloudflare、Cursor、Anthropic、OpenAI 和 Google 服务，检查网络连通性。", 14, Muted)))
	}
	return Body(header, u.Scroll(&p.list, rows...))(gtx)
}

func (d *diagLocal) card(u *Window) W {
	port := "端口未知"
	if d.Port > 0 {
		port = fmt.Sprintf("127.0.0.1:%d", d.Port)
	}
	mode := map[string]string{"rule": "规则分流", "direct": "全部直连", "global": "全局代理"}[d.Mode]
	if mode == "" {
		mode = "模式未知"
	}
	title, nodeTitle, node := "本机入口", "通道节点", d.Node
	if d.Server {
		title = "服务器入口"
	}
	if !d.Running {
		title, node = "配置入口", "等待内核启动"
	} else if d.ChainName != "" {
		nodeTitle, node = "通道链路", d.ChainName
		if len(d.ChainPath) > 0 {
			node += " · " + strings.Join(d.ChainPath, " → ")
		}
	} else if node == "" {
		node = "未获取到当前节点"
	}
	proxy := map[string]string{"active": "已接管日常入口", "disabled": "系统已关闭代理", "other": "系统代理已变更", "unknown": "状态待核实"}[d.SystemProxyStatus]
	if proxy == "" {
		proxy = "未接管"
	}
	tun := "TUN 与内核 DNS 均已关闭"
	if d.Server {
		proxy, tun = "服务器模式不接管", "服务器模式不启用"
	} else if d.TunEnabled {
		tun = d.TunStack + " · " + d.DNSMode
		if d.DNSMode == "" {
			tun += "DNS 模式未知"
		}
	}
	note := u.Text(d.note(), 13, Muted)
	if !d.Running || d.SystemProxyStatus == "disabled" || d.SystemProxyStatus == "other" {
		if d.Running {
			note = u.Text("系统代理与预期不一致。可在总览重新启用或取消接管。", 13, Amber)
		}
		note = Between(note, u.Button("diag.overview", "前往总览", "normal", func() { u.Go("overview") }))
	}
	return u.Card(
		Between(u.Bold(title+"  "+port, 16, Ink), u.Bold(mode, 14, Accent)),
		Split(u.Text(nodeTitle+"　"+node, 14, Ink), u.Text("最近健康检查　"+d.healthText(), 14, Ink)),
		Split(u.Text("系统代理　"+proxy, 14, Ink), u.Text("TUN / DNS 配置（未实测）　"+tun, 14, Ink)),
		note,
	)
}

func (p *diagPage) results(u *Window) W {
	rep := p.report
	passed := 0
	for _, item := range rep.Items {
		if item.Status == "ok" {
			passed++
		}
	}
	rows := []W{Between(u.Bold(fmt.Sprintf("连通性实测　%d / %d 正常", passed, len(rep.Items)), 16, Ink),
		u.Toggle("diag.issues", "只看异常", p.onlyIssues, func(on bool) { p.onlyIssues = on }))}
	exit := strings.TrimSpace(rep.ExitIP + " " + rep.ExitRegionName)
	if exit == "" {
		exit = "未获取"
	}
	line := u.Text("Cloudflare 探测出口　"+exit+"　·　"+rep.CheckedAt, 13, Muted)
	if rep.ExitIP != "" {
		line = Between(line, u.Button("diag.copy", "复制 IP", "quiet", func() { u.Copy(rep.ExitIP) }))
	}
	rows = append(rows, line)
	if p.onlyIssues && passed == len(rep.Items) {
		rows = append(rows, u.Text("本次检测未发现异常。", 14, Green))
	}
	for _, item := range rep.Items {
		if p.onlyIssues && item.Status == "ok" {
			continue
		}
		state, tint := "正常", Green
		switch item.Status {
		case "warn":
			state, tint = "注意", Amber
		case "error":
			state, tint = "失败", Red
		}
		if item.LatencyMs > 0 {
			state = fmt.Sprintf("%s · %d ms", state, item.LatencyMs)
		}
		heading := Between(u.Bold(item.Name, 14, Ink), u.Bold(state, 14, tint))
		if item.Status != "ok" {
			rows = append(rows, heading, u.Text(item.Detail, 13, Muted))
			continue
		}
		open := p.expanded == item.ID
		label := "详情"
		if open {
			label = "收起"
		}
		rows = append(rows, Between(heading, u.Button("diag.detail."+item.ID, label, "quiet", func() {
			if open {
				p.expanded = ""
			} else {
				p.expanded = item.ID
			}
		})))
		if open {
			rows = append(rows, u.Text(item.Target+"　"+item.Detail, 13, Muted))
		}
	}
	return u.Card(rows...)
}
