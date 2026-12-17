//go:build ignore

// Command gen-stealth-icons writes the vendor-neutral PNG assets used by stealth
// builds (web mark, Linux window icon and the macOS icon source). Run from the
// repository root:
//
//	go run ./scripts/gen-stealth-icons.go
package main

import (
	"bytes"
	"flag"
	"fmt"
	"image/png"
	"os"
	"path/filepath"

	"proxy-box/internal/brandicon"
)

func main() {
	root := flag.String("root", ".", "repository root")
	flag.Parse()
	items := []struct {
		rel  string
		size int
	}{
		{"ui/mark_stealth.png", 128},
		{"internal/desktop/icon-stealth-256.png", 256},
		{"assets/icon-stealth-1024.png", 1024},
	}
	for _, item := range items {
		var buf bytes.Buffer
		if err := png.Encode(&buf, brandicon.DrawNeutral(item.size)); err != nil {
			fail(err)
		}
		dst := filepath.Join(*root, filepath.FromSlash(item.rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			fail(err)
		}
		if err := os.WriteFile(dst, buf.Bytes(), 0o644); err != nil {
			fail(err)
		}
		fmt.Printf("gen-stealth-icons: wrote %s (%dx%d)\n", item.rel, item.size, item.size)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
