//go:build gio && !webonly

package nativeui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"gioui.org/widget"

	"proxy-box/internal/mihomo"
	"proxy-box/internal/speedtest"
)

type nodesPage struct {
	list         widget.List
	search       widget.Editor
	group        string
	data         mihomo.NodeListResult
	visible      []int
	query        string
	order        int
	alive        bool
	checkService bool
	dirty        bool
	ticks        int
	problem      string
	speed        speedtest.Progress
	chains       chainsPage
}

func (p *nodesPage) enter(u *Window) {
	p.search.SingleLine = true
	p.ticks = 0
	p.showChannel(u)
}

func (p *nodesPage) leave(u *Window) {
	u.Cancel("nodes.list")
	u.Cancel("nodes.delay")
	u.Cancel("nodes.progress")
	p.chains.close(u)
	// Keep search, sort and any background speed task, but not the old
	// inventory or per-row interaction state until the next visit.
	p.data, p.visible = mihomo.NodeListResult{}, nil
	p.list = widget.List{}
	for id := range u.buttons {
		if strings.HasPrefix(id, "node.") || strings.HasPrefix(id, "chains.target.") {
			delete(u.buttons, id)
		}
	}
	p.checkService = false
}

func (p *nodesPage) tick(u *Window) {
	if !u.Core.Running {
		if p.group != "" {
			p.leave(u)
			p.group, p.data, p.speed = "", mihomo.NodeListResult{}, speedtest.Progress{}
		}
		return
	}
	if p.group != u.Group() {
		p.showChannel(u)
	}
	p.ticks++
	if p.speed.Running && !u.Busy("nodes.speed") {
		p.pollSpeed(u)
	}
	if p.ticks%15 == 0 && p.chains.view == "" && !p.busy(u) && !p.speed.Running {
		p.load(u, false)
	}
}

func (p *nodesPage) showChannel(u *Window) {
	u.Cancel("nodes.list")
	u.Cancel("nodes.delay")
	p.group, p.problem, p.data = "", "", mihomo.NodeListResult{}
	p.list.Position.First, p.list.Position.Offset = 0, 0
	p.dirty = true
	if u.Core.Running {
		p.group = u.Group()
		p.load(u, false)
		p.pollSpeed(u)
	}
}

func (p *nodesPage) load(u *Window, probe bool) {
	if u.Page != "nodes" || !u.Core.Running || p.group != u.Group() {
		return
	}
	var data mihomo.NodeListResult
	u.Do("nodes.list", "POST", "/api/nodes/list", map[string]any{"client": "builtin", "group": p.group, "testDelay": probe}, &data, func(err error) {
		if err != nil {
			p.problem = err.Error()
			return
		}
		p.data, p.problem, p.dirty = data, "", true
	})
}

func (p *nodesPage) busy(u *Window) bool {
	return u.Busy("nodes.pick") || u.Busy("nodes.delay") || u.Busy("nodes.list")
}

func (p *nodesPage) selectNode(u *Window, name string) {
	group := u.Group()
	var res struct{ Message string }
	u.Do("nodes.pick", "POST", "/api/nodes/select", map[string]string{"client": "builtin", "group": group, "nodeName": name}, &res, func(err error) {
		if err != nil {
			u.Notify(err.Error(), true)
			return
		}
		u.Notify(res.Message, false)
		u.Refresh()
		if u.Page == "nodes" && u.Group() == group {
			p.chains.close(u)
			p.showChannel(u)
		}
	})
}

func (p *nodesPage) optimize(u *Window) {
	group := u.Group()
	check := u.Channel == "ai" && p.checkService
	body := "检测当前通道的可用节点并切换到推荐节点。成功后会解除手动锁定。"
	if check {
		body += " 本次还将通过最多三个候选节点访问 api.openai.com，检查连通性。"
	}
	u.Confirm("智能优选", body, func() {
		p.checkService = false
		var res struct{ Message string }
		u.Do("nodes.pick", "POST", "/api/optimize-node", map[string]any{"group": group, "checkService": check}, &res, func(err error) {
			if err != nil {
				u.Notify(err.Error(), true)
				return
			}
			u.Notify(res.Message, false)
			u.Refresh()
			if u.Page == "nodes" && u.Group() == group {
				p.showChannel(u)
			}
		})
	})
}

func (p *nodesPage) testDelay(u *Window, name string) {
	var res struct{ DelayMs int }
	u.Do("nodes.delay", "POST", "/api/nodes/test", map[string]string{"client": "builtin", "nodeName": name}, &res, func(err error) {
		if err != nil {
			u.Notify(err.Error(), true)
			return
		}
		for i := range p.data.Nodes {
			node := &p.data.Nodes[i]
			if node.Name == name {
				if (node.DelayMs > 0) != (res.DelayMs > 0) {
					if res.DelayMs > 0 {
						p.data.AliveCount++
					} else {
						p.data.AliveCount = max(0, p.data.AliveCount-1)
					}
				}
				node.DelayMs, node.Untested, node.Alive = res.DelayMs, false, res.DelayMs > 0
				p.dirty = true
				return
			}
		}
	})
}

func (p *nodesPage) startSpeed(u *Window, names []string) {
	group := u.Group()
	start := func() {
		u.Cancel("nodes.progress")
		var res struct {
			TaskID string
			Total  int
		}
		u.Do("nodes.speed", "POST", "/api/speedtest/start", map[string]any{"group": group, "nodes": names}, &res, func(err error) {
			if err != nil {
				u.Notify(err.Error(), true)
				if u.Page == "nodes" {
					p.pollSpeed(u)
				}
				return
			}
			p.speed = speedtest.Progress{TaskID: res.TaskID, Running: true, Total: res.Total}
		})
	}
	if len(names) == 1 {
		start()
		return
	}
	scope := "当前通道的可用节点"
	if len(names) > 0 {
		scope = fmt.Sprintf("筛选出的 %d 个节点", len(names))
	}
	u.Confirm("批量测速", "将逐个测试"+scope+"的下载速度，可能消耗较多订阅流量。", start)
}

func (p *nodesPage) stopSpeed(u *Window) {
	u.Cancel("nodes.progress")
	u.Do("nodes.speed", "POST", "/api/speedtest/stop", nil, nil, func(err error) {
		if err != nil {
			u.Notify(err.Error(), true)
		}
		if u.Page == "nodes" {
			p.pollSpeed(u)
		}
	})
}

func (p *nodesPage) pollSpeed(u *Window) {
	var res struct {
		Progress speedtest.Progress
		Results  map[string]speedtest.Result
	}
	u.Do("nodes.progress", "GET", "/api/speedtest/status", nil, &res, func(err error) {
		if err != nil {
			if p.speed.Running {
				u.Notify(err.Error(), true)
			}
			return
		}
		if p.speed.Running && !res.Progress.Running {
			u.Notify(fmt.Sprintf("测速结束 · 已完成 %d/%d", res.Progress.Done, res.Progress.Total), false)
		}
		p.speed = res.Progress
		for i := range p.data.Nodes {
			node := &p.data.Nodes[i]
			if result, ok := res.Results[node.Name]; ok && (!node.SpeedTested || node.SpeedMBps != result.SpeedMBps || node.SpeedError != result.Error) {
				node.SpeedMBps, node.SpeedTested, node.SpeedError = result.SpeedMBps, true, result.Error
				p.dirty = true
			}
		}
	})
}

func canTestNode(n mihomo.NodeOption) bool {
	return !n.IsAuto && n.Name != "" && n.Name != "DIRECT" && n.Name != "REJECT" && n.Name != "COMPATIBLE"
}

func (p *nodesPage) filter() {
	q := strings.ToLower(strings.TrimSpace(p.search.Text()))
	if q == p.query && !p.dirty {
		return
	}
	if q != p.query {
		p.list.Position.First, p.list.Position.Offset = 0, 0
	}
	p.query, p.dirty = q, false
	p.visible = p.visible[:0]
	for i, node := range p.data.Nodes {
		if p.alive && (!canTestNode(node) || node.DelayMs <= 0) {
			continue
		}
		if q == "" || strings.Contains(strings.ToLower(node.Name+" "+node.Type+" "+node.Provider+" "+node.ResolvedTo), q) {
			p.visible = append(p.visible, i)
		}
	}
	if p.order == 0 {
		return
	}
	slices.SortStableFunc(p.visible, func(i, j int) int {
		a, b := p.data.Nodes[i], p.data.Nodes[j]
		if a.IsAuto != b.IsAuto {
			if a.IsAuto {
				return -1
			}
			return 1
		}
		switch p.order {
		case 1:
			if (a.DelayMs > 0) != (b.DelayMs > 0) {
				if a.DelayMs > 0 {
					return -1
				}
				return 1
			}
			return cmp.Compare(a.DelayMs, b.DelayMs)
		case 2:
			return cmp.Compare(b.SpeedMBps, a.SpeedMBps)
		default:
			return cmp.Compare(a.Name, b.Name)
		}
	})
}

func (p *nodesPage) batchSpeed(u *Window) {
	if p.query == "" && !p.alive {
		p.startSpeed(u, nil)
		return
	}
	var names []string
	for _, i := range p.visible {
		if node := p.data.Nodes[i]; canTestNode(node) {
			names = append(names, node.Name)
		}
	}
	if len(names) == 0 {
		u.Notify("没有符合条件的测速节点", true)
		return
	}
	p.startSpeed(u, names)
}

func nodeAction(enabled bool, click func()) func() {
	if !enabled {
		return nil
	}
	return click
}

func nodeKind(selected bool) string {
	if selected {
		return "selected"
	}
	return "normal"
}

// Consume the current keystroke before calculating this frame's visible rows.
func updateNodeQuery(gtx C, ed *widget.Editor) {
	for {
		if _, ok := ed.Update(gtx); !ok {
			return
		}
	}
}

func (p *nodesPage) layout(u *Window, gtx C) D {
	if p.chains.view != "" {
		return p.chains.layout(u, gtx, p)
	}
	if !u.Core.Running {
		return u.Card(u.Bold("内核未运行", 18, Ink), u.Text("启动内核后即可选择节点和测试速度。", 14, Muted),
			Row(u.Button("nodes.overview", "前往总览", "primary", func() { u.Go("overview") }), u.Button("nodes.subs", "管理订阅", "normal", func() { u.Go("subs") })))(gtx)
	}
	updateNodeQuery(gtx, &p.search)
	p.filter()
	ready := !p.busy(u)
	channel := func(key, title string) W {
		return u.Button("nodes."+key, title, nodeKind(u.Channel == key), nodeAction(!u.Busy("nodes.pick"), func() {
			if key != u.Channel {
				u.Channel = key
				p.showChannel(u)
			}
		}))
	}
	toolbar := Between(Row(channel("daily", "日常代理"), channel("ai", "专属通道")), Row(
		u.Button("nodes.chains", "代理链", "normal", nodeAction(!u.Busy("nodes.pick"), func() { p.chains.open(u) })),
		u.Button("nodes.refresh", "刷新", "quiet", nodeAction(ready, func() { p.load(u, false) })),
		u.Button("nodes.optimize", "智能优选", "primary", nodeAction(ready && p.data.TotalCount > 0, func() { p.optimize(u) }))))
	speedButton := u.Button("nodes.speed", "批量测速", "normal", nodeAction(!p.busySpeed(u) && p.data.TotalCount > 0 && len(p.visible) > 0, func() { p.batchSpeed(u) }))
	if p.speed.Running {
		speedButton = u.Button("nodes.stop", "停止测速", "danger", nodeAction(!u.Busy("nodes.speed"), func() { p.stopSpeed(u) }))
	}
	sortNames := [...]string{"默认排序", "延迟优先", "网速优先", "按名称"}
	filters := Between(u.Input(&p.search, "搜索节点、协议或订阅"), Row(
		u.Button("nodes.alive", "仅可用", nodeKind(p.alive), func() { p.alive = !p.alive; p.dirty = true; p.list.Position.First, p.list.Position.Offset = 0, 0 }),
		u.Button("nodes.sort", sortNames[p.order], "normal", func() {
			p.order = (p.order + 1) % len(sortNames)
			p.dirty = true
			p.list.Position.First, p.list.Position.Offset = 0, 0
		}),
		u.Button("nodes.ping", "整组延迟", "normal", nodeAction(ready && p.data.TotalCount > 0, func() { p.load(u, true) })), speedButton))
	choice := p.data.CurrentSelect
	if p.data.ChainName != "" {
		choice = "链路 · " + p.data.ChainName
	}
	if choice == "" {
		choice = "未选择"
	}
	info := fmt.Sprintf("当前 · %s    可用 %d/%d", choice, p.data.AliveCount, p.data.TotalCount)
	if p.query != "" || p.alive {
		info += fmt.Sprintf("    符合 %d 项", len(p.visible))
	}
	tone := Muted
	switch {
	case p.problem != "":
		info, tone = p.problem, Red
	case p.data.ChainIssue != "":
		info, tone = p.data.ChainIssue, Red
	case p.speed.Running:
		info, tone = fmt.Sprintf("测速中  %d/%d    %s", p.speed.Done, p.speed.Total, p.speed.CurrentNode), Accent
	case u.Busy("nodes.pick"):
		info, tone = "正在确认节点选择…", Accent
	case u.Busy("nodes.delay"):
		info, tone = "正在检测延迟…", Accent
	case u.Busy("nodes.list"):
		info = "正在读取节点…"
	}
	var extra W
	if u.Channel == "ai" {
		extra = u.Toggle("nodes.service", "优选时检查 OpenAI 连通性", p.checkService, func(next bool) { p.checkService = next })
	}
	header := Column(toolbar, filters, Between(u.Line(info, 13, tone), extra))
	content := u.List(&p.list, len(p.visible), func(i int) W { return p.row(u, p.data.Nodes[p.visible[i]], ready) })
	if p.data.TotalCount == 0 && ready && p.problem == "" {
		content = u.Card(u.Text("此通道暂无可用的订阅节点", 15, Ink), Row(u.Button("nodes.subs", "管理订阅", "normal", func() { u.Go("subs") })))
	} else if len(p.visible) == 0 && ready && p.problem == "" {
		content = u.Card(u.Text("没有符合条件的节点", 14, Muted), Row(u.Button("nodes.reset", "清除筛选", "normal", func() { p.search.SetText(""); p.alive = false; p.dirty = true })))
	}
	return Body(header, content)(gtx)
}

func (p *nodesPage) busySpeed(u *Window) bool { return p.speed.Running || u.Busy("nodes.speed") }

func (p *nodesPage) row(u *Window, n mihomo.NodeOption, ready bool) W {
	id := "node." + p.group + "." + n.Name
	tag := n.Type
	if n.IsAuto {
		tag = "自动组"
		if n.ResolvedTo != "" {
			tag += " · " + n.ResolvedTo
		}
	} else if canTestNode(n) {
		delay := "未检测"
		switch {
		case n.DelayMs > 0:
			delay = fmt.Sprintf("%d ms", n.DelayMs)
		case !n.Untested:
			delay = "超时"
		}
		tag += "    " + delay
		if p.speed.Running && p.speed.CurrentNode == n.Name {
			tag += "    测速中"
		} else if n.SpeedTested {
			if n.SpeedError != "" {
				tag += "    测速失败"
			} else {
				tag += fmt.Sprintf("    %.2f MB/s", n.SpeedMBps)
			}
		}
	}
	tone, action := Ink, "使用"
	if n.Selected {
		tone, action = Accent, "已选"
	}
	var buttons []W
	if canTestNode(n) {
		buttons = append(buttons, u.Button(id+".test", "测延迟", "quiet", nodeAction(ready, func() { p.testDelay(u, n.Name) })),
			u.Button(id+".speed", "测网速", "quiet", nodeAction(!p.busySpeed(u), func() { p.startSpeed(u, []string{n.Name}) })))
	}
	buttons = append(buttons, u.Button(id+".use", action, nodeKind(n.Selected), nodeAction(ready && !n.Selected, func() { p.selectNode(u, n.Name) })))
	return u.Card(Between(Column(u.Line(n.Name, 15, tone), u.Line(tag, 13, Muted)), Row(buttons...)))
}
