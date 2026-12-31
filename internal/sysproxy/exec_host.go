package sysproxy

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
)

// runHost runs a local executable and returns its stdout.
// A non-nil error includes stderr so callers can tell permission failures from other failures.
func runHost(name string, args ...string) (string, error) {
	return runHostContext(context.Background(), name, args...)
}

func runHostContext(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	out := strings.TrimSpace(stdout.String())
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = out
		}
		if msg != "" {
			return out, errors.New(msg)
		}
		return out, err
	}
	return out, nil
}

func lookHost(file string) (string, error) {
	return exec.LookPath(file)
}
