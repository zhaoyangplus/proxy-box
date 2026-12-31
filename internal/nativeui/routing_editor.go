//go:build gio && !webonly

package nativeui

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"gioui.org/layout"
	"proxy-box/internal/appdiscover"
	"proxy-box/internal/clashscript"
	"proxy-box/internal/configstore"
)

type routeDraft struct {
	site, existing, enabled bool
	app                     routingApp
	domain, match, policy   string
	node, provider, chainID string
	options                 []int
}

func (p *routingPage) editSite(host string) {
	p.showSites(true)
	if normalized, err := clashscript.Domain(host); err == nil {
		host = normalized
		for _, s := range p.sites {
			if s.Domain == host && s.MatchMode == "exact" {
				p.beginSite(s, true)
				return
			}
		}
	}
	p.beginSite(clashscript.SiteRoute{Domain: host, MatchMode: "exact", Policy: "dedicated", Enabled: true}, false)
}
func (p *routingPage) beginSite(s clashscript.SiteRoute, existing bool) {
	p.screen = "edit"
	p.draft = routeDraft{site: true, existing: existing, enabled: s.Enabled, domain: s.Domain, match: s.MatchMode, policy: s.Policy, node: s.Node, provider: s.Provider, chainID: s.ChainID}
	p.address.SetText(s.Domain)
	p.formList.Position = layout.Position{}
}
func (p *routingPage) editApp(a routingApp) {
	p.screen = "edit"
	p.draft = routeDraft{app: a, existing: a.saved(), enabled: a.Enabled || !a.saved(), match: a.MatchMode, policy: a.Policy, node: a.Node, provider: a.Provider, chainID: a.ChainID}
	if !a.saved() {
		p.draft.policy = "dedicated"
	}
	if p.draft.match == "" {
		p.draft.match = "name"
	}
	p.address.SetText(a.process())
	p.formList.Position = layout.Position{}
}

func (p *routingPage) browse(u *Window) {
	var out struct {
		OK      bool
		App     routingApp
		Message string
	}
	u.Do("rules.browse", "POST", "/api/apps/browse", struct{}{}, &out, func(err error) {
		if err != nil {
			u.Notify(err.Error(), true)
			return
		}
		if !out.OK {
			if out.Message != "" {
				u.Notify(out.Message, false)
			}
			return
		}
		p.address.SetText(out.App.process())
		p.draft.match = out.App.MatchMode
	})
}

func (d routeDraft) payload(input string) (any, error) {
	node, provider, chainID := "", "", ""
	switch d.policy {
	case "node":
		if d.node == "" || d.provider == "" {
			return nil, errors.New("请先选择指定节点")
		}
		node, provider = d.node, d.provider
	case "chain":
		if d.chainID == "" {
			return nil, errors.New("请先选择代理链")
		}
		chainID = d.chainID
	case "dedicated", "proxy", "direct":
	default:
		return nil, errors.New("请选择分流策略")
	}
	if d.site {
		if d.existing {
			input = d.domain
		}
		site := clashscript.SiteRoute{Domain: input, MatchMode: d.match, Policy: d.policy, Node: node, Provider: provider, ChainID: chainID, Enabled: d.enabled}
		if err := site.Normalize(); err != nil {
			return nil, err
		}
		return site, nil
	}
	r := d.app.AppRouteRule
	if r.ID == "" {
		path := strings.TrimSpace(input)
		if path == "" || strings.ContainsAny(path, ",\r\n") || !filepath.IsAbs(path) && strings.ContainsAny(path, "/\\") {
			return nil, errors.New("请输入进程名或可执行文件的完整路径")
		}
		a, err := appdiscover.FromPath(runtime.GOOS, path)
		if err != nil {
			return nil, err
		}
		r.ID, r.Name, r.ExeName, r.AppRoot = a.ID, a.Name, a.ExeName, a.AppRoot
	}
	if d.match == "dir" && (!filepath.IsAbs(r.AppRoot) || clashscript.SharedAppRoot(r.AppRoot)) {
		return nil, errors.New("目录规则需要应用独立安装目录中的完整可执行文件路径")
	}
	if d.match == "name" && r.ExeName == "" {
		return nil, errors.New("缺少可匹配的进程名")
	}
	r.Enabled, r.MatchMode, r.Policy, r.Node, r.Provider, r.ChainID = d.enabled, d.match, d.policy, node, provider, chainID
	return r, nil
}

func (p *routingPage) save(u *Window, site bool, body any, remove, close bool) {
	method, path := "POST", "/api/apps/routes"
	if site {
		path = "/api/routes/sites"
	}
	if remove {
		method = "DELETE"
	}
	u.Do("rules.save", method, path, body, nil, func(err error) {
		if err != nil {
			u.Notify(err.Error(), true)
			return
		}
		if close {
			p.screen = ""
			p.draft = routeDraft{}
			p.targets = nil
		}
		if u.Page == "tools" {
			if site {
				p.readSites(u)
			} else {
				p.readApps(u)
			}
		}
		if remove {
			u.Notify("规则已删除", false)
		} else {
			u.Notify("规则已保存，对新连接生效", false)
		}
		u.Refresh()
	})
}
func (p *routingPage) submitRule(u *Window) {
	d := p.draft
	data, err := d.payload(p.address.Text())
	if err != nil {
		u.Notify(err.Error(), true)
		return
	}
	if !d.existing {
		if s, ok := data.(clashscript.SiteRoute); ok {
			for _, old := range p.sites {
				if old.Domain == s.Domain && old.MatchMode == s.MatchMode {
					u.Confirm("替换网站规则？", s.Domain+" 已有相同范围的规则，将更新为新策略。", func() { p.save(u, true, s, false, true) })
					return
				}
			}
		}
	}
	p.save(u, d.site, data, false, true)
}
func (p *routingPage) removeRule(u *Window) {
	d := p.draft
	name := d.app.title()
	var body any = configstore.AppRouteRule{ID: d.app.ID}
	if d.site {
		name = d.domain
		body = clashscript.SiteRoute{Domain: d.domain, MatchMode: d.match}
	}
	u.Confirm("删除分流规则？", name+" 将恢复默认分流。", func() { p.save(u, d.site, body, true, true) })
}
func (p *routingPage) openChoices(u *Window) {
	p.screen = "choices"
	p.choice.SetText("")
	p.choiceList.Position = layout.Position{}
	p.draft.options = nil
	p.targetError = ""
	if p.draft.policy == "node" {
		p.loadTargets(u)
	} else {
		p.readChains(u)
	}
}
func (p *routingPage) choicesLayout(u *Window) W {
	d := &p.draft
	nodes := d.policy == "node"
	title, loading := "选择代理链", u.Busy("rules.chains")
	if nodes {
		title = "选择节点"
		loading = u.Busy("rules.targets")
	}
	header := Between(u.Bold(title, 18, Ink), u.Button("rules.return", "返回编辑", "normal", func() { p.screen = "edit"; u.Cancel("rules.targets") }))
	var list W
	if nodes {
		q := strings.ToLower(strings.TrimSpace(p.choice.Text()))
		if p.lastChoice != q || d.options == nil {
			p.choiceList.Position = layout.Position{}
			p.lastChoice = q
			d.options = make([]int, 0)
			for i, n := range p.targets {
				if routeContains(q, n.Node, n.Subscription, n.Type) {
					d.options = append(d.options, i)
				}
			}
		}
		header = Column(header, u.Input(&p.choice, "搜索节点、协议或订阅"))
		if len(d.options) > 0 {
			list = u.List(&p.choiceList, len(d.options), func(i int) W {
				n := p.targets[d.options[i]]
				meta := n.Subscription + "  ·  " + n.Type
				if n.DelayMs > 0 {
					meta += fmt.Sprintf("  ·  %d ms", n.DelayMs)
				}
				return u.Card(Between(Column(u.Line(n.Node, 15, Ink), u.Line(meta, 12, Muted)),
					u.Button("rules.choose."+n.Provider+"."+n.Node, "选择", routeStyle(n.Node == d.node && n.Provider == d.provider), func() {
						d.node, d.provider = n.Node, n.Provider
						p.screen = "edit"
					})))
			})
		}
	} else if len(p.chains) > 0 {
		list = u.List(&p.choiceList, len(p.chains), func(i int) W {
			c := p.chains[i]
			var names []string
			for _, hop := range c.Hops {
				names = append(names, hop.Node)
			}
			detail, tone := strings.Join(names, " → "), Muted
			if c.Issue != "" {
				detail, tone = c.Issue, Amber
			}
			return u.Card(Between(Column(u.Line(c.Name, 15, Ink), u.Line(detail, 12, tone)),
				u.Button("rules.chain."+c.ID, "选择", routeStyle(c.ID == d.chainID), routeAllowed(c.Issue == "", func() { d.chainID = c.ID; p.screen = "edit" }))))
		})
	}
	switch {
	case loading:
		list = u.Text("正在读取可用出口…", 14, Muted)
	case p.targetError != "":
		list = u.Text(p.targetError, 14, Red)
	case list == nil && nodes:
		list = u.Text("没有匹配的节点，请检查筛选条件、内核和订阅。", 14, Muted)
	case list == nil:
		list = u.Text("暂无代理链，请先在「代理节点」中创建。", 14, Muted)
	}
	return Body(header, list)
}
func (p *routingPage) editorLayout(u *Window) W {
	d := &p.draft
	free := !u.Busy("rules.save") && !u.Busy("rules.browse")
	title := "应用规则"
	if d.site {
		title = "网站规则"
	}
	if d.existing {
		title = "编辑" + title
	} else {
		title = "添加" + title
	}
	back := func() { p.screen = ""; p.targets = nil; p.draft = routeDraft{} }
	var del W
	if d.existing {
		del = u.Button("rules.remove", "删除规则", "danger", routeAllowed(free, func() { p.removeRule(u) }))
	}
	header := Between(u.Bold(title, 18, Ink), Row(del, u.Button("rules.cancel", "取消", "normal", routeAllowed(free, back)), u.Button("rules.commit", "保存规则", "primary", routeAllowed(free, func() { p.submitRule(u) }))))
	match := func(value, label string) W {
		return u.Button("rules.match."+value, label, routeStyle(d.match == value), func() { d.match = value })
	}
	var fields []W
	if d.site {
		if d.existing {
			scope := "仅此域名"
			if d.match == "suffix" {
				scope = "包含所有子域名"
			}
			fields = append(fields, u.Text(d.domain+"   ·   "+scope, 15, Ink))
		} else {
			fields = append(fields, u.Input(&p.address, "完整域名，例如 example.org"), Row(match("exact", "仅此域名"), match("suffix", "包含所有子域名")))
		}
	} else {
		if d.app.ID != "" {
			fields = append(fields, u.Bold(d.app.title(), 15, Ink), u.Text(d.app.process(), 13, Muted))
			if d.app.AppRoot != "" && d.app.AppRoot != "." {
				fields = append(fields, u.Text("安装目录  "+d.app.AppRoot, 13, Muted))
			}
		} else {
			fields = append(fields, Between(u.Input(&p.address, "进程名或可执行文件完整路径"), u.Button("rules.browse", "选择文件", "normal", routeAllowed(free, func() { p.browse(u) }))))
		}
		fields = append(fields, Row(match("name", "进程名"), match("dir", "安装目录")))
	}
	if d.existing {
		fields = append(fields, u.Toggle("rules.enabled", "启用规则", d.enabled, func(on bool) { d.enabled = on }))
	}
	var buttons []W
	for _, opt := range []struct{ value, label string }{{"proxy", "日常代理"}, {"dedicated", "专属通道"}, {"direct", "直连"}, {"node", "指定节点"}, {"chain", "链式代理"}} {
		buttons = append(buttons, u.Button("rules.policy."+opt.value, opt.label, routeStyle(d.policy == opt.value), func() {
			d.policy = opt.value
			if opt.value == "node" && d.node == "" || opt.value == "chain" && d.chainID == "" {
				p.openChoices(u)
			}
		}))
	}
	policy := []W{u.Bold("分流策略", 15, Ink), Row(buttons...)}
	if d.policy == "node" || d.policy == "chain" {
		policy = append(policy, Between(u.Text(p.policyLabel(d.policy, d.node, d.chainID), 14, Accent),
			u.Button("rules.pick", "选择出口", "normal", func() { p.openChoices(u) })),
			u.Text("若订阅停用、节点改名或链路缺失，匹配的连接将被阻止。", 13, Amber))
	}
	policy = append(policy, u.Text("规则分流模式下对新连接生效。应用规则优先于网站规则。", 13, Muted))
	return Body(header, u.Scroll(&p.formList, u.Card(fields...), u.Card(policy...)))
}
