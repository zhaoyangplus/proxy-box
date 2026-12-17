package brandicon

import (
	"image/color"
	"testing"
)

func TestDrawNeutralBadge(t *testing.T) {
	size := 128
	img := DrawNeutral(size)
	if got := img.Bounds(); got.Dx() != size || got.Dy() != size {
		t.Fatalf("bounds = %v, want %dx%d", got, size, size)
	}
	if got := img.NRGBAAt(0, 0); got.A != 0 {
		t.Fatalf("corner alpha = %d, want transparent", got.A)
	}
	if got := img.NRGBAAt(size/2, size/2); got != neutralBadge {
		t.Fatalf("center = %+v, want opaque neutral badge %+v", got, neutralBadge)
	}
	if got := img.NRGBAAt(size/2, int(float64(size)*0.28)-1); got != neutralGlyph {
		t.Fatalf("network node = %+v, want opaque glyph %+v", got, neutralGlyph)
	}
	// The neutral mark is deliberately monochrome; the official mark carries a violet fold.
	violet := color.NRGBA{R: 0x50, G: 0x2c, B: 0xe9, A: 0xff}
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			if img.NRGBAAt(x, y) == violet {
				t.Fatalf("neutral badge contains the official violet at (%d,%d)", x, y)
			}
		}
	}
	if DrawNeutral(1).Bounds().Dx() != 1 {
		t.Fatal("tiny badge was not rendered")
	}
}

func TestNeutralBadgeDiffersFromBrandMark(t *testing.T) {
	if DrawNeutral(128) == nil || Draw(128) == nil {
		t.Fatal("nil icon")
	}
	if string(DrawNeutral(128).Pix) == string(Draw(128).Pix) {
		t.Fatal("neutral badge must not reproduce the official brand mark")
	}
}
