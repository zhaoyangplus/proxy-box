package clashscript

import "strings"

// DiagnosticLabel strips the provider prefix and hides values that may be
// paths, credentials or controller secrets in diagnostics and route previews.
func DiagnosticLabel(name, secret string) string {
	if rest, ok := strings.CutPrefix(name, "["); ok {
		if _, node, ok := strings.Cut(rest, "] "); ok {
			name = node
		}
	}
	if !ValidNode(name) || strings.ContainsAny(name, "/\\?@=") || secret != "" && strings.Contains(name, secret) {
		return "名称已隐藏"
	}
	return name
}
