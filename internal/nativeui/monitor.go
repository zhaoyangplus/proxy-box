//go:build gio && !webonly

package nativeui

import (
	"fmt"
	"image"
	"image/color"
	"slices"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"proxy-box/internal/mihomo"
)

type monitorPage struct {
	book                        connectionBook
	filter, rendered            monitorFilter
	list, detailList, scopeList widget.List
	query                       widget.Editor
	detail                      *sampledConnection
	paused, pickScope           bool
	issue                       string
	generation                  uint64
	items                       []monitorItem
}

func (p *monitorPage) reset() {
	p.generation++
	p.book = connectionBook{}
	p.filter.drill = false
	p.filter.key = monitorKey{}
	p.rendered = monitorFilter{}
	p.detail = nil
	p.paused, p.pickScope = false, false
	p.items = nil
	p.issue = ""
	p.list.Position = layout.Position{}
}

func (p *monitorPage) enter(u *Window) {
	p.query.SingleLine = true
	if p.filter.view == "" {
		p.filter.view = "live"
	}
	p.tick(u)
}

func (p *monitorPage) leave(u *Window) {
	u.Cancel("monitor.load")
	p.generation++
	p.detail = nil
	p.pickScope = false
	p.book.last = time.Time{}
	p.book.points = nil
	p.items = nil
}

func (p *monitorPage) tick(u *Window) {
	if !u.Core.Running {
		u.Cancel("monitor.load")
		p.reset()
		return
	}
	if p.paused || u.Busy("monitor.load") {
		return
	}
	var snap mihomo.Snapshot
	generation := p.generation
	u.Do("monitor.load", "GET", "/api/connections", nil, &snap, func(err error) {
		if generation != p.generation || !u.Core.Running || p.paused {
			return
		}
		if err != nil {
			p.issue = "读取连接失败，保留最近的样本。" + err.Error()
			return
		}
		p.issue = ""
		p.book.capture(snap, time.Now())
		p.items = nil
	})
}

func (p *monitorPage) traffic(u *Window) W {
	up, down := "—", "—"
	if n := len(p.book.points); n > 0 {
		point := p.book.points[n-1]
		up = monitorBytes(point.up) + "/s"
		down = monitorBytes(point.down) + "/s"
	}
	graph := func(gtx C) D {
		w, h := gtx.Constraints.Max.X, gtx.Dp(unit.Dp(44))
		points := p.book.points
		middle := h / 2
		paint.FillShape(gtx.Ops, Border, clip.Rect(image.Rect(0, middle, w, middle+1)).Op())
		if len(points) > 1 && w > 0 {
			peak := 1.0
			for _, point := range points {
				peak = max(peak, point.down, point.up)
			}
			span := max(points[len(points)-1].at.Sub(points[0].at).Seconds(), 5.0)
			draw := func(ink color.NRGBA, upload bool) {
				var line clip.Path
				line.Begin(gtx.Ops)
				for i, pt := range points {
					n := pt.down
					if upload {
						n = pt.up
					}
					x := (1 - p.book.last.Sub(pt.at).Seconds()/span) * float64(w)
					y := 2 + float64(h-4)*(1-n/peak)
					point := f32.Pt(float32(x), float32(y))
					if i == 0 {
						line.MoveTo(point)
					} else {
						line.LineTo(point)
					}
				}
				paint.FillShape(gtx.Ops, ink, clip.Stroke{Path: line.End(), Width: float32(gtx.Dp(unit.Dp(2)))}.Op())
			}
			draw(Accent, false)
			draw(Green, true)
		}
		return D{Size: image.Pt(w, h)}
	}
	return u.Card(Split(Column(Row(u.Bold("下载 "+down, 15, Accent), u.Bold("上传 "+up, 15, Green)),
		u.Line(fmt.Sprintf("活跃 %d   ·   累计下载 %s   上传 %s", len(p.book.live), monitorBytes(float64(p.book.down)), monitorBytes(float64(p.book.up))), 12, Muted)), graph))
}

var monitorScopes = []string{"", "日常", "专属", "指定节点", "链式代理", "直连", "测速", "全局", "阻止", "其他"}

func monitorScope(s string) string {
	if s == "" {
		return "全部通道"
	}
	return s
}
func (p *monitorPage) scopeLayout(u *Window) W {
	head := Between(u.Bold("筛选通道", 17, Ink), u.Button("mon.scope.back", "返回", "normal", func() { p.pickScope = false }))
	return Body(head, u.List(&p.scopeList, len(monitorScopes), func(i int) W {
		value := monitorScopes[i]
		return u.Button("mon.scope."+value, monitorScope(value), routeStyle(p.filter.channel == value), func() {
			p.filter.channel = value
			p.filter.drill = false
			p.pickScope = false
		})
	}))
}
func (p *monitorPage) pause(u *Window) {
	p.paused = !p.paused
	if p.paused {
		u.Cancel("monitor.load")
		p.generation++
		return
	}
	p.book.last = time.Time{}
	p.tick(u)
}

func (p *monitorPage) layout(u *Window, gtx C) D {
	if !u.Core.Running {
		return u.Card(u.Bold("内核未运行", 17, Ink), u.Text("在总览启动内核后，可以查看经过内核的连接与命中规则。", 14, Muted),
			u.Button("mon.home", "前往总览", "primary", func() { u.Go("overview") }))(gtx)
	}
	if p.detail != nil {
		return p.detailLayout(u)(gtx)
	}
	if p.pickScope {
		return p.scopeLayout(u)(gtx)
	}
	p.filter.query = strings.ToLower(strings.TrimSpace(p.query.Text()))
	if p.rendered != p.filter {
		p.list.Position = layout.Position{}
		p.items = nil
	}
	if p.items == nil {
		p.items = p.book.table(p.filter)
		p.rendered = p.filter
	}
	f := p.filter
	var tabs []W
	for _, tab := range []struct{ id, label string }{{"live", "活跃"}, {"apps", "按应用"}, {"recent", "已结束"}, {"defaults", "默认规则"}, {"hits", "命中统计"}} {
		tabs = append(tabs, u.Button("mon.tab."+tab.id, tab.label, routeStyle(f.view == tab.id), func() { p.filter.view = tab.id; p.filter.drill = false }))
	}
	pause := "暂停刷新"
	if p.paused {
		pause = "继续刷新"
	}
	tool := Between(Row(tabs...), u.Button("mon.pause", pause, "normal", func() { p.pause(u) }))
	actions := []W{u.Button("mon.scope", monitorScope(f.channel), "normal", func() { p.pickScope = true })}
	note := "约每秒采样一次，短连接可能漏采。"
	if f.drill {
		actions = append(actions, u.Button("mon.back", "返回汇总", "normal", func() { p.filter.drill = false }))
		note = "查看样本详情，可模拟分流或添加网站规则。"
	} else if f.view == "recent" || f.view == "defaults" || f.view == "hits" {
		title := "清空采样"
		note = "当前窗口最近 1000 条连接样本，持续连接只计一次。"
		if f.view == "defaults" {
			note = "仅含 MATCH 和 FINAL，按目标、应用、入口与通道分组。"
		}
		if f.view == "recent" {
			title = "清空记录"
			note = "当前窗口最近 300 条已结束连接，短连接可能漏采。"
		}
		actions = append(actions, u.Button("mon.clear", title, "quiet", func() {
			if f.view == "recent" {
				p.book.recent = nil
				p.items = nil
				return
			}
			u.Confirm("清空连接采样？", "默认规则与命中统计将一起清空，已结束列表保留。", func() { p.book.clearSamples(); p.items = nil })
		}))
	}
	if p.query.Text() != "" {
		actions = append(actions, u.Button("mon.clear-query", "重置", "quiet", func() { p.query.SetText("") }))
	}
	search := Between(u.Input(&p.query, "搜索应用、目标、入口、规则或节点"), Row(actions...))
	tone := Muted
	if p.issue != "" {
		note = p.issue
		tone = Red
	} else if p.paused {
		note = "已暂停采样。" + note
	}
	countText := fmt.Sprintf("%d 条", len(p.items))
	if f.grouped() {
		countText = fmt.Sprintf("%d 组", len(p.items))
	}
	info := Between(u.Line(note, 12, tone), u.Line(countText, 12, Muted))
	head := Column(p.traffic(u), tool, search, info)
	list := u.List(&p.list, len(p.items), func(i int) W { return p.row(u, p.items[i]) })
	if len(p.items) == 0 {
		msg := "暂无连接，请发起新连接或调整筛选条件"
		if p.book.last.IsZero() && u.Busy("monitor.load") {
			msg = "正在获取连接…"
		}
		list = u.Text(msg, 14, Muted)
	}
	return Body(head, list)(gtx)
}

func (p *monitorPage) row(u *Window, item monitorItem) W {
	c := item.sample
	f := p.filter
	title := c.target()
	subtitle := c.application() + "  ·  " + strings.ToUpper(c.Network)
	via := c.channel + "  ·  " + c.node()
	rule := c.rule()
	total := "↓ " + monitorBytes(float64(c.Download)) + "   ↑ " + monitorBytes(float64(c.Upload))
	action := "详情"
	if f.grouped() {
		action = "查看"
		total = fmt.Sprintf("%d 次  ·  %d 活跃", item.count, item.active)
		switch f.view {
		case "apps":
			title = c.application()
			subtitle = fmt.Sprintf("%d 条活跃连接", item.count)
			via = strings.Join(item.channels, " / ")
			rule = "按应用汇总"
			total = "↓ " + monitorBytes(float64(item.down)) + "   ↑ " + monitorBytes(float64(item.up))
		case "defaults":
			subtitle = c.application() + "  ·  " + c.rule()
			via = c.channel + "  ·  " + c.Inbound
			rule = "最近 " + c.seen.Format("15:04:05")
		case "hits":
			title = c.rule()
			subtitle = "最近 " + c.seen.Format("15:04:05")
			via = c.channel + "  ·  " + c.target()
			rule = c.application()
		}
	} else if f.drill || f.view == "recent" {
		state := "活跃"
		if !c.ended.IsZero() {
			state = "已结束"
		}
		subtitle = state + " " + c.seen.Format("15:04:05") + "  ·  " + c.application()
	}
	left := Split(Column(u.Line(title, 14, Ink), u.Line(subtitle, 12, Muted)), Column(u.Line(via, 13, Ink), u.Line(rule, 12, Muted)))
	var add W
	key := c.ID + "." + c.Start
	if f.grouped() && f.view == "defaults" {
		if _, site := monitorHost(c.Host); site {
			add = u.Button("mon.site."+key, "添加规则", "quiet", func() { u.Go("tools"); u.routing.editSite(c.Host) })
		}
	}
	right := Row(u.Line(total, 12, Accent), add, u.Button("mon.open."+key, action, "normal", func() {
		if f.grouped() {
			p.filter.key = c.group(f.view)
			p.filter.drill = true
			return
		}
		x := *c
		p.detail = &x
		p.detailList.Position = layout.Position{}
	}))
	return u.Card(Between(left, right))
}

func (p *monitorPage) detailLayout(u *Window) W {
	c := p.detail
	title := Between(u.Bold("连接详情", 18, Ink), u.Button("mon.close", "返回列表", "normal", func() { p.detail = nil }))
	path := c.ChainPath
	if len(path) == 0 {
		path = slices.Clone(c.Chains)
		slices.Reverse(path)
	}
	fields := []W{}
	add := func(name, value string) {
		if value != "" {
			fields = append(fields, Between(u.Text(value, 14, Ink), u.Line(name, 13, Muted)))
		}
	}
	add("目标", c.target())
	add("应用", c.application())
	add("入口", c.Inbound)
	add("协议", strings.ToUpper(c.Network))
	add("命中规则", c.rule())
	add("通道", c.channel)
	add("代理链", strings.Join(path, " → "))
	if start, err := time.Parse(time.RFC3339Nano, c.Start); err == nil {
		add("开始时间", start.Local().Format(time.DateTime))
	}
	add("最近采样", c.seen.Format(time.DateTime))
	if !c.ended.IsZero() {
		add("发现已结束", c.ended.Format(time.DateTime))
	}
	add("累计流量", "下载 "+monitorBytes(float64(c.Download))+"   上传 "+monitorBytes(float64(c.Upload)))
	buttons := []W{u.Button("mon.copy", "复制目标", "normal", func() { u.Copy(c.target()) })}
	simulate, site := monitorHost(c.Host)
	if simulate {
		buttons = append(buttons, u.Button("mon.preview", "模拟分流", "normal", func() { u.Preview(c.Host, c.Process, c.entry()) }))
	}
	if site {
		buttons = append(buttons, u.Button("mon.add", "添加网站规则", "primary", func() { u.Go("tools"); u.routing.editSite(c.Host) }))
	}
	return Body(Column(title, Row(buttons...)), u.Scroll(&p.detailList, u.Card(fields...)))
}
