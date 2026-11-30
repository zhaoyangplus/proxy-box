package detector

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

var readExeLink = os.Readlink

func readProcSnapshot(root string) map[string]*procDetail {
	result := make(map[string]*procDetail)
	entries, err := os.ReadDir(root)
	if err != nil {
		return result
	}
	for _, entry := range entries {
		pid64, err := strconv.ParseUint(entry.Name(), 10, 32)
		if err != nil {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		comm := ""
		if raw, err := os.ReadFile(filepath.Join(dir, "comm")); err == nil {
			comm = strings.TrimSpace(string(raw))
		}
		exe := ""
		if link, err := readExeLink(filepath.Join(dir, "exe")); err == nil {
			exe = strings.TrimSuffix(link, " (deleted)")
		}
		name := ""
		if exe != "" {
			name = filepath.Base(exe)
		}
		if name == "" || name == "." {
			name = comm
		}
		if name == "" {
			continue
		}
		pid := uint32(pid64)
		noteProcess(result, name, pid, exe, nil)
		if comm != "" && !strings.EqualFold(comm, name) {
			noteProcess(result, comm, pid, exe, nil)
		}
	}
	return result
}

func parsePSSnapshot(out string) map[string]*procDetail {
	result := make(map[string]*procDetail)
	for _, line := range strings.Split(out, "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" {
			continue
		}
		i := strings.IndexAny(trim, " \t")
		if i <= 0 {
			continue
		}
		pid64, err := strconv.ParseUint(trim[:i], 10, 32)
		if err != nil {
			continue
		}
		comm := strings.TrimSpace(trim[i+1:])
		if comm == "" {
			continue
		}
		path := ""
		name := comm
		if strings.Contains(comm, "/") {
			path = comm
			name = filepath.Base(comm)
		}
		noteProcess(result, name, uint32(pid64), path, nil)
	}
	return result
}

func lookPathNames(names []string) string {
	for _, name := range names {
		p, err := exec.LookPath(name)
		if err != nil || !fileExists(p) {
			continue
		}
		return p
	}
	return ""
}

func searchBinDirs(names, dirs []string) string {
	for _, dir := range dirs {
		for _, name := range names {
			cand := filepath.Join(dir, name)
			if fileExists(cand) {
				return cand
			}
		}
	}
	return ""
}

func userBinDirs() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	return []string{
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, ".npm-global", "bin"),
	}
}

func searchUnderOpt(root string, names []string) string {
	for _, name := range names {
		if cand := filepath.Join(root, name); fileExists(cand) {
			return cand
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		dir := filepath.Join(root, entry.Name())
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			continue
		}
		for _, name := range names {
			if cand := filepath.Join(dir, name); fileExists(cand) {
				return cand
			}
			if cand := filepath.Join(dir, "bin", name); fileExists(cand) {
				return cand
			}
		}
	}
	return ""
}

func findDesktopApp(dirs []string, bundle string) string {
	if bundle == "" {
		return ""
	}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !strings.EqualFold(entry.Name(), bundle) {
				continue
			}
			app := filepath.Join(dir, entry.Name())
			info, err := os.Stat(app)
			if err != nil || !info.IsDir() {
				continue
			}
			if exe := macOSExecutable(app); exe != "" {
				return exe
			}
		}
	}
	return ""
}

func macOSExecutable(appPath string) string {
	macOS := filepath.Join(appPath, "Contents", "MacOS")
	base := strings.TrimSuffix(filepath.Base(appPath), ".app")
	if exe := filepath.Join(macOS, base); fileExists(exe) {
		return exe
	}
	entries, err := os.ReadDir(macOS)
	if err != nil {
		return ""
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		names = append(names, entry.Name())
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)
	return filepath.Join(macOS, names[0])
}
