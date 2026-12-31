//go:build gio && !webonly

package nativeui

import (
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"image"
	"image/color"
)

type C = layout.Context
type D = layout.Dimensions
type W = layout.Widget

func rgb(n uint32) color.NRGBA { return color.NRGBA{uint8(n >> 16), uint8(n >> 8), uint8(n), 255} }

var (
	Ink     = rgb(0x15233B)
	Muted   = rgb(0x5F708C)
	Accent  = rgb(0x2D5DDA)
	Green   = rgb(0x087A63)
	Red     = rgb(0xC63647)
	Amber   = rgb(0xA8600B)
	Surface = rgb(0xFFFFFF)
	Border  = rgb(0xDFE6F0)
	Canvas  = rgb(0xF3F6FB)
	soft    = rgb(0xEAF0FF)
)

func (u *Window) label(s string, size int, col color.NRGBA, bold, single bool) W {
	return func(gtx C) D {
		l := material.Label(u.Th, unit.Sp(size), s)
		l.Color = col
		if bold {
			l.Font.Weight = font.SemiBold
		}
		if single {
			l.MaxLines = 1
		}
		return l.Layout(gtx)
	}
}
func (u *Window) Text(s string, size int, col color.NRGBA) W {
	return u.label(s, size, col, false, false)
}
func (u *Window) Line(s string, size int, col color.NRGBA) W {
	return u.label(s, size, col, false, true)
}
func (u *Window) Bold(s string, size int, col color.NRGBA) W {
	return u.label(s, size, col, true, false)
}
func Gap(n int) W { return layout.Spacer{Height: unit.Dp(n)}.Layout }
func Pad(n int, w W) W {
	return func(gtx C) D { return layout.UniformInset(unit.Dp(n)).Layout(gtx, w) }
}
func inset(x, y int, w W) W {
	return func(gtx C) D {
		return (layout.Inset{Top: unit.Dp(y), Bottom: unit.Dp(y), Left: unit.Dp(x), Right: unit.Dp(x)}).Layout(gtx, w)
	}
}
func sequence(axis layout.Axis, gap int, items ...W) W {
	return func(gtx C) D {
		fl := layout.Flex{Axis: axis}
		if axis == layout.Horizontal {
			fl.Alignment = layout.Middle
		}
		children := make([]layout.FlexChild, 0, 2*len(items))
		for _, w := range items {
			if w == nil {
				continue
			}
			if len(children) > 0 {
				sp := layout.Spacer{}
				if axis == layout.Vertical {
					sp.Height = unit.Dp(gap)
				} else {
					sp.Width = unit.Dp(gap)
				}
				children = append(children, layout.Rigid(sp.Layout))
			}
			children = append(children, layout.Rigid(w))
		}
		return fl.Layout(gtx, children...)
	}
}
func Row(ws ...W) W    { return sequence(layout.Horizontal, 8, ws...) }
func Column(ws ...W) W { return sequence(layout.Vertical, 12, ws...) }
func Between(left, right W) W {
	return func(gtx C) D {
		if right == nil {
			return left(gtx)
		}
		return (layout.Flex{Alignment: layout.Middle}).Layout(gtx, layout.Flexed(1, left), layout.Rigid(layout.Spacer{Width: 10}.Layout), layout.Rigid(right))
	}
}
func Split(left, right W) W {
	return func(gtx C) D {
		return (layout.Flex{}).Layout(gtx, layout.Flexed(1, left), layout.Rigid(layout.Spacer{Width: 12}.Layout), layout.Flexed(1, right))
	}
}
func Body(header, content W) W {
	return func(gtx C) D {
		if header == nil {
			return content(gtx)
		}
		return (layout.Flex{Axis: layout.Vertical}).Layout(gtx, layout.Rigid(header), layout.Rigid(Gap(12)), layout.Flexed(1, content))
	}
}
func fillRounded(gtx C, size image.Point, radius int, bg color.NRGBA) {
	paint.FillShape(gtx.Ops, bg, clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(unit.Dp(radius))).Op(gtx.Ops))
}
func box(bg, edge color.NRGBA, radius int, child W) W {
	return func(gtx C) D {
		return (layout.Background{}).Layout(gtx, func(gtx C) D {
			sz := gtx.Constraints.Min
			shape := clip.UniformRRect(image.Rectangle{Max: sz}, gtx.Dp(unit.Dp(radius)))
			paint.FillShape(gtx.Ops, bg, shape.Op(gtx.Ops))
			if edge.A > 0 {
				paint.FillShape(gtx.Ops, edge, clip.Stroke{Path: shape.Path(gtx.Ops), Width: 1}.Op())
			}
			return D{Size: sz}
		}, child)
	}
}
func (u *Window) Card(children ...W) W {
	return func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return box(Surface, Border, 15, Pad(16, Column(children...)))(gtx)
	}
}

type buttonState struct {
	widget.Clickable
	seen uint64
}

func (u *Window) button(id string, gtx C, fn func()) *widget.Clickable {
	if u.buttons == nil {
		u.buttons = map[string]*buttonState{}
	}
	b := u.buttons[id]
	if b == nil {
		b = &buttonState{}
		u.buttons[id] = b
	}
	b.seen = u.frame
	for b.Clicked(gtx) {
		if fn != nil && u.action == nil {
			u.action = fn
		}
	}
	return &b.Clickable
}
func (u *Window) Button(id, label, kind string, fn func()) W {
	return func(gtx C) D {
		b := u.button(id, gtx, fn)
		bg, fg := rgb(0xEDF2F8), Ink
		switch kind {
		case "primary":
			bg, fg = Accent, Surface
		case "danger":
			bg, fg = rgb(0xFDEBED), Red
		case "selected":
			bg, fg = soft, Accent
		case "quiet":
			bg, fg = color.NRGBA{}, Accent
		}
		if fn == nil {
			bg, fg = rgb(0xF1F4F8), rgb(0x91A0B5)
			gtx = gtx.Disabled()
		}
		style := material.Button(u.Th, b, label)
		style.Background, style.Color = bg, fg
		style.Inset = layout.Inset{Top: 8, Bottom: 8, Left: 13, Right: 13}
		style.CornerRadius, style.TextSize = 10, 13
		style.Font.Weight = font.Medium
		return style.Layout(gtx)
	}
}
func (u *Window) Input(ed *widget.Editor, hint string) W {
	return func(gtx C) D {
		edge := Border
		if gtx.Focused(ed) {
			edge = Accent
		}
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return box(rgb(0xF9FBFE), edge, 9, inset(12, 9, func(gtx C) D {
			s := material.Editor(u.Th, ed, hint)
			s.Color, s.HintColor, s.TextSize = Ink, Muted, 14
			return s.Layout(gtx)
		}))(gtx)
	}
}
func (u *Window) Toggle(id, label string, on bool, change func(bool)) W {
	return func(gtx C) D {
		fn := func() { change(!on) }
		if change == nil {
			fn = nil
			gtx = gtx.Disabled()
		}
		b := u.button(id, gtx, fn)
		return material.Clickable(gtx, b, Row(u.Line(label, 13, Ink), func(gtx C) D {
			w, h := gtx.Dp(38), gtx.Dp(22)
			col, x := rgb(0xB7C2D4), 0
			if on {
				col, x = Accent, w-h
			}
			fillRounded(gtx, image.Pt(w, h), 11, col)
			d := gtx.Dp(3)
			paint.FillShape(gtx.Ops, Surface, clip.Ellipse(image.Rect(x+d, d, x+h-d, h-d)).Op(gtx.Ops))
			return D{Size: image.Pt(w, h)}
		}))
	}
}
func (u *Window) list(l *widget.List, n, gap int, row func(int) W) W {
	return func(gtx C) D {
		l.Axis = layout.Vertical
		style := material.List(u.Th, l)
		return style.Layout(gtx, n, func(gtx C, i int) D {
			if gtx.Constraints.Max.X > 0 {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
			}
			return (layout.Inset{Top: 1, Bottom: unit.Dp(gap), Left: 1, Right: 1}).Layout(gtx, row(i))
		})
	}
}
func (u *Window) List(l *widget.List, count int, row func(int) W) W { return u.list(l, count, 8, row) }
func (u *Window) Scroll(l *widget.List, ws ...W) W {
	rows := make([]W, 0, len(ws))
	for _, w := range ws {
		if w != nil {
			rows = append(rows, w)
		}
	}
	return u.list(l, len(rows), 12, func(i int) W { return rows[i] })
}
