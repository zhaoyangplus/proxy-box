//go:build ignore

// Command strip-buildinfo erases the Go build-info header ("\xff Go buildinf:") from a binary so
// `go version -m` reports "not a Go executable" and module paths are no longer exposed there.
// Run from the repository root: go run ./scripts/strip-buildinfo.go path/to/binary
package main

import (
	"bytes"
	"fmt"
	"os"
)

var buildInfoMagic = []byte("\xff Go buildinf:")

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: go run ./scripts/strip-buildinfo.go <binary>")
		os.Exit(2)
	}
	path := os.Args[1]
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	repl := bytes.Repeat([]byte{0xff}, len(buildInfoMagic))
	patched, n := bytes.ReplaceAll(data, buildInfoMagic, repl), bytes.Count(data, buildInfoMagic)
	if n == 0 {
		fmt.Printf("strip-buildinfo: no Go build info header found in %s\n", path)
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile(path, patched, info.Mode().Perm()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("strip-buildinfo: erased %d build info header(s) from %s\n", n, path)
}
