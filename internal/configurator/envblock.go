package configurator

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"proxy-box/internal/brand"
)

var (
	envBlockStart = brand.Current().EnvBlockStart
	envBlockEnd   = brand.Current().EnvBlockEnd
)

// ShellRCFile picks ~/.zshrc, ~/.bashrc, or ~/.profile from the shell path.
func ShellRCFile(shell, home string) string {
	switch filepath.Base(shell) {
	case "zsh":
		return filepath.Join(home, ".zshrc")
	case "bash":
		return filepath.Join(home, ".bashrc")
	default:
		return filepath.Join(home, ".profile")
	}
}

// UpsertManagedEnv writes the proxy exports inside one marked block.
func UpsertManagedEnv(path, httpProxy, httpsProxy, noProxy string) error {
	body := []string{
		"export HTTP_PROXY=" + strconv.Quote(httpProxy),
		"export HTTPS_PROXY=" + strconv.Quote(httpsProxy),
		"export NO_PROXY=" + strconv.Quote(noProxy),
	}
	return upsertManagedBlock(path, body)
}

// RemoveManagedEnv deletes the marked block and leaves every other line.
func RemoveManagedEnv(path string) error {
	raw, missing, err := readFileBytes(path)
	if err != nil || missing {
		return err
	}
	lines := linesOf(raw)
	stripped := stripManagedBlocks(lines)
	if sameStrings(lines, stripped) {
		return nil
	}
	return writeBackedUp(path, raw, renderLines(stripped))
}

// ReadManagedEnv returns proxy keys stored inside the marked block.
func ReadManagedEnv(path string) map[string]string {
	out := map[string]string{}
	raw, missing, err := readFileBytes(path)
	if err != nil || missing {
		return out
	}
	in := false
	for _, line := range linesOf(raw) {
		switch {
		case isBlockMarker(line, envBlockStart):
			in = true
		case isBlockMarker(line, envBlockEnd):
			in = false
		case in:
			key, val, ok := parseManagedLine(line)
			if ok {
				out[key] = val
			}
		}
	}
	return out
}

func commentedProxyLines(httpProxy, httpsProxy, noProxy string) []string {
	return []string{
		"# export HTTP_PROXY=" + strconv.Quote(httpProxy),
		"# export HTTPS_PROXY=" + strconv.Quote(httpsProxy),
		"# export NO_PROXY=" + strconv.Quote(noProxy),
	}
}

func upsertManagedBlock(path string, body []string) error {
	raw, _, err := readFileBytes(path)
	if err != nil {
		return err
	}
	lines := stripManagedBlocks(linesOf(raw))
	lines = append(lines, envBlockStart)
	lines = append(lines, body...)
	lines = append(lines, envBlockEnd)
	next := renderLines(lines)
	if normalizeFile(raw) == next {
		return nil
	}
	return writeBackedUp(path, raw, next)
}

func readFileBytes(path string) ([]byte, bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, true, nil
		}
		return nil, false, err
	}
	return raw, false, nil
}

func writeBackedUp(path string, raw []byte, next string) error {
	mode := os.FileMode(0644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
		if err := os.WriteFile(path+brand.Current().ConfigBackupSuffix, raw, mode); err != nil {
			return err
		}
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}
	return os.WriteFile(path, []byte(next), mode)
}

func linesOf(raw []byte) []string {
	s := strings.ReplaceAll(string(raw), "\r\n", "\n")
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func renderLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

func normalizeFile(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	s := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	return s
}

func stripManagedBlocks(lines []string) []string {
	out := make([]string, 0, len(lines))
	for i := 0; i < len(lines); i++ {
		if !isBlockMarker(lines[i], envBlockStart) {
			out = append(out, lines[i])
			continue
		}
		j := i + 1
		for j < len(lines) && !isBlockMarker(lines[j], envBlockEnd) {
			j++
		}
		if j < len(lines) && isBlockMarker(lines[j], envBlockEnd) {
			i = j
			continue
		}
		out = append(out, lines[i])
	}
	return out
}

func isBlockMarker(line, marker string) bool {
	return strings.TrimSpace(line) == marker
}

func parseManagedLine(line string) (string, string, bool) {
	trim := strings.TrimSpace(line)
	trim = strings.TrimPrefix(trim, "#")
	trim = strings.TrimSpace(trim)
	trim = strings.TrimPrefix(trim, "export ")
	eq := strings.IndexByte(trim, '=')
	if eq <= 0 {
		return "", "", false
	}
	key := strings.TrimSpace(trim[:eq])
	if key == "" || strings.ContainsAny(key, " \t#") {
		return "", "", false
	}
	return key, unquoteEnv(strings.TrimSpace(trim[eq+1:])), true
}

func unquoteEnv(v string) string {
	if len(v) >= 2 && v[0] == '"' {
		if u, err := strconv.Unquote(v); err == nil {
			return u
		}
	}
	return strings.Trim(v, `"'`)
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
