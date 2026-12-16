package ui

import (
	"os/exec"
	"testing"
)

// Keep this regression covered by go test on hosts with Node installed.
func TestSettingsSpeedPortStaysSeparateFromDownloadURL(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	cmd := exec.Command("node", "../uitest/settings-page.test.js")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("settings page: %v\n%s", err, out)
	}
}
