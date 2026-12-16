package clashscript

import (
	"os"
	"path"
	"strings"
)

// SharedAppRoot also checks saved Windows paths when the config is opened
// on another platform. These directories cannot identify a single application.
func SharedAppRoot(root string) bool {
	if root == "" {
		return false
	}
	clean := func(s string) string {
		return path.Clean(strings.ReplaceAll(strings.TrimSpace(s), "\\", "/"))
	}
	dir := clean(root)
	if dir == "/" || dir == "." || dir == ".." {
		return true
	}
	if home, err := os.UserHomeDir(); err == nil && strings.EqualFold(dir, clean(home)) {
		return true
	}
	unc := strings.HasPrefix(strings.ReplaceAll(root, "\\", "/"), "//")
	if !unc && (len(dir) < 2 || dir[1] != ':') {
		switch dir {
		case "/home", "/Users", "/usr", "/opt", "/usr/bin", "/usr/local/bin", "/bin", "/Applications":
			return true
		}
		return path.Dir(dir) == "/home" || path.Dir(dir) == "/Users"
	}
	dir = strings.ToLower(dir)
	if unc && strings.Count(strings.Trim(dir, "/"), "/") < 2 || strings.HasSuffix(dir, ":") {
		return true
	}
	for _, name := range []string{"USERPROFILE", "APPDATA", "LOCALAPPDATA", "PROGRAMDATA", "TEMP"} {
		if value := os.Getenv(name); value != "" && strings.EqualFold(dir, clean(value)) {
			return true
		}
	}
	switch path.Base(path.Dir(dir)) {
	case "users", "documents and settings":
		return true
	}
	switch path.Base(dir) {
	case "users", "documents and settings", "appdata", "local", "locallow", "roaming", "programdata",
		"desktop", "downloads", "documents", "tools", "apps", "programs", "program files", "program files (x86)",
		"windows", "windowsapps", "temp", "bin64", "scoop", "shims", "packages", "common files", "onedrive":
		return true
	}
	return false
}
