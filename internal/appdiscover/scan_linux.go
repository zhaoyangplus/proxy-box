//go:build linux

package appdiscover

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func Scan() ([]RawProcess, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var out []RawProcess
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		exe, err := os.Readlink(filepath.Join("/proc", entry.Name(), "exe"))
		if err != nil || exe == "" {
			continue
		}
		exe = strings.TrimSuffix(exe, " (deleted)")
		out = append(out, RawProcess{PID: pid, Name: filepath.Base(exe), Path: exe})
	}
	return out, nil
}
