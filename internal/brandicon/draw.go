// Package brandicon draws the Proxy Box mark: a rounded deep-green badge
// with a lime rounded square and a center dot, matching the sidebar logo.
package brandicon

import (
	"image"
	"image/color"
	"math"
)

const (
	accentR = 196
	accentG = 242
	accentB = 105
)

// Draw renders a size×size icon. Samples are supersampled so 16px stays sharp.
func Draw(size int) *image.NRGBA {
	if size < 1 {
		size = 1
	}
	ss := 4
	if size <= 48 {
		ss = 8
	}
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, a float64
			n := 0.0
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					fx := (float64(x) + (float64(sx)+0.5)/float64(ss)) / float64(size) * 32
					fy := (float64(y) + (float64(sy)+0.5)/float64(ss)) / float64(size) * 32
					sr, sg, sb, sa := sample(fx, fy, 32/float64(size))
					r += sr
					g += sg
					b += sb
					a += sa
					n++
				}
			}
			img.SetNRGBA(x, y, color.NRGBA{
				R: u8(r / n),
				G: u8(g / n),
				B: u8(b / n),
				A: u8(a / n),
			})
		}
	}
	return img
}

func u8(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v + 0.5)
}

func sample(x, y, pixel float64) (r, g, b, a float64) {
	badge := coverage(roundedBox(x, y, 16, 16, 16, 16, 11.0/36.0*32), pixel)
	if badge <= 0 {
		return 0, 0, 0, 0
	}
	br, bg, bb := gradient(x, y)
	// Top inset highlight, about one CSS pixel on the 36px logo.
	if y < 1.15 {
		br, bg, bb = mix(br, bg, bb, 255, 255, 255, 0.35*(1-y/1.15))
	}
	stroke := coverage(math.Abs(roundedBox(x, y, 16, 16, 9, 9, 5))-1.2, pixel)
	dot := coverage(math.Hypot(x-16, y-16)-3.2, pixel)
	ar, ag, ab := float64(accentR), float64(accentG), float64(accentB)
	r, g, b, a = br*badge, bg*badge, bb*badge, 255*badge
	r, g, b, a = over(r, g, b, a, ar, ag, ab, 255*stroke)
	r, g, b, a = over(r, g, b, a, ar, ag, ab, 255*dot)
	return r, g, b, a
}

func gradient(x, y float64) (r, g, b float64) {
	// CSS linear-gradient(150deg): 0deg is up, angles grow clockwise.
	const rad = 150 * math.Pi / 180
	dx := math.Sin(rad)
	dy := -math.Cos(rad) // CSS y grows up; screen y grows down
	t := ((x-16)*dx + (y-16)*dy) / 22.6
	t = (t + 1) / 2
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	return lerp(44, 18, t), lerp(122, 58, t), lerp(82, 39, t)
}

func lerp(a, b, t float64) float64 { return a*(1-t) + b*t }

func mix(r, g, b, cr, cg, cb, amount float64) (float64, float64, float64) {
	return lerp(r, cr, amount), lerp(g, cg, amount), lerp(b, cb, amount)
}

func over(r, g, b, a, sr, sg, sb, sa float64) (float64, float64, float64, float64) {
	if sa <= 0 {
		return r, g, b, a
	}
	if sa >= 255 {
		return sr, sg, sb, 255
	}
	k := sa / 255
	return r*(1-k) + sr*k, g*(1-k) + sg*k, b*(1-k) + sb*k, a*(1-k) + sa
}

// roundedBox is negative inside the rounded rectangle.
func roundedBox(x, y, cx, cy, hx, hy, rad float64) float64 {
	px := math.Abs(x-cx) - (hx - rad)
	py := math.Abs(y-cy) - (hy - rad)
	ax, ay := px, py
	if ax < 0 {
		ax = 0
	}
	if ay < 0 {
		ay = 0
	}
	outside := math.Hypot(ax, ay)
	inside := px
	if py > inside {
		inside = py
	}
	if inside > 0 {
		inside = 0
	}
	return outside + inside - rad
}

func coverage(dist, pixel float64) float64 {
	half := pixel * 0.5
	t := (half - dist) / pixel
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	return t
}
