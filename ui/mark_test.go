package ui

import (
	"bytes"
	"image/png"
	"os"
	"testing"
)

func TestActiveMarkIsEmbeddedPNG(t *testing.T) {
	data := Mark()
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("active mark is not a PNG: %v", err)
	}
	if cfg.Width != 128 || cfg.Height != 128 {
		t.Fatalf("active mark is %dx%d, want 128x128", cfg.Width, cfg.Height)
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		t.Fatalf("active mark does not decode: %v", err)
	}
	// The shared asset set must not smuggle the official artwork past the selector.
	if _, err := Files.ReadFile("mark.png"); err == nil {
		t.Fatal("brand-specific mark.png must not be embedded in Files")
	}
}

func TestOfficialMarkStillAvailableForDefaultBuild(t *testing.T) {
	official, err := os.ReadFile("mark.png")
	if err != nil {
		t.Fatal(err)
	}
	if len(official) == 0 {
		t.Fatal("official mark.png is empty")
	}
}
