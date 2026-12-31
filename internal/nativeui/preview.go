//go:build gio && !webonly

package nativeui

import (
	"fmt"
	"strings"

	"gioui.org/layout"
	"gioui.org/widget"
	"proxy-box/internal/core"
)

type previewInput struct {
	Target  string `json:"target"`
	Process string `json:"process"`
	Channel string `json:"channel"`
}
type previewReply struct {
	core.RoutePreview
	Running bool
}
type previewForm struct {
	host, process widget.Editor
	channel       string
	submitted     previewInput
	result        *previewReply
	issue         string
	list          widget.List
}

// Preview accepts either a prefilled destination or just the process of a
// discovered application. The matcher reads local state and never dials it.
func (u *Window) Preview(target, process, channel string) {
	if u.Page != "tools" {
		u.Go("tools")
	}
	u.Cancel("rules.preview")
	p := &u.routing.preview
	u.routing.screen = "preview"
	if channel != "ai" {
		channel = "daily"
	}
	p.channel = channel
	p.host.SingleLine, p.process.SingleLine = true, true
	p.host.SetText(target)
	p.process.SetText(process)
	p.issue, p.result, p.submitted = "", nil, previewInput{}
	p.list.Position = layout.Position{}
	if strings.TrimSpace(target) != "" {
		p.run(u)
	}
}
func (p *previewForm) input() previewInput {
	return previewInput{strings.TrimSpace(p.host.Text()), strings.TrimSpace(p.process.Text()), p.channel}
}
func (p *previewForm) run(u *Window) {
	req := p.input()
	p.submitted = req
	p.issue, p.result = "", nil
	p.list.Position = layout.Position{}
	if req.Target == "" {
		p.issue = "请输入要模拟的域名、IP 或网址。"
		return
	}
	var out previewReply
	u.Do("rules.preview", "POST", "/api/routes/preview", req, &out, func(err error) {
		if err != nil {
			p.issue = err.Error()
			return
		}
		p.result = &out
	})
}
func (p *previewForm) layout(u *Window, page *routingPage) W {
	busy := u.Busy("rules.preview")
	back := u.Button("rules.previewBack", "返回规则", "normal", func() {
		u.Cancel("rules.preview")
		p.host.SetText("")
		p.process.SetText("")
		p.issue, p.result, p.submitted = "", nil, previewInput{}
		page.screen = ""
	})
	title := Between(u.Bold("模拟分流", 18, Ink), back)
	channel := Row(u.Button("rules.previewDaily", "日常入口", routeStyle(p.channel == "daily"), func() { p.channel = "daily" }),
		u.Button("rules.previewAI", "专属入口", routeStyle(p.channel == "ai"), func() { p.channel = "ai" }))
	label := "开始模拟"
	if busy {
		label = "模拟中…"
	}
	form := u.Card(Split(u.Input(&p.host, "域名、IP 或 HTTP(S) 网址"), u.Input(&p.process, "进程名或完整可执行文件路径（可选）")),
		Between(channel, u.Button("rules.previewRun", label, "primary", routeAllowed(!busy, func() { p.run(u) }))))
	header := Column(title, form)
	var content W
	switch {
	case busy:
		content = u.Text("正在根据当前规则推演…", 14, Muted)
	case p.submitted.Target != "" && p.input() != p.submitted:
		content = u.Text("输入已更改，请重新模拟以查看新结果。", 14, Muted)
	case p.issue != "":
		content = u.Text(p.issue, 14, Red)
	case p.result == nil:
		content = u.Text("按 TCP 新连接推演，仅查询本地规则与出口选择。不会访问目标或修改配置。", 14, Muted)
	default:
		out := p.result
		content = u.List(&p.list, 1+len(out.Matches), func(i int) W {
			if i == 0 {
				where := "日常入口"
				if out.Channel == "ai" {
					where = "专属入口"
				}
				ruleMode := map[string]string{"rule": "规则分流", "direct": "全部直连", "global": "全局代理"}[out.Mode]
				tone := Green
				if out.Uncertain {
					tone = Amber
				} else if strings.HasPrefix(out.Policy, "阻止") {
					tone = Red
				}
				fields := []W{u.Bold(out.Policy, 18, tone), u.Text(fmt.Sprintf("%s  ·  %s %d  ·  %s", out.Host, where, out.Port, ruleMode), 13, Ink)}
				for _, note := range out.Notes {
					fields = append(fields, u.Text(note, 13, Muted))
				}
				return u.Card(fields...)
			}
			m := out.Matches[i-1]
			state, tone := "预计命中", Green
			switch {
			case m.Conflict:
				state, tone = "策略冲突 · 已覆盖", Amber
			case m.State == "shadowed":
				state, tone = "已覆盖", Muted
			case m.State == "possible":
				state, tone = "可能命中", Amber
			}
			return u.Card(Between(u.Bold(fmt.Sprintf("%d  ·  %s  ·  %s", m.Order, m.Source, m.Policy), 14, Ink), u.Line(state, 13, tone)),
				u.Text(m.Rule, 13, Ink), u.Text(m.Reason, 13, Muted))
		})
	}
	return Body(header, content)
}
