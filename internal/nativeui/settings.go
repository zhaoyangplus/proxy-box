//go:build gio && !webonly

package nativeui

import (
	"runtime"
	"strconv"
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"

	"proxy-box/internal/configstore"
	"proxy-box/internal/mihomo"
	"proxy-box/internal/speedtest"
)

const (
	settingsGeneral = iota
	settingsSelection
	settingsPorts
	settingsAdvanced
)

type settingsPage struct {
	section          int
	list             widget.List
	loaded           bool
	problem, coreDir string
	saved, draft     settingsDraft
	fields           [len(prefFields)]widget.Editor
	numbers          [len(policyChannels)][len(policyFields)]widget.Editor
	savedPorts       portDraft
	ports            [len(portFields)]widget.Editor
	importPath       widget.Editor
}

func (p *settingsPage) enter(u *Window) {
	p.importPath.SingleLine = true
	p.syncPorts(u)
	if !p.dirty() && !u.Busy("settings.save") {
		p.load(u)
	}
}

func (p *settingsPage) leave(u *Window) {
	u.Cancel("settings.load")
	u.Cancel("settings.browse")
}

func (p *settingsPage) tick(u *Window) {
	if !u.Busy("settings.ports") {
		p.syncPorts(u)
	}
}

func (p *settingsPage) load(u *Window) {
	p.problem, p.loaded = "", false
	var res struct {
		AppConfig    configstore.AppConfig
		ActiveClient struct{ ConfigDir string }
	}
	u.Do("settings.load", "GET", "/api/snapshot", nil, &res, func(err error) {
		if err != nil {
			p.problem = err.Error()
			return
		}
		p.loaded, p.coreDir = true, res.ActiveClient.ConfigDir
		p.saved = settingsFrom(res.AppConfig)
		p.reset()
	})
}

func settingsInput(ed *widget.Editor, text string, numeric bool) {
	ed.SingleLine = true
	if numeric {
		ed.InputHint = key.HintNumeric
	}
	ed.SetText(text)
}

func (p *settingsPage) reset() {
	p.draft = p.saved
	for i, text := range p.saved.fields {
		settingsInput(&p.fields[i], text, false)
	}
	p.loadPolicyInputs()
}

func (p *settingsPage) loadPolicyInputs() {
	for i, d := range p.draft.policy {
		for j, text := range d.fields {
			settingsInput(&p.numbers[i][j], text, true)
		}
	}
}

func (p *settingsPage) values() settingsDraft {
	next := p.draft
	for i := range p.fields {
		next.fields[i] = strings.TrimSpace(p.fields[i].Text())
	}
	for i := range p.numbers {
		for j := range p.numbers[i] {
			next.policy[i].fields[j] = strings.TrimSpace(p.numbers[i][j].Text())
		}
	}
	return next
}

func (p *settingsPage) dirty() bool {
	return (p.loaded && p.values() != p.saved) || p.portsChanged()
}

func (p *settingsPage) save(u *Window) {
	next := p.values()
	patch, err := next.changes(p.saved)
	if err != nil {
		u.Notify(err.Error(), true)
		return
	}
	if len(patch) == 0 {
		return
	}
	u.Do("settings.save", "POST", "/api/save-config", patch, nil, func(err error) {
		if err != nil {
			u.Notify(err.Error(), true)
			return
		}
		p.saved = next
		u.Notify("设置已保存", false)
	})
}

func (p *settingsPage) syncPorts(u *Window) {
	c := u.Core
	if c.MixedPort <= 0 || c.AIDedicatedPort <= 0 || c.ControllerPort <= 0 || c.SpeedTestPort <= 0 || p.portsChanged() {
		return
	}
	next := portValues(c.MixedPort, c.AIDedicatedPort, c.ControllerPort, c.SpeedTestPort)
	if p.savedPorts != next {
		p.savedPorts = next
		p.setPorts(next)
	}
}

func (p *settingsPage) setPorts(values portDraft) {
	for i, text := range values {
		settingsInput(&p.ports[i], text, true)
	}
}

func (p *settingsPage) portValues() (v portDraft) {
	for i := range p.ports {
		v[i] = strings.TrimSpace(p.ports[i].Text())
	}
	return v
}

func (p *settingsPage) portsChanged() bool {
	return p.savedPorts != (portDraft{}) && p.portValues() != p.savedPorts
}

func (p *settingsPage) savePorts(u *Window) {
	next := p.portValues()
	if next == p.savedPorts {
		return
	}
	body, err := next.payload()
	if err != nil {
		u.Notify(err.Error(), true)
		return
	}
	apply := func() {
		u.Do("settings.ports", "POST", "/api/core/ports", body, nil, func(err error) {
			u.Refresh()
			if err != nil {
				u.Notify(err.Error(), true)
				return
			}
			p.savedPorts = next
			u.Notify("端口已保存", false)
		})
	}
	if u.Core.Running {
		u.Confirm("应用并重启内核", "现有连接及测速会中断。手动设置代理的客户端需要同步修改端口。", apply)
	} else {
		apply()
	}
}

func (p *settingsPage) layout(u *Window, gtx C) D {
	if !p.loaded {
		if p.problem != "" {
			return u.Card(Between(u.Text(p.problem, 14, Red), u.Button("settings.retry", "重试", "normal", func() { p.load(u) })))(gtx)
		}
		return u.Text("正在读取设置…", 14, Muted)(gtx)
	}
	prefsChanged, portsChanged := p.values() != p.saved, p.portsChanged()
	var tabs []W
	for i, label := range []string{"常用", "智能选线", "端口", "高级"} {
		kind := "normal"
		if p.section == i {
			kind = "selected"
		}
		if i == settingsPorts && portsChanged {
			label += " ·"
		}
		tabs = append(tabs, u.Button("settings.tab."+strconv.Itoa(i), label, kind, func() {
			if p.section != i {
				p.section = i
				p.list.Position = layout.Position{}
			}
		}))
	}
	var content W
	var save, undo func()
	saveLabel := "保存设置"
	if prefsChanged {
		save = func() { p.save(u) }
		undo = p.reset
	}
	switch p.section {
	case settingsSelection:
		content = p.selection(u)
	case settingsPorts:
		content = p.portSettings(u, prefsChanged)
		save, undo = nil, nil
		saveLabel = "保存端口"
		if u.Core.Running {
			saveLabel = "应用并重启"
		}
		if portsChanged {
			save = func() { p.savePorts(u) }
			undo = func() { p.setPorts(p.savedPorts) }
		}
	case settingsAdvanced:
		content = p.advanced(u)
	default:
		content = p.general(u)
	}
	if u.Busy("settings.save") || u.Busy("settings.ports") {
		saveLabel, save, undo = "正在保存…", nil, nil
		gtx = gtx.Disabled()
	}
	header := Between(Row(tabs...), Row(u.Button("settings.undo", "放弃更改", "quiet", undo), u.Button("settings.apply", saveLabel, "primary", save)))
	return Body(header, content)(gtx)
}

func (p *settingsPage) general(u *Window) W {
	var prefs []W
	prefs = append(prefs, u.Bold("使用偏好", 16, Ink))
	toggle := func(key, label, hint string, value *bool) {
		prefs = append(prefs, Between(u.Text(hint, 13, Muted), u.Toggle("settings."+key, label, *value, func(on bool) { *value = on })))
	}
	if u.Tray {
		toggle("tray", "关闭时最小化到托盘", "关闭窗口后保持内核运行", &p.draft.minimize)
	}
	toggle("sync", "自动同步应用代理", "代理入口变化时重新同步已托管的工具", &p.draft.autoSync)
	envLabel := "同步用户环境变量"
	if runtime.GOOS == "windows" {
		envLabel = "写入 Windows 用户环境变量"
	}
	toggle("env", envLabel, "新开的终端可使用专属通道", &p.draft.userEnv)
	var limits []W
	for _, mb := range []int{5, 10, 25, speedtest.UnlimitedMB} {
		label, kind := strconv.Itoa(mb)+" MB", "normal"
		if mb == speedtest.UnlimitedMB {
			label = "无上限"
		}
		if p.draft.limit == mb {
			kind = "selected"
		}
		limits = append(limits, u.Button("settings.limit."+strconv.Itoa(mb), label, kind, func() { p.draft.limit = mb }))
	}
	note, tint := "测试地址留空时使用默认服务。下载上限按单个节点计算。", Muted
	if p.draft.limit == speedtest.UnlimitedMB {
		note, tint = "已取消单节点流量上限，批量测速可能消耗大量流量。", Amber
	}
	return u.Scroll(&p.list, u.Card(prefs...), u.Card(
		u.Bold("网络测试", 16, Ink),
		Split(u.Text(prefFields[0].title, 14, Ink), u.Text(prefFields[1].title, 14, Ink)),
		Split(u.Input(&p.fields[0], mihomo.TestURL), u.Input(&p.fields[1], speedtest.DefaultDownloadURL)),
		Between(u.Text("单节点下载上限", 14, Ink), Row(limits...)),
		u.Text(note, 13, tint)))
}

func (p *settingsPage) selection(u *Window) W {
	restore := func() {
		for i := range p.draft.policy {
			p.draft.policy[i] = policyFrom(configstore.DefaultSelectionPolicy(), true)
		}
		p.loadPolicyInputs()
	}
	channel := func(i int) W {
		ch := policyChannels[i]
		d := &p.draft.policy[i]
		lines := []W{Between(u.Bold(ch.title, 16, Ink), u.Toggle("settings."+ch.auto, "自动优选", d.auto, func(on bool) { d.auto = on }))}
		for j, field := range policyFields {
			lines = append(lines, Split(u.Text(field.title, 14, Ink), u.Input(&p.numbers[i][j], field.limits)))
		}
		lines = append(lines, u.Toggle("settings."+ch.key+".manual", "尊重手动选择", d.respectManual, func(on bool) { d.respectManual = on }))
		return u.Card(lines...)
	}
	return u.Scroll(&p.list, Between(u.Text("日常代理与专属通道各自独立。关闭自动优选仍会检测延迟。", 13, Muted), u.Button("settings.policy.default", "恢复默认", "normal", restore)),
		Split(channel(0), channel(1)),
		u.Text("检测与优选周期以分钟计，范围为 1～60。故障重试为 5～60 秒。冷却为 0～30 分钟，最低评分提升为 0～30 分，填 0 取消对应限制。", 13, Muted))
}

func (p *settingsPage) portSettings(u *Window, prefsChanged bool) W {
	if p.savedPorts == (portDraft{}) {
		return u.Scroll(&p.list, Between(u.Text("未能读取当前端口", 14, Amber), u.Button("settings.ports.reload", "重试", "normal", func() { u.Refresh() })))
	}
	defaults := func() {
		var values portDraft
		for i, field := range portFields {
			values[i] = strconv.Itoa(field.initial)
		}
		p.setPorts(values)
	}
	cell := func(i int) W {
		return Column(u.Text(portFields[i].title, 14, Ink), u.Input(&p.ports[i], strconv.Itoa(portFields[i].initial)))
	}
	info := "保存后，下次启动内核时生效。"
	if u.Core.Running {
		info = "应用后内核会重启，现有连接和测速会中断。"
	}
	var errorText W
	if _, err := p.portValues().payload(); err != nil {
		errorText = u.Text(err.Error(), 13, Red)
	}
	var reminder W
	if prefsChanged {
		reminder = u.Text("端口单独保存，其他设置仍有未保存的更改。", 13, Amber)
	}
	return u.Scroll(&p.list, u.Card(
		Between(u.Bold("本机端口", 16, Ink), u.Button("settings.port.default", "恢复默认", "normal", defaults)),
		Split(cell(0), cell(1)), Split(cell(2), cell(3)), errorText,
		u.Text(info+" 端口需互不重复，手动配置的客户端需同步修改。", 13, Muted), reminder))
}

func (p *settingsPage) advanced(u *Window) W {
	paths := []W{u.Bold("应用启动路径", 16, Ink), u.Text("填写可执行文件的完整路径，留空时自动查找。", 13, Muted)}
	for i := 2; i < len(prefFields); i++ {
		input := p.pathInput(u, &p.fields[i], prefFields[i].key, "应用可执行文件路径", "/api/browse-exe")
		paths = append(paths, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Dp(108)
					return u.Line(prefFields[i].title, 14, Ink)(gtx)
				}), layout.Flexed(1, input))
		})
	}
	var openCore W
	if p.coreDir != "" {
		openCore = u.Button("settings.openCore", "内核目录", "normal", func() {
			u.Do("settings.open", "POST", "/api/open-path", map[string]string{"path": p.coreDir}, nil, nil)
		})
	}
	openConfig := u.Button("settings.openCfg", "配置与备份", "normal", func() {
		u.Do("settings.open", "POST", "/api/open-backups", struct{}{}, nil, nil)
	})
	version := "mihomo"
	if u.Core.Version != "" {
		version += " · " + u.Core.Version
	}
	var apply func()
	if strings.TrimSpace(p.importPath.Text()) != "" && !u.Busy("settings.import") {
		apply = func() { p.importCore(u) }
	}
	return u.Scroll(&p.list, u.Card(paths...), u.Card(
		Between(u.Bold(version, 16, Ink), Row(openCore, openConfig)),
		Between(p.pathInput(u, &p.importPath, "core", "内核文件或压缩包的完整路径", "/api/browse-core"), u.Button("settings.import", "导入内核", "normal", apply)),
		u.Text("仅导入来源可信的内核文件。更换后需重新启动内核。", 13, Muted)))
}

func (p *settingsPage) pathInput(u *Window, field *widget.Editor, id, hint, endpoint string) W {
	input := u.Input(field, hint)
	if runtime.GOOS != "windows" {
		return input
	}
	return Between(input, u.Button("settings.browse."+id, "浏览", "normal", func() {
		var result struct{ Path string }
		u.Do("settings.browse", "POST", endpoint, struct{}{}, &result, func(err error) {
			if err != nil {
				u.Notify(err.Error(), true)
			} else if result.Path != "" {
				field.SetText(result.Path)
			}
		})
	}))
}

func (p *settingsPage) importCore(u *Window) {
	path := strings.TrimSpace(p.importPath.Text())
	if path == "" {
		return
	}
	u.Confirm("导入内核", "确认使用此文件替换本地内核？\n"+path, func() {
		u.Do("settings.import", "POST", "/api/core/import-binary", map[string]string{"path": path}, nil, func(err error) {
			if err != nil {
				u.Notify(err.Error(), true)
				return
			}
			if strings.TrimSpace(p.importPath.Text()) == path {
				p.importPath.SetText("")
			}
			u.Notify("已导入内核，下次启动时生效", false)
		})
	})
}
