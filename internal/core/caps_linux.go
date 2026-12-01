//go:build linux

package core

import (
	"os/exec"
	"strings"
)

func tunCapsReady(path string) bool {
	out, err := exec.Command("getcap", path).CombinedOutput()
	if err != nil {
		return false
	}
	text := string(out)
	return strings.Contains(text, "cap_net_admin") && strings.Contains(text, "cap_net_bind_service")
}
