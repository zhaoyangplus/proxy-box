//go:build gio && !webonly

package nativeui

import (
	"time"

	"gioui.org/layout"
)

type routingTun struct {
	OK, Enabled, Active, ActiveKnown                      bool
	ServiceInstalled, ServiceRunning, ServiceKnown, Ready bool
	Stack, Mode, Message                                  string
}

func (p *routingPage) readTun(u *Window) {
	if u.Busy("rules.tunChange") {
		return
	}
	p.tunRead = time.Now()
	var state routingTun
	u.Do("rules.tun", "GET", "/api/tun/status", nil, &state, func(err error) {
		if err != nil {
			p.tun = routingTun{Message: "无法核实 TUN 状态。" + err.Error()}
			return
		}
		p.tun = state
	})
}
func (t routingTun) status() string {
	if t.Message == "" {
		return "正在检测 TUN…"
	}
	return t.Message
}
func (t routingTun) service() string {
	switch {
	case !t.OK && t.Message == "":
		return ""
	case !t.OK:
		return "请刷新状态后重试"
	case t.Mode == "setcap" && t.Ready:
		return "网络权限已授予"
	case t.Mode == "setcap":
		return "需要授予网络权限"
	case !t.ServiceKnown:
		return "系统服务状态待核实"
	case t.Ready:
		return "系统服务运行中"
	case t.ServiceInstalled && !t.ServiceRunning:
		return "服务已安装，尚未运行"
	case t.ServiceInstalled:
		return "无法连接系统服务"
	default:
		return "尚未安装系统服务"
	}
}
func (p *routingPage) tunBanner(u *Window) W {
	t := p.tun
	tone := Muted
	if t.Active {
		tone = Green
	} else if t.Enabled || t.OK && !t.ActiveKnown {
		tone = Amber
	}
	return u.Card(Between(Row(u.Line(t.status(), 14, tone), u.Line(t.service(), 13, Muted)),
		u.Button("rules.tunOptions", "TUN 设置", "normal", func() { p.screen = "tun"; p.tunList.Position = layout.Position{}; p.readTun(u) })))
}

func (p *routingPage) changeTun(u *Window, action, stack string, enable bool) {
	title, message, path := "更改 TUN？", "更改 TUN 会重启正在运行的内核，现有连接可能中断。", "/api/tun/set"
	body := map[string]any{"enabled": enable, "stack": stack}
	switch action {
	case "install":
		title, message, path = "授权 TUN 服务？", "系统可能要求管理员授权。授权后仍需单独开启 TUN。", "/api/tun/service/install"
		body = nil
	case "uninstall":
		title, message, path = "移除 TUN 服务？", "移除授权会关闭 TUN。正在使用 TUN 的连接可能中断。", "/api/tun/service/uninstall"
		body = nil
	case "enable":
		if enable {
			title = "开启 TUN？"
			message = "虚拟网卡将接管路由范围内的流量。" + message
		} else {
			title = "关闭 TUN？"
		}
	}
	u.Confirm(title, message, func() {
		u.Cancel("rules.tun")
		var next routingTun
		u.Do("rules.tunChange", "POST", path, body, &next, func(err error) {
			u.Refresh()
			if err != nil {
				u.Notify(err.Error(), true)
				p.readTun(u)
				return
			}
			p.tun = next
			p.tunRead = time.Now()
			u.Notify("TUN 设置已更新", false)
		})
	})
}

func (p *routingPage) tunLayout(u *Window) W {
	t := p.tun
	free := !u.Busy("rules.tunChange") && !u.Busy("rules.tun")
	canSet := free && t.OK && (t.Ready || t.Enabled)
	header := Between(u.Bold("TUN 设置", 18, Ink), Row(u.Button("rules.tunRefresh", "刷新", "normal", routeAllowed(free, func() { p.readTun(u) })),
		u.Button("rules.tunBack", "返回规则", "normal", func() { p.screen = "" })))
	var controls []W
	if !t.Ready {
		label := "安装服务"
		if t.ServiceInstalled {
			label = "修复服务"
		} else if t.Mode == "setcap" {
			label = "授予权限"
		}
		controls = append(controls, u.Button("rules.tunInstall", label, "primary", routeAllowed(free && t.OK, func() { p.changeTun(u, "install", "", false) })))
	}
	if t.ServiceInstalled || t.Mode == "setcap" && t.Ready {
		controls = append(controls, u.Button("rules.tunRemove", "移除授权", "danger", routeAllowed(free, func() { p.changeTun(u, "uninstall", "", false) })))
	}
	enable := func(v bool) { p.changeTun(u, "enable", t.Stack, v) }
	if !canSet {
		enable = nil
	}
	var stacks []W
	for _, value := range []string{"mixed", "system", "gvisor"} {
		stacks = append(stacks, u.Button("rules.stack."+value, value, routeStyle(t.Stack == value),
			routeAllowed(free && t.OK && (!t.Enabled || t.Ready), func() {
				if value != t.Stack {
					p.changeTun(u, "stack", value, t.Enabled)
				}
			})))
	}
	msg := "开启后，不使用系统代理的应用也能按路由规则选择出口。修改设置可能中断现有连接。"
	if u.Busy("rules.tunChange") {
		msg = "正在应用更改，请留意系统授权提示。"
	}
	return Body(header, u.Scroll(&p.tunList,
		u.Card(Between(u.Text(t.status(), 16, Ink), u.Toggle("rules.tunEnabled", "启用 TUN", t.Enabled, enable)), u.Text(msg, 13, Muted)),
		u.Card(Between(u.Text(t.service(), 15, Ink), Row(controls...)), u.Text("首次使用需要系统授权。移除授权也会关闭 TUN。", 13, Muted)),
		u.Card(Between(u.Bold("协议栈", 15, Ink), Row(stacks...)), u.Text("默认使用 mixed。切换协议栈会重启正在运行的内核。", 13, Muted))))
}
