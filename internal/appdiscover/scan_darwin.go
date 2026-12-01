//go:build darwin

package appdiscover

import (
	"os/exec"
	"strconv"
	"strings"
)

func Scan() ([]RawProcess, error) {
	out, err := exec.Command("ps", "-axww", "-o", "pid=,command=").Output()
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
		rest = strings.TrimSpace(rest)
		path := rest
		if i := strings.IndexAny(rest, " \t"); i >= 0 && !strings.HasPrefix(rest, "/") && !strings.Contains(rest, ".app/") {
			path = rest[:i]
		} else if strings.HasPrefix(rest, "/") {
			if i := strings.Index(rest, " "); i > 0 && !strings.Contains(rest[:i], ".app/") {
				path = rest[:i]
			}
		}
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
