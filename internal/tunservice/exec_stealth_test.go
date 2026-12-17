//go:build stealth

package tunservice

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStealthTunHelperDoesNotCreateKernelLog(t *testing.T) {
	dir := t.TempDir()
	core := filepath.Join(dir, BinaryName())
	cmd, logf, err := commandForCore(core, dir)
	if err != nil {
		t.Fatal(err)
	}
	if logf != nil || cmd.Stdout != nil || cmd.Stderr != nil {
		t.Fatal("stealth TUN helper wires kernel output to a file or stream")
	}
	if _, err := os.Stat(filepath.Join(dir, "mihomo.log")); !os.IsNotExist(err) {
		t.Fatalf("stealth TUN helper created mihomo.log: %v", err)
	}
}
