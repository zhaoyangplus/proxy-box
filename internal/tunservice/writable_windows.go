//go:build windows

package tunservice

import (
	"os"
	"strings"
)

func worldWritable(path string, mode os.FileMode) bool {
	_ = mode
	low := strings.ToLower(filepathSlash(path))
	return strings.Contains(low, `\windows\temp\`) || strings.Contains(low, `/windows/temp/`)
}

func filepathSlash(path string) string {
	return strings.ReplaceAll(path, "/", `\`)
}
