//go:build gio && !webonly

package nativeui

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gioui.org/widget"

	"proxy-box/internal/configstore"
)

type subscriptionData struct {
	Subscriptions     []configstore.Subscription
	Protected, Locked bool
}

type subsPage struct {
	data    subscriptionData
	list    widget.List
	form    *subForm
	ticks   int
	problem string
}

type subForm struct {
	scroll                                 widget.List
	action, problem                        string
	sub                                    configstore.Subscription
	name, address, filter, agent, interval widget.Editor
	password, again                        widget.Editor
}

func (p *subsPage) enter(u *Window) {
	p.ticks = 0
	p.load(u)
}

func (p *subsPage) leave(u *Window) {
	u.Cancel("subs.list")
	u.Cancel("subs.copy")
	// Drop editor undo histories as well as visible passwords and URLs.
	p.form = nil
	p.data = subscriptionData{}
}

func (p *subsPage) tick(u *Window) {
	p.ticks++
	if p.ticks%30 == 0 && p.form == nil && !p.busy(u) {
		p.load(u)
	}
}

func (p *subsPage) busy(u *Window) bool {
	return u.Busy("subs.write") || u.Busy("subs.update") || u.Busy("subs.copy")
}

func (p *subsPage) load(u *Window) {
	if u.Page != "subs" {
		return
	}
	var data subscriptionData
	u.Cancel("subs.list")
	u.Do("subs.list", "GET", "/api/subs", nil, &data, func(err error) {
		if err != nil {
			p.problem = err.Error()
			return
		}
		p.data, p.problem = data, ""
	})
}

func (p *subsPage) update(u *Window, id string, created bool) {
	var summary struct{ Results []struct{ OK bool } }
	u.Cancel("subs.list")
	u.Do("subs.update", "POST", "/api/subs/update", map[string]string{"id": id}, &summary, func(err error) {
		switch {
		case err != nil:
			message := err.Error()
			if created {
				message = "订阅已添加，更新失败 · " + message
			}
			u.Notify(message, true)
		case id == "":
			count := 0
			for _, item := range summary.Results {
				if item.OK {
					count++
				}
			}
			u.Notify(fmt.Sprintf("已更新 %d 个订阅，失败 %d 个", count, len(summary.Results)-count), count != len(summary.Results))
		case created:
			u.Notify("已添加并更新订阅", false)
		default:
			u.Notify("订阅已更新", false)
		}
		p.load(u)
	})
}

func (p *subsPage) change(u *Window, method string, body map[string]any, message string) {
	u.Cancel("subs.list")
	u.Do("subs.write", method, "/api/subs", body, nil, func(err error) {
		if err != nil {
			u.Notify(err.Error(), true)
		} else {
			u.Notify(message, false)
		}
		p.load(u)
	})
}

func (p *subsPage) edit(s configstore.Subscription) {
	f := &subForm{action: "edit", sub: s}
	for _, ed := range []*widget.Editor{&f.name, &f.address, &f.filter, &f.agent, &f.interval} {
		ed.SingleLine = true
	}
	f.interval.Filter = "0123456789"
	f.name.SetText(s.Name)
	f.address.SetText(s.URL)
	f.filter.SetText(s.Filter)
	f.agent.SetText(s.UserAgent)
	if s.UpdateIntervalMin > 0 {
		f.interval.SetText(strconv.Itoa(s.UpdateIntervalMin))
	}
	p.form = f
}

// Protected listings redact the address and user agent. Omitting unchanged
// fields lets the API preserve those values without exposing the originals.
func (f *subForm) payload(protected bool) (map[string]any, error) {
	old := f.sub
	create := old.ID == ""
	raw := strings.TrimSpace(f.address.Text())
	name := strings.TrimSpace(f.name.Text())
	agent := strings.TrimSpace(f.agent.Text())
	if create || !protected || raw != "" {
		link, err := url.Parse(raw)
		if err != nil || link.Hostname() == "" || (link.Scheme != "https" && link.Scheme != "http") {
			return nil, errors.New("请输入有效的 HTTP 或 HTTPS 订阅链接")
		}
		if create && name == "" {
			name = link.Hostname()
		}
	}
	if name == "" {
		return nil, errors.New("请填写订阅名称")
	}
	interval := strings.TrimSpace(f.interval.Text())
	if interval == "" {
		interval = "0"
	}
	minutes, err := strconv.Atoi(interval)
	if err != nil || minutes < 0 || minutes > int((1<<63-1)/time.Minute) {
		return nil, errors.New("更新间隔应为非负整数，0 表示手动更新")
	}
	body := map[string]any{}
	if create {
		body["enabled"] = true
	} else {
		body["id"] = old.ID
	}
	if create || name != old.Name {
		body["name"] = name
	}
	if create || (raw != old.URL && (!protected || raw != "")) {
		body["url"] = raw
	}
	if create || (agent != old.UserAgent && (!protected || agent != "")) {
		body["userAgent"] = agent
	}
	if create || f.filter.Text() != old.Filter {
		body["filter"] = f.filter.Text()
	}
	if create || minutes != old.UpdateIntervalMin {
		body["updateIntervalMin"] = minutes
	}
	return body, nil
}

func (p *subsPage) save(u *Window, f *subForm) {
	body, err := f.payload(p.data.Protected)
	if err != nil {
		f.problem = err.Error()
		return
	}
	method := "POST"
	if f.sub.ID != "" {
		method = "PUT"
		if len(body) == 1 {
			p.form = nil
			return
		}
	}
	f.problem = ""
	var res struct{ Subscription configstore.Subscription }
	u.Do("subs.write", method, "/api/subs", body, &res, func(err error) {
		if err != nil {
			if p.form == f {
				f.problem = err.Error()
			} else {
				u.Notify(err.Error(), true)
			}
			return
		}
		if p.form == f {
			p.form = nil
		}
		if method == "POST" && res.Subscription.ID != "" {
			p.update(u, res.Subscription.ID, true)
			return
		}
		u.Notify("订阅已保存", false)
		p.load(u)
	})
}

func (p *subsPage) password(action string, sub configstore.Subscription) {
	f := &subForm{action: action, sub: sub}
	for _, ed := range []*widget.Editor{&f.password, &f.again} {
		ed.SingleLine = true
		ed.Mask = '•'
	}
	p.form = f
}

func (f *subForm) checkPassword() error {
	pw := f.password.Text()
	switch {
	case pw == "":
		return errors.New("请输入订阅保护密码")
	case f.action == "enable" && utf8.RuneCountInString(strings.TrimSpace(pw)) < 10:
		return errors.New("密码至少需要 10 个字符")
	case f.action == "enable" && pw != f.again.Text():
		return errors.New("两次输入的密码不一致")
	}
	return nil
}

func (p *subsPage) protect(u *Window, f *subForm) {
	if err := f.checkPassword(); err != nil {
		f.problem = err.Error()
		return
	}
	f.problem = ""
	key := "subs.write"
	if f.action == "copy" {
		key = "subs.copy"
	}
	body := map[string]string{"action": f.action, "password": f.password.Text(), "id": f.sub.ID}
	var res struct{ URL, Warning string }
	u.Do(key, "POST", "/api/subs/protection", body, &res, func(err error) {
		if err != nil {
			if p.form == f {
				f.problem = err.Error()
			} else if f.action != "copy" {
				u.Notify(err.Error(), true)
			}
			return
		}
		if f.action == "copy" {
			if p.form == f && u.Page == "subs" {
				if res.URL == "" {
					f.problem = "未获取到订阅链接"
					return
				}
				u.Copy(res.URL)
				p.form = nil
			}
			return
		}
		if p.form == f {
			p.form = nil
		}
		// A change of protection invalidates the previous listing, which may
		// still contain plaintext addresses or a now obsolete lock state.
		p.data = subscriptionData{Protected: f.action != "disable"}
		if res.Warning != "" {
			u.Notify(res.Warning, true)
		} else {
			u.Notify(map[string]string{"enable": "已开启订阅保护", "disable": "已关闭订阅保护", "unlock": "订阅已解锁"}[f.action], false)
		}
		p.load(u)
		u.Refresh()
	})
}

func (p *subsPage) layout(u *Window, gtx C) D {
	if p.form != nil {
		return p.formLayout(u, p.form)(gtx)
	}
	ready := !p.busy(u) && !u.Busy("subs.list")
	if p.data.Locked {
		return u.Card(u.Bold("订阅已锁定", 18, Ink),
			u.Text("输入保护密码即可解锁订阅和节点缓存。", 14, Muted),
			Row(u.Button("subs.unlock", "解锁订阅", "primary", nodeAction(ready, func() { p.password("unlock", configstore.Subscription{}) }))))(gtx)
	}
	total, enabled := 0, 0
	for _, s := range p.data.Subscriptions {
		if s.Enabled {
			enabled++
			total += s.NodeCount
		}
	}
	status := fmt.Sprintf("%d 个订阅已启用 · %d 个节点", enabled, total)
	if u.Busy("subs.update") {
		status = "订阅更新中…"
	} else if u.Busy("subs.list") {
		status = "正在读取订阅…"
	} else if p.busy(u) {
		status = "正在保存…"
	}
	protection, action := "开启保护", "enable"
	if p.data.Protected {
		protection, action = "关闭保护", "disable"
	}
	header := Between(u.Line(status, 14, Muted), Row(
		u.Button("subs.protect", protection, "quiet", nodeAction(ready, func() { p.password(action, configstore.Subscription{}) })),
		u.Button("subs.all", "全部更新", "normal", nodeAction(ready && enabled > 0, func() { p.update(u, "", false) })),
		u.Button("subs.add", "添加订阅", "primary", nodeAction(ready, func() { p.edit(configstore.Subscription{}) }))))
	content := u.List(&p.list, len(p.data.Subscriptions), func(i int) W { return p.subRow(u, p.data.Subscriptions[i], ready) })
	if p.problem != "" {
		content = u.Card(u.Text(p.problem, 14, Red), Row(u.Button("subs.retry", "重新读取", "normal", func() { p.load(u) })))
	} else if len(p.data.Subscriptions) == 0 && ready {
		content = u.Card(u.Bold("添加第一个订阅", 18, Ink), u.Text("粘贴订阅链接即可导入节点，支持 Clash YAML、Base64 和明文 URI。", 14, Muted))
	}
	return Body(header, content)(gtx)
}

func subSummary(s configstore.Subscription) string {
	when := "尚未更新"
	if !s.UpdatedAt.IsZero() {
		when = s.UpdatedAt.Local().Format("01-02 15:04") + " 更新"
	}
	schedule := "手动更新"
	if s.UpdateIntervalMin > 0 {
		schedule = fmt.Sprintf("每 %d 分钟", s.UpdateIntervalMin)
	}
	return fmt.Sprintf("%d 个节点    %s    %s", s.NodeCount, when, schedule)
}

func subQuota(usage *configstore.SubUsage) string {
	if usage == nil {
		return ""
	}
	var info []string
	if usage.Total > 0 {
		const gb = 1 << 30
		info = append(info, fmt.Sprintf("已用 %.2f / %.2f GB", float64(usage.Upload+usage.Download)/gb, float64(usage.Total)/gb))
	}
	if usage.Expire > 0 {
		info = append(info, time.Unix(usage.Expire, 0).Local().Format("2006-01-02")+" 到期")
	}
	return strings.Join(info, "    ")
}

func (p *subsPage) subRow(u *Window, s configstore.Subscription, ready bool) W {
	id := "subs." + s.ID
	var toggle func(bool)
	if ready {
		toggle = func(on bool) { p.change(u, "PUT", map[string]any{"id": s.ID, "enabled": on}, "订阅状态已更新") }
	}
	state := "已停用"
	if s.Enabled {
		state = "已启用"
	}
	fields := []W{Between(u.Line(s.Name, 17, Ink), u.Toggle(id+".toggle", state, s.Enabled, toggle)), u.Line(subSummary(s), 13, Muted)}
	if quota := subQuota(s.Usage); quota != "" {
		fields = append(fields, u.Line(quota, 13, Muted))
	}
	if s.LastError != "" {
		fields = append(fields, u.Text(s.LastError, 13, Red))
	}
	fields = append(fields, Row(
		u.Button(id+".update", "更新", "normal", nodeAction(ready, func() { p.update(u, s.ID, false) })),
		u.Button(id+".edit", "编辑", "normal", nodeAction(ready, func() { p.edit(s) })),
		u.Button(id+".copy", "复制链接", "quiet", nodeAction(ready, func() {
			if p.data.Protected {
				p.password("copy", s)
			} else if s.URL != "" {
				u.Copy(s.URL)
			}
		})),
		u.Button(id+".delete", "删除", "danger", nodeAction(ready, func() {
			u.Confirm("删除订阅", fmt.Sprintf("将删除「%s」和它的 %d 个节点，无法撤销。", s.Name, s.NodeCount), func() {
				p.change(u, "DELETE", map[string]any{"id": s.ID}, "订阅已删除")
			})
		}))))
	return u.Card(fields...)
}

func (p *subsPage) formLayout(u *Window, f *subForm) W {
	ready := !p.busy(u)
	titles := map[string]string{"edit": "添加订阅", "copy": "验证密码并复制链接", "disable": "关闭订阅保护", "enable": "开启订阅保护", "unlock": "解锁订阅"}
	title, submit := titles[f.action], "确认"
	var fields []W
	if f.action == "edit" {
		submit = "添加并更新"
		address, agent := "https://…", "留空使用默认标识"
		if f.sub.ID != "" {
			title, submit = "编辑订阅", "保存"
			if p.data.Protected {
				address, agent = "已加密，留空保留原链接", "留空保留原标识"
			}
		}
		fields = append(fields,
			Column(u.Line("订阅链接", 13, Muted), u.Input(&f.address, address)),
			Split(Column(u.Line("名称", 13, Muted), u.Input(&f.name, "默认使用订阅域名")), Column(u.Line("更新间隔（分钟）", 13, Muted), u.Input(&f.interval, "0 表示手动更新"))),
			Split(Column(u.Line("节点过滤", 13, Muted), u.Input(&f.filter, "可选，支持正则表达式")), Column(u.Line("请求标识（User-Agent）", 13, Muted), u.Input(&f.agent, agent))))
	} else {
		switch f.action {
		case "enable":
			fields = append(fields, u.Text("密码至少 10 个字符。退出后自动锁定，忘记密码将无法恢复加密内容。", 14, Amber))
		case "disable":
			fields = append(fields, u.Text("关闭后，订阅链接和本地节点缓存将不再加密。", 14, Amber))
		case "copy":
			fields = append(fields, u.Line("复制「"+f.sub.Name+"」的原始订阅链接", 14, Muted))
		}
		fields = append(fields, u.Input(&f.password, "订阅保护密码"))
		if f.action == "enable" {
			fields = append(fields, u.Input(&f.again, "再次输入密码"))
		}
	}
	if f.problem != "" {
		fields = append(fields, u.Text(f.problem, 14, Red))
	}
	if !ready {
		submit = "处理中…"
	}
	fields = append(fields, Row(u.Button("subs.save", submit, "primary", nodeAction(ready, func() {
		if f.action == "edit" {
			p.save(u, f)
		} else {
			p.protect(u, f)
		}
	})), u.Button("subs.cancel", "取消", "normal", nodeAction(ready, func() { p.form = nil }))))
	return u.Scroll(&f.scroll, u.Card(u.Bold(title, 18, Ink), Column(fields...)))
}
