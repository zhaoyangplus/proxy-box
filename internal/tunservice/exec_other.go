//go:build !windows

package tunservice

import "os/exec"

func hideWindow(cmd *exec.Cmd) {}
