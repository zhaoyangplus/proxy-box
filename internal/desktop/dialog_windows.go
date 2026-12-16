//go:build windows

package desktop

import (
	"golang.org/x/sys/windows"
)

func winFilter(filters []FileFilter) []uint16 {
	if len(filters) == 0 {
		return nil
	}
	var buf []uint16
	for _, f := range filters {
		name := f.Name
		if name == "" {
			name = f.Pattern
		}
		buf = append(buf, windows.StringToUTF16(name)...)
		buf = append(buf, windows.StringToUTF16(f.Pattern)...)
	}
	return append(buf, 0)
}
