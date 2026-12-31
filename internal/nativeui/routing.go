//go:build gio && !webonly

package nativeui

import (
	"fmt"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/widget"

	"proxy-box/internal/clashscript"
	"proxy-box/internal/configstore"
)

type routingApp struct {
	configstore.AppRouteRule
	ExePath      string
	Running      bool
	ProcessCount int
}

type routingTarget struct {
	Node, Provider, Subscription, Type string
	DelayMs                            int
}
type routingChain struct {
	clashscript.Chain
	Issue string
}

type routingPage struct {
	screen                              string
	sitesOnly, configured               bool
	apps                                []routingApp
	sites                               []clashscript.SiteRoute
	chains                              []routingChain
	targets                             []routingTarget
	tun                                 routingTun
	tunRead                             time.Time
	query                               widget.Editor
	list, formList, choiceList, tunList widget.List
	filtered                            []int
	lastQuery, lastChoice               string
	warning, siteError, targetError     string
	draft                               routeDraft
	address, choice                     widget.Editor
	preview                             previewForm
}

func routeStyle(active bool) string {
	if active {
		return "selected"
	}
	return "normal"
}
func routeAllowed(on bool, fn func()) func() {
	if on {
		return fn
	}
	return nil
}

func (p *routingPage) enter(u *Window) {
	p.query.SingleLine, p.address.SingleLine, p.choice.SingleLine = true, true, true
	p.load(u)
	if p.screen == "choices" && p.draft.policy == "node" {
		p.loadTargets(u)
	}
}
func (p *routingPage) leave(u *Window) {
	for _, key := range []string{"rules.apps", "rules.sites", "rules.tun", "rules.targets", "rules.chains", "rules.browse", "rules.preview"} {
		u.Cancel(key)
	}
	p.targets = nil
}
func (p *routingPage) tick(u *Window) {
	if time.Since(p.tunRead) > 15*time.Second && !u.Busy("rules.tunChange") {
		p.readTun(u)
	}
}
func (p *routingPage) load(u *Window) {
	p.readApps(u)
	p.readSites(u)
	p.readTun(u)
	p.readChains(u)
}
func (p *routingPage) readApps(u *Window) {
	var out struct {
		Apps           []routingApp
		ScanIncomplete bool
	}
	u.Cancel("rules.apps")
	u.Do("rules.apps", "GET", "/api/apps/discover", nil, &out, func(err error) {
		p.warning = ""
		if err != nil {
			p.warning = "无法读取应用列表。" + err.Error()
			return
		}
		if out.ScanIncomplete {
			p.warning = "部分进程无法读取，列表可能不完整。"
		}
		p.apps = out.Apps
		p.filtered = nil
	})
}
func (p *routingPage) readSites(u *Window) {
	var out struct{ Sites []clashscript.SiteRoute }
	u.Cancel("rules.sites")
	u.Do("rules.sites", "GET", "/api/routes/sites", nil, &out, func(err error) {
		p.siteError = ""
		if err != nil {
			p.siteError = "无法读取网站规则。" + err.Error()
			return
		}
		p.sites = out.Sites
		p.filtered = nil
	})
}
func (p *routingPage) readChains(u *Window) {
	var out struct{ Chains []routingChain }
	u.Do("rules.chains", "GET", "/api/chains", nil, &out, func(err error) {
		if err != nil {
			if p.screen == "choices" && p.draft.policy == "chain" {
				p.targetError = err.Error()
			}
			return
		}
		p.chains = out.Chains
		p.filtered = nil
		if p.draft.policy == "chain" {
			p.targetError = ""
		}
	})
}
func (p *routingPage) loadTargets(u *Window) {
	var out struct{ Targets []routingTarget }
	p.targetError = ""
	u.Do("rules.targets", "GET", "/api/routes/targets", nil, &out, func(err error) {
		if err != nil {
			p.targetError = err.Error()
			return
		}
		p.targets = out.Targets
		p.lastChoice = ""
		p.draft.options = nil
	})
}
func (p *routingPage) showSites(sites bool) {
	p.sitesOnly = sites
	p.filtered = nil
	p.query.SetText("")
	p.list.Position = layout.Position{}
}

func (p *routingPage) policyLabel(policy, node, chainID string) string {
	switch policy {
	case "direct":
		return "直连"
	case "proxy":
		return "日常代理"
	case "dedicated":
		return "专属通道"
	case "node":
		return "指定节点 · " + node
	case "chain":
		for _, c := range p.chains {
			if c.ID == chainID {
				if c.Issue != "" {
					return "链路异常 · " + c.Name
				}
				return "链式代理 · " + c.Name
			}
		}
		return "链路 · " + chainID
	}
	return "默认"
}
func routeContains(q string, values ...string) bool {
	if q == "" {
		return true
	}
	for _, v := range values {
		if strings.Contains(strings.ToLower(v), q) {
			return true
		}
	}
	return false
}
func (p *routingPage) filterRows() {
	q := strings.ToLower(strings.TrimSpace(p.query.Text()))
	if q == p.lastQuery && p.filtered != nil {
		return
	}
	if q != p.lastQuery {
		p.list.Position = layout.Position{}
	}
	p.lastQuery = q
	p.filtered = make([]int, 0)
	if p.sitesOnly {
		for i, s := range p.sites {
			if routeContains(q, s.Domain, p.policyLabel(s.Policy, s.Node, s.ChainID)) {
				p.filtered = append(p.filtered, i)
			}
		}
		return
	}
	for i, a := range p.apps {
		if p.configured && !a.saved() {
			continue
		}
		if routeContains(q, a.Name, a.ExeName, a.AppRoot, a.ExePath, p.policyLabel(a.Policy, a.Node, a.ChainID)) {
			p.filtered = append(p.filtered, i)
		}
	}
}
func (a routingApp) saved() bool { return a.Policy != "" && a.Policy != "default" }
func (a routingApp) title() string {
	if a.Name != "" {
		return a.Name
	}
	return a.ExeName
}
func (a routingApp) process() string {
	if a.ExePath != "" {
		return a.ExePath
	}
	return a.ExeName
}
func (p *routingPage) layout(u *Window, gtx C) D {
	switch p.screen {
	case "preview":
		return p.preview.layout(u, p)(gtx)
	case "edit":
		return p.editorLayout(u)(gtx)
	case "choices":
		return p.choicesLayout(u)(gtx)
	case "tun":
		return p.tunLayout(u)(gtx)
	}
	p.filterRows()
	add, placeholder, note := "添加应用", "搜索应用、进程、安装目录或策略", "应用规则优先于网站规则，修改后对新连接生效。"
	warn, key := p.warning, "rules.apps"
	if p.sitesOnly {
		add, placeholder, note = "添加网站", "搜索网站域名、节点或策略", "具体子域名优先，同一域名精确规则优先。"
		warn, key = p.siteError, "rules.sites"
	}
	if u.Core.Running && u.Core.Mode != "rule" {
		note = "当前模式未启用自定义规则，请在总览切换到规则分流。"
	}
	if !u.Core.Running {
		note = "内核已停止，保存的分流规则在启动并使用规则模式后生效。"
	}
	tabs := Row(u.Button("rules.appsTab", "应用规则", routeStyle(!p.sitesOnly), func() { p.showSites(false) }),
		u.Button("rules.sitesTab", "网站规则", routeStyle(p.sitesOnly), func() { p.showSites(true) }))
	free := !u.Busy("rules.save")
	actions := Row(u.Button("rules.preview", "模拟分流", "normal", func() { u.Preview("", "", u.Channel) }),
		u.Button("rules.refresh", "刷新", "normal", routeAllowed(free && !u.Busy(key), func() { p.load(u) })),
		u.Button("rules.add", add, "primary", routeAllowed(free, func() {
			if p.sitesOnly {
				p.editSite("")
			} else {
				p.editApp(routingApp{})
			}
		})))
	var filter W
	if !p.sitesOnly {
		filter = u.Toggle("rules.configured", "仅已配置", p.configured, func(v bool) { p.configured = v; p.filtered = nil; p.list.Position = layout.Position{} })
	}
	search := Between(u.Input(&p.query, placeholder), Row(filter, u.Line(fmt.Sprintf("%d 项", len(p.filtered)), 13, Muted)))
	tone := Muted
	if warn != "" {
		note = warn
		tone = Amber
	}
	header := Column(Between(tabs, actions), p.tunBanner(u), search, u.Line(note, 12, tone))
	list := u.List(&p.list, len(p.filtered), func(i int) W {
		ix := p.filtered[i]
		if p.sitesOnly {
			return p.siteRow(u, p.sites[ix])
		}
		return p.appRow(u, p.apps[ix])
	})
	if len(p.filtered) == 0 {
		message := "没有匹配的结果，请调整筛选条件。"
		if p.lastQuery == "" {
			if p.sitesOnly {
				message = "还没有网站规则。点击「添加网站」指定域名的出口。"
			} else if p.configured {
				message = "还没有应用规则。关闭「仅已配置」可从运行中的应用选择。"
			} else {
				message = "未找到可分流的应用，可手动添加可执行文件。"
			}
		}
		if u.Busy(key) {
			message = "正在读取规则…"
		}
		list = u.Text(message, 14, Muted)
	}
	return Body(header, list)(gtx)
}
func (p *routingPage) appRow(u *Window, a routingApp) W {
	key := "rules.app." + a.ID
	scope := "进程 · " + a.ExeName
	if a.MatchMode == "dir" && a.AppRoot != "" {
		scope = "目录 · " + a.AppRoot
	}
	label := p.policyLabel(a.Policy, a.Node, a.ChainID)
	tone := Muted
	if a.saved() {
		tone = Accent
		if !a.Enabled {
			label = "已停用 · " + label
			tone = Muted
		}
	}
	name := a.title()
	if a.Running {
		name += fmt.Sprintf("   ·   %d 个进程", a.ProcessCount)
	}
	left := Column(Between(u.Line(name, 15, Ink), u.Line(label, 13, tone)), u.Line(scope, 12, Muted))
	right := Row(u.Button(key+".test", "模拟", "quiet", func() { u.Preview("", a.process(), u.Channel) }),
		u.Button(key+".edit", "设置", "normal", routeAllowed(!u.Busy("rules.save"), func() { p.editApp(a) })))
	return u.Card(Between(left, right))
}

func (p *routingPage) siteRow(u *Window, s clashscript.SiteRoute) W {
	key := "rules.site." + s.Domain + "." + s.MatchMode
	scope := "仅此域名"
	if s.MatchMode == "suffix" {
		scope = "包含子域名"
	}
	label := p.policyLabel(s.Policy, s.Node, s.ChainID)
	toggle := func(on bool) { s.Enabled = on; p.save(u, true, s, false, false) }
	edit := func() { p.beginSite(s, true) }
	if u.Busy("rules.save") {
		toggle = nil
		edit = nil
	}
	return u.Card(Between(Column(u.Line(s.Domain, 15, Ink), u.Line(scope+"   ·   "+label, 13, Muted)),
		Row(u.Button(key+".test", "模拟", "quiet", func() { u.Preview(s.Domain, "", u.Channel) }),
			u.Button(key+".edit", "编辑", "normal", edit), u.Toggle(key+".enabled", "启用", s.Enabled, toggle))))
}
