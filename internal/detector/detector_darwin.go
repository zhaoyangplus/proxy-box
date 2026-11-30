//go:build darwin

package detector

import (
	"os"
	"os/exec"
	"path/filepath"
)

var runPS = func() ([]byte, error) {
	return exec.Command("ps", "-axo", "pid=,comm=").Output()
}

func snapshotProcessesAndPorts() map[string]*procDetail {
	out, err := runPS()
	if err != nil {
		return map[string]*procDetail{}
	}
	return parsePSSnapshot(string(out))
}

func readUserEnvProxy() string {
	return readShellEnvProxy()
}

func mihomoProcessKey() string { return "mihomo" }

func mihomoBinaryName() string { return "mihomo" }

func cursorProcessNames() []string {
	return []string{"Cursor", "Cursor Helper", "Cursor Helper (Plugin)"}
}

func antigravityProcessNames() []string { return []string{"Antigravity"} }

func antigravityHelperNames() []string {
	return []string{"Antigravity Helper", "language_server_macos_arm", "language_server_macos_x64", "agy"}
}

func claudeProcessNames() []string { return []string{"claude"} }

func codexProcessNames() []string { return []string{"codex", "Codex"} }

func locateApp(kind string) string {
	if exe := findDesktopApp(macAppDirs(), macBundle(kind)); exe != "" {
		return exe
	}
	names := darwinBinNames(kind)
	dirs := append([]string{"/opt/homebrew/bin", "/usr/local/bin"}, userBinDirs()...)
	if p := searchBinDirs(names, dirs); p != "" {
		return p
	}
	return lookPathNames(names)
}

func macAppDirs() []string {
	dirs := []string{"/Applications"}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return dirs
	}
	return append(dirs, filepath.Join(home, "Applications"))
}

func macBundle(kind string) string {
	switch kind {
	case "cursor":
		return "Cursor.app"
	case "antigravity":
		return "Antigravity.app"
	case "claude":
		return "Claude.app"
	case "codex":
		return "Codex.app"
	default:
		return ""
	}
}

func darwinBinNames(kind string) []string {
	switch kind {
	case "cursor":
		return []string{"cursor"}
	case "antigravity":
		return []string{"antigravity", "agy"}
	case "claude":
		return []string{"claude"}
	case "codex":
		return []string{"codex", "Codex"}
	default:
		return nil
	}
}
