//go:build stealth

package ui

import (
	"bytes"
	"image/png"
	"os"
	"testing"
)

func TestStealthEmbedExcludesOfficialMark(t *testing.T) {
	official, err := os.ReadFile("mark.png")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(Mark(), official) {
		t.Fatal("stealth build serves the official brand mark")
	}
	decoded, err := png.Decode(bytes.NewReader(Mark()))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, a := decoded.At(0, 0).RGBA(); a != 0 {
		t.Fatal("neutral mark corner should be transparent, not brand artwork")
	}
}
