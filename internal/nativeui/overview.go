//go:build gio && !webonly

package nativeui

import (
	"fmt"
	"image"
	"image/color"
	"time"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"proxy-box/internal/mihomo"
)

type Overview struct {
	Locked       bool
	Feeds, Nodes int
	Daily, AI    string
}
type switchRow struct {
	At                        time.Time
	From, To, Channel, Reason string
	DelayMs, Count            int
}
type overviewPage struct {
	list, logList widget.List
	showLog       bool
	latest        Overview
	switches      []switchRow
	last          time.Time
	totals        mihomo.ConnectionSummary
	points        []trafficPoint
	nextSummary   time.Time
}

func (p *overviewPage) enter(u *Window) { p.showLog = false; p.snapshot(u) }
func (p *overviewPage) leave(u *Window) {
	u.Cancel("home.state")
	u.Cancel("home.traffic")
	u.Cancel("home.history")
	p.points = nil
	p.last = time.Time{}
}
func (p *overviewPage) snapshot(u *Window) {
	if u.Page != "overview" {
		return
	}
	var out Overview
	u.Do("home.state", "GET", "/api/gio/overview", nil, &out, func(err error) {
		if err != nil {
			u.Notify(err.Error(), true)
			return
		}
		p.latest = out
	})
	p.nextSummary = time.Now().Add(10 * time.Second)
}
func (p *overviewPage) tick(u *Window) {
	if !time.Now().Before(p.nextSummary) {
		p.snapshot(u)
	}
	if !u.Core.Running {
		p.points = nil
		p.last = time.Time{}
		p.totals = mihomo.ConnectionSummary{}
		return
	}
	var v mihomo.ConnectionSummary
	u.Do("home.traffic", "GET", "/api/connections?summary=1", nil, &v, func(err error) {
		if err != nil || !u.Core.Running {
			p.last = time.Time{}
			p.points = nil
			return
		}
		p.sample(v, time.Now())
	})
}
func (p *overviewPage) sample(v mihomo.ConnectionSummary, now time.Time) {
	dt := now.Sub(p.last).Seconds()
	if dt > 0 && dt < 6 && v.UploadTotal >= p.totals.UploadTotal && v.DownloadTotal >= p.totals.DownloadTotal {
		p.points = append(p.points, trafficPoint{now, float64(v.UploadTotal-p.totals.UploadTotal) / dt, float64(v.DownloadTotal-p.totals.DownloadTotal) / dt})
		for len(p.points) > 60 || now.Sub(p.points[0].at) > time.Minute {
			p.points = p.points[1:]
		}
	} else {
		p.points = nil
	}
	p.totals = v
	p.last = now
}
func (p *overviewPage) change(u *Window, path string, body any) {
	var res struct{ Warning, Message string }
	u.Do("home."+path, "POST", "/api/"+path, body, &res, func(err error) {
		if err != nil {
			u.Notify(err.Error(), true)
		} else if res.Warning != "" {
			u.Notify(res.Warning, true)
		} else if res.Message != "" {
			u.Notify(res.Message, false)
		}
		u.Cancel("core.status")
		u.Refresh()
		p.snapshot(u)
	})
}
func (p *overviewPage) history(u *Window) {
	var records []switchRow
	u.Do("home.history", "GET", "/api/nodes/history", nil, &records, func(err error) {
		if err != nil {
			u.Notify(err.Error(), true)
			return
		}
		p.switches = records
		p.showLog = true
		p.logList.Position = layout.Position{}
	})
}
func (p *overviewPage) historyLayout(u *Window, gtx C) D {
	head := Between(u.Bold("自动切换历史", 17, Ink), Row(u.Button("log.clear", "清空历史", "danger", func() {
		u.Confirm("清空切换历史？", "仅清空本次运行的切换记录。", func() {
			u.Do("log.clear", "DELETE", "/api/nodes/history", nil, nil, func(err error) {
				if err != nil {
					u.Notify(err.Error(), true)
				} else {
					p.switches = nil
				}
			})
		})
	}), u.Button("log.back", "返回总览", "normal", func() { p.showLog = false })))
	if len(p.switches) == 0 {
		return Column(head, u.Card(u.Text("本次运行尚无自动切换记录。", 14, Muted)))(gtx)
	}
	return Body(head, u.List(&p.logList, len(p.switches), func(i int) W {
		s := p.switches[i]
		label := "日常代理"
		if s.Channel == "ai" {
			label = "专属通道"
		}
		title := s.From + "  →  " + s.To
		if s.To == "" {
			title = s.From + "  ·  未切换"
		} else if s.DelayMs > 0 {
			title += fmt.Sprintf("    %d ms", s.DelayMs)
		}
		if s.Count > 1 {
			title += fmt.Sprintf("    ×%d", s.Count)
		}
		return u.Card(Between(u.Bold(title, 15, Ink), u.Text(label+"    "+s.At.Local().Format("01-02 15:04:05"), 13, Muted)), u.Text(s.Reason, 13, Muted))
	}))(gtx)
}

func (p *overviewPage) graph(gtx C) D {
	sz := image.Pt(gtx.Constraints.Max.X, gtx.Dp(62))
	high := 1.0
	for _, pt := range p.points {
		high = max(high, pt.down, pt.up)
	}
	for i := 0; i < 3; i++ {
		y := (sz.Y - 1) * i / 2
		paint.FillShape(gtx.Ops, color.NRGBA{R: 229, G: 247, B: 255, A: 47}, clip.Rect(image.Rect(0, y, sz.X, y+1)).Op())
	}
	if len(p.points) >= 2 {
		for i, col := range []color.NRGBA{rgb(0x83F2DB), rgb(0xBDD6FF)} {
			var line clip.Path
			line.Begin(gtx.Ops)
			for j, pt := range p.points {
				v := pt.down
				if i == 1 {
					v = pt.up
				}
				x := float64(sz.X) * (1 - p.last.Sub(pt.at).Seconds()/60)
				y := float64(sz.Y-2) - float64(sz.Y-6)*v/high
				if j == 0 {
					line.MoveTo(f32.Pt(float32(x), float32(y)))
				} else {
					line.LineTo(f32.Pt(float32(x), float32(y)))
				}
			}
			paint.FillShape(gtx.Ops, col, clip.Stroke{Path: line.End(), Width: 2}.Op())
		}
	}
	return D{Size: sz}
}

func (p *overviewPage) hero(u *Window) W {
	return func(gtx C) D {
		shade := rgb(0xD8E4FF)
		status, action, col := "内核已停止", "启动内核", rgb(0xE6EFFF)
		var fn func() = func() { p.change(u, "core/start", nil) }
		switch {
		case u.Busy("home.core/start"):
			status, action = "内核启动中", "取消启动"
			fn = func() { p.change(u, "core/stop", nil) }
		case u.Busy("home.core/stop"):
			status, action, fn = "正在停止", "请稍候", nil
		case u.Core.Running:
			status, action, col = "内核运行中", "停止内核", rgb(0x6AEBCB)
			fn = func() {
				u.Confirm("停止代理内核？", "这会断开当前连接，并恢复由 Proxy Box 管理的系统代理设置。", func() { p.change(u, "core/stop", nil) })
			}
		case p.latest.Locked:
			status, action = "订阅已锁定", "前往解锁"
			fn = func() { u.Go("subs") }
		}
		label := "MIHOMO"
		if u.Core.Version != "" {
			label += "   " + u.Core.Version
		}
		left := sequence(layout.Vertical, 10, Row(dot(col), u.Line(label, 12, shade)), u.Bold(status, 27, Surface), Row(u.Button("home.power", action, "normal", fn)))
		down, up := "—", "—"
		if n := len(p.points); n > 0 {
			pt := p.points[n-1]
			down = monitorBytes(pt.down) + "/s"
			up = monitorBytes(pt.up) + "/s"
		}
		right := sequence(layout.Vertical, 10, Between(Row(u.Bold("↓  "+down, 15, rgb(0x83F2DB)), u.Bold("↑  "+up, 15, Surface)), u.Line(fmt.Sprintf("%d 条连接", p.totals.Count), 12, shade)), p.graph, u.Line("最近 60 秒  ·  查看实时连接  →", 12, shade))
		traffic := func(gtx C) D { return u.button("home.chart", gtx, func() { u.Go("monitor") }).Layout(gtx, right) }
		return (layout.Background{}).Layout(gtx, func(gtx C) D {
			size := gtx.Constraints.Min
			defer clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(19)).Push(gtx.Ops).Pop()
			paint.LinearGradientOp{Stop1: f32.Pt(0, 0), Stop2: f32.Pt(float32(size.X), float32(size.Y)), Color1: rgb(0x19365F), Color2: rgb(0x345AD0)}.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			return D{Size: size}
		}, inset(24, 20, Split(left, traffic)))
	}
}
func (p *overviewPage) channel(u *Window, id string) W {
	name, node, port, fg, bg, group := "日常代理", p.latest.Daily, u.Core.MixedPort, Accent, soft, "PROXY"
	if id == "ai" {
		name, node, port, fg, bg, group = "专属通道", p.latest.AI, u.Core.AIDedicatedPort, rgb(0x7353C7), rgb(0xF1EBFE), mihomo.AIGroupName
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	if port == 0 {
		addr = "端口未就绪"
	}
	health := "暂无检测"
	col := Muted
	if !u.Core.Running {
		node, health = "等待内核启动", ""
	} else if h, ok := u.Core.ChannelHealth[id]; ok && h.Node == node {
		if h.DelayMs > 0 {
			health = fmt.Sprintf("%d ms", h.DelayMs)
			col = Green
		} else {
			health = "未连通"
			col = Red
		}
	} else if node == "" {
		node = "未获取到节点"
	}
	var pick func()
	title := "智能优选"
	if u.Busy("home.pick." + id) {
		title = "检测中…"
	} else if u.Core.Running {
		pick = func() {
			u.Confirm("优选"+name+"节点？", "实测可用节点后切换至推荐节点，成功后解除手动锁定。", func() {
				var res struct{ Message string }
				u.Do("home.pick."+id, "POST", "/api/optimize-node", map[string]string{"group": group}, &res, func(err error) {
					if err != nil {
						u.Notify(err.Error(), true)
						return
					}
					u.Notify(res.Message, false)
					p.snapshot(u)
					u.Refresh()
				})
			})
		}
	}
	return u.Card(
		Between(Row(box(bg, color.NRGBA{}, 10, Pad(9, u.icon(id, 20, fg))), u.Bold(name, 16, Ink)), u.Button("home.pick."+id, title, "selected", pick)),
		Between(u.Line(node, 15, Ink), u.Bold(health, 13, col)),
		Between(func(gtx C) D {
			return u.button("copy."+id, gtx, func() {
				if port > 0 {
					u.Copy(addr)
				}
			}).Layout(gtx, Row(u.Line(addr, 13, Muted), u.icon("copy", 14, Muted)))
		},
			u.Button("home.choose."+id, "选择节点  →", "quiet", func() { u.Channel = id; u.Go("nodes") })),
	)
}
func (p *overviewPage) shortcuts(u *Window) W {
	type tile struct {
		id, title, detail string
		tint              color.NRGBA
		fn                func()
	}
	feeds := fmt.Sprintf("%d 个启用  ·  %d 个节点", p.latest.Feeds, p.latest.Nodes)
	if p.latest.Locked {
		feeds = "已锁定，前往解锁"
	} else if p.latest.Feeds == 0 {
		feeds = "添加订阅以导入节点"
	}
	links := []tile{
		{"feeds", "订阅管理", feeds, Accent, func() { u.Go("subs") }},
		{"simulate", "模拟分流", "核对优先级与出口", rgb(0x7353C7), func() { u.Preview("", "", u.Channel) }},
		{"inspect", "连接诊断", "检查端口和服务", Green, func() { u.Go("diag") }},
		{"history", "切换历史", "查看自动选线记录", rgb(0x99600E), func() { p.history(u) }},
	}
	return func(gtx C) D {
		var items []layout.FlexChild
		for i, v := range links {
			if i > 0 {
				items = append(items, layout.Rigid(layout.Spacer{Width: 12}.Layout))
			}
			items = append(items, layout.Flexed(1, func(gtx C) D {
				b := u.button("home.link."+v.id, gtx, v.fn)
				return material.Clickable(gtx, b, u.Card(
					Between(Row(u.icon(v.id, 19, v.tint), u.Bold(v.title, 14, Ink)), u.icon("next", 16, Muted)), u.Line(v.detail, 12, Muted)))
			}))
		}
		return (layout.Flex{}).Layout(gtx, items...)
	}
}

func (p *overviewPage) layout(u *Window, gtx C) D {
	if p.showLog {
		return p.historyLayout(u, gtx)
	}
	c := u.Core
	modes := []W{}
	for _, v := range []struct{ key, name string }{{"rule", "规则分流"}, {"global", "全局代理"}, {"direct", "全部直连"}} {
		k := "normal"
		if c.Mode == v.key {
			k = "selected"
		}
		var change func()
		if c.Running && !u.Busy("home.core/mode") {
			change = func() { p.change(u, "core/mode", map[string]string{"mode": v.key}) }
		}
		modes = append(modes, u.Button("home.mode."+v.key, v.name, k, change))
	}
	var sys, geo func(bool)
	if c.Running && !u.Busy("home.sysproxy/set") {
		sys = func(on bool) { p.change(u, "sysproxy/set", map[string]bool{"enable": on}) }
	}
	if !u.Busy("home.core/bypass-cn") {
		geo = func(on bool) { p.change(u, "core/bypass-cn", map[string]bool{"enable": on}) }
	}
	status := u.Toggle("home.proxy", "系统代理", c.SystemProxyActive, sys)
	detail := "应用规则优先于网站规则。"
	if c.Mode != "rule" {
		detail = "专属入口仍固定使用专属通道。"
	}
	right := u.Card(Between(u.Bold("网络设置", 16, Ink), status), inset(0, 7, Between(u.Line("绕过中国大陆", 14, Ink), u.Toggle("home.bypass", "", c.Settings.BypassCN, geo))))
	left := u.Card(Between(u.Bold("路由模式", 16, Ink), u.Line(detail, 12, Muted)), Row(modes...))
	rows := []W{p.hero(u)}
	if c.SystemProxyStatus == "disabled" || c.SystemProxyStatus == "other" {
		rows = append(rows, Between(u.Text("系统代理已在外部关闭或更改。", 13, Amber), Row(
			u.Button("home.rearm", "重新启用", "normal", func() {
				if sys != nil {
					sys(true)
				}
			}),
			u.Button("home.release", "取消接管", "normal", func() {
				if sys != nil {
					sys(false)
				}
			}))))
	}
	if c.SystemProxyStatus == "unknown" {
		rows = append(rows, u.Text("系统代理状态暂时无法核实。", 13, Amber))
	}
	if c.GeoDownloading {
		rows = append(rows, u.Text("正在下载地理数据…", 13, Muted))
	} else if c.GeoError != "" {
		rows = append(rows, Between(u.Text(c.GeoError, 13, Red), u.Button("home.retry", "重试", "normal", func() { p.change(u, "core/bypass-cn", map[string]bool{"retry": true}) })))
	}
	rows = append(rows, Split(p.channel(u, "daily"), p.channel(u, "ai")), Split(left, right), p.shortcuts(u))
	return u.Scroll(&p.list, rows...)(gtx)
}
