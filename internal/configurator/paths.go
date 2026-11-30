package configurator

import (
	"os"
	"path/filepath"
)

// CursorSettingsPathFor returns the Cursor settings file for goos.
func CursorSettingsPathFor(goos, appData, home string) string {
	switch goos {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Cursor", "User", "settings.json")
	case "linux":
		return filepath.Join(home, ".config", "Cursor", "User", "settings.json")
	default:
		return filepath.Join(appData, "Cursor", "User", "settings.json")
	}
}

// AntigravitySettingsPathFor returns the Antigravity settings file for goos.
func AntigravitySettingsPathFor(goos, appData, home string) string {
	switch goos {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Antigravity", "User", "settings.json")
	case "linux":
		return filepath.Join(home, ".config", "Antigravity", "User", "settings.json")
	default:
		return filepath.Join(appData, "Antigravity", "User", "settings.json")
	}
}

// ClaudeCodeSettingsPathFor returns ~/.claude/settings.json on every OS.
func ClaudeCodeSettingsPathFor(goos, home string) string {
	_ = goos
	return filepath.Join(home, ".claude", "settings.json")
}

// CodexSettingsPathFor returns ~/.codex/.env on Windows and ~/.codex/config.toml elsewhere.
func CodexSettingsPathFor(goos, home string) string {
	if goos == "windows" {
		return filepath.Join(home, ".codex", ".env")
	}
	return filepath.Join(home, ".codex", "config.toml")
}

func userHome() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}
