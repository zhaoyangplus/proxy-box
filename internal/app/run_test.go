package app

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"proxy-box/internal/brand"
)

func TestEarlyCLIFlagsSkipAPI(t *testing.T) {
	const version = "v1.2.3"
	var buf bytes.Buffer
	cleaned := false
	tested := false
	if !takeEarlyCLI(&buf, version, true, true, func() { cleaned = true }, func() { tested = true }) {
		t.Fatal("version must return before the API")
	}
	if cleaned || tested {
		t.Fatal("version returned after cleanup or self-test")
	}
	if strings.TrimSpace(buf.String()) != brand.Current().AppName+" "+version {
		t.Fatalf("version output %q", buf.String())
	}

	cleaned = false
	tested = false
	if !takeEarlyCLI(io.Discard, version, false, true, func() { cleaned = true }, func() { tested = true }) {
		t.Fatal("self-test must return before the API")
	}
	if !cleaned || !tested {
		t.Fatal("self-test did not run after cleanup")
	}

	reached := false
	cleaned = false
	if takeEarlyCLI(io.Discard, version, false, false, func() { cleaned = true }, func() { t.Fatal("self-test ran") }) {
		reached = true
	}
	if reached || !cleaned {
		t.Fatal("normal start should clean old binaries and continue to the API")
	}
}
