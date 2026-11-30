//go:build linux

package detector

var procRoot = "/proc"

func snapshotProcessesAndPorts() map[string]*procDetail {
	return readProcSnapshot(procRoot)
}

func readUserEnvProxy() string {
	return readShellEnvProxy()
}

func mihomoProcessKey() string { return "mihomo" }

func mihomoBinaryName() string { return "mihomo" }

func cursorProcessNames() []string { return []string{"cursor"} }

func antigravityProcessNames() []string { return []string{"antigravity"} }

func antigravityHelperNames() []string {
	return []string{"language_server_linux_x64", "language_server_linux_arm", "agy"}
}

func claudeProcessNames() []string { return []string{"claude"} }

func codexProcessNames() []string { return []string{"codex"} }

func locateApp(kind string) string {
	names := linuxBinNames(kind)
	if p := lookPathNames(names); p != "" {
		return p
	}
	dirs := append([]string{"/usr/bin", "/usr/local/bin"}, userBinDirs()...)
	if p := searchBinDirs(names, dirs); p != "" {
		return p
	}
	return searchUnderOpt("/opt", names)
}

func linuxBinNames(kind string) []string {
	switch kind {
	case "cursor":
		return []string{"cursor"}
	case "antigravity":
		return []string{"antigravity", "agy"}
	case "claude":
		return []string{"claude"}
	case "codex":
		return []string{"codex"}
	default:
		return nil
	}
}
