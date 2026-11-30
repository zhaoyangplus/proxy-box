//go:build windows

package configurator

import (
	"os"
	"runtime"
)

func CursorSettingsPath() string {
	return CursorSettingsPathFor(runtime.GOOS, os.Getenv("APPDATA"), userHome())
}

func AntigravitySettingsPath() string {
	return AntigravitySettingsPathFor(runtime.GOOS, os.Getenv("APPDATA"), userHome())
}

func ClaudeCodeSettingsPath() string {
	return ClaudeCodeSettingsPathFor(runtime.GOOS, userHome())
}

func CodexEnvPath() string {
	return CodexSettingsPathFor(runtime.GOOS, userHome())
}
