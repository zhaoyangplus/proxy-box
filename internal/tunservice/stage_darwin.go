package tunservice

import (
	"fmt"
	"os/exec"
	"strings"
)

func coreStageBase(euid int) string {
	if euid == 0 {
		return "/private/var/db"
	}
	return "/private/tmp"
}

// macOS extended ACL grants need not be reflected in the POSIX mode bits.
// Ask the system tool for the ACL and fail closed for any allow entry (including
// an inheritable one). Only fixed system ancestor paths are passed to it.
func checkStageDirACL(path string) error {
	cmd := exec.Command("/bin/ls", "-lde", path)
	cmd.Env = []string{"LC_ALL=C"}
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("inspect staging ACL for %q: %w", path, err)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if !strings.HasPrefix(lines[0], "d") || (len(lines) == 1 && len(lines[0]) > 10 && lines[0][10] == '+') {
		return fmt.Errorf("unrecognized staging ACL for %q", path)
	}
	for _, line := range lines[1:] {
		fields := strings.Fields(line)
		if len(fields) < 4 || fields[2] != "deny" {
			return fmt.Errorf("unprotected staging ACL for %q", path)
		}
	}
	return nil
}
