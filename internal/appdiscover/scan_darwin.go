//go:build darwin

package appdiscover

import (
	"os/exec"
	"strconv"
	"strings"
)

func Scan() ([]RawProcess, error) {
	// comm omits the argument list and preserves spaces in application paths.
	out, err := exec.Command("ps", "-axww", "-o", "pid=,comm=").Output()
	if err != nil {
		return nil, err
	}
	return parsePS(string(out)), nil
}

func parsePS(text string) []RawProcess {
	var out []RawProcess
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		pidText, rest, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(pidText))
		if err != nil {
			continue
		}
		path := strings.TrimSpace(rest)
		out = append(out, RawProcess{PID: pid, Name: baseName(path), Path: path})
	}
	return out
}

func baseName(path string) string {
	path = strings.ReplaceAll(path, "\\", "/")
	if i := strings.LastIndex(path, "/"); i >= 0 {
		return path[i+1:]
	}
	return path
}
