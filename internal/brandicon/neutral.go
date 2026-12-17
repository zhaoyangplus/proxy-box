package brandicon

import (
	"image"
	"image/color"
	"math"
)

var (
	neutralBadge = color.NRGBA{R: 0x2f, G: 0x6b, B: 0xd8, A: 0xff}
	neutralGlyph = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
)

// DrawNeutral returns a vendor-neutral network badge for stealth builds. Unlike
// Draw, it does not reproduce any official application mark.
func DrawNeutral(size int) *image.NRGBA {
	size = max(size, 1)
	ss := 4
	if size <= 48 {
		ss = 8
	}
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	c := float64(size)
	center := c / 2
	radius := c * 0.46
	thickness := math.Max(c*0.07, 1.2)
	nodeR := math.Max(c*0.085, 1.5)
	nodes := [][2]float64{
		{center, c * 0.28},
		{c * 0.30, c * 0.68},
		{c * 0.70, c * 0.68},
	}
	samples := float64(ss * ss)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var inside, glyph int
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					px := float64(x) + (float64(sx)+0.5)/float64(ss)
					py := float64(y) + (float64(sy)+0.5)/float64(ss)
					dx, dy := px-center, py-center
					if dx*dx+dy*dy > radius*radius {
						continue
					}
					inside++
					if onNeutralNetwork(px, py, nodes, nodeR, thickness) {
						glyph++
					}
				}
			}
			if inside == 0 {
				continue
			}
			// Blend only inside the badge so edge pixels keep straight (unpremultiplied) color.
			t := float64(glyph) / float64(inside)
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(math.Round(float64(neutralBadge.R)*(1-t) + float64(neutralGlyph.R)*t)),
				G: uint8(math.Round(float64(neutralBadge.G)*(1-t) + float64(neutralGlyph.G)*t)),
				B: uint8(math.Round(float64(neutralBadge.B)*(1-t) + float64(neutralGlyph.B)*t)),
				A: uint8(math.Round(255 * float64(inside) / samples)),
			})
		}
	}
	return img
}

func onNeutralNetwork(px, py float64, nodes [][2]float64, nodeR, thickness float64) bool {
	for _, n := range nodes {
		if math.Hypot(px-n[0], py-n[1]) <= nodeR {
			return true
		}
	}
	for i := 0; i < len(nodes); i++ {
		for j := i + 1; j < len(nodes); j++ {
			if neutralDistToSegment(px, py, nodes[i], nodes[j]) <= thickness/2 {
				return true
			}
		}
	}
	return false
}

func neutralDistToSegment(px, py float64, a, b [2]float64) float64 {
	abx, aby := b[0]-a[0], b[1]-a[1]
	apx, apy := px-a[0], py-a[1]
	den := abx*abx + aby*aby
	if den == 0 {
		return math.Hypot(apx, apy)
	}
	t := (apx*abx + apy*aby) / den
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return math.Hypot(px-(a[0]+t*abx), py-(a[1]+t*aby))
}
