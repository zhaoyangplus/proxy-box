//go:build gio && !webonly

package nativeui

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"gioui.org/widget"

	"proxy-box/internal/clashscript"
)

type chainItem struct {
	clashscript.Chain
	Issue               string
	Restricted, TCPOnly bool
	Uses                []string
}

type chainNode struct {
	clashscript.Hop
	Subscription, Type, Disabled string
	UDP, NeedsUDP, Restricted    bool
	DelayMs                      int
}

type chainsPage struct {
	view, problem      string
	list, form, picker widget.List
	items              []chainItem
	targets            []chainNode
	index              map[clashscript.Hop]int
	draft              clashscript.Chain
	name, search       widget.Editor
	step               int
	query              string
	visible            []int
	testResult         string
	testFailed         bool
}

func (p *chainsPage) close(u *Window) {
	u.Cancel("chains.list")
	u.Cancel("chains.targets")
	u.Cancel("chains.test")
	*p = chainsPage{}
}

func (p *chainsPage) open(u *Window) {
	p.close(u)
	p.view = "list"
	var res struct{ Chains []chainItem }
	u.Do("chains.list", "GET", "/api/chains", nil, &res, func(err error) {
		if err != nil {
			p.problem = err.Error()
			return
		}
		p.items = res.Chains
	})
}

func (p *chainsPage) edit(u *Window, item clashscript.Chain) {
	p.view, p.problem, p.testResult = "edit", "", ""
	p.draft = item
	p.draft.Hops = slices.Clone(item.Hops)
	if len(p.draft.Hops) == 0 {
		p.draft.Hops = make([]clashscript.Hop, 2)
	}
	if p.draft.UDPMode == "" {
		p.draft.UDPMode = "auto"
	}
	p.name = widget.Editor{SingleLine: true}
	p.name.SetText(item.Name)
	p.form.Position.First, p.form.Position.Offset = 0, 0
	p.fetchTargets(u)
}

func (p *chainsPage) fetchTargets(u *Window) {
	p.problem = ""
	var res struct{ Targets []chainNode }
	u.Do("chains.targets", "GET", "/api/routes/targets", nil, &res, func(err error) {
		if err != nil {
			p.problem = err.Error()
			return
		}
		p.targets = res.Targets
		p.index = make(map[clashscript.Hop]int, len(p.targets))
		for i, t := range p.targets {
			p.index[t.Hop] = i
		}
		if len(p.targets) == 0 {
			p.problem = "没有可用节点，请先更新订阅。"
		}
	})
}

func (p *chainsPage) option(i int) (chainNode, bool) {
	n, ok := p.index[p.draft.Hops[i]]
	if !ok {
		return chainNode{}, false
	}
	return p.targets[n], true
}

func (p *chainsPage) payload(testing bool) (clashscript.Chain, error) {
	c := p.draft
	c.Name = strings.TrimSpace(p.name.Text())
	if testing && c.Name == "" {
		c.Name = "测试链路"
	}
	if c.ID == "" {
		c.ID = "preview"
	}
	if err := c.Validate(); err != nil {
		return c, err
	}
	c.ID = p.draft.ID
	c.AutoTCPOnly = false
	udp := true
	for i := range c.Hops {
		target, ok := p.option(i)
		switch {
		case !ok:
			return c, fmt.Errorf("第 %d 跳节点缺失，请重新选择", i+1)
		case target.Disabled != "":
			return c, errors.New(target.Disabled)
		case target.NeedsUDP && !udp:
			return c, fmt.Errorf("第 %d 跳需要前序节点支持 UDP", i+1)
		case c.UDPMode == "on" && !target.UDP:
			return c, fmt.Errorf("第 %d 跳不支持 UDP，请选择自动适配", i+1)
		}
		udp = udp && target.UDP
	}
	return c, nil
}

func (p *chainsPage) test(u *Window) {
	c, err := p.payload(true)
	if err != nil {
		p.problem = err.Error()
		return
	}
	p.problem, p.testResult = "", ""
	var res struct {
		OK                      bool
		DelayMs, FailedStep     int
		ExitIP, Region, Message string
	}
	u.Do("chains.test", "POST", "/api/chains/test", c, &res, func(err error) {
		p.testFailed = err != nil || !res.OK
		switch {
		case err != nil:
			p.testResult = err.Error()
		case !res.OK && res.FailedStep > 0:
			p.testResult = fmt.Sprintf("第 %d 跳 · %s", res.FailedStep, res.Message)
		case !res.OK:
			p.testResult = res.Message
		default:
			p.testResult = fmt.Sprintf("链路可用 · %d ms", res.DelayMs)
			if res.ExitIP != "" {
				p.testResult += "    出口 " + res.ExitIP + " " + res.Region
			}
		}
	})
}

func (p *chainsPage) save(u *Window, n *nodesPage, use bool) {
	c, err := p.payload(false)
	if err != nil {
		p.problem = err.Error()
		return
	}
	method := "POST"
	if c.ID != "" {
		method = "PUT"
	}
	p.problem = ""
	group := u.Group()
	var res struct{ Group string }
	u.Do("chains.write", method, "/api/chains", c, &res, func(err error) {
		if err != nil {
			if p.view == "edit" {
				p.problem = err.Error()
			} else {
				u.Notify(err.Error(), true)
			}
			return
		}
		u.Notify("链路已保存", false)
		if u.Page == "nodes" && p.view == "edit" {
			p.open(u)
			if use && u.Group() == group && res.Group != "" {
				n.selectNode(u, res.Group)
			}
		}
	})
}

func (p *chainsPage) remove(u *Window, item chainItem) {
	if len(item.Uses) > 0 {
		u.Notify("请先更换以下项目的链路 · "+strings.Join(item.Uses, "、"), true)
		return
	}
	u.Confirm("删除链路", "删除「"+item.Name+"」后无法撤销。", func() {
		u.Do("chains.write", "DELETE", "/api/chains", map[string]string{"id": item.ID}, nil, func(err error) {
			if err != nil {
				u.Notify(err.Error(), true)
				return
			}
			u.Notify("链路已删除", false)
			if u.Page == "nodes" && p.view == "list" {
				p.open(u)
			}
		})
	})
}

func (p *chainsPage) dirty() {
	p.testResult, p.problem = "", ""
}

func (p *chainsPage) insert() {
	hops := p.draft.Hops
	if len(hops) >= 2 && len(hops) < 4 {
		p.draft.Hops = slices.Insert(hops, len(hops)-1, clashscript.Hop{})
		p.dirty()
	}
}

func (p *chainsPage) choose(step int) {
	p.view, p.step = "pick", step
	p.search = widget.Editor{SingleLine: true}
	p.query = "\x00"
}

func (p *chainsPage) filter() {
	q := strings.ToLower(strings.TrimSpace(p.search.Text()))
	if q == p.query {
		return
	}
	p.query = q
	p.visible = p.visible[:0]
	for i, t := range p.targets {
		if q == "" || strings.Contains(strings.ToLower(t.Node+" "+t.Subscription+" "+t.Type), q) {
			p.visible = append(p.visible, i)
		}
	}
	p.picker.Position.First, p.picker.Position.Offset = 0, 0
}

func (p *chainsPage) layout(u *Window, gtx C, n *nodesPage) D {
	if p.view == "pick" {
		updateNodeQuery(gtx, &p.search)
		return p.pickerLayout(u)(gtx)
	}
	if p.view == "edit" {
		return p.editorLayout(u, n)(gtx)
	}
	ready := !u.Busy("chains.write") && !u.Busy("nodes.pick") && !u.Busy("chains.list")
	header := Between(
		Row(u.Button("chains.back", "返回节点", "quiet", nodeAction(ready, func() { p.close(u); n.showChannel(u) })), u.Bold("我的代理链", 17, Ink)),
		Row(u.Button("chains.reload", "刷新", "normal", nodeAction(ready, func() { p.open(u) })),
			u.Button("chains.add", "新建链路", "primary", nodeAction(ready, func() { p.edit(u, clashscript.Chain{}) }))))
	content := u.List(&p.list, len(p.items), func(i int) W {
		c := p.items[i]
		id := "chains." + c.ID
		var names []string
		for _, h := range c.Hops {
			names = append(names, h.Node)
		}
		path := strings.Join(names, "  →  ")
		tag := "UDP 可用"
		if c.TCPOnly {
			tag = "仅 TCP"
		}
		if len(c.Uses) > 0 {
			tag += "    使用中 · " + strings.Join(c.Uses, "、")
		}
		action := "用于日常"
		if u.Channel == "ai" {
			action = "用于专属"
		}
		selected := n.data.CurrentSelect == c.Group()
		if selected {
			action = "当前链路"
		}
		issue := c.Issue
		if c.Restricted && u.Channel == "ai" && issue == "" {
			issue = "出口地区不适用于专属通道"
		}
		var warning W
		if issue != "" {
			warning = u.Text(issue, 13, Red)
		}
		return u.Card(Between(u.Line(c.Name, 16, Ink), Row(
			u.Button(id+".edit", "编辑", "normal", nodeAction(ready, func() { p.edit(u, c.Chain) })),
			u.Button(id+".remove", "删除", "danger", nodeAction(ready, func() { p.remove(u, c) })),
			u.Button(id+".use", action, nodeKind(selected), nodeAction(ready && issue == "" && !selected, func() { n.selectNode(u, c.Group()) })))),
			u.Text(path, 14, Ink), u.Line(tag, 13, Muted), warning)
	})
	switch {
	case p.problem != "":
		content = u.Card(u.Text(p.problem, 14, Red))
	case u.Busy("chains.list"):
		content = u.Card(u.Text("正在读取链路…", 14, Muted))
	case len(p.items) == 0:
		content = u.Card(u.Bold("用多个节点组成一条链路", 17, Ink), u.Text("依次选择入口、可选中转和出口。最后一跳决定出口 IP。", 14, Muted))
	}
	return Body(header, content)(gtx)
}

func (p *chainsPage) editorLayout(u *Window, n *nodesPage) W {
	ready := !u.Busy("chains.write") && !u.Busy("chains.test") && !u.Busy("chains.targets")
	title := "新建链路"
	if p.draft.ID != "" {
		title = "编辑链路"
	}
	header := Between(Row(u.Button("chains.cancel", "取消", "quiet", nodeAction(!u.Busy("chains.write"), func() { p.open(u) })), u.Bold(title, 17, Ink)),
		Row(u.Button("chains.insert", "添加中转", "normal", nodeAction(ready && len(p.draft.Hops) < 4, p.insert))))
	modes := []W{u.Line("UDP", 13, Muted)}
	for _, m := range []struct{ key, label string }{{"auto", "自动适配"}, {"on", "强制开启"}, {"off", "关闭"}} {
		modes = append(modes, u.Button("chains.udp."+m.key, m.label, nodeKind(p.draft.UDPMode == m.key), nodeAction(ready, func() { p.draft.UDPMode = m.key; p.dirty() })))
	}
	fields := []W{u.Card(Between(u.Input(&p.name, "链路名称"), Row(modes...)))}
	for i, hop := range p.draft.Hops {
		id := fmt.Sprintf("chains.hop.%d.", i)
		label := "中转"
		if i == 0 {
			label = "入口"
		} else if i == len(p.draft.Hops)-1 {
			label = "出口"
		}
		title := hop.Node
		if title == "" {
			title = "尚未选择"
		}
		tone := Ink
		if target, ok := p.option(i); ok {
			title += "  ·  " + target.Subscription
		} else if hop.Node != "" && p.index != nil {
			title += "  ·  节点缺失"
			tone = Red
		}
		var actions []W
		if i > 0 {
			actions = append(actions, u.Button(id+"up", "上移", "quiet", nodeAction(ready, func() {
				h := p.draft.Hops
				h[i], h[i-1] = h[i-1], h[i]
				p.dirty()
			})))
		}
		if len(p.draft.Hops) > 2 {
			actions = append(actions, u.Button(id+"remove", "移除", "quiet", nodeAction(ready, func() { p.draft.Hops = slices.Delete(p.draft.Hops, i, i+1); p.dirty() })))
		}
		actions = append(actions, u.Button(id+"pick", "选择节点", "normal", nodeAction(ready && len(p.targets) > 0, func() { p.choose(i) })))
		fields = append(fields, u.Card(Between(u.Line(fmt.Sprintf("%d   %s    %s", i+1, label, title), 14, tone), Row(actions...))))
	}
	if p.problem != "" {
		fields = append(fields, Between(u.Text(p.problem, 14, Red), u.Button("chains.retry", "刷新节点", "normal", nodeAction(ready, func() { p.fetchTargets(u) }))))
	}
	if p.testResult != "" {
		tone := Green
		if p.testFailed {
			tone = Red
		}
		fields = append(fields, u.Text(p.testResult, 14, tone))
	}
	test := "测试链路"
	if u.Busy("chains.test") {
		test = "测试中…"
	}
	use := "保存并用于日常"
	if u.Channel == "ai" {
		use = "保存并用于专属"
	}
	last, ok := p.option(len(p.draft.Hops) - 1)
	restricted := ok && last.Restricted && u.Channel == "ai"
	if restricted {
		fields = append(fields, u.Text("该出口地区不适用于专属通道。仍可保存后用于日常代理。", 13, Amber))
	}
	fields = append(fields, Row(
		u.Button("chains.test", test, "normal", nodeAction(ready, func() { p.test(u) })),
		u.Button("chains.save", "保存", "normal", nodeAction(ready, func() { p.save(u, n, false) })),
		u.Button("chains.apply", use, "primary", nodeAction(ready && !restricted, func() { p.save(u, n, true) }))))
	return Body(header, u.Scroll(&p.form, fields...))
}

func (p *chainsPage) pickerLayout(u *Window) W {
	p.filter()
	header := Between(Row(u.Button("chains.pick.back", "返回", "quiet", func() { p.view = "edit" }), u.Bold(fmt.Sprintf("选择第 %d 跳", p.step+1), 17, Ink)), u.Line(fmt.Sprintf("%d 个节点", len(p.visible)), 13, Muted))
	content := u.List(&p.picker, len(p.visible), func(i int) W {
		target := p.targets[p.visible[i]]
		current := p.draft.Hops[p.step] == target.Hop
		label := "选择"
		meta := target.Subscription + "    " + target.Type
		if target.UDP {
			meta += "    UDP"
		}
		if target.DelayMs > 0 {
			meta += fmt.Sprintf("    %d ms", target.DelayMs)
		}
		issue := target.Disabled
		if current {
			label = "已选"
		} else if slices.Contains(p.draft.Hops, target.Hop) {
			issue = "已用于其他跳"
		}
		if issue != "" {
			meta = issue
		}
		id := "chains.target." + target.Provider + "." + target.Node
		return u.Card(Between(Column(u.Line(target.Node, 15, Ink), u.Line(meta, 13, Muted)), u.Button(id, label, nodeKind(current), nodeAction(issue == "", func() {
			p.draft.Hops[p.step] = target.Hop
			p.view = "edit"
			p.dirty()
		}))))
	})
	if len(p.visible) == 0 {
		content = u.Card(u.Text("没有符合条件的节点", 14, Muted))
	}
	return Body(Column(header, u.Input(&p.search, "搜索节点、订阅或协议")), content)
}
