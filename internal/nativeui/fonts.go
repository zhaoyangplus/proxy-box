//go:build gio && !webonly

package nativeui

import (
	_ "embed"

	"gioui.org/font"
	"gioui.org/font/opentype"
	"gioui.org/text"
	"gioui.org/widget/material"
)

// These desktop-only subsets avoid parsing and retaining every glyph in
// several large system fonts. Keep the platform fallback for extra scripts.
//
//go:embed fonts/Regular.ttf
var regular []byte

//go:embed fonts/Semibold.ttf
var semibold []byte

// Parsed outlines belong to the current window. Keeping them globally
// would pin the full glyph cache after closing to the system tray.
func panelFonts() []font.FontFace {
	faces := make([]font.FontFace, 0, 2)
	for _, src := range [][]byte{regular, semibold} {
		face, err := opentype.Parse(src)
		if err != nil {
			return nil
		}
		faces = append(faces, font.FontFace{Font: face.Font(), Face: face})
	}
	return faces
}

func newTheme() *material.Theme {
	th := material.NewTheme()
	if faces := panelFonts(); len(faces) > 0 {
		th.Shaper = text.NewShaper(text.WithCollection(faces))
		th.Face = faces[0].Font.Typeface
	}
	th.Fg = Ink
	th.Bg = Surface
	th.ContrastBg = Accent
	th.TextSize = 14
	th.FingerSize = 34
	return th
}
