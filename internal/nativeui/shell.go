//go:build gio && !webonly

package nativeui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"runtime"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"golang.org/x/exp/shiny/materialdesign/icons"

	"proxy-box/ui"
)

type navEntry struct {
	id, title, key string
	data           []byte
}

var entries = []navEntry{
	{"overview", "总览", "1", icons.ActionDashboard},
	{"nodes", "代理节点", "2", icons.ActionLanguage},
	{"subs", "订阅管理", "3", icons.FileCloudQueue},
	{"tools", "智能分流", "4", icons.CommunicationCallSplit},
	{"monitor", "实时连接", "7", icons.ActionTimeline},
	{"diag", "连接诊断", "5", icons.DeviceGraphicEq},
	{"settings", "设置", "6", icons.ActionSettings},
}

type artwork struct {
	icons map[string]*widget.Icon
	mark  paint.ImageOp
}

func (u *Window) initArt() {
	u.art.icons = map[string]*widget.Icon{}
	for _, v := range entries {
		u.art.icons[v.id], _ = widget.NewIcon(v.data)
	}
	for id, b := range map[string][]byte{"web": icons.ActionOpenInNew, "daily": icons.SocialPublic, "ai": icons.ImageFlashOn, "next": icons.NavigationChevronRight, "history": icons.ActionHistory, "copy": icons.ContentContentCopy, "simulate": icons.ActionExplore, "inspect": icons.DeviceGraphicEq, "feeds": icons.FileCloudQueue} {
		u.art.icons[id], _ = widget.NewIcon(b)
	}
	if data, err := ui.Files.ReadFile("mark.png"); err == nil {
		if mark, err := png.Decode(bytes.NewReader(data)); err == nil {
			u.art.mark = paint.NewImageOp(mark)
		}
	}
}
func (u *Window) icon(id string, size int, col color.NRGBA) W {
	return func(gtx C) D {
		n := gtx.Dp(unit.Dp(size))
		gtx.Constraints = layout.Exact(image.Pt(n, n))
		return u.art.icons[id].Layout(gtx, col)
	}
}
func dot(col color.NRGBA) W {
	return func(gtx C) D {
		n := gtx.Dp(8)
		sz := image.Pt(n, n)
		paint.FillShape(gtx.Ops, col, clip.Ellipse(image.Rectangle{Max: sz}).Op(gtx.Ops))
		return D{Size: sz}
	}
}
func (u *Window) brand(gtx C) D {
	mark := func(gtx C) D {
		n := gtx.Dp(38)
		gtx.Constraints = layout.Exact(image.Pt(n, n))
		return (widget.Image{Src: u.art.mark, Fit: widget.Contain}).Layout(gtx)
	}
	size := 19
	if gtx.Constraints.Max.X < gtx.Dp(148) {
		size = 15
	}
	return Row(mark, u.Bold("Proxy Box", size, Ink))(gtx)
}

func (u *Window) nav(v navEntry) W {
	return func(gtx C) D {
		b := u.button("nav."+v.id, gtx, func() { u.navigate(v.id) })
		bg, fg := Surface, Muted
		if u.Page == v.id {
			bg, fg = soft, Accent
		}
		content := Row(u.icon(v.id, 19, fg), u.Bold(v.title, 14, fg))
		if b.Hovered() && gtx.Constraints.Max.X >= gtx.Dp(166) {
			mod := "Ctrl+"
			if runtime.GOOS == "darwin" {
				mod = "⌘"
			}
			content = Between(content, u.Text(mod+v.key, 11, Muted))
		}
		return material.Clickable(gtx, b, box(bg, color.NRGBA{}, 10, inset(12, 11, content)))
	}
}

func (u *Window) sidebar(gtx C) D {
	w := gtx.Dp(204)
	if gtx.Constraints.Max.X < gtx.Dp(1060) {
		w = gtx.Dp(182)
	}
	gtx.Constraints = layout.Exact(image.Pt(w, gtx.Constraints.Max.Y))
	paint.FillShape(gtx.Ops, Surface, clip.Rect{Max: gtx.Constraints.Max}.Op())
	paint.FillShape(gtx.Ops, Border, clip.Rect{Min: image.Pt(w-1, 0), Max: gtx.Constraints.Max}.Op())
	links := []W{inset(10, 6, u.brand), Gap(18)}
	for _, v := range entries {
		links = append(links, u.nav(v))
	}
	label, col := "内核已停止", Muted
	if u.Core.Running {
		label, col = "内核运行中", Green
	}
	footer := sequence(layout.Vertical, 6, inset(12, 0, Row(dot(col), u.Bold(label, 13, col))), inset(12, 0, u.Line(u.Version, 11, Muted)))
	return inset(14, 22, func(gtx C) D {
		return (layout.Flex{Axis: layout.Vertical, Spacing: layout.SpaceBetween}).Layout(gtx, layout.Rigid(sequence(layout.Vertical, 5, links...)), layout.Rigid(footer))
	})(gtx)
}
func (u *Window) content(gtx C) D {
	var title string
	for _, v := range entries {
		if v.id == u.Page {
			title = v.title
		}
	}
	web := func(gtx C) D {
		return material.Clickable(gtx, u.button("shell.web", gtx, u.Web), box(Surface, Border, 10, inset(13, 8, Row(u.icon("web", 15, Accent), u.Line("打开网页版", 13, Ink)))))
	}
	head := Between(Row(u.Bold(title, 25, Ink), box(soft, color.NRGBA{}, 7, inset(9, 4, u.Bold("Gio 预览版", 11, Accent)))), web)
	return inset(24, 21, Body(sequence(layout.Vertical, 6, head, Gap(0)), func(gtx C) D { return u.pages[u.Page].layout(u, gtx) }))(gtx)
}

func (u *Window) layout(gtx C) {
	col := Canvas
	paint.Fill(gtx.Ops, col)
	content := gtx
	if u.confirm != nil {
		content = gtx.Disabled()
	}
	(layout.Flex{}).Layout(content, layout.Rigid(u.sidebar), layout.Flexed(1, u.content))
	if u.confirm != nil {
		paint.Fill(gtx.Ops, color.NRGBA{R: 15, G: 28, B: 54, A: 98})
		c := u.confirm
		layout.Center.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(436))
			return u.Card(u.Bold(c.title, 19, Ink), u.Text(c.body, 14, Muted),
				Row(u.Button("dialog.no", "取消", "normal", func() { u.confirm = nil }), u.Button("dialog.yes", "确认", "primary", func() {
					u.confirm = nil
					if c.fn != nil {
						c.fn()
					}
				})))(gtx)
		})
	} else if u.toast != "" {
		bg := Ink
		if u.bad {
			bg = Red
		}
		layout.S.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(610))
			return Pad(22, box(bg, color.NRGBA{}, 12, inset(18, 12, u.Text(u.toast, 14, Surface))))(gtx)
		})
	}
}
